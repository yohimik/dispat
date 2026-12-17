//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import "syscall"

// selfUpdateNamedPipeMode is the permission of the named pipe a self-update
// scenario puts where the backup is kept.
const selfUpdateNamedPipeMode = 0o600

// makeSelfUpdateNamedPipe puts a named pipe at path.
func makeSelfUpdateNamedPipe(path string) error {
	return syscall.Mkfifo(path, selfUpdateNamedPipeMode)
}
