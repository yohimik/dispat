package fsx

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"

	"github.com/yohimik/dispat/services/dispat/internal/clocktest"
)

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

	scheduler := clock.NewMock(clock.MockOptions{Start: time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)})
	acquired := make(chan error, 1)
	go func() { acquired <- LockExclusive(t.Context(), scheduler, second) }()
	clocktest.AwaitTimers(t, scheduler, pendingSleepCount)

	UnlockExclusive(first)
	scheduler.Advance(exclusiveLockRetryInterval - time.Nanosecond)
	require.Equal(t, pendingSleepCount, scheduler.TimerCount(), "the retry came before its interval")
	scheduler.Advance(time.Nanosecond)
	select {
	case err := <-acquired:
		require.NoError(t, err)
	case <-time.After(clocktest.WaitBound):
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
	clocktest.AwaitTimers(t, scheduler, pendingSleepCount)
	cancel()
	select {
	case err := <-acquired:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(clocktest.WaitBound):
		t.Fatal("the wait outlived its context")
	}
}
