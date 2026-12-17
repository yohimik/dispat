//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"

	"github.com/yohimik/dispat/services/dispat/internal/fsx"
)

const (
	worktreeAdmissionLockRetryDelay     = 2 * time.Millisecond
	worktreeAdmissionWindowsReserved    = 0
	worktreeAdmissionWindowsByteCount   = 1
	worktreeAdmissionWindowsHighByteCnt = 0
)

// lockWorktreeAdmissionFile takes the lock file of a repository, shared or
// exclusive, waiting for it until ctx ends, and answers whether it had to
// wait.
func lockWorktreeAdmissionFile(ctx context.Context, path string, isExclusive bool) (*os.File, bool, error) {
	file, err := fsx.OpenLockFile(path, worktreeAdmissionLockFileMode)
	if err != nil {
		return nil, false, err
	}
	isWaited := false
	flags := uint32(windows.LOCKFILE_FAIL_IMMEDIATELY)
	if isExclusive {
		flags |= windows.LOCKFILE_EXCLUSIVE_LOCK
	}
	for {
		var overlapped windows.Overlapped
		err := windows.LockFileEx(windows.Handle(file.Fd()), flags, worktreeAdmissionWindowsReserved,
			worktreeAdmissionWindowsByteCount, worktreeAdmissionWindowsHighByteCnt, &overlapped)
		if err == nil {
			return file, isWaited, nil
		}
		if !errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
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

// unlockWorktreeAdmissionFile gives the lock file back. Closing the handle is
// what drops the lock.
func unlockWorktreeAdmissionFile(file *os.File) { _ = file.Close() }
