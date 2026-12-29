// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func TestNativeTicketKeepsItsClaimAndExactOutcomeAfterResultPreparationFails(t *testing.T) {
	fixture, persist, binding, spec := newChoreographyLedgerFixture(t,
		ChoreographyTaskSpec{Task: "build", Package: "core", ExecutorOwned: true,
			EligibleNodes: []string{"node-a"}})
	opts := choreographyFixtureBrokerOptions(persist)
	opts.OutcomePolicy = preparedBrokerPolicy{}
	ctx := t.Context()
	broker, err := RecoverFirstNodeBroker(ctx, opts)
	require.NoError(t, err)
	coordinator := &Coordinator{Run: binding.Run, Generation: binding.Generation,
		PlanDigest: binding.PlanDigest, GraphDigest: binding.GraphDigest,
		BootstrapOID: persist.opts.BootstrapOID, GraphRootOID: persist.opts.GraphRootOID,
		Local:                   LocalNode{Name: "node-a"},
		Pool:                    NewPool(nil, nil, LocalNode{Name: "node-a", Capacity: 1}, zerolog.Nop()),
		Links:                   []Link{{Name: "node-a", Endpoint: fixture.endpoint}},
		mailboxes:               map[string]*GitMailbox{"node-a": fixture.mailbox},
		canonicalMailbox:        fixture.mailbox,
		Limits:                  TransferLimits{MaxManifestBytes: 1 << 20, MaxPackBytes: 1 << 20},
		choreographyInitialized: true, choreographyPersist: persist, choreographyBroker: broker}
	intent := NodeSlotIntent{Run: binding.Run, Task: spec.Task, Attempt: 1, Weight: 1}
	ticket, err := coordinator.BeginChoreographyLocalTask(ctx, spec.Task,
		NodeSlotLease{ID: nodeSlotLeaseID(intent), Intent: intent})
	require.NoError(t, err)
	claimHead, err := persist.LedgerHead(ctx)
	require.NoError(t, err)

	coordinator.choreographyInitialized = false
	err = ticket.Finish(ctx, true, "")
	require.ErrorContains(t, err, choreographyAttachRefsUninitializedError)
	require.Empty(t, ticket.resultOID)
	require.Empty(t, ticket.receiptOID)
	coordinator.choreographyInitialized = true

	bound := coordinator.Limits.MaxPackBytes
	coordinator.Limits.MaxPackBytes = 0
	err = ticket.Finish(ctx, true, "")
	require.ErrorContains(t, err, choreographyLocalPackBoundMissingErrorText)
	resultOID := ticket.resultOID
	require.NotEmpty(t, resultOID)
	require.Empty(t, ticket.receiptOID)
	require.Equal(t, 1, broker.nodeUsed["node-a"])
	require.False(t, broker.tasks[spec.Task].terminal)
	require.Equal(t, ticket.claim, remoteChoreographyOID(t, fixture, spec.Branch))
	require.Equal(t, claimHead.OID, remoteChoreographyOID(t, fixture, persist.opts.Ledger.Branch))

	coordinator.Limits.MaxPackBytes = bound
	err = ticket.Finish(ctx, false, release.OutcomeFailed)
	require.ErrorContains(t, err, choreographyLocalSettlementChangedErrorText)
	require.Equal(t, resultOID, ticket.resultOID)
	require.Empty(t, ticket.receiptOID)
	require.Equal(t, claimHead.OID, remoteChoreographyOID(t, fixture, persist.opts.Ledger.Branch))

	require.NoError(t, ticket.Finish(ctx, true, ""))
	require.Equal(t, resultOID, ticket.resultOID, "the exact retry uses the same prepared result")
	require.True(t, broker.tasks[spec.Task].terminal)
	require.Zero(t, broker.nodeUsed["node-a"])
	page, err := persist.ReadEvents(ctx, claimHead, 4)
	require.NoError(t, err)
	require.Len(t, page.Events, 2)
	require.Equal(t, ChoreographyResultAccepted, page.Events[0].Kind)
	require.Equal(t, resultOID, page.Events[0].OutputOID)
	require.Equal(t, ChoreographyTerminal, page.Events[1].Kind)
	terminal, err := persist.LedgerHead(ctx)
	require.NoError(t, err)
	require.NoError(t, ticket.Finish(ctx, true, ""))
	require.Equal(t, terminal.OID, remoteChoreographyOID(t, fixture, persist.opts.Ledger.Branch))
}

func TestNativeTicketRefusesAWorkerOnlyVertexBeforeItConsumesCapacity(t *testing.T) {
	pool := NewPool(nil, nil, LocalNode{Name: "first", Capacity: 2}, zerolog.Nop())
	spec := ChoreographyTaskSpec{Task: "api:build", Kind: string(KindBuild), Package: "api",
		Placement: PlacementWorker, Weight: 1, Branch: "canonical-task", InputsDigest: "inputs",
		EligibleNodes: []string{"remote"}}
	ctx := t.Context()
	coordinator := &Coordinator{Local: LocalNode{Name: "first"}, Pool: pool,
		choreographyBroker: &FirstNodeBroker{binding: testReturnBinding(), tasks: map[string]*indexedChoreographyTask{
			spec.Task: {spec: spec},
		}}}
	ticket, err := coordinator.BeginChoreographyLocalTask(ctx, spec.Task, NodeSlotLease{})
	require.ErrorContains(t, err, choreographyLocalFirstNodeIneligibleErrorText)
	require.Nil(t, ticket)
	releasePool, err := coordinator.ReserveFirstLocalPool(ctx, spec.Task)
	require.ErrorContains(t, err, choreographyLocalVertexIneligibleErrorText)
	require.Nil(t, releasePool)
	require.ErrorContains(t, coordinator.BlockChoreographyLocalTask(ctx, "unknown", "api", release.OutcomeSkipped),
		choreographyLocalBlockedTaskPackageMissingErrorText)
	require.ErrorContains(t, coordinator.BlockChoreographyLocalTask(ctx, spec.Task, "", release.OutcomeSkipped),
		choreographyLocalBlockedTaskIncompleteErrorText)

	held, err := pool.AcquireNearWeight(ctx, WeightedPlacementRequest{Placement: PlacementOrchestrator, Weight: 2})
	require.NoError(t, err)
	held.Release()
}
