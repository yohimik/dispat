//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

type retainedReleaseReplayFixture struct {
	retainedRecoveryFixture
	coordinator *execution.Coordinator
	persist     *execution.GitChoreographyPersist
	options     execution.GitChoreographyOptions
	selected    *plan.Plan
	compiled    *release.CompiledTaskGraph
}

func newRetainedReleaseReplayFixture(t *testing.T, edit func(*execution.ChoreographyInitialization)) retainedReleaseReplayFixture {
	t.Helper()
	ctx, log := t.Context(), zerolog.Nop()
	a, selected, compiled := choreographySpecsErrorsFixture(t, "")
	a.cfg.Execution = &config.ExecutionConfig{SecretEnv: reconcileRecoveryEnv,
		Workers: []config.ExecutionWorkerConfig{{Name: reconcileRecoveryPeer}}}
	t.Setenv(reconcileRecoveryEnv, t.Name())
	signer, err := execution.NewSigner(t.Name())
	require.NoError(t, err)
	remote := t.TempDir()
	fixtureGit(t, remote, "init", "--bare", "-q")
	a.startExecutionRun()
	require.NoError(t, a.prepareFirstRunIdentity(ctx, runJournalErrorsEndpoint, runJournalErrorsListen))
	journal := a.returnJournal
	t.Cleanup(func() { require.NoError(t, journal.close()) })
	initial, err := journal.read()
	require.NoError(t, err)

	planDigest, err := a.calculatePlanDigest(ctx, selected, ReleaseOptions{})
	require.NoError(t, err)
	a.localNodeSlots, err = execution.OpenNodeSlotAuthority(ctx,
		filepath.Join(t.TempDir(), "node-slots"), reconcileRecoveryNode, reconcileRecoveryCapacity)
	require.NoError(t, err)
	node := execution.LocalNode{Name: reconcileRecoveryNode, Capacity: reconcileRecoveryCapacity,
		AuthorityID: a.localNodeSlots.AuthorityID()}
	limits := formatTransferLimits(a.cfg.Execution)
	c := execution.NewCoordinator(initial.Run, planDigest, reconcileRecoveryGeneration, node, nil, nil, signer,
		execution.Timeouts{}, limits, log)
	c.Pool = execution.NewPool(nil, nil, node, log)
	c.Mode, c.AlgorithmVersion = string(execution.DistributionCompilation), execution.ChoreographyGraphAlgorithmVersion
	c.ReturnEndpoint, c.ReturnCertSHA256 = initial.Endpoint, initial.CertPin
	c.JoinPolicy = execution.ChoreographyJoinPolicy{AdmissionDurationSeconds: reconcileRecoveryAdmissionSeconds,
		Authorized: []execution.ChoreographyAuthorizedNode{{Name: node.Name, CoordinationEndpoint: remote}}}
	mailbox := execution.NewGitMailbox(remote, a.git, signer, log)
	require.NoError(t, c.SetCanonicalChoreographyMailbox(remote, mailbox))
	t.Cleanup(a.git.CloseLocalRemotes)

	head := recordGit(t, a.root, "rev-parse", "HEAD")
	a.plannedHeads = map[string]string{"": head}
	pinned, err := execution.CapturePinnedRunSources(ctx, execution.PinnedSourceCaptureOptions{
		Sources:        a.resolveInputSources(selected)(retainedEvidencePackage),
		OpenRepository: func(string) *gitx.LocalGitx { return a.git }, Store: a.git, Log: log,
	})
	require.NoError(t, err)
	t.Cleanup(pinned.Close)
	selection, policy, err := a.pinnedReleaseDocuments(ReleaseOptions{})
	require.NoError(t, err)
	files, err := a.pinnedConfigFiles()
	require.NoError(t, err)
	invocation, err := a.pinnedInvocation()
	require.NoError(t, err)
	c.PinnedSources = pinned
	c.PinnedInputs = &execution.PinnedRunInputs{Repositories: pinned.Repositories, ConfigFiles: files,
		Invocation: invocation, Selection: selection, Options: policy}

	specs, templates, policies, _, err := a.releaseChoreographyInventory(c, selected, compiled)
	require.NoError(t, err)
	budgets, err := releaseChoreographyBudgets(compiled, a.cfg.BuildConcurrency, a.cfg.PublishConcurrency)
	require.NoError(t, err)
	initialization := execution.ChoreographyInitialization{Tasks: specs, Templates: templates, PackagePolicies: policies,
		SemanticGraphDigest: compiled.Digest(), Budgets: budgets}
	if edit != nil {
		edit(&initialization)
	}
	binding := execution.ChoreographyRunBinding{Run: c.Run, Generation: c.Generation, PlanDigest: c.PlanDigest}
	binding.GraphDigest, err = execution.DigestChoreographyLogicalGraph(execution.ChoreographyLogicalGraphInventory{
		Binding: binding, AlgorithmVersion: c.AlgorithmVersion, SemanticGraphDigest: initialization.SemanticGraphDigest,
		Tasks: initialization.Tasks, Templates: initialization.Templates, PackagePolicies: initialization.PackagePolicies})
	require.NoError(t, err)
	c.GraphDigest = binding.GraphDigest
	require.NoError(t, c.PrepareChoreographyBootstrap(ctx, execution.CoordinatorBootstrapSources{}))
	initialization.BootstrapOID = c.BootstrapOID
	initialized, err := c.InitializeChoreographyTasks(ctx, initialization)
	require.NoError(t, err)
	options := execution.GitChoreographyOptions{Binding: binding, Mailbox: mailbox, Ledger: initialized.Ledger,
		BootstrapOID: c.BootstrapOID, GraphRootOID: c.GraphRootOID, InitializationCompleteOID: initialized.InitializationCompleteOID,
		VerifyFirst: func(context.Context) error { return nil },
		VerifyResult: func(context.Context, execution.ChoreographyResultProposal, execution.Result, *gitx.LocalGitx) error {
			return nil
		},
		MaxPackBytes: c.Limits.MaxPackBytes, Tasks: initialized.Tasks, Templates: initialized.Templates,
		JoinPolicy: c.JoinPolicy, AlgorithmVersion: c.AlgorithmVersion, BootstrapProtocol: c.BootstrapProtocol()}
	persist, err := execution.NewGitChoreographyPersist(options)
	require.NoError(t, err)
	base := retainedRecoveryFixture{app: a, root: a.root, remote: remote, initial: initial,
		journal: journal, settings: a.cfg, signer: signer, limits: limits, mailbox: mailbox}
	return retainedReleaseReplayFixture{retainedRecoveryFixture: base, coordinator: c,
		persist: persist, options: options, selected: selected, compiled: compiled}
}

func TestRetainedReleaseReplansSignedSourcesBeforeRetiringItsExactLock(t *testing.T) {
	for _, test := range []struct {
		name, want string
		edit       func(*execution.ChoreographyInitialization)
	}{
		{name: "signed semantic graph differs", want: "retained release cannot be independently replanned",
			edit: func(i *execution.ChoreographyInitialization) { i.SemanticGraphDigest = "foreign semantic graph" }},
		{name: "signed budget differs", want: "retained release policy differs from signed roster",
			edit: func(i *execution.ChoreographyInitialization) { i.Budgets[0].Capacity++ }},
		{name: "signed graph omits native package outcome policy", want: retainedPackagePolicyErrorText,
			edit: func(i *execution.ChoreographyInitialization) { i.PackagePolicies = nil }},
		{name: "exact signed graph is unsealed", want: "has no signed seal"},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newRetainedReleaseReplayFixture(t, test.edit)
			ctx := t.Context()
			head, err := f.persist.LedgerHead(ctx)
			require.NoError(t, err)
			identity := f.armedIdentity(f.options.BootstrapOID, f.options.Ledger.OID)
			identity.PreparedLocks = f.preparedLock(t)
			if test.edit == nil {
				bad := identity
				bad.LedgerRootOID = runJournalErrorsOID("b")
				f.save(t, bad)
				require.EqualError(t, f.cold().reconcilePriorFirstRun(ctx), retainedReleaseLedgerIdentityMismatchError)
				f.requireRetained(t, bad)
			}
			f.save(t, identity)
			require.ErrorContains(t, f.cold().reconcilePriorFirstRun(ctx), test.want)
			f.requireRetained(t, identity)
			require.Equal(t, head.OID, recordGit(t, f.remote, "rev-parse", f.options.Ledger.Branch))

			if test.edit == nil {
				_, err := f.persist.StopClaims(ctx)
				require.NoError(t, err)
				seal, err := f.persist.SealRun(ctx, true)
				require.NoError(t, err)
				require.EqualError(t, f.cold().reconcilePriorFirstRun(ctx),
					fmt.Sprintf(retainedReleaseAbortedRunErrorFormat, retainedReleaseMissingNormalSealError,
						identity.Run, retainedReleaseUnsealedRunRemedy))
				f.requireRetained(t, identity)
				require.Equal(t, seal.OID, recordGit(t, f.remote, "rev-parse", f.options.Ledger.Branch))
			}
		})
	}
}

func TestRetainedFinalityAcceptsAnAbortedSealOverCompletedWork(t *testing.T) {
	f := newRetainedSweepResultFixture(t, execution.StatusSucceeded)
	ctx := t.Context()
	persist, err := execution.NewGitChoreographyPersist(f.persistence)
	require.NoError(t, err)
	f.broker.Persist = persist
	broker, err := execution.RecoverFirstNodeBroker(ctx, f.broker)
	require.NoError(t, err)
	options := retainedSweepSettlementOptions{
		Identity: f.base.initial, Signer: f.base.signer, Limits: f.base.limits, Binding: f.persistence.Binding,
		Mailbox: f.base.mailbox, Broker: broker, Persist: persist,
	}
	require.NoError(t, f.base.cold().settleRetainedSweepAttempts(ctx, options))
	seal, err := persist.SealRun(ctx, true)
	require.NoError(t, err)

	cold, err := execution.NewGitChoreographyPersist(f.persistence)
	require.NoError(t, err)
	local, err := requireNormalRetainedSeal(ctx, cold, f.persistence.Tasks, f.base.app.log, f.persistence.Binding.Run)
	require.NoError(t, err)
	require.Empty(t, local, "the settled result already has its signed execution receipt")
	require.Equal(t, seal.OID, recordGit(t, f.base.remote, "rev-parse", f.persistence.Ledger.Branch))
}
