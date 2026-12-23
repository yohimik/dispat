//go:build !unix

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import "io/fs"

// resolveFileIdentity names no identity where the platform's file information
// carries none; the size and modification time still tell most moves apart.
func resolveFileIdentity(fs.FileInfo) uint64 {
	return refChangeStampNoIdentity
}
