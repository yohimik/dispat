// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"fmt"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

type dependencyRefusedRetry struct {
	transportx
	firstUnknown bool
	attempts     int
}

func (p *dependencyRefusedRetry) PushAtomicAdvances(context.Context, string, []gitx.BranchAdvance) error {
	p.attempts++
	if p.firstUnknown && p.attempts == 1 {
		return gitx.ErrPushUnknown
	}
	return gitx.ErrRemoteRefused
}

func (p *dependencyRefusedRetry) ListRemoteHeadsExact(ctx context.Context, endpoint string,
	branches []string) ([]gitx.RemoteHead, error) {
	if p.firstUnknown && p.attempts == 1 {
		return nil, syscall.EIO
	}
	return p.transportx.ListRemoteHeadsExact(ctx, endpoint, branches)
}

func TestDecisionDependencyRefusedRetryPreservesTheEarlierReceiveOrder(t *testing.T) {
	for _, tc := range []struct {
		name              string
		waitFirst         bool
		observeAfterRetry bool
	}{
		{name: "the first receive lands before the proposal fails"},
		{name: "the retry observes the old ledger during an existing wait", waitFirst: true},
		{name: "a wait opened after refusal has its own old-head witness", observeAfterRetry: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, _, start := newChoreographyElapsedAdmissionFixture(t)
			clk, window := silentNodeFixtureClock(t, f.persist)
			broker := recoverSilentNodeFixture(t, f.persist, clk)
			broker.decisionWaits.init(decisionWaitTestBound, clk, broker.expireDecisionWait)
			clk.Advance(window)
			claim := pendingDependencyTestClaim(t, f, broker, start)
			g := f.persist
			mailbox := g.opts.Mailbox
			remote := mailbox.remote
			probe := &dependencyRefusedRetry{transportx: remote, firstUnknown: true}
			mailbox.remote = probe
			require.ErrorIs(t, broker.ExpireUnclaimed(t.Context(), claim.Task), errChoreographyAtomicUnresolved)
			require.NotNil(t, g.pending)
			refs, err := g.pending.refAdvances(g.opts.Ledger.Branch)
			require.NoError(t, err)
			landed := g.pending.newLedger()
			if tc.waitFirst {
				failPendingDependencyLookup(t, mailbox, broker, claim)
			}
			require.ErrorIs(t, broker.ExpireUnclaimed(t.Context(), claim.Task), errChoreographyAtomicRefused)
			require.Nil(t, g.pending, "a definitive refusal still releases the transaction fence")
			require.Equal(t, start.OID, f.ledgerTip(t))
			require.Equal(t, 3, probe.attempts, "the later two attempts were refused")
			mailbox.remote = remote
			if tc.observeAfterRetry {
				failPendingDependencyLookup(t, mailbox, broker, claim)
				old, err := g.LedgerHead(t.Context())
				require.NoError(t, err)
				require.Equal(t, start.OID, old.OID)
			}

			clk.Advance(decisionWaitTestTick)
			require.NoError(t, remote.PushAtomicAdvances(t.Context(), mailbox.endpoint, refs), "deliver the first atomic receive")
			require.Equal(t, landed, f.ledgerTip(t))
			require.Equal(t, start.Sequence, g.sequence)
			if !tc.waitFirst && !tc.observeAfterRetry {
				clk.Advance(decisionWaitTestTick)
				failPendingDependencyLookup(t, mailbox, broker, claim)
			}
			require.Equal(t, decisionWaitTestTimer, clk.TimerCount())

			head, err := g.LedgerHead(t.Context())
			require.NoError(t, err)
			require.Equal(t, landed, head.OID)
			reply, err := broker.AcceptClaim(t.Context(), claim)
			require.NoError(t, err)
			require.Equal(t, ChoreographyRefusalStale, reply.RefusalReason)
			require.Equal(t, landed, f.ledgerTip(t))
			if tc.waitFirst || tc.observeAfterRetry {
				require.Zero(t, broker.decisionWaits.open.Load())
				require.Zero(t, clk.TimerCount())
				clk.Advance(decisionWaitTestBound)
				require.NoError(t, broker.fault)
				return
			}
			require.EqualValues(t, decisionWaitTestOneWait, broker.decisionWaits.open.Load())
			require.Equal(t, decisionWaitTestTimer, clk.TimerCount())
			clk.Advance(decisionWaitTestBound - decisionWaitTestTick)
			require.NoError(t, broker.fault)
			clk.Advance(decisionWaitTestTick)
			require.True(t, isUndecidedDecisionStop(broker.fault))
		})
	}
}

func TestDecisionDependencyStandaloneRefusalKeepsSubsequentFreshness(t *testing.T) {
	f, _, start := newChoreographyElapsedAdmissionFixture(t)
	clk, window := silentNodeFixtureClock(t, f.persist)
	broker := recoverSilentNodeFixture(t, f.persist, clk)
	broker.decisionWaits.init(decisionWaitTestBound, clk, broker.expireDecisionWait)
	clk.Advance(window)
	claim := pendingDependencyTestClaim(t, f, broker, start)
	mailbox := f.persist.opts.Mailbox
	remote := mailbox.remote
	probe := &dependencyRefusedRetry{transportx: remote}
	mailbox.remote = probe
	require.ErrorIs(t, broker.ExpireUnclaimed(t.Context(), claim.Task), errChoreographyAtomicRefused)
	require.Nil(t, f.persist.pending)
	require.Nil(t, f.persist.retiredDecisionPushes, "a standalone refusal creates no ordering uncertainty")
	require.Equal(t, 2, probe.attempts)
	require.Equal(t, start.OID, f.ledgerTip(t))

	mailbox.remote = remote
	failPendingDependencyLookup(t, mailbox, broker, claim)
	clk.Advance(decisionWaitTestTick)
	require.NoError(t, broker.ExpireUnclaimed(t.Context(), claim.Task))
	require.Zero(t, broker.decisionWaits.open.Load())
	require.Zero(t, clk.TimerCount())
	clk.Advance(decisionWaitTestBound)
	require.NoError(t, broker.fault)
}

func TestDecisionDependencyRetiredReceivesKeepBoundedFrontierEvidence(t *testing.T) {
	f := newDecisionWaitFixture(t, decisionWaitTestBound, &unstoredDecisionPersist{})
	g, query := decisionDependencyTestLedger(t, f)
	key := decisionWaitKey{task: query.Task, kind: decisionWaitKindClaim}
	first := &decisionDependencyPush{oldLedger: g.ledgerTip, firstSequence: decisionReplaySecondLedgerSequence,
		ledgerOIDs: []string{"first-confirmed"}}
	g.rememberRetiredDecisionPushLocked(first)
	snapshot := g.retiredDecisionPushes

	g.rememberRetiredDecisionPushLocked(first)
	require.Same(t, snapshot, g.retiredDecisionPushes, "repeating the same receive does not consume another slot")

	// Multiple detached receives may compete on one lease. Keep the known
	// identities and bound the range that has lost exact provenance.
	for index := 1; index <= decisionDependencyRetainedPushLimit; index++ {
		g.rememberRetiredDecisionPushLocked(&decisionDependencyPush{
			oldLedger: first.oldLedger, firstSequence: first.firstSequence,
			ledgerOIDs: []string{fmt.Sprintf("candidate-%d", index), fmt.Sprintf("candidate-tail-%d", index)},
		})
	}
	current := g.retiredDecisionPushes
	require.Equal(t, decisionDependencyRetainedPushLimit, current.count)
	require.Equal(t, first.firstSequence+1, current.overflowEnd)
	require.Equal(t, 1, snapshot.count, "earlier waits keep their own immutable view")
	require.Zero(t, snapshot.overflowEnd)
	require.True(t, current.includes(ChoreographyEvent{Sequence: first.firstSequence + 1, LedgerOID: "overflow-tail"}))
	require.False(t, current.includes(ChoreographyEvent{Sequence: first.firstSequence + 2, LedgerOID: "later-record"}))

	g.indexSettledEventLocked(ChoreographyEvent{Sequence: first.firstSequence,
		Task: query.Task, Kind: ChoreographyCancelIssued}, "different-winner")
	g.pruneRetiredDecisionPushesLocked()
	require.Nil(t, g.retiredDecisionPushes, "advancing the signed head releases tracking at the old lease")

	earlier := decisionWait{claimQuery: query, ledgerSequence: decisionReplayFirstLedgerSequence, retiredPushes: snapshot}
	require.True(t, g.provesDecisionDependencyLocked(key, earlier), "an unrelated candidate is distinct from the exactly retained receive")
	earlier.retiredPushes = current
	require.False(t, g.provesDecisionDependencyLocked(key, earlier), "a wait whose evidence overflowed needs an authoritative observation")
}

func TestDecisionDependencyAnIndexedPrefixKeepsTheRestOfARetiredReceiveUncertain(t *testing.T) {
	f := newDecisionWaitFixture(t, decisionWaitTestBound, &unstoredDecisionPersist{})
	g, query := decisionDependencyTestLedger(t, f)
	broker := f.broker
	broker.persist = g
	g.bindDecisionDependencyWaits(broker)
	first := decisionReplaySecondLedgerSequence
	g.rememberRetiredDecisionPushLocked(&decisionDependencyPush{oldLedger: g.ledgerTip,
		firstSequence: first, ledgerOIDs: []string{"prefix", "terminal"}})

	// A replay authenticates the first record but fails to read the next.
	// This membership event of another node does not overtake the claim.
	g.indexSettledEventLocked(ChoreographyEvent{Sequence: first, Task: choreographyMembershipTaskID,
		Node: unstoredDecisionFirstNode, Kind: ChoreographyMemberCapacityChanged}, "prefix")
	key := decisionWaitKey{task: query.Task, kind: decisionWaitKindClaim}
	broker.noteDecisionFailure(decisionFailure{ctx: t.Context(), key: key, node: query.Node,
		err: syscall.EIO, claimQuery: query})

	g.indexSettledEventLocked(ChoreographyEvent{Sequence: first + 1, Task: query.Task,
		Kind: ChoreographyCancelIssued}, "terminal")
	g.pruneRetiredDecisionPushesLocked()
	g.resolveDecisionDependenciesLocked()
	require.Nil(t, g.retiredDecisionPushes)
	f.assertOpen(t, decisionWaitTestOneWait)
	f.clock.Advance(decisionWaitTestBound)
	require.True(t, isUndecidedDecisionStop(broker.fault))
	f.assertOpen(t, decisionWaitNoneOpen)
}
