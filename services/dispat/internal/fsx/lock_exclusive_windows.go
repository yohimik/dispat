//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package fsx

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/yohimik/kit/pkg/clock"
	"golang.org/x/sys/windows"
)

const (
	exclusiveLockReserved      = 0
	exclusiveLockByteCount     = 1
	exclusiveLockHighByteCount = 0
	exclusiveLockRetryInterval = 10 * time.Millisecond
)

// LockExclusive waits until ctx ends for the operating-system lock on a file
// opened with OpenLockFile. Windows drops it when the handle is closed or the
// process ends. Each handle is its own holder, so two goroutines of one
// process that open the file separately exclude each other as two processes do.
// The waits between two attempts are measured on scheduler; a nil one is
// refused with errLockExclusiveWithoutClock.
func LockExclusive(ctx context.Context, scheduler clock.Schedulerx, file *os.File) error {
	if scheduler == nil {
		return errLockExclusiveWithoutClock
	}
	for {
		var overlapped windows.Overlapped
		err := windows.LockFileEx(windows.Handle(file.Fd()),
			windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
			exclusiveLockReserved, exclusiveLockByteCount, exclusiveLockHighByteCount, &overlapped)
		if err == nil {
			return nil
		}
		if !errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return err
		}
		if err := scheduler.Sleep(ctx, exclusiveLockRetryInterval); err != nil {
			return err
		}
	}
}

// UnlockExclusive releases LockExclusive's lock before the handle is closed.
func UnlockExclusive(file *os.File) {
	var overlapped windows.Overlapped
	_ = windows.UnlockFileEx(windows.Handle(file.Fd()), exclusiveLockReserved,
		exclusiveLockByteCount, exclusiveLockHighByteCount, &overlapped)
}
