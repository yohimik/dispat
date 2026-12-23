//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

// isRepositoryOwnerRead is false on Windows: isOwnedByThisUser answers
// false for every repository, so that answer names nothing an operator can
// change and is no warning.
const isRepositoryOwnerRead = false

// isOwnedByThisUser answers false on Windows, where git compares security
// identifiers this file does not read: the transport checks ownership.
func isOwnedByThisUser(string) bool {
	return false
}
