//go:build unix

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"io/fs"
	"syscall"
)

// resolveFileIdentity is the file's inode number, which a rename over its
// name replaces.
func resolveFileIdentity(info fs.FileInfo) uint64 {
	stat, isStat := info.Sys().(*syscall.Stat_t)
	if !isStat {
		return refChangeStampNoIdentity
	}
	return uint64(stat.Ino)
}
