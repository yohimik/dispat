//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

type retainedSweepReplayFixture struct {
	retainedRecoveryFixture
	persist *execution.GitChoreographyPersist
	options execution.GitChoreographyOptions
	slots   *execution.NodeSlotAuthority
}

func newRetainedSweepReplayFixture(t *testing.T, edit func(*execution.ChoreographyInitialization)) retainedSweepReplayFixture {
	t.Helper()
	ctx, log := t.Context(), zerolog.Nop()
	input := newPeerSweepFixture(t)
	settings, err := config.Load(filepath.Join(input.root, "dispat.json"), nil)
	require.NoError(t, err)
	settings.Execution = &config.ExecutionConfig{SecretEnv: reconcileRecoveryEnv,
		Workers: []config.ExecutionWorkerConfig{{Name: reconcileRecoveryPeer}}}
	t.Setenv(reconcileRecoveryEnv, t.Name())
	state := t.TempDir()
	t.Setenv("HOME", state)
	t.Setenv("XDG_CONFIG_HOME", state)
	a := newTestApp(input.root, settings, log)
	a.startExecutionRun()
	require.NoError(t, a.prepareFirstRunIdentity(ctx, runJournalErrorsEndpoint, runJournalErrorsListen))
	journal := a.returnJournal
	t.Cleanup(func() { require.NoError(t, journal.close()) })
	t.Cleanup(a.git.CloseLocalRemotes)
	initial, err := journal.read()
	require.NoError(t, err)
	limits := formatTransferLimits(settings.Execution)
	binding := input.binding
	binding.Run, binding.Generation = initial.Run, reconcileRecoveryGeneration
	private, err := recomputePeerSweep(ctx, peerReleasePlanningOptions{
		Inputs: input.inputs, Binding: binding, SourceDirs: map[string]string{"": input.root},
		SemanticGraphDigest: input.graphDigest, Log: log, Clock: a.clk, MaxPackBytes: limits.MaxPackBytes,
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, private.close()) })

	remote := t.TempDir()
	fixtureGit(t, remote, "init", "--bare", "-q")
	signer, err := execution.NewSigner(t.Name())
	require.NoError(t, err)
	slots, err := openSharedNodeSlots(ctx, reconcileRecoveryNode, reconcileRecoveryCapacity)
	require.NoError(t, err)
	node := execution.LocalNode{Name: reconcileRecoveryNode, Capacity: reconcileRecoveryCapacity, AuthorityID: slots.AuthorityID()}
	c := execution.NewCoordinator(binding.Run, binding.PlanDigest, binding.Generation, node, nil, nil,
		signer, execution.Timeouts{}, limits, log)
	c.Pool = execution.NewPool(nil, nil, node, log)
	c.Mode, c.AlgorithmVersion = string(execution.DistributionCompilation), execution.ChoreographyGraphAlgorithmVersion
	c.ReturnEndpoint, c.ReturnCertSHA256 = initial.Endpoint, initial.CertPin
	c.JoinPolicy = execution.ChoreographyJoinPolicy{AdmissionDurationSeconds: reconcileRecoveryAdmissionSeconds,
		Authorized: []execution.ChoreographyAuthorizedNode{{Name: node.Name, CoordinationEndpoint: remote}}}
	c.PinnedInputs = &input.inputs
	c.PinnedSources = &execution.PinnedRunSources{Repositories: input.inputs.Repositories}
	mailbox := execution.NewGitMailbox(remote, a.git, signer, log)
	require.NoError(t, c.SetCanonicalChoreographyMailbox(remote, mailbox))

	specs, budgets, err := sweepChoreographySpecs(sweepChoreographySpecOptions{Plan: private.plan,
		Covered: private.covered, Tasks: private.tasks, Roster: c.ChoreographyNodes(), BuildCapacity: private.app.cfg.BuildConcurrency})
	require.NoError(t, err)
	bindNewRunInputIdentity(c, specs)
	work := &scriptWork{app: private.app, pl: private.plan, name: private.name, tasks: private.tasks, args: []string{"--check"}}
	templates, err := compileSweepChoreographyTemplatesWithInputs(sweepChoreographyTemplateOptions{
		Work: work, Tasks: specs, Sources: private.app.resolveInputSources(private.plan), Shell: private.app.resolveShell, Limits: limits,
	})
	require.NoError(t, err)
	initialization := execution.ChoreographyInitialization{Tasks: specs, Templates: templates,
		PackagePolicies:     sweepChoreographyPackagePolicies(private.plan, private.covered, private.onError),
		SemanticGraphDigest: input.graphDigest, Budgets: budgets}
	if edit != nil {
		edit(&initialization)
	}
	binding.GraphDigest, err = execution.DigestChoreographyLogicalGraph(execution.ChoreographyLogicalGraphInventory{
		Binding: binding, AlgorithmVersion: c.AlgorithmVersion, SemanticGraphDigest: initialization.SemanticGraphDigest,
		Tasks: initialization.Tasks, Templates: initialization.Templates, PackagePolicies: initialization.PackagePolicies})
	require.NoError(t, err)
	c.GraphDigest = binding.GraphDigest
	require.NoError(t, c.PrepareChoreographyBootstrap(ctx, execution.CoordinatorBootstrapSources{SinceSourceDir: input.root}))
	initialization.BootstrapOID = c.BootstrapOID
	initialized, err := c.InitializeChoreographyTasks(ctx, initialization)
	require.NoError(t, err)
	options := execution.GitChoreographyOptions{Binding: binding, Ledger: initialized.Ledger, Mailbox: mailbox,
		BootstrapOID: c.BootstrapOID, GraphRootOID: c.GraphRootOID, InitializationCompleteOID: initialized.InitializationCompleteOID,
		Tasks: initialized.Tasks, Templates: initialized.Templates, JoinPolicy: c.JoinPolicy,
		AlgorithmVersion: c.AlgorithmVersion, MaxPackBytes: limits.MaxPackBytes, BootstrapProtocol: c.BootstrapProtocol(),
		VerifyFirst: func(context.Context) error { return nil },
		VerifyResult: func(context.Context, execution.ChoreographyResultProposal, execution.Result, *gitx.LocalGitx) error {
			return nil
		},
	}
	persist, err := execution.NewGitChoreographyPersist(options)
	require.NoError(t, err)
	base := retainedRecoveryFixture{app: a, root: input.root, remote: remote, initial: initial,
		journal: journal, settings: settings, signer: signer, limits: limits, mailbox: mailbox}
	return retainedSweepReplayFixture{retainedRecoveryFixture: base, persist: persist, options: options, slots: slots}
}

func TestRetainedSweepRevalidatesItsExactRosterBeforeAnyRecoveryWrite(t *testing.T) {
	f := newRetainedSweepReplayFixture(t, func(i *execution.ChoreographyInitialization) { i.Budgets[0].Capacity++ })
	identity := f.armedIdentity(f.options.BootstrapOID, f.options.Ledger.OID)
	f.save(t, identity)
	before, err := f.persist.LedgerHead(t.Context())
	require.NoError(t, err)

	require.EqualError(t, f.cold().reconcilePriorFirstRun(t.Context()), retainedSweepRosterPolicyMismatchError)
	f.requireRetained(t, identity)
	require.Equal(t, before.OID, recordGit(t, f.remote, "rev-parse", f.options.Ledger.Branch))
}

func TestRetainedSweepReconciliationKeepsLocatorThroughSealAndCapacityRecovery(t *testing.T) {
	f := newRetainedSweepReplayFixture(t, nil)
	ctx := t.Context()
	identity := f.armedIdentity(f.options.BootstrapOID, f.options.Ledger.OID)
	f.save(t, identity)
	before, err := f.persist.LedgerHead(ctx)
	require.NoError(t, err)
	hook := filepath.Join(f.remote, "hooks", "pre-receive")
	require.NoError(t, os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o700))
	require.ErrorContains(t, f.cold().reconcilePriorFirstRun(ctx), "retained sweep claims could not be fenced")
	f.requireRetained(t, identity)
	require.Equal(t, before.OID, recordGit(t, f.remote, "rev-parse", f.options.Ledger.Branch))

	script := `#!/bin/sh
while read -r old new ref; do
    document=$(git cat-file blob "$new:dispat/choreography-ledger.json") || exit 2
    case "$document" in
      *'"kind":"run-sealed"'*) exit 1 ;;
    esac
done
`
	require.NoError(t, os.WriteFile(hook, []byte(script), 0o700))
	require.ErrorContains(t, f.cold().reconcilePriorFirstRun(ctx), "retained sweep has unsettled accepted work")
	f.requireRetained(t, identity)
	stopped, err := f.persist.ReadEvents(ctx, before, 2)
	require.NoError(t, err)
	require.Len(t, stopped.Events, 1)
	require.Equal(t, execution.ChoreographyRunStopping, stopped.Events[0].Kind)

	require.NoError(t, os.Remove(hook))
	prior, acquired, err := f.slots.TryReserve(ctx, execution.NodeSlotIntent{Run: identity.Run,
		Task: "local-incomplete-output", Attempt: 1, Weight: 1})
	require.NoError(t, err)
	require.True(t, acquired)
	unrelated, acquired, err := f.slots.TryReserve(ctx, execution.NodeSlotIntent{Run: "another-run",
		Task: "another-native-task", Attempt: 1, Weight: 1})
	require.NoError(t, err)
	require.True(t, acquired)
	require.EqualError(t, f.cold().reconcilePriorFirstRun(ctx),
		fmt.Sprintf(retainedFirstCapacityWithoutEvidenceErrorFormat, identity.Run, prior.Intent.Task))
	f.requireRetained(t, identity)
	sealed, err := f.persist.ReadEvents(ctx, stopped.Cursor, 2)
	require.NoError(t, err)
	require.Len(t, sealed.Events, 1)
	require.Equal(t, execution.ChoreographyRunSealed, sealed.Events[0].Kind)
	require.True(t, sealed.Events[0].Aborted)
	held, err := f.slots.Held(ctx)
	require.NoError(t, err)
	require.ElementsMatch(t, []execution.NodeSlotLease{prior, unrelated}, held)

	require.NoError(t, f.slots.ReleaseLocalSettled(ctx, prior.ID, execution.NodeSlotLocalCompletion{
		Run: identity.Run, Task: prior.Intent.Task, Attempt: 1, Status: execution.StatusFailed,
	}))
	require.NoError(t, f.cold().reconcilePriorFirstRun(ctx))
	require.Equal(t, sealed.Head.OID, recordGit(t, f.remote, "rev-parse", f.options.Ledger.Branch))
	retired, _, err := reopenActiveFirstRunIdentity(ctx, f.app.git)
	require.NoError(t, err)
	require.Nil(t, retired)
	held, err = f.slots.Held(ctx)
	require.NoError(t, err)
	require.Equal(t, []execution.NodeSlotLease{unrelated}, held)
}

func TestRetainedSweepRechecksProtectedOwnershipBetweenFenceAndSeal(t *testing.T) {
	f := newRetainedSweepReplayFixture(t, nil)
	ctx := t.Context()
	identity := f.armedIdentity(f.options.BootstrapOID, f.options.Ledger.OID)
	f.save(t, identity)
	before, err := f.persist.LedgerHead(ctx)
	require.NoError(t, err)
	name := filepath.Join(f.journal.dir, firstRunJournalIdentityFileName)
	protected, err := os.ReadFile(name)
	require.NoError(t, err)
	t.Setenv("DISPAT_TEST_RETAINED_IDENTITY", name)
	hook := filepath.Join(f.remote, "hooks", "pre-receive")
	// The stop reaches Git. Simulate losing access to the identity before
	// the same recovery attempt authorizes its next ledger write.
	script := `#!/bin/sh
mv "$DISPAT_TEST_RETAINED_IDENTITY" "$DISPAT_TEST_RETAINED_IDENTITY.offline"
`
	require.NoError(t, os.WriteFile(hook, []byte(script), 0o700))
	require.ErrorContains(t, f.cold().reconcilePriorFirstRun(ctx), "retained sweep lost protected first-node ownership")
	require.NoFileExists(t, name)
	contents, err := os.ReadFile(name + ".offline")
	require.NoError(t, err)
	require.Equal(t, protected, contents)
	locator, err := readActiveRun(filepath.Join(filepath.Dir(f.journal.dir), firstRunJournalActiveLocatorFileName))
	require.NoError(t, err)
	require.Equal(t, identity.Run, locator)

	stopped, err := f.persist.ReadEvents(ctx, before, 2)
	require.NoError(t, err)
	require.Len(t, stopped.Events, 1)
	require.Equal(t, execution.ChoreographyRunStopping, stopped.Events[0].Kind)
	require.NoError(t, os.Remove(hook))
	require.NoError(t, os.Rename(name+".offline", name))
	require.NoError(t, f.cold().reconcilePriorFirstRun(ctx))
	result, err := f.persist.ReadEvents(ctx, stopped.Cursor, 2)
	require.NoError(t, err)
	require.Len(t, result.Events, 1)
	require.Equal(t, execution.ChoreographyRunSealed, result.Events[0].Kind)
	retired, _, err := reopenActiveFirstRunIdentity(ctx, f.app.git)
	require.NoError(t, err)
	require.Nil(t, retired)
}
