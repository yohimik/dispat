//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import "os"

// holdNodeStateExclusive takes no operating-system lock here: distributed
// execution is refused on Windows before a node serves, so the pid file and
// its settle wait remain the whole claim.
func holdNodeStateExclusive(string) (*os.File, error) { return nil, nil }
