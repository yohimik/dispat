//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package fsx

import (
	"context"
	"errors"
	"os"
	"syscall"
	"time"

	"github.com/yohimik/kit/pkg/clock"
)

const exclusiveLockRetryInterval = 10 * time.Millisecond

// LockExclusive waits until ctx ends for the operating-system lock on a file
// opened with OpenLockFile. The kernel drops it when the file is closed or the
// process ends. Each open file is its own holder, so two goroutines of one
// process that open the file separately exclude each other as two processes do.
// The waits between two attempts are measured on scheduler; a nil one is
// refused with errLockExclusiveWithoutClock.
func LockExclusive(ctx context.Context, scheduler clock.Schedulerx, file *os.File) error {
	if scheduler == nil {
		return errLockExclusiveWithoutClock
	}
	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) {
			return err
		}
		if err := scheduler.Sleep(ctx, exclusiveLockRetryInterval); err != nil {
			return err
		}
	}
}

// UnlockExclusive releases LockExclusive's lock before the file is closed.
func UnlockExclusive(file *os.File) { _ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN) }
