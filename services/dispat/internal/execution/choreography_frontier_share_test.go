// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// shareFirstNode sorts before every executor name below, so in the signed
// membership it is rank 0 although it runs no executor task: the place the
// share used to be taken from.
const shareFirstNode = "a-first"

var shareExecutors = []string{"build-a", "build-b"}

// shareRoomEverywhere is a share's view where every executor has room: the
// share is then taken among all of them.
func shareRoomEverywhere(string, int) bool { return true }

// shareSpec is a build of task eligible on executors after predecessors.
func shareSpec(task string, executors []string, predecessors ...string) ChoreographyTaskSpec {
	binding := testReturnBinding()
	return ChoreographyTaskSpec{Task: task, Kind: KindBuild,
		Branch: FormatChoreographyTaskBranch(binding.Run, task), ReservationOID: strings.Repeat("a", 40),
		Weight: 1, TemplateDigest: strings.Repeat("b", 64), EligibleNodes: executors,
		Placement: PlacementWorker, Budget: ChoreographyBudgetBuild, Predecessors: predecessors}
}

// newShareFrontier is node's frontier over specs.
func newShareFrontier(t testing.TB, node string, specs []ChoreographyTaskSpec) *ChoreographyFrontier {
	t.Helper()
	frontier, err := NewChoreographyFrontier(ChoreographyFrontierOptions{Binding: testReturnBinding(), Node: node,
		Tasks: slices.Clone(specs)})
	require.NoError(t, err)
	return frontier
}

// chainsShareSpecs is the experiment's chains cell: chains of 1, 2, 4 and 8
// builds, then four independent builds, packages p01..p19 in that order.
func chainsShareSpecs(executors []string) ([]ChoreographyTaskSpec, map[string]time.Duration) {
	const chainHold, shortHold = 750 * time.Millisecond, 250 * time.Millisecond
	specs := []ChoreographyTaskSpec{}
	holds := map[string]time.Duration{}
	index := 1
	for unit, length := range []int{1, 2, 4, 8, 1, 1, 1, 1} {
		previous := []string{}
		for range length {
			task := fmt.Sprintf("p%02d:build", index)
			specs = append(specs, shareSpec(task, executors, previous...))
			holds[task] = chainHold
			if unit >= 4 {
				holds[task] = shortHold
			}
			previous = []string{task}
			index++
		}
	}
	return specs, holds
}

func shareCandidates(pathLengths map[string]int, executors []string) []frontierShareCandidate {
	pool := []frontierShareCandidate{}
	for task, length := range pathLengths {
		pool = append(pool, frontierShareCandidate{task: task, pathLength: length, eligibleNodes: executors})
	}
	return pool
}

// The order is total: the longest chain first, then the task name, whatever
// order the candidates arrive in.
func TestFrontierShareOrdersByLongestChainThenName(t *testing.T) {
	pool := shareCandidates(map[string]int{"d": 1, "b": 3, "c": 1, "a": 1, "e": 2, "f": 3}, shareExecutors)
	want := []string{"b", "f", "e", "a", "c", "d"}
	random := rand.New(rand.NewPCG(1, 2))
	for range 20 {
		random.Shuffle(len(pool), func(left, right int) { pool[left], pool[right] = pool[right], pool[left] })
		slices.SortFunc(pool, compareFrontierShareCandidates)
		got := []string{}
		for _, candidate := range pool {
			got = append(got, candidate.task)
		}
		require.Equal(t, want, got)
	}
}

// Every node computes the same share from the same signed graph, whatever
// order its queue holds the tasks in: equal chains resolve by name, not by
// queue position.
func TestFrontierShareIsTheSameOnEveryNode(t *testing.T) {
	specs := []ChoreographyTaskSpec{shareSpec("z:build", shareExecutors), shareSpec("y:build", shareExecutors),
		shareSpec("x:build", shareExecutors), shareSpec("w:build", shareExecutors)}
	reversed := slices.Clone(specs)
	slices.Reverse(reversed)
	for _, node := range shareExecutors {
		first := selectSpread(t, newShareFrontier(t, node, specs))
		again := selectSpread(t, newShareFrontier(t, node, reversed))
		require.Equal(t, first, again, "%s picks by name, not by queue order", node)
	}
	require.Equal(t, "w:build", selectSpread(t, newShareFrontier(t, "build-a", specs)), "ties go by name")
	require.Equal(t, "y:build", selectSpread(t, newShareFrontier(t, "build-b", specs)))
}

// Two executors of the same tasks are never sent to the same entry while the
// pool holds at least as many entries as executors; with fewer, every entry
// still has an executor and none has more than its even part. The first
// executor takes the head.
func TestFrontierShareGivesEachExecutorItsOwnEntry(t *testing.T) {
	for count := 1; count <= 6; count++ {
		executors := []string{}
		for rank := range count {
			executors = append(executors, fmt.Sprintf("node-%d", rank))
		}
		for length := 1; length <= 24; length++ {
			lengths := map[string]int{}
			for index := range length {
				lengths[fmt.Sprintf("t%02d", index)] = 1
			}
			pool := shareCandidates(lengths, executors)
			slices.SortFunc(pool, compareFrontierShareCandidates)
			taken := map[int]int{}
			for rank, node := range executors {
				entry := chooseFrontierShare(pool, node, shareRoomEverywhere)
				require.GreaterOrEqual(t, entry, 0)
				require.Less(t, entry, length)
				if rank == 0 {
					require.Equal(t, 0, entry, "the first executor takes the head")
				}
				taken[entry]++
			}
			if length >= count {
				require.Len(t, taken, count, "%d executors, %d entries: %v", count, length, taken)
				continue
			}
			require.Len(t, taken, length, "every entry has an executor: %v", taken)
			for entry, nodes := range taken {
				require.LessOrEqual(t, nodes, (count+length-1)/length, "entry %d", entry)
			}
		}
	}
}

// The head of the longest chain goes to the first of the task's executors,
// not past it: the first node, which runs no executor task here, does not
// count.
func TestFrontierShareGivesTheLongestChainToTheFirstExecutor(t *testing.T) {
	specs, _ := chainsShareSpecs(shareExecutors)
	first := selectSpread(t, newShareFrontier(t, "build-a", specs))
	second := selectSpread(t, newShareFrontier(t, "build-b", specs))
	require.Equal(t, "p08:build", first, "the 8-build chain's head")
	require.NotEqual(t, first, second)
}

// When the first node runs tasks too it is one of their executors and takes
// the head itself.
func TestFrontierShareCountsAFirstNodeThatExecutes(t *testing.T) {
	executors := append([]string{shareFirstNode}, shareExecutors...)
	specs, _ := chainsShareSpecs(executors)
	picks := map[string]string{}
	for _, node := range executors {
		picks[node] = selectSpread(t, newShareFrontier(t, node, specs))
	}
	require.Equal(t, "p08:build", picks[shareFirstNode])
	require.Len(t, map[string]bool{picks[shareFirstNode]: true, picks["build-a"]: true, picks["build-b"]: true}, 3)
}

// A node with several slots selects once per free slot; each selection is its
// share of the pool as it stands, which no longer holds its earlier pick.
func TestFrontierShareTakesOneShareForEachSlot(t *testing.T) {
	specs := []ChoreographyTaskSpec{}
	for index := range 6 {
		specs = append(specs, shareSpec(fmt.Sprintf("t%d:build", index), shareExecutors))
	}
	frontier := newShareFrontier(t, "build-b", specs)
	require.Equal(t, "t3:build", selectSpread(t, frontier), "half way through six")
	require.Equal(t, "t2:build", selectSpread(t, frontier), "half way through the five left")
	frontier = newShareFrontier(t, "build-a", specs)
	require.Equal(t, "t0:build", selectSpread(t, frontier))
	require.Equal(t, "t1:build", selectSpread(t, frontier))
}

// A node that joined after the graph was signed is on no task's list: it
// counts at its name's place in a list one longer and, while the listed
// executors' entries are distinct, meets at most one of them. A listed
// executor that left changes no other executor's entry.
func TestFrontierShareOfANodeThatJoinedOrLeft(t *testing.T) {
	executors := []string{"build-a", "build-c"}
	const joiner = "build-b"
	for length := 1; length <= 16; length++ {
		lengths := map[string]int{}
		for index := range length {
			lengths[fmt.Sprintf("t%02d", index)] = 1
		}
		pool := shareCandidates(lengths, executors)
		slices.SortFunc(pool, compareFrontierShareCandidates)
		joined := chooseFrontierShare(pool, joiner, shareRoomEverywhere)
		require.Equal(t, 1*length/3, joined, "rank 1 of 3 at %d entries", length)
		met := 0
		for _, node := range executors {
			if chooseFrontierShare(pool, node, shareRoomEverywhere) == joined {
				met++
			}
		}
		if length < len(executors) {
			continue
		}
		require.LessOrEqual(t, met, 1)
		require.Equal(t, length/2, chooseFrontierShare(pool, "build-c", shareRoomEverywhere), "build-a's absence moves nothing")
	}
	specs := []ChoreographyTaskSpec{}
	for index := range 6 {
		specs = append(specs, shareSpec(fmt.Sprintf("t%d:build", index), executors))
	}
	frontier, err := NewChoreographyFrontier(ChoreographyFrontierOptions{Binding: testReturnBinding(), Node: joiner,
		Tasks: specs, NodePolicy: []ChoreographyRuntimeNode{{Name: joiner, Capacity: 1}}})
	require.NoError(t, err)
	require.Equal(t, "t2:build", selectSpread(t, frontier), "a late joiner runs worker tasks at its own share")
}

// Eligibility differs per task: a node's pool holds only the tasks it may run,
// and the share is taken among the executors of the pool's head, over the
// tasks with exactly those executors. Two nodes then meet on one task only
// when that list has more executors than tasks.
func TestFrontierShareWithMixedEligibility(t *testing.T) {
	both, onlyB := []string{"build-a", "build-b"}, []string{"build-b"}
	specs := []ChoreographyTaskSpec{shareSpec("t1:build", both), shareSpec("t1:test", both, "t1:build"),
		shareSpec("t1:pack", both, "t1:test"), shareSpec("t2:build", onlyB), shareSpec("t2:test", onlyB, "t2:build"),
		shareSpec("t3:build", both), shareSpec("t4:build", both)}
	require.Equal(t, "t1:build", selectSpread(t, newShareFrontier(t, "build-a", specs)))
	require.Equal(t, "t3:build", selectSpread(t, newShareFrontier(t, "build-b", specs)),
		"half way through the three tasks both may run")
	longerForB := append(slices.Clone(specs), shareSpec("u:build", onlyB), shareSpec("u:test", onlyB, "u:build"),
		shareSpec("u:pack", onlyB, "u:test"), shareSpec("u:ship", onlyB, "u:pack"))
	require.Equal(t, "t1:build", selectSpread(t, newShareFrontier(t, "build-a", longerForB)),
		"a task the node may not run is not its share")

	// Without the class, b and c would both take t0: b at 1 of 4 entries of
	// its pool, c at 2 of 4 of its own. With it c takes t2, which it shares
	// with a because t2's two executors have one entry.
	pool := []frontierShareCandidate{{task: "t2", pathLength: 3, eligibleNodes: []string{"a", "c"}},
		{task: "t4", pathLength: 3, eligibleNodes: []string{"a", "b", "c"}},
		{task: "t0", pathLength: 2, eligibleNodes: []string{"a", "b", "c"}},
		{task: "t3", pathLength: 2, eligibleNodes: []string{"b"}},
		{task: "t1", pathLength: 1, eligibleNodes: []string{"a", "b", "c"}}}
	picks := map[string]string{}
	for _, node := range []string{"a", "b", "c"} {
		own := []frontierShareCandidate{}
		for _, candidate := range pool {
			if slices.Contains(candidate.eligibleNodes, node) {
				own = append(own, candidate)
			}
		}
		picks[node] = own[chooseFrontierShare(own, node, shareRoomEverywhere)].task
	}
	require.Equal(t, map[string]string{"a": "t2", "b": "t0", "c": "t2"}, picks)

	nodes := []string{"n0", "n1", "n2", "n3"}
	random := rand.New(rand.NewPCG(3, 4))
	for range 2000 {
		pool := []frontierShareCandidate{}
		for index := range 1 + random.IntN(8) {
			executors := []string{}
			for _, node := range nodes {
				if random.IntN(2) == 0 {
					executors = append(executors, node)
				}
			}
			pool = append(pool, frontierShareCandidate{task: fmt.Sprintf("t%d", index),
				pathLength: 1 + random.IntN(3), eligibleNodes: executors})
		}
		slices.SortFunc(pool, compareFrontierShareCandidates)
		picked := map[string]string{}
		for _, node := range nodes {
			own := []frontierShareCandidate{}
			for _, candidate := range pool {
				if slices.Contains(candidate.eligibleNodes, node) {
					own = append(own, candidate)
				}
			}
			if len(own) == 0 {
				continue
			}
			task := own[chooseFrontierShare(own, node, shareRoomEverywhere)]
			if other, isTaken := picked[task.task]; isTaken {
				entries := 0
				for _, candidate := range pool {
					if slices.Equal(candidate.eligibleNodes, task.eligibleNodes) {
						entries++
					}
				}
				require.Less(t, entries, len(task.eligibleNodes),
					"%s and %s both sent to %s with enough entries: %+v", other, node, task.task, pool)
			}
			picked[task.task] = node
		}
	}
}

// shareClaimOrder runs the chains cell on executors with every ready task
// prepared: an idle executor proposes its share at once, the others learn of
// the claim at once, and a task ends after its hold. Executors free at the
// same moment select in name order.
func shareClaimOrder(t *testing.T, executors []string) []string {
	t.Helper()
	specs, holds := chainsShareSpecs(executors)
	frontiers := map[string]*ChoreographyFrontier{}
	for _, node := range executors {
		frontiers[node] = newShareFrontier(t, node, specs)
	}
	type running struct {
		task string
		end  time.Duration
	}
	busy := map[string]running{}
	order := []string{}
	now := time.Duration(0)
	for len(order) < len(specs) || len(busy) > 0 {
		for _, node := range executors {
			if _, isBusy := busy[node]; isBusy {
				continue
			}
			ready, ok, err := frontiers[node].SelectReady()
			require.NoError(t, err)
			if !ok {
				continue
			}
			for _, other := range frontiers {
				other.tasks[ready.Spec.Task].state = frontierPending
			}
			busy[node] = running{task: ready.Spec.Task, end: now + holds[ready.Spec.Task]}
			order = append(order, ready.Spec.Task)
		}
		next := time.Duration(-1)
		for _, work := range busy {
			if next < 0 || work.end < next {
				next = work.end
			}
		}
		now = next
		for _, node := range executors {
			work, isBusy := busy[node]
			if !isBusy || work.end != now {
				continue
			}
			delete(busy, node)
			for _, frontier := range frontiers {
				task := frontier.tasks[work.task]
				task.state = frontierTerminal
				require.NoError(t, frontier.releaseChildren(task))
			}
		}
	}
	return order
}

// The chains cell's claim order: the first executor starts the 8-build chain
// and keeps taking its next build, the head of what is left, while the others
// take their shares of the rest.
func TestFrontierShareClaimsTheChainsCellLongestChainFirst(t *testing.T) {
	for _, row := range []struct {
		name      string
		executors []string
		want      string
	}{
		{name: "two executors, first node runs none", executors: shareExecutors,
			want: "p08:build p16:build p17:build p01:build p09:build p18:build p10:build p02:build p11:build p03:build p04:build p19:build p12:build p05:build p13:build p06:build p14:build p07:build p15:build"},
		{name: "three executors", executors: []string{"build-a", "build-b", "build-c"},
			want: "p08:build p01:build p18:build p17:build p16:build p09:build p02:build p19:build p04:build p10:build p03:build p05:build p11:build p06:build p12:build p07:build p13:build p14:build p15:build"},
		{name: "first node executes too", executors: append([]string{shareFirstNode}, shareExecutors...),
			want: "p08:build p01:build p18:build p17:build p16:build p09:build p02:build p19:build p04:build p10:build p03:build p05:build p11:build p06:build p12:build p07:build p13:build p14:build p15:build"},
	} {
		t.Run(row.name, func(t *testing.T) {
			order := shareClaimOrder(t, row.executors)
			require.Equal(t, "p08:build", order[0], "%v", order)
			require.Equal(t, row.want, strings.Join(order, " "))
		})
	}
}

// A task the node put back without a proposal waits behind the equally long
// tasks it has not tried, so a task that keeps failing locally does not hold
// the node's head; a longer chain still comes first.
func TestFrontierSharePutsAReturnedTaskBehindItsEquals(t *testing.T) {
	specs := []ChoreographyTaskSpec{shareSpec("a:build", shareExecutors), shareSpec("b:build", shareExecutors),
		shareSpec("c:build", shareExecutors), shareSpec("c:test", shareExecutors, "c:build")}
	frontier := newShareFrontier(t, "build-a", specs)
	require.Equal(t, "c:build", selectSpread(t, frontier))
	require.NoError(t, frontier.ReturnUnproposed("c:build"))
	require.Equal(t, "c:build", selectSpread(t, frontier), "the longer chain still comes first")
	require.NoError(t, frontier.ReturnUnproposed("c:build"))
	frontier.tasks["c:build"].state = frontierPending
	require.Equal(t, "a:build", selectSpread(t, frontier))
	require.NoError(t, frontier.ReturnUnproposed("a:build"))
	require.Equal(t, "b:build", selectSpread(t, frontier), "a waits behind b, which it had not tried")
}

// TestFrontierShareLeavesOutANodeHeldUpByALongTask: the skew cell's two
// long builds sort first. build-a holds the first while build-b runs two
// short ones: build-a has no room and was admitted no claim since build-b's
// claim before its last, so build-b's share leaves it out and build-b takes
// the second long build; counted among both, build-b took the middle and the
// head waited for build-a (SPEC §28.3). build-a counts again with a slot
// left, with a claim as recent as build-b's previous one, once its claim
// ended or was retried, and where the feed shows no capacity for it; a
// draining node never counts; the node choosing always counts, although its
// own slots are full.
func TestFrontierShareLeavesOutANodeHeldUpByALongTask(t *testing.T) {
	specs := []ChoreographyTaskSpec{}
	for index := 1; index <= 16; index++ {
		specs = append(specs, shareSpec(fmt.Sprintf("p%02d:build", index), shareExecutors))
	}
	type step struct {
		kind       ChoreographyEventKind
		task, node string
	}
	choose := func(members []ChoreographyRuntimeNode, steps ...step) string {
		frontier, err := NewChoreographyFrontier(ChoreographyFrontierOptions{Binding: testReturnBinding(),
			Node: "build-b", Tasks: slices.Clone(specs), Members: members})
		require.NoError(t, err)
		events := []ChoreographyEvent{}
		for index, step := range steps {
			sequence := uint64(index + 1)
			events = append(events, ChoreographyEvent{Sequence: sequence, Kind: step.kind, Task: step.task,
				Attempt: 1, Node: step.node, TaskOID: fmt.Sprintf("event-%d", sequence), OutputOID: "result",
				Succeeded: true, ResultReceiptOID: "receipt"})
		}
		if len(events) > 0 {
			require.NoError(t, frontier.ApplyEventPage(ChoreographyEventPage{
				Cursor: ChoreographyEventCursor{OID: "ledger", Sequence: uint64(len(events))}, Events: events}))
		}
		return selectSpread(t, frontier)
	}
	roster := func(capacityOfA int) []ChoreographyRuntimeNode {
		return []ChoreographyRuntimeNode{{Name: "build-a", Capacity: capacityOfA}, {Name: "build-b", Capacity: 1}}
	}
	claim := func(task, node string) step { return step{ChoreographyClaimAccepted, task, node} }
	end := func(task, node string) step { return step{ChoreographyTerminal, task, node} }
	held := []step{claim("p01:build", "build-a"), claim("p09:build", "build-b"), end("p09:build", "build-b"),
		claim("p10:build", "build-b"), end("p10:build", "build-b")}
	require.Equal(t, "p09:build", choose(roster(1)), "both have room: build-b takes the middle")
	require.Equal(t, "p02:build", choose(roster(1), held...), "build-a is held up: build-b takes the head")
	everyone := choose(nil, held...)
	require.NotEqual(t, "p02:build", everyone)
	require.Equal(t, everyone, choose(roster(2), held...), "build-a has a slot left")
	require.Equal(t, everyone, choose(roster(1), append(slices.Clone(held), end("p01:build", "build-a"))...),
		"build-a's claim ended")
	require.Equal(t, choose(nil, append(slices.Clone(held), step{ChoreographyRetryReady, "p01:build", "build-a"})...),
		choose(roster(1), append(slices.Clone(held), step{ChoreographyRetryReady, "p01:build", "build-a"})...),
		"build-a's claim was retried")
	require.Equal(t, everyone, choose(roster(1)[1:], held...), "a node with no signed capacity counts")
	recent := []step{claim("p09:build", "build-b"), end("p09:build", "build-b"), claim("p01:build", "build-a"),
		claim("p10:build", "build-b"), end("p10:build", "build-b")}
	require.Equal(t, choose(nil, recent...), choose(roster(1), recent...),
		"build-a's claim is as recent as build-b's previous one: it counts")
	require.Equal(t, "p02:build", choose(roster(1), append(slices.Clone(held), claim("p11:build", "build-b"))...),
		"build-b counts itself with its one slot taken, as for a continuation it hands that slot to")
	frontier, err := NewChoreographyFrontier(ChoreographyFrontierOptions{Binding: testReturnBinding(),
		Node: "build-b", Tasks: slices.Clone(specs), Members: roster(1)})
	require.NoError(t, err)
	frontier.noteShareMember(ChoreographyMemberDraining, ChoreographyRuntimeNode{Name: "build-a"})
	require.Equal(t, "p01:build", selectSpread(t, frontier), "a draining node takes no share")
}

// TestFrontierContinuationShareCountsFromTheClaimBeforeTheFinishedTask: a
// node names its continuation at its feed position, where its finished task
// is still claimed. The share counts from the node's claim before that
// task's: build-a, held by a claim older than it, is left out and build-b
// names the head; build-a, claimed after it, counts and build-b names the
// task the share among both gives it.
func TestFrontierContinuationShareCountsFromTheClaimBeforeTheFinishedTask(t *testing.T) {
	specs := []ChoreographyTaskSpec{}
	var policies []ChoreographyPackagePolicy
	for index := 1; index <= 16; index++ {
		spec := shareSpec(fmt.Sprintf("p%02d:build", index), shareExecutors)
		spec.Package = fmt.Sprintf("p%02d", index)
		specs = append(specs, spec)
		policies = append(policies, ChoreographyPackagePolicy{Package: spec.Package, Mode: KindRun,
			OnError: packagePolicyContinueOnError})
	}
	target := func(members []ChoreographyRuntimeNode, claims ...[2]string) string {
		frontier, err := NewChoreographyFrontier(ChoreographyFrontierOptions{Binding: testReturnBinding(),
			Node: "build-b", Tasks: slices.Clone(specs), Members: members})
		require.NoError(t, err)
		outcomes, err := NewChoreographyPackageOutcomeEvaluator(policies)
		require.NoError(t, err)
		require.NoError(t, frontier.AttachOutcomePolicy(outcomes))
		events := []ChoreographyEvent{}
		for _, claim := range claims {
			sequence := uint64(len(events) + 1)
			events = append(events, ChoreographyEvent{Sequence: sequence, Kind: ChoreographyClaimAccepted,
				Task: claim[0], Attempt: 1, Node: claim[1], TaskOID: fmt.Sprintf("claim-%d", sequence)})
		}
		require.NoError(t, frontier.ApplyEventPage(ChoreographyEventPage{
			Cursor: ChoreographyEventCursor{OID: "ledger", Sequence: uint64(len(events))}, Events: events}))
		frontier.graphRootOID, frontier.initialized, frontier.started = "root", true, true
		name, _, found := frontier.ContinuationTarget("p10:build", func(string) bool { return true })
		require.True(t, found)
		return name
	}
	roster := []ChoreographyRuntimeNode{{Name: "build-a", Capacity: 1}, {Name: "build-b", Capacity: 1}}
	held := [][2]string{{"p01:build", "build-a"}, {"p09:build", "build-b"}, {"p10:build", "build-b"}}
	require.Equal(t, "p02:build", target(roster, held...), "build-a is held up by a claim older than p09's")
	recent := [][2]string{{"p09:build", "build-b"}, {"p01:build", "build-a"}, {"p10:build", "build-b"}}
	everyone := target(nil, recent...)
	require.NotEqual(t, "p02:build", everyone)
	require.Equal(t, everyone, target(roster, recent...), "build-a's claim is newer than p09's: it counts")
}

// TestFrontierContinuationShareCountsFromTheFinishedTasksPreviousClaim:
// build-b, of two slots, claimed p11 and p12, build-a then claimed p13, and
// build-b ended p12, claimed and ended p14 and claimed p15. At this one feed
// position, build-b's continuation after p15 counts from its claim of p14,
// later than build-a's, so build-a, holding its one slot, is left out and
// build-b names the head; its continuation after p11 counts from no claim,
// so build-a counts and build-b names its share among both. The node's
// latest previous claim, p14's for both, would not tell them apart.
func TestFrontierContinuationShareCountsFromTheFinishedTasksPreviousClaim(t *testing.T) {
	specs := []ChoreographyTaskSpec{}
	var policies []ChoreographyPackagePolicy
	for index := 1; index <= 16; index++ {
		spec := shareSpec(fmt.Sprintf("p%02d:build", index), shareExecutors)
		spec.Package = fmt.Sprintf("p%02d", index)
		specs = append(specs, spec)
		policies = append(policies, ChoreographyPackagePolicy{Package: spec.Package, Mode: KindRun,
			OnError: packagePolicyContinueOnError})
	}
	steps := []ChoreographyEvent{
		{Kind: ChoreographyClaimAccepted, Task: "p11:build", Node: "build-b"},
		{Kind: ChoreographyClaimAccepted, Task: "p12:build", Node: "build-b"},
		{Kind: ChoreographyClaimAccepted, Task: "p13:build", Node: "build-a"},
		{Kind: ChoreographyTerminal, Task: "p12:build", Node: "build-b"},
		{Kind: ChoreographyClaimAccepted, Task: "p14:build", Node: "build-b"},
		{Kind: ChoreographyTerminal, Task: "p14:build", Node: "build-b"},
		{Kind: ChoreographyClaimAccepted, Task: "p15:build", Node: "build-b"},
	}
	target := func(members []ChoreographyRuntimeNode, finished string) string {
		frontier, err := NewChoreographyFrontier(ChoreographyFrontierOptions{Binding: testReturnBinding(),
			Node: "build-b", Tasks: slices.Clone(specs), Members: members})
		require.NoError(t, err)
		outcomes, err := NewChoreographyPackageOutcomeEvaluator(policies)
		require.NoError(t, err)
		require.NoError(t, frontier.AttachOutcomePolicy(outcomes))
		events := slices.Clone(steps)
		for index := range events {
			events[index].Sequence, events[index].Attempt = uint64(index+1), 1
			events[index].TaskOID = fmt.Sprintf("event-%d", index+1)
			if events[index].Kind == ChoreographyTerminal {
				events[index].OutputOID, events[index].Succeeded, events[index].ResultReceiptOID = "result", true, "receipt"
			}
		}
		require.NoError(t, frontier.ApplyEventPage(ChoreographyEventPage{
			Cursor: ChoreographyEventCursor{OID: "ledger", Sequence: uint64(len(events))}, Events: events}))
		frontier.graphRootOID, frontier.initialized, frontier.started = "root", true, true
		name, _, found := frontier.ContinuationTarget(finished, func(string) bool { return true })
		require.True(t, found)
		return name
	}
	roster := []ChoreographyRuntimeNode{{Name: "build-a", Capacity: 1}, {Name: "build-b", Capacity: 2}}
	require.Equal(t, "p01:build", target(roster, "p15:build"), "after p15: build-a is held up")
	everyone := target(nil, "p11:build")
	require.NotEqual(t, "p01:build", everyone)
	require.Equal(t, everyone, target(roster, "p11:build"), "after p11: build-a counts")
}
