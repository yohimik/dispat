// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"fmt"
	"slices"
)

// Selection of a claim held ahead (SPEC §28.3). A node whose slots are all
// held by running commands may claim one task more, which starts when its
// predecessor, one of those commands, ends. Which task it names decides
// whether the schedule can get worse, and the first node does not check it:
// the node takes the share as a continuation of the predecessor would, and
// claims ahead only where that leaves every other node its own entry. It
// claims nothing ahead where the predecessor's settlement readies a task
// that waits only for it, which the node's continuation then takes, so a
// chain stays on its node; nothing where the pool holds fewer entries than
// the nodes the share is taken among; and otherwise it names the entry the
// share gives the last of those nodes, so that a node that finishes before
// the predecessor still finds its own. A peer left out because of an older
// claim can still finish first, so leave a sole shared ready task available.
const (
	frontierAheadNoTask           = false
	frontierAheadFound            = true
	frontierAheadLastTaker        = 1
	frontierAheadSingleEntryCount = 1
	frontierAheadNoOlderPeer      = false
)

// SelectAhead selects the task this node may claim ahead of its running
// predecessor, and takes it from the queue as SelectReady does, or answers
// none. The task is no heavier than maxWeight, the predecessor's weight.
func (f *ChoreographyFrontier) SelectAhead(predecessor string, maxWeight int) (ChoreographyReadyTask, bool, error) {
	pick, found := f.aheadEntry(predecessor, maxWeight)
	if !found {
		return ChoreographyReadyTask{}, frontierAheadNoTask, nil
	}
	f.ready[f.head], f.ready[pick] = f.ready[pick], f.ready[f.head]
	f.isHeadPinned = true
	name := f.ready[f.head]
	selected, found, err := f.SelectReady()
	if err != nil || !found {
		return ChoreographyReadyTask{}, frontierAheadNoTask, err
	}
	if selected.Spec.Task != name {
		// The pick was parked as blocked and SelectReady went on to another
		// task, which the rule did not choose.
		return ChoreographyReadyTask{}, frontierAheadNoTask, f.ReturnUnproposed(selected.Spec.Task)
	}
	return selected, frontierAheadFound, nil
}

// ReturnAhead undoes SelectAhead where no proposal was sent. The task is
// not counted as put back: the node did not pass it over, so its order in
// the share stays the one the first node reads.
func (f *ChoreographyFrontier) ReturnAhead(taskID string) error {
	task := f.tasks[taskID]
	if task == nil || task.state != frontierPending {
		return fmt.Errorf(frontierUnproposedStateError)
	}
	task.state = frontierReady
	f.ready = append(f.ready, taskID)
	return nil
}

// aheadEntry is the queue position of the task the node may claim ahead of
// predecessor, a running task of this node: the feed shows its claim, or the
// node proposed it and the caller holds its verified grant.
func (f *ChoreographyFrontier) aheadEntry(predecessor string, maxWeight int) (int, bool) {
	task := f.tasks[predecessor]
	if task == nil || !f.isHeldHere(task) || task.state == frontierTerminal || f.failed || f.stopped ||
		f.sealed || f.draining || f.graphRootOID == frontierNoGraphRootOID || !f.initialized || !f.started {
		return frontierShareNoEntry, frontierAheadNoTask
	}
	for _, name := range f.claimableReadied(task) {
		if f.isEligible(f.tasks[name].spec) {
			return frontierShareNoEntry, frontierAheadNoTask
		}
	}
	// All positions for a task sort together, so compacting keeps its first
	// ordered position without letting a duplicate count as another task.
	pool := slices.CompactFunc(f.sharePool(), func(left, right int) bool {
		return f.ready[left] == f.ready[right]
	})
	if len(pool) == frontierSpreadNoShare {
		return frontierShareNoEntry, frontierAheadNoTask
	}
	candidates := make([]frontierShareCandidate, frontierSpreadNoShare, len(pool))
	for _, position := range pool {
		candidates = append(candidates, f.shareCandidate(position))
	}
	head := candidates[frontierShareHeadIndex]
	var entries []int
	for index, candidate := range candidates {
		if slices.Equal(candidate.eligibleNodes, head.eligibleNodes) {
			entries = append(entries, index)
		}
	}
	since := task.sharePreviousClaim
	if task.state == frontierPending {
		// The feed does not show the predecessor's claim yet: the node's
		// latest claim it shows is the one before it.
		since = f.shareLastClaim[f.node]
	}
	takers := chooseFrontierShareTakers(head, f.node, f.shareTakerSince(since))
	if len(entries) < len(takers) {
		return frontierShareNoEntry, frontierAheadNoTask
	}
	entry := entries[(len(takers)-frontierAheadLastTaker)*len(entries)/len(takers)]
	if candidates[entry].weight > maxWeight {
		return frontierShareNoEntry, frontierAheadNoTask
	}
	if len(pool) == frontierAheadSingleEntryCount && f.isLastReadyForOlderPeer(head, since) {
		return frontierShareNoEntry, frontierAheadNoTask
	}
	return pool[entry], frontierAheadFound
}

// isLastReadyForOlderPeer checks whether a sole ready task can fit a peer
// excluded from the share by older charges. Check the unfiltered queue too,
// since prepared work can hide other ready tasks from the share.
func (f *ChoreographyFrontier) isLastReadyForOlderPeer(candidate frontierShareCandidate, since uint64) bool {
	queue := f.ready[f.head:]
	if len(queue)+len(f.deferred) > frontierSpreadProbeLimit {
		return frontierAheadNoOlderPeer
	}
	hasOtherReady := func(name string) bool {
		task := f.tasks[name]
		return name != candidate.task && task != nil && task.state == frontierReady &&
			task.remaining == frontierNoPredecessors
	}
	if slices.ContainsFunc(queue, hasOtherReady) || slices.ContainsFunc(f.deferred, hasOtherReady) {
		return frontierAheadNoOlderPeer
	}
	return slices.ContainsFunc(candidate.eligibleNodes, func(node string) bool {
		member, known := f.shareMembers[node]
		return node != f.node && known && !member.isDraining && member.capacity >= candidate.weight &&
			f.shareClaimedWeight[node]+candidate.weight > member.capacity && f.shareLastClaim[node] <= since
	})
}

// isHeldHere is whether the predecessor is this node's: the feed shows its
// claim held by this node, or, before the feed shows it, the node proposed
// it and the caller holds its verified grant.
func (f *ChoreographyFrontier) isHeldHere(task *choreographyFrontierTask) bool {
	if task.state == frontierPending {
		return true
	}
	return f.claimOwner(task) == f.node
}

// claimOwner is the node whose admitted claim the task's feed shows held:
// its current pickup's node while that pickup is charged, as every claim of
// a run that signs pickups has one, and otherwise its claim's node.
func (f *ChoreographyFrontier) claimOwner(task *choreographyFrontierTask) string {
	if pickup := task.pickups[task.currentPickupID]; task.currentPickupID != frontierNoProposalID && pickup != nil {
		if !pickup.isCharged || pickup.settled {
			return frontierNoNode
		}
		return pickup.node
	}
	return task.claimNode
}
