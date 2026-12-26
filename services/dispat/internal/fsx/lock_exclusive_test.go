package fsx

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"
)

// clockWaitBound is how long a test waits for the code under test to reach
// its clock. It is far longer than any of them needs, and far shorter than the
// package timeout, so a regression fails with a message instead of hanging.
const clockWaitBound = 5 * time.Second

// awaitTimers waits until mock holds n timers, and fails the test if the code
// under test has not set them within clockWaitBound.
func awaitTimers(t testing.TB, mock *clock.Mock, n int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), clockWaitBound)
	defer cancel()
	require.NoError(t, mock.AwaitTimers(ctx, n),
		"the code under test did not set %d timers on its clock within %s", n, clockWaitBound)
}

// TestLockExclusiveWithoutAClockRefusesToLock: a nil clock is refused
// before the file is locked.
func TestLockExclusiveWithoutAClockRefusesToLock(t *testing.T) {
	file, err := OpenLockFile(filepath.Join(t.TempDir(), "exclusive.lock"), 0o600)
	require.NoError(t, err)
	defer file.Close()
	require.ErrorIs(t, LockExclusive(context.Background(), nil, file), errLockExclusiveWithoutClock)
	other, err := OpenLockFile(file.Name(), 0o600)
	require.NoError(t, err)
	defer other.Close()
	require.NoError(t, LockExclusive(context.Background(), clock.System{}, other), "the refused call took no lock")
}

// TestLockExclusiveRetriesOnTheSchedulerUntilTheHolderLetsGo: a second holder
// waits one retry interval on the scheduler and takes the lock on the attempt
// after the first holder released it.
func TestLockExclusiveRetriesOnTheSchedulerUntilTheHolderLetsGo(t *testing.T) {
	const pendingSleepCount = 1
	path := filepath.Join(t.TempDir(), "exclusive.lock")
	first, err := OpenLockFile(path, 0o600)
	require.NoError(t, err)
	defer first.Close()
	second, err := OpenLockFile(path, 0o600)
	require.NoError(t, err)
	defer second.Close()
	require.NoError(t, LockExclusive(t.Context(), clock.System{}, first))

	scheduler := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)}})
	acquired := make(chan error, 1)
	go func() { acquired <- LockExclusive(t.Context(), scheduler, second) }()
	awaitTimers(t, scheduler, pendingSleepCount)

	UnlockExclusive(first)
	scheduler.Advance(exclusiveLockRetryInterval - time.Nanosecond)
	require.Equal(t, pendingSleepCount, scheduler.TimerCount(), "the retry came before its interval")
	scheduler.Advance(time.Nanosecond)
	select {
	case err := <-acquired:
		require.NoError(t, err)
	case <-time.After(clockWaitBound):
		t.Fatal("the second holder did not take the released lock")
	}
}

// TestLockExclusiveStopsWaitingWhenTheContextEnds: a wait for a held lock
// answers the context's error once the context ends.
func TestLockExclusiveStopsWaitingWhenTheContextEnds(t *testing.T) {
	const pendingSleepCount = 1
	path := filepath.Join(t.TempDir(), "exclusive.lock")
	first, err := OpenLockFile(path, 0o600)
	require.NoError(t, err)
	defer first.Close()
	second, err := OpenLockFile(path, 0o600)
	require.NoError(t, err)
	defer second.Close()
	require.NoError(t, LockExclusive(t.Context(), clock.System{}, first))

	scheduler := clock.NewMock(clock.MockOptions{})
	ctx, cancel := context.WithCancel(t.Context())
	acquired := make(chan error, 1)
	go func() { acquired <- LockExclusive(ctx, scheduler, second) }()
	awaitTimers(t, scheduler, pendingSleepCount)
	cancel()
	select {
	case err := <-acquired:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(clockWaitBound):
		t.Fatal("the wait outlived its context")
	}
}
