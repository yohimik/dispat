//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	reconcileRecoveryNode             = "first-node"
	reconcileRecoveryPeer             = "peer"
	reconcileRecoveryGeneration       = "saved-generation"
	reconcileRecoveryOtherGeneration  = "another-generation"
	reconcileRecoveryPlan             = "pinned-plan"
	reconcileRecoveryGraph            = "pinned-graph"
	reconcileRecoveryVirtualTask      = "core:prepare-gate"
	reconcileRecoveryScript           = "test"
	reconcileRecoverySemanticGraph    = "sweep-semantic-graph"
	reconcileRecoveryEnv              = "DISPAT_TEST_RECONCILE_KEY"
	reconcileRecoveryOtherSigner      = "fixture-of-another-run"
	reconcileRecoveryTag              = "dispat-release-lock-attempt-fixture"
	reconcileRecoveryLedgerDigit      = "b"
	reconcileRecoveryAuthorityDigit   = "a"
	reconcileRecoveryAuthorityLength  = 32
	reconcileRecoveryCapacity         = 2
	reconcileRecoveryWeight           = 1
	reconcileRecoveryAttempt          = 1
	reconcileRecoveryAdmissionSeconds = 60
	reconcileRecoveryHead             = "HEAD"
	reconcileRecoveryPlannedHead      = "HEAD^"
	reconcileRecoverySnapshotMessage  = "test: capture the planning snapshot"
	reconcileRecoveryCommitMessage    = "test: retain a planning source"
	reconcileRecoveryTask             = "core:publish"
	reconcileRecoveryControlTask      = "control:build"
	reconcileRecoveryControlRun       = "independent-run"
	reconcileRecoveryForeignEndpoint  = "file:///prior-mailbox"
	reconcileRecoveryMissingSecret    = "missing key reference"
	reconcileRecoveryEmptySecret      = "empty key"
	reconcileRecoveryWrongSecret      = "keys disagree"
	reconcileRecoveryWrongGeneration  = "generations disagree"
	reconcileRecoveryWrongSelection   = "signed selection names another command"
	reconcileRecoveryMissingLedger    = "canonical ledger unavailable"
	reconcileRecoveryLostDelete       = "lost reply without settled deletion"
	reconcileRecoveryBrokenRead       = "readback unavailable"
	reconcileRecoveryReadCalls        = 2
	reconcileRecoveryDeleteCalls      = 1
)

func TestPriorFirstRunRequiresExactSignedBootstrapBeforeRetirement(t *testing.T) {
	for _, kind := range []struct {
		command, missing, empty, unauthentic, mismatch, selection, ledger string
	}{
		{pinnedPlanningRunCommandName, priorSweepMissingSecretReferenceErrorFormat, priorSweepSigningKeyUnavailableErrorFormat,
			retainedSweepBootstrapUnauthenticErrorFormat, retainedSweepBootstrapIdentityMismatchError,
			retainedSweepSelectionMismatchErrorFormat, retainedSweepLedgerReadMismatchErrorFormat},
		{pinnedPlanningReleaseCommandName, retainedReleaseMissingSecretReferenceErrorFormat, retainedReleaseSigningKeyUnavailableErrorFormat,
			retainedReleaseBootstrapUnauthenticErrorFormat, retainedReleaseBootstrapIdentityMismatchError,
			retainedReleaseSelectionMismatchErrorFormat, retainedReleaseLedgerReadMismatchErrorFormat},
	} {
		t.Run(kind.command, func(t *testing.T) {
			for _, test := range []struct {
				name, expect string
			}{
				{reconcileRecoveryMissingSecret, kind.missing}, {reconcileRecoveryEmptySecret, kind.empty},
				{reconcileRecoveryWrongSecret, kind.unauthentic}, {reconcileRecoveryWrongGeneration, kind.mismatch},
				{reconcileRecoveryWrongSelection, kind.selection}, {reconcileRecoveryMissingLedger, kind.ledger},
			} {
				t.Run(test.name, func(t *testing.T) {
					fixture := newRetainedRecoveryFixture(t)
					command := kind.command
					if test.name == reconcileRecoveryWrongSelection {
						if command == pinnedPlanningRunCommandName {
							command = pinnedPlanningReleaseCommandName
						} else {
							command = pinnedPlanningRunCommandName
						}
					}
					bootstrap := fixture.bootstrap(t, command, reconcileRecoveryGraph)
					identity := fixture.armedIdentity(bootstrap.OID, runJournalErrorsOID(reconcileRecoveryLedgerDigit))
					if kind.command == pinnedPlanningReleaseCommandName {
						identity.PreparedLocks = fixture.preparedLock(t)
					}
					switch test.name {
					case reconcileRecoveryWrongGeneration:
						identity.Generation = reconcileRecoveryOtherGeneration
					case reconcileRecoveryMissingSecret:
						fixture.settings.Execution.SecretEnv = retainedRunAbsentValueText
					case reconcileRecoveryEmptySecret:
						t.Setenv(reconcileRecoveryEnv, retainedRunAbsentValueText)
					case reconcileRecoveryWrongSecret:
						t.Setenv(reconcileRecoveryEnv, reconcileRecoveryOtherSigner)
					}
					fixture.save(t, identity)

					err := fixture.cold().reconcilePriorFirstRun(t.Context())

					message, _, _ := strings.Cut(test.expect, "%")
					require.ErrorContains(t, err, strings.TrimSpace(message))
					fixture.requireRetained(t, identity)
				})
			}
		})
	}
}

func TestPriorSweepChecksSignedLedgerBeforeReplanning(t *testing.T) {
	fixture := newRetainedRecoveryFixture(t)
	ctx := t.Context()
	tasks := []execution.ChoreographyTaskSpec{{Task: reconcileRecoveryVirtualTask, Virtual: true}}
	binding := execution.ChoreographyRunBinding{Run: fixture.initial.Run, Generation: reconcileRecoveryGeneration,
		PlanDigest: reconcileRecoveryPlan}
	graph, err := execution.DigestChoreographyLogicalGraph(execution.ChoreographyLogicalGraphInventory{
		Binding: binding, AlgorithmVersion: execution.ChoreographyGraphAlgorithmVersion,
		SemanticGraphDigest: reconcileRecoverySemanticGraph, Tasks: tasks})
	require.NoError(t, err)
	bootstrap := fixture.bootstrap(t, pinnedPlanningRunCommandName, graph)
	local := execution.LocalNode{Name: reconcileRecoveryNode, Capacity: reconcileRecoveryCapacity,
		AuthorityID: strings.Repeat(reconcileRecoveryAuthorityDigit, reconcileRecoveryAuthorityLength)}
	coordinator := execution.NewCoordinator(binding.Run, binding.PlanDigest, binding.Generation, local, nil, nil,
		fixture.signer, execution.Timeouts{}, fixture.limits, zerolog.Nop())
	require.NoError(t, coordinator.SetCanonicalChoreographyMailbox(fixture.remote, fixture.mailbox))
	coordinator.Pool = execution.NewPool(nil, nil, local, zerolog.Nop())
	coordinator.BootstrapOID, coordinator.GraphDigest = bootstrap.OID, graph
	coordinator.Mode, coordinator.AlgorithmVersion, coordinator.JoinPolicy = bootstrap.Document.Mode,
		bootstrap.Document.AlgorithmVersion, bootstrap.Document.JoinPolicy
	coordinator.PinnedInputs = &bootstrap.Document.PinnedInputs
	initialized, err := coordinator.InitializeChoreographyTasks(ctx, execution.ChoreographyInitialization{
		BootstrapOID: bootstrap.OID, Tasks: tasks, SemanticGraphDigest: reconcileRecoverySemanticGraph,
		Budgets: []execution.ChoreographyRuntimeBudget{{Name: execution.ChoreographyBudgetBuild, Capacity: reconcileRecoveryCapacity}}})
	require.NoError(t, err)
	identity := fixture.armedIdentity(bootstrap.OID, runJournalErrorsOID(reconcileRecoveryLedgerDigit))
	fixture.save(t, identity)
	before := recordGit(t, fixture.remote, "rev-parse", initialized.Ledger.Branch)

	require.EqualError(t, fixture.cold().reconcilePriorFirstRun(ctx), retainedSweepLedgerIdentityMismatchError)
	fixture.requireRetained(t, identity)
	identity.LedgerRootOID = initialized.Ledger.OID
	fixture.save(t, identity)
	message, _, _ := strings.Cut(retainedSweepReplanFailureErrorFormat, "%")
	require.ErrorContains(t, fixture.cold().reconcilePriorFirstRun(ctx), strings.TrimSpace(message))
	fixture.requireRetained(t, identity)
	require.Equal(t, before, recordGit(t, fixture.remote, "rev-parse", initialized.Ledger.Branch))
}

func TestPriorRunRecoveryRequiresTheSignedPhysicalAuthorityAndItsExactSettlement(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	a := newTestApp(t.TempDir(), &config.File{}, zerolog.Nop())
	ctx := t.Context()
	options := priorRunNodeSlotRecoveryOptions{Identity: firstRunIdentity{Run: runJournalErrorsRun("a")},
		Roster: execution.ChoreographyRuntimeRoster{Nodes: []execution.ChoreographyRuntimeNode{{
			Name: reconcileRecoveryNode, Capacity: reconcileRecoveryCapacity,
			AuthorityID: strings.Repeat(reconcileRecoveryAuthorityDigit, reconcileRecoveryAuthorityLength),
		}}}}
	require.EqualError(t, a.recoverPriorRunNodeSlots(ctx, options), retainedFirstRosterMissingAuthorityError)
	options.Roster.Nodes[0].First = true
	require.EqualError(t, a.recoverPriorRunNodeSlots(ctx, options), retainedFirstAuthorityMismatchError)
	authority, err := openSharedNodeSlots(ctx, reconcileRecoveryNode, reconcileRecoveryCapacity)
	require.NoError(t, err)
	options.Roster.Nodes[0].AuthorityID = authority.AuthorityID()
	control, acquired, err := authority.TryReserve(ctx, execution.NodeSlotIntent{Run: reconcileRecoveryControlRun,
		Task: reconcileRecoveryControlTask, Attempt: reconcileRecoveryAttempt, Weight: reconcileRecoveryWeight})
	require.NoError(t, err)
	require.True(t, acquired)
	require.NoError(t, a.recoverPriorRunNodeSlots(ctx, options), "an unrelated run never prevents retirement")
	binding := execution.ChoreographyRunBinding{Run: options.Identity.Run, Generation: reconcileRecoveryGeneration,
		PlanDigest: reconcileRecoveryPlan, GraphDigest: reconcileRecoveryGraph}
	intent := execution.NodeSlotIntent{Run: binding.Run, Task: reconcileRecoveryTask, Attempt: reconcileRecoveryAttempt,
		Weight: reconcileRecoveryWeight, NativeRecovery: &execution.NodeSlotNativeRecoveryLocator{
			Binding: binding, Node: reconcileRecoveryNode, Kind: execution.KindPublish, CanonicalEndpoint: reconcileRecoveryForeignEndpoint,
			BootstrapOID: runJournalErrorsOID(reconcileRecoveryLedgerDigit), LedgerRootOID: runJournalErrorsOID(reconcileRecoveryAuthorityDigit),
		}}
	prior, acquired, err := authority.TryReserve(ctx, intent)
	require.NoError(t, err)
	require.True(t, acquired)

	message, _, _ := strings.Cut(retainedFirstCapacityAuthenticationErrorFormat, "%")
	require.ErrorContains(t, a.recoverPriorRunNodeSlots(ctx, options), strings.TrimSpace(message))
	held, err := authority.Held(ctx)
	require.NoError(t, err)
	require.ElementsMatch(t, []execution.NodeSlotLease{control, prior}, held)
	require.NoError(t, authority.ReleaseSettled(ctx, prior.ID, runJournalErrorsOID(reconcileRecoveryLedgerDigit)))
	intent.NativeRecovery = nil
	local, acquired, err := authority.TryReserve(ctx, intent)
	require.NoError(t, err)
	require.True(t, acquired)

	require.EqualError(t, a.recoverPriorRunNodeSlots(ctx, options),
		fmt.Sprintf(retainedFirstCapacityWithoutEvidenceErrorFormat, intent.Run, intent.Task))
	held, err = authority.Held(ctx)
	require.NoError(t, err)
	require.ElementsMatch(t, []execution.NodeSlotLease{control, local}, held)
}

type retainedRecoveryFixture struct {
	app      *App
	root     string
	remote   string
	journal  *firstRunJournal
	initial  firstRunIdentity
	settings *config.File
	signer   *execution.Signer
	limits   execution.TransferLimits
	mailbox  *execution.GitMailbox
}

type retainedRecoveryBootstrap struct {
	OID      string
	Document execution.RunBootstrap
}

func newRetainedRecoveryFixture(t *testing.T) retainedRecoveryFixture {
	t.Helper()
	root, remote := t.TempDir(), t.TempDir()
	fixtureGit(t, root, "init", "-q")
	fixtureGit(t, root, "config", "user.name", "Test")
	fixtureGit(t, root, "config", "user.email", "test@example.com")
	fixtureGit(t, root, "commit", "-q", "--allow-empty", "-m", reconcileRecoveryCommitMessage)
	fixtureGit(t, root, "commit", "-q", "--allow-empty", "-m", reconcileRecoverySnapshotMessage)
	fixtureGit(t, remote, "init", "--bare", "-q")
	settings := &config.File{Execution: &config.ExecutionConfig{SecretEnv: reconcileRecoveryEnv,
		Workers: []config.ExecutionWorkerConfig{{Name: reconcileRecoveryPeer}}}}
	first := newTestApp(root, settings, zerolog.Nop())
	first.startExecutionRun()
	require.NoError(t, first.prepareFirstRunIdentity(t.Context(), runJournalErrorsEndpoint, runJournalErrorsListen))
	journal := first.returnJournal
	t.Cleanup(func() { require.NoError(t, journal.close()) })
	initial, err := journal.read()
	require.NoError(t, err)
	t.Setenv(reconcileRecoveryEnv, t.Name())
	signer, err := execution.NewSigner(t.Name())
	require.NoError(t, err)
	return retainedRecoveryFixture{app: first, root: root, remote: remote, initial: initial, journal: journal,
		settings: settings, signer: signer, limits: formatTransferLimits(settings.Execution),
		mailbox: execution.NewGitMailbox(remote, first.git, signer, zerolog.Nop())}
}

func (f retainedRecoveryFixture) bootstrap(t *testing.T, command, graph string) retainedRecoveryBootstrap {
	t.Helper()
	var selection, options []byte
	var err error
	if command == pinnedPlanningRunCommandName {
		selection, options, err = f.app.pinnedSweepDocuments(reconcileRecoveryScript, RunOptions{}, nil)
	} else {
		selection, options, err = f.app.pinnedReleaseDocuments(ReleaseOptions{})
	}
	require.NoError(t, err)
	snapshot := recordGit(t, f.root, "rev-parse", reconcileRecoveryHead)
	planned := recordGit(t, f.root, "rev-parse", reconcileRecoveryPlannedHead)
	bootstrap := execution.RunBootstrap{Protocol: execution.ChoreographyProtocolVersion,
		ChoreographyRunBinding: execution.ChoreographyRunBinding{Run: f.initial.Run, Generation: reconcileRecoveryGeneration,
			PlanDigest: reconcileRecoveryPlan, GraphDigest: graph},
		Mode: string(execution.DistributionCompilation), AlgorithmVersion: execution.ChoreographyGraphAlgorithmVersion,
		CoordinationEndpoint: f.remote, ReturnEndpoint: f.initial.Endpoint, ReturnCertSHA256: f.initial.CertPin,
		JoinPolicy: execution.ChoreographyJoinPolicy{AdmissionDurationSeconds: reconcileRecoveryAdmissionSeconds,
			Authorized: []execution.ChoreographyAuthorizedNode{{Name: reconcileRecoveryNode, CoordinationEndpoint: f.remote}}},
		PinnedInputs: execution.PinnedRunInputs{Selection: selection, Options: options,
			Repositories: []execution.AssignmentRepository{{Snapshot: snapshot, PlannedHead: planned}}}}
	oid, err := f.mailbox.PrepareChoreographyBootstrap(t.Context(), execution.ChoreographyBootstrapOptions{
		Bootstrap: &bootstrap, MaxDocumentBytes: f.limits.MaxManifestBytes, MaxTagBytes: f.limits.MaxPackBytes})
	require.NoError(t, err)
	return retainedRecoveryBootstrap{OID: oid, Document: bootstrap}
}

func (f retainedRecoveryFixture) armedIdentity(bootstrap, ledger string) firstRunIdentity {
	identity := f.initial
	identity.BootstrapOID, identity.Generation, identity.LedgerRootOID = bootstrap, reconcileRecoveryGeneration, ledger
	identity.AdmissionState = firstRunAdmissionArmedState
	return identity
}

func (f retainedRecoveryFixture) save(t *testing.T, identity firstRunIdentity) {
	t.Helper()
	require.NoError(t, f.journal.close())
	gitDir, err := f.app.git.GitDir(t.Context())
	require.NoError(t, err)
	journal, err := openFirstRunJournal(gitDir, identity.Run)
	require.NoError(t, err)
	require.NoError(t, journal.write(identity))
	require.NoError(t, journal.close())
}

func (f retainedRecoveryFixture) cold() *App {
	return newTestApp(f.root, f.settings, zerolog.Nop())
}

func (f retainedRecoveryFixture) preparedLock(t *testing.T) map[string]release.PreparedLockIdentity {
	t.Helper()
	fixtureGit(t, f.root, "tag", "-a", reconcileRecoveryTag, "-m", reconcileRecoveryCommitMessage, reconcileRecoveryHead)
	fixtureGit(t, f.root, "push", f.remote, "refs/tags/"+reconcileRecoveryTag+":refs/tags/"+release.LockTagName)
	return map[string]release.PreparedLockIdentity{retainedRunAbsentValueText: {
		Run: f.initial.Run, Remote: f.remote, LocalTag: reconcileRecoveryTag,
		Object: recordGit(t, f.root, "rev-parse", "refs/tags/"+reconcileRecoveryTag),
	}}
}

func (f retainedRecoveryFixture) requireRetained(t *testing.T, identity firstRunIdentity) {
	t.Helper()
	journal, readBack, err := reopenActiveFirstRunIdentity(t.Context(), f.app.git)
	require.NoError(t, err)
	require.NotNil(t, journal)
	require.Equal(t, identity.Run, readBack.Run)
	require.Equal(t, identity.BootstrapOID, readBack.BootstrapOID)
	require.Equal(t, identity.LedgerRootOID, readBack.LedgerRootOID)
	require.Equal(t, identity.Generation, readBack.Generation)
	require.Equal(t, identity.CertPin, readBack.CertPin)
	require.Equal(t, identity.AdmissionState, readBack.AdmissionState)
	require.Equal(t, identity.PreparedLocks, readBack.PreparedLocks)
	require.NoError(t, journal.close())
	for _, lock := range identity.PreparedLocks {
		object, err := f.app.git.RemoteTagObject(t.Context(), lock.Remote, release.LockTagName)
		require.NoError(t, err)
		require.Equal(t, lock.Object, object)
	}
}

func TestUnstartedReleaseKeepsLockWhenDeletionStillHasNoExactAnswer(t *testing.T) {
	const repository = "core"
	for _, hasReadFailure := range []bool{false, true} {
		remote := &reconcileRecoveryLockRemote{object: runJournalErrorsOID(reconcileRecoveryAuthorityDigit), hasReadFailure: hasReadFailure}
		identity := firstRunIdentity{Run: runJournalErrorsRun("a"), PreparedLocks: map[string]release.PreparedLockIdentity{
			repository: {Run: runJournalErrorsRun("a"), Remote: reconcileRecoveryForeignEndpoint,
				Object: remote.object, LocalTag: reconcileRecoveryTag},
		}}
		err := reconcileUnstartedReleaseLocksWithGit(t.Context(), identity, remote)
		require.ErrorIs(t, err, errReconcileRecoveryDelete)
		require.ErrorContains(t, err, repository)
		require.Equal(t, reconcileRecoveryReadCalls, remote.reads)
		require.Equal(t, reconcileRecoveryDeleteCalls, remote.deletes)
		require.Equal(t, identity.PreparedLocks[repository].Object, remote.object)
	}
}

var errReconcileRecoveryDelete = errors.New(reconcileRecoveryLostDelete)

type reconcileRecoveryLockRemote struct {
	object         string
	hasReadFailure bool
	reads, deletes int
}

func (f *reconcileRecoveryLockRemote) RemoteTagObject(context.Context, string, string) (string, error) {
	f.reads++
	if f.hasReadFailure && f.reads == reconcileRecoveryReadCalls {
		return retainedRunAbsentValueText, errors.New(reconcileRecoveryBrokenRead)
	}
	return f.object, nil
}

func (f *reconcileRecoveryLockRemote) DeleteRemoteTagLease(context.Context, string, string, string) error {
	f.deletes++
	return errReconcileRecoveryDelete
}

func TestLegacyFirstRunKeepsPreparedLockWithoutACompleteRemoteIdentity(t *testing.T) {
	fixture := newRetainedRecoveryFixture(t)
	ctx := t.Context()
	require.EqualError(t, fixture.app.reconcilePriorFirstRun(ctx), priorFirstRunAlreadyActiveError)
	identity := fixture.initial
	identity.AdmissionState = retainedRunAbsentValueText
	identity.PreparedLocks = fixture.preparedLock(t)
	identity.BootstrapOID, identity.Generation = runJournalErrorsOID(reconcileRecoveryLedgerDigit), reconcileRecoveryGeneration
	fixture.save(t, identity)

	require.EqualError(t, fixture.cold().reconcilePriorFirstRun(ctx),
		fmt.Sprintf(priorFirstRunIncompleteRemoteStateErrorFormat, identity.Run))
	fixture.requireRetained(t, identity)

	identity.BootstrapOID, identity.Generation = retainedRunAbsentValueText, retainedRunAbsentValueText
	fixture.save(t, identity)
	require.NoError(t, fixture.cold().reconcilePriorFirstRun(ctx))
	journal, _, err := reopenActiveFirstRunIdentity(ctx, fixture.app.git)
	require.NoError(t, err)
	require.Nil(t, journal)
	_, err = os.Stat(filepath.Join(fixture.journal.dir, firstRunJournalIdentityFileName))
	require.NoError(t, err, "the retired journal remains for audit")
	object, err := fixture.app.git.RemoteTagObject(ctx, fixture.remote, release.LockTagName)
	require.NoError(t, err)
	require.Empty(t, object)
}

func TestRetainedRepositoryResolutionCannotEscapeTheCheckout(t *testing.T) {
	const (
		name         = "core"
		other        = "other"
		link         = "linked-core"
		missing      = "missing-core"
		checkoutMode = 0o700
	)
	root, outside := t.TempDir(), t.TempDir()
	inside := filepath.Join(root, name)
	require.NoError(t, os.Mkdir(inside, checkoutMode))
	resolved, err := filepath.EvalSymlinks(inside)
	require.NoError(t, err)
	require.NoError(t, os.Symlink(inside, filepath.Join(root, link)))
	repositories := []execution.AssignmentRepository{{Name: other}, {Name: name, Path: link}}
	path, err := pinnedLiveRepositoryPath(root, repositories, name)
	require.NoError(t, err)
	require.Equal(t, resolved, path)

	require.NoError(t, os.Remove(filepath.Join(root, link)))
	require.NoError(t, os.Symlink(outside, filepath.Join(root, link)))
	path, err = pinnedLiveRepositoryPath(root, repositories, name)
	require.EqualError(t, err, fmt.Sprintf(retainedReleaseEscapedRepositoryPathErrorFormat, name))
	require.Empty(t, path)

	repositories[1].Path = filepath.Join(retainedRunParentDirectoryName, name)
	path, err = pinnedLiveRepositoryPath(root, repositories, name)
	require.EqualError(t, err, fmt.Sprintf(retainedReleaseUnsafeRepositoryPathErrorFormat, name))
	require.Empty(t, path)

	repositories[1].Path = missing
	path, err = pinnedLiveRepositoryPath(root, repositories, name)
	require.ErrorIs(t, err, os.ErrNotExist)
	require.Empty(t, path)
	path, err = pinnedLiveRepositoryPath(root, repositories, missing)
	require.EqualError(t, err, fmt.Sprintf(retainedReleaseMissingRepositoryErrorFormat, missing))
	require.Empty(t, path)
}
