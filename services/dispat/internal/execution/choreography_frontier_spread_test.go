// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// newSpreadFrontier is count independent ready builds, each eligible on
// executors, or on node alone when none are named.
func newSpreadFrontier(t testing.TB, node string, count int, executors ...string) *ChoreographyFrontier {
	t.Helper()
	if len(executors) == 0 {
		executors = []string{node}
	}
	binding := testReturnBinding()
	tasks := make([]ChoreographyTaskSpec, 0, count)
	for index := range count {
		task := fmt.Sprintf("p%02d:build", index)
		tasks = append(tasks, ChoreographyTaskSpec{Task: task, Kind: KindBuild,
			Branch: FormatChoreographyTaskBranch(binding.Run, task), ReservationOID: strings.Repeat("a", 40),
			Weight: 1, TemplateDigest: strings.Repeat("b", 64), EligibleNodes: executors,
			Placement: PlacementWorker, Budget: ChoreographyBudgetBuild})
	}
	frontier, err := NewChoreographyFrontier(ChoreographyFrontierOptions{Binding: binding, Node: node, Tasks: tasks})
	require.NoError(t, err)
	return frontier
}

func selectSpread(t *testing.T, frontier *ChoreographyFrontier) string {
	t.Helper()
	ready, ok, err := frontier.SelectReady()
	require.NoError(t, err)
	require.True(t, ok)
	return ready.Spec.Task
}

// Two executors of one task that select from the same ready queue start at
// different places in it, so their first proposals are different tasks.
func TestFrontierSpreadGivesEachMemberItsOwnFirstTask(t *testing.T) {
	const taskCount, members = 16, 3
	executors := []string{"node-0", "node-1", "node-2"}
	seen := map[string]string{}
	for rank := range members {
		node := fmt.Sprintf("node-%d", rank)
		frontier := newSpreadFrontier(t, node, taskCount, executors...)
		frontier.SpreadSelection(NewFrontierSelectionSpread(rank, members))
		first := selectSpread(t, frontier)
		require.NotContains(t, seen, first, "%s and %s start on the same task", node, seen[first])
		seen[first] = node
	}
	require.Equal(t, "p00:build", func() string {
		for task, node := range seen {
			if node == "node-0" {
				return task
			}
		}
		return ""
	}(), "the first member keeps the head of the queue")
}

// Spreading reorders, it never drops or repeats: every ready task is selected
// exactly once.
func TestFrontierSpreadSelectsEveryReadyTaskOnce(t *testing.T) {
	frontier := newSpreadFrontier(t, "node-1", 10, "node-0", "node-1")
	frontier.SpreadSelection(NewFrontierSelectionSpread(1, 2))
	selected := map[string]bool{}
	for range 10 {
		task := selectSpread(t, frontier)
		require.False(t, selected[task], "%s selected twice", task)
		selected[task] = true
	}
	_, ok, err := frontier.SelectReady()
	require.NoError(t, err)
	require.False(t, ok)
}

// A task the node was told to propose again next (a stale or not-ready
// refusal) keeps the head: spreading never walks the node to another task.
func TestFrontierSpreadKeepsATaskRequeuedNext(t *testing.T) {
	frontier := newSpreadFrontier(t, "node-1", 8, "node-0", "node-1")
	frontier.SpreadSelection(NewFrontierSelectionSpread(1, 2))
	first := selectSpread(t, frontier)
	require.NoError(t, frontier.RequeueStaleNext(first))
	require.Equal(t, first, selectSpread(t, frontier))
	second := selectSpread(t, frontier)
	require.NotEqual(t, first, second)
}

// A share is taken among the tasks that are still ready.
func TestFrontierSpreadSkipsTasksThatAreNoLongerReady(t *testing.T) {
	frontier := newSpreadFrontier(t, "node-1", 8, "node-0", "node-1")
	frontier.SpreadSelection(NewFrontierSelectionSpread(1, 2))
	for _, task := range []string{"p00:build", "p01:build", "p02:build", "p03:build"} {
		frontier.tasks[task].state = frontierPending
	}
	require.Equal(t, "p06:build", selectSpread(t, frontier), "half way through p04..p07")
}

// A task the first node has already prepared is proposed before one it has
// not, at this node's share among the prepared ones; a sole executor prefers
// it too.
func TestFrontierSpreadPrefersPreparedTasks(t *testing.T) {
	for _, executors := range [][]string{{"node-1"}, {"node-0", "node-1"}} {
		frontier := newSpreadFrontier(t, "node-1", 8, executors...)
		frontier.SpreadSelection(NewFrontierSelectionSpread(1, 2))
		for _, task := range []string{"p02:build", "p05:build"} {
			frontier.tasks[task].preparedInputOID = strings.Repeat("c", 40)
		}
		want := "p02:build"
		if len(executors) > 1 {
			want = "p05:build"
		}
		require.Equal(t, want, selectSpread(t, frontier))
	}
}

func TestFrontierSelectionSpreadShares(t *testing.T) {
	require.Equal(t, FrontierSelectionSpread{}, NewFrontierSelectionSpread(0, 1), "a single node has no share")
	require.Equal(t, FrontierSelectionSpread{}, NewFrontierSelectionSpread(2, 2), "a rank outside the membership has no share")
	require.Equal(t, FrontierSelectionSpread{Rank: 1, Count: 3}, NewFrontierSelectionSpread(1, 3))
	late := NewFrontierSelectionSpreadForName("late-node")
	require.Equal(t, late, NewFrontierSelectionSpreadForName("late-node"), "a late joiner's share is deterministic")
	require.Equal(t, frontierSpreadHashShares, late.Count)
}

// BenchmarkFrontierSpreadCollisions counts how often nodes that select at the
// same moment from the same signed ready queue pick the same task, the race
// every node but one then loses at the first node. spread=off is every node
// taking the head of the queue, the behaviour before spreading.
func BenchmarkFrontierSpreadCollisions(b *testing.B) {
	const taskCount = 64
	for _, members := range []int{2, 4} {
		for _, isSpread := range []bool{false, true} {
			b.Run(fmt.Sprintf("nodes=%d/spread=%t", members, isSpread), func(b *testing.B) {
				var collisions, rounds int
				for range b.N {
					frontiers := make([]*ChoreographyFrontier, members)
					executors := make([]string, members)
					for rank := range members {
						executors[rank] = fmt.Sprintf("node-%d", rank)
					}
					for rank, node := range executors {
						// Without spreading every node is the only executor it
						// knows of and takes the head.
						if !isSpread {
							frontiers[rank] = newSpreadFrontier(b, node, taskCount)
							continue
						}
						frontiers[rank] = newSpreadFrontier(b, node, taskCount, executors...)
					}
					for {
						chosen := map[string]bool{}
						for _, frontier := range frontiers {
							ready, ok, err := frontier.SelectReady()
							if err != nil {
								b.Fatal(err)
							}
							if !ok {
								continue
							}
							if chosen[ready.Spec.Task] {
								collisions++
							}
							chosen[ready.Spec.Task] = true
						}
						if len(chosen) == 0 {
							break
						}
						rounds++
						// The feed then tells every node which tasks were claimed;
						// a lost race puts the loser's task back for its next pick.
						for _, frontier := range frontiers {
							for task := range chosen {
								frontier.tasks[task].state = frontierPending
							}
						}
					}
				}
				b.ReportMetric(float64(collisions)/float64(rounds), "same-task-proposals/round")
			})
		}
	}
}

// newPathSpreadFrontier is four ready builds; p02's build has two tasks
// waiting behind it and p03's build one.
func newPathSpreadFrontier(t *testing.T, node string) *ChoreographyFrontier {
	t.Helper()
	binding := testReturnBinding()
	spec := func(task string, predecessors ...string) ChoreographyTaskSpec {
		return ChoreographyTaskSpec{Task: task, Kind: KindBuild,
			Branch: FormatChoreographyTaskBranch(binding.Run, task), ReservationOID: strings.Repeat("a", 40),
			Weight: 1, TemplateDigest: strings.Repeat("b", 64), EligibleNodes: []string{node},
			Placement: PlacementWorker, Budget: ChoreographyBudgetBuild, Predecessors: predecessors}
	}
	tasks := []ChoreographyTaskSpec{spec("p00:build"), spec("p01:build"), spec("p02:build"), spec("p03:build"),
		spec("p02:test", "p02:build"), spec("p02:pack", "p02:test"), spec("p03:test", "p03:build")}
	frontier, err := NewChoreographyFrontier(ChoreographyFrontierOptions{Binding: binding, Node: node, Tasks: tasks})
	require.NoError(t, err)
	return frontier
}

// Among equally ready tasks a node proposes first the one with the most work
// waiting behind it, and among prepared tasks too; a prepared task still
// comes before an unprepared one with more work behind it.
func TestFrontierSpreadPrefersTheTaskWithMoreWorkBehindIt(t *testing.T) {
	frontier := newPathSpreadFrontier(t, "node-1")
	require.Equal(t, 3, frontier.tasks["p02:build"].pathLength)
	require.Equal(t, 2, frontier.tasks["p03:build"].pathLength)
	require.Equal(t, 1, frontier.tasks["p00:build"].pathLength)
	require.Equal(t, "p02:build", selectSpread(t, frontier))
	require.Equal(t, "p03:build", selectSpread(t, frontier))

	frontier = newPathSpreadFrontier(t, "node-1")
	for _, task := range []string{"p01:build", "p03:build"} {
		frontier.tasks[task].preparedInputOID = strings.Repeat("c", 40)
	}
	require.Equal(t, "p03:build", selectSpread(t, frontier), "the prepared task with more behind it")
	require.Equal(t, "p01:build", selectSpread(t, frontier), "a prepared task before unprepared ones")
}
