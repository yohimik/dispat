// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"context"
	"syscall"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

type decisionWaitTerminalStore struct {
	*GitChoreographyPersist
	readErr error
}

func (s *decisionWaitTerminalStore) LookupReceipt(ctx context.Context, query ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error) {
	if s.readErr != nil {
		return ChoreographyReceipt{}, false, s.readErr
	}
	return s.GitChoreographyPersist.LookupReceipt(ctx, query)
}

func TestDecisionWaitRetiresAfterAnExactNoClaimDependency(t *testing.T) {
	for _, losesReply := range []bool{false, true} {
		name := "confirmed write"
		if losesReply {
			name = "authenticated replay after lost reply"
		}
		t.Run(name, func(t *testing.T) {
			testDecisionWaitAfterNoClaimDependency(t, losesReply)
		})
	}
}

func testDecisionWaitAfterNoClaimDependency(t *testing.T, losesReply bool) {
	t.Helper()
	s, _, start := newChoreographyElapsedAdmissionFixture(t)
	clk, window := silentNodeFixtureClock(t, s.persist)
	broker := recoverSilentNodeFixture(t, s.persist, clk)
	broker.decisionWaits.init(decisionWaitTestBound, clk, broker.expireDecisionWait)
	var buffer bytes.Buffer
	broker.log = zerolog.New(&buffer).Level(zerolog.DebugLevel)
	logs := &unstoredDecisionFixture{logs: &buffer}
	clk.Advance(window - decisionWaitTestTick)
	store := &decisionWaitTerminalStore{GitChoreographyPersist: s.persist, readErr: syscall.ENOSPC}
	broker.persist = store
	indexed := broker.tasks[s.graph.spec.Task]
	spec := indexed.spec
	inputsDigest, err := ChoreographyReadyInputsDigest(s.graph.binding, spec.Task, nil)
	require.NoError(t, err)
	claim := ChoreographyClaimProposal{ChoreographyRunBinding: s.graph.binding,
		Task: spec.Task, Attempt: 1, Node: choreographyMembershipErrorsPeer, Branch: spec.Branch,
		ExpectedOID: spec.ReservationOID, InputsDigest: inputsDigest,
		ExpectedLedgerOID: start.OID, ProposalID: "terminal-wait-probe",
		GraphRootOID: s.graph.root, MembershipEpochOID: s.graph.complete,
		CapacityAuthorityID: broker.members[choreographyMembershipErrorsPeer].AuthorityID,
		LeaseWeight:         spec.Weight, PickupID: NewChoreographyPickupID()}
	claim.LeaseIntentID = nodeSlotLeaseID(NodeSlotIntent{Run: claim.Run, Task: claim.Task,
		Attempt: claim.Attempt, PickupID: claim.PickupID})

	require.NoError(t, claim.validate())
	_, err = broker.AcceptClaim(t.Context(), claim)
	require.ErrorIs(t, err, store.readErr)
	require.EqualValues(t, decisionWaitTestOneWait, broker.decisionWaits.open.Load())
	require.Equal(t, decisionWaitTestTimer, clk.TimerCount())

	clk.Advance(decisionWaitTestTick)
	if losesReply {
		mailbox := s.persist.opts.Mailbox
		probe := &frameReadyReadbackTransport{transportx: mailbox.remote}
		mailbox.remote = probe
		require.ErrorIs(t, broker.ExpireUnclaimed(t.Context(), spec.Task), errChoreographyAtomicUnresolved)
		require.True(t, probe.pushed)
		require.Positive(t, probe.failedReads)
		require.EqualValues(t, decisionWaitTestOneWait, broker.decisionWaits.open.Load())
		require.Empty(t, logs.lines(t, decisionWaitDependencyClosedMessage))
		mailbox.remote = probe.transportx
	} else {
		require.NoError(t, broker.ExpireUnclaimed(t.Context(), spec.Task))
		require.True(t, broker.tasks[spec.Task].terminal)
		require.Zero(t, broker.decisionWaits.open.Load(), "the successful write resolves the wait before returning")
	}
	terminal, err := s.persist.LedgerHead(t.Context())
	require.NoError(t, err)
	require.NoError(t, broker.fault)
	require.False(t, broker.stopping)
	require.Zero(t, broker.decisionWaits.open.Load())
	require.Zero(t, clk.TimerCount(), "the authenticated dependency cancels the timer immediately")
	recovery := logs.lines(t, decisionWaitDependencyClosedMessage)
	require.Len(t, recovery, 1)
	require.Equal(t, zerolog.LevelInfoValue, recovery[0][zerolog.LevelFieldName])
	require.Empty(t, logs.lines(t, decisionWaitClosedLogMessage), "the broker did not store a separate refusal")

	// The signed terminal resolves the stale proposal even when its peer
	// stays silent. The broker still serves a later request for the refusal.
	clk.Advance(decisionWaitTestBound - decisionWaitTestTick)
	require.Equal(t, decisionWaitTestNoTimer, clk.TimerCount())
	require.NoError(t, broker.fault, "the terminal decides the waiting proposal")
	require.Zero(t, broker.decisionWaits.open.Load())

	store.readErr = nil
	reply, err := broker.AcceptClaim(t.Context(), claim)
	require.NoError(t, err)
	require.True(t, reply.Refused)
	require.Equal(t, ChoreographyRefusalStale, reply.RefusalReason)
	require.Equal(t, terminal.OID, s.ledgerTip(t), "derived stale reply appends no decision")

}

func TestDecisionDependencyRequiresExactFreshEvidence(t *testing.T) {
	for _, tc := range []struct {
		name     string
		mutate   func(*GitChoreographyPersist, *decisionWait)
		resolved bool
	}{
		{name: "signed cancel without its own proposal ID is a task dependency", resolved: true},
		{name: "dependency already durable at failure", mutate: func(_ *GitChoreographyPersist, w *decisionWait) {
			w.ledgerSequence = decisionReplaySecondLedgerSequence
		}},
		{name: "a later task event does not freshen an older refusal", mutate: func(g *GitChoreographyPersist, w *decisionWait) {
			w.ledgerSequence = decisionReplaySecondLedgerSequence
			g.indexSettledEventLocked(ChoreographyEvent{Sequence: decisionReplaySecondLedgerSequence + 1,
				Task: w.claimQuery.Task, Kind: ChoreographyTerminal}, "terminal")
		}},
		{name: "unknown bound position", mutate: func(_ *GitChoreographyPersist, w *decisionWait) {
			w.claimQuery.ExpectedLedgerOID = "different-ledger"
		}},
		{name: "mismatched expected task object", mutate: func(_ *GitChoreographyPersist, w *decisionWait) {
			w.claimQuery.ExpectedOID = "different-reservation"
		}},
		{name: "mismatched expected task attempt", mutate: func(_ *GitChoreographyPersist, w *decisionWait) {
			w.claimQuery.Attempt++
		}},
		{name: "anonymous failure", mutate: func(_ *GitChoreographyPersist, w *decisionWait) {
			w.claimQuery = ChoreographyReceiptQuery{}
		}},
		{name: "durable claim with the same proposal ID", mutate: func(g *GitChoreographyPersist, w *decisionWait) {
			event := &g.events[1]
			event.Kind = ChoreographyClaimAccepted
			event.ProposalID = w.claimQuery.ProposalID
			event.ProposalDigest = "different-digest"
		}},
		{name: "durable receipt outranks derived stale", mutate: func(g *GitChoreographyPersist, w *decisionWait) {
			event := &g.events[1]
			event.Kind = ChoreographyClaimAccepted
			event.ProposalID = w.claimQuery.ProposalID
			event.ProposalDigest = w.claimQuery.ProposalDigest
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDecisionWaitFixture(t, decisionWaitTestBound, &unstoredDecisionPersist{})
			g, query := decisionDependencyTestLedger(t, f)
			g.indexSettledEventLocked(ChoreographyEvent{Sequence: decisionReplaySecondLedgerSequence,
				Task: query.Task, Kind: ChoreographyCancelIssued}, "cancel")
			wait := decisionWait{claimQuery: query, ledgerSequence: decisionReplayFirstLedgerSequence}
			if tc.mutate != nil {
				tc.mutate(g, &wait)
			}
			key := decisionWaitKey{task: query.Task, kind: decisionWaitKindClaim}
			require.Equal(t, tc.resolved, g.provesDecisionDependencyLocked(key, wait))
		})
	}
}

func TestDecisionDependencyKeepsTheRemainingProposalsAtTheirOwnDeadlines(t *testing.T) {
	f := newDecisionWaitFixture(t, decisionWaitTestBound, &unstoredDecisionPersist{})
	g, stale := decisionDependencyTestLedger(t, f)
	b := f.broker
	b.persist = g
	g.bindDecisionDependencyWaits(b)

	// A membership event has already fenced stale before its failed read.
	// The separate current proposal names the position after that event.
	const memberOID = "member"
	g.indexSettledEventLocked(ChoreographyEvent{Sequence: decisionReplaySecondLedgerSequence,
		Task: choreographyMembershipTaskID, Node: stale.Node, Kind: ChoreographyMemberCapacityChanged}, memberOID)
	current := f.proposal(t, stale.Node, memberOID)
	currentQuery, err := FormatClaimReceiptQuery(current)
	require.NoError(t, err)
	cause := syscall.EIO
	key := decisionWaitKey{task: stale.Task, kind: decisionWaitKindClaim}
	b.noteDecisionFailure(decisionFailure{ctx: t.Context(), key: key, node: stale.Node, err: cause, claimQuery: currentQuery})
	f.clock.Advance(decisionWaitTestStep)
	b.noteDecisionFailure(decisionFailure{ctx: t.Context(), key: key, node: stale.Node, err: cause, claimQuery: stale})
	// A Result receipt wait does not acquire a Claim identity just because
	// an anonymous, signed Cancel is recorded on the same task.
	resultKey := decisionWaitKey{task: stale.Task, kind: decisionWaitKindResult}
	b.noteDecisionFailure(decisionFailure{ctx: t.Context(), key: resultKey, node: stale.Node, err: cause})
	// The same eligible dependency proves a distinct continuation when it
	// carries an exact proposal bound at the current position as well.
	continuationKey := decisionWaitKey{task: stale.Task, kind: decisionWaitKindContinuation}
	current.Continuation, current.InputsDigest = true, ""
	continuation, err := FormatClaimReceiptQuery(current)
	require.NoError(t, err)
	b.noteDecisionFailure(decisionFailure{ctx: t.Context(), key: continuationKey, node: stale.Node, err: cause, claimQuery: continuation})

	g.mu.Lock()
	g.indexSettledEventLocked(ChoreographyEvent{Sequence: decisionReplaySecondLedgerSequence + 1,
		Task: stale.Task, Kind: ChoreographyCancelIssued}, "cancel")
	g.resolveDecisionDependenciesLocked()
	g.mu.Unlock()

	f.assertOpen(t, decisionWaitTestTwo)
	remaining := b.decisionWaits.byDecision[key]
	require.Len(t, remaining, 1)
	require.Equal(t, stale, remaining[0].claimQuery)
	require.Contains(t, b.decisionWaits.byDecision, resultKey)
	require.NotContains(t, b.decisionWaits.byDecision, continuationKey)
	partial := f.lines(t, decisionWaitDependencyPartialMessage)
	require.Len(t, partial, 1)
	require.Equal(t, zerolog.LevelDebugValue, partial[0][zerolog.LevelFieldName])
	require.Len(t, f.lines(t, decisionWaitDependencyClosedMessage), 1)

	f.clock.Advance(decisionWaitTestBound - decisionWaitTestTick)
	require.NoError(t, b.fault, "the newer waits keep the deadline they opened with")
	f.clock.Advance(decisionWaitTestTick)
	require.True(t, isUndecidedDecisionStop(b.fault))
	f.assertOpen(t, decisionWaitNoneOpen)
}

func decisionDependencyTestLedger(t *testing.T, f *decisionWaitFixture) (*GitChoreographyPersist, ChoreographyReceiptQuery) {
	t.Helper()
	p := f.proposal(t, unstoredDecisionPeer, unstoredDecisionLedgerHead)
	query, err := FormatClaimReceiptQuery(p)
	require.NoError(t, err)
	g := &GitChoreographyPersist{
		opts: GitChoreographyOptions{Binding: f.binding, GraphRootOID: f.broker.graphRootOID,
			BootstrapProtocol: ChoreographyDependencyScopedProtocolVersion},
		tasks:      map[string]ChoreographyTaskSpec{f.spec.Task: f.spec},
		eventIndex: make(map[string]uint64),
	}
	g.indexSettledEventLocked(ChoreographyEvent{Sequence: decisionReplayFirstLedgerSequence,
		Task: choreographyRunTaskID, Kind: ChoreographyExecutionStarted}, query.ExpectedLedgerOID)
	return g, query
}
