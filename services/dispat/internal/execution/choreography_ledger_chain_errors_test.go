// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	ledgerChainErrorsTaskBranch = "task-branch"
	ledgerChainErrorsSlotBranch = "slot-branch"
	ledgerChainErrorsOldLedger  = "ledger-old"
	ledgerChainErrorsNewLedger  = "ledger-new"
	ledgerChainErrorsIdentity   = "identity"
	ledgerChainErrorsReceipt    = "receipt"
	ledgerChainErrorsDigest     = "digest"
)

func TestLedgerChainErrorsRefusesTransactionsWithRefGaps(t *testing.T) {
	rows := []struct {
		name      string
		mutations []choreographyLedgerMutation
		branch    string
	}{
		{name: "task ref", branch: ledgerChainErrorsTaskBranch, mutations: []choreographyLedgerMutation{
			{TaskBranch: ledgerChainErrorsTaskBranch, OldTaskOID: "a", NewTaskOID: "b"},
			{TaskBranch: ledgerChainErrorsTaskBranch, OldTaskOID: "c", NewTaskOID: "d"}}},
		{name: "slot ref", branch: ledgerChainErrorsSlotBranch, mutations: []choreographyLedgerMutation{
			{SlotBranch: ledgerChainErrorsSlotBranch, OldSlotOID: "a", NewSlotOID: "b"},
			{SlotBranch: ledgerChainErrorsSlotBranch, OldSlotOID: "c", NewSlotOID: "d"}}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			push := &choreographyAtomicPush{mutations: row.mutations, oldLedger: ledgerChainErrorsOldLedger,
				newLedgers: []string{"one", ledgerChainErrorsNewLedger}}
			refs, err := push.refAdvances("ledger")
			require.EqualError(t, err, "execution: ledger transaction moves "+row.branch+" from c although its earlier event left it at b")
			require.Nil(t, refs)
		})
	}
}

// TestLedgerChainErrorsPendingIndexNeedsTheExactTransaction answers a reader's
// index against one pending transaction per row that the index does not
// describe exactly; each is refused as an unresolved CAS.
func TestLedgerChainErrorsPendingIndexNeedsTheExactTransaction(t *testing.T) {
	event := ChoreographyEvent{Sequence: 2, Kind: ChoreographyClaimAccepted, Task: "core:build"}
	pending := func() *choreographyAtomicPush {
		return &choreographyAtomicPush{mutations: []choreographyLedgerMutation{{Event: event}},
			oldLedger: ledgerChainErrorsOldLedger, newLedgers: []string{ledgerChainErrorsNewLedger}}
	}
	indexed := func() *GitChoreographyPersist {
		settled := event
		settled.LedgerOID = ledgerChainErrorsNewLedger
		return &GitChoreographyPersist{ledgerTip: ledgerChainErrorsNewLedger, sequence: 2,
			eventIndex: map[string]uint64{ledgerChainErrorsOldLedger: 1, ledgerChainErrorsNewLedger: 2},
			events:     []ChoreographyEvent{{Sequence: 1}, settled}, eventOIDs: []string{ledgerChainErrorsOldLedger, ledgerChainErrorsNewLedger}}
	}
	rows := []struct {
		name    string
		prepare func(*GitChoreographyPersist, *choreographyAtomicPush)
	}{
		{name: "prior ledger unknown", prepare: func(g *GitChoreographyPersist, _ *choreographyAtomicPush) {
			delete(g.eventIndex, ledgerChainErrorsOldLedger)
		}},
		{name: "event expected another ledger", prepare: func(_ *GitChoreographyPersist, p *choreographyAtomicPush) {
			p.mutations[0].ExpectedLedgerOID = "elsewhere"
		}},
		{name: "not indexed while the ledger moved", prepare: func(g *GitChoreographyPersist, _ *choreographyAtomicPush) {
			delete(g.eventIndex, ledgerChainErrorsNewLedger)
		}},
		{name: "indexed at another sequence", prepare: func(g *GitChoreographyPersist, _ *choreographyAtomicPush) {
			g.sequence = 3
		}},
		{name: "indexed as another event", prepare: func(g *GitChoreographyPersist, _ *choreographyAtomicPush) {
			g.events[1].Task = "other:build"
		}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			g, p := indexed(), pending()
			row.prepare(g, p)
			isIndexed, err := g.isPendingIndexedLocked(p)
			require.EqualError(t, err, choreographyLedgerPendingCASErr)
			require.False(t, isIndexed)
		})
	}
	isIndexed, err := indexed().isPendingIndexedLocked(pending())
	require.NoError(t, err)
	require.True(t, isIndexed, "the exact transaction is indexed")
}

func TestLedgerChainErrorsAnswersPendingIdentitiesAndIndexesMembership(t *testing.T) {
	g := &GitChoreographyPersist{pending: &choreographyAtomicPush{mutations: []choreographyLedgerMutation{
		{Identity: ledgerChainErrorsIdentity, Event: ChoreographyEvent{Kind: ChoreographyResultAccepted, ResultReceiptOID: ledgerChainErrorsReceipt}},
		{Identity: "second"}}}}
	require.Equal(t, ledgerChainErrorsReceipt, g.pendingResultReceiptOID(ledgerChainErrorsIdentity))
	require.Empty(t, g.pendingResultReceiptOID("second"), "only a result or acknowledgement names a receipt")
	count, found := g.pendingTransactionOf(ledgerChainErrorsIdentity)
	require.True(t, found)
	require.Equal(t, 2, count)
	_, found = g.pendingTransactionOf("missing")
	require.False(t, found)

	_, persist, _, _ := newChoreographyLedgerFixture(t)
	persist.mu.Lock()
	persist.joined, persist.drained, persist.joinRefused = nil, nil, nil
	kinds := []ChoreographyEventKind{ChoreographyMemberJoined, ChoreographyMemberDraining, ChoreographyMemberJoinRefused}
	for index, kind := range kinds {
		persist.indexSettledEventLocked(ChoreographyEvent{Kind: kind, Task: choreographyMembershipTaskID,
			ProposalDigest: ledgerChainErrorsDigest}, strings.Repeat(string(rune('a'+index)), 40))
	}
	sequence := persist.sequence
	persist.mu.Unlock()
	require.Equal(t, sequence, persist.joined[ledgerChainErrorsDigest].Sequence+2)
	require.Equal(t, sequence, persist.drained[ledgerChainErrorsDigest].Sequence+1)
	require.Equal(t, sequence, persist.joinRefused[ledgerChainErrorsDigest].Sequence)
}

func TestLedgerChainErrorsRefusesOversizedLedgerEvents(t *testing.T) {
	_, persist, _, spec := newChoreographyLedgerFixture(t)
	oversized := choreographyLedgerMutation{NewTaskOID: spec.ReservationOID,
		Event: ChoreographyEvent{Sequence: 2, Task: strings.Repeat("x", returnReplyLimit)}}
	oid, err := persist.commitLedgerEvent(t.Context(), oversized, persist.opts.Ledger.OID)
	require.EqualError(t, err, choreographyLedgerEventSizeErr)
	require.Empty(t, oid)

	slot := choreographyLedgerMutation{NewTaskOID: spec.ReservationOID, NewSlotOID: persist.opts.BootstrapOID,
		Event: ChoreographyEvent{Sequence: 2, Task: spec.Task}}
	oid, err = persist.commitLedgerEvent(t.Context(), slot, persist.opts.Ledger.OID)
	require.NoError(t, err)
	parents, err := persist.opts.Mailbox.plumbing.CommitParents(t.Context(), oid)
	require.NoError(t, err)
	require.Equal(t, []string{persist.opts.Ledger.OID, spec.ReservationOID, persist.opts.BootstrapOID}, parents,
		"a slot transition is the event's third parent")

	unknown := choreographyLedgerMutation{TaskBranch: ledgerChainErrorsTaskBranch, Event: ChoreographyEvent{Task: "missing"}}
	require.EqualError(t, persist.checkTransactionTaskTipLocked(nil, unknown), choreographyLedgerTaskTipDiffersFromSignedHistoryErr)
}
