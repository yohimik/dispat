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

import "hash/fnv"

const (
	// frontierSpreadProbeLimit bounds how far past its share a node looks for
	// a task that is still ready before it falls back to the head of the
	// queue, so a selection never walks a long run of settled entries.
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

// spreadHead moves the first still-ready task at or after this node's share
// of the queue to its head, where SelectReady takes it. A task that was put
// back to be proposed next keeps the head.
func (f *ChoreographyFrontier) spreadHead() {
	if f.isHeadPinned {
		f.isHeadPinned = false
		return
	}
	remaining := len(f.ready) - f.head
	if f.spread.Count <= frontierSpreadSingleNode || remaining <= frontierSpreadSingleNode {
		return
	}
	offset := f.spread.Rank * remaining / f.spread.Count
	for probe := range min(remaining, frontierSpreadProbeLimit) {
		index := f.head + (offset+probe)%remaining
		if index == f.head {
			return
		}
		if task := f.tasks[f.ready[index]]; task != nil && task.remaining == frontierNoPredecessors &&
			task.state == frontierReady {
			f.ready[f.head], f.ready[index] = f.ready[index], f.ready[f.head]
			return
		}
	}
}
