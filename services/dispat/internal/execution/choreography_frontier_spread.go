// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// Spread selection. Every node of a run builds the same ready queue from the
// same signed graph and feed, so nodes that all take its head propose the same
// task at the same moment, and every node but one is refused. A node instead
// starts each selection at its own share of the queue: its position in the
// signed membership over the membership's size. Only this node's private order
// among equally ready tasks changes (SPEC §28.3: "a peer's private ready-task
// selection is neither a task-ref transition nor a capacity lease"); the
// claim is still the exact signed proposal the first node validates.

import (
	"cmp"
	"hash/fnv"
	"slices"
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
)

// FrontierSelectionSpread is a node's share of every ready queue: it starts
// looking at Rank/Count of the way through the queue.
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

// SpreadSelection sets this node's share of the ready queue.
func (f *ChoreographyFrontier) SpreadSelection(spread FrontierSelectionSpread) {
	f.spread = spread
}

// spreadHead moves this node's pick to the head of the queue, where
// SelectReady takes it: among the still-ready tasks of the first
// frontierSpreadProbeLimit entries, the one at this node's share. Tasks the
// first node has already prepared come first, because their first proposal
// can be accepted at once; among them, the tasks with more work waiting
// behind them (a longer path to the graph's end) come first, so a chain the
// run waits for, such as the first of a repository's serialized
// publications, starts before work nothing waits for. A task that was put
// back to be proposed next keeps the head.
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
		if task == nil || task.remaining != frontierNoPredecessors || task.state != frontierReady {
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
	slices.SortStableFunc(pool, func(left, right int) int {
		return cmp.Compare(f.tasks[f.ready[right]].pathLength, f.tasks[f.ready[left]].pathLength)
	})
	pick := pool[frontierSpreadNoShare]
	if f.spread.Count > frontierSpreadSingleNode {
		pick = pool[f.spread.Rank*len(pool)/f.spread.Count]
	}
	f.ready[f.head], f.ready[pick] = f.ready[pick], f.ready[f.head]
}
