//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"errors"
	"fmt"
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
	for {
		isTaken, err := tryLockWorktreeAdmissionFile(file, isExclusive)
		if err != nil {
			_ = file.Close()
			return nil, isWaited, err
		}
		if isTaken {
			return file, isWaited, nil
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

func tryLockWorktreeAdmissionFile(file *os.File, isExclusive bool) (bool, error) {
	flags := uint32(windows.LOCKFILE_FAIL_IMMEDIATELY)
	if isExclusive {
		flags |= windows.LOCKFILE_EXCLUSIVE_LOCK
	}
	var overlapped windows.Overlapped
	err := windows.LockFileEx(windows.Handle(file.Fd()), flags, worktreeAdmissionWindowsReserved,
		worktreeAdmissionWindowsByteCount, worktreeAdmissionWindowsHighByteCnt, &overlapped)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return false, nil
	}
	return err == nil, err
}

// unlockWorktreeAdmissionFile gives the lock file back: it unlocks the byte
// range before it closes the handle, because Windows may release the lock of a
// closed handle only some time later, and a process waiting for it would wait
// that long. Closing still drops the lock where the unlock fails, and both
// failures are answered.
func unlockWorktreeAdmissionFile(file *os.File) error {
	var overlapped windows.Overlapped
	unlockErr := windows.UnlockFileEx(windows.Handle(file.Fd()), worktreeAdmissionWindowsReserved,
		worktreeAdmissionWindowsByteCount, worktreeAdmissionWindowsHighByteCnt, &overlapped)
	if unlockErr != nil {
		unlockErr = fmt.Errorf("gitx: unlocking %s: %w", file.Name(), unlockErr)
	}
	return errors.Join(unlockErr, file.Close())
}
