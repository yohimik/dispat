//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// fullNode fills the fixture node's two slots: one with the finished
// task's lease and in-process slot, one with another task's.
func (fixture *continuationFixture) fullNode(t *testing.T, isEnded, isPrepared bool) *claimedTask {
	t.Helper()
	binding := fixture.run.binding
	finished := fixture.finished(continuationTestLibrary)
	for _, task := range []string{continuationTestLibrary, "other:build"} {
		lease, ok, err := fixture.worker.NodeSlots.TryReserve(t.Context(),
			handoverTestIntentFor(binding, fixture.worker.Node, task, 1))
		require.NoError(t, err)
		require.True(t, ok)
		fixture.worker.slots <- struct{}{}
		if task == continuationTestLibrary {
			finished.slotLease = lease
		}
	}
	if isEnded {
		finished.markProcessGroupEnded()
	}
	if isPrepared {
		finished.markResultPrepared()
	}
	return finished
}

func (fixture *continuationFixture) requireUsed(t *testing.T, used, leases int) {
	t.Helper()
	held, err := fixture.worker.NodeSlots.Held(t.Context())
	require.NoError(t, err)
	require.Len(t, held, leases)
	summary, err := fixture.worker.NodeSlots.readSummary()
	require.NoError(t, err)
	require.Equal(t, used, summary.Used)
}

// TestContinuationTakesOverTheFinishedTasksLeaseOnAFullNode: with every
// slot busy, the continuation's intent takes over the finished task's lease
// weight and its in-process slot; used capacity stays at the node's two.
func TestContinuationTakesOverTheFinishedTasksLeaseOnAFullNode(t *testing.T) {
	fixture := newContinuationFixture(t)
	finished := fixture.fullNode(t, true, true)
	offer, err := fixture.worker.offerContinuation(t.Context(), finished)
	require.NoError(t, err)
	require.NotNil(t, offer)
	require.Equal(t, continuationTestApp, offer.proposal.Task)
	require.True(t, finished.hasHandedOverSlot())
	require.True(t, fixture.run.pending[continuationTestApp].isHandedOver)
	fixture.requireUsed(t, 2, 3)
	require.Len(t, fixture.worker.slots, 2, "the continuation holds the finished task's in-process slot")
	fixture.worker.releaseTaskSlot(finished)
	require.Len(t, fixture.worker.slots, 2, "the finished task's goroutine leaves the slot to its continuation")
	require.NoError(t, fixture.worker.settleClaimedNodeSlot(t.Context(), finished, continuationTestSettleOID))
	fixture.requireUsed(t, 2, 2)
}

// TestContinuationTakesNoLeaseOfATaskStillRunningOrUnprepared: a finished
// task whose process group is not known ended, or whose Result is not
// prepared, hands nothing over; with every slot busy no continuation goes.
func TestContinuationTakesNoLeaseOfATaskStillRunningOrUnprepared(t *testing.T) {
	for _, c := range []struct{ isEnded, isPrepared bool }{{false, true}, {true, false}} {
		fixture := newContinuationFixture(t)
		finished := fixture.fullNode(t, c.isEnded, c.isPrepared)
		offer, err := fixture.worker.offerContinuation(t.Context(), finished)
		require.NoError(t, err)
		require.Nil(t, offer, "%+v", c)
		require.False(t, finished.hasHandedOverSlot())
		fixture.requireUsed(t, 2, 2)
		require.Equal(t, frontierReady, fixture.run.frontier.tasks[continuationTestApp].state)
		fixture.worker.releaseTaskSlot(finished)
		require.Len(t, fixture.worker.slots, 1, "the finished task gives its own slot back")
	}
}

// TestContinuationTakesNoLeaseTheTaskAlreadySettledOrGave: a settled lease
// or one already handed over is not handed over again.
func TestContinuationTakesNoLeaseTheTaskAlreadySettledOrGave(t *testing.T) {
	fixture := newContinuationFixture(t)
	finished := fixture.fullNode(t, true, true)
	require.True(t, finished.handOverSlot())
	require.False(t, finished.handOverSlot(), "a slot is handed over once")
	finished.takeBackSlot()
	finished.slotSettled = true
	require.False(t, finished.handOverSlot(), "a settled lease is not handed over")
}

// TestRefusedHandedOverContinuationLeavesTheFinishedLeaseHeld: a refusal
// releases the continuation's intent and frees nothing the finished task's
// lease holds; the in-process slot is given back, the node stays full.
func TestRefusedHandedOverContinuationLeavesTheFinishedLeaseHeld(t *testing.T) {
	fixture := newContinuationFixture(t)
	finished := fixture.fullNode(t, true, true)
	goroutines := runtime.NumGoroutine()
	offer, err := fixture.worker.offerContinuation(t.Context(), finished)
	require.NoError(t, err)
	require.NotNil(t, offer)
	fixture.refuseWith(t, ChoreographyRefusalBusy)
	require.NoError(t, fixture.send(t, offer))
	_, err = fixture.worker.settleContinuationClaim(t.Context(), fixture.run, fixture.run.pending[continuationTestApp])
	require.NoError(t, err)
	require.Nil(t, fixture.run.pending[continuationTestApp])
	fixture.requireUsed(t, 2, 2)
	require.Len(t, fixture.worker.slots, 1, "the continuation gave the in-process slot back")
	_, ok, err := fixture.worker.NodeSlots.TryReserve(t.Context(),
		handoverTestIntentFor(fixture.run.binding, fixture.worker.Node, "cli:build", 1))
	require.NoError(t, err)
	require.False(t, ok, "the finished task's lease holds its weight until finality")
	require.NoError(t, fixture.worker.settleClaimedNodeSlot(t.Context(), finished, continuationTestSettleOID))
	fixture.requireUsed(t, 1, 1)
	deadline := time.Now().Add(handoverTestSettleWait)
	for runtime.NumGoroutine() > goroutines && time.Now().Before(deadline) {
		time.Sleep(handoverTestSettlePoll)
	}
	require.LessOrEqual(t, runtime.NumGoroutine(), goroutines, "the hand-over leaves no goroutine behind")
}

const (
	handoverTestSettleWait = 2 * time.Second
	handoverTestSettlePoll = 10 * time.Millisecond
)

// TestContinuationGivesTheSlotBackWhenTheJournalHandsNothingOver: where
// the journal no longer holds the finished task's lease, it hands nothing
// over, and the finished task keeps its in-process slot to give back.
func TestContinuationGivesTheSlotBackWhenTheJournalHandsNothingOver(t *testing.T) {
	fixture := newContinuationFixture(t)
	finished := fixture.fullNode(t, true, true)
	require.NoError(t, fixture.worker.NodeSlots.ReleaseSettled(t.Context(), finished.slotLease.ID,
		continuationTestSettleOID))
	other, ok, err := fixture.worker.NodeSlots.TryReserve(t.Context(),
		handoverTestIntentFor(fixture.run.binding, fixture.worker.Node, "cli:build", 1))
	require.NoError(t, err)
	require.True(t, ok)
	offer, err := fixture.worker.offerContinuation(t.Context(), finished)
	require.NoError(t, err)
	require.Nil(t, offer)
	require.False(t, finished.hasHandedOverSlot())
	fixture.worker.releaseTaskSlot(finished)
	require.Len(t, fixture.worker.slots, 1)
	require.NoError(t, fixture.worker.NodeSlots.ReleaseSettled(t.Context(), other.ID, continuationTestSettleOID))
}
