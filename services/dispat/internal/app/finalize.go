package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rs/zerolog"

	"github.com/yohimik/dispat/services/dispat/internal/changelog"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/dispat/services/dispat/internal/script"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	beforeCommitRecordingHook     = "beforeCommit"
	beforePushRecordingHook       = "beforePush"
	unsettledRecordingHookWarning = "recording hook left a process group unsettled"
)

// runHooks executes the run-level hook sequences (beforeAll, postAll, the
// commit and push hooks) in the monorepo root with a shared environment: the
// workspace listing before the run, the run outcome (release.RunEnv) once the
// task graph has finished. beforeAll is the one gating hook — it runs before
// any release work, so failing it can still stop everything; every other run
// hook only warns on failure, because it runs after the work it observes:
// every command of its sequence runs even when an earlier one failed.
type runHooks struct {
	cfg        *config.File
	nodeConfig *config.File // the entry's concurrency settings for an imported repository
	runner     script.Runnerx
	root       string
	env        []string // WorkspaceEnv before the run, RunEnv after it
	log        zerolog.Logger
}

// run executes one warn-only hook. A hook with no configured scripts is a
// no-op.
func (h *runHooks) run(ctx context.Context, name string, refs []string) {
	err := h.exec(ctx, name, refs, false)
	// The member warning can be suppressed by cancellation. Preserve this
	// result separately while the record continues on its own lifetime.
	if (name == beforeCommitRecordingHook || name == beforePushRecordingHook) &&
		ctx.Err() != nil && errors.Is(err, script.ErrProcessGroupUnsettled) {
		log := h.log.With().Str("stage", name).Logger()
		logbridge.FromZerolog(log).Warn(unsettledRecordingHookWarning, logger.Err(err))
	}
}

// runGating executes one gating hook fail-fast; the first error is returned
// and aborts the run.
func (h *runHooks) runGating(ctx context.Context, name string, refs []string) error {
	return h.exec(ctx, name, refs, true)
}

func (h *runHooks) exec(ctx context.Context, name string, refs []string, failFast bool) error {
	commands := h.cfg.Commands(refs)
	if len(commands) == 0 {
		return nil
	}
	log := h.log.With().Str("stage", name).Logger()
	if log := appLogAt(log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
		log.Debug("hook started")
	}
	computed := append(append([]string{}, h.env...), "DISPAT_STAGE="+name)
	// A run hook executes at the repository root with no package in view, so
	// only the top-level static env applies: no space or package layer has a
	// package to belong to here.
	seq := release.Sequence{Runner: h.runner, Dir: h.root, Stage: name, Commands: commands,
		ScriptGroups: config.ScriptSpans(h.cfg, refs),
		Env:          release.StaticEnv(config.EnvPairs(h.cfg.Env), computed), Log: log, FailFast: failFast}
	if len(seq.ScriptGroups) > 0 {
		nodeConfig := h.cfg
		if h.nodeConfig != nil {
			nodeConfig = h.nodeConfig
		}
		limit := max(1, nodeConfig.BuildConcurrency)
		if settings := nodeConfig.Execution; settings != nil && settings.Concurrency != nil && !settings.IsDistributed() {
			limit = min(limit, settings.ResolveConcurrency())
		}
		seq.GroupExecution = release.NewGroupExecution(limit)
		// Root writers must finish before snapshot verification or recording.
		defer seq.GroupExecution.Wait()
	}
	err := seq.Run(ctx)
	seq.GroupExecution.Wait()
	if seq.GroupExecution.IsUnsettled() {
		return errors.Join(err, script.ErrProcessGroupUnsettled)
	}
	return err
}

// finalizer bundles what the finalize phase needs from the surrounding
// Release call — the resolved GitHub dispatch (empty when every package is
// disabled), the push remote and the run-level hooks — so finalize does not
// take each of them as a positional parameter.
type finalizer struct {
	gh     *ghDispatch
	remote string
	hooks  *runHooks
	// crit collects what fails in here. Nothing in the finalize phase may
	// abort it: every package it covers has already published.
	crit *criticals
	// observed is the live run the bracket hooks belong to, the same observer
	// a fleet's source records use: an interrupted run still records what
	// published (the commit, the tags, the push), a hook running when the
	// interrupt arrives is stopped, and no later one starts.
	observed recordHooks
	// isIncludeWithheld keeps the commit.include paths out of the release
	// commit: their re-synchronization did not finish, so they may name a
	// version that did not publish (see syncSharedIncludes).
	isIncludeWithheld bool
}

// run executes one warn-only bracket hook while the run is still live.
func (f finalizer) run(name string, refs []string) {
	f.observed.run(f.hooks, name, refs)
}

// finalize runs the end-of-run release-commit phase: one commit staging every
// published package's folder — created here, at the end of the run, right
// before tagging and the push — then tags on that commit, the push (when
// enabled), and the GitHub releases, created last so that with push enabled
// they reference commits and tags that already exist on the remote.
//
// The commit and push hooks bracket their phases — beforeCommit / afterCommit
// around the release commit, postCommit after commit and tags, beforePush /
// afterPush around the push. They are no-ops when the phase they bracket is
// disabled or nothing published, and the "after" hooks only run when the
// bracketed operation succeeded: a hook observing a commit or push that never
// happened would be reporting a lie.
// It returns nothing: every failure it meets is a critical, collected in
// fin.crit and reported by the caller once the whole run is finished.
func (a *App) finalize(ctx context.Context, fin finalizer, pl *plan.Plan, results map[string]*release.Result) {
	if !a.cfg.Commit.IsEnabled() {
		return
	}
	rc := newReleaseCommit(pl, results)
	if len(rc.rels) == 0 {
		return
	}
	if !fin.isIncludeWithheld {
		rc.dirs = a.appendIncludeDirs(rc.dirs, a.cfg.Commit.Include)
	}

	// Every package in this list has published. From here nothing may abort:
	// a failure is recorded and the phase carries on to the rest of what it
	// owes, because the alternative is a released package with no tag, no
	// changelog entry and no GitHub release, none of which the next run knows
	// to go back for. See critical.go.
	if !a.commitAndTag(ctx, fin, rc) {
		return
	}
	// released is the commit the records name. It is HEAD, except after a
	// recovery: the branch tip is a merge by then, and what the records mean
	// is the release commit that became its first parent. Empty until a
	// recovery happens, so an ordinary run reads HEAD exactly as it always
	// did.
	var released string
	if a.cfg.Commit.IsPushEnabled() {
		released = a.pushRelease(ctx, fin, rc)
	}
	if fin.gh != nil && !fin.gh.empty() {
		a.recordGitHubReleases(ctx, fin, rc.rels, released)
	}
}

// releaseCommit is what the release commit records: the packages it names
// with their tags, the folders it stages, the refs its push sends and the
// published releases themselves.
type releaseCommit struct {
	pkgs, tags, dirs []string
	pushTags         []gitx.ReleaseRef
	rels             []*plan.Release
}

// newReleaseCommit collects the published packages of the plan, in plan
// order, into what the release commit records.
func newReleaseCommit(pl *plan.Plan, results map[string]*release.Result) releaseCommit {
	// Two lists, because the two consumers want different things. tags is what
	// this run released, one per package, and it is what the commit message
	// names. pushTags additionally carries the aliases, because a "v1" that
	// exists locally and not on the remote is not the pointer it is for.
	//
	// An alias has no business in the message: it is a moving ref rather than
	// a release, so listing it would make `chore(release): core@1.0.0, v1`
	// out of a release of exactly one thing, and the subject would change
	// shape the day somebody adds an alias to the config. `dispat commit`
	// renders its own message from the release tag alone; this keeps the two
	// spellings of the same placeholder in agreement.
	var rc releaseCommit
	for _, name := range pl.Order {
		if r, ok := results[name]; ok && r.Status == release.StatusPublished && !r.RecordBlocked {
			rel := pl.Releases[name]
			rc.pushTags = append(rc.pushTags, gitx.ReleaseRef{Name: rel.TagName()})
			for _, alias := range rel.AliasTags() {
				rc.pushTags = append(rc.pushTags, gitx.ReleaseRef{Name: alias.Name, IsMoving: alias.Force})
			}
			rc.dirs = append(rc.dirs, rel.Pkg.Dir)
			rc.rels = append(rc.rels, rel)
			// The commit message names the releases this commit records. A
			// package whose scripts exported PACKAGE_<KEY> made its own
			// commit already — its record is that commit, and naming it here
			// would claim a release the leg's commit already claims.
			if rel.ExportedCommit() == "" {
				rc.pkgs = append(rc.pkgs, name)
				rc.tags = append(rc.tags, rel.TagName())
			}
		}
	}
	if len(rc.pkgs) == 0 {
		// Every published package recorded itself; whatever this commit still
		// carries (shared include files, stray artifacts) belongs to the run
		// as a whole, so the message names the run's releases.
		for _, rel := range rc.rels {
			rc.pkgs = append(rc.pkgs, rel.Pkg.Name)
			rc.tags = append(rc.tags, rel.TagName())
		}
	}
	return rc
}

// commitAndTag makes the release commit, bracketed by beforeCommit and
// afterCommit, then tags every published package and runs postCommit.
func (a *App) commitAndTag(ctx context.Context, fin finalizer, rc releaseCommit) bool {
	msg := renderCommitMessage(a.cfg.Commit.MessageFormat, rc.pkgs, rc.tags)
	fin.run(beforeCommitRecordingHook, a.cfg.Run.BeforeCommit)
	committed, err := a.git.CommitDirs(ctx, rc.dirs, msg)
	switch {
	case err != nil:
		// Tagging still follows: the tags then point at each package's
		// exported commit or at HEAD, which is where they would have pointed
		// had there been no release commit to make.
		fin.crit.record(a.log, plan.CodeCommitFailed, err, "release commit failed")
	case committed:
		logbridge.FromZerolog(a.log).Info("created release commit",
			logger.Str("commitMessage", msg),
		)
		fin.run("afterCommit", a.cfg.Run.AfterCommit)
	default:
		fin.run("afterCommit", a.cfg.Run.AfterCommit)
	}
	if err := a.prepareReleaseTags(ctx, rc.rels); err != nil {
		fin.crit.record(a.log, plan.CodeTagFailed, err, "release tags could not be prepared")
		return false
	}
	if err := a.prepareDeferredTagIntents(ctx, rc.rels); err != nil {
		fin.crit.record(a.log, plan.CodeTagFailed, err, deferredTagTargetsUnpreparedLogText)
		return deferredReleaseTagUnsettledState
	}
	isTagged := true
	for _, rel := range rc.rels {
		// A package whose scripts exported PACKAGE_<KEY>=<commitHash> pins
		// its tag to that commit instead of the release commit.
		if err := release.CreateReleaseTag(ctx, a.git, rel, a.cfg.Commit.IsForceEnabled(), a.log); err != nil {
			isTagged = false
			// One package's tag failing says nothing about the next one's.
			fin.crit.record(a.log, release.TagFailureCode(err), err, "tagging failed",
				logger.Str("package", rel.Pkg.Name),
				logger.Str("tag", rel.TagName()),
			)
		} else if err := a.recordDeferredTagObject(ctx, rel); err != nil {
			isTagged = deferredReleaseTagUnsettledState
			fin.crit.record(a.log, plan.CodeTagFailed, err, deferredTagObjectUnrecordedLogText)
		}
	}
	if isTagged {
		if err := a.verifyPreparedTags(ctx, rc.rels); err != nil {
			fin.crit.record(a.log, plan.CodeTagFailed, err, "release tag target differs from prepared target")
			isTagged = false
		}
	}
	fin.run("postCommit", a.cfg.Run.PostCommit)
	return isTagged
}

func (a *App) prepareReleaseTags(ctx context.Context, rels []*plan.Release) error {
	if !a.cfg.Commit.IsPushEnabled() || a.receipts == nil {
		return nil
	}
	branchHead, err := a.git.HeadSHA(ctx)
	if err != nil {
		return err
	}
	for _, rel := range rels {
		receipt, isHeld := a.receipts.findHeld(rel.TagName())
		if !isHeld {
			return fmt.Errorf("%s has no durable receipt", rel.TagName())
		}
		target := rel.ExportedCommit()
		if target == "" {
			target = branchHead
		}
		target, err = a.git.ResolveCommit(ctx, target)
		if err != nil {
			return fmt.Errorf("resolving %s target: %w", rel.TagName(), err)
		}
		if err := a.git.PrepareRelease(ctx, receipt, branchHead, target); err != nil {
			return err
		}
		a.receipts.rememberPrepared(rel.TagName(), gitx.PreparedRelease{
			ReceiptObject: receipt.Object, BranchHead: branchHead, TagTarget: target})
	}
	return nil
}

func (a *App) verifyPreparedTags(ctx context.Context, rels []*plan.Release) error {
	if !a.cfg.Commit.IsPushEnabled() || a.receipts == nil {
		return nil
	}
	for _, rel := range rels {
		prepared, isHeld, err := a.git.ReadPreparedRelease(ctx, rel.TagName())
		if err != nil || !isHeld {
			return fmt.Errorf("reading prepared target for %s: %w", rel.TagName(), err)
		}
		local, err := a.git.ResolveCommit(ctx, pinnedPlanningTagRefPrefixText+rel.TagName())
		if err != nil || local != prepared.TagTarget {
			return fmt.Errorf("%s names %s, expected prepared target %s: %w", rel.TagName(), local,
				prepared.TagTarget, errors.Join(err, release.ErrTagAtOtherCommit))
		}
	}
	return nil
}

// pushFinalized keeps optional aliases outside the required atomic update.
// A conflicting alias cannot prevent the release tag and receipt settlement.
func (a *App) pushFinalized(ctx context.Context, remote string, rels []*plan.Release,
	refs []gitx.ReleaseRef) (gitx.PushReport, error) {
	if a.receipts == nil {
		return a.git.Push(ctx, remote, refs)
	}
	if err := a.verifyPreparedForPush(ctx, rels); err != nil {
		return gitx.PushReport{}, err
	}
	requiredNames := make(map[string]bool, len(rels))
	for _, rel := range rels {
		requiredNames[rel.TagName()] = true
	}
	var required, aliases []gitx.ReleaseRef
	for _, ref := range refs {
		if requiredNames[ref.Name] {
			required = append(required, ref)
		} else {
			aliases = append(aliases, ref)
		}
	}
	report, err := a.git.PushWithReceipts(ctx, remote, required, a.receipts.heldFor(rels))
	if err != nil {
		return report, err
	}
	if len(aliases) == 0 {
		return report, nil
	}
	outcomes, aliasErr := a.git.PushReleaseRefs(ctx, remote, aliases)
	for _, outcome := range outcomes {
		switch outcome.Result {
		case gitx.RefExisting:
			report.Skipped = append(report.Skipped, outcome.Name)
		case gitx.RefMoved:
			report.Replaced = append(report.Replaced, outcome.Name)
		case gitx.RefAtOtherCommit:
			logbridge.FromZerolog(a.log).Warn("optional alias is held at another commit and was left there",
				logger.Str("code", plan.CodeAliasTagFailed),
				logger.Str("tag", outcome.Name),
				logger.Str("remote", gitx.RedactURL(remote)),
				logger.Str("commit", outcome.Commit),
			)
		}
	}
	if aliasErr != nil {
		logbridge.FromZerolog(a.log).Warn("release tags reached the remote, but optional aliases did not",
			logger.Err(aliasErr),
			logger.Str("code", plan.CodeAliasTagFailed),
		)
	}
	return report, nil
}

func (a *App) verifyPreparedForPush(ctx context.Context, rels []*plan.Release) error {
	if !a.cfg.Commit.IsPushEnabled() || a.receipts == nil {
		return nil
	}
	currentHead, err := a.git.HeadSHA(ctx)
	if err != nil {
		return err
	}
	for _, rel := range rels {
		receipt, isHeld := a.receipts.findHeld(rel.TagName())
		if !isHeld {
			return fmt.Errorf("release %s has no receipt for atomic finalization", rel.TagName())
		}
		prepared, isHeld, err := a.git.ReadPreparedRelease(ctx, rel.TagName())
		if err != nil || !isHeld {
			return fmt.Errorf("release %s has no readable prepared finalization: %w", rel.TagName(), err)
		}
		original, isHeld := a.receipts.preparedFor(rel.TagName())
		if !isHeld || prepared != original || prepared.ReceiptObject != receipt.Object {
			return fmt.Errorf("prepared release %s differs from the recorded receipt and target", rel.TagName())
		}
		reachable, err := a.git.IsAncestor(ctx, prepared.BranchHead, currentHead)
		if err != nil || !reachable {
			return fmt.Errorf("prepared release %s is not on the branch being pushed: %w", rel.TagName(), err)
		}
		target, err := a.git.ResolveCommit(ctx, pinnedPlanningTagRefPrefixText+rel.TagName())
		if err != nil || target != original.TagTarget {
			return fmt.Errorf("tag %s differs from its prepared target: %w", rel.TagName(),
				errors.Join(err, release.ErrTagAtOtherCommit))
		}
	}
	return nil
}

// pushRelease pushes the release commit and its tags, bracketed by beforePush
// and afterPush, and returns the commit the records name when a rejected push
// had to be recovered by a merge (empty otherwise).
func (a *App) pushRelease(ctx context.Context, fin finalizer, rc releaseCommit) (released string) {
	fin.run(beforePushRecordingHook, a.cfg.Run.BeforePush)
	report, err := a.pushFinalized(ctx, fin.remote, rc.rels, rc.pushTags)
	if errors.Is(err, gitx.ErrRejected) {
		// Somebody pushed to the branch while this run was working. The
		// release still owes its commit and tags, and the way to deliver
		// them is to join what landed with what this run made.
		report, released, err = a.mergeAndPush(ctx, fin, rc.rels, rc.tags, rc.pushTags)
	}
	a.reportPush(report, fin.remote)
	a.recordRecordConflicts(fin.crit, report, fin.remote)
	if err != nil {
		// The commit and the tags are local records already; the remote
		// copy is what is missing, and the operator pushes it, because a
		// later run from this checkout finds the version recorded and sends
		// nothing. The GitHub releases below still go out — they document the release, and
		// withholding them would lose the second record too.
		fin.crit.record(a.log, plan.CodePushFailed, err, "push failed",
			logger.Str("remote", gitx.RedactURL(fin.remote)),
		)
	} else {
		logbridge.FromZerolog(a.log).Info("pushed release commit and tags",
			logger.Str("remote", gitx.RedactURL(fin.remote)),
			logger.Strs("tags", gitx.ReleaseRefNames(rc.pushTags)),
		)
		a.consumeReceipts(ctx, fin.remote, rc.rels, report)
		fin.run("afterPush", a.cfg.Run.AfterPush)
	}
	return released
}

// recordGitHubReleases creates the GitHub releases of the published packages,
// stamped with the release commit.
func (a *App) recordGitHubReleases(ctx context.Context, fin finalizer, rels []*plan.Release, released string) {
	// The releases document the exact release commit and tag in their
	// body, whether or not they were pushed; with push enabled the tag is
	// additionally pinned to the commit via target_commitish (only then
	// does the SHA exist on the remote). Every resolved releaser gets the
	// stamp: the dispatch routes each package to one of them.
	sha, shaErr := released, error(nil)
	if sha == "" {
		sha, shaErr = a.git.HeadSHA(ctx)
	}
	if shaErr != nil {
		logbridge.FromZerolog(a.log).Warn("cannot resolve HEAD, github releases will omit the commit",
			logger.Err(shaErr),
		)
	} else {
		for _, gh := range fin.gh.all {
			gh.CommitSHA = sha
			if a.cfg.Commit.IsPushEnabled() {
				gh.TargetCommitish = sha
			}
		}
	}
	for _, rel := range rels {
		if err := fin.gh.Record(ctx, rel); err != nil {
			fin.crit.record(a.log, plan.CodeRecordFailed, err, "github release failed",
				logger.Str("package", rel.Pkg.Name),
			)
		}
	}
}

// mergeAndPush recovers a push the remote refused because the branch moved
// under this run, which is what commits landed by another clone look like from
// here.
//
// Nothing this run made is rewritten. The release commit keeps its identity
// and its tags keep naming it, so the tagged tree is still the one the release
// recorded: its changelog entries and its version rewrites are inside it, and
// a consumer resolving the tag gets what the release published. All that
// changes is the branch's tip, which becomes a merge of the release commit and
// what arrived, so both are on the branch.
//
// The commits that arrived were not in this run's plan and do not enter it.
// They are outside the tag's ancestry, which is exactly where they belong: the
// next run plans them and releases them on their own terms.
//
// The merge and the push are attempted up to mergeAttempts times, because the
// window this recovers from is still open while it recovers: another clone can
// land a commit between the fetch and the retry, and answering that with a
// failed release would be the very outcome this exists to prevent. The loop is
// here rather than at the caller because the release commit has to be read
// once, before the first merge; afterwards HEAD is a merge and reading it
// again would name the wrong commit.
//
// The warning is the point of the whole recovery. The branch the release went
// out on is not the branch the run was planned against, and nobody reading
// afterwards should have to work that out from the commit graph.
//
// It answers the release commit as well as the push report, because the caller
// cannot read it off HEAD afterwards: HEAD is the merge by then, and the
// records this run still has to write are about the commit underneath it.
func (a *App) mergeAndPush(ctx context.Context, fin finalizer, rels []*plan.Release,
	tags []string, pushTags []gitx.ReleaseRef) (gitx.PushReport, string, error) {
	// A release that pushes has a checked-out branch: checkPushBranch
	// refused a detached HEAD before the run began.
	branch, err := a.git.CurrentBranch(ctx)
	if err != nil {
		return gitx.PushReport{}, "", err
	}
	// Read before the merge, because afterwards HEAD is the merge itself and
	// the release commit is only its first parent.
	release, err := a.git.HeadSHA(ctx)
	if err != nil {
		return gitx.PushReport{}, "", err
	}
	if err := a.refuseRepublishing(ctx, fin.remote, rels); err != nil {
		return gitx.PushReport{}, release, err
	}

	var report gitx.PushReport
	for attempt := 1; ; attempt++ {
		err := a.git.MergeRemote(ctx, fin.remote, branch, mergeMessage(fin.remote, branch, release, tags))
		var conflict *gitx.MergeConflict
		switch {
		case errors.As(err, &conflict):
			if err := a.settleConflict(ctx, fin, rels, branch, conflict.Paths); err != nil {
				return report, release, err
			}
		case err != nil:
			return report, release, fmt.Errorf(
				"commits landed on %s/%s during the release and could not be merged with it: %w",
				gitx.RedactURL(fin.remote), branch, err)
		}
		logbridge.FromZerolog(a.log).Warn("pulled the branch during the release to sync changes that landed while it ran; "+
			"the release tags point at the tree that was planned and the release commit was merged on top",
			logger.Str("code", plan.CodePushMerged),
			logger.Str("remote", gitx.RedactURL(fin.remote)),
			logger.Str("branch", branch),
			logger.Int("attempt", attempt),
		)
		report, err = a.pushFinalized(ctx, fin.remote, rels, pushTags)
		if !errors.Is(err, gitx.ErrRejected) || attempt >= mergeAttempts {
			return report, release, err
		}
		// Somebody landed another commit while this was merging the last one.
		// Round again, on the tip that now exists.
		if log := appLogAt(a.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug("the branch moved again during the recovery; merging what arrived and pushing once more",
				logger.Str("remote", gitx.RedactURL(fin.remote)),
				logger.Str("branch", branch),
				logger.Int("attempt", attempt),
			)
		}
	}
}

// settleConflict finishes a recovery merge that stopped on content, so that a
// release which has already published still reaches the remote.
//
// Three things happen, and none of them may be skipped. This side of every
// conflicting path wins, because this side is the release: a tree that was
// planned, built, published and tagged, and the tag already names it, so
// taking the other side would publish content the release never saw. The
// other side is pushed to a branch of its own, so the work somebody else did
// stays readable rather than being quietly dropped on the floor. And both
// records say so, naming the files and that branch, because the one thing
// worse than a conflict is a conflict nobody was told about.
//
// What is left is a job for a person: two versions of the same content exist,
// one on the branch and one on the quarantine branch, and no rule dispat could
// follow decides which of them should survive.
//
// The note reaches the changelog through the merge commit, never through the
// release commit: that one is tagged, and a tag whose commit is amended is a
// tag that names nothing. The tagged tree therefore carries the entry without
// the note, which the documentation says out loud.
func (a *App) settleConflict(ctx context.Context, fin finalizer, rels []*plan.Release,
	branch string, paths []string) error {
	quarantine := conflictBranch(rels, time.Now())
	if err := a.git.ResolveOurs(ctx, paths); err != nil {
		return fmt.Errorf("settling the merge of %s/%s: %w", gitx.RedactURL(fin.remote), branch, err)
	}
	// Pushed before the merge is committed, so a name that cannot be taken
	// stops the run while the tree is still the one it can explain.
	if err := a.git.PushBranchAt(ctx, fin.remote, "FETCH_HEAD", quarantine); err != nil {
		return fmt.Errorf(
			"commits landed on %s/%s during the release and conflicted with it, and the branch "+
				"that would have kept them could not be pushed: %w", gitx.RedactURL(fin.remote), branch, err)
	}
	note := conflictNote(fin.remote, quarantine, paths)
	for _, rel := range rels {
		path, noted, err := changelog.NoteEntry(rel, note)
		if err != nil {
			return fmt.Errorf("noting the conflict in %s's changelog: %w", rel.Pkg.Name, err)
		}
		if !noted {
			continue
		}
		if err := a.git.StageFile(ctx, path); err != nil {
			return fmt.Errorf("staging %s: %w", path, err)
		}
	}
	if err := a.git.CommitMerge(ctx); err != nil {
		return fmt.Errorf("committing the settled merge of %s/%s: %w", gitx.RedactURL(fin.remote), branch, err)
	}
	// The GitHub releases are created after the push, so they can still carry
	// it; the changelog could not wait, because it has to be in the tree the
	// merge commits.
	if fin.gh != nil {
		for _, gh := range fin.gh.all {
			gh.Note = "### Note\n\n" + note + "\n"
		}
	}
	logbridge.FromZerolog(a.log).Warn("commits landed on the branch during the release and changed the same content; "+
		"this release's side was kept and theirs was pushed to a branch of its own to be reconciled",
		logger.Str("code", plan.CodePushConflicted),
		logger.Str("remote", gitx.RedactURL(fin.remote)),
		logger.Str("branch", branch),
		logger.Strs("paths", paths),
		logger.Str("keptAt", quarantine),
	)
	return nil
}

// conflictNote is the sentence both records carry.
func conflictNote(remote, quarantine string, paths []string) string {
	return fmt.Sprintf(
		"Commits landed on %s while this release ran and changed %s, which this release "+
			"changed too. This release's version of those files is what was published; the other "+
			"side is kept on the branch %s, to be reconciled.",
		gitx.RedactURL(remote), strings.Join(paths, ", "), quarantine)
}

// conflictBranch names the branch the other side of a conflict is kept on:
// what this leg released, then when, under a prefix that says what the branch
// is for.
//
// Deterministic in its releases, which is what makes it readable, and unique
// in its timestamp, which is what makes it safe. The releases are taken in the
// leg's own order rather than sorted, so the name reads the way the release
// itself does.
func conflictBranch(rels []*plan.Release, now time.Time) string {
	parts := make([]string, 0, len(rels)*2+1)
	for _, rel := range rels {
		parts = append(parts, rel.Pkg.Name, rel.Next.String())
	}
	parts = append(parts, now.UTC().Format("20060102-150405"))
	name := "release-conflicts/" + strings.Join(parts, "-")
	if err := gitx.ValidRefName(name); err != nil {
		// A package named something git will not take in a ref. The timestamp
		// alone still identifies the run, and a branch nobody can push is
		// worse than one nobody can guess.
		return "release-conflicts/" + now.UTC().Format("20060102-150405")
	}
	return name
}

// mergeAttempts bounds the recovery. Each round costs a fetch, a merge and a
// push, so a branch busy enough to lose three of them in a row is one where
// stopping and saying so beats spinning: what fails then is the push, with the
// release commit and its tags still local, which is the outcome the recovery
// was already prepared to report.
const mergeAttempts = 3

// refuseRepublishing stops recovery from moving a release tag already held
// by the remote. A matching immutable tag can complete receipt-backed work.
//
// A checkout whose tags are stale enough to have re-planned an already
// published version must not move that record. Receipt-backed finalization
// may instead finish when the remote tag names the prepared release commit.
//
// The release tags come from the releases rather than from the commit
// message's list, which leaves out any package that recorded itself through an
// exported commit. Aliases are deliberately not checked: a moving alias exists
// to be moved, and moving it is what every release does.
func (a *App) refuseRepublishing(ctx context.Context, remote string, rels []*plan.Release) error {
	existing, err := a.git.RemoteTags(ctx, remote)
	if err != nil {
		return fmt.Errorf("reading %s's tags before pushing the release again: %w", gitx.RedactURL(remote), err)
	}
	for _, rel := range rels {
		tag := rel.TagName()
		if existing[tag] {
			if a.receipts != nil {
				if _, held := a.receipts.findHeld(tag); held {
					local, localErr := a.git.ResolveCommit(ctx, pinnedPlanningTagRefPrefixText+tag)
					stored, remoteErr := a.git.RemoteTagCommit(ctx, remote, tag)
					if localErr != nil || remoteErr != nil {
						return fmt.Errorf("checking %s before finishing its receipt: %w", tag,
							errors.Join(localErr, remoteErr))
					}
					if stored == "" {
						return fmt.Errorf("checking %s before finishing its receipt: tag disappeared", tag)
					}
					if stored == local {
						continue
					}
				}
			}
			return fmt.Errorf(
				"commits landed on %s during the release, and %s already carries %s: "+
					"this checkout planned a version that is already published, "+
					"so pushing again would move a released tag. Pull and run again",
				gitx.RedactURL(remote), gitx.RedactURL(remote), tag)
		}
	}
	return nil
}

// mergeMessage is what the recovery's merge commit says.
//
// A chore(release) subject on purpose. "release" is a nonPackageScope by
// default, the same exemption the release commit above it relies on, so the
// next run reads this commit as naming no package rather than as a change to
// every folder the merge touched. The body names the release commit and the
// tags, because a merge nobody can attribute is a merge nobody can audit.
func mergeMessage(remote, branch, release string, tags []string) string {
	short := shortCommit(release)
	// The remote is written into a commit message and, through conflictNote,
	// into a changelog: both are durable, so the credentials a URL remote may
	// carry come out here exactly as they do in a log line.
	safe := gitx.RedactURL(remote)
	return fmt.Sprintf(
		"chore(release): merge %s/%s into the release commit\n\n"+
			"Commits landed on %s/%s while the release ran, so the release\n"+
			"commit %s was merged with them rather than replaced. The tags this\n"+
			"release wrote (%s) still name that commit, so the commits\n"+
			"that arrived are outside the release and belong to the next run.\n",
		safe, branch, safe, branch, short, strings.Join(tags, ", "))
}

// reportPush logs what the push did about tag names the remote already
// carried. Both push sites report it identically, because the distinction
// matters to whoever reads the log: a skipped record means the remote already
// held this exact release, a replaced name means a moving alias was
// re-pointed.
func (a *App) reportPush(report gitx.PushReport, remote string) {
	for _, tag := range report.Skipped {
		logbridge.FromZerolog(a.log).Warn("tag already exists on the remote at this release's commit, skipped",
			logger.Str("code", plan.CodeTagExists),
			logger.Str("tag", tag),
			logger.Str("remote", gitx.RedactURL(remote)),
		)
	}
	for _, tag := range report.Replaced {
		logbridge.FromZerolog(a.log).Warn("moving alias re-pointed on the remote",
			logger.Str("tag", tag),
			logger.Str("remote", gitx.RedactURL(remote)),
		)
	}
}

// recordRecordConflicts reports every release record the remote holds at
// another commit than this run's.
//
// It is the remote half of the refusal CreateReleaseTag already makes locally,
// under the same code, because it is the same fact: one version named at two
// commits, which nothing but a person can resolve. The tag is left where the
// remote has it and the package keeps its published status, since the publish
// itself succeeded; what failed is this run's attempt to record it, and a run
// that cannot record what it published exits non-zero.
func (a *App) recordRecordConflicts(crit *criticals, report gitx.PushReport, remote string) {
	for _, conflict := range report.Conflicts {
		err := fmt.Errorf("%w: %s on %s is at %s, and this release's tag is not",
			release.ErrTagAtOtherCommit, conflict.Name, gitx.RedactURL(remote), conflict.Commit)
		crit.record(a.log, release.TagFailureCode(err), err, "the remote holds this release at another commit",
			logger.Str("tag", conflict.Name),
			logger.Str("remote", gitx.RedactURL(remote)),
		)
	}
}

// appendIncludeDirs appends the commit.include paths onto the staging list:
// the shared artifacts regenerated outside every package folder (a workspace
// lockfile a syncLock rewrote, say) belong in the same release commit as the
// package folders. A configured path that does not exist is not staged —
// `git add` would refuse an empty pathspec — and is warned about (W227),
// because a typo'd path would otherwise cost the commit its artifact in
// silence, on every release, until a human noticed the file missing.
func (a *App) appendIncludeDirs(dirs []string, include []string) []string {
	for _, p := range include {
		full := filepath.Join(a.root, filepath.FromSlash(p))
		if _, err := os.Stat(full); err != nil {
			logbridge.FromZerolog(a.log).Warn("commit.include path does not exist, not staged",
				logger.Str("code", plan.CodeCommitIncludeMissing),
				logger.Str("path", p),
			)
			continue
		}
		dirs = append(dirs, full)
	}
	return dirs
}

// defaultCommitMessageFormat is the release commit's message template when
// commit.messageFormat is unset. Its "release" scope is what nonPackageScopes
// exempts by default, so the commit does not poison the next run.
const defaultCommitMessageFormat = "chore(release): {tags}"

// renderCommitMessage substitutes {tags} and {packages} placeholders.
func renderCommitMessage(format string, pkgs, tags []string) string {
	if format == "" {
		format = defaultCommitMessageFormat
	}
	msg := strings.ReplaceAll(format, "{tags}", strings.Join(tags, ", "))
	return strings.ReplaceAll(msg, "{packages}", strings.Join(pkgs, ", "))
}
