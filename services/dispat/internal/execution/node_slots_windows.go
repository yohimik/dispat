//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// Windows lacks the directory fsync contract required for distributed slot
// authority, so OpenNodeSlotAuthority refuses this platform. This stub keeps
// the unsupported backend buildable without claiming durable persistence.
func syncNodeSlotDir(string) error { return nil }
