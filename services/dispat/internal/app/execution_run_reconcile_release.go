package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/rs/zerolog"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	retainedReleaseMissingSecretReferenceErrorFormat      = "execution: prior release %s has no current signing secret reference"
	retainedReleaseSigningKeyUnavailableErrorFormat       = "execution: prior release signing key is unavailable: %w"
	retainedReleaseBootstrapUnauthenticErrorFormat        = "execution: retained release bootstrap is not authentic: %w"
	retainedReleaseBootstrapIdentityMismatchError         = "execution: retained release bootstrap differs from protected identity"
	retainedReleaseSelectionMismatchErrorFormat           = "execution: retained run is not a release: %w"
	retainedReleaseLedgerReadMismatchErrorFormat          = "execution: retained release ledger differs from journal: %w"
	retainedReleaseLedgerIdentityMismatchError            = "execution: retained release ledger differs from journal"
	retainedReleaseReplanFailureErrorFormat               = "execution: retained release cannot be independently replanned: %w"
	retainedReleaseRosterPolicyErrorFormat                = "execution: retained release policy differs from signed roster: %w"
	retainedReleaseOwnershipLostErrorFormat               = "execution: retained release lost protected first-node ownership: %w"
	retainedReleaseOwnershipLostError                     = "execution: retained release lost protected first-node ownership"
	retainedReleaseCleanupRejectsResultError              = "execution: completed release cleanup does not admit new results"
	retainedReleaseBrokerReplayErrorFormat                = "execution: retained release broker replay failed: %w"
	retainedReleaseDuplicateEffectErrorFormat             = "execution: repeated retained release effect %s"
	retainedReleaseEffectUnauthenticErrorFormat           = "execution: retained release effect %s is not authentic: %w"
	retainedReleaseEffectPlanMismatchErrorFormat          = "execution: retained release effect %s differs from pinned plan"
	retainedReleaseEffectRecordingModeMismatchErrorFormat = "execution: retained release effect %s recording mode differs from pinned policy"
	retainedReleaseRecordBlockedUnverifiedErrorFormat     = "execution: retained release effect %s has an unverified record-blocked publication"
	retainedReleaseDuplicateDeferredTagErrorFormat        = "execution: retained release tag %s has two successful deferred tasks"
	retainedReleaseDeferredTagReceiptMismatchErrorFormat  = "execution: deferred release tag %s differs from signed receipt and protected intent"
	retainedReleaseLocalTagReadErrorFormat                = "execution: retained local tag %s differs from signed effect: %w"
	retainedReleaseLocalTagMismatchErrorFormat            = "execution: retained local tag %s differs from signed effect"
	retainedReleaseLocalTargetReadErrorFormat             = "execution: retained local tag target %s differs from signed effect: %w"
	retainedReleaseLocalTargetMismatchErrorFormat         = "execution: retained local tag target %s differs from signed effect"
	retainedReleaseDestinationMissingErrorFormat          = "execution: retained pushed effect %s has no exact release destination"
	retainedReleaseTagReadErrorFormat                     = "execution: retained release tag %s differs from signed effect: %w"
	retainedReleaseTagMismatchErrorFormat                 = "execution: retained release tag %s differs from signed effect"
	retainedReleaseTargetReadErrorFormat                  = "execution: retained release target %s differs from signed effect: %w"
	retainedReleaseTargetMismatchErrorFormat              = "execution: retained release target %s differs from signed effect"
	retainedReleaseUnsafeRepositoryPathErrorFormat        = "execution: retained repository %s has an unsafe path"
	retainedReleaseEscapedRepositoryPathErrorFormat       = "execution: retained repository %s escaped its checkout"
	retainedReleaseMissingRepositoryErrorFormat           = "execution: retained repository %s is absent from pinned sources"
	retainedReleaseFinalityReadErrorFormat                = "execution: retained release finality cannot be read: %w"
	retainedReleaseFinalityGapError                       = "execution: retained release finality has a gap"
	retainedReleaseMissingNormalSealError                 = "execution: prior release has no normal signed run seal"
	retainedReleaseUnsealedRunErrorFormat                 = "%s: run %s has no signed seal%s; %s"
	retainedReleaseAbortedRunErrorFormat                  = "%s: run %s has an aborted seal with incomplete finality; %s"
	retainedReleaseOpenClaimClauseFormat                  = ", with an unsettled claim for task %q"
	retainedReleasePublicationClauseFormat                = ", with unknown destination outcome for publication task %q (see E228)"
	retainedReleasePublicationsClauseFormat               = ", with unknown destination outcomes for publication tasks %s (see E228)"
	retainedReleasePublicationTaskSeparator               = ", "
	retainedReleaseSinglePublicationCount                 = 1
	retainedReleaseUnsealedRunRemedy                      = "confirm that the run's work has stopped and settle every publication that may have started before returning its exact release lock; " +
		"see \"A run that stopped before its seal\" in the distributed execution guide"
	retainedReleaseCompletedAbortedSealMessage = "prior distributed run's aborted seal satisfies normal run finality"
)

// reconcileCompletedRelease retires a sealed generation with normal finality. It
// reconstructs the semantic plan and the effective task graph from retained
// immutable inputs before trusting the signed terminal feed. An unfinished
// native effect cannot be resumed by this cleanup path.
func (a *App) reconcileCompletedRelease(ctx context.Context,
	journal *firstRunJournal, identity firstRunIdentity) (err error) {
	opened, err := a.openRetainedRelease(ctx, journal, identity, false)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, opened.plan.close())
	}()
	localEffects, err := requireNormalRetainedSeal(ctx, opened.persist, opened.retained.Carrier.Tasks, a.log, identity.Run)
	if err != nil {
		return err
	}
	if err := a.verifyRetainedReleaseEffects(ctx, retainedReleaseEffectOptions{
		Identity:     identity,
		Binding:      opened.bootstrap.ChoreographyRunBinding,
		Mailbox:      opened.mailbox,
		Repositories: opened.bootstrap.PinnedInputs.Repositories,
		Plan:         opened.plan,
		Tasks:        opened.retained.Carrier.Tasks,
		Events:       localEffects,
	}); err != nil {
		return err
	}
	if err := a.recoverPriorRunNodeSlots(ctx, priorRunNodeSlotRecoveryOptions{
		Identity: identity,
		Roster:   opened.retained.Roster,
		Mailbox:  opened.mailbox,
		Signer:   opened.signer,
		Limits:   opened.limits,
	}); err != nil {
		return err
	}
	// The lock may already have been deleted when the process died. Exact
	// compare-and-delete accepts that absence, and refuses any foreign owner.
	if err := reconcileUnstartedReleaseLocksWithGit(ctx, identity, a.git); err != nil {
		return err
	}
	return journal.markCompleted()
}

type openedRetainedRelease struct {
	bootstrap execution.RunBootstrap
	retained  execution.RetainedChoreographyIdentity
	mailbox   *execution.GitMailbox
	persist   *execution.GitChoreographyPersist
	plan      *peerReleasePlan
	signer    *execution.Signer
	limits    execution.TransferLimits
}

func (a *App) openRetainedRelease(ctx context.Context, journal *firstRunJournal,
	identity firstRunIdentity, readOnly bool) (result *openedRetainedRelease, err error) {
	settings := a.cfg.Execution
	if settings == nil || settings.SecretEnv == retainedRunAbsentValueText {
		return nil, fmt.Errorf(retainedReleaseMissingSecretReferenceErrorFormat, identity.Run)
	}
	signer, err := execution.NewSigner(os.Getenv(settings.SecretEnv))
	if err != nil {
		return nil, fmt.Errorf(retainedReleaseSigningKeyUnavailableErrorFormat, err)
	}
	limits := formatTransferLimits(settings)
	local := execution.NewGitMailbox(retainedRunAbsentValueText, a.git, signer, a.log)
	bootstrap, err := local.ReadChoreographyBootstrap(ctx, identity.BootstrapOID,
		int64(limits.MaxManifestBytes), limits.MaxPackBytes)
	if err != nil {
		return nil, fmt.Errorf(retainedReleaseBootstrapUnauthenticErrorFormat, err)
	}
	binding := bootstrap.ChoreographyRunBinding
	if !execution.DistributionMode(bootstrap.Mode).IsValid() || binding.Run != identity.Run ||
		binding.Generation != identity.Generation ||
		bootstrap.ReturnEndpoint != identity.Endpoint ||
		bootstrap.ReturnCertSHA256 != identity.CertPin {
		return nil, fmt.Errorf(retainedReleaseBootstrapIdentityMismatchError)
	}
	if _, err := decodePinnedReleaseSelection(bootstrap.PinnedInputs.Selection); err != nil {
		return nil, fmt.Errorf(retainedReleaseSelectionMismatchErrorFormat, err)
	}
	mailbox := execution.NewGitMailbox(bootstrap.CoordinationEndpoint, a.git, signer, a.log)
	retained, err := execution.ReadRetainedChoreographyIdentity(ctx,
		execution.RetainedChoreographyFeedOptions{Mailbox: mailbox, Binding: binding,
			BootstrapOID: identity.BootstrapOID, MaxDocumentBytes: int64(limits.MaxManifestBytes),
			MaxTagBytes: limits.MaxPackBytes})
	if err != nil {
		return nil, fmt.Errorf(retainedReleaseLedgerReadMismatchErrorFormat, err)
	}
	if retained.Ledger.OID != identity.LedgerRootOID {
		return nil, fmt.Errorf(retainedReleaseLedgerIdentityMismatchError)
	}
	ledger, roster := retained.Ledger, retained.Roster
	sources := make(map[string]string, len(bootstrap.PinnedInputs.Repositories))
	for _, source := range bootstrap.PinnedInputs.Repositories {
		sources[source.Name] = mailbox.ObjectStoreDir()
	}
	private, err := recomputePeerReleasePlan(ctx, peerReleasePlanningOptions{
		Inputs: bootstrap.PinnedInputs, Binding: binding, SourceDirs: sources,
		SemanticGraphDigest: retained.Carrier.SemanticGraphDigest,
		MaxPackBytes:        limits.MaxPackBytes, Log: a.log, Clock: a.clk,
	})
	if err != nil {
		return nil, fmt.Errorf(retainedReleaseReplanFailureErrorFormat, err)
	}
	defer func() {
		if result == nil {
			err = errors.Join(err, private.close())
		}
	}()
	recomputedSpecs, err := private.interpretedReleaseSpecs(roster)
	if err != nil {
		return nil, fmt.Errorf(retainedReleaseRosterPolicyErrorFormat, err)
	}
	applyChoreographyRetrySafety(recomputedSpecs, bootstrap.JoinPolicy.RetryAfterUncertainAttempt)
	applyChoreographyAttemptLimit(recomputedSpecs, bootstrap.JoinPolicy)
	if err := bindSignedInputIdentity(bootstrap, recomputedSpecs); err != nil {
		return nil, err
	}
	if bootstrap.Mode == hybridModeName {
		if err := execution.BindChoreographyHybridPolicy(execution.ChoreographyLogicalGraphInventory{
			Binding: binding, SemanticGraphDigest: retained.Carrier.SemanticGraphDigest, Tasks: recomputedSpecs,
		}, &bootstrap.PinnedInputs); err != nil {
			return nil, err
		}
	}
	specs := retained.Carrier.Tasks
	if err := verifyRetainedChoreographyPolicy(retainedChoreographyPolicyOptions{
		RecomputedTasks:    recomputedSpecs,
		SignedTasks:        specs,
		RecomputedPackages: releaseChoreographyPackagePolicies(private.compiled),
		SignedPackages:     retained.Carrier.PackagePolicies,
	}); err != nil {
		return nil, err
	}
	verifyFirst := func(context.Context) error {
		if readOnly {
			return fmt.Errorf(retirementFeedWriteRefused)
		}
		loaded, readErr := journal.read()
		if readErr != nil {
			return fmt.Errorf(retainedReleaseOwnershipLostErrorFormat, readErr)
		}
		if journal.lock == nil || journal.gate == nil ||
			loaded.Run != identity.Run || loaded.Generation != identity.Generation ||
			loaded.BootstrapOID != identity.BootstrapOID ||
			loaded.LedgerRootOID != identity.LedgerRootOID {
			return fmt.Errorf(retainedReleaseOwnershipLostError)
		}
		return nil
	}
	persist, err := execution.NewGitChoreographyPersist(execution.GitChoreographyOptions{
		Binding: binding, Mailbox: mailbox, VerifyFirst: verifyFirst,
		VerifyResult: func(context.Context, execution.ChoreographyResultProposal,
			execution.Result, *gitx.LocalGitx) error {
			return fmt.Errorf(retainedReleaseCleanupRejectsResultError)
		},
		MaxPackBytes: limits.MaxPackBytes, Ledger: ledger,
		BootstrapOID: identity.BootstrapOID, GraphRootOID: retained.GraphRootOID,
		InitializationCompleteOID: retained.InitializationCompleteOID,
		ReturnEndpoint:            bootstrap.ReturnEndpoint, ReturnCertSHA256: bootstrap.ReturnCertSHA256,
		JoinPolicy: bootstrap.JoinPolicy, AlgorithmVersion: bootstrap.AlgorithmVersion,
		BootstrapProtocol: bootstrap.Protocol,
		Tasks:             specs, Templates: retained.Carrier.Templates,
	})
	if err != nil {
		return nil, err
	}
	nodes := make(map[string]int, len(roster.Nodes))
	first := retainedRunAbsentValueText
	for _, node := range roster.Nodes {
		nodes[node.Name] = node.Capacity
		if node.First {
			first = node.Name
		}
	}
	budgets := make(map[string]int, len(roster.Budgets))
	for _, budget := range roster.Budgets {
		budgets[budget.Name] = budget.Capacity
	}
	var replay execution.ChoreographyPersistable = persist
	if readOnly {
		replay = retirementReplay{persist}
	}
	if _, err := execution.RecoverFirstNodeBroker(ctx, execution.FirstNodeBrokerOptions{
		Binding: binding, GraphRootOID: retained.GraphRootOID,
		InitialMembershipEpochOID: retained.InitializationCompleteOID,
		JoinPolicy:                bootstrap.JoinPolicy, FirstNode: first,
		Tasks: specs, Templates: retained.Carrier.Templates, Members: roster.Nodes,
		NodeCapacity: nodes, Budgets: budgets, ClaimsAhead: bootstrap.ClaimsAhead,
		CancelResponseDuration: config.ResolveExecutionDurations(a.cfg.Execution).Cancel,
		Clock:                  a.clk,
		OutcomePolicy:          private.compiled.NewOutcomeEvaluator(), Persist: replay,
	}); err != nil {
		return nil, fmt.Errorf(retainedReleaseBrokerReplayErrorFormat, err)
	}
	return &openedRetainedRelease{
		bootstrap: bootstrap, retained: retained, mailbox: mailbox, persist: persist,
		plan: private, signer: signer, limits: limits,
	}, nil
}

type retainedReleaseEffectOptions struct {
	Identity     firstRunIdentity
	Binding      execution.ChoreographyRunBinding
	Mailbox      *execution.GitMailbox
	Repositories []execution.AssignmentRepository
	Plan         *peerReleasePlan
	Tasks        []execution.ChoreographyTaskSpec
	Events       []execution.ChoreographyEvent
}

// verifyRetainedReleaseEffects compares each successful signed native record
// with the exact destination held in this run's write-ahead lock journal.
// A receipt ref may have been removed after the durable release tag landed;
// the tag's live object and peeled target are the surviving native record.
func (a *App) verifyRetainedReleaseEffects(ctx context.Context, options retainedReleaseEffectOptions) error {
	identity, binding, mailbox, repositories := options.Identity, options.Binding, options.Mailbox, options.Repositories
	private, specs, events := options.Plan, options.Tasks, options.Events
	byTask := make(map[string]execution.ChoreographyTaskSpec, len(specs))
	for _, spec := range specs {
		byTask[spec.Task] = spec
	}
	seen := make(map[string]bool, len(events))
	deferred := make(map[string]bool)
	for _, event := range events {
		spec := byTask[event.Task]
		if !spec.LocalAuthority {
			continue
		}
		if seen[event.Task] {
			return fmt.Errorf(retainedReleaseDuplicateEffectErrorFormat, event.Task)
		}
		seen[event.Task] = retainedReleaseObservedEffectState
		outcome, err := mailbox.ReadChoreographyLocalOutcome(ctx, binding, event, spec)
		if err != nil {
			return fmt.Errorf(retainedReleaseEffectUnauthenticErrorFormat, event.Task, err)
		}
		evidence := outcome.EffectEvidence
		rel := private.plan.Releases[spec.Package]
		if rel == nil || rel.Pkg == nil || evidence.Repository != rel.Pkg.Repository ||
			evidence.Package != rel.Pkg.Name || evidence.Tag != rel.TagName() ||
			evidence.Version != rel.Next.String() || evidence.PlanDigest != binding.PlanDigest {
			return fmt.Errorf(retainedReleaseEffectPlanMismatchErrorFormat, event.Task)
		}
		commit, err := private.app.releaseCommitConfig(evidence.Repository)
		if err != nil {
			return err
		}
		mode := releaseRecordingMode(commit)
		isDeferred := private.app.workspace == nil && commit.IsEnabled() &&
			(spec.Kind == retainedRunPublishStageName || spec.Kind == retainedRunRecordStageName)
		if isDeferred {
			mode = releaseEffectDeferredFinalizeMode
		}
		if evidence.RecordingMode != mode {
			return fmt.Errorf(retainedReleaseEffectRecordingModeMismatchErrorFormat, event.Task)
		}
		if outcome.PackageOutcome == string(release.OutcomeRecordBlocked) {
			// A publish can have reached the destination before its record was
			// blocked. This failed observation carries no complete receipt, so
			// cleanup cannot prove which native effect a later run would see.
			return fmt.Errorf(retainedReleaseRecordBlockedUnverifiedErrorFormat, event.Task)
		}
		if !outcome.Succeeded {
			continue
		}
		if isDeferred {
			if deferred[evidence.Tag] {
				return fmt.Errorf(retainedReleaseDuplicateDeferredTagErrorFormat, evidence.Tag)
			}
			deferred[evidence.Tag] = retainedReleaseObservedEffectState
			intent, prepared := identity.DeferredTags[evidence.Tag]
			if !prepared || intent.Tag != evidence.Tag ||
				(commit.IsPushEnabled() && (evidence.ReceiptObject == retainedRunAbsentValueText ||
					evidence.ReceiptCommit == retainedRunAbsentValueText || intent.ReceiptObject != evidence.ReceiptObject ||
					intent.ReceiptCommit != evidence.ReceiptCommit)) ||
				(!commit.IsPushEnabled() && (evidence.ReceiptObject != retainedRunAbsentValueText || evidence.ReceiptCommit != retainedRunAbsentValueText)) {
				return fmt.Errorf(retainedReleaseDeferredTagReceiptMismatchErrorFormat, evidence.Tag)
			}
			continue
		}
		if evidence.RecordingMode == retainedRunLocalRecordingModeName {
			// A local-only tag is never checked through a possibly changed
			// remote alias. Its checkout is the exact retained repository path.
			path, err := pinnedLiveRepositoryPath(a.root, repositories, evidence.Repository)
			if err != nil {
				return err
			}
			git := &gitx.LocalGitx{Dir: path, Log: a.log}
			object, err := git.TagObject(ctx, evidence.Tag)
			if err != nil {
				return fmt.Errorf(retainedReleaseLocalTagReadErrorFormat, evidence.Tag, err)
			}
			if object == retainedRunAbsentValueText || object != evidence.TagObject {
				return fmt.Errorf(retainedReleaseLocalTagMismatchErrorFormat, evidence.Tag)
			}
			target, err := git.ResolveCommit(ctx, evidence.Tag)
			if err != nil {
				return fmt.Errorf(retainedReleaseLocalTargetReadErrorFormat, evidence.Tag, err)
			}
			if target != evidence.TagTarget {
				return fmt.Errorf(retainedReleaseLocalTargetMismatchErrorFormat, evidence.Tag)
			}
			continue
		}
		prepared, ok := identity.PreparedLocks[evidence.Repository]
		if !ok || prepared.Remote == retainedRunAbsentValueText || prepared.Run != identity.Run {
			return fmt.Errorf(retainedReleaseDestinationMissingErrorFormat, event.Task)
		}
		object, err := a.git.RemoteTagObject(ctx, prepared.Remote, evidence.Tag)
		if err != nil {
			return fmt.Errorf(retainedReleaseTagReadErrorFormat, evidence.Tag, err)
		}
		if object == retainedRunAbsentValueText || evidence.TagObject != retainedRunAbsentValueText && object != evidence.TagObject {
			return fmt.Errorf(retainedReleaseTagMismatchErrorFormat, evidence.Tag)
		}
		target, err := a.git.RemoteTagCommit(ctx, prepared.Remote, evidence.Tag)
		want := evidence.TagTarget
		if want == retainedRunAbsentValueText {
			want = evidence.ReceiptCommit
		}
		if err != nil {
			return fmt.Errorf(retainedReleaseTargetReadErrorFormat, evidence.Tag, err)
		}
		if want == retainedRunAbsentValueText || target != want ||
			evidence.PreparedTarget != retainedRunAbsentValueText && target != evidence.PreparedTarget {
			return fmt.Errorf(retainedReleaseTargetMismatchErrorFormat, evidence.Tag)
		}
	}
	return a.verifyDeferredTagInventory(ctx, deferredTagInventoryCheck{
		Identity: identity, Expected: deferred,
		Push: private.app.cfg.Commit.IsPushEnabled()})
}

func pinnedLiveRepositoryPath(root string, repositories []execution.AssignmentRepository,
	name string) (string, error) {
	for _, repository := range repositories {
		if repository.Name != name {
			continue
		}
		if repository.Path != retainedRunAbsentValueText && !filepath.IsLocal(repository.Path) {
			return retainedRunAbsentValueText, fmt.Errorf(retainedReleaseUnsafeRepositoryPathErrorFormat, name)
		}
		base, err := filepath.EvalSymlinks(root)
		if err != nil {
			return retainedRunAbsentValueText, err
		}
		candidate, err := filepath.EvalSymlinks(filepath.Join(base, repository.Path))
		if err != nil {
			return retainedRunAbsentValueText, err
		}
		relative, err := filepath.Rel(base, candidate)
		if err != nil || relative == retainedRunParentDirectoryName || strings.HasPrefix(relative, retainedRunParentDirectoryName+string(filepath.Separator)) {
			return retainedRunAbsentValueText, fmt.Errorf(retainedReleaseEscapedRepositoryPathErrorFormat, name)
		}
		return candidate, nil
	}
	return retainedRunAbsentValueText, fmt.Errorf(retainedReleaseMissingRepositoryErrorFormat, name)
}

// requireNormalRetainedSeal returns the local terminals of a signed run
// with normal finality, including an aborted seal over a complete history.
// The caller still verifies native effects before retiring the run.
func requireNormalRetainedSeal(ctx context.Context, persist *execution.GitChoreographyPersist,
	tasks []execution.ChoreographyTaskSpec, log zerolog.Logger, run string) ([]execution.ChoreographyEvent, error) {
	var cursor execution.ChoreographyEventCursor
	var last execution.ChoreographyEvent
	var local []execution.ChoreographyEvent
	openClaims := make(retainedReleaseClaims)
	for {
		page, err := persist.ReadEvents(ctx, cursor, retainedRunEventPageSizeCount)
		if err != nil {
			return nil, fmt.Errorf(retainedReleaseFinalityReadErrorFormat, err)
		}
		if len(page.Events) == retainedRunNoEntriesCount && page.More || page.Cursor.Sequence < cursor.Sequence ||
			page.Cursor.Sequence != cursor.Sequence+uint64(len(page.Events)) {
			return nil, fmt.Errorf(retainedReleaseFinalityGapError)
		}
		if len(page.Events) != retainedRunNoEntriesCount {
			last = page.Events[len(page.Events)-retainedRunLastEventOffsetCount]
			for _, event := range page.Events {
				if event.Kind == execution.ChoreographyTerminal && event.ResultReceiptOID == retainedRunAbsentValueText {
					local = append(local, event)
				}
				openClaims.apply(event)
			}
		}
		cursor = page.Cursor
		if !page.More {
			if cursor != page.Head || last.Sequence != cursor.Sequence {
				return nil, fmt.Errorf(retainedReleaseMissingNormalSealError)
			}
			if last.Kind != execution.ChoreographyRunSealed {
				return nil, fmt.Errorf(retainedReleaseUnsealedRunErrorFormat, retainedReleaseMissingNormalSealError,
					run, openClaims.diagnostic(tasks), retainedReleaseUnsealedRunRemedy)
			}
			if last.Aborted {
				completed, err := persist.AbortedSealOfCompletedRun(ctx)
				if err != nil {
					return nil, fmt.Errorf(retainedReleaseFinalityReadErrorFormat, err)
				}
				if !completed {
					return nil, fmt.Errorf(retainedReleaseAbortedRunErrorFormat, retainedReleaseMissingNormalSealError,
						run, retainedReleaseUnsealedRunRemedy)
				}
				logbridge.FromZerolog(log).Info(retainedReleaseCompletedAbortedSealMessage,
					logger.Str(execution.ChoreographyRunLogField, run),
				)
			}
			return local, nil
		}
	}
}

type retainedReleaseClaimKey struct {
	task     string
	pickupID string
}

type retainedReleaseClaims map[retainedReleaseClaimKey]struct{}

// apply follows the seal's claim finality rules. A contact-lost pickup can
// remain open after a successor of the same task reaches its terminal.
func (claims retainedReleaseClaims) apply(event execution.ChoreographyEvent) {
	key := retainedReleaseClaimKey{task: event.Task, pickupID: event.PickupID}
	switch event.Kind {
	case execution.ChoreographyClaimAccepted:
		claims[key] = struct{}{}
	case execution.ChoreographyRetryReady, execution.ChoreographyPickupSettled,
		execution.ChoreographyTerminal, execution.ChoreographyBlocked:
		delete(claims, key)
	}
}

// diagnostic names every unresolved publication so unrelated unfinished
// work does not hide a destination the operator needs to check.
func (claims retainedReleaseClaims) diagnostic(tasks []execution.ChoreographyTaskSpec) string {
	openTasks := make(map[string]struct{}, len(claims))
	lowest := retainedRunAbsentValueText
	for claim := range claims {
		openTasks[claim.task] = struct{}{}
		if lowest == retainedRunAbsentValueText || claim.task < lowest {
			lowest = claim.task
		}
	}
	if lowest == retainedRunAbsentValueText {
		return retainedRunAbsentValueText
	}
	var publications []string
	for _, spec := range tasks {
		if _, open := openTasks[spec.Task]; open && spec.Kind == execution.KindPublish {
			publications = append(publications, spec.Task)
		}
	}
	switch len(publications) {
	case retainedRunNoEntriesCount:
		return fmt.Sprintf(retainedReleaseOpenClaimClauseFormat, lowest)
	case retainedReleaseSinglePublicationCount:
		return fmt.Sprintf(retainedReleasePublicationClauseFormat, publications[0])
	}
	slices.Sort(publications)
	for index := range publications {
		publications[index] = strconv.Quote(publications[index])
	}
	return fmt.Sprintf(retainedReleasePublicationsClauseFormat, strings.Join(publications, retainedReleasePublicationTaskSeparator))
}
