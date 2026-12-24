//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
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

// oneSlotNode reopens the continuation fixture's node with one slot, held by
// the finished task, whose command has ended and whose Result is prepared.
func (fixture *continuationFixture) oneSlotNode(t *testing.T) *claimedTask {
	t.Helper()
	root := t.TempDir()
	require.NoError(t, os.Chmod(root, resultPackTestDirectoryMode))
	authority, err := OpenNodeSlotAuthority(t.Context(), root, fixture.worker.Node, 1)
	require.NoError(t, err)
	fixture.worker.NodeSlots, fixture.worker.Report.AuthorityID = authority, authority.AuthorityID()
	fixture.worker.Report.Capacity = 1
	fixture.worker.slots = make(chan struct{}, 1)
	finished := fixture.finished(continuationTestLibrary)
	lease, ok, err := authority.TryReserve(t.Context(),
		handoverTestIntentFor(fixture.run.binding, fixture.worker.Node, continuationTestLibrary, 1))
	require.NoError(t, err)
	require.True(t, ok)
	finished.slotLease = lease
	fixture.worker.slots <- struct{}{}
	finished.markProcessGroupEnded()
	finished.markResultPrepared()
	return finished
}

// On a one-slot node a continuation that took over the finished task's slot
// and whose Result was never sent is released at the next poll, without
// asking the first node: its pending entry, its lease intent and the
// in-process slot go, and the target is ready to propose again. The one
// slot itself is not back at once: the finished task's own lease is held
// until its finality, which this test settles by hand, and only then can
// the node reserve the target, or the finished task's retry, on it.
func TestAnUnsentContinuationIsReleasedButTheSlotWaitsForTheFinishedLease(t *testing.T) {
	fixture := newContinuationFixture(t)
	finished := fixture.oneSlotNode(t)
	offer, err := fixture.worker.offerContinuation(t.Context(), finished)
	require.NoError(t, err)
	require.NotNil(t, offer)
	require.True(t, finished.hasHandedOverSlot())
	ahead := &workerContinuationAhead{reply: make(chan *workerContinuationOffer, 1)}
	ahead.reply <- offer
	ahead.abandon(fixture.worker, finished)
	fixture.worker.releaseTaskSlot(finished)
	lookups := 0
	fixture.client.lookup = func(ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error) {
		lookups++
		return ChoreographyReceipt{}, false, nil
	}
	settled, err := fixture.worker.settleContinuationClaim(t.Context(), fixture.run, fixture.run.pending[continuationTestApp])
	require.NoError(t, err)
	require.Equal(t, compiledClaimSettled, settled)
	require.Zero(t, lookups, "nothing was proposed, so nothing is asked")
	require.Nil(t, fixture.run.pending[continuationTestApp])
	require.Empty(t, fixture.worker.slots, "the in-process slot is free")
	require.Equal(t, frontierReady, fixture.run.frontier.tasks[continuationTestApp].state)
	held, err := fixture.worker.NodeSlots.Held(t.Context())
	require.NoError(t, err)
	require.Equal(t, []NodeSlotLease{finished.slotLease}, held, "the finished task's lease alone, until its finality")
	require.NoError(t, fixture.worker.settleClaimedNodeSlot(t.Context(), finished, continuationTestSettleOID))
	for _, task := range []string{continuationTestApp, continuationTestLibrary} {
		lease, ok, err := fixture.worker.NodeSlots.TryReserve(t.Context(),
			handoverTestIntentFor(fixture.run.binding, fixture.worker.Node, task, 1))
		require.NoError(t, err)
		require.True(t, ok, "the one slot takes %s", task)
		require.NoError(t, fixture.worker.NodeSlots.ReleaseSettled(t.Context(), lease.ID, continuationTestSettleOID))
	}
}

// A continuation not sent whose release fails is settled again at each poll
// until its release succeeds, and its answer is logged once.
func TestAnUnsentContinuationLogsItsAnswerOnceWhileItsReleaseIsRetried(t *testing.T) {
	fixture := newContinuationFixture(t)
	var log bytes.Buffer
	fixture.worker.Log = zerolog.New(&log).Level(zerolog.DebugLevel)
	finished := fixture.oneSlotNode(t)
	offer, err := fixture.worker.offerContinuation(t.Context(), finished)
	require.NoError(t, err)
	require.NotNil(t, offer)
	ahead := &workerContinuationAhead{reply: make(chan *workerContinuationOffer, 1)}
	ahead.reply <- offer
	ahead.abandon(fixture.worker, finished)
	fixture.worker.releaseTaskSlot(finished)
	pending := fixture.run.pending[continuationTestApp]
	require.NotNil(t, pending)
	slots := fixture.worker.NodeSlots
	fixture.worker.NodeSlots = nil
	for range 3 {
		settled, err := fixture.worker.settleContinuationClaim(t.Context(), fixture.run, pending)
		require.Error(t, err, "the slot journal cannot be reached")
		require.Equal(t, compiledClaimUnsettled, settled)
	}
	fixture.worker.NodeSlots = slots
	settled, err := fixture.worker.settleContinuationClaim(t.Context(), fixture.run, pending)
	require.NoError(t, err)
	require.Equal(t, compiledClaimSettled, settled)
	require.Equal(t, 1, strings.Count(log.String(), continuationAnsweredMessage), log.String())
	require.Contains(t, log.String(), `"`+continuationOutcomeLogField+`":"`+continuationNotSentOutcome+`"`)
}

// A continuation whose submission ended without an answer stays pending
// while the first node holds no receipt and its Result's settlement is not
// in the feed. Once that settlement is there, the first node's "no receipt"
// alone, an unsigned answer, still releases nothing: the node reads the
// signed ledger, and while it cannot read it the continuation stays pending
// with its slot held.
func TestAContinuationLeftUnansweredIsNotReleasedOnAnUnsignedNotFound(t *testing.T) {
	fixture := newContinuationFixture(t)
	finished := fixture.oneSlotNode(t)
	offer, err := fixture.worker.offerContinuation(t.Context(), finished)
	require.NoError(t, err)
	require.NotNil(t, offer)
	offer.outcome <- workerContinuationOutcome{isUnknown: true}
	lookups := 0
	fixture.client.lookup = func(ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error) {
		lookups++
		return ChoreographyReceipt{}, false, nil
	}
	pending := fixture.run.pending[continuationTestApp]
	settled, err := fixture.worker.settleContinuationClaim(t.Context(), fixture.run, pending)
	require.NoError(t, err)
	require.Equal(t, compiledClaimUnsettled, settled, "the Result may still be settled with it")
	require.NotNil(t, fixture.run.pending[continuationTestApp])
	task := fixture.run.frontier.tasks[continuationTestLibrary]
	task.state, task.packageSettled = frontierTerminal, true
	settled, err = fixture.worker.settleContinuationClaim(t.Context(), fixture.run, pending)
	require.Error(t, err, "the fixture's run has no ledger to read")
	require.Equal(t, compiledClaimUnsettled, settled, "a not found that the ledger does not confirm releases nothing")
	require.Equal(t, 2, lookups)
	require.NotNil(t, fixture.run.pending[continuationTestApp])
	require.NotEmpty(t, fixture.worker.slots)
}
