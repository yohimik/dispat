// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"context"
	"runtime"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
		holds[name] = lanes.open(".", name, zerolog.Nop())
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
	before := runtime.NumGoroutine()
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
	assert.Equal(t, before, runtime.NumGoroutine())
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

// ownerLaneRecordOrderRounds repeats the race below: which of two waiters a
// free lane wakes first is up to the scheduler, so one round proves little.
const ownerLaneRecordOrderRounds = 40

// TestOwnerLaneLetsAWaitingRecordGoBeforeTheNextPreparation: b's command has
// ended and b waits to write its record while a's command still runs; c waits
// to prepare its publication. When a's command ends, b's record goes first,
// every time: a record waiting to be written stops new commands from
// starting, and a preparation is how a new command starts.
func TestOwnerLaneLetsAWaitingRecordGoBeforeTheNextPreparation(t *testing.T) {
	for range ownerLaneRecordOrderRounds {
		holds := openTestHolds("a", "b", "c")
		require.NoError(t, holds["a"].shared(t.Context()))
		require.NoError(t, holds["b"].shared(t.Context()))
		preparing := enterAsync(t, holds["c"].exclusive)
		requireWaiting(t, preparing)
		recording := enterAsync(t, holds["b"].exclusiveForRecord)
		requireWaiting(t, recording)

		holds["a"].release()
		select {
		case <-recording:
			requireWaiting(t, preparing)
			holds["b"].release()
			requireEntered(t, preparing)
			holds["c"].release()
		case <-preparing:
			holds["c"].release()
			requireEntered(t, recording)
			holds["b"].release()
			t.Fatal("a preparation took the lane before the record that was waiting for it")
		case <-time.After(ownerLaneEntryWait):
			t.Fatal("neither waiter entered the free lane")
		}
	}
}
