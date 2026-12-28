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
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

type pendingDependencyLookupFailure struct{ transportx }

func (pendingDependencyLookupFailure) ListRemoteHeads(context.Context, string, string) ([]gitx.RemoteHead, error) {
	return nil, syscall.ENOSPC
}

func (pendingDependencyLookupFailure) ListRemoteHeadsExact(context.Context, string, []string) ([]gitx.RemoteHead, error) {
	return nil, syscall.ENOSPC
}

func TestDecisionDependencyReadbackPreservesDurableOrdering(t *testing.T) {
	for _, tc := range []struct {
		name       string
		beforeWait bool
		losesReply bool
		mixed      bool
		repeated   bool
	}{
		{name: "fresh immediate"},
		{name: "fresh delayed", losesReply: true},
		{name: "older immediate", beforeWait: true},
		{name: "older delayed", beforeWait: true, losesReply: true},
		{name: "waits on both sides of a delayed confirmation", losesReply: true, mixed: true},
		{name: "same proposal repeated while its earlier evidence stays live", losesReply: true, repeated: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, _, start := newChoreographyElapsedAdmissionFixture(t)
			clk, window := silentNodeFixtureClock(t, f.persist)
			broker := recoverSilentNodeFixture(t, f.persist, clk)
			broker.decisionWaits.init(decisionWaitTestBound, clk, broker.expireDecisionWait)
			clk.Advance(window - decisionWaitTestTick)
			var buffer bytes.Buffer
			broker.log = zerolog.New(&buffer).Level(zerolog.DebugLevel)
			logs := &unstoredDecisionFixture{logs: &buffer}

			claim := pendingDependencyTestClaim(t, f, broker, start)
			spec := broker.tasks[claim.Task].spec
			mailbox := f.persist.opts.Mailbox
			remote := mailbox.remote
			failLookup := func(proposalID string) {
				claim.ProposalID, claim.PickupID = proposalID, NewChoreographyPickupID()
				claim.LeaseIntentID = nodeSlotLeaseID(NodeSlotIntent{Run: claim.Run, Task: claim.Task,
					Attempt: claim.Attempt, PickupID: claim.PickupID})
				failPendingDependencyLookup(t, mailbox, broker, claim)
				require.Equal(t, decisionWaitTestTimer, clk.TimerCount())
			}
			if !tc.beforeWait {
				failLookup("before-no-claim")
			}
			clk.Advance(decisionWaitTestTick)
			probe := &frameReadyReadbackTransport{transportx: remote}
			if tc.losesReply {
				mailbox.remote = probe
			}
			err := broker.ExpireUnclaimed(t.Context(), spec.Task)
			mailbox.remote = remote
			if tc.losesReply {
				require.ErrorIs(t, err, errChoreographyAtomicUnresolved)
				require.True(t, probe.pushed)
				require.Positive(t, probe.failedReads)
				require.Equal(t, start.Sequence, f.persist.sequence, "the landed transaction is absent from the local index")
			} else {
				require.NoError(t, err)
			}
			landed := f.ledgerTip(t)
			require.NotEqual(t, start.OID, landed, "the remote accepted the dependency before any later wait opens")
			if tc.beforeWait || tc.mixed {
				clk.Advance(decisionWaitTestTick)
				failLookup("after-no-claim")
			}
			if tc.repeated {
				clk.Advance(decisionWaitTestTick)
				failPendingDependencyLookup(t, mailbox, broker, claim)
				key := decisionWaitKey{task: spec.Task, kind: decisionWaitKindClaim}
				require.Len(t, broker.decisionWaits.byDecision[key], 1)
			}
			head, err := f.persist.LedgerHead(t.Context())
			require.NoError(t, err)
			require.Equal(t, landed, head.OID)
			reply, err := broker.AcceptClaim(t.Context(), claim)
			require.NoError(t, err)
			require.Equal(t, ChoreographyRefusalStale, reply.RefusalReason)
			require.Equal(t, landed, f.ledgerTip(t), "the derived refusal leaves the ledger at the dependency")

			logBefore := logs.lines(t, decisionWaitDependencyPartialMessage)
			logClosed := logs.lines(t, decisionWaitDependencyClosedMessage)
			if tc.mixed {
				require.Len(t, logBefore, 1)
				require.Equal(t, zerolog.LevelDebugValue, logBefore[0][zerolog.LevelFieldName])
				key := decisionWaitKey{task: spec.Task, kind: decisionWaitKindClaim}
				remaining := broker.decisionWaits.byDecision[key]
				require.Len(t, remaining, 1)
				require.Equal(t, claim.ProposalID, remaining[0].claimQuery.ProposalID)
			} else {
				require.Empty(t, logBefore)
			}
			if tc.beforeWait || tc.mixed {
				require.Empty(t, logClosed)
				require.Equal(t, decisionWaitTestTimer, clk.TimerCount())
				clk.Advance(decisionWaitTestBound - decisionWaitTestTick)
				require.NoError(t, broker.fault, "the surviving wait keeps its own deadline")
				clk.Advance(decisionWaitTestTick)
				require.True(t, isUndecidedDecisionStop(broker.fault))
				return
			}
			require.Len(t, logClosed, 1)
			require.Zero(t, clk.TimerCount())
			clk.Advance(decisionWaitTestBound)
			require.NoError(t, broker.fault)
		})
	}
}

type pendingDependencyUnobservedPush struct {
	transportx
	attempted bool
}

func (p *pendingDependencyUnobservedPush) PushAtomicAdvances(context.Context, string, []gitx.BranchAdvance) error {
	p.attempted = true
	return gitx.ErrPushUnknown
}

func (p *pendingDependencyUnobservedPush) ListRemoteHeadsExact(ctx context.Context, endpoint string,
	branches []string) ([]gitx.RemoteHead, error) {
	if p.attempted {
		return nil, syscall.EIO
	}
	return p.transportx.ListRemoteHeadsExact(ctx, endpoint, branches)
}

func TestDecisionDependencyRequiresAnObservationThatOrdersAnUnknownPush(t *testing.T) {
	for _, tc := range []struct {
		name       string
		applyFirst bool
		observed   bool
		laterWait  bool
	}{
		{name: "landed before wait without an observation", applyFirst: true},
		{name: "landed after wait without an observation"},
		{name: "authoritative old head after wait proves later durability", observed: true},
		{name: "old-head observation counts only for waits already open", observed: true, laterWait: true},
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
			probe := &pendingDependencyUnobservedPush{transportx: remote}
			mailbox.remote = probe
			require.ErrorIs(t, broker.ExpireUnclaimed(t.Context(), claim.Task), errChoreographyAtomicUnresolved)
			require.True(t, probe.attempted)
			require.NotNil(t, g.pending)
			mailbox.remote = remote

			refs, err := g.pending.refAdvances(g.opts.Ledger.Branch)
			require.NoError(t, err)
			landed := g.pending.newLedger()
			apply := func() {
				require.NoError(t, remote.PushAtomicAdvances(t.Context(), mailbox.endpoint, refs))
				require.Equal(t, landed, f.ledgerTip(t), "the bare remote is observed without refreshing the broker")
			}
			if tc.applyFirst {
				apply()
			}
			clk.Advance(decisionWaitTestTick)
			failPendingDependencyLookup(t, mailbox, broker, claim)
			require.Equal(t, start.Sequence, g.sequence)
			require.Equal(t, decisionWaitTestTimer, clk.TimerCount())
			if tc.observed {
				head, err := g.LedgerHead(t.Context())
				require.NoError(t, err)
				require.Equal(t, start.OID, head.OID, "an authoritative read during the wait still sees the old head")
				require.Equal(t, decisionWaitTestTimer, clk.TimerCount())
			}
			if tc.laterWait {
				clk.Advance(decisionWaitTestTick)
				claim.ProposalID = "after-old-head"
				failPendingDependencyLookup(t, mailbox, broker, claim)
			}
			clk.Advance(decisionWaitTestTick)
			if !tc.applyFirst {
				apply()
			}
			head, err := g.LedgerHead(t.Context())
			require.NoError(t, err)
			require.Equal(t, landed, head.OID)
			if tc.observed && !tc.laterWait {
				require.Zero(t, broker.decisionWaits.open.Load())
				require.Zero(t, clk.TimerCount())
			} else {
				require.EqualValues(t, decisionWaitTestOneWait, broker.decisionWaits.open.Load())
				require.Equal(t, decisionWaitTestTimer, clk.TimerCount())
			}
			if tc.laterWait {
				key := decisionWaitKey{task: claim.Task, kind: decisionWaitKindClaim}
				remaining := broker.decisionWaits.byDecision[key]
				require.Len(t, remaining, 1)
				require.Equal(t, claim.ProposalID, remaining[0].claimQuery.ProposalID)
			}
			clk.Advance(decisionWaitTestBound - 2*decisionWaitTestTick)
			require.NoError(t, broker.fault, "the surviving wait has one tick left")
			clk.Advance(decisionWaitTestTick)
			require.Equal(t, !tc.observed || tc.laterWait, isUndecidedDecisionStop(broker.fault))
		})
	}
}

func TestDecisionDependencyUncertaintyAppliesOnlyToTheExactPendingRecord(t *testing.T) {
	f := newDecisionWaitFixture(t, decisionWaitTestBound, &unstoredDecisionPersist{})
	g, query := decisionDependencyTestLedger(t, f)
	key := decisionWaitKey{task: query.Task, kind: decisionWaitKindClaim}
	event := ChoreographyEvent{Sequence: decisionReplaySecondLedgerSequence, Task: query.Task, Kind: ChoreographyCancelIssued}
	g.indexSettledEventLocked(event, "confirmed-record")
	wait := decisionWait{claimQuery: query, ledgerSequence: decisionReplayFirstLedgerSequence,
		uncertainPush: &decisionDependencyPush{firstSequence: decisionReplaySecondLedgerSequence, ledgerOIDs: []string{"confirmed-record"}}}
	require.False(t, g.provesDecisionDependencyLocked(key, wait))
	wait.uncertainPush = &decisionDependencyPush{firstSequence: decisionReplaySecondLedgerSequence, ledgerOIDs: []string{"different-record"}}
	require.True(t, g.provesDecisionDependencyLocked(key, wait), "a different transaction may use the same ledger sequence")
}

func pendingDependencyTestClaim(t *testing.T, f *choreographyMembershipErrorsSetup, broker *FirstNodeBroker,
	start ChoreographyEventCursor) ChoreographyClaimProposal {
	t.Helper()
	spec := broker.tasks[f.graph.spec.Task].spec
	inputs, err := ChoreographyReadyInputsDigest(f.graph.binding, spec.Task, nil)
	require.NoError(t, err)
	peer := choreographyMembershipErrorsPeer
	proposal := ChoreographyClaimProposal{ChoreographyRunBinding: f.graph.binding,
		Task: spec.Task, Attempt: 1, Node: peer, Branch: spec.Branch, ProposalID: "pending-dependency",
		PickupID: NewChoreographyPickupID(), ExpectedOID: spec.ReservationOID,
		InputsDigest: inputs, ExpectedLedgerOID: start.OID, GraphRootOID: f.graph.root,
		MembershipEpochOID: f.graph.complete, CapacityAuthorityID: broker.members[peer].AuthorityID,
		LeaseWeight: spec.Weight}
	proposal.LeaseIntentID = nodeSlotLeaseID(NodeSlotIntent{Run: proposal.Run, Task: proposal.Task,
		Attempt: proposal.Attempt, PickupID: proposal.PickupID})
	return proposal
}

func failPendingDependencyLookup(t *testing.T, mailbox *GitMailbox, broker *FirstNodeBroker, claim ChoreographyClaimProposal) {
	t.Helper()
	remote := mailbox.remote
	mailbox.remote = pendingDependencyLookupFailure{remote}
	_, err := broker.AcceptClaim(t.Context(), claim)
	mailbox.remote = remote
	require.ErrorIs(t, err, syscall.ENOSPC)
}
