//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// holdNodeStateExclusive takes the operating-system lock beside worker.lock
// and keeps it until the answered file is closed. The kernel arbitrates it and
// drops it when the process ends, so two processes of this version never both
// hold one folder and neither has to wait for the other to write its claim.
// The file is opened close-on-exec, so a task command this node starts cannot
// inherit the lock and keep it after the node is gone.
func holdNodeStateExclusive(path string) (*os.File, error) {
	file, err := os.OpenFile(path+stateExclusiveLockSuffix, os.O_CREATE|os.O_RDWR, stateLockFileMode)
	if err != nil {
		return nil, fmt.Errorf(nodeStateExclusiveOpenErrorFormat, path, err)
	}
	err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err == nil {
		return file, nil
	}
	if closeErr := file.Close(); closeErr != nil {
		return nil, fmt.Errorf(nodeStateExclusiveOpenErrorFormat, path, errors.Join(err, closeErr))
	}
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
		return nil, errNodeStateHeld
	}
	return nil, fmt.Errorf(nodeStateExclusiveLockErrorFormat, path, err)
}
