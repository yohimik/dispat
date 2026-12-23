//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

// isOwnedByThisUser answers false on Windows, where git compares security
// identifiers this file does not read: the transport checks ownership.
func isOwnedByThisUser(string) bool {
	return false
}
