// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"
)

type continuationRepairReceiptStore struct {
	*GitChoreographyPersist
	broker             *FirstNodeBroker
	proposal           string
	err                error
	reads              int
	waitsBeforeRefusal int32
}

func (s *continuationRepairReceiptStore) LookupReceipt(ctx context.Context, query ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error) {
	if s.proposal == query.ProposalID {
		s.reads++
		if s.err != nil {
			return ChoreographyReceipt{}, false, s.err
		}
	}
	return s.GitChoreographyPersist.LookupReceipt(ctx, query)
}

func (s *continuationRepairReceiptStore) persistRefusalDecision(ctx context.Context, proposal ChoreographyClaimProposal, reason string) (ChoreographyReceipt, bool, error) {
	if s.proposal == proposal.ProposalID {
		s.waitsBeforeRefusal = s.broker.decisionWaits.open.Load()
	}
	return s.GitChoreographyPersist.persistRefusalDecision(ctx, proposal, reason)
}

type continuationRepairCompositionFixture struct {
	settlementTransactionFixture
	store     *continuationRepairReceiptStore
	scheduler *clock.Mock
	entry     *choreographyPendingContinuation
}

func newContinuationRepairCompositionFixture(t *testing.T, land bool) continuationRepairCompositionFixture {
	t.Helper()
	store := &continuationRepairReceiptStore{}
	mock := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: decisionWaitTestStart}})
	fixture := newSettlementTransactionFixtureFrom(t, settlementFixtureSettings{
		tasks: []ChoreographyTaskSpec{{Task: "core:build", Package: "core"},
			{Task: "consumer:build", Package: "consumer", Predecessors: []string{"core:build"}, NeedsPreparedInput: true}},
		isResultHeld: settlementResultHeld,
		adjustOptions: func(options *FirstNodeBrokerOptions) {
			options.Clock = mock
			options.DecisionDuration = decisionWaitTestBound
		},
		beforeBuildClaim: func(broker *FirstNodeBroker, persist *GitChoreographyPersist) {
			store.GitChoreographyPersist = persist
			store.broker = broker
			broker.persist = store
		},
	})
	proposal := fixture.heldContinuation(t)
	query, err := FormatClaimReceiptQuery(proposal)
	require.NoError(t, err)
	entry := fixture.broker.registerContinuation(t.Context(), nodeAResultOf(fixture.build.Task), proposal, query.ProposalDigest)
	if land {
		_, err := fixture.broker.AcceptResult(t.Context(), fixture.heldResult, fixture.heldPayload(t))
		require.NoError(t, err)
		fixture.noteBuildTerminal()
		fixture.awaitPreparation(t)
	}
	fixture.stopPreparation()
	store.proposal = proposal.ProposalID
	return continuationRepairCompositionFixture{
		settlementTransactionFixture: fixture, store: store, scheduler: mock, entry: entry,
	}
}

func (f continuationRepairCompositionFixture) armWait(t *testing.T) error {
	t.Helper()
	cause := newDecisionWaitGitFailure(t)
	f.broker.mu.Lock()
	f.broker.noteDecisionFailure(decisionFailure{ctx: t.Context(),
		key:  decisionWaitKey{task: f.entry.proposal.Task, kind: decisionWaitKindContinuation},
		node: f.entry.proposal.Node, err: cause, absentProposalDigest: f.entry.digest})
	f.broker.mu.Unlock()
	require.Equal(t, int32(decisionWaitTestOneWait), f.broker.decisionWaits.open.Load())
	return cause
}

func (f continuationRepairCompositionFixture) leaveLandedSettlementFenced(t *testing.T) {
	t.Helper()
	readback := &settlementUnreadPush{
		transportx: f.remote.load(), ledgerBranch: f.persist.opts.Ledger.Branch, unreadable: true,
	}
	f.remote.use(readback)
	require.ErrorIs(t, f.settle(t), errChoreographyAtomicUnresolved)
	require.NotNil(t, f.entry.admitted, "the landed transaction carries the original continuation")
	require.False(t, f.entry.decided, "the failed application has not adopted that continuation")
	readback.unreadable = false
	_, err := f.persist.LedgerHead(t.Context())
	require.NoError(t, err, "readback proves the signed transaction landed")
	f.broker.mu.Lock()
	err = f.broker.latchSettlementApplyFailure(ChoreographyTaskPackageSettled, f.build.Task, brokerErrorsCause)
	f.broker.mu.Unlock()
	require.ErrorIs(t, err, brokerErrorsCause)
	require.ErrorIs(t, f.broker.settlementApplyFence.err, errChoreographyAtomicUnresolved)
}

func TestContinuationRepairLookupErrorKeepsFenceAndWait(t *testing.T) {
	f := newContinuationRepairCompositionFixture(t, true)
	f.armWait(t)
	f.leaveLandedSettlementFenced(t)
	f.store.err = newDecisionWaitGitFailure(t)
	events := f.eventCount()
	require.ErrorIs(t, f.settle(t), f.store.err)
	require.Equal(t, 1, f.store.reads)
	require.Equal(t, events, f.eventCount())
	require.ErrorIs(t, f.broker.settlementApplyFence.err, brokerErrorsCause)
	require.Equal(t, int32(decisionWaitTestOneWait), f.broker.decisionWaits.open.Load())
	require.Equal(t, decisionWaitTestTimer, f.scheduler.TimerCount())
}

func TestContinuationRepairMissingReceiptKeepsTheOriginalBound(t *testing.T) {
	f := newContinuationRepairCompositionFixture(t, false)
	cause := f.armWait(t)
	f.broker.mu.Lock()
	answered, err := f.broker.adoptSignedContinuationLocked(t.Context(), f.entry)
	f.broker.mu.Unlock()
	require.NoError(t, err)
	require.False(t, answered)
	require.Equal(t, 1, f.store.reads)
	require.Equal(t, decisionWaitTestTimer, f.scheduler.TimerCount())
	f.scheduler.Advance(decisionWaitTestBound - decisionWaitTestTick)
	require.NoError(t, f.broker.fault)
	f.scheduler.Advance(decisionWaitTestTick)
	require.True(t, isUndecidedDecisionStop(f.broker.fault))
	require.ErrorIs(t, f.broker.fault, cause)
}

func TestContinuationRepairAdoptsTheMatchingReceiptOnce(t *testing.T) {
	f := newContinuationRepairCompositionFixture(t, true)
	f.armWait(t)
	f.leaveLandedSettlementFenced(t)
	ledger, err := f.persist.LedgerHead(t.Context())
	require.NoError(t, err)
	events := f.eventCount()
	applied := 0
	f.broker.onClaimAccepted = func(ChoreographyTaskSpec, ChoreographyTaskBindings) { applied++ }

	require.NoError(t, f.settle(t))
	require.Equal(t, 1, f.store.reads)
	require.True(t, f.entry.receipt.Accepted)
	require.Zero(t, f.broker.decisionWaits.open.Load())
	require.Equal(t, decisionWaitTestNoTimer, f.scheduler.TimerCount())
	require.Equal(t, 1, applied)
	use := f.broker.nodeUsed[f.entry.proposal.Node]
	require.NoError(t, f.settle(t))
	after, err := f.persist.LedgerHead(t.Context())
	require.NoError(t, err)
	require.Equal(t, ledger, after)
	require.Equal(t, events, f.eventCount())
	require.Equal(t, 1, applied)
	require.Equal(t, use, f.broker.nodeUsed[f.entry.proposal.Node])
	require.Equal(t, 1, f.store.reads, "the already decided continuation needs no second lookup")
}

func TestContinuationOrdinaryLookupFailureRecordsOneRefusal(t *testing.T) {
	f := newContinuationRepairCompositionFixture(t, false)
	f.store.err = newDecisionWaitGitFailure(t)
	f.broker.mu.Lock()
	f.broker.answerFoundContinuationLocked(t.Context(), f.entry)
	f.broker.mu.Unlock()
	refusals := f.eventsOf(ChoreographyClaimRefused, f.entry.proposal.Task)
	require.Len(t, refusals, 1)
	require.Equal(t, f.entry.proposal.ProposalID, refusals[0].ProposalID)
	require.Equal(t, 1, f.store.reads)
	require.True(t, f.entry.decided)
	require.True(t, f.entry.receipt.Refused)
	require.Equal(t, int32(decisionWaitTestOneWait), f.store.waitsBeforeRefusal,
		"the typed receipt read failure opens a wait before the ordinary refusal")
	f.broker.mu.Lock()
	f.broker.answerFoundContinuationLocked(t.Context(), f.entry)
	f.broker.mu.Unlock()
	require.Len(t, f.eventsOf(ChoreographyClaimRefused, f.entry.proposal.Task), 1)
	require.Equal(t, 1, f.store.reads)
}
