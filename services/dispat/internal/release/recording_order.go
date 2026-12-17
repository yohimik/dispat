// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"container/heap"

	"github.com/yohimik/dispat/services/dispat/internal/graph"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

// recordingOrderPlaced marks a package whose record the walk reached.
const recordingOrderPlaced = true

// rankedTask is a task waiting in resolveRecordingOrder's walk, keyed by its
// package's place in the plan's order and then by when it became ready.
type rankedTask struct {
	t          task
	rank, seen int
}

// rankedTasks is the min-heap of the walk.
type rankedTasks []rankedTask

func (h rankedTasks) Len() int { return len(h) }
func (h rankedTasks) Less(i, j int) bool {
	return h[i].rank < h[j].rank || h[i].rank == h[j].rank && h[i].seen < h[j].seen
}
func (h rankedTasks) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *rankedTasks) Push(x any)   { *h = append(*h, x.(rankedTask)) }
func (h *rankedTasks) Pop() any {
	old := *h
	last := old[len(old)-1]
	*h = old[:len(old)-1]
	return last
}

// resolveRecordingOrder lists the releasing packages in the order their
// records complete in a walk of the graph built so far that always takes the
// ready task of the package earliest in the plan's order. Where every edge
// runs forward in the plan's order this is the plan's order; where an edge
// runs backward, as a wait for a picked-up version over devDependencies can,
// the record it holds back comes after the record it waits for. Packages a
// cycle leaves out of the walk follow in the plan's order: the graph check
// refuses that cycle in any case.
func resolveRecordingOrder(sched *graph.Scheduler[task], p *plan.Plan, changed map[string]bool,
	plans map[string]*stagePlan) []string {
	rank := make(map[string]int, len(p.Order))
	for i, name := range p.Order {
		rank[name] = i
	}
	walk := sched.Clone()
	var ready rankedTasks
	seen := 0
	push := func(tasks []task) {
		for _, t := range tasks {
			seen++
			heap.Push(&ready, rankedTask{t: t, rank: rank[t.pkg], seen: seen})
		}
	}
	push(walk.Ready())
	var order []string
	isOrdered := make(map[string]bool, len(changed))
	for ready.Len() != 0 {
		next := heap.Pop(&ready).(rankedTask).t
		if sp := plans[next.pkg]; sp != nil && changed[next.pkg] && next == sp.recording {
			order = append(order, next.pkg)
			isOrdered[next.pkg] = recordingOrderPlaced
		}
		push(walk.Done(next))
	}
	for _, name := range p.Order {
		if changed[name] && !isOrdered[name] {
			order = append(order, name)
		}
	}
	return order
}
