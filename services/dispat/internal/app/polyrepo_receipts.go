// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

// Publication receipts in a composed workspace (CCME SPEC.md §19.4, §27.7).
//
// A fleet records each package with a release tag, any configured release commit, and a push in the
// repository that owns it, and that push can be refused after the publish
// command ran. Without a record on the remote the next checkout plans the same
// version and publishes it again. A single history closes that window with a
// publication receipt; a fleet uses the same receipt, written to the owning
// repository's record remote, removed by the same atomic push that writes the
// record, and settled by the next run under the fleet locks with the same rules.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	fleetReceiptFetchErrorFormat           = "repository %s: publication receipts could not be read from its record remote: %w"
	fleetReceiptWriteErrorFormat           = "%w: repository %s: writing the receipt for %s: %w"
	fleetReceiptPushErrorFormat            = "%w: repository %s: pushing the receipt for %s to %s: %w"
	fleetReceiptHeldElsewhereErrorFormat   = "%w: repository %s: a receipt for %s on %s names %s, and this release's does not"
	fleetReceiptExportErrorFormat          = "%w: repository %s: resolving the exported tag target for %s: %w"
	fleetPreparedReceiptErrorFormat        = "repository %s: prepared release %s names another receipt than the one its remote holds; receipt kept: remove refs/dispat/prepared/%s once the release record is verified"
	fleetPreparedUnreachableErrorFormat    = "repository %s: prepared release %s was prepared at %s, which this checkout's head %s does not reach; receipt kept: run again from the checkout that prepared it, or from a fresh clone"
	fleetPreparedTargetErrorFormat         = "repository %s: prepared release %s targets %s, not the commit its receipt allows (%s); receipt kept"
	fleetPreparedLocalTagErrorFormat       = "repository %s: the local tag %s names %s, not its prepared target %s; receipt kept: repair the local tag"
	fleetPreparedRemoteTagErrorFormat      = "%w: repository %s: the remote tag %s names %s, not its prepared target %s; receipt kept"
	fleetPreparedPushErrorFormat           = "repository %s: pushing the record an earlier run prepared for %s: %w"
	fleetPreparedVerifyErrorFormat         = "repository %s: the remote tag %s does not name its prepared target %s after the push: %w"
	fleetRecordedVersionErrorFormat        = "E335: repository %s already records %s at %s, which this checkout's head %s does not reach; the version is published and is not published again: bring the checkout to that commit (in a control repository, commit its gitlink to it) and run again"
	fleetReceiptPushedLogText              = "pushed publication receipt; the release tag follows the release record"
	fleetPreparedRecordedLogText           = "an earlier run published this version and could not push its record; pushed that record now instead of publishing again"
	fleetReceiptsReadLogText               = "read publication receipts of the record remote"
	fleetReceiptRemovedLogText             = "publication receipt settled by the release push"
	fleetReceiptLocalRemovalFailureLogText = "the release push removed the receipt from the remote and its local copy could not be removed; the next run removes it"
	fleetPreparedRemovalFailureLogText     = "could not remove local prepared release"
	fleetPlannedTagCollisionErrorFormat    = "E335: repository %s packages %s and %s both plan release tag %s; configure distinct tag formats"
	fleetPlannedTagCollisionLogText        = "refusing to publish packages with the same release tag"
	fleetRecordedVersionLogText            = "refusing to publish a version its repository already records"
)

// repositoryTag identifies one tag in the repository that owns its receipt.
type repositoryTag struct {
	repository string
	tag        string
}

// fleetReceipts is what one run knows about receipts in each repository it
// records to, keyed by repository name. Each repository has a ledger of its
// own because each has its own store and its own planned head.
type fleetReceipts struct {
	mu           sync.Mutex
	byRepository map[string]*receiptLedger
	// unsettled are the receipts settlement left as they are because the
	// checkout's head does not reach their planned head.
	unsettled map[repositoryTag]gitx.Receipt
}

// isFleetRecordPushing reports whether a repository writes its release record
// to its remote during the run, which is what a receipt stands in for.
func isFleetRecordPushing(r *repositoryRecord) bool {
	return r.repo.Commit.IsPushEnabled() || r.repo.Commit.IsTagPushEnabled()
}

// receiptLedger answers the ledger of one repository, created with the head
// the run planned from.
func (w *workspaceRecorder) receiptLedger(r *repositoryRecord, head string) *receiptLedger {
	w.receipts.mu.Lock()
	defer w.receipts.mu.Unlock()
	if w.receipts.byRepository == nil {
		w.receipts.byRepository = make(map[string]*receiptLedger)
	}
	ledger, isKnown := w.receipts.byRepository[r.repo.Name]
	if !isKnown {
		ledger = newReceiptLedger(head)
		w.receipts.byRepository[r.repo.Name] = ledger
	}
	return ledger
}

// findLedger answers the ledger of one repository, nil when the run holds no
// receipt there.
func (w *workspaceRecorder) findLedger(name string) *receiptLedger {
	w.receipts.mu.Lock()
	defer w.receipts.mu.Unlock()
	return w.receipts.byRepository[name]
}

// pendingRecord is the executor's question whether an earlier run published a
// package and left only its receipt (§19.4 case 2).
func (w *workspaceRecorder) pendingRecord(rel *plan.Release) (release.PendingRecord, bool) {
	if rel == nil || rel.Pkg == nil {
		return release.PendingRecord{}, false
	}
	return w.findLedger(rel.Pkg.Repository).pendingRecord(rel)
}

// RecordDurably writes the publication receipt of a package that has just
// published, before any recorder runs and before a consumer can publish. A
// repository that pushes no record writes none: it has no store this run can
// leave evidence in.
func (w *workspaceRecorder) RecordDurably(ctx context.Context, rel *plan.Release) error {
	r := w.byName[rel.Pkg.Repository]
	if r == nil {
		return fmt.Errorf("no repository owner for package %s", rel.Pkg.Name)
	}
	if !isFleetRecordPushing(r) {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	ledger := w.receiptLedger(r, r.expectedHead)
	if receipt, isHeld := ledger.findHeld(rel.TagName()); isHeld {
		if log := appLogAt(r.git.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug("the publication receipt of an earlier run stands for this release",
				logger.Str("package", rel.Pkg.Name),
				logger.Str("tag", receipt.Tag),
			)
		}
		return nil
	}
	unlock, err := gitx.AcquireMutations(ctx, r.git)
	if err != nil {
		return err
	}
	defer unlock()
	receipt, err := w.writeReceipt(ctx, r, rel)
	if err != nil {
		return err
	}
	ledger.remember(receipt)
	outcome, err := r.git.PushReceipt(ctx, r.remote(), receipt)
	if err != nil {
		return fmt.Errorf(fleetReceiptPushErrorFormat, release.ErrRecordNotPushed, r.repo.Name, rel.TagName(),
			gitx.RedactURL(r.remote()), err)
	}
	if outcome.Result == gitx.RefAtOtherCommit {
		return fmt.Errorf(fleetReceiptHeldElsewhereErrorFormat, release.ErrTagAtOtherCommit, r.repo.Name,
			rel.TagName(), gitx.RedactURL(r.remote()), outcome.Commit)
	}
	logbridge.FromZerolog(r.git.Log).Info(fleetReceiptPushedLogText,
		logger.Str("package", rel.Pkg.Name),
		logger.Str("tag", rel.TagName()),
		logger.Str("remote", gitx.RedactURL(r.remote())),
	)
	return nil
}

// writeReceipt creates the local receipt of one release: the commit a record
// with no release commit would tag (the run's expected head, or the package's
// explicit export), and the artefact identity the publication exported.
func (w *workspaceRecorder) writeReceipt(ctx context.Context, r *repositoryRecord, rel *plan.Release) (gitx.Receipt, error) {
	head := r.expectedHead
	if head == "" {
		resolved, err := r.git.HeadSHA(ctx)
		if err != nil {
			return gitx.Receipt{}, fmt.Errorf(fleetReceiptWriteErrorFormat, release.ErrRecordNotPushed, r.repo.Name, rel.TagName(), err)
		}
		head = resolved
	}
	commit, exported := head, rel.ExportedCommit()
	if exported != "" {
		resolved, err := r.git.ResolveCommit(ctx, exported)
		if err != nil {
			return gitx.Receipt{}, fmt.Errorf(fleetReceiptExportErrorFormat, release.ErrRecordNotPushed, r.repo.Name, rel.TagName(), err)
		}
		commit, exported = resolved, resolved
	}
	integrity, _ := rel.Output(release.IntegrityOutput)
	receipt, err := r.git.WriteReceipt(ctx, gitx.Receipt{Tag: rel.TagName(), Package: rel.Pkg.Name,
		Version: rel.Next.String(), Commit: commit, PlannedHead: head, ExportedCommit: exported,
		Integrity: strings.TrimSpace(integrity)})
	if err != nil {
		return gitx.Receipt{}, fmt.Errorf(fleetReceiptWriteErrorFormat, release.ErrRecordNotPushed, r.repo.Name, rel.TagName(), err)
	}
	return receipt, nil
}

// heldReceipt answers the receipt this run holds for a release, if any.
func (w *workspaceRecorder) heldReceipt(r *repositoryRecord, tag string) (gitx.Receipt, bool) {
	return w.findLedger(r.repo.Name).findHeld(tag)
}

// prepareHeldReceipt binds the receipt to the exact head and tag target before
// the local release tag exists, so a retry in this checkout can repeat the
// exact atomic update if the push is refused (§19.4 case 1).
func (w *workspaceRecorder) prepareHeldReceipt(ctx context.Context, r *repositoryRecord, tag, pin string) error {
	receipt, isHeld := w.heldReceipt(r, tag)
	if !isHeld {
		return nil
	}
	if err := r.git.PrepareRelease(ctx, receipt, pin, pin); err != nil {
		return err
	}
	w.findLedger(r.repo.Name).rememberPrepared(tag, gitx.PreparedRelease{
		ReceiptObject: receipt.Object, BranchHead: pin, TagTarget: pin})
	return nil
}

// pushRecord pushes one release record. With a receipt held it is one atomic
// update that removes the receipt as well; a receipt the remote no longer
// carries is left out and the record pushed alone.
func (w *workspaceRecorder) pushRecord(ctx context.Context, r *repositoryRecord, tags, moving []string) error {
	branch := r.branch
	if r.repo.Commit.IsTagPushEnabled() {
		branch = ""
	}
	receipt, isHeld := w.heldReceipt(r, tags[0])
	if !isHeld {
		return r.git.PushRelease(ctx, r.remote(), branch, tags, moving)
	}
	push := gitx.SettlingReleasePush{Remote: r.remote(), Branch: branch, Tags: tags, Moving: moving, Receipt: receipt}
	err := r.git.PushReleaseSettlingReceipt(ctx, push)
	if errors.Is(err, gitx.ErrLeaseRejected) {
		stored, readErr := r.git.RemoteReceiptObject(ctx, r.remote(), receipt.Tag)
		if readErr != nil || stored != "" {
			return errors.Join(err, readErr)
		}
		if log := appLogAt(r.git.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug("the receipt is gone from the remote already; pushing the record alone",
				logger.Str("tag", receipt.Tag),
			)
		}
		err = r.git.PushRelease(ctx, r.remote(), branch, tags, moving)
	}
	if err != nil {
		return err
	}
	w.dropSettledReceipt(ctx, r, receipt)
	return nil
}

// dropSettledReceipt forgets a receipt the release push removed from the
// remote: its local copy and its prepared marker. Failures only warn: the
// next run's receipt fetch prunes the copy, and a marker without a receipt
// binds nothing.
func (w *workspaceRecorder) dropSettledReceipt(ctx context.Context, r *repositoryRecord, receipt gitx.Receipt) {
	w.findLedger(r.repo.Name).take(receipt.Tag)
	if err := r.git.DeleteReceipt(ctx, "", receipt); err != nil {
		logbridge.FromZerolog(r.git.Log).Warn(fleetReceiptLocalRemovalFailureLogText,
			logger.Err(err),
			logger.Str("tag", receipt.Tag),
		)
	}
	if err := r.git.DeletePreparedRelease(ctx, receipt.Tag); err != nil {
		logbridge.FromZerolog(r.git.Log).Warn(fleetPreparedRemovalFailureLogText,
			logger.Err(err),
			logger.Str("tag", receipt.Tag),
		)
	}
	if log := appLogAt(r.git.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
		log.Debug(fleetReceiptRemovedLogText,
			logger.Str("tag", receipt.Tag),
		)
	}
}

// receiptOwner is the single-history settlement bound to one repository: its
// checkout, its commit policy, its log and its ledger.
func (w *workspaceRecorder) receiptOwner(r *repositoryRecord, ledger *receiptLedger) *App {
	cfg := config.File{}
	if r.repo.Config != nil {
		cfg = *r.repo.Config
	}
	cfg.Commit = r.repo.Commit
	return &App{clk: w.app.clk, root: r.repo.Root, cfg: &cfg, git: r.git, log: r.git.Log, receipts: ledger}
}

// fleetReceiptSet is the receipts one repository still has to settle.
type fleetReceiptSet struct {
	record      *repositoryRecord
	owner       *App
	head        string
	receipts    []gitx.Receipt
	hadReceipts bool
}

// settleReceipts reads every receipt the record remotes of the fleet hold,
// under the fleet locks and before any task, and settles each against the plan
// as a single history does, answering the plan the run executes. A record it
// writes moves a release tag, so the fixed tag snapshot and the plan are
// computed again by replan.
func (w *workspaceRecorder) settleReceipts(ctx context.Context, opts ReleaseOptions, pl *plan.Plan,
	replan func(context.Context, ReleaseOptions) (*plan.Plan, error)) (*plan.Plan, error) {
	sets, isRecorded, err := w.readReceipts(ctx, pl)
	if err != nil {
		return nil, err
	}
	if isRecorded {
		if pl, err = replan(ctx, opts); err != nil {
			return nil, err
		}
	}
	for {
		isReplanned := false
		for i := range sets {
			set := &sets[i]
			if len(set.receipts) == 0 {
				continue
			}
			rest, isSetReplanned, err := set.owner.settleReceiptsOnce(ctx, pl, set.head, set.record.remote(), set.receipts)
			if err != nil {
				return nil, err
			}
			isReplanned = isReplanned || isSetReplanned
			if isSetReplanned {
				set.receipts = rest
				continue
			}
			set.receipts = pendingReceiptsOf(set.owner.receipts)
		}
		if !isReplanned {
			return pl, w.rememberUnsettled(ctx, sets)
		}
		if pl, err = replan(ctx, opts); err != nil {
			return nil, err
		}
	}
}

// rememberUnsettled lists the receipts each repository still holds once
// settlement is done and none of them is pending: those are on commits the
// checkout does not reach. Only a repository that had receipts is read again.
func (w *workspaceRecorder) rememberUnsettled(ctx context.Context, sets []fleetReceiptSet) error {
	for _, set := range sets {
		if !set.hadReceipts {
			continue
		}
		receipts, err := set.record.git.Receipts(ctx)
		if err != nil {
			return err
		}
		pending := make(map[string]bool, len(set.receipts))
		for _, receipt := range set.receipts {
			pending[receipt.Tag] = true
		}
		w.receipts.mu.Lock()
		for _, receipt := range receipts {
			if pending[receipt.Tag] {
				continue
			}
			if w.receipts.unsettled == nil {
				w.receipts.unsettled = make(map[repositoryTag]gitx.Receipt)
			}
			key := repositoryTag{repository: set.record.repo.Name, tag: receipt.Tag}
			w.receipts.unsettled[key] = receipt
		}
		w.receipts.mu.Unlock()
	}
	return nil
}

// readReceipts fetches the receipts of every repository that records to a
// remote and owns a package, finishes the records this checkout prepared, and
// answers what is left to settle and whether a record was written.
func (w *workspaceRecorder) readReceipts(ctx context.Context, pl *plan.Plan) ([]fleetReceiptSet, bool, error) {
	owning := make(map[string]bool, len(w.ordered))
	for _, rel := range pl.Releases {
		if rel != nil && rel.Pkg != nil {
			owning[rel.Pkg.Repository] = true
		}
	}
	var sets []fleetReceiptSet
	isRecorded := false
	for _, r := range w.ordered {
		if !isFleetRecordPushing(r) || !owning[r.repo.Name] {
			continue
		}
		head, err := r.git.HeadSHA(ctx)
		if err != nil {
			return nil, false, err
		}
		if err := r.git.FetchReceipts(ctx, r.remote()); err != nil {
			return nil, false, fmt.Errorf(fleetReceiptFetchErrorFormat, r.repo.Name, err)
		}
		receipts, err := r.git.Receipts(ctx)
		if err != nil {
			return nil, false, err
		}
		if log := appLogAt(r.git.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(fleetReceiptsReadLogText,
				logger.Int("receipts", len(receipts)),
			)
		}
		ledger := w.receiptLedger(r, head)
		rest, isResumed, err := w.resumePrepared(ctx, r, head, receipts)
		if err != nil {
			return nil, false, err
		}
		isRecorded = isRecorded || isResumed
		sets = append(sets, fleetReceiptSet{record: r, owner: w.receiptOwner(r, ledger), head: head,
			receipts: rest, hadReceipts: len(receipts) > 0})
	}
	return sets, isRecorded, nil
}

// resumePrepared retries the exact record each prepared marker binds, and
// answers the receipts it did not settle.
func (w *workspaceRecorder) resumePrepared(ctx context.Context, r *repositoryRecord, head string,
	receipts []gitx.Receipt) ([]gitx.Receipt, bool, error) {
	rest := make([]gitx.Receipt, 0, len(receipts))
	isResumed := false
	for _, receipt := range receipts {
		marker, isPrepared, err := r.git.ReadPreparedRelease(ctx, receipt.Tag)
		if err != nil {
			return nil, false, err
		}
		if !isPrepared {
			rest = append(rest, receipt)
			continue
		}
		isTagged, err := r.git.TagExists(ctx, receipt.Tag)
		if err != nil {
			return nil, false, err
		}
		if !isTagged {
			// The run stopped between the marker and the tag: no record
			// exists here, and the receipt's own commit is the fallback.
			if err := r.git.DeletePreparedRelease(ctx, receipt.Tag); err != nil {
				return nil, false, err
			}
			rest = append(rest, receipt)
			continue
		}
		if err := w.resumeOne(ctx, r, head, receipt, marker); err != nil {
			return nil, false, err
		}
		isResumed = true
	}
	return rest, isResumed, nil
}

// resumeOne verifies one prepared record against its receipt, the current head
// and both tags, then pushes it with the receipt's removal as one update.
func (w *workspaceRecorder) resumeOne(ctx context.Context, r *repositoryRecord, head string,
	receipt gitx.Receipt, marker gitx.PreparedRelease) error {
	name := r.repo.Name
	if marker.ReceiptObject != receipt.Object {
		return fmt.Errorf(fleetPreparedReceiptErrorFormat, name, receipt.Tag, receipt.Tag)
	}
	isReached, err := r.git.IsAncestor(ctx, marker.BranchHead, head)
	if err != nil {
		return err
	}
	if !isReached {
		return fmt.Errorf(fleetPreparedUnreachableErrorFormat, name, receipt.Tag, marker.BranchHead, head)
	}
	allowed := receipt.ExportedCommit
	if allowed == "" {
		allowed = marker.BranchHead
	}
	if marker.TagTarget != allowed {
		return fmt.Errorf(fleetPreparedTargetErrorFormat, name, receipt.Tag, marker.TagTarget, allowed)
	}
	local, err := r.git.ResolveCommit(ctx, pinnedPlanningTagRefPrefixText+receipt.Tag)
	if err != nil {
		return err
	}
	if local != marker.TagTarget {
		return fmt.Errorf(fleetPreparedLocalTagErrorFormat, name, receipt.Tag, local, marker.TagTarget)
	}
	stored, err := r.git.RemoteTagCommit(ctx, r.remote(), receipt.Tag)
	if err != nil {
		return err
	}
	if stored != "" && stored != marker.TagTarget {
		return fmt.Errorf(fleetPreparedRemoteTagErrorFormat, release.ErrTagAtOtherCommit, name, receipt.Tag, stored, marker.TagTarget)
	}
	branch, err := fleetPushBranch(ctx, r)
	if err != nil {
		return err
	}
	push := gitx.SettlingReleasePush{Remote: r.remote(), Branch: branch, Revision: marker.BranchHead,
		Tags: []string{receipt.Tag}, Receipt: receipt}
	if err := r.git.PushReleaseSettlingReceipt(ctx, push); err != nil {
		return fmt.Errorf(fleetPreparedPushErrorFormat, name, receipt.Tag, err)
	}
	if stored, err := r.git.RemoteTagCommit(ctx, r.remote(), receipt.Tag); err != nil || stored != marker.TagTarget {
		return fmt.Errorf(fleetPreparedVerifyErrorFormat, name, receipt.Tag, marker.TagTarget, err)
	}
	w.dropSettledReceipt(ctx, r, receipt)
	logbridge.FromZerolog(r.git.Log).Warn(fleetPreparedRecordedLogText,
		logger.Str("package", receipt.Package),
		logger.Str("tag", receipt.Tag),
		logger.Str("commit", marker.TagTarget),
		logger.Str("remote", gitx.RedactURL(r.remote())),
	)
	return nil
}

// pendingReceiptsOf lists the receipts a ledger holds as pending, which a
// replan caused by another repository's record has to confirm again.
func pendingReceiptsOf(ledger *receiptLedger) []gitx.Receipt {
	ledger.mu.Lock()
	defer ledger.mu.Unlock()
	pending := make([]gitx.Receipt, 0, len(ledger.pending))
	for _, receipt := range ledger.pending {
		pending = append(pending, receipt)
	}
	sort.Slice(pending, func(i, j int) bool { return pending[i].Tag < pending[j].Tag })
	return pending
}

// fleetPushBranch is the branch a repository's prepared record is pushed to,
// decided before the plan settles it. A tag-only record names no branch.
func fleetPushBranch(ctx context.Context, r *repositoryRecord) (string, error) {
	if r.repo.Commit.IsTagPushEnabled() {
		return "", nil
	}
	if r.repo.Commit.Branch != "" {
		return r.repo.Commit.Branch, nil
	}
	return r.git.CurrentBranch(ctx)
}

// refuseRecordedVersions refuses a plan that releases a version whose release
// tag its repository already holds. The planner reads only tags its head
// reaches, so a record on a commit the checkout's pin does not reach, such as a
// source record whose control checkpoint was never pushed, plans the version
// again (§27.7 forbids republishing it). The fixed tag snapshot lists every tag
// of the package's namespace, so the check costs no Git process. A pushing
// repository also needs a distinct tag for each planned package because its
// receipts are keyed by tag.
func (w *workspaceRecorder) refuseRecordedVersions(pl *plan.Plan) error {
	planned := make(map[repositoryTag]string)
	for _, rel := range pl.Releasing() {
		r := w.byName[rel.Pkg.Repository]
		if r == nil {
			continue
		}
		tag := rel.TagName()
		if isFleetRecordPushing(r) {
			key := repositoryTag{repository: r.repo.Name, tag: tag}
			previous, isPlanned := planned[key]
			if isPlanned && previous != rel.Pkg.Name {
				err := config.WithDiagnostic("E335", fmt.Errorf(fleetPlannedTagCollisionErrorFormat,
					r.repo.Name, previous, rel.Pkg.Name, tag))
				logbridge.FromZerolog(r.git.Log).Error(fleetPlannedTagCollisionLogText,
					logger.Err(err),
					logger.Str("repository", r.repo.Name),
					logger.Str("tag", tag),
					logger.Str("code", "E335"),
				)
				return err
			}
			planned[key] = rel.Pkg.Name
		}
		commit, isRecorded := w.recordedCommit(r, tag)
		if !isRecorded {
			continue
		}
		err := config.WithDiagnostic("E335", fmt.Errorf(fleetRecordedVersionErrorFormat,
			r.repo.Name, tag, commit, pl.RepositoryHeads[r.repo.Name]))
		logbridge.FromZerolog(r.git.Log).Error(fleetRecordedVersionLogText,
			logger.Err(err),
			logger.Str("package", rel.Pkg.Name),
			logger.Str("tag", tag),
			logger.Str("code", "E335"),
		)
		return err
	}
	return nil
}

// recordedCommit answers the commit a release tag or an unsettled publication
// receipt already records for a tag name in one repository.
func (w *workspaceRecorder) recordedCommit(r *repositoryRecord, tag string) (string, bool) {
	if r.snapshot != nil {
		if recorded, isRecorded := r.snapshot.expected[tag]; isRecorded {
			return recorded.Commit(), true
		}
	}
	w.receipts.mu.Lock()
	defer w.receipts.mu.Unlock()
	key := repositoryTag{repository: r.repo.Name, tag: tag}
	receipt, isHeld := w.receipts.unsettled[key]
	if !isHeld {
		return "", false
	}
	return receipt.Commit, true
}

// recaptureFleetSnapshot reads the fixed fleet tag snapshot again after a
// settled receipt wrote a release tag, before the plan is computed again.
func (a *App) recaptureFleetSnapshot(ctx context.Context, fleet *workspaceRecorder) error {
	packages, err := a.packages()
	if err != nil {
		return err
	}
	return fleet.captureSnapshot(ctx, packages)
}
