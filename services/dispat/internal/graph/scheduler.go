package graph

import (
	"cmp"
	"context"
	"fmt"
	"slices"
)

// Scheduler is the incremental core of Kahn's algorithm: a dependency graph
// consumed node by node while something else — a worker pool, a sort loop —
// decides when and in what order the ready nodes actually run.
//
// It is generic because its two users track different node types over the same
// bookkeeping: the planner sorts package names, the executor schedules
// (package, stage) task nodes. Both need exactly this and nothing more —
// nodes, edges, the ready frontier, and "this one finished, what became
// ready?" — so this is the whole API.
//
// Ready and Done return nodes in insertion order (of nodes and edges
// respectively), so a caller that wants a specific order — the sorter's
// alphabetical tie-break, say — imposes it on top, and a caller that does not
// still gets deterministic behaviour for free.
type Scheduler[N comparable] struct {
	nodes      []N
	indeg      map[N]int
	dependents map[N][]N
	handed     map[N]bool // already returned by Ready or Done, or completed in place
	// passThroughs are the nodes nothing runs, in registration order; see
	// AddPassThrough.
	passThroughs  []N
	isPassThrough map[N]bool
	// edgeSequences numbers each node's dependent edges in the order they
	// were stated, and is kept only by a scheduler with pass-through nodes:
	// it is how Done hands out what a pass-through node readied in the
	// place of the edge that readied it.
	edgeSequences map[N][]int
	edgeCount     int
	// isLongestPathFirst makes Drain order each class's ready nodes by their
	// path lengths; see StartLongestPathFirst.
	isLongestPathFirst bool
}

// Edge is one stated dependency, including edges through a pass-through
// vertex. It exposes the exact compiled graph without draining it.
type Edge[N comparable] struct {
	Before N
	After  N
}

const (
	schedulerInitialEdgeSliceLength = 0
	// A node counts itself on its path; a pass-through node runs nothing and
	// counts for nothing.
	schedulerOwnPathLength         = 1
	schedulerPassThroughPathLength = 0
	// schedulerNoPathLength is the length of a path that leaves the graph or
	// closes a cycle, which Drain reports on its own.
	schedulerNoPathLength = 0
	// schedulerQueueFront is the position of the node a class launches next.
	schedulerQueueFront = 0
	// The waiting heap is binary: the children of the node at i are at
	// i*schedulerHeapBranching+schedulerHeapChildOffset and the one after.
	schedulerHeapRoot        = 0
	schedulerHeapBranching   = 2
	schedulerHeapChildOffset = 1
	// schedulerSingleSlotWeight is the cost of a node that needs one slot,
	// the least any node costs.
	schedulerSingleSlotWeight = 1
)

// Edges returns the compiled edges in a stable node/dependent order. A caller
// may digest or index them once; repeated calls are not part of scheduling.
func (s *Scheduler[N]) Edges() []Edge[N] {
	edges := make([]Edge[N], schedulerInitialEdgeSliceLength, s.edgeCount)
	for _, before := range append(slices.Clone(s.passThroughs), s.nodes...) {
		for _, after := range s.dependents[before] {
			edges = append(edges, Edge[N]{Before: before, After: after})
		}
	}
	return edges
}

// PassThroughNodes names graph-only vertices in their registration order.
func (s *Scheduler[N]) PassThroughNodes() []N { return slices.Clone(s.passThroughs) }

// Clone creates an independent scheduler at the same frontier. A release can
// compile once before preflight and drain a copy without mutating the graph
// whose digest all nodes verified.
func (s *Scheduler[N]) Clone() *Scheduler[N] {
	copy := &Scheduler[N]{
		nodes: slices.Clone(s.nodes), indeg: make(map[N]int, len(s.indeg)),
		dependents: make(map[N][]N, len(s.dependents)), handed: make(map[N]bool, len(s.handed)),
		passThroughs: slices.Clone(s.passThroughs), edgeCount: s.edgeCount,
		isLongestPathFirst: s.isLongestPathFirst,
	}
	if s.isPassThrough != nil {
		copy.isPassThrough = make(map[N]bool, len(s.isPassThrough))
		copy.edgeSequences = make(map[N][]int, len(s.edgeSequences))
	}
	for n, degree := range s.indeg {
		copy.indeg[n] = degree
	}
	for n, children := range s.dependents {
		copy.dependents[n] = slices.Clone(children)
	}
	for n, handed := range s.handed {
		copy.handed[n] = handed
	}
	for n, through := range s.isPassThrough {
		copy.isPassThrough[n] = through
	}
	for n, sequence := range s.edgeSequences {
		copy.edgeSequences[n] = slices.Clone(sequence)
	}
	return copy
}

// NewScheduler returns an empty scheduler.
func NewScheduler[N comparable]() *Scheduler[N] {
	return &Scheduler[N]{
		indeg:      make(map[N]int),
		dependents: make(map[N][]N),
		handed:     make(map[N]bool),
	}
}

// Add registers a node; adding one twice is a no-op. Nodes named by AddEdge
// are registered implicitly, so Add is only needed for isolated nodes.
func (s *Scheduler[N]) Add(n N) {
	if _, ok := s.indeg[n]; ok {
		return
	}
	s.indeg[n] = 0
	s.nodes = append(s.nodes, n)
}

// AddPassThrough registers a node that stands for an ordering rather than for
// work. It is never handed out and never counted: it completes in place the
// moment its last dependency does, so its dependents wait for everything it
// waits for. One between j dependencies and k dependents states with j + k
// edges what j * k edges would state directly.
//
// Pass-through nodes are added before any edge, because only then can every
// edge be numbered for Done's order, a cost a graph without them never pays.
func (s *Scheduler[N]) AddPassThrough(n N) {
	if s.edgeCount > 0 {
		panic("graph: a pass-through node is added before the edges")
	}
	if _, ok := s.indeg[n]; ok {
		return
	}
	if s.isPassThrough == nil {
		s.isPassThrough = make(map[N]bool)
		s.edgeSequences = make(map[N][]int)
	}
	s.indeg[n] = 0
	s.isPassThrough[n] = true
	s.passThroughs = append(s.passThroughs, n)
}

// AddEdge records that after may only run once before has completed. Both
// nodes are registered as a side effect.
func (s *Scheduler[N]) AddEdge(before, after N) {
	s.Add(before)
	s.Add(after)
	s.indeg[after]++
	s.dependents[before] = append(s.dependents[before], after)
	if s.edgeSequences != nil {
		s.edgeSequences[before] = append(s.edgeSequences[before], s.edgeCount)
	}
	s.edgeCount++
}

// StartLongestPathFirst makes Drain start, among the ready nodes of one class,
// those with the most nodes on the longest path from them to the end of the
// graph first, the node itself counted. Every chain's head is ready at once,
// and a run lasts at least as long as its longest chain: started last, that
// chain costs its whole length after everything else has finished. Nodes of
// equal length keep the order they became ready in, so a graph whose ready
// nodes all have one length drains exactly as without it. A node never goes
// ahead of a waiting node that needs more than one slot and became ready
// before it, so a heavy node is never overtaken by lighter ones that became
// ready after it. It changes the order only: edges, classes and budgets stay
// as they are.
func (s *Scheduler[N]) StartLongestPathFirst() { s.isLongestPathFirst = true }

// pathLengths is the number of nodes on the longest path from each node to
// the end of the graph, the node itself included and pass-through nodes not
// counted. A path that closes a cycle ends where it would close it.
func (s *Scheduler[N]) pathLengths() map[N]int {
	lengths := make(map[N]int, len(s.indeg))
	isVisiting := make(map[N]bool)
	var walk func(N) int
	walk = func(n N) int {
		if length, isKnown := lengths[n]; isKnown {
			return length
		}
		if isVisiting[n] {
			return schedulerNoPathLength
		}
		isVisiting[n] = true
		longest := schedulerNoPathLength
		for _, dep := range s.dependents[n] {
			longest = max(longest, walk(dep))
		}
		own := schedulerOwnPathLength
		if s.isPassThrough[n] {
			own = schedulerPassThroughPathLength
		}
		lengths[n] = longest + own
		return lengths[n]
	}
	for _, n := range s.passThroughs {
		walk(n)
	}
	for _, n := range s.nodes {
		walk(n)
	}
	return lengths
}

// Len is the total number of nodes, pass-through nodes not counted.
func (s *Scheduler[N]) Len() int { return len(s.nodes) }

// Nodes returns runnable vertices in registration order before draining them.
// Pass-through vertices carry dependencies and never require execution.
func (s *Scheduler[N]) Nodes() []N { return append([]N(nil), s.nodes...) }

// EdgeLen is the number of edges stated, pass-through nodes' own included,
// which is what the graph costs to hold and to drain.
func (s *Scheduler[N]) EdgeLen() int { return s.edgeCount }

// CycleNodes names exactly the vertices on directed cycles without consuming
// the scheduler. Pass-through vertices are included because a cycle through
// a zero-duration relay still prevents its dependent tasks from starting.
func (s *Scheduler[N]) CycleNodes() []N {
	all := append(slices.Clone(s.passThroughs), s.nodes...)
	reverse := make(map[N][]N, len(all))
	for from, next := range s.dependents {
		for _, to := range next {
			reverse[to] = append(reverse[to], from)
		}
	}
	type frame struct {
		node  N
		index int
	}
	seen := make(map[N]bool, len(all))
	order := make([]N, 0, len(all))
	for _, root := range all {
		if seen[root] {
			continue
		}
		seen[root] = true
		stack := []frame{{node: root}}
		for len(stack) > 0 {
			top := &stack[len(stack)-1]
			if top.index < len(s.dependents[top.node]) {
				to := s.dependents[top.node][top.index]
				top.index++
				if !seen[to] {
					seen[to] = true
					stack = append(stack, frame{node: to})
				}
				continue
			}
			order = append(order, top.node)
			stack = stack[:len(stack)-1]
		}
	}
	seen = make(map[N]bool, len(all))
	onCycle := make(map[N]bool)
	for i := len(order) - 1; i >= 0; i-- {
		root := order[i]
		if seen[root] {
			continue
		}
		seen[root] = true
		component := []N{root}
		stack := []N{root}
		for len(stack) > 0 {
			n := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			for _, from := range reverse[n] {
				if !seen[from] {
					seen[from] = true
					component = append(component, from)
					stack = append(stack, from)
				}
			}
		}
		if len(component) > 1 {
			for _, n := range component {
				onCycle[n] = true
			}
			continue
		}
		for _, to := range s.dependents[root] {
			if to == root {
				onCycle[root] = true
				break
			}
		}
	}
	var cyclic []N
	for _, n := range all {
		if onCycle[n] {
			cyclic = append(cyclic, n)
		}
	}
	return cyclic
}

// Ready returns the nodes with no pending dependencies that have not been
// handed out yet, in insertion order. The initial frontier, on a fresh
// scheduler. Pass-through nodes with nothing to wait for complete first, so
// what they held back is part of the frontier at its own insertion place.
func (s *Scheduler[N]) Ready() []N {
	for _, n := range s.passThroughs {
		if s.indeg[n] == 0 && !s.handed[n] {
			s.handed[n] = true
			s.completeOnFrontier(n)
		}
	}
	var out []N
	for _, n := range s.nodes {
		if s.indeg[n] == 0 && !s.handed[n] {
			s.handed[n] = true
			out = append(out, n)
		}
	}
	return out
}

// completeOnFrontier completes a pass-through node before anything ran. The
// pass-through nodes it readies complete with it; the nodes that run are left
// for Ready's scan, which keeps them in insertion order.
func (s *Scheduler[N]) completeOnFrontier(n N) {
	for _, dep := range s.dependents[n] {
		s.indeg[dep]--
		if s.indeg[dep] == 0 && s.isPassThrough[dep] && !s.handed[dep] {
			s.handed[dep] = true
			s.completeOnFrontier(dep)
		}
	}
}

// Done marks a node complete and returns the nodes that just became ready, in
// edge insertion order. A pass-through node it readies completes in place,
// and each node that readies hands out at the place of the edge that readied
// it. A caller that states a pass-through node's edges to its dependents where
// the direct edges would have stood gets the direct graph's order.
func (s *Scheduler[N]) Done(n N) []N {
	if s.isPassThrough == nil {
		return s.completeDirect(n)
	}
	readied := s.completeThrough(n, nil)
	if len(readied) == 0 {
		return nil
	}
	slices.SortFunc(readied, func(a, b readiedNode[N]) int { return cmp.Compare(a.sequence, b.sequence) })
	out := make([]N, len(readied))
	for i, r := range readied {
		out[i] = r.node
	}
	return out
}

// completeDirect is Done on a graph with no pass-through node, whose edges
// already come in insertion order.
func (s *Scheduler[N]) completeDirect(n N) []N {
	var out []N
	for _, dep := range s.dependents[n] {
		s.indeg[dep]--
		if s.indeg[dep] == 0 && !s.handed[dep] {
			s.handed[dep] = true
			out = append(out, dep)
		}
	}
	return out
}

// readiedNode is a node Done hands out with the number of the edge that
// readied it.
type readiedNode[N comparable] struct {
	node     N
	sequence int
}

// completeThrough completes n and appends what it readied, completing in
// place every pass-through node it readies. In place, rather than after n's
// own edges, so that a node readied both through a pass-through node and by a
// later edge of n's is readied by that later edge, as it is when every
// ordering is stated directly.
func (s *Scheduler[N]) completeThrough(n N, readied []readiedNode[N]) []readiedNode[N] {
	sequences := s.edgeSequences[n]
	for i, dep := range s.dependents[n] {
		s.indeg[dep]--
		if s.indeg[dep] != 0 || s.handed[dep] {
			continue
		}
		s.handed[dep] = true
		if s.isPassThrough[dep] {
			readied = s.completeThrough(dep, readied)
			continue
		}
		readied = append(readied, readiedNode[N]{node: dep, sequence: sequences[i]})
	}
	return readied
}

// Blocked returns the nodes that still have pending dependencies, in insertion
// order. After every handed-out node is Done, a non-empty Blocked is exactly
// the members of dependency cycles — which is how TopoSort names them.
func (s *Scheduler[N]) Blocked() []N {
	var out []N
	for _, n := range s.nodes {
		if s.indeg[n] > 0 {
			out = append(out, n)
		}
	}
	return out
}

// Drain consumes the scheduler with bounded parallelism: every node runs
// exactly once in a goroutine of its own, edges respected, with at most
// budget(class(n)) slots of one class occupied at a time (a budget below 1
// is treated as 1). Classes exist because budgets can be independent — the
// executor caps its build and publish stages separately — and each class
// keeps its own ready queue, so a stalled class never blocks another class's
// budget. Drain returns nil once every node has completed.
//
// weight is how many of its class's slots a node occupies, clamped to
// [1, budget] so a node can always launch on an idle class — a package
// weighted past the budget simply runs alone. It must be pure: it is read
// again on completion to release the slots. A node that does not fit waits
// at the head of its queue and nothing behind it overtakes; the head-of-line
// discipline is what makes a heavy node's wait finite instead of starvable.
//
// Two things end it early, both only after every in-flight node has been
// awaited, so no goroutine outlives the call. A cancelled ctx stops new
// launches: nodes not yet launched never run at all and ctx.Err() is
// returned — the caller decides what a never-ran node means. And a graph
// whose remaining nodes can never become ready (a dependency cycle) is
// reported as an error instead of the coordinator blocking forever; callers
// validate their graphs first (the planner rejects cycles as E200), so
// hitting it is a programming error, but a diagnosed one.
//
// Within a class, ready nodes launch in the order they became ready, or, on a
// scheduler told to StartLongestPathFirst, longest path first and in that
// order among equals. Neither places a node ahead of a waiting node that needs
// more than one slot and became ready before it.
//
// This is the one scheduling pump in the program: the executor drains
// (package, stage) tasks over two budgets, the run command drains package
// names over one. run is responsible for its own synchronisation; Drain
// guarantees only the ordering the edges state, plus the happens-before
// between a node's completion and its dependents' starts that the completion
// channel provides.
func Drain[N comparable, C comparable](ctx context.Context, s *Scheduler[N], class func(N) C, budget func(C) int, weight func(N) int, run func(N)) error {
	cost := func(n N, limit int) int { return min(max(1, weight(n)), limit) }
	ready := make(map[C]*readyQueue[N])
	var classes []C // first-seen order, so launch scanning is deterministic
	var lengths map[N]int
	if s.isLongestPathFirst {
		lengths = s.pathLengths()
	}
	// push queues the nodes that became ready together, each in its class.
	queueOf := func(c C) *readyQueue[N] {
		if _, ok := ready[c]; !ok {
			classes = append(classes, c)
			ready[c] = &readyQueue[N]{}
		}
		return ready[c]
	}
	push := func(nodes []N) {
		if lengths == nil {
			for _, n := range nodes {
				queue := queueOf(class(n))
				queue.nodes = append(queue.nodes, queuedNode[N]{node: n})
			}
			return
		}
		batches := make(map[C][]queuedNode[N])
		var batchClasses []C
		for _, n := range nodes {
			c := class(n)
			queueOf(c)
			if _, ok := batches[c]; !ok {
				batchClasses = append(batchClasses, c)
			}
			batches[c] = append(batches[c], queuedNode[N]{node: n, length: lengths[n],
				isHeavy: cost(n, max(1, budget(c))) > schedulerSingleSlotWeight})
		}
		for _, c := range batchClasses {
			ready[c].push(batches[c])
		}
	}
	push(s.Ready())

	inFlight := make(map[C]int)
	inFlightTotal := 0
	done := make(chan N)
	finished, total := 0, s.Len()
	for finished < total {
		if ctx.Err() == nil {
			for _, c := range classes {
				queue := ready[c]
				limit := max(1, budget(c))
				for !queue.isEmpty() {
					n := queue.front()
					w := cost(n, limit)
					if inFlight[c]+w > limit {
						break // head of line waits; nothing overtakes it
					}
					queue.pop()
					inFlight[c] += w
					inFlightTotal++
					go func(n N) {
						run(n)
						done <- n
					}(n)
				}
			}
		}
		if inFlightTotal == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
			// Wrapped in the sentinel TopoSort's CycleError also carries, so
			// a caller can recognise "the graph has no order" with errors.Is
			// rather than by reading the sentence. Not CycleError itself:
			// Drain is generic over the node type and that error names
			// strings.
			return fmt.Errorf("graph: %d node(s) can never become ready: %w", len(s.Blocked()), ErrCycle)
		}
		n := <-done
		c := class(n)
		inFlight[c] -= cost(n, max(1, budget(c)))
		inFlightTotal--
		finished++
		push(s.Done(n))
	}
	return nil
}

// queuedNode is a ready node with what its queue orders it by.
type queuedNode[N comparable] struct {
	node   N
	length int
	// isHeavy is a node that needs more than one slot of its class.
	isHeavy bool
}

// readyQueue is one class's ready nodes in launch order. Unordered, Drain
// appends to nodes, so it is a queue in the order the nodes became ready.
// Ordered, nodes holds the waiting nodes up to and including the last one that
// needs more than one slot, in launch order, and waiting the nodes behind it:
// a heap that hands them out in non-increasing path length, equals in the
// order they became ready. A node that becomes ready enters the heap only, so
// it never goes ahead of a heavy node that is waiting.
type readyQueue[N comparable] struct {
	nodes   []queuedNode[N]
	waiting []waitingNode[N]
	// sequence numbers the nodes in the order they entered waiting.
	sequence int
}

// waitingNode is a node in the heap with the place it entered it at, which
// orders nodes of equal path length.
type waitingNode[N comparable] struct {
	queuedNode[N]
	sequence int
}

// push places nodes that became ready together in an ordered queue, longest
// first and in the order they became ready among equals. A heavy node and every
// node the heap would hand out before it leave the heap for nodes in that
// order, so nothing that becomes ready later goes ahead of them. Inserting and
// taking a node cost a logarithm of the heap, never a move of its tail.
func (q *readyQueue[N]) push(batch []queuedNode[N]) {
	slices.SortStableFunc(batch, func(a, b queuedNode[N]) int { return cmp.Compare(b.length, a.length) })
	for _, entry := range batch {
		q.sequence++
		q.pushWaiting(waitingNode[N]{queuedNode: entry, sequence: q.sequence})
		if entry.isHeavy {
			q.fixWaitingThrough(q.sequence)
		}
	}
}

// fixWaitingThrough moves the heap's nodes to nodes, in the order the heap
// hands them out, up to and including the one with the given sequence.
func (q *readyQueue[N]) fixWaitingThrough(sequence int) {
	for {
		top := q.popWaiting()
		q.nodes = append(q.nodes, top.queuedNode)
		if top.sequence == sequence {
			return
		}
	}
}

// isEmpty is a queue with no node waiting.
func (q *readyQueue[N]) isEmpty() bool { return len(q.nodes) == 0 && len(q.waiting) == 0 }

// front is the node the class launches next.
func (q *readyQueue[N]) front() N {
	if len(q.nodes) > 0 {
		return q.nodes[schedulerQueueFront].node
	}
	return q.waiting[schedulerHeapRoot].node
}

// pop removes the node at the front once it has launched.
func (q *readyQueue[N]) pop() {
	if len(q.nodes) > 0 {
		q.nodes = q.nodes[1:]
		return
	}
	q.popWaiting()
}

// isWaitingAhead is whether a leaves the heap before b.
func isWaitingAhead[N comparable](a, b waitingNode[N]) bool {
	if a.length != b.length {
		return a.length > b.length
	}
	return a.sequence < b.sequence
}

func (q *readyQueue[N]) pushWaiting(entry waitingNode[N]) {
	q.waiting = append(q.waiting, entry)
	at := len(q.waiting) - 1
	for at > schedulerHeapRoot {
		parent := (at - schedulerHeapChildOffset) / schedulerHeapBranching
		if !isWaitingAhead(q.waiting[at], q.waiting[parent]) {
			return
		}
		q.waiting[at], q.waiting[parent] = q.waiting[parent], q.waiting[at]
		at = parent
	}
}

func (q *readyQueue[N]) popWaiting() waitingNode[N] {
	top := q.waiting[schedulerHeapRoot]
	last := len(q.waiting) - 1
	q.waiting[schedulerHeapRoot] = q.waiting[last]
	q.waiting[last] = waitingNode[N]{}
	q.waiting = q.waiting[:last]
	at := schedulerHeapRoot
	for {
		child := at*schedulerHeapBranching + schedulerHeapChildOffset
		if child >= last {
			return top
		}
		if next := child + 1; next < last && isWaitingAhead(q.waiting[next], q.waiting[child]) {
			child = next
		}
		if !isWaitingAhead(q.waiting[child], q.waiting[at]) {
			return top
		}
		q.waiting[at], q.waiting[child] = q.waiting[child], q.waiting[at]
		at = child
	}
}
