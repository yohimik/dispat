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
	"hash/fnv"
	"slices"
	"strings"
)

const (
	// frontierSpreadProbeLimit bounds how many queue entries one selection
	// looks at to place its share, so a selection never walks a long queue.
	frontierSpreadProbeLimit = 64
	// frontierSpreadHashShares is how many shares a node outside the signed
	// initial membership, a late joiner, picks its share among from a hash of
	// its name.
	frontierSpreadHashShares = 1024
	frontierSpreadNoShare    = 0
	frontierSpreadSingleNode = 1
	frontierShareHeadIndex   = 0
	frontierShareNoEntry     = -1
	frontierShareEqualOrder  = 0
)

// FrontierSelectionSpread is a node's place in the signed membership. The
// pick no longer reads it: a share taken among the whole membership counted
// the first node, which often runs no executor task, so the executors started
// past the head of the queue, the longest chain, and took it last. The share
// is taken among the task's eligible executors instead (chooseFrontierShare).
type FrontierSelectionSpread struct {
	Rank, Count int
}

// NewFrontierSelectionSpread is the share of the node at index rank of a
// signed membership of count nodes.
func NewFrontierSelectionSpread(rank, count int) FrontierSelectionSpread {
	if rank < frontierSpreadNoShare || count <= frontierSpreadSingleNode || rank >= count {
		return FrontierSelectionSpread{}
	}
	return FrontierSelectionSpread{Rank: rank, Count: count}
}

// NewFrontierSelectionSpreadForName is the share of a node that is not in
// the signed initial membership, derived from its name.
func NewFrontierSelectionSpreadForName(node string) FrontierSelectionSpread {
	hash := fnv.New64a()
	_, _ = hash.Write([]byte(node))
	return NewFrontierSelectionSpread(int(hash.Sum64()%frontierSpreadHashShares), frontierSpreadHashShares)
}

// SpreadSelection records this node's place in the signed membership.
func (f *ChoreographyFrontier) SpreadSelection(spread FrontierSelectionSpread) {
	f.spread = spread
}

// frontierShareCandidate is one task of a node's pool as the share reads it:
// the tasks on the longest path from it to the graph's end, itself included,
// how often the node put it back untried (zero when another node's share is
// computed, which no other node can know), and the signed, sorted names of
// the executors it may run on.
type frontierShareCandidate struct {
	task          string
	pathLength    int
	putBackCount  int
	eligibleNodes []string
}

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
// among; among the entries eligible on exactly those executors the node takes
// the one at rank*entries/executors, its rank being its place in the sorted
// list, so the first executor takes the longest chain. A node missing from
// the list, one that joined after the graph was signed, counts at the place
// its name takes in a list one longer.
//
// Durations are not used: no node can read a durable, signed time per task.
// Two listed nodes holding the same pool are never sent to the same entry
// while it has at least as many entries as executors, because each rank moves
// the index on by entries/executors >= 1; with fewer entries every entry
// still has a node. A node missing from the list then meets at most one
// listed node, because their entries are distinct. A node's slots do not
// enter: each of its selections takes its share of the pool as it stands.
func chooseFrontierShare(pool []frontierShareCandidate, node string) int {
	if len(pool) == frontierSpreadNoShare {
		return frontierShareNoEntry
	}
	executors := pool[frontierShareHeadIndex].eligibleNodes
	entries := make([]int, frontierSpreadNoShare, len(pool))
	for index, candidate := range pool {
		if slices.Equal(candidate.eligibleNodes, executors) {
			entries = append(entries, index)
		}
	}
	rank, isListed := slices.BinarySearch(executors, node)
	count := len(executors)
	if !isListed {
		count++
	}
	return entries[rank*len(entries)/count]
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
	window := min(len(f.ready)-f.head, frontierSpreadProbeLimit)
	if window <= frontierSpreadSingleNode {
		return
	}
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
	if len(pool) == frontierSpreadNoShare {
		return
	}
	slices.SortFunc(pool, func(left, right int) int {
		return compareFrontierShareCandidates(f.shareCandidate(left), f.shareCandidate(right))
	})
	candidates := make([]frontierShareCandidate, frontierSpreadNoShare, len(pool))
	for _, position := range pool {
		candidates = append(candidates, f.shareCandidate(position))
	}
	pick := pool[chooseFrontierShare(candidates, f.node)]
	f.ready[f.head], f.ready[pick] = f.ready[pick], f.ready[f.head]
}

// shareCandidate is the queue entry at position as the share reads it.
func (f *ChoreographyFrontier) shareCandidate(position int) frontierShareCandidate {
	task := f.tasks[f.ready[position]]
	return frontierShareCandidate{task: task.spec.Task, pathLength: task.pathLength,
		putBackCount: task.putBackCount, eligibleNodes: task.spec.EligibleNodes}
}
