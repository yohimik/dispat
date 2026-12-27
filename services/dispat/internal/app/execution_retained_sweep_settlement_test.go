//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

type retainedSweepResultFixture struct {
	base        retainedRecoveryFixture
	persistence execution.GitChoreographyOptions
	broker      execution.FirstNodeBrokerOptions
	result      execution.ChoreographyReceipt
}

func newRetainedSweepResultFixture(t *testing.T, status string) retainedSweepResultFixture {
	t.Helper()
	const (
		taskID     = "core:run"
		proposalID = "retained-sweep-result"
		pack       = "retained-sweep-*.pack"
		folder     = "dispat"
	)
	f := newRetainedRecoveryFixture(t)
	ctx, log := t.Context(), zerolog.Nop()
	authority, err := execution.OpenNodeSlotAuthority(ctx, filepath.Join(t.TempDir(), "slots"), reconcileRecoveryNode, reconcileRecoveryCapacity)
	require.NoError(t, err)
	node := execution.LocalNode{Name: reconcileRecoveryNode, Capacity: reconcileRecoveryCapacity, AuthorityID: authority.AuthorityID()}
	template := execution.ChoreographyCompiledTemplate{Task: taskID, Kind: execution.KindRun,
		Weight: reconcileRecoveryWeight, Limits: f.limits}
	templateID, err := execution.DigestChoreographyCompiledTemplate(template)
	require.NoError(t, err)
	tasks := []execution.ChoreographyTaskSpec{{Task: taskID, Kind: execution.KindRun, Package: retainedEvidencePackage,
		TemplateDigest: templateID, Budget: execution.ChoreographyBudgetBuild, Weight: reconcileRecoveryWeight,
		ExecutorOwned: true, Placement: execution.PlacementOrchestrator, EligibleNodes: []string{node.Name}}}
	templates := []execution.ChoreographyCompiledTemplate{template}
	binding := execution.ChoreographyRunBinding{Run: f.initial.Run, Generation: reconcileRecoveryGeneration, PlanDigest: reconcileRecoveryPlan}
	binding.GraphDigest, err = execution.DigestChoreographyLogicalGraph(execution.ChoreographyLogicalGraphInventory{
		Binding: binding, AlgorithmVersion: execution.ChoreographyGraphAlgorithmVersion,
		SemanticGraphDigest: reconcileRecoverySemanticGraph, Tasks: tasks, Templates: templates})
	require.NoError(t, err)
	bootstrap := f.bootstrap(t, pinnedPlanningRunCommandName, binding.GraphDigest)
	coordinator := execution.NewCoordinator(binding.Run, binding.PlanDigest, binding.Generation, node, nil, nil,
		f.signer, execution.Timeouts{}, f.limits, log)
	coordinator.Pool = execution.NewPool(nil, nil, node, log)
	require.NoError(t, coordinator.SetCanonicalChoreographyMailbox(f.remote, f.mailbox))
	coordinator.BootstrapOID, coordinator.GraphDigest = bootstrap.OID, binding.GraphDigest
	coordinator.Mode, coordinator.AlgorithmVersion, coordinator.JoinPolicy = bootstrap.Document.Mode,
		bootstrap.Document.AlgorithmVersion, bootstrap.Document.JoinPolicy
	coordinator.PinnedInputs = &bootstrap.Document.PinnedInputs
	initialized, err := coordinator.InitializeChoreographyTasks(ctx, execution.ChoreographyInitialization{
		BootstrapOID: bootstrap.OID, Tasks: tasks, Templates: templates, SemanticGraphDigest: reconcileRecoverySemanticGraph,
		Budgets: []execution.ChoreographyRuntimeBudget{{Name: execution.ChoreographyBudgetBuild, Capacity: reconcileRecoveryCapacity}},
	})
	require.NoError(t, err)
	persistence := execution.GitChoreographyOptions{Binding: binding, Mailbox: f.mailbox,
		VerifyFirst: func(context.Context) error { return nil },
		VerifyResult: func(context.Context, execution.ChoreographyResultProposal, execution.Result, *gitx.LocalGitx) error {
			return nil
		},
		Ledger: initialized.Ledger, BootstrapOID: bootstrap.OID, GraphRootOID: coordinator.GraphRootOID,
		InitializationCompleteOID: initialized.InitializationCompleteOID, MaxPackBytes: f.limits.MaxPackBytes,
		Tasks: initialized.Tasks, Templates: initialized.Templates, JoinPolicy: coordinator.JoinPolicy,
		AlgorithmVersion: coordinator.AlgorithmVersion, BootstrapProtocol: coordinator.BootstrapProtocol()}
	persist, err := execution.NewGitChoreographyPersist(persistence)
	require.NoError(t, err)
	policy, err := newSweepOutcomeEvaluator(&plan.Plan{Releases: map[string]*plan.Release{retainedEvidencePackage: {}}},
		[]string{retainedEvidencePackage}, OnErrorContinue)
	require.NoError(t, err)
	brokerOpts := execution.FirstNodeBrokerOptions{Binding: binding, GraphRootOID: coordinator.GraphRootOID,
		InitialMembershipEpochOID: initialized.InitializationCompleteOID, JoinPolicy: coordinator.JoinPolicy,
		FirstNode: node.Name, Members: coordinator.ChoreographyNodes(), NodeCapacity: map[string]int{node.Name: node.Capacity},
		Budgets: map[string]int{execution.ChoreographyBudgetBuild: reconcileRecoveryCapacity}, Tasks: initialized.Tasks,
		Templates: initialized.Templates, Persist: persist, OutcomePolicy: policy, ResolveBindings: func(context.Context, string, string) (execution.ChoreographyTaskBindings, error) {
			return execution.ChoreographyTaskBindings{}, nil
		}}
	broker, err := execution.RecoverFirstNodeBroker(ctx, brokerOpts)
	require.NoError(t, err)
	require.NoError(t, coordinator.AttachChoreography(ctx, persist, broker))
	_, err = broker.StartExecution(ctx)
	require.NoError(t, err)
	lease, acquired, err := authority.TryReserve(ctx, execution.NodeSlotIntent{Run: binding.Run, Task: taskID,
		Attempt: retainedEvidenceAttempt, Weight: reconcileRecoveryWeight})
	require.NoError(t, err)
	require.True(t, acquired)
	claim, err := coordinator.ClaimChoreographyLocalTask(ctx, taskID, lease)
	require.NoError(t, err)
	require.True(t, claim.Accepted)
	inputs, _, err := broker.ExpectedInputIdentity(taskID)
	require.NoError(t, err)
	result := execution.Result{Header: execution.Header{Protocol: execution.ChoreographyProtocolVersion,
		Kind: execution.KindRun, Run: binding.Run, Generation: binding.Generation, PlanDigest: binding.PlanDigest,
		Task: taskID, Branch: claim.Branch, Attempt: claim.Attempt, Node: node.Name},
		Assignment: claim.OID, Status: status}
	document, err := json.Marshal(result)
	require.NoError(t, err)
	resultOID, err := f.app.git.WriteTransportMessage(ctx, gitx.TransportMessage{Kind: string(execution.MessageResult), Folder: folder,
		Document: document, Signature: f.signer.Sign(execution.MessageResult, document)})
	require.NoError(t, err)
	payload, err := os.CreateTemp(t.TempDir(), pack)
	require.NoError(t, err)
	defer func() { require.NoError(t, payload.Close()) }()
	require.NoError(t, f.app.git.ExportCommitPack(ctx, resultOID, payload))
	proposal, err := execution.PrepareChoreographyResult(ctx, execution.ChoreographyResultProposal{
		ChoreographyRunBinding: binding, Task: taskID, Attempt: claim.Attempt, Node: claim.Node, Branch: claim.Branch,
		ClaimOID: claim.OID, InputsDigest: inputs, ResultDigest: resultOID, ProposalID: proposalID}, payload, f.limits.MaxPackBytes)
	require.NoError(t, err)
	accepted, err := broker.AcceptResult(ctx, proposal, payload)
	require.NoError(t, err)
	require.True(t, accepted.Accepted)
	_, err = broker.StopClaims(ctx)
	require.NoError(t, err)
	return retainedSweepResultFixture{base: f, persistence: persistence, broker: brokerOpts, result: accepted}
}

func TestRetainedSweepSettlesOnlyAnAuthenticatedAcceptedResult(t *testing.T) {
	const smallLimitBytes = 1
	f := newRetainedSweepResultFixture(t, execution.StatusSucceeded)
	ctx := t.Context()
	var writeFailure error
	f.persistence.VerifyFirst = func(context.Context) error { return writeFailure }
	persist, err := execution.NewGitChoreographyPersist(f.persistence)
	require.NoError(t, err)
	f.broker.Persist = persist
	broker, err := execution.RecoverFirstNodeBroker(ctx, f.broker)
	require.NoError(t, err)
	before, err := persist.LedgerHead(ctx)
	require.NoError(t, err)
	options := retainedSweepSettlementOptions{Identity: f.base.initial, Signer: f.base.signer, Binding: f.persistence.Binding,
		Limits: f.base.limits, Mailbox: f.base.mailbox, Broker: broker, Persist: persist}
	options.Limits.MaxManifestBytes = smallLimitBytes
	err = f.base.cold().settleRetainedSweepAttempts(ctx, options)
	require.ErrorContains(t, err, "is not admissible")
	require.Equal(t, before.OID, recordGit(t, f.base.remote, "rev-parse", f.persistence.Ledger.Branch))
	require.Equal(t, f.result.OID, recordGit(t, f.base.remote, "rev-parse", f.result.Branch))

	options.Limits = f.base.limits
	writeFailure = errors.New("test: ledger write refused")
	err = f.base.cold().settleRetainedSweepAttempts(ctx, options)
	require.ErrorIs(t, err, writeFailure)
	require.Equal(t, before.OID, recordGit(t, f.base.remote, "rev-parse", f.persistence.Ledger.Branch))

	writeFailure = nil
	require.NoError(t, f.base.cold().settleRetainedSweepAttempts(ctx, options))
	page, err := persist.ReadEvents(ctx, before, retainedRunEventPageSizeCount)
	require.NoError(t, err)
	require.Len(t, page.Events, 1)
	terminal := page.Events[0]
	require.Equal(t, execution.ChoreographyTerminal, terminal.Kind)
	require.Equal(t, f.result.OID, terminal.ResultReceiptOID)
	require.True(t, terminal.Succeeded)
	require.Empty(t, terminal.PackageOutcome)

	seal, err := persist.SealRun(ctx, false)
	require.NoError(t, err)
	require.EqualError(t, f.base.cold().settleRetainedSweepAttempts(ctx, options), retainedSweepSealDuringReconciliationErrorText)
	sealed, err := retainedRunSealed(ctx, persist)
	require.NoError(t, err)
	require.True(t, sealed)

	removed, err := f.base.mailbox.Withdraw(ctx, f.persistence.Ledger.Branch, seal.OID)
	require.NoError(t, err)
	require.True(t, removed)
	sealed, err = retainedRunSealed(ctx, persist)
	require.ErrorContains(t, err, "retained sweep events cannot be read")
	require.False(t, sealed)
	require.ErrorContains(t, f.base.cold().settleRetainedSweepAttempts(ctx, options), "retained sweep events cannot be read")
	local, err := requireNormalRetainedSeal(ctx, persist, f.persistence.Tasks, f.base.app.log, f.persistence.Binding.Run)
	require.ErrorContains(t, err, "retained release finality cannot be read")
	require.Empty(t, local)
}

func TestRetainedFailedSweepResultRemainsFailedOnRepeatedRecovery(t *testing.T) {
	f := newRetainedSweepResultFixture(t, execution.StatusFailed)
	ctx := t.Context()
	persist, err := execution.NewGitChoreographyPersist(f.persistence)
	require.NoError(t, err)
	f.broker.Persist = persist
	broker, err := execution.RecoverFirstNodeBroker(ctx, f.broker)
	require.NoError(t, err)
	before, err := persist.LedgerHead(ctx)
	require.NoError(t, err)
	options := retainedSweepSettlementOptions{Identity: f.base.initial, Signer: f.base.signer, Binding: f.persistence.Binding,
		Limits: f.base.limits, Mailbox: f.base.mailbox, Broker: broker, Persist: persist}
	require.NoError(t, f.base.cold().settleRetainedSweepAttempts(ctx, options))
	settled, err := persist.ReadEvents(ctx, before, retainedRunEventPageSizeCount)
	require.NoError(t, err)
	require.Len(t, settled.Events, 1)
	event := settled.Events[0]
	require.Equal(t, execution.ChoreographyTerminal, event.Kind)
	require.Equal(t, f.result.OID, event.ResultReceiptOID)
	require.False(t, event.Succeeded)
	require.Equal(t, choreographyFailedOutcomeName, event.PackageOutcome)

	require.NoError(t, f.base.cold().settleRetainedSweepAttempts(ctx, options))
	after, err := persist.LedgerHead(ctx)
	require.NoError(t, err)
	require.Equal(t, settled.Cursor, after)
}
