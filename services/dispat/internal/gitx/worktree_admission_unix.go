//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"errors"
	"os"
	"syscall"
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/fsx"
)

// worktreeAdmissionLockRetryDelay is how long a waiter for the lock file of
// another process sleeps between two attempts. A worktree add holds it for
// milliseconds, and a fetch for as long as the fetch takes.
const worktreeAdmissionLockRetryDelay = 2 * time.Millisecond

// lockWorktreeAdmissionFile takes the lock file of a repository, shared or
// exclusive, waiting for it until ctx ends, and answers whether it had to
// wait. It asks without blocking first,
// so a fetch no other process holds the file against pays one open and one
// lock call.
func lockWorktreeAdmissionFile(ctx context.Context, path string, isExclusive bool) (*os.File, bool, error) {
	file, err := fsx.OpenLockFile(path, worktreeAdmissionLockFileMode)
	if err != nil {
		return nil, false, err
	}
	isWaited := false
	how := syscall.LOCK_SH
	if isExclusive {
		how = syscall.LOCK_EX
	}
	for {
		err := syscall.Flock(int(file.Fd()), how|syscall.LOCK_NB)
		if err == nil {
			return file, isWaited, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) {
			_ = file.Close()
			return nil, isWaited, err
		}
		isWaited = true
		select {
		case <-ctx.Done():
			_ = file.Close()
			return nil, isWaited, ctx.Err()
		case <-time.After(worktreeAdmissionLockRetryDelay):
		}
	}
}

// unlockWorktreeAdmissionFile gives the lock file back. Closing it is what
// drops the lock.
func unlockWorktreeAdmissionFile(file *os.File) error { return file.Close() }
