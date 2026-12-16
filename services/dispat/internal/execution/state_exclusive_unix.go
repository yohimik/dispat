//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"errors"
	"fmt"
	"os"
	"syscall"

	"github.com/yohimik/dispat/services/dispat/internal/fsx"
)

// holdNodeStateExclusive takes the operating-system lock beside worker.lock
// and keeps it until the answered file is closed. The kernel arbitrates it and
// drops it when the process ends, so two processes of this version never both
// hold one folder and neither has to wait for the other to write its claim.
// fsx.OpenLockFile asks for close-on-exec in the open itself, which the TinyGo
// build does not add to an ordinary open: without it a task command this node
// starts would inherit the lock and keep the folder after the node is gone.
//
// A filesystem that offers no advisory lock answers errNodeStateLockUnavailable
// and no file, and the claim falls back to the settled pid file.
func holdNodeStateExclusive(path string) (*os.File, error) {
	file, err := fsx.OpenLockFile(path+stateExclusiveLockSuffix, stateLockFileMode)
	if err != nil {
		return nil, fmt.Errorf(nodeStateExclusiveOpenErrorFormat, path, err)
	}
	return settleNodeStateExclusive(path, file, flockNodeStateExclusive(file))
}

// flockNodeStateExclusive asks for the lock without waiting for it.
func flockNodeStateExclusive(file *os.File) error {
	return syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
}

// settleNodeStateExclusive answers the locked file, or closes it and names why
// the lock was not taken: held by another process, unavailable on this
// filesystem, or failed.
func settleNodeStateExclusive(path string, file *os.File, err error) (*os.File, error) {
	if err == nil {
		return file, nil
	}
	if closeErr := file.Close(); closeErr != nil {
		return nil, fmt.Errorf(nodeStateExclusiveOpenErrorFormat, path, errors.Join(err, closeErr))
	}
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
		return nil, errNodeStateHeld
	}
	if isNodeStateLockUnsupported(err) {
		return nil, fmt.Errorf("%w: %s: %w", errNodeStateLockUnavailable, path, err)
	}
	return nil, fmt.Errorf(nodeStateExclusiveLockErrorFormat, path, err)
}

// isNodeStateLockUnsupported reports the answers of a filesystem that has no
// advisory lock to give: NFS without a lock daemon (ENOLCK), and FUSE or
// overlay mounts that do not implement flock (EOPNOTSUPP, ENOTSUP, EINVAL).
// The pid file alone worked on such folders before the lock existed.
func isNodeStateLockUnsupported(err error) bool {
	return errors.Is(err, syscall.ENOLCK) || errors.Is(err, syscall.EOPNOTSUPP) ||
		errors.Is(err, syscall.ENOTSUP) || errors.Is(err, syscall.EINVAL)
}
