// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"fmt"
	"testing"
)

const (
	frontierOrderBenchTasks = 16
	frontierOrderBenchRoot  = "bench-root"
	frontierOrderBenchNode  = "bench-node"
)

// BenchmarkFrontierProposalsBeforeAPreparedTaskAgain counts the other tasks a
// node proposes, in a frontier of 16 ready tasks, between the first node's
// not-ready refusal of its first proposal (with the task's prepared inputs
// signed) and that task's proposal again: the walk every first pickup paid
// when a refused task went to the tail of the ready queue. The file uses only
// frontier API that main also has, so the same benchmark measures both.
func BenchmarkFrontierProposalsBeforeAPreparedTaskAgain(b *testing.B) {
	walked := 0
	for range b.N {
		frontier := newFrontierOrderBench(b)
		first, ready, err := frontier.SelectReady()
		if err != nil || !ready {
			b.Fatal("no first task", err)
		}
		applyFrontierOrderBench(b, frontier,
			ChoreographyEvent{Kind: ChoreographyFrameReady, Task: first.Spec.Task, Attempt: 1,
				TaskOID: "reservation-" + first.Spec.Task, PriorTaskOID: "reservation-" + first.Spec.Task,
				GraphRootOID: frontierOrderBenchRoot, PreparedInputOID: "prepared-" + first.Spec.Task},
			ChoreographyEvent{Kind: ChoreographyClaimRefused, Task: first.Spec.Task, Attempt: 1,
				TaskOID: "fence", Node: frontierOrderBenchNode, ProposalID: "first", ProposalDigest: "digest",
				RefusalReason: ChoreographyRefusalNotReady, GraphRootOID: frontierOrderBenchRoot})
		for range frontierOrderBenchTasks {
			next, ready, err := frontier.SelectReady()
			if err != nil || !ready {
				b.Fatal("the refused task was never proposed again", err)
			}
			if next.Spec.Task == first.Spec.Task {
				break
			}
			walked++
		}
	}
	b.ReportMetric(float64(walked)/float64(b.N), "proposals-before-reproposal/op")
}

func newFrontierOrderBench(b *testing.B) *ChoreographyFrontier {
	b.Helper()
	tasks := make([]ChoreographyTaskSpec, 0, frontierOrderBenchTasks)
	for index := range frontierOrderBenchTasks {
		name := fmt.Sprintf("task-%02d", index)
		tasks = append(tasks, ChoreographyTaskSpec{Task: name, ReservationOID: "reservation-" + name,
			Weight: 1, Placement: PlacementAnyNode})
	}
	frontier, err := NewCompiledChoreographyFrontier(CompiledChoreographyFrontierOptions{
		Binding:      ChoreographyRunBinding{Run: "run", Generation: "gen", PlanDigest: "plan", GraphDigest: "graph"},
		GraphRootOID: frontierOrderBenchRoot,
		Node:         ChoreographyRuntimeNode{Name: frontierOrderBenchNode, Platform: "linux/amd64", Capacity: 1},
		Tasks:        tasks,
	})
	if err != nil {
		b.Fatal(err)
	}
	applyFrontierOrderBench(b, frontier,
		ChoreographyEvent{Kind: ChoreographyInitializationComplete, Task: choreographyRunTaskID,
			TaskOID: frontierOrderBenchRoot, GraphRootOID: frontierOrderBenchRoot},
		ChoreographyEvent{Kind: ChoreographyExecutionStarted, Task: choreographyRunTaskID,
			TaskOID: frontierOrderBenchRoot, GraphRootOID: frontierOrderBenchRoot, AdmissionDeadlineUTC: "2026-12-16T00:00:00Z"})
	return frontier
}

func applyFrontierOrderBench(b *testing.B, frontier *ChoreographyFrontier, events ...ChoreographyEvent) {
	b.Helper()
	start := frontier.Cursor().Sequence
	for index := range events {
		events[index].Sequence = start + uint64(index) + 1
		events[index].LedgerOID = fmt.Sprintf("ledger-%d", events[index].Sequence)
	}
	last := start + uint64(len(events))
	if err := frontier.ApplyEventPage(ChoreographyEventPage{Events: events,
		Cursor: ChoreographyEventCursor{OID: fmt.Sprintf("ledger-%d", last), Sequence: last}}); err != nil {
		b.Fatal(err)
	}
}
