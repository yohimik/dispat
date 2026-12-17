//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// isClosed reports whether a release wake has fired.
func isClosed(wake <-chan struct{}) bool {
	select {
	case <-wake:
		return true
	default:
		return false
	}
}

// TestNodeSlotReleaseWakesThisProcess: a settled release and a local settled
// release each close the wake a waiter took before it, and a release that is
// refused closes nothing.
func TestNodeSlotReleaseWakesThisProcess(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.Chmod(root, 0o700))
	slots, err := OpenNodeSlotAuthority(t.Context(), root, "wake-node", 1)
	require.NoError(t, err)
	ctx := t.Context()

	settled, ok, err := slots.TryReserve(ctx, NodeSlotIntent{Run: "run-a", Task: "build", Attempt: 1, Weight: 1})
	require.NoError(t, err)
	require.True(t, ok)
	wake := slots.ReleaseWake()
	require.Error(t, slots.ReleaseSettled(ctx, strings.Repeat("0", 64), strings.Repeat("a", 40)))
	assert.False(t, isClosed(wake), "a refused release wakes nobody")
	require.NoError(t, slots.ReleaseSettled(ctx, settled.ID, strings.Repeat("a", 40)))
	assert.True(t, isClosed(wake), "a settled release wakes the waiters")

	local, ok, err := slots.TryReserve(ctx, NodeSlotIntent{Run: "run-b", Task: "publish", Attempt: 1, Weight: 1})
	require.NoError(t, err)
	require.True(t, ok)
	wake = slots.ReleaseWake()
	assert.False(t, isClosed(wake), "each wake is for the next release")
	require.NoError(t, slots.ReleaseLocalSettled(ctx, local.ID, NodeSlotLocalCompletion{Run: "run-b",
		Task: "publish", Attempt: 1, Status: "succeeded"}))
	assert.True(t, isClosed(wake), "a local settled release wakes the waiters")
}
