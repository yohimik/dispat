// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestClaimAheadLeavesLastReadyBuildForPeerThatFinishesFirst(t *testing.T) {
	const (
		early = "p02:build"
		busy  = "p08:build"
		peer  = "p07:build"
		tail  = "p04:build"
	)
	binding := testReturnBinding()
	specs := []ChoreographyTaskSpec{
		shareSpec(early, shareExecutors), shareSpec(busy, shareExecutors),
		shareSpec(peer, shareExecutors), shareSpec(tail, shareExecutors),
	}
	for i := range specs {
		specs[i].Placement = PlacementAnyNode
	}
	members := []ChoreographyRuntimeNode{
		{Name: "build-a", First: true, Capacity: 1, Platform: "linux/amd64", AuthorityID: shareJointAuthority},
		{Name: "build-b", Capacity: 1, Platform: "linux/amd64", AuthorityID: shareJointAuthority},
	}
	broker, err := NewFirstNodeBroker(FirstNodeBrokerOptions{
		Binding: binding, GraphRootOID: shareJointRoot, InitialMembershipEpochOID: shareJointEpoch,
		FirstNode: members[0].Name, Members: members, Tasks: specs, ClaimsAhead: true,
		JoinPolicy: ChoreographyJoinPolicy{AdmissionDurationSeconds: choreographyTestAdmissionSeconds,
			DistributionMode: bootstrapCompilationModeName},
		NodeCapacity: map[string]int{members[0].Name: 1, members[1].Name: 1},
		Budgets:      map[string]int{ChoreographyBudgetBuild: len(specs)},
		Persist:      &acceptedCallbackPersist{binding: binding, root: shareJointRoot},
	})
	require.NoError(t, err)
	var frontiers []*ChoreographyFrontier
	for _, member := range members {
		frontier, err := NewCompiledChoreographyFrontier(CompiledChoreographyFrontierOptions{
			Binding: binding, GraphRootOID: shareJointRoot, Node: member, Members: members, Tasks: specs,
		})
		require.NoError(t, err)
		frontiers = append(frontiers, frontier)
	}
	a, b := frontiers[0], frontiers[1]

	// Replay one feed to the broker index and both workers' frontiers.
	apply := func(event ChoreographyEvent) {
		t.Helper()
		event.Sequence = a.cursor.Sequence + 1
		event.LedgerOID = fmt.Sprintf("ledger-%d", event.Sequence)
		event.GraphRootOID = shareJointRoot
		require.NoError(t, broker.replayEvent(event), "%s %s", event.Kind, event.Task)
		page := ChoreographyEventPage{Events: []ChoreographyEvent{event},
			Cursor: ChoreographyEventCursor{OID: event.LedgerOID, Sequence: event.Sequence}}
		for _, frontier := range frontiers {
			require.NoError(t, frontier.ApplyEventPage(page), "%s %s on %s", event.Kind, event.Task, frontier.node)
		}
	}
	apply(ChoreographyEvent{Kind: ChoreographyInitializationComplete, Task: choreographyRunTaskID, TaskOID: shareJointRoot})
	deadline, err := choreographyExecutionDeadline(broker.joinPolicy, shareJointDeadlineUTC)
	require.NoError(t, err)
	apply(ChoreographyEvent{Kind: ChoreographyExecutionStarted, Task: choreographyRunTaskID, TaskOID: shareJointRoot,
		ExecutionStartedUTC: shareJointDeadlineUTC, AdmissionDeadlineUTC: deadline})

	claim := func(task, node string) ChoreographyEvent {
		t.Helper()
		spec := broker.tasks[task].spec
		pickup := NewChoreographyPickupID()
		event := ChoreographyEvent{Kind: ChoreographyClaimAccepted, Task: task, Node: node, Attempt: 1,
			TaskOID: task + "-claim", PriorTaskOID: spec.ReservationOID,
			AssignmentOID: task + "-assignment", PickupID: pickup, InputsDigest: "inputs",
			ProposalID: task + "-claim-proposal", ProposalDigest: task + "-claim-digest",
			MembershipEpochOID: shareJointEpoch, CapacityAuthorityID: shareJointAuthority,
			LeaseIntentID: nodeSlotLeaseID(NodeSlotIntent{Run: binding.Run, Task: task, Attempt: 1, PickupID: pickup}),
			LeaseWeight:   spec.Weight}
		apply(event)
		return event
	}
	finish := func(accepted ChoreographyEvent) {
		t.Helper()
		result := ChoreographyEvent{Kind: ChoreographyResultAccepted, Task: accepted.Task, Node: accepted.Node,
			Attempt: accepted.Attempt, ClaimOID: accepted.TaskOID, PickupID: accepted.PickupID,
			TaskOID: accepted.TaskOID, PriorTaskOID: accepted.TaskOID,
			ResultReceiptOID: accepted.Task + "-result", OutputOID: accepted.Task + "-output",
			ProposalID: accepted.Task + "-result-proposal", ProposalDigest: accepted.Task + "-result-digest"}
		apply(result)
		apply(ChoreographyEvent{Kind: ChoreographyTerminal, Task: result.Task, Node: result.Node,
			Attempt: result.Attempt, ClaimOID: result.ClaimOID, PickupID: result.PickupID,
			TaskOID: result.Task + "-terminal", PriorTaskOID: accepted.TaskOID,
			ResultReceiptOID: result.ResultReceiptOID, OutputOID: result.OutputOID,
			Budget: ChoreographyBudgetBuild, Weight: 1, Succeeded: true})
	}

	peerClaim := claim(peer, b.node)
	finish(claim(early, a.node))
	claim(busy, a.node)
	require.Equal(t, 1, broker.nodeUsed[a.node])
	require.Equal(t, 1, broker.nodeUsed[b.node])

	// Only write the ahead claim the worker actually selects. The running
	// predecessor has not settled so the broker must charge it apart.
	ahead := selectAhead(t, a, busy, 1)
	if ahead != "" {
		require.Equal(t, tail, ahead)
		accepted := claim(ahead, a.node)
		require.Equal(t, choreographyClaimAhead{task: tail, claim: accepted.TaskOID, weight: 1},
			broker.claimsHeldAhead[a.node])
		require.Equal(t, 1, broker.nodeUsed[a.node])
	}
	finish(peerClaim)
	require.Equal(t, 1, broker.nodeUsed[a.node], "the ahead predecessor remains running")
	require.Zero(t, broker.nodeUsed[b.node], "the peer's result freed its slot")
	require.True(t, b.IsAwaitingWork(), "the run still has open work")

	selected, found, err := b.SelectReady()
	require.NoError(t, err)
	require.True(t, found, "the idle peer must be able to take the final build while %s remains running on %s; %s selected ahead %q",
		busy, a.node, a.node, ahead)
	require.Equal(t, tail, selected.Spec.Task)
	claim(selected.Spec.Task, b.node)
	require.Equal(t, b.node, broker.tasks[tail].owner)
}
