// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// Spread selection. Every node of a run builds the same ready queue from the
// same signed graph and feed, so nodes that all take its head propose the same
// task at the same moment, and every node but one is refused. A node instead
// proposes its share of the queue (chooseFrontierShare): the tasks with the
// longest chain below them come first, and the executors a task may run on
// take different places among them. Only this node's private order among
// equally ready tasks changes (SPEC §28.3: "a peer's private ready-task
// selection is neither a task-ref transition nor a capacity lease"); the
// claim is still the exact signed proposal the first node validates.

import (
	"cmp"
	"slices"
	"strings"
)

const (
	// frontierSpreadProbeLimit bounds how many queue entries one selection
	// looks at to place its share, so a selection never walks a long queue.
	frontierSpreadProbeLimit  = 64
	frontierSpreadNoShare     = 0
	frontierSpreadSingleNode  = 1
	frontierShareHeadIndex    = 0
	frontierShareNoEntry      = -1
	frontierShareEqualOrder   = 0
	frontierShareTakerUnknown = true
)

// frontierShareMember is what the share reads of a node of the run from
// signed membership: its admitted capacity and whether it is draining.
type frontierShareMember struct {
	capacity   int
	isDraining bool
}

// frontierShareCandidate is one task of a node's pool as the share reads it:
// the tasks on the longest path from it to the graph's end, itself included,
// how often the node put it back untried (zero when another node's share is
// computed, which no other node can know), its weight, and the signed,
// sorted names of the executors it may run on.
type frontierShareCandidate struct {
	task          string
	pathLength    int
	putBackCount  int
	weight        int
	eligibleNodes []string
}

// frontierShareTaker answers whether another executor counts for the share,
// at the position it is computed at, of a pool whose head has the given
// weight.
type frontierShareTaker func(node string, headWeight int) bool

// compareFrontierShareCandidates orders a pool: the longest chain below a
// task first, then the task this node put back fewer times, then the task
// name, so that every node holding the same tasks orders them the same way
// whatever order its own queue holds them in. A task the node could not
// propose waits behind the equally long tasks it has not tried.
func compareFrontierShareCandidates(left, right frontierShareCandidate) int {
	if order := cmp.Compare(right.pathLength, left.pathLength); order != frontierShareEqualOrder {
		return order
	}
	if order := cmp.Compare(left.putBackCount, right.putBackCount); order != frontierShareEqualOrder {
		return order
	}
	return strings.Compare(left.task, right.task)
}

// chooseFrontierShare is the share: the index of the entry a node proposes
// from a pool ordered by compareFrontierShareCandidates that holds only tasks
// the node may run. The pool's head names the executors the share is taken
// among, less those held up (SPEC §28.3): a draining node, and a node with
// no room for the head that was admitted no claim since the claim the
// choosing node held before the task whose slot it fills. Such a node runs a
// task longer than the choosing node's last one, and the entry its place
// would keep would wait for it while the other nodes take the rest. A node
// that is busy only with a task as recent as the choosing node's own still
// counts, so two nodes that finish tasks of one length in turn keep their
// different places, even where one's feed does not show yet the other's
// latest claim. The node itself always counts: it chooses for a slot it has,
// or for the slot its finishing task hands over. Among the entries eligible
// on exactly the head's executors the node takes the one at
// rank*entries/takers, its rank being its place in the sorted list of the
// executors that count, so the first of them takes the longest chain and a
// node alone takes the head. A node missing from the list, one that joined
// after the graph was signed, counts at the place its name takes in that
// list.
//
// Durations are not used: no node can read a durable, signed time per task.
// Two nodes that choose at the same position and count each other count the
// same executors, so they are never sent to the same entry while it has at
// least as many entries as executors that count, because each rank moves the
// index on by entries/takers >= 1; with fewer entries every entry still has
// a node. A node's slots do not enter otherwise: each of its selections
// takes its share of the pool as it stands.
func chooseFrontierShare(pool []frontierShareCandidate, node string, isTaker frontierShareTaker) int {
	if len(pool) == frontierSpreadNoShare {
		return frontierShareNoEntry
	}
	head := pool[frontierShareHeadIndex]
	entries := make([]int, frontierSpreadNoShare, len(pool))
	for index, candidate := range pool {
		if slices.Equal(candidate.eligibleNodes, head.eligibleNodes) {
			entries = append(entries, index)
		}
	}
	takers := chooseFrontierShareTakers(head, node, isTaker)
	rank, _ := slices.BinarySearch(takers, node)
	return entries[rank*len(entries)/len(takers)]
}

// chooseFrontierShareTakers lists, sorted, the executors the share of a pool
// headed by head is taken among: the node itself and every other executor of
// the head that counts.
func chooseFrontierShareTakers(head frontierShareCandidate, node string, isTaker frontierShareTaker) []string {
	takers := []string{node}
	for _, executor := range head.eligibleNodes {
		if executor != node && isTaker(executor, head.weight) {
			takers = append(takers, executor)
		}
	}
	slices.Sort(takers)
	return takers
}

// spreadHead moves this node's pick to the head of the queue, where
// SelectReady takes it: its share of the still-ready tasks it may run among
// the first frontierSpreadProbeLimit entries. Tasks the first node has already
// prepared come first, because their first proposal can be accepted at once.
// A task that was put back to be proposed next keeps the head.
func (f *ChoreographyFrontier) spreadHead() {
	if f.isHeadPinned {
		f.isHeadPinned = false
		return
	}
	if min(len(f.ready)-f.head, frontierSpreadProbeLimit) <= frontierSpreadSingleNode {
		return
	}
	pool := f.sharePool()
	if len(pool) == frontierSpreadNoShare {
		return
	}
	candidates := make([]frontierShareCandidate, frontierSpreadNoShare, len(pool))
	for _, position := range pool {
		candidates = append(candidates, f.shareCandidate(position))
	}
	pick := pool[chooseFrontierShare(candidates, f.node, f.shareTakerSince(f.sharePreviousClaim[f.node]))]
	f.ready[f.head], f.ready[pick] = f.ready[pick], f.ready[f.head]
}

// sharePool is the queue positions the share is taken over, in its order:
// the still-ready tasks this node may run among the first
// frontierSpreadProbeLimit entries, only the prepared ones where any are.
func (f *ChoreographyFrontier) sharePool() []int {
	window := min(len(f.ready)-f.head, frontierSpreadProbeLimit)
	var ready, prepared []int
	for index := f.head; index < f.head+window; index++ {
		task := f.tasks[f.ready[index]]
		if task == nil || task.remaining != frontierNoPredecessors || task.state != frontierReady ||
			!f.isEligible(task.spec) {
			continue
		}
		ready = append(ready, index)
		if task.preparedInputOID != frontierAbsentPreparedInputOID {
			prepared = append(prepared, index)
		}
	}
	pool := ready
	if len(prepared) > frontierSpreadNoShare {
		pool = prepared
	}
	slices.SortFunc(pool, func(left, right int) int {
		return compareFrontierShareCandidates(f.shareCandidate(left), f.shareCandidate(right))
	})
	return pool
}

// shareCandidate is the queue entry at position as the share reads it.
func (f *ChoreographyFrontier) shareCandidate(position int) frontierShareCandidate {
	task := f.tasks[f.ready[position]]
	return frontierShareCandidate{task: task.spec.Task, pathLength: task.pathLength,
		putBackCount: task.putBackCount, weight: task.spec.Weight, eligibleNodes: task.spec.EligibleNodes}
}

// shareTakerSince is whether the feed shows another node counting for this
// node's share, where since is the feed sequence of the claim this node held
// before the task whose slot it fills: the node is not draining, and the
// claims still charged on its capacity leave the head's weight of its signed
// capacity or one of them came after since. A node the feed shows no
// capacity for counts, as the first node counts it.
func (f *ChoreographyFrontier) shareTakerSince(since uint64) frontierShareTaker {
	return func(node string, headWeight int) bool {
		member, isKnown := f.shareMembers[node]
		if !isKnown {
			return frontierShareTakerUnknown
		}
		return !member.isDraining && (f.shareClaimedWeight[node]+headWeight <= member.capacity ||
			f.shareLastClaim[node] > since)
	}
}
