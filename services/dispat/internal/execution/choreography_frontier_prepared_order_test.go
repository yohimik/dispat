// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	preparedOrderTestRoot  = "graph-root"
	preparedOrderTestNode  = "peer"
	preparedOrderTaskCount = 8
)

// TestFrontierProposesAPreparedTaskNextAfterItsNotReadyRefusal: the first node
// refuses a task's first proposal as not ready while it signs the task's
// prepared inputs. The node's next proposal must be that same task, now
// claimable. Sending it to the tail of the ready queue made every node walk
// its whole frontier, one refused proposal per poll, before its first claim.
// Both orders of the two signed events are covered.
func TestFrontierProposesAPreparedTaskNextAfterItsNotReadyRefusal(t *testing.T) {
	for name, isPreparedFirst := range map[string]bool{
		"the preparation is signed before the refusal": true,
		"the refusal is signed before the preparation": false,
	} {
		t.Run(name, func(t *testing.T) {
			frontier := newPreparedOrderFrontier(t)
			first, ready, err := frontier.SelectReady()
			require.NoError(t, err)
			require.True(t, ready)

			frameReady := ChoreographyEvent{Kind: ChoreographyFrameReady, Task: first.Spec.Task, Attempt: 1,
				TaskOID: "reservation-" + first.Spec.Task, PriorTaskOID: "reservation-" + first.Spec.Task,
				GraphRootOID: preparedOrderTestRoot, PreparedInputOID: "prepared-" + first.Spec.Task}
			refusal := ChoreographyEvent{Kind: ChoreographyClaimRefused, Task: first.Spec.Task, Attempt: 1,
				TaskOID: "fence", Node: preparedOrderTestNode, ProposalID: "first", ProposalDigest: "digest",
				RefusalReason: ChoreographyRefusalNotReady, GraphRootOID: preparedOrderTestRoot}
			events := []ChoreographyEvent{frameReady, refusal}
			if !isPreparedFirst {
				events = []ChoreographyEvent{refusal, frameReady}
			}
			applyPreparedOrderEvents(t, frontier, events...)

			next, ready, err := frontier.SelectReady()
			require.NoError(t, err)
			require.True(t, ready)
			require.Equal(t, first.Spec.Task, next.Spec.Task, "the prepared task is proposed again first")
			require.Equal(t, "prepared-"+first.Spec.Task, frontier.PreparedInputOID(next.Spec.Task))
			after, ready, err := frontier.SelectReady()
			require.NoError(t, err)
			require.True(t, ready)
			require.NotEqual(t, first.Spec.Task, after.Spec.Task, "and only once")
		})
	}
}

func newPreparedOrderFrontier(t *testing.T) *ChoreographyFrontier {
	t.Helper()
	tasks := make([]ChoreographyTaskSpec, 0, preparedOrderTaskCount)
	for index := range preparedOrderTaskCount {
		name := fmt.Sprintf("task-%02d", index)
		tasks = append(tasks, ChoreographyTaskSpec{Task: name, ReservationOID: "reservation-" + name,
			Weight: 1, Placement: PlacementAnyNode})
	}
	frontier, err := NewCompiledChoreographyFrontier(CompiledChoreographyFrontierOptions{
		Binding:      ChoreographyRunBinding{Run: "run", Generation: "gen", PlanDigest: "plan", GraphDigest: "graph"},
		GraphRootOID: preparedOrderTestRoot,
		Node:         ChoreographyRuntimeNode{Name: preparedOrderTestNode, Platform: "linux/amd64", Capacity: 1},
		Tasks:        tasks,
	})
	require.NoError(t, err)
	applyPreparedOrderEvents(t, frontier,
		ChoreographyEvent{Kind: ChoreographyInitializationComplete, Task: choreographyRunTaskID,
			TaskOID: preparedOrderTestRoot, GraphRootOID: preparedOrderTestRoot},
		ChoreographyEvent{Kind: ChoreographyExecutionStarted, Task: choreographyRunTaskID,
			TaskOID: preparedOrderTestRoot, GraphRootOID: preparedOrderTestRoot, AdmissionDeadlineUTC: "2026-12-16T00:00:00Z"})
	return frontier
}

func applyPreparedOrderEvents(t *testing.T, frontier *ChoreographyFrontier, events ...ChoreographyEvent) {
	t.Helper()
	start := frontier.Cursor().Sequence
	for index := range events {
		events[index].Sequence = start + uint64(index) + 1
		events[index].LedgerOID = fmt.Sprintf("ledger-%d", events[index].Sequence)
	}
	last := start + uint64(len(events))
	require.NoError(t, frontier.ApplyEventPage(ChoreographyEventPage{Events: events,
		Cursor: ChoreographyEventCursor{OID: fmt.Sprintf("ledger-%d", last), Sequence: last}}))
}

// TestFrontierProposesAStaleRefusedTaskAgainFirst: a proposal refused because
// the ledger moved past its epoch is the same logical task, and the node
// proposes it again first from its refreshed cursor instead of rotating to the
// next task, which let two nodes fence each other's epochs across the whole
// frontier before either claimed.
func TestFrontierProposesAStaleRefusedTaskAgainFirst(t *testing.T) {
	frontier := newPreparedOrderFrontier(t)
	first, ready, err := frontier.SelectReady()
	require.NoError(t, err)
	require.True(t, ready)

	require.NoError(t, frontier.RequeueStaleNext(first.Spec.Task))

	next, ready, err := frontier.SelectReady()
	require.NoError(t, err)
	require.True(t, ready)
	require.Equal(t, first.Spec.Task, next.Spec.Task)
	require.Error(t, frontier.RequeueStaleNext("no-such-task"))
}
