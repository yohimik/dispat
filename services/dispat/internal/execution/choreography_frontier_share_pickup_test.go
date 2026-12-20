// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// sharePickupFixture is a frontier of node-c over a build and a check, both
// claimable by node-a and node-b, one slot each, fed events one page each.
type sharePickupFixture struct {
	t        *testing.T
	frontier *ChoreographyFrontier
}

const (
	sharePickupRoot     = "root"
	sharePickupFarSince = 1 << 40
	// sharePickupRaisedCapacity is node-a's capacity after a change.
	sharePickupRaisedCapacity = 2
)

func newSharePickupFixture(t *testing.T) sharePickupFixture {
	t.Helper()
	frontier, err := NewCompiledChoreographyFrontier(CompiledChoreographyFrontierOptions{
		Binding:      ChoreographyRunBinding{Run: "run", Generation: "gen", PlanDigest: "plan", GraphDigest: "graph"},
		GraphRootOID: sharePickupRoot, Node: ChoreographyRuntimeNode{Name: "node-c", Capacity: 1},
		Members: []ChoreographyRuntimeNode{{Name: "node-a", Capacity: 1}, {Name: "node-b", Capacity: 1},
			{Name: "node-c", Capacity: 1}},
		Tasks: []ChoreographyTaskSpec{
			{Task: "build", Kind: KindBuild, Placement: PlacementAnyNode, Weight: 1, ReservationOID: "build-reservation"},
			{Task: "check", Kind: KindBuild, Placement: PlacementAnyNode, Weight: 1, ReservationOID: "check-reservation"},
		},
	})
	require.NoError(t, err)
	f := sharePickupFixture{t: t, frontier: frontier}
	f.apply(ChoreographyEvent{Kind: ChoreographyInitializationComplete, Task: choreographyRunTaskID,
		TaskOID: sharePickupRoot, GraphRootOID: sharePickupRoot})
	f.apply(ChoreographyEvent{Kind: ChoreographyExecutionStarted, Task: choreographyRunTaskID,
		TaskOID: sharePickupRoot, GraphRootOID: sharePickupRoot, AdmissionDeadlineUTC: "deadline"})
	return f
}

func (f sharePickupFixture) apply(event ChoreographyEvent) {
	f.t.Helper()
	event.Sequence = f.frontier.cursor.Sequence + 1
	if event.GraphRootOID == "" {
		event.GraphRootOID = sharePickupRoot
	}
	require.NoError(f.t, f.frontier.ApplyEventPage(ChoreographyEventPage{Events: []ChoreographyEvent{event},
		Cursor: ChoreographyEventCursor{OID: fmt.Sprintf("ledger-%d", event.Sequence), Sequence: event.Sequence}}),
		"%s %s", event.Kind, event.Task)
}

// requireCharged asserts the weight each node's admitted claims hold for
// the share and whether a node without a recent claim counts.
func (f sharePickupFixture) requireCharged(step string, nodeA, nodeB int) {
	f.t.Helper()
	require.Equal(f.t, nodeA, f.frontier.shareClaimedWeight["node-a"], "%s: node-a", step)
	require.Equal(f.t, nodeB, f.frontier.shareClaimedWeight["node-b"], "%s: node-b", step)
	taker := f.frontier.shareTakerSince(sharePickupFarSince)
	require.Equal(f.t, nodeA == 0, taker("node-a", 1), "%s: node-a counts only without a charge", step)
	require.Equal(f.t, nodeB == 0, taker("node-b", 1), "%s: node-b counts only without a charge", step)
}

// TestFrontierShareChargesEachPickupUntilItIsDecided: the frontier charges
// a claim's weight per pickup and releases it where the first node releases
// its node's capacity: at that pickup's terminal, retry or settlement, never
// at a contact loss (the lost pickup stays charged until it is settled), and
// a terminal carried by an older pickup releases that pickup's node, not the
// node of the newer claim.
func TestFrontierShareChargesEachPickupUntilItIsDecided(t *testing.T) {
	f := newSharePickupFixture(t)
	f.apply(ChoreographyEvent{Kind: ChoreographyClaimAccepted, Task: "build", Attempt: 1, Node: "node-a",
		TaskOID: "claim-one", PriorTaskOID: "build-reservation", PickupID: "pickup-one", AssignmentOID: "assignment-one"})
	f.requireCharged("claim", 1, 0)
	f.apply(ChoreographyEvent{Kind: ChoreographyCancelIssued, Task: "build", Attempt: 1, Node: "node-a",
		TaskOID: "cancel-one", PriorTaskOID: "claim-one", PickupID: "pickup-one", ClaimOID: "claim-one",
		CancelReplyDeadlineUTC: "deadline"})
	f.apply(ChoreographyEvent{Kind: ChoreographyPickupContactLost, Task: "build", Attempt: 1, Node: "node-a",
		TaskOID: "cancel-one", PriorTaskOID: "cancel-one", PickupID: "pickup-one", ClaimOID: "claim-one",
		CancelReplyDeadlineUTC: "deadline"})
	f.requireCharged("contact loss", 1, 0)
	f.apply(ChoreographyEvent{Kind: ChoreographyClaimAccepted, Task: "build", Attempt: 2, Node: "node-b",
		TaskOID: "claim-two", PriorTaskOID: "cancel-one", PickupID: "pickup-two", AssignmentOID: "assignment-two"})
	f.requireCharged("newer claim", 1, 1)
	f.apply(ChoreographyEvent{Kind: ChoreographyResultAccepted, Task: "build", Attempt: 1, Node: "node-a",
		TaskOID: "claim-two", PriorTaskOID: "claim-two", PickupID: "pickup-one", ClaimOID: "claim-one",
		ResultReceiptOID: "result-one", OutputOID: "output-one", ProposalDigest: "digest-one", ProposalID: "result-one"})
	f.apply(ChoreographyEvent{Kind: ChoreographyResultAccepted, Task: "build", Attempt: 2, Node: "node-b",
		TaskOID: "claim-two", PriorTaskOID: "claim-two", PickupID: "pickup-two", ClaimOID: "claim-two",
		ResultReceiptOID: "result-two", OutputOID: "output-two", ProposalDigest: "digest-two", ProposalID: "result-two"})
	f.apply(ChoreographyEvent{Kind: ChoreographyTerminal, Task: "build", Attempt: 1, Node: "node-a",
		TaskOID: "terminal-one", PriorTaskOID: "claim-two", PickupID: "pickup-one", ClaimOID: "claim-one",
		ResultReceiptOID: "result-one", OutputOID: "output-one", Succeeded: true})
	f.requireCharged("older pickup's terminal", 0, 1)
	f.apply(ChoreographyEvent{Kind: ChoreographyPickupSettled, Task: "build", Attempt: 2, Node: "node-b",
		TaskOID: "terminal-one", PriorTaskOID: "terminal-one", PickupID: "pickup-two", ClaimOID: "claim-two",
		ResultReceiptOID: "result-two", OutputOID: "output-two"})
	f.requireCharged("newer pickup's settlement", 0, 0)
	f.apply(ChoreographyEvent{Kind: ChoreographyClaimAccepted, Task: "check", Attempt: 1, Node: "node-a",
		TaskOID: "claim-three", PriorTaskOID: "check-reservation", PickupID: "pickup-three",
		AssignmentOID: "assignment-three"})
	f.requireCharged("third claim", 1, 0)
	f.apply(ChoreographyEvent{Kind: ChoreographyResultAccepted, Task: "check", Attempt: 1, Node: "node-a",
		TaskOID: "claim-three", PriorTaskOID: "claim-three", PickupID: "pickup-three", ClaimOID: "claim-three",
		ResultReceiptOID: "result-three", OutputOID: "output-three", ProposalDigest: "digest-three",
		ProposalID: "result-three"})
	f.apply(ChoreographyEvent{Kind: ChoreographyRetryReady, Task: "check", Attempt: 1, Node: "node-a",
		TaskOID: "retry-three", PriorTaskOID: "claim-three", PickupID: "pickup-three", ClaimOID: "claim-three",
		ResultReceiptOID: "result-three", OutputOID: "output-three"})
	f.requireCharged("retry", 0, 0)
}

// TestFrontierShareReadsTheCapacityOfAJoinOrAChange: a node's signed
// capacity is what a later membership event says. node-a, raised to two
// slots while it holds one, has room and counts; node-d, which joins with
// one slot and holds nothing, counts; node-d, once it drains, does not.
func TestFrontierShareReadsTheCapacityOfAJoinOrAChange(t *testing.T) {
	f := newSharePickupFixture(t)
	f.apply(ChoreographyEvent{Kind: ChoreographyClaimAccepted, Task: "build", Attempt: 1, Node: "node-a",
		TaskOID: "claim-one", PriorTaskOID: "build-reservation", PickupID: "pickup-one", AssignmentOID: "assignment-one"})
	taker := f.frontier.shareTakerSince(sharePickupFarSince)
	require.False(t, taker("node-a", 1), "node-a holds its one slot")
	member := func(kind ChoreographyEventKind, name string, capacity int) ChoreographyEvent {
		return ChoreographyEvent{Kind: kind, Task: choreographyMembershipTaskID, Node: name, TaskOID: "member-" + name,
			Member: &ChoreographyRuntimeNode{Name: name, Capacity: capacity}}
	}
	f.apply(member(ChoreographyMemberCapacityChanged, "node-a", sharePickupRaisedCapacity))
	require.True(t, taker("node-a", 1), "node-a has a second slot")
	require.False(t, taker("node-a", sharePickupRaisedCapacity), "but not room for a head of weight two")
	f.apply(member(ChoreographyMemberJoined, "node-d", 1))
	require.True(t, taker("node-d", 1), "node-d joined with a free slot")
	f.apply(member(ChoreographyMemberDraining, "node-d", 1))
	require.False(t, taker("node-d", 1), "node-d drains")
}
