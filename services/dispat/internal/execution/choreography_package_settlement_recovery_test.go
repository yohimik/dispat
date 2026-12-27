// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

type schedulingRecoveryDecisionStore struct {
	*GitChoreographyPersist
	err error
}

func (s *schedulingRecoveryDecisionStore) PersistDecision(ctx context.Context, decision ChoreographyDecision) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	return s.GitChoreographyPersist.PersistDecision(ctx, decision)
}

func TestLocalTicketRetainsCapacityUntilTheOriginalSettlementCommits(t *testing.T) {
	fixture, persist, binding, spec := newChoreographyLedgerFixture(t,
		ChoreographyTaskSpec{Task: schedulingRecoveryFinish, Package: schedulingRecoveryProvider,
			ExecutorOwned: true, EligibleNodes: []string{"node-a"}},
		ChoreographyTaskSpec{Task: schedulingRecoveryNext, Package: schedulingRecoveryConsumer,
			Predecessors: []string{schedulingRecoveryFinish}})
	opts := choreographyFixtureBrokerOptions(persist)
	opts.OutcomePolicy = preparedBrokerPolicy{}
	broker, err := RecoverFirstNodeBroker(t.Context(), opts)
	require.NoError(t, err)
	local := LocalNode{Name: "node-a", Capacity: 1}
	c := &Coordinator{Run: binding.Run, Generation: binding.Generation, PlanDigest: binding.PlanDigest,
		GraphDigest: binding.GraphDigest, BootstrapOID: persist.opts.BootstrapOID, GraphRootOID: persist.opts.GraphRootOID,
		Local: local, Pool: NewPool(nil, nil, local, zerolog.Nop()), canonicalMailbox: fixture.mailbox,
		choreographyInitialized: true, choreographyPersist: persist, choreographyBroker: broker,
		Limits: TransferLimits{MaxManifestBytes: 1 << 20, MaxPackBytes: 1 << 20}}

	releasePool, err := c.ReserveFirstLocalPool(t.Context(), schedulingRecoveryNext)
	require.ErrorContains(t, err, schedulingRecoveryNext)
	require.Nil(t, releasePool)
	ticket, err := c.BeginChoreographyLocalTask(t.Context(), schedulingRecoveryNext, NodeSlotLease{})
	require.EqualError(t, err, choreographyLocalTaskNotReadyErrorText)
	require.Nil(t, ticket)

	intent := NodeSlotIntent{Run: binding.Run, Task: spec.Task, Attempt: 1, Weight: spec.Weight}
	ticket, err = c.BeginChoreographyLocalTask(t.Context(), spec.Task, NodeSlotLease{ID: nodeSlotLeaseID(intent), Intent: intent})
	require.NoError(t, err)
	claimHead, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)
	maxPack := c.Limits.MaxPackBytes
	c.Limits.MaxPackBytes = 0
	require.EqualError(t, ticket.Finish(t.Context(), true, ""), choreographyLocalPackBoundMissingErrorText)
	require.NotEmpty(t, ticket.resultOID)
	require.Empty(t, ticket.receiptOID)
	require.False(t, ticket.finished)
	require.Equal(t, spec.Weight, broker.nodeUsed[local.Name])
	require.Equal(t, 1, broker.tasks[schedulingRecoveryNext].remaining)
	require.Equal(t, ticket.claim, remoteChoreographyOID(t, fixture, spec.Branch))
	require.EqualError(t, ticket.Finish(t.Context(), false, ""), choreographyLocalSettlementChangedErrorText)

	resultOID := ticket.resultOID
	c.Limits.MaxPackBytes = 1
	require.Error(t, ticket.Finish(t.Context(), true, ""), "an undersized export budget cannot admit a result")
	require.Equal(t, resultOID, ticket.resultOID)
	require.Empty(t, ticket.receiptOID)
	head, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)
	require.Equal(t, claimHead, head)

	c.Limits.MaxPackBytes = maxPack
	fault := errors.New("local settlement store unavailable")
	store := &schedulingRecoveryDecisionStore{GitChoreographyPersist: persist, err: fault}
	broker.persist = store
	require.ErrorIs(t, ticket.Finish(t.Context(), true, ""), fault)
	require.False(t, ticket.finished)
	require.NotEmpty(t, ticket.receiptOID)
	require.Equal(t, spec.Weight, broker.nodeUsed[local.Name])
	require.Equal(t, 1, broker.tasks[schedulingRecoveryNext].remaining)
	require.Equal(t, ticket.receiptOID, remoteChoreographyOID(t, fixture, spec.Branch))

	store.err = nil
	require.NoError(t, ticket.Finish(t.Context(), true, ""))
	require.NoError(t, ticket.Finish(t.Context(), true, ""))
	require.True(t, ticket.finished)
	require.Zero(t, broker.nodeUsed[local.Name])
	require.Zero(t, broker.tasks[schedulingRecoveryNext].remaining)
	page, err := persist.ReadEvents(t.Context(), claimHead, 4)
	require.NoError(t, err)
	require.Len(t, page.Events, 2, "one Result and one terminal settle the original attempt")
	require.Equal(t, ChoreographyResultAccepted, page.Events[0].Kind)
	require.Equal(t, ChoreographyTerminal, page.Events[1].Kind)
	require.Equal(t, resultOID, page.Events[1].OutputOID)
}

func TestCancelledLegacyPoolReservationDoesNotDropAnotherTasksWeight(t *testing.T) {
	local := LocalNode{Name: schedulingRecoveryNode, Capacity: 1}
	c := &Coordinator{Local: local, Pool: NewPool(nil, nil, local, zerolog.Nop()),
		choreographyBroker: &FirstNodeBroker{tasks: make(map[string]*indexedChoreographyTask)}}
	for _, name := range []string{schedulingRecoveryFinish, schedulingRecoveryNext} {
		c.choreographyBroker.tasks[name] = &indexedChoreographyTask{
			spec: ChoreographyTaskSpec{Task: name, Weight: 1, Placement: PlacementOrchestrator},
		}
	}
	releaseFirst, err := c.ReserveFirstLocalPool(t.Context(), schedulingRecoveryFinish)
	require.NoError(t, err)
	t.Cleanup(releaseFirst)
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	releaseNext, err := c.ReserveFirstLocalPool(cancelled, schedulingRecoveryNext)
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, releaseNext)

	releaseFirst()
	releaseNext, err = c.ReserveFirstLocalPool(t.Context(), schedulingRecoveryNext)
	require.NoError(t, err)
	t.Cleanup(releaseNext)
	releaseFirst()
	duplicate, err := c.ReserveFirstLocalPool(cancelled, schedulingRecoveryFinish)
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, duplicate)
	releaseNext()
	releaseFirst, err = c.ReserveFirstLocalPool(t.Context(), schedulingRecoveryFinish)
	require.NoError(t, err)
	releaseFirst()
}

func TestPackageSettlementReleasesTheEdgeWhenAheadPreparationCannotRun(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		busyNative   bool
	}{
		{name: "native writer in progress", busyNative: true},
		{name: "snapshot unavailable", reason: "capture unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			f := newResultSettlementFixture(t)
			defer f.broker.RegisterResultValidator(f.build.Task, func(Result) error { return nil })()
			acceptPackageFixtureResult(t, f.fixture, f.broker, f.binding, f.build, f.claim,
				f.proposal, "preparation-could-not-run", StatusSucceeded)
			require.True(t, f.broker.tasks[f.build.Task].pendingPackageSettlement)
			require.Equal(t, 1, f.broker.tasks[f.consumer.Task].remaining)
			child := f.broker.tasks[f.consumer.Task]
			child.spec.NeedsPreparedInput = true
			f.broker.preparation = newChoreographyReadyPreparation(f.broker.tasks, nil)
			captures := 0
			f.broker.resolveBindings = func(ctx context.Context, task, _ string) (ChoreographyTaskBindings, error) {
				captures++
				_, pending := findChoreographyPendingSettlement(ctx)
				require.True(t, pending)
				require.Equal(t, child.spec.Task, task)
				return ChoreographyTaskBindings{}, errors.New(tc.reason)
			}
			before, err := f.persist.LedgerHead(ctx)
			require.NoError(t, err)
			requests, event := f.broker.collectSettlementReadiesLocked(ctx, ChoreographyTaskPackageSettlement{TaskID: f.build.Task})
			require.Equal(t, ChoreographyTaskPackageSettled, event.Kind)
			require.Len(t, requests, 1)
			require.Equal(t, child.spec.Task, requests[0].TaskID)

			if tc.busyNative {
				f.broker.nativeInputLane.Lock()
				defer f.broker.nativeInputLane.Unlock()
			}
			settlement := ChoreographyTaskPackageSettlement{TaskID: f.build.Task}
			require.NoError(t, f.broker.SettleTaskPackage(ctx, settlement))
			require.Zero(t, child.remaining)
			require.False(t, child.frameReady)
			if tc.busyNative {
				require.Zero(t, captures)
			} else {
				require.Equal(t, 1, captures)
			}
			page, err := f.persist.ReadEvents(ctx, before, 8)
			require.NoError(t, err)
			require.Len(t, page.Events, 1)
			require.Equal(t, ChoreographyTaskPackageSettled, page.Events[0].Kind)
			require.Equal(t, f.build.Task, page.Events[0].Task)

			settlement.TerminalOID = page.Events[0].TaskOID
			receipt, err := f.persist.PersistTaskPackageSettlementTransaction(ctx,
				ChoreographySettlementTransaction{Settlement: settlement, Preparations: requests})
			require.NoError(t, err)
			require.Zero(t, receipt)
			tip, err := f.persist.LedgerHead(ctx)
			require.NoError(t, err)
			require.Equal(t, page.Cursor, tip, "an already settled package does not append another feed event")
			require.False(t, child.frameReady, "replaying a settlement cannot pretend the unavailable inputs were captured")
		})
	}
}

type schedulingRecoveryInvalidationStore struct {
	invalidationFeedPersist
	stopErr error
}

func (s *schedulingRecoveryInvalidationStore) StopClaims(ctx context.Context) (ChoreographyEventCursor, error) {
	if s.stopErr != nil {
		return ChoreographyEventCursor{}, s.stopErr
	}
	return s.invalidationFeedPersist.StopClaims(ctx)
}

func TestDependencyInvalidationKeepsAffectedPackagesStoppedAfterStopWriteFailure(t *testing.T) {
	oldOID, newOID := strings.Repeat("a", 40), strings.Repeat("b", 40)
	const oldClaim = "provider-accepted"
	fault := errors.New("stop event store unavailable")
	store := &schedulingRecoveryInvalidationStore{stopErr: fault, invalidationFeedPersist: invalidationFeedPersist{
		prepared: map[string]string{oldClaim: oldOID},
		events: []ChoreographyEvent{{Kind: ChoreographyClaimAccepted, Task: schedulingRecoveryFinish, TaskOID: oldClaim},
			{Kind: ChoreographyResultAccepted, Task: schedulingRecoveryFinish, PriorTaskOID: oldClaim}},
	}}
	broker := &FirstNodeBroker{binding: brokerErrorsBinding(), graphRootOID: "root", persist: store,
		budgetWake: make(chan struct{}), tasks: map[string]*indexedChoreographyTask{
			schedulingRecoveryFinish: {spec: ChoreographyTaskSpec{Task: schedulingRecoveryFinish, Package: schedulingRecoveryProvider},
				children: []string{schedulingRecoveryNext}},
		}}
	change := ChoreographyPreparedInputChange{Repository: "source", Package: schedulingRecoveryProvider,
		OldPreparedOID: oldOID, NewPreparedOID: newOID}
	wake := broker.EligibilityWake()
	require.EqualError(t, broker.InvalidatePackagePreparedInput(t.Context(), change), invalidInputLedgerError)
	require.False(t, broker.stopping)
	require.Empty(t, store.request.AffectedTasks)
	select {
	case <-wake:
		t.Fatal("an incomplete dependency graph must not signal a change")
	default:
	}

	broker.tasks[schedulingRecoveryNext] = &indexedChoreographyTask{
		spec: ChoreographyTaskSpec{Task: schedulingRecoveryNext, Package: schedulingRecoveryConsumer},
	}
	require.ErrorIs(t, broker.InvalidatePackagePreparedInput(t.Context(), change), fault)
	require.Equal(t, []string{schedulingRecoveryNext, schedulingRecoveryFinish}, store.request.AffectedTasks)
	require.True(t, broker.stopping)
	require.True(t, broker.invalidated)
	require.False(t, broker.signedStop)
	select {
	case <-wake:
	default:
		t.Fatal("the recorded invalidation did not wake the budget waiter")
	}
	require.ErrorIs(t, broker.WaitClaimBudget(t.Context(), schedulingRecoveryNext, schedulingRecoveryNode), ErrChoreographyRunStopping)
	require.EqualError(t, broker.InvalidatePackagePreparedInput(t.Context(), change), invalidInputAlreadyStoppingError)

	store.stopErr = nil
	cursor, err := broker.StopClaims(t.Context())
	require.NoError(t, err)
	require.Equal(t, "signed-stop", cursor.OID)
	require.Equal(t, newOID, store.request.NewPreparedOID)
}

func TestPackageSettlementTransactionKeepsItsOutcomeWhenAPreparationIsObsolete(t *testing.T) {
	ctx := t.Context()
	f := newResultSettlementFixture(t)
	defer f.broker.RegisterResultValidator(f.build.Task, func(Result) error { return nil })()
	acceptPackageFixtureResult(t, f.fixture, f.broker, f.binding, f.build, f.claim,
		f.proposal, "obsolete-preparation-result", StatusSucceeded)
	terminal := f.broker.tasks[f.build.Task].tip
	before, err := f.persist.LedgerHead(ctx)
	require.NoError(t, err)

	settlement := ChoreographyTaskPackageSettlement{TaskID: f.build.Task, TerminalOID: f.build.ReservationOID}
	transaction := ChoreographySettlementTransaction{Settlement: settlement, Preparations: []ChoreographyFrameReadyRequest{
		{TaskID: f.consumer.Task, Attempt: 1, TaskOID: "old-consumer-tip"},
	}}
	receipt, err := f.persist.PersistTaskPackageSettlementTransaction(ctx, transaction)
	require.EqualError(t, err, choreographyTaskPackageSettlementStateError)
	require.Zero(t, receipt)
	head, err := f.persist.LedgerHead(ctx)
	require.NoError(t, err)
	require.Equal(t, before, head)
	require.Equal(t, 1, f.broker.tasks[f.consumer.Task].remaining)

	transaction.Settlement.TerminalOID = terminal
	receipt, err = f.persist.PersistTaskPackageSettlementTransaction(ctx, transaction)
	require.NoError(t, err)
	require.Zero(t, receipt)
	page, err := f.persist.ReadEvents(ctx, before, 8)
	require.NoError(t, err)
	require.Len(t, page.Events, 1)
	require.Equal(t, ChoreographyTaskPackageSettled, page.Events[0].Kind)
	require.Equal(t, terminal, page.Events[0].TaskOID)
	require.NoError(t, f.broker.SettleTaskPackage(ctx, transaction.Settlement))
	require.Zero(t, f.broker.tasks[f.consumer.Task].remaining)
	require.False(t, f.broker.tasks[f.consumer.Task].frameReady)
	head, err = f.persist.LedgerHead(ctx)
	require.NoError(t, err)
	require.Equal(t, page.Cursor, head, "broker recovery reuses the package event that already landed")
}
