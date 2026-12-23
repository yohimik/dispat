//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"os"
	"syscall"
)

// isOwnedByThisUser reports whether this process's user owns the directory,
// the ownership git's transport checks before it serves a repository. A
// directory whose owner cannot be read is answered as another user's.
func isOwnedByThisUser(directory string) bool {
	info, err := os.Stat(directory)
	if err != nil {
		return false
	}
	stat, isStat := info.Sys().(*syscall.Stat_t)
	return isStat && int(stat.Uid) == os.Geteuid()
}
