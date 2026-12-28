// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// aheadFrontier is build-a's started compiled frontier over specs after
// the events, each a claim, terminal or nothing else, given as kind, task
// and node; both executors have one slot.
func aheadFrontier(t *testing.T, specs []ChoreographyTaskSpec, steps ...[3]string) *ChoreographyFrontier {
	t.Helper()
	frontier, err := NewChoreographyFrontier(ChoreographyFrontierOptions{Binding: testReturnBinding(),
		Node: "build-a", Tasks: slices.Clone(specs),
		Members: []ChoreographyRuntimeNode{{Name: "build-a", Capacity: 1}, {Name: "build-b", Capacity: 1}}})
	require.NoError(t, err)
	events := []ChoreographyEvent{}
	for index, step := range steps {
		sequence := uint64(index + 1)
		event := ChoreographyEvent{Sequence: sequence, Kind: ChoreographyEventKind(step[0]), Task: step[1],
			Attempt: 1, Node: step[2], TaskOID: fmt.Sprintf("event-%d", sequence)}
		if event.Kind == ChoreographyClaimAccepted && step[2] == aheadPickupNode {
			// A claim of a run that signs pickups, as every compiled claim is:
			// the node holds it by its pickup.
			event.PickupID = fmt.Sprintf("pickup-%d", sequence)
		}
		if event.Kind == ChoreographyTerminal {
			event.OutputOID, event.Succeeded, event.ResultReceiptOID = "result", true, "receipt"
		}
		events = append(events, event)
	}
	if len(events) > 0 {
		require.NoError(t, frontier.ApplyEventPage(ChoreographyEventPage{
			Cursor: ChoreographyEventCursor{OID: "ledger", Sequence: uint64(len(events))}, Events: events}))
	}
	frontier.graphRootOID, frontier.initialized, frontier.started = "root", true, true
	return frontier
}

// aheadPickupNode's claims carry a pickup.
const aheadPickupNode = "build-a"

func aheadClaim(task, node string) [3]string {
	return [3]string{string(ChoreographyClaimAccepted), task, node}
}

func aheadEnd(task, node string) [3]string {
	return [3]string{string(ChoreographyTerminal), task, node}
}

func independentAheadSpecs(count int) []ChoreographyTaskSpec {
	specs := []ChoreographyTaskSpec{}
	for index := 1; index <= count; index++ {
		specs = append(specs, shareSpec(fmt.Sprintf("p%02d:build", index), shareExecutors))
	}
	return specs
}

func selectAhead(t *testing.T, frontier *ChoreographyFrontier, predecessor string, maxWeight int) string {
	t.Helper()
	selected, found, err := frontier.SelectAhead(predecessor, maxWeight)
	require.NoError(t, err)
	if !found {
		return ""
	}
	return selected.Spec.Task
}

// TestFrontierSelectsAheadTheEntryTheShareGivesTheLastTaker: build-a, the
// first of two executors that count, would take the head as its own share;
// a claim held ahead names the entry the share gives the last of them, so
// that build-b, which finishes before build-a's running task, still finds
// its own. The selection takes the task from the queue as SelectReady does.
func TestFrontierSelectsAheadTheEntryTheShareGivesTheLastTaker(t *testing.T) {
	specs := independentAheadSpecs(16)
	frontier := aheadFrontier(t, specs, aheadClaim("p01:build", "build-a"), aheadClaim("p09:build", "build-b"))
	require.Equal(t, "p10:build", selectAhead(t, frontier, "p01:build", 1),
		"entry 7 of p02..p08, p10..p16 among build-a and build-b")
	require.Equal(t, frontierPending, frontier.tasks["p10:build"].state)
	require.NoError(t, frontier.ReturnUnproposed("p10:build"))
	own := aheadFrontier(t, specs, aheadClaim("p01:build", "build-a"), aheadClaim("p09:build", "build-b"))
	require.Equal(t, "p02:build", selectSpread(t, own), "build-a's own share is the head")
}

// TestFrontierClaimsAheadAmongTheNodesNotHeldUp: build-b, held up by a
// claim older than build-a's claim before its running task, is left out as
// for a continuation, and build-a alone takes the head.
func TestFrontierClaimsAheadAmongTheNodesNotHeldUp(t *testing.T) {
	frontier := aheadFrontier(t, independentAheadSpecs(16), aheadClaim("p09:build", "build-b"),
		aheadClaim("p05:build", "build-a"), aheadEnd("p05:build", "build-a"), aheadClaim("p01:build", "build-a"))
	assert.Equal(t, "p02:build", selectAhead(t, frontier, "p01:build", 1))
}

// TestFrontierClaimsNothingAheadWhereTheRuleKeepsTheTask: no claim ahead
// where the pool holds fewer entries than its takers, where the running
// task's settlement readies a task that waits only for it, where the entry
// is heavier than the running task, or where the running task is another
// node's or one this node never proposed.
func TestFrontierClaimsNothingAheadWhereTheRuleKeepsTheTask(t *testing.T) {
	small := aheadFrontier(t, independentAheadSpecs(3), aheadClaim("p01:build", "build-a"),
		aheadClaim("p02:build", "build-b"))
	assert.Empty(t, selectAhead(t, small, "p01:build", 1), "one entry for two takers")

	chained := independentAheadSpecs(5)
	chained[1] = shareSpec("p02:build", shareExecutors, "p01:build")
	readied := aheadFrontier(t, chained, aheadClaim("p01:build", "build-a"), aheadClaim("p03:build", "build-b"))
	assert.Empty(t, selectAhead(t, readied, "p01:build", 1), "p02 waits only for p01: the continuation takes it")

	heavy := independentAheadSpecs(16)
	for index := range heavy {
		heavy[index].Weight = 2
	}
	heavy[0].Weight = 1
	weighed := aheadFrontier(t, heavy, aheadClaim("p01:build", "build-a"), aheadClaim("p09:build", "build-b"))
	assert.Empty(t, selectAhead(t, weighed, "p01:build", 1), "the entry outweighs the running task")

	foreign := aheadFrontier(t, independentAheadSpecs(16), aheadClaim("p01:build", "build-b"))
	assert.Empty(t, selectAhead(t, foreign, "p01:build", 1), "another node's task")
	unclaimed := aheadFrontier(t, independentAheadSpecs(16))
	assert.Empty(t, selectAhead(t, unclaimed, "p01:build", 1), "a task neither proposed nor shown claimed")
}

// TestFrontierClaimsAheadOfATaskTheFeedDoesNotShowClaimedYet: the node's
// running task, granted before the feed shows its claim, is still the one
// the node proposed, and the share counts its takers from the node's latest
// claim the feed shows.
func TestFrontierClaimsAheadOfATaskTheFeedDoesNotShowClaimedYet(t *testing.T) {
	frontier := aheadFrontier(t, independentAheadSpecs(16), aheadClaim("p09:build", "build-b"))
	running := selectSpread(t, frontier)
	require.Equal(t, frontierPending, frontier.tasks[running].state)
	selected := selectAhead(t, frontier, running, 1)
	assert.NotEmpty(t, selected)
	assert.NotEqual(t, running, selected)
}
