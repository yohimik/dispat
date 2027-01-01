// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	aheadTailPeer        = "p01:build"
	aheadTailPrevious    = "p02:build"
	aheadTailPredecessor = "p03:build"
	aheadTailTask        = "p04:build"
	aheadTailOther       = "p05:build"
	aheadTailPeerNode    = "build-b"
)

func tailShareFrontier(t *testing.T, specs []ChoreographyTaskSpec) *ChoreographyFrontier {
	t.Helper()
	frontier := tailShareFrontierBeforePredecessor(t, specs)
	spec := frontier.tasks[aheadTailPredecessor].spec
	if spec.Weight > 1 {
		applyTailShareEvent(t, frontier, ChoreographyEvent{Kind: ChoreographyMemberCapacityChanged,
			Task: choreographyMembershipTaskID, TaskOID: "larger-capacity", Node: aheadPickupNode,
			Member: &ChoreographyRuntimeNode{Name: aheadPickupNode, Capacity: spec.Weight}})
	}
	applyTailShareEvent(t, frontier, ChoreographyEvent{Kind: ChoreographyClaimAccepted, Task: spec.Task,
		Node: aheadPickupNode, Attempt: 1, TaskOID: "predecessor-claim", PriorTaskOID: spec.ReservationOID,
		AssignmentOID: "predecessor-assignment", PickupID: NewChoreographyPickupID()})
	return frontier
}

func tailShareFrontierBeforePredecessor(t *testing.T, specs []ChoreographyTaskSpec) *ChoreographyFrontier {
	t.Helper()
	frontier := aheadFrontier(t, specs, aheadClaim(aheadTailPeer, aheadTailPeerNode),
		aheadClaim(aheadTailPrevious, aheadPickupNode))
	finishTailShareTask(t, frontier, aheadTailPrevious)
	return frontier
}

func finishTailShareTask(t *testing.T, frontier *ChoreographyFrontier, name string) {
	t.Helper()
	task := frontier.tasks[name]
	result := ChoreographyEvent{Kind: ChoreographyResultAccepted, Task: name,
		Node: aheadPickupNode, Attempt: 1, PickupID: task.currentPickupID, ClaimOID: task.tipOID,
		TaskOID: task.tipOID, PriorTaskOID: task.tipOID, ResultReceiptOID: name + "-receipt",
		OutputOID: name + "-output", ProposalID: name + "-result", ProposalDigest: name + "-result-digest"}
	applyTailShareEvent(t, frontier, result)
	result.Kind, result.TaskOID, result.Succeeded = ChoreographyTerminal, name+"-terminal", true
	applyTailShareEvent(t, frontier, result)
}

func applyTailShareEvent(t *testing.T, frontier *ChoreographyFrontier, event ChoreographyEvent) {
	t.Helper()
	event.Sequence = frontier.cursor.Sequence + 1
	event.LedgerOID = fmt.Sprintf("tail-ledger-%d", event.Sequence)
	event.GraphRootOID = frontier.graphRootOID
	require.NoError(t, frontier.ApplyEventPage(ChoreographyEventPage{
		Events: []ChoreographyEvent{event}, Cursor: ChoreographyEventCursor{OID: event.LedgerOID, Sequence: event.Sequence},
	}))
}

func TestClaimAheadStillTakesSharedBuildWithMoreReadyWork(t *testing.T) {
	t.Run("more in the same pool", func(t *testing.T) {
		frontier := tailShareFrontier(t, independentAheadSpecs(5))
		require.Equal(t, aheadTailTask, selectAhead(t, frontier, aheadTailPredecessor, 1))
	})
	t.Run("ordinary build outside the prepared pool", func(t *testing.T) {
		specs := independentAheadSpecs(5)
		frontier := tailShareFrontier(t, specs)
		spec := specs[3]
		applyTailShareEvent(t, frontier, ChoreographyEvent{Kind: ChoreographyFrameReady, Task: spec.Task,
			Attempt: 1, TaskOID: spec.ReservationOID, PriorTaskOID: spec.ReservationOID, PreparedInputOID: "prepared"})
		require.Equal(t, aheadTailTask, selectAhead(t, frontier, aheadTailPredecessor, 1))
	})
	t.Run("a separate eligibility pool", func(t *testing.T) {
		specs := independentAheadSpecs(5)
		specs[4].EligibleNodes = []string{aheadTailPeerNode}
		frontier := tailShareFrontier(t, specs)
		require.Equal(t, aheadTailTask, selectAhead(t, frontier, aheadTailPredecessor, 1))
	})
}

func TestClaimAheadStillTakesLastBuildWhenPeerCannotTakeIt(t *testing.T) {
	t.Run("peer is outside the task's placement", func(t *testing.T) {
		specs := independentAheadSpecs(4)
		specs[3].EligibleNodes = []string{aheadPickupNode}
		frontier := tailShareFrontier(t, specs)
		require.Equal(t, aheadTailTask, selectAhead(t, frontier, aheadTailPredecessor, 1))
	})
	t.Run("one admitted node", func(t *testing.T) {
		specs := independentAheadSpecs(4)
		specs[3].EligibleNodes = []string{aheadPickupNode}
		frontier, err := NewCompiledChoreographyFrontier(CompiledChoreographyFrontierOptions{
			Binding: testReturnBinding(), GraphRootOID: shareJointRoot,
			Node:    ChoreographyRuntimeNode{Name: aheadPickupNode, Capacity: 1},
			Members: []ChoreographyRuntimeNode{{Name: aheadPickupNode, Capacity: 1}},
			Tasks:   specs[2:],
		})
		require.NoError(t, err)
		applyTailShareEvent(t, frontier, ChoreographyEvent{Kind: ChoreographyInitializationComplete,
			Task: choreographyRunTaskID, TaskOID: shareJointRoot})
		applyTailShareEvent(t, frontier, ChoreographyEvent{Kind: ChoreographyExecutionStarted,
			Task: choreographyRunTaskID, TaskOID: shareJointRoot, AdmissionDeadlineUTC: shareJointDeadlineUTC})
		require.Equal(t, aheadTailPredecessor, selectSpread(t, frontier))
		require.Equal(t, aheadTailTask, selectAhead(t, frontier, aheadTailPredecessor, 1))
	})
	t.Run("peer cannot fit the weight", func(t *testing.T) {
		specs := independentAheadSpecs(4)
		specs[2].Weight, specs[3].Weight = 2, 2
		frontier := tailShareFrontier(t, specs)
		require.Equal(t, aheadTailTask, selectAhead(t, frontier, aheadTailPredecessor, 2))
	})
	t.Run("peer has drained", func(t *testing.T) {
		frontier := tailShareFrontier(t, independentAheadSpecs(4))
		applyTailShareEvent(t, frontier, ChoreographyEvent{Kind: ChoreographyMemberDraining,
			Task: choreographyMembershipTaskID, TaskOID: "draining", Node: aheadTailPeerNode,
			Member: &ChoreographyRuntimeNode{Name: aheadTailPeerNode, Capacity: 1}})
		require.Equal(t, aheadTailTask, selectAhead(t, frontier, aheadTailPredecessor, 1))
	})
}

func TestClaimAheadLeavesLastBuildWhenPredecessorGrantIsNotInFeedYet(t *testing.T) {
	frontier := tailShareFrontierBeforePredecessor(t, independentAheadSpecs(4))
	// The production caller holds the grant before it can call SelectAhead
	// with a predecessor still pending in its own frontier.
	require.Equal(t, aheadTailPredecessor, selectSpread(t, frontier))
	require.Empty(t, selectAhead(t, frontier, aheadTailPredecessor, 1))
}

func TestClaimAheadLeavesLastBuildForOrdinarySelectionWhenLocalCommandFinishesFirst(t *testing.T) {
	frontier := tailShareFrontier(t, independentAheadSpecs(4))
	require.Empty(t, selectAhead(t, frontier, aheadTailPredecessor, 1))

	finishTailShareTask(t, frontier, aheadTailPredecessor)
	require.Equal(t, frontierTerminal, frontier.tasks[aheadTailPredecessor].state)
	require.Equal(t, frontierBusy, frontier.tasks[aheadTailPeer].state)
	require.Zero(t, frontier.shareClaimedWeight[aheadPickupNode])
	require.Equal(t, 1, frontier.shareClaimedWeight[aheadTailPeerNode])
	require.Equal(t, aheadTailTask, selectSpread(t, frontier))
}
