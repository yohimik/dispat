// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func returnReadyContinuation(t *testing.T, frontier *ChoreographyFrontier, task string) {
	t.Helper()
	_, err := frontier.SelectContinuation(task)
	require.NoError(t, err)
	frontier.ReturnContinuation(task)
}

func TestFrontierAheadDistinctRetainsFirstPositionForRank(t *testing.T) {
	const (
		running    = "p01:build"
		peer       = "p02:build"
		other      = "p03:build"
		duplicated = "p04:build"
	)
	frontier := aheadFrontier(t, independentAheadSpecs(4), aheadClaim(running, "build-a"), aheadClaim(peer, "build-b"))
	returnReadyContinuation(t, frontier, duplicated)
	returnReadyContinuation(t, frontier, duplicated)
	pool := frontier.sharePool()
	require.Len(t, pool, 4)
	require.Equal(t, other, frontier.ready[pool[0]])
	for _, position := range pool[1:] {
		require.Equal(t, duplicated, frontier.ready[position])
	}

	position, found := frontier.aheadEntry(running, 1)
	require.True(t, found)
	require.Equal(t, pool[1], position, "the last taker's task keeps its first ordered position")
}

func TestFrontierAheadDistinctStillDefersSingletonForOlderFullPeer(t *testing.T) {
	frontier := tailShareFrontier(t, independentAheadSpecs(4))
	returnReadyContinuation(t, frontier, aheadTailTask)
	require.Len(t, frontier.sharePool(), 2)
	require.Empty(t, selectAhead(t, frontier, aheadTailPredecessor, 1),
		"the AH30 singleton rule must see one distinct task")
}

func TestFrontierAheadDistinctKeepsThePositionLimit(t *testing.T) {
	const (
		running    = "p01:build"
		peer       = "p02:build"
		duplicated = "p03:build"
		last       = "p04:build"
	)
	for _, test := range []struct {
		name  string
		count int
		want  string
	}{
		{name: "distinct task inside the window", count: frontierSpreadProbeLimit - 1, want: last},
		{name: "distinct task beyond the window", count: frontierSpreadProbeLimit},
	} {
		t.Run(test.name, func(t *testing.T) {
			specs := independentAheadSpecs(4)
			specs[3] = shareSpec(last, shareExecutors, peer)
			frontier := aheadFrontier(t, specs, aheadClaim(running, "build-a"), aheadClaim(peer, "build-b"))
			for len(frontier.ready)-frontier.head < test.count {
				returnReadyContinuation(t, frontier, duplicated)
			}
			applyTailShareEvent(t, frontier, ChoreographyEvent{Kind: ChoreographyTerminal,
				Task: peer, Node: "build-b", Attempt: 1, TaskOID: "peer-terminal",
				OutputOID: "peer-output", ResultReceiptOID: "peer-receipt", Succeeded: true})
			require.Equal(t, last, frontier.ready[frontier.head+test.count])
			require.Equal(t, test.want, selectAhead(t, frontier, running, 1))
		})
	}
}
