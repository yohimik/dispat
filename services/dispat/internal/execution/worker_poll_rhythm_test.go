// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWorkerPollRhythmHoldsTheShortestPollWhileWorkCanArrive: a node polls at
// the shortest interval during its startup window and while it holds a run
// that can still offer it a task, and backs off to the idle rhythm otherwise.
// The clock is injected, so the test reads the decision, not the time.
func TestWorkerPollRhythmHoldsTheShortestPollWhileWorkCanArrive(t *testing.T) {
	started := time.Unix(1_700_000_000, 0)
	rhythm := newWorkerPollRhythm(started)
	walk := func(at time.Time, isAwaitingWork bool, ticks int) []time.Duration {
		interval := minimumPollInterval
		intervals := make([]time.Duration, 0, ticks)
		for range ticks {
			interval = rhythm.resolveInterval(workerPollObservation{now: at, current: interval,
				isAwaitingWork: isAwaitingWork})
			intervals = append(intervals, interval)
			at = at.Add(interval)
		}
		return intervals
	}

	t.Run("inside the startup window an idle node does not back off", func(t *testing.T) {
		for _, interval := range walk(started, false, int(workerStartupPollWindow/minimumPollInterval)) {
			assert.Equal(t, minimumPollInterval, interval)
		}
	})
	t.Run("after the window an idle node backs off to the idle rhythm", func(t *testing.T) {
		intervals := walk(started.Add(workerStartupPollWindow), false, 6)
		assert.Equal(t, []time.Duration{500 * time.Millisecond, time.Second, 2 * time.Second,
			4 * time.Second, maximumPollInterval, maximumPollInterval}, intervals)
	})
	t.Run("a node awaiting work from an admitted run does not back off", func(t *testing.T) {
		for _, interval := range walk(started.Add(time.Hour), true, 20) {
			assert.Equal(t, minimumPollInterval, interval)
		}
	})
	t.Run("progress returns an idle node to the shortest poll", func(t *testing.T) {
		interval := rhythm.resolveInterval(workerPollObservation{now: started.Add(time.Hour),
			current: maximumPollInterval, isProgress: true})
		assert.Equal(t, minimumPollInterval, interval)
	})
}

// TestFrontierAwaitsWorkUntilItsEligibleTasksFinish: the frontier counts the
// unfinished tasks this node could be offered, so a node stops polling at the
// shortest interval once only other nodes' or the first node's work remains,
// and once the run stops.
func TestFrontierAwaitsWorkUntilItsEligibleTasksFinish(t *testing.T) {
	binding := ChoreographyRunBinding{Run: "run", Generation: "gen", PlanDigest: "plan", GraphDigest: "graph"}
	frontier, err := NewChoreographyFrontier(ChoreographyFrontierOptions{
		Binding: binding,
		Node:    "node-b",
		Tasks: []ChoreographyTaskSpec{
			{Task: "assets", EligibleNodes: []string{"node-a"}},
			{Task: "ui", EligibleNodes: []string{"node-b"}, Predecessors: []string{"assets"}},
			{Task: "docs", EligibleNodes: []string{"node-c"}, Predecessors: []string{"ui"}},
			{Task: "publish", LocalAuthority: true, Predecessors: []string{"docs"}},
		},
	})
	require.NoError(t, err)
	require.True(t, frontier.IsAwaitingWork(), "ui is still to come for node-b")

	require.NoError(t, frontier.ApplyEventPage(ChoreographyEventPage{
		Cursor: ChoreographyEventCursor{OID: "ledger-4", Sequence: 4},
		Events: []ChoreographyEvent{
			{Sequence: 1, Kind: ChoreographyClaimAccepted, Task: "assets", Attempt: 1, Node: "node-a", TaskOID: "claim-a"},
			{Sequence: 2, Kind: ChoreographyTerminal, Task: "assets", Attempt: 1, Node: "node-a", TaskOID: "done-a", OutputOID: "result-a", Succeeded: true},
			{Sequence: 3, Kind: ChoreographyClaimAccepted, Task: "ui", Attempt: 1, Node: "node-b", TaskOID: "claim-ui"},
			{Sequence: 4, Kind: ChoreographyTerminal, Task: "ui", Attempt: 1, Node: "node-b", TaskOID: "done-ui", OutputOID: "result-ui", Succeeded: true},
		}}))

	assert.False(t, frontier.IsAwaitingWork(), "only another node's task and the local publish remain")
	assert.False(t, (*ChoreographyFrontier)(nil).IsAwaitingWork())
}
