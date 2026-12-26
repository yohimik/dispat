package graph

// Drain's weighted launch accounting. The tests observe concurrency through
// a monitor goroutine that tracks the running set, because Drain's only
// contract is "never more than the budget's slots occupied" — the schedule
// itself is free to vary.

import (
	"context"
	"fmt"
	"math"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// weighted drains independent nodes with the given weights under one class
// and budget, returning the maximum number of slots ever occupied at once
// and the peak number of simultaneously running nodes. Each node dwells long
// enough that an over-admitting launch loop — which starts every admitted
// goroutine before awaiting any completion — would be observed as overlap,
// so the "never" claims are not satisfied vacuously by fast bodies.
func weighted(t *testing.T, budget int, weights map[string]int) (peakSlots, peakNodes int) {
	t.Helper()
	s := NewScheduler[string]()
	for name := range weights {
		s.Add(name)
	}
	var mu sync.Mutex
	slots, running := 0, 0
	cost := func(n string) int { return min(max(1, weights[n]), max(1, budget)) }
	err := Drain(context.Background(), s,
		func(string) int { return 0 },
		func(int) int { return budget },
		func(n string) int { return weights[n] },
		func(n string) {
			mu.Lock()
			slots += cost(n)
			running++
			peakSlots = max(peakSlots, slots)
			peakNodes = max(peakNodes, running)
			mu.Unlock()
			time.Sleep(25 * time.Millisecond)
			mu.Lock()
			slots -= cost(n)
			running--
			mu.Unlock()
		})
	require.NoError(t, err)
	return peakSlots, peakNodes
}

func TestCloneWithoutPassThroughKeepsDirectCompletion(t *testing.T) {
	graph := NewScheduler[string]()
	graph.AddEdge("build", "test")
	graph.AddEdge("test", "publish")
	clone := graph.Clone()
	require.Nil(t, clone.isPassThrough)
	require.Nil(t, clone.edgeSequences)
	require.Equal(t, []string{"build"}, clone.Ready())
	require.Equal(t, []string{"test"}, clone.Done("build"))
	require.Equal(t, []string{"publish"}, clone.Done("test"))
	require.Empty(t, clone.Done("publish"))
	// Draining the copy must leave the compiled graph's frontier intact.
	require.Equal(t, []string{"build"}, graph.Ready())
}

func TestDrainWeightedBudget(t *testing.T) {
	// Four weight-2 nodes in a budget of 3: only one fits at a time, so the
	// occupied slots never exceed the budget and the nodes serialise.
	peakSlots, peakNodes := weighted(t, 3, map[string]int{"a": 2, "b": 2, "c": 2, "d": 2})
	assert.LessOrEqual(t, peakSlots, 3, "occupied slots never exceed the budget")
	assert.Equal(t, 1, peakNodes, "two weight-2 nodes cannot share a budget of 3")
}

func TestDrainWeightClampedToBudget(t *testing.T) {
	// A weight past the budget is clamped, so the node still launches (alone)
	// instead of waiting forever, and everything completes.
	peakSlots, _ := weighted(t, 2, map[string]int{"heavy": 99, "light": 1})
	assert.LessOrEqual(t, peakSlots, 2)
}

func TestDrainZeroWeightCostsOne(t *testing.T) {
	// Weights below 1 (a hand-built package's zero value) cost the ordinary
	// one slot; with budget 2, two of them run — accounting returns to zero
	// or the drain would stall before the third.
	peakSlots, peakNodes := weighted(t, 2, map[string]int{"a": 0, "b": 0, "c": 0})
	assert.LessOrEqual(t, peakSlots, 2)
	assert.LessOrEqual(t, peakNodes, 2)
}

func TestDrainFIFOWithinClass(t *testing.T) {
	// Under a serialising budget, independent nodes run in the order they
	// became ready — the queue is a queue, not a stack.
	s := NewScheduler[string]()
	for _, n := range []string{"a", "b", "c"} {
		s.Add(n)
	}
	var order []string
	var mu sync.Mutex
	err := Drain(context.Background(), s,
		func(string) int { return 0 },
		func(int) int { return 1 },
		func(string) int { return 1 },
		func(n string) {
			mu.Lock()
			order = append(order, n)
			mu.Unlock()
		})
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b", "c"}, order)
}

func TestDrainHeavyHeadNotOvertaken(t *testing.T) {
	// The head-of-line discipline: a heavy node waiting for slots is not
	// overtaken by a lighter node that became ready after it. With p1 (weight
	// 1) holding a slot of the budget of 2, q's completion readies heavy
	// (weight 2, does not fit) and then l1 (weight 1, would fit); l1 must
	// still wait its turn behind heavy. The assertion is structural — in no
	// interleaving does FIFO start l1 first, whereas a stack pops l1 first
	// whenever p1 is still running.
	s := NewScheduler[string]()
	s.Add("p1")
	s.Add("q")
	s.AddEdge("q", "heavy")
	s.AddEdge("q", "l1")
	weights := map[string]int{"p1": 1, "q": 1, "heavy": 2, "l1": 1}
	dwell := map[string]time.Duration{"p1": 150 * time.Millisecond, "q": 10 * time.Millisecond}
	var order []string
	var mu sync.Mutex
	err := Drain(context.Background(), s,
		func(string) int { return 0 },
		func(int) int { return 2 },
		func(n string) int { return weights[n] },
		func(n string) {
			mu.Lock()
			order = append(order, n)
			mu.Unlock()
			time.Sleep(dwell[n])
		})
	require.NoError(t, err)
	iHeavy := slices.Index(order, "heavy")
	iLight := slices.Index(order, "l1")
	require.GreaterOrEqual(t, iHeavy, 0)
	require.GreaterOrEqual(t, iLight, 0)
	assert.Less(t, iHeavy, iLight, "heavy waits at the head; l1 does not overtake it")
}

func TestDrainWeightedRespectsEdges(t *testing.T) {
	// A weighted node behind an edge still waits for its provider: weights
	// change slot accounting, never ordering.
	s := NewScheduler[string]()
	s.Add("provider")
	s.Add("consumer")
	s.AddEdge("provider", "consumer")
	var order []string
	var mu sync.Mutex
	err := Drain(context.Background(), s,
		func(string) int { return 0 },
		func(int) int { return 4 },
		func(n string) int { return 3 },
		func(n string) {
			mu.Lock()
			order = append(order, n)
			mu.Unlock()
		})
	require.NoError(t, err)
	assert.Equal(t, []string{"provider", "consumer"}, order)
}

// drainSerially drains s with one slot and returns the order nodes started in.
func drainSerially(t *testing.T, s *Scheduler[string]) []string {
	t.Helper()
	var order []string
	var mu sync.Mutex
	err := Drain(context.Background(), s,
		func(string) int { return 0 },
		func(int) int { return 1 },
		func(string) int { return 1 },
		func(n string) {
			mu.Lock()
			order = append(order, n)
			mu.Unlock()
		})
	require.NoError(t, err)
	return order
}

// chainsGraph is an independent x ahead of a chain of four and a chain of
// two, in that insertion order.
func chainsGraph() *Scheduler[string] {
	s := NewScheduler[string]()
	s.Add("x")
	s.AddEdge("a1", "a2")
	s.AddEdge("a2", "a3")
	s.AddEdge("a3", "a4")
	s.AddEdge("b1", "b2")
	return s
}

func TestDrainWithoutLongestPathFirstKeepsTheReadyOrder(t *testing.T) {
	assert.Equal(t, []string{"x", "a1", "b1", "a2", "b2", "a3", "a4"}, drainSerially(t, chainsGraph()))
}

// TestDrainStartsTheLongestPathFirst: the head of the longest chain starts
// before the shorter chain and the independent node that were ready with it;
// a2, ready later, still goes ahead of b1, which only waited for the slot
// every node waits for; and nodes of one length keep the order they became
// ready in: b1 was ready before a3.
func TestDrainStartsTheLongestPathFirst(t *testing.T) {
	s := chainsGraph()
	s.StartLongestPathFirst()
	assert.Equal(t, []string{"a1", "a2", "b1", "a3", "x", "b2", "a4"}, drainSerially(t, s))
}

func TestCloneKeepsLongestPathFirst(t *testing.T) {
	s := chainsGraph()
	s.StartLongestPathFirst()
	assert.Equal(t, []string{"a1", "a2", "b1", "a3", "x", "b2", "a4"}, drainSerially(t, s.Clone()))
}

// TestPathLengthsCountRunnableNodesOnly: a pass-through node adds nothing to
// the path through it, and a cycle ends the path where it would close.
func TestPathLengthsCountRunnableNodesOnly(t *testing.T) {
	s := NewScheduler[string]()
	s.AddPassThrough("gate")
	s.AddEdge("a", "gate")
	s.AddEdge("gate", "b")
	s.AddEdge("b", "c")
	assert.Equal(t, map[string]int{"a": 3, "gate": 2, "b": 2, "c": 1}, s.pathLengths())

	cyclic := NewScheduler[string]()
	cyclic.AddEdge("p", "q")
	cyclic.AddEdge("q", "p")
	assert.Equal(t, map[string]int{"p": 2, "q": 1}, cyclic.pathLengths())
}

// TestDrainLongestPathFirstNeverOvertakesAWaitingHead: heavy (weight 2) waits
// at the head while p1 holds one of two slots. l2 becomes ready after it with
// a longer path and would fit the free slot; it still waits behind heavy.
func TestDrainLongestPathFirstNeverOvertakesAWaitingHead(t *testing.T) {
	s := NewScheduler[string]()
	s.Add("p1")
	s.Add("q")
	s.AddEdge("q", "heavy")
	s.AddEdge("q", "l1")
	s.AddEdge("l1", "l2")
	s.AddEdge("l2", "l3")
	s.StartLongestPathFirst()
	weights := map[string]int{"heavy": 2}
	dwell := map[string]time.Duration{"p1": 150 * time.Millisecond, "q": 10 * time.Millisecond, "l1": 10 * time.Millisecond}
	var order []string
	var mu sync.Mutex
	err := Drain(context.Background(), s,
		func(string) int { return 0 },
		func(int) int { return 2 },
		func(n string) int { return max(1, weights[n]) },
		func(n string) {
			mu.Lock()
			order = append(order, n)
			mu.Unlock()
			time.Sleep(dwell[n])
		})
	require.NoError(t, err)
	assert.Less(t, slices.Index(order, "l1"), slices.Index(order, "heavy"), "l1 was ready with heavy and is longer")
	assert.Less(t, slices.Index(order, "heavy"), slices.Index(order, "l2"), "heavy waits at the head; l2 does not overtake it")
}

// TestDrainLongestPathFirstNeverOvertakesAWaitingHeavyNode: heavy needs both
// slots and is ready from the start, beside the heads of two chains of 40 and
// a chain of 2. It waits for the two chains' heads to free their slots, and no
// node that becomes ready after it, however long its chain, starts before it.
func TestDrainLongestPathFirstNeverOvertakesAWaitingHeavyNode(t *testing.T) {
	const chainLength = 40
	s := NewScheduler[string]()
	for _, chain := range []string{"a", "b"} {
		for i := 1; i < chainLength; i++ {
			s.AddEdge(fmt.Sprintf("%s%02d", chain, i), fmt.Sprintf("%s%02d", chain, i+1))
		}
	}
	s.AddEdge("x1", "x2")
	s.Add("heavy")
	s.StartLongestPathFirst()
	var order []string
	var mu sync.Mutex
	err := Drain(context.Background(), s,
		func(string) int { return 0 },
		func(int) int { return 2 },
		func(n string) int {
			if n == "heavy" {
				return 2
			}
			return 1
		},
		func(n string) {
			mu.Lock()
			order = append(order, n)
			mu.Unlock()
			time.Sleep(time.Millisecond)
		})
	require.NoError(t, err)
	heavy := slices.Index(order, "heavy")
	for _, later := range []string{"a02", "b02", "x2"} {
		assert.Less(t, heavy, slices.Index(order, later), "%s became ready after heavy", later)
	}
}

// wideFrontier is n roots ready at once, root i ahead of a chain of n - i
// nodes, so the roots become ready in ascending path length.
func wideFrontier(n int) *Scheduler[string] {
	s := NewScheduler[string]()
	for i := range n {
		s.Add(fmt.Sprintf("r%06d", i))
	}
	for i := 1; i < n; i++ {
		s.AddEdge(fmt.Sprintf("c%06d", i), fmt.Sprintf("c%06d", i+1))
	}
	for i := range n - 1 {
		s.AddEdge(fmt.Sprintf("r%06d", i), fmt.Sprintf("c%06d", n-i))
	}
	return s
}

// drainEmpty drains s over four slots with nodes that do nothing.
func drainEmpty(b testing.TB, s *Scheduler[string]) {
	b.Helper()
	require.NoError(b, Drain(context.Background(), s, func(string) int { return 0 },
		func(int) int { return 4 }, func(string) int { return 1 }, func(string) {}))
}

// TestLongestPathFirstOnAWideFrontierGrowsNearLinearly: roots ready at once in
// ascending path length cost the order a sort, not a walk of the queue for
// every root. A frontier eight times as wide is queued once against the narrow
// one eight times: a queue linear in its nodes does the same work for both, a
// walk eight times the work for the wide one, and the stable sort and the cache
// cost the wide one less than twice the time. Only the queue is timed: the
// goroutines that run the nodes decide how often a node that goes to the front
// moves the queue's tail. Each side keeps its fastest of a few tries, so a try
// the machine's load slowed down cannot fail it.
func TestLongestPathFirstOnAWideFrontierGrowsNearLinearly(t *testing.T) {
	const roots = 2000
	const growthFactor = 8
	const slowdownBound = 4
	const attempts = 7
	narrow := wideFrontierBatch(roots)
	wide := wideFrontierBatch(growthFactor * roots)
	narrowBest, wideBest := time.Duration(math.MaxInt64), time.Duration(math.MaxInt64)
	for range attempts {
		narrowBest = min(narrowBest, timeLongestPathFirstQueue(narrow, growthFactor))
		wideBest = min(wideBest, timeLongestPathFirstQueue(wide, 1))
	}
	assert.Less(t, wideBest, slowdownBound*narrowBest, "%d roots %d times took %v", roots, growthFactor, narrowBest)
}

// wideFrontierBatch is the ready nodes of a wide frontier of roots with their
// path lengths, in the order Drain hands them to their queue.
func wideFrontierBatch(roots int) []queuedNode[string] {
	s := wideFrontier(roots)
	lengths := s.pathLengths()
	var batch []queuedNode[string]
	for _, n := range s.Ready() {
		batch = append(batch, queuedNode[string]{node: n, length: lengths[n]})
	}
	return batch
}

// timeLongestPathFirstQueue queues batch longest path first and takes every
// node from the front, repeatedly, and returns how long that took. Copies and
// queues are allocated before the clock starts, so only the ordering is timed.
func timeLongestPathFirstQueue(batch []queuedNode[string], repetitions int) time.Duration {
	batches := make([][]queuedNode[string], repetitions)
	queues := make([]readyQueue[string], repetitions)
	for i := range repetitions {
		batches[i] = slices.Clone(batch)
		queues[i].nodes = make([]queuedNode[string], 0, len(batch))
	}
	runtime.GC()
	started := time.Now()
	for i := range repetitions {
		queues[i].push(batches[i])
		for len(queues[i].nodes) > 0 {
			queues[i].pop()
		}
	}
	return time.Since(started)
}

func BenchmarkDrainLongestPathFirstWideFrontier(b *testing.B) {
	const roots = 32000
	for _, isOrdered := range []bool{false, true} {
		b.Run(fmt.Sprintf("ordered=%v", isOrdered), func(b *testing.B) {
			for b.Loop() {
				b.StopTimer()
				s := wideFrontier(roots)
				if isOrdered {
					s.StartLongestPathFirst()
				}
				b.StartTimer()
				drainEmpty(b, s)
			}
		})
	}
}
