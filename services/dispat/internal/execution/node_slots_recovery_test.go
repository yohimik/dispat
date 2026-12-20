// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// laterPositionFence is the fence of a run signed before protocol 5: any
// later ledger position proves an unaccepted proposal refused.
type laterPositionFence struct{ head ChoreographyEventCursor }

func (f laterPositionFence) IsClaimProposalFenced(_, _ string, prior uint64) bool {
	return f.head.Sequence > prior
}

func TestRetainedNodeSlotRequiresExactSignedClaimAndEffectFinality(t *testing.T) {
	locator := &NodeSlotRecoveryLocator{Node: "node", AssignmentOID: "assignment",
		ProposalDigest: "exact-proposal"}
	state := &recoveredNodeSlot{lease: NodeSlotLease{Intent: NodeSlotIntent{
		Task: "pkg:build", Attempt: 1, Recovery: locator}}}
	head := ChoreographyEventCursor{OID: "later-ledger", Sequence: 4}
	require.Empty(t, state.settlementEvidence(laterPositionFence{head: head}, 4, head), "one unchanged epoch cannot settle a lost claim")
	require.Equal(t, head.OID, state.settlementEvidence(laterPositionFence{head: head}, 3, head),
		"a newer signed epoch with no matching accepted claim fences the old proposal")
	require.NoError(t, state.apply(ChoreographyEvent{Kind: ChoreographyClaimAccepted,
		Task: "pkg:build", Attempt: 1, Node: "node", ProposalDigest: "exact-proposal",
		PriorTaskOID: "assignment", TaskOID: "claim"}))
	require.Empty(t, state.settlementEvidence(laterPositionFence{head: head}, 3, head), "an accepted claim retains capacity")
	require.NoError(t, state.apply(ChoreographyEvent{Kind: ChoreographyResultAccepted,
		Task: "pkg:build", Attempt: 1, Node: "node", PriorTaskOID: "claim", TaskOID: "result"}))
	require.Empty(t, state.settlementEvidence(laterPositionFence{head: head}, 3, head), "ResultAccepted is not terminal")
	require.ErrorContains(t, state.apply(ChoreographyEvent{Kind: ChoreographyTerminal,
		Task: "pkg:build", Attempt: 1, Node: "node", TaskOID: "terminal",
		ResultReceiptOID: "foreign"}), "different accepted effect")
	require.NoError(t, state.apply(ChoreographyEvent{Kind: ChoreographyTerminal,
		Task: "pkg:build", Attempt: 1, Node: "node", TaskOID: "terminal",
		ResultReceiptOID: "result"}))
	require.Equal(t, "terminal", state.settlementEvidence(laterPositionFence{head: head}, 3, head))
}

func TestRetainedNodeSlotRejectsConflictingClaimAndRefusal(t *testing.T) {
	state := &recoveredNodeSlot{lease: NodeSlotLease{Intent: NodeSlotIntent{
		Task: "pkg:build", Attempt: 1, Recovery: &NodeSlotRecoveryLocator{
			Node: "node", AssignmentOID: "assignment", ProposalDigest: "exact"}}}}
	require.NoError(t, state.apply(ChoreographyEvent{Kind: ChoreographyClaimRefused,
		Task: "pkg:build", Attempt: 1, Node: "node", ProposalDigest: "exact",
		TaskOID: "assignment"}))
	require.ErrorContains(t, state.apply(ChoreographyEvent{Kind: ChoreographyClaimAccepted,
		Task: "pkg:build", Attempt: 1, Node: "node", ProposalDigest: "exact",
		PriorTaskOID: "assignment", TaskOID: "claim"}), "differs")
}

func TestRetainedPickupSlotRequiresItsOwnReceiptAndSettlement(t *testing.T) {
	state := &recoveredNodeSlot{lease: NodeSlotLease{Intent: NodeSlotIntent{
		Task: "pkg:build", Attempt: 1, PickupID: "pickup-a", Recovery: &NodeSlotRecoveryLocator{
			Node: "node", AssignmentOID: "assignment", ProposalDigest: "exact"}}}}
	require.NoError(t, state.apply(ChoreographyEvent{Kind: ChoreographyClaimAccepted,
		Task: "pkg:build", Attempt: 1, Node: "node", PickupID: "pickup-a",
		ProposalDigest: "exact", PriorTaskOID: "assignment", TaskOID: "claim-a"}))
	head := ChoreographyEventCursor{OID: "ledger-after-settlement", Sequence: 9}
	require.NoError(t, state.apply(ChoreographyEvent{Kind: ChoreographyTerminal,
		Task: "pkg:build", Attempt: 1, Node: "node", PickupID: "pickup-b",
		TaskOID: "winner", ResultReceiptOID: "receipt-b"}))
	require.Empty(t, state.settlementEvidence(laterPositionFence{head: head}, 1, head), "another pickup's success cannot free this lease")
	require.NoError(t, state.apply(ChoreographyEvent{Kind: ChoreographyResultAccepted,
		Task: "pkg:build", Attempt: 1, Node: "node", PickupID: "pickup-a",
		TaskOID: "winner", PriorTaskOID: "winner", ClaimOID: "claim-a", ResultReceiptOID: "receipt-a"}))
	require.Equal(t, "receipt-a", state.effectOID, "the canonical winner is not the losing Result receipt")
	require.Empty(t, state.settlementEvidence(laterPositionFence{head: head}, 1, head))
	require.NoError(t, state.apply(ChoreographyEvent{Kind: ChoreographyPickupSettled,
		Task: "pkg:build", Attempt: 1, Node: "node", PickupID: "pickup-a",
		TaskOID: "winner", PriorTaskOID: "winner", ClaimOID: "claim-a", ResultReceiptOID: "receipt-a"}))
	require.Equal(t, head.OID, state.settlementEvidence(laterPositionFence{head: head}, 1, head),
		"the retained ledger carries the losing pickup settlement without moving the canonical winner")
}

func TestRetainedCancelledPickupUsesSideAckAfterSuccessorClaim(t *testing.T) {
	state := &recoveredNodeSlot{lease: NodeSlotLease{Intent: NodeSlotIntent{
		Task: "pkg:build", Attempt: 1, PickupID: "pickup-a", Recovery: &NodeSlotRecoveryLocator{
			Node: "node", AssignmentOID: "assignment", ProposalDigest: "exact"}}}}
	require.NoError(t, state.apply(ChoreographyEvent{Kind: ChoreographyClaimAccepted,
		Task: "pkg:build", Attempt: 1, Node: "node", PickupID: "pickup-a",
		ProposalDigest: "exact", PriorTaskOID: "assignment", TaskOID: "claim-a"}))
	require.NoError(t, state.apply(ChoreographyEvent{Kind: ChoreographyAckAccepted,
		Task: "pkg:build", Attempt: 1, Node: "node", PickupID: "pickup-a",
		ClaimOID: "claim-a", TaskOID: "successor-claim", PriorTaskOID: "successor-claim",
		ResultReceiptOID: "ack-a"}))
	head := ChoreographyEventCursor{OID: "ledger-after-settlement", Sequence: 9}
	require.Equal(t, "ack-a", state.effectOID)
	require.Empty(t, state.settlementEvidence(laterPositionFence{head: head}, 1, head), "Ack receipt alone retains the lease")
	require.NoError(t, state.apply(ChoreographyEvent{Kind: ChoreographyPickupSettled,
		Task: "pkg:build", Attempt: 1, Node: "node", PickupID: "pickup-a",
		TaskOID: "successor-claim", PriorTaskOID: "successor-claim", ClaimOID: "claim-a", ResultReceiptOID: "ack-a"}))
	require.Equal(t, head.OID, state.settlementEvidence(laterPositionFence{head: head}, 1, head))
}

// unchangedDependencyFence is protocol 5's fence when no event the claim
// depends on followed its bound position.
type unchangedDependencyFence struct{}

func (unchangedDependencyFence) IsClaimProposalFenced(string, string, uint64) bool { return false }

// changedDependencyFence is protocol 5's fence when such an event followed.
type changedDependencyFence struct{}

func (changedDependencyFence) IsClaimProposalFenced(string, string, uint64) bool { return true }

// TestRetainedNodeSlotIsSettledByItsRefusalEventUnderProtocol5: under
// protocol 5 a refusal event is no dependency, so the fence does not see it;
// the refusal event that binds the exact proposal settles the lease by
// itself. The node's own claim in the feed settles it as admitted, whatever
// follows its bound position.
func TestRetainedNodeSlotIsSettledByItsRefusalEventUnderProtocol5(t *testing.T) {
	head := ChoreographyEventCursor{OID: "ledger-after-refusal", Sequence: 5}
	refused := &recoveredNodeSlot{lease: NodeSlotLease{Intent: NodeSlotIntent{
		Task: "pkg:build", Attempt: 1, Recovery: &NodeSlotRecoveryLocator{
			Node: "node", AssignmentOID: "assignment", ProposalDigest: "exact"}}}}
	require.Empty(t, refused.settlementEvidence(unchangedDependencyFence{}, 3, head), "nothing settles it yet")
	require.NoError(t, refused.apply(ChoreographyEvent{Kind: ChoreographyClaimRefused,
		Task: "pkg:build", Attempt: 1, Node: "node", ProposalDigest: "another", TaskOID: "assignment"}))
	require.Empty(t, refused.settlementEvidence(unchangedDependencyFence{}, 3, head), "another proposal's refusal")
	require.NoError(t, refused.apply(ChoreographyEvent{Kind: ChoreographyClaimRefused,
		Task: "pkg:build", Attempt: 1, Node: "node", ProposalDigest: "exact", TaskOID: "assignment"}))
	require.Equal(t, head.OID, refused.settlementEvidence(unchangedDependencyFence{}, 3, head),
		"its refusal event settles it though no dependency event followed")

	admitted := &recoveredNodeSlot{lease: NodeSlotLease{Intent: NodeSlotIntent{
		Task: "pkg:build", Attempt: 1, Recovery: &NodeSlotRecoveryLocator{
			Node: "node", AssignmentOID: "assignment", ProposalDigest: "exact"}}}}
	require.NoError(t, admitted.apply(ChoreographyEvent{Kind: ChoreographyClaimAccepted,
		Task: "pkg:build", Attempt: 1, Node: "node", ProposalDigest: "exact",
		PriorTaskOID: "assignment", TaskOID: "claim"}))
	require.Empty(t, admitted.settlementEvidence(changedDependencyFence{}, 3, head),
		"its own claim settles it as admitted: the lease stays held for the claim")
}

// TestRetainedPickupSlotIsReleasedByItsAttemptsDecisionWhicheverReceipt: a
// restarted node applies the live node's rule. The terminal or retry-ready
// event of the lease's own pickup releases it where the ledger holds no
// accepted effect of the pickup, whichever receipt it names; an accepted
// effect that the decision contradicts keeps it held, and says what the
// operator does; a lease without a pickup keeps the old rule.
func TestRetainedPickupSlotIsReleasedByItsAttemptsDecisionWhicheverReceipt(t *testing.T) {
	newState := func(pickupID string) *recoveredNodeSlot {
		state := &recoveredNodeSlot{lease: NodeSlotLease{Intent: NodeSlotIntent{
			Task: "pkg:build", Attempt: 1, PickupID: pickupID, Recovery: &NodeSlotRecoveryLocator{
				Node: "node", AssignmentOID: "assignment", ProposalDigest: "exact"}}}}
		require.NoError(t, state.apply(ChoreographyEvent{Kind: ChoreographyClaimAccepted,
			Task: "pkg:build", Attempt: 1, Node: "node", PickupID: pickupID,
			ProposalDigest: "exact", PriorTaskOID: "assignment", TaskOID: "claim-a"}))
		return state
	}
	head := ChoreographyEventCursor{OID: "ledger-after-decision", Sequence: 9}
	decision := func(kind ChoreographyEventKind, pickupID string) ChoreographyEvent {
		return ChoreographyEvent{Kind: kind, Task: "pkg:build", Attempt: 1, Node: "node",
			PickupID: pickupID, TaskOID: "decision", ResultReceiptOID: "another-receipt"}
	}
	for _, kind := range []ChoreographyEventKind{ChoreographyTerminal, ChoreographyRetryReady} {
		state := newState("pickup-a")
		require.NoError(t, state.apply(decision(kind, "pickup-a")))
		require.Equal(t, "decision", state.settlementEvidence(laterPositionFence{head: head}, 1, head),
			"the %s event of this pickup's attempt is its signed finality", kind)
		require.ErrorContains(t, state.apply(ChoreographyEvent{Kind: ChoreographyResultAccepted,
			Task: "pkg:build", Attempt: 1, Node: "node", PickupID: "pickup-a", TaskOID: "result",
			ClaimOID: "claim-a", ResultReceiptOID: "receipt-a"}), "remove its node-state folder",
			"an accepted effect read after the decision contradicts it")
	}

	accepted := newState("pickup-a")
	require.NoError(t, accepted.apply(ChoreographyEvent{Kind: ChoreographyResultAccepted,
		Task: "pkg:build", Attempt: 1, Node: "node", PickupID: "pickup-a", TaskOID: "result",
		ClaimOID: "claim-a", ResultReceiptOID: "receipt-a"}))
	require.ErrorContains(t, accepted.apply(decision(ChoreographyTerminal, "pickup-a")), "remove its node-state folder")
	require.Empty(t, accepted.settlementEvidence(laterPositionFence{head: head}, 1, head))

	settled := newState("pickup-a")
	require.NoError(t, settled.apply(decision(ChoreographyPickupSettled, "pickup-a")))
	require.Empty(t, settled.settlementEvidence(laterPositionFence{head: head}, 1, head),
		"a pickup settlement without an accepted effect is no decision of the attempt")

	legacy := newState("")
	require.NoError(t, legacy.apply(decision(ChoreographyTerminal, "")))
	require.Empty(t, legacy.settlementEvidence(laterPositionFence{head: head}, 1, head),
		"a lease without a pickup is released only by its accepted effect's finality")
}
