// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"context"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/logger"
)

// ownerLaneBlockedWait is how long a test lets a wait run to show that it is
// blocked; ownerLaneEntryWait is how long one may take to show it got in.
const (
	ownerLaneBlockedWait = 30 * time.Millisecond
	ownerLaneEntryWait   = 2 * time.Second
)

func openTestHolds(names ...string) map[string]*laneHold {
	lanes := NewOwnerLanes()
	holds := make(map[string]*laneHold, len(names))
	for _, name := range names {
		holds[name] = lanes.open(".", name, logger.Nop())
	}
	return holds
}

// isBlocked reports whether acquire is still waiting after the blocked wait.
// A wait that got in is released again by the caller's cleanup.
func isBlocked(t *testing.T, acquire func(context.Context) error) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), ownerLaneBlockedWait)
	defer cancel()
	return acquire(ctx) != nil
}

// enterAsync starts acquire and returns a channel closed once it got in.
func enterAsync(t *testing.T, acquire func(context.Context) error) <-chan struct{} {
	t.Helper()
	entered := make(chan struct{})
	go func() {
		if err := acquire(t.Context()); err == nil {
			close(entered)
		}
	}()
	return entered
}

func requireEntered(t *testing.T, entered <-chan struct{}) {
	t.Helper()
	select {
	case <-entered:
	case <-time.After(ownerLaneEntryWait):
		t.Fatal("the waiter did not enter the lane once it was free")
	}
}

func requireWaiting(t *testing.T, entered <-chan struct{}) {
	t.Helper()
	select {
	case <-entered:
		t.Fatal("the waiter entered the lane while it was held against it")
	case <-time.After(ownerLaneBlockedWait):
	}
}

func TestOwnerLaneExclusiveExcludesEveryOtherHolder(t *testing.T) {
	holds := openTestHolds("a", "b", "c")
	require.NoError(t, holds["a"].exclusive(t.Context()))

	assert.True(t, isBlocked(t, holds["b"].shared), "a shared hold may not enter beside a writer")
	assert.True(t, isBlocked(t, holds["c"].exclusive), "a second writer may not enter beside a writer")

	holds["a"].release()
	require.NoError(t, holds["b"].shared(t.Context()))
	holds["b"].release()
	require.NoError(t, holds["c"].exclusive(t.Context()))
	holds["c"].release()
}

func TestOwnerLaneSharedHoldsOverlapOnlyEachOther(t *testing.T) {
	holds := openTestHolds("a", "b", "writer")
	require.NoError(t, holds["a"].shared(t.Context()))
	require.NoError(t, holds["b"].shared(t.Context()), "two commands of one owner may run at once")
	assert.Equal(t, []string{"b"}, holds["a"].overlappedPackages())
	assert.Equal(t, []string{"a"}, holds["b"].overlappedPackages())

	writer := enterAsync(t, holds["writer"].exclusive)
	requireWaiting(t, writer)
	holds["a"].release()
	requireWaiting(t, writer)
	holds["b"].release()
	requireEntered(t, writer)
	holds["writer"].release()
}

func TestOwnerLaneDowngradeAdmitsNoWriterBetweenCheckAndCommand(t *testing.T) {
	holds := openTestHolds("a", "writer", "reader")
	require.NoError(t, holds["a"].exclusive(t.Context()))
	writer := enterAsync(t, holds["writer"].exclusive)
	requireWaiting(t, writer)

	require.NoError(t, holds["a"].shared(t.Context()), "the downgrade never waits")
	requireWaiting(t, writer)
	assert.Equal(t, laneShared, holds["a"].mode)

	holds["a"].release()
	requireEntered(t, writer)
	holds["writer"].release()
}

func TestOwnerLanePrefersAWaitingWriterOverANewReader(t *testing.T) {
	holds := openTestHolds("a", "record", "late")
	require.NoError(t, holds["a"].shared(t.Context()))
	record := enterAsync(t, holds["record"].exclusive)
	requireWaiting(t, record)

	assert.True(t, isBlocked(t, holds["late"].shared),
		"a command may not start while a record waits for the commands before it")
	holds["a"].release()
	requireEntered(t, record)
	holds["record"].release()
	require.NoError(t, holds["late"].shared(t.Context()))
	holds["late"].release()
}

func TestOwnerLaneCancelledWaitTakesNothingAndLeavesNoGoroutine(t *testing.T) {
	caller, before := captureOwnerLaneStacks(t)
	holds := openTestHolds("a", "cancelled", "reader")
	require.NoError(t, holds["a"].exclusive(t.Context()))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, holds["cancelled"].exclusive(ctx), context.Canceled)
	assert.Equal(t, laneFree, holds["cancelled"].mode)
	require.ErrorIs(t, holds["cancelled"].shared(ctx), context.Canceled)
	assert.Equal(t, laneFree, holds["cancelled"].mode)
	holds["cancelled"].release()

	holds["a"].release()
	require.NoError(t, holds["reader"].shared(t.Context()),
		"a writer that gave up waiting must not keep holding readers back")
	holds["reader"].release()
	// An earlier enterAsync can return between snapshots. An unrelated
	// exit must neither mask a new waiter nor fail this cancellation.
	_, after := captureOwnerLaneStacks(t)
	creator := ownerLaneCreatorPrefix + caller + ownerLaneLineEnd
	for id, stack := range after {
		if _, existed := before[id]; existed {
			continue
		}
		if strings.Contains(stack, creator) || strings.Contains(stack, t.Name()) ||
			strings.Contains(stack, ownerLaneHoldFrame) || strings.Contains(stack, ownerLaneWaitFrame) {
			t.Errorf(ownerLaneSurvivorFormat, stack)
		}
	}
}

const (
	ownerLaneStackBytes      = 64 << 10
	ownerLaneStackSeparator  = "\n\n"
	ownerLaneStateSeparator  = " ["
	ownerLaneCreatorPrefix   = " in "
	ownerLaneLineEnd         = "\n"
	ownerLaneHoldFrame       = "/release.(*laneHold)."
	ownerLaneWaitFrame       = "/release.(*ownerLane)."
	ownerLaneSurvivorFormat  = "goroutine survived owner lane cancellation:\n%s"
	ownerLaneBadHeaderFormat = "missing goroutine identity in stack:\n%s"
)

func captureOwnerLaneStacks(t *testing.T) (string, map[string]string) {
	t.Helper()
	for size := ownerLaneStackBytes; ; size *= 2 {
		buf := make([]byte, size)
		n := runtime.Stack(buf, true)
		if n == len(buf) {
			continue
		}
		dump := string(buf[:n])
		stacks := make(map[string]string)
		for stack := range strings.SplitSeq(dump, ownerLaneStackSeparator) {
			// The runtime puts the stable goroutine ID before its changing state.
			id, _, ok := strings.Cut(stack, ownerLaneStateSeparator)
			require.Truef(t, ok, ownerLaneBadHeaderFormat, stack)
			stacks[id] = stack
		}
		caller, _, _ := strings.Cut(dump, ownerLaneStateSeparator)
		require.Contains(t, stacks[caller], t.Name())
		return caller, stacks
	}
}

func TestOwnerLaneSharedToExclusiveLetsGoFirst(t *testing.T) {
	holds := openTestHolds("a", "b")
	require.NoError(t, holds["a"].shared(t.Context()))
	require.NoError(t, holds["b"].shared(t.Context()))
	bWriter := enterAsync(t, holds["b"].exclusive)
	requireWaiting(t, bWriter)
	// Both readers asking for the lane exclusively must not deadlock.
	aWriter := enterAsync(t, holds["a"].exclusive)
	select {
	case <-aWriter:
		holds["a"].release()
		requireEntered(t, bWriter)
	case <-bWriter:
		holds["b"].release()
		requireEntered(t, aWriter)
	case <-time.After(ownerLaneEntryWait):
		t.Fatal("two readers taking the lane exclusively deadlocked")
	}
}

func TestOwnerLaneNilHoldIsNoLane(t *testing.T) {
	var hold *laneHold
	require.NoError(t, hold.exclusive(t.Context()))
	require.NoError(t, hold.shared(t.Context()))
	hold.release()
	assert.Empty(t, hold.overlappedPackages())
}

// requireWaitingWriters waits until n writers are queued on hold's lane, so
// a test releases the lane only once every waiter it set up has asked.
func requireWaitingWriters(t *testing.T, hold *laneHold, n int) {
	t.Helper()
	deadline := time.Now().Add(ownerLaneEntryWait)
	for {
		hold.lane.mu.Lock()
		queued := len(hold.lane.waiting)
		hold.lane.mu.Unlock()
		if queued == n {
			return
		}
		require.Truef(t, time.Now().Before(deadline), "%d writers queued, want %d", queued, n)
		time.Sleep(time.Millisecond)
	}
}

// TestOwnerLaneLetsAWaitingRecordGoBeforeTheNextPreparation: b's command has
// ended and b waits to write its record while a's command still runs; c
// asked first, to prepare its publication. When a's command ends, b's record
// goes first: a record waiting to be written stops new commands from
// starting, and a preparation is how a new command starts. The freed lane is
// handed over, not raced for, so this holds every time.
func TestOwnerLaneLetsAWaitingRecordGoBeforeTheNextPreparation(t *testing.T) {
	holds := openTestHolds("a", "b", "c")
	require.NoError(t, holds["a"].shared(t.Context()))
	require.NoError(t, holds["b"].shared(t.Context()))
	preparing := enterAsync(t, holds["c"].exclusive)
	requireWaitingWriters(t, holds["c"], 1)
	recording := enterAsync(t, holds["b"].exclusiveForRecord)
	requireWaitingWriters(t, holds["c"], 2)

	holds["a"].release()

	requireEntered(t, recording)
	requireWaiting(t, preparing)
	holds["b"].release()
	requireEntered(t, preparing)
	holds["c"].release()
}

// retakeAsync re-takes h after its command, as retakeAfterCommand does, and
// returns a channel that carries the overlapped packages once it got in.
func retakeAsync(t *testing.T, h *laneHold, isRechecking bool) <-chan []string {
	t.Helper()
	entered := make(chan []string, 1)
	go func() {
		if overlapped, err := h.retakeAfterCommand(t.Context(), isRechecking); err == nil {
			entered <- overlapped
		}
	}()
	return entered
}

// TestOwnerLaneHandsTheLaneToARevalidationBeforeAnyRecord: a's and c's
// commands overlapped, and b, whose command ended first, waits to record. a's
// command ends and a waits to revalidate; then c's command, which failed,
// ends, and c waits to record. Neither record writes before a's revalidation
// has read the checkout: c, the last command to end, does not take the lane
// it freed, and b waited longest but goes after a. Once a has revalidated it
// lets the records go first only if another revalidation waits; none does, so
// a records next.
func TestOwnerLaneHandsTheLaneToARevalidationBeforeAnyRecord(t *testing.T) {
	holds := openTestHolds("a", "b", "c")
	for _, name := range []string{"a", "b", "c"} {
		require.NoError(t, holds[name].shared(t.Context()))
	}
	recordB := enterAsync(t, holds["b"].exclusiveForRecord)
	requireWaitingWriters(t, holds["a"], 1)
	recheckA := retakeAsync(t, holds["a"], true)
	requireWaitingWriters(t, holds["a"], 2)
	recordC := retakeAsync(t, holds["c"], false)

	select {
	case overlapped := <-recheckA:
		assert.Equal(t, []string{"b", "c"}, overlapped)
	case <-recordC:
		t.Fatal("c's record took the lane before a's revalidation")
	case <-recordB:
		t.Fatal("b's record took the lane before a's revalidation")
	case <-time.After(ownerLaneEntryWait):
		t.Fatal("nobody entered the free lane")
	}
	requireWaiting(t, recordB)
	require.NoError(t, holds["a"].yieldToRechecks(t.Context()))
	assert.Equal(t, laneExclusive, holds["a"].mode, "with no other revalidation waiting a keeps the lane")
	holds["a"].release()
	requireEntered(t, recordB)
	holds["b"].release()
	select {
	case <-recordC:
	case <-time.After(ownerLaneEntryWait):
		t.Fatal("c never recorded")
	}
	holds["c"].release()
}

// TestOwnerLaneLetsEveryRevalidationReadBeforeTheFirstRecord: a's and b's
// commands overlapped and both ended, a's first. a is handed the lane and
// revalidates; it then yields to b's waiting revalidation before it records,
// so b reads the checkout before a writes, and a records once b lets go.
func TestOwnerLaneLetsEveryRevalidationReadBeforeTheFirstRecord(t *testing.T) {
	holds := openTestHolds("a", "b")
	require.NoError(t, holds["a"].shared(t.Context()))
	require.NoError(t, holds["b"].shared(t.Context()))
	recheckA := retakeAsync(t, holds["a"], true)
	requireWaitingWriters(t, holds["a"], 1)
	recheckB := retakeAsync(t, holds["b"], true)
	select {
	case overlapped := <-recheckA:
		assert.Equal(t, []string{"b"}, overlapped)
	case <-time.After(ownerLaneEntryWait):
		t.Fatal("a's revalidation was not handed the free lane")
	}

	recordA := enterAsync(t, holds["a"].yieldToRechecks)

	select {
	case overlapped := <-recheckB:
		assert.Equal(t, []string{"a"}, overlapped)
	case <-time.After(ownerLaneEntryWait):
		t.Fatal("b's revalidation did not read before a's record")
	}
	requireWaiting(t, recordA)
	require.NoError(t, holds["b"].yieldToRechecks(t.Context()))
	holds["b"].release()
	requireEntered(t, recordA)
	holds["a"].release()
}

// TestOwnerLaneStartsNoCommandWhileARevalidationReads: a's command runs. b's
// revalidation is told so, and c, which checked already, does not start its
// command until b's revalidation has ended; b's list therefore stays true
// while b reads.
func TestOwnerLaneStartsNoCommandWhileARevalidationReads(t *testing.T) {
	holds := openTestHolds("a", "b", "c")
	for _, name := range []string{"a", "b", "c"} {
		require.NoError(t, holds[name].shared(t.Context()))
	}
	assert.Empty(t, holds["a"].beginCheck())
	require.NoError(t, holds["a"].startCommand(t.Context()))
	assert.Equal(t, []string{"a"}, holds["c"].beginCheck())

	assert.Equal(t, []string{"a"}, holds["b"].beginCheck())
	started := enterAsync(t, holds["c"].startCommand)
	requireWaiting(t, started)
	require.NoError(t, holds["b"].startCommand(t.Context()))
	requireEntered(t, started)
	holds["a"].release()
	assert.Empty(t, holds["a"].beginCheck(), "a free hold revalidates beside no command")
	exclusive := openTestHolds("d")["d"]
	require.NoError(t, exclusive.exclusive(t.Context()))
	assert.Empty(t, exclusive.beginCheck(), "an exclusive hold revalidates beside no command")
}

// TestOwnerLaneRevalidatesBeforeALaterCommandOrRecord (vector 19e): a's and
// b's commands overlap and a's ends first, when c is ready. c's command does
// not start, and b's record does not run, before a's revalidation, which
// waits for b's command to end; so a's revalidation names b alone, and
// nothing c's command writes in c's folder is ever compared against a.
func TestOwnerLaneRevalidatesBeforeALaterCommandOrRecord(t *testing.T) {
	holds := openTestHolds("a", "b", "c")
	require.NoError(t, holds["a"].shared(t.Context()))
	require.NoError(t, holds["b"].shared(t.Context()))
	recheckA := retakeAsync(t, holds["a"], true)
	requireWaitingWriters(t, holds["a"], 1)
	commandC := enterAsync(t, holds["c"].shared)
	requireWaiting(t, commandC)

	recheckB := retakeAsync(t, holds["b"], true)
	select {
	case overlapped := <-recheckA:
		assert.Equal(t, []string{"b"}, overlapped, "c's command overlapped nothing of a")
	case <-recheckB:
		t.Fatal("b was handed the lane before a, whose revalidation waited first")
	case <-commandC:
		t.Fatal("c's command started before a's revalidation")
	case <-time.After(ownerLaneEntryWait):
		t.Fatal("a's revalidation was not handed the free lane")
	}
	recordA := enterAsync(t, holds["a"].yieldToRechecks)
	select {
	case <-recheckB:
	case <-time.After(ownerLaneEntryWait):
		t.Fatal("b's revalidation did not read before a's record")
	}
	requireWaiting(t, recordA)
	requireWaiting(t, commandC)
	require.NoError(t, holds["b"].yieldToRechecks(t.Context()))
	holds["b"].release()
	requireEntered(t, recordA)
	requireWaiting(t, commandC)
	holds["a"].release()
	requireEntered(t, commandC)
	holds["c"].release()
}

// TestOwnerLaneCountsACommandRunningAtARevalidationAsOverlapping: d's
// command runs when a revalidates, so a's revalidation is told d runs and
// reads d's folder as it was when d's command started. d's command ends
// before a's starts, but d's revalidation cannot run before a's command has
// ended, because a held the lane shared from its revalidation on; and a's
// revalidation after its command names d, so whatever d wrote in its own
// folder is never reported against a.
func TestOwnerLaneCountsACommandRunningAtARevalidationAsOverlapping(t *testing.T) {
	holds := openTestHolds("a", "d")
	require.NoError(t, holds["d"].shared(t.Context()))
	assert.Empty(t, holds["d"].beginCheck())
	require.NoError(t, holds["d"].startCommand(t.Context()))
	require.NoError(t, holds["a"].shared(t.Context()))
	assert.Equal(t, []string{"d"}, holds["a"].beginCheck())

	recheckD := retakeAsync(t, holds["d"], true)
	select {
	case <-recheckD:
		t.Fatal("d's revalidation ran between a's revalidation and a's command")
	case <-time.After(ownerLaneBlockedWait):
	}
	require.NoError(t, holds["a"].startCommand(t.Context()))
	recheckA := retakeAsync(t, holds["a"], true)
	var first []string
	select {
	case first = <-recheckD:
		assert.Equal(t, []string{"a"}, first)
		recordD := enterAsync(t, holds["d"].yieldToRechecks)
		assert.Equal(t, []string{"d"}, <-recheckA, "a's revalidation leaves d's folder out")
		require.NoError(t, holds["a"].yieldToRechecks(t.Context()))
		holds["a"].release()
		requireEntered(t, recordD)
		holds["d"].release()
	case first = <-recheckA:
		assert.Equal(t, []string{"d"}, first, "a's revalidation leaves d's folder out")
		recordA := enterAsync(t, holds["a"].yieldToRechecks)
		assert.Equal(t, []string{"a"}, <-recheckD)
		require.NoError(t, holds["d"].yieldToRechecks(t.Context()))
		holds["d"].release()
		requireEntered(t, recordA)
		holds["a"].release()
	case <-time.After(ownerLaneEntryWait):
		t.Fatal("no revalidation was handed the lane once both commands ended")
	}
}

// TestOwnerLaneLetsAHeldPublicationStartWhileARevalidationWaits: b took its
// shared hold while a's command ran and revalidates after a's command ended,
// while a's revalidation waits for the lane. b already holds the lane, so it
// starts its command: only a new shared hold waits behind a waiting
// revalidation. a's revalidation names b, whose span overlapped a's from b's
// shared hold on, and runs once b's command has ended; no step waits on a
// step that waits on it.
func TestOwnerLaneLetsAHeldPublicationStartWhileARevalidationWaits(t *testing.T) {
	holds := openTestHolds("a", "b", "c")
	require.NoError(t, holds["a"].shared(t.Context()))
	assert.Empty(t, holds["a"].beginCheck())
	require.NoError(t, holds["a"].startCommand(t.Context()))
	require.NoError(t, holds["b"].shared(t.Context()))

	recheckA := retakeAsync(t, holds["a"], true)
	requireWaitingWriters(t, holds["a"], 1)
	assert.Empty(t, holds["b"].beginCheck(), "a's command has ended, so b's check reads a's folder as it is")
	started := enterAsync(t, holds["b"].startCommand)
	requireEntered(t, started)
	assert.True(t, isBlocked(t, holds["c"].shared), "a new shared hold waits behind a's revalidation")

	recheckB := retakeAsync(t, holds["b"], true)
	select {
	case overlapped := <-recheckA:
		assert.Equal(t, []string{"b"}, overlapped)
	case <-time.After(ownerLaneEntryWait):
		t.Fatal("a's revalidation never ran")
	}
	recordA := enterAsync(t, holds["a"].yieldToRechecks)
	assert.Equal(t, []string{"a"}, <-recheckB)
	require.NoError(t, holds["b"].yieldToRechecks(t.Context()))
	holds["b"].release()
	requireEntered(t, recordA)
	holds["a"].release()
	require.NoError(t, holds["c"].shared(t.Context()))
	holds["c"].release()
}
