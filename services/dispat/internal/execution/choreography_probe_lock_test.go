// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"sync"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// TestProbeRepliesOfDifferentNodesAreAnsweredAtOnce: a reply holds only its
// own node's probe branch, so a second node's reply does not wait behind it,
// while a second copy of the same node's reply does.
func TestProbeRepliesOfDifferentNodesAreAnsweredAtOnce(t *testing.T) {
	coordinator := &Coordinator{Log: zerolog.Nop()}
	releaseFirst := coordinator.lockProbeReplies("node-a")
	releaseOther := coordinator.lockProbeReplies("node-b")
	releaseOther()

	held, found := coordinator.probeReplies.Load("node-a")
	require.True(t, found)
	require.False(t, held.(*sync.Mutex).TryLock(), "a second reply of node-a waits for the first")
	releaseFirst()
	require.True(t, held.(*sync.Mutex).TryLock(), "node-a's replies go on once the first is answered")
	held.(*sync.Mutex).Unlock()
}
