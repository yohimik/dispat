// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package graph

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"runtime"
	"slices"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// orderedQueue is what a simulated drain asks of a class's ready nodes, so
// the heap and the reference queue run the same schedule.
type orderedQueue interface {
	push(batch []queuedNode[string])
	isEmpty() bool
	front() string
	pop()
}

// referenceReadyQueue is the ordered queue the heap replaced: a slice kept in
// launch order, each node placed by a binary search behind the last heavy one.
// Its order is the one the heap must keep.
type referenceReadyQueue struct {
	nodes   []queuedNode[string]
	barrier int
}

func (q *referenceReadyQueue) push(batch []queuedNode[string]) {
	slices.SortStableFunc(batch, func(a, b queuedNode[string]) int { return cmp.Compare(b.length, a.length) })
	from := q.barrier
	for _, entry := range batch {
		waiting := q.nodes[from:]
		at := from + sort.Search(len(waiting), func(i int) bool { return waiting[i].length < entry.length })
		q.nodes = slices.Insert(q.nodes, at, entry)
		from = at + 1
		if entry.isHeavy {
			q.barrier = from
		}
	}
}

func (q *referenceReadyQueue) isEmpty() bool { return len(q.nodes) == 0 }

func (q *referenceReadyQueue) front() string { return q.nodes[schedulerQueueFront].node }

func (q *referenceReadyQueue) pop() {
	q.nodes = q.nodes[1:]
	q.barrier = max(0, q.barrier-1)
}

// randomOrderGraph is a random acyclic graph: nodes in classes with weights,
// some of them pass-through nodes, edges only from a lower index to a higher.
type randomOrderGraph struct {
	names         []string
	isPassThrough []bool
	classes       []int
	weights       []int
	edges         [][2]int
	budgets       []int
}

func newRandomOrderGraph(seed uint64) randomOrderGraph {
	const maximumNodes = 80
	const maximumEdgePercent = 30
	const passThroughPercent = 10
	const maximumClasses = 2
	const maximumWeight = 3
	const maximumBudget = 4
	rng := rand.New(rand.NewPCG(seed, seed))
	g := randomOrderGraph{budgets: make([]int, 1+rng.IntN(maximumClasses))}
	for c := range g.budgets {
		g.budgets[c] = 1 + rng.IntN(maximumBudget)
	}
	nodes := 1 + rng.IntN(maximumNodes)
	edgePercent := rng.IntN(maximumEdgePercent + 1)
	for i := range nodes {
		g.names = append(g.names, fmt.Sprintf("n%03d", i))
		g.isPassThrough = append(g.isPassThrough, rng.IntN(100) < passThroughPercent)
		g.classes = append(g.classes, rng.IntN(len(g.budgets)))
		g.weights = append(g.weights, rng.IntN(maximumWeight+1))
		for before := range i {
			if rng.IntN(100) < edgePercent {
				g.edges = append(g.edges, [2]int{before, i})
			}
		}
	}
	return g
}

func (g randomOrderGraph) scheduler() *Scheduler[string] {
	s := NewScheduler[string]()
	for i, name := range g.names {
		if g.isPassThrough[i] {
			s.AddPassThrough(name)
			continue
		}
		s.Add(name)
	}
	for _, edge := range g.edges {
		s.AddEdge(g.names[edge[0]], g.names[edge[1]])
	}
	return s
}

func (g randomOrderGraph) index(name string) int {
	at, _ := slices.BinarySearch(g.names, name)
	return at
}

// simulateOrderedDrain hands out g's nodes longest path first as Drain does,
// with a seeded choice of which running node finishes next, and returns the
// order it launched them in.
func simulateOrderedDrain(g randomOrderGraph, seed uint64, newQueue func() orderedQueue) []string {
	s := g.scheduler()
	lengths := s.pathLengths()
	rng := rand.New(rand.NewPCG(seed, ^seed))
	queues := make([]orderedQueue, len(g.budgets))
	for c := range queues {
		queues[c] = newQueue()
	}
	cost := func(n string) int {
		at := g.index(n)
		return min(max(1, g.weights[at]), g.budgets[g.classes[at]])
	}
	push := func(nodes []string) {
		batches := make([][]queuedNode[string], len(g.budgets))
		for _, n := range nodes {
			c := g.classes[g.index(n)]
			batches[c] = append(batches[c], queuedNode[string]{node: n, length: lengths[n],
				isHeavy: cost(n) > schedulerSingleSlotWeight})
		}
		for c, batch := range batches {
			if len(batch) > 0 {
				queues[c].push(batch)
			}
		}
	}
	push(s.Ready())
	inFlight := make([]int, len(g.budgets))
	var running, launched []string
	for {
		for c, queue := range queues {
			for !queue.isEmpty() {
				n := queue.front()
				if inFlight[c]+cost(n) > g.budgets[c] {
					break
				}
				queue.pop()
				inFlight[c] += cost(n)
				running = append(running, n)
				launched = append(launched, n)
			}
		}
		if len(running) == 0 {
			return launched
		}
		at := rng.IntN(len(running))
		n := running[at]
		running = slices.Delete(running, at, at+1)
		inFlight[g.classes[g.index(n)]] -= cost(n)
		push(s.Done(n))
	}
}

// TestLongestPathFirstHeapKeepsTheReferenceOrder: on random graphs, with
// heavy nodes, several classes and any order of completions, the heap hands
// nodes out exactly as the slice it replaced did.
func TestLongestPathFirstHeapKeepsTheReferenceOrder(t *testing.T) {
	const seeds = 1000
	for seed := range uint64(seeds) {
		g := newRandomOrderGraph(seed)
		want := simulateOrderedDrain(g, seed, func() orderedQueue { return &referenceReadyQueue{} })
		got := simulateOrderedDrain(g, seed, func() orderedQueue { return &readyQueue[string]{} })
		require.Equal(t, want, got, "seed %d", seed)
	}
}

// TestDrainWithOneWorkerHandsOutTheReferenceOrder: Drain itself, one class
// and one slot, so its schedule is fixed, launches random graphs' nodes in the
// order the reference queue gives.
func TestDrainWithOneWorkerHandsOutTheReferenceOrder(t *testing.T) {
	const seeds = 1000
	for seed := range uint64(seeds) {
		g := newRandomOrderGraph(seed)
		g.budgets = []int{1}
		clear(g.classes)
		want := simulateOrderedDrain(g, seed, func() orderedQueue { return &referenceReadyQueue{} })
		s := g.scheduler()
		s.StartLongestPathFirst()
		var mu sync.Mutex
		var got []string
		require.NoError(t, Drain(context.Background(), s, func(string) int { return 0 },
			func(int) int { return 1 }, func(n string) int { return g.weights[g.index(n)] },
			func(n string) {
				mu.Lock()
				got = append(got, n)
				mu.Unlock()
			}))
		require.Equal(t, want, got, "seed %d", seed)
	}
}

// TestLongestPathFirstQueueAllocatesNothingPerNode: once its slices have
// grown, queuing and taking a node allocates nothing.
func TestLongestPathFirstQueueAllocatesNothingPerNode(t *testing.T) {
	const waitingNodes = 1000
	const runs = 1000
	var queue readyQueue[string]
	for i := range waitingNodes {
		queue.push([]queuedNode[string]{{node: fmt.Sprintf("w%04d", i), length: i % 7}})
	}
	batch := make([]queuedNode[string], 1)
	length := 0
	allocations := testing.AllocsPerRun(runs, func() {
		length++
		batch[0] = queuedNode[string]{node: "next", length: length % 11}
		queue.push(batch)
		queue.pop()
	})
	assert.Zero(t, allocations)
}

// TestDrainLongestPathFirstOnAWideFrontierGrowsNearLinearlyWithOneWorker: on
// one slot Drain's schedule is fixed, and every other node it hands out
// readies a chain node that goes ahead of nearly all the roots that wait. The
// queue's part of that drain, the batches and takes in Drain's order, is
// replayed for eight frontiers of n roots against one of 8n: a queue whose
// insert and take cost a logarithm does about the same work for both, one
// that moves the waiting roots for every chain node eight times the work for
// the wide one. Each side keeps its fastest of a few tries, so a try the
// machine's load slowed down cannot fail it.
func TestDrainLongestPathFirstOnAWideFrontierGrowsNearLinearlyWithOneWorker(t *testing.T) {
	const roots = 2000
	const growthFactor = 8
	const slowdownBound = 3
	const attempts = 7
	narrow := recordOneWorkerQueueSteps(wideFrontier(roots))
	wide := recordOneWorkerQueueSteps(wideFrontier(growthFactor * roots))
	newQueue := func() orderedQueue { return &readyQueue[string]{} }
	narrowBest, wideBest := time.Duration(math.MaxInt64), time.Duration(math.MaxInt64)
	for range attempts {
		narrowBest = min(narrowBest, timeQueueSteps(narrow, growthFactor, newQueue))
		wideBest = min(wideBest, timeQueueSteps(wide, 1, newQueue))
	}
	assert.Less(t, wideBest, slowdownBound*narrowBest, "%d roots %d times took %v", roots, growthFactor, narrowBest)
}

// queueStep is one thing Drain asks of a class's queue: a batch to push, or,
// without one, a take from the front.
type queueStep struct {
	batch []queuedNode[string]
}

// recordOneWorkerQueueSteps drains s longest path first as Drain does on one
// class with one slot, and returns what it asked of the queue, in order.
func recordOneWorkerQueueSteps(s *Scheduler[string]) []queueStep {
	lengths := s.pathLengths()
	var queue readyQueue[string]
	var steps []queueStep
	push := func(nodes []string) {
		if len(nodes) == 0 {
			return
		}
		batch := make([]queuedNode[string], 0, len(nodes))
		for _, n := range nodes {
			batch = append(batch, queuedNode[string]{node: n, length: lengths[n]})
		}
		steps = append(steps, queueStep{batch: slices.Clone(batch)})
		queue.push(batch)
	}
	push(s.Ready())
	for !queue.isEmpty() {
		n := queue.front()
		queue.pop()
		steps = append(steps, queueStep{})
		push(s.Done(n))
	}
	return steps
}

// timeQueueSteps replays steps on new queues, repeatedly, and returns how long
// that took. Copies of the batches are made before the clock starts.
func timeQueueSteps(steps []queueStep, repetitions int, newQueue func() orderedQueue) time.Duration {
	copies := make([][]queueStep, repetitions)
	queues := make([]orderedQueue, repetitions)
	for i := range repetitions {
		copies[i] = make([]queueStep, len(steps))
		for at, step := range steps {
			copies[i][at] = queueStep{batch: slices.Clone(step.batch)}
		}
		queues[i] = newQueue()
	}
	runtime.GC()
	started := time.Now()
	for i := range repetitions {
		for _, step := range copies[i] {
			if step.batch == nil {
				queues[i].pop()
				continue
			}
			queues[i].push(step.batch)
		}
	}
	return time.Since(started)
}
