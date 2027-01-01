// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func fanoutWithDuplicateConsumer(t *testing.T) fanoutFrontierFixture {
	t.Helper()
	f := newFanoutFrontierFixture(t, false)
	f.selectProviderContinuation()
	f.finish(fanoutProvider, true)
	require.Equal(t, frontierPending, f.a.tasks[fanoutConsumerA].state)
	require.ElementsMatch(t, []string{fanoutConsumerA, fanoutConsumerB}, f.a.ready[f.a.head:])
	f.prepare(fanoutConsumerB)
	f.a.ReturnContinuation(fanoutConsumerA)
	require.Equal(t, fanoutConsumerB, selectSpread(t, f.a))
	f.claim(f.a, fanoutConsumerB)
	f.prepare(fanoutConsumerA)
	require.Equal(t, f.a.Cursor(), f.b.Cursor())
	require.Equal(t, 1, f.a.shareClaimedWeight[f.a.node])
	require.Zero(t, f.a.shareClaimedWeight[f.b.node])
	require.Zero(t, f.b.shareLastClaim[f.b.node])
	require.Equal(t, []string{fanoutConsumerA, fanoutConsumerA}, f.a.ready[f.a.head:])
	return f
}

func TestCompiledFrontierFanoutContinuationCanDuplicateItsQueueEntry(t *testing.T) {
	t.Run("a duplicate does not stand in for the idle peer's share", func(t *testing.T) {
		f := fanoutWithDuplicateConsumer(t)
		require.Empty(t, selectAhead(t, f.a, fanoutConsumerB, 1),
			"one distinct task for two takers must stay available")
		require.Equal(t, fanoutConsumerA, selectSpread(t, f.b))
		f.claim(f.b, fanoutConsumerA)
		require.Equal(t, 1, f.a.shareClaimedWeight[f.a.node], "conzb remains running on A")
		require.Equal(t, f.b.node, f.a.claimOwner(f.a.tasks[fanoutConsumerA]))
	})
	t.Run("the owner can select the remaining task once it frees", func(t *testing.T) {
		f := fanoutWithDuplicateConsumer(t)
		require.Empty(t, selectAhead(t, f.a, fanoutConsumerB, 1))
		f.finish(fanoutConsumerB, false)
		require.Zero(t, f.a.shareClaimedWeight[f.a.node])
		require.Zero(t, f.b.shareLastClaim[f.b.node], "B has not selected a consumer")
		require.Equal(t, fanoutConsumerA, selectSpread(t, f.a))
		f.claim(f.a, fanoutConsumerA)
		_, found, err := f.a.SelectReady()
		require.NoError(t, err)
		require.False(t, found, "the leftover copy cannot be claimed again")
	})
	t.Run("signed frame preparation can requeue the pending continuation", func(t *testing.T) {
		f := newFanoutFrontierFixture(t, false)
		f.selectProviderContinuation()
		f.finish(fanoutProvider, true)
		task := f.a.tasks[fanoutConsumerA]
		f.apply(ChoreographyEvent{Kind: ChoreographyClaimRefused, Task: fanoutConsumerA,
			Package: task.spec.Package, Node: f.a.node, Attempt: 1, TaskOID: task.tipOID,
			ProposalID: "refused-continuation", ProposalDigest: "refused-continuation-digest",
			RefusalReason: ChoreographyRefusalNotReady})
		f.prepare(fanoutConsumerA)
		f.a.ReturnContinuation(fanoutConsumerA)
		require.ElementsMatch(t, []string{fanoutConsumerA, fanoutConsumerA, fanoutConsumerB}, f.a.ready[f.a.head:])
		require.Equal(t, fanoutConsumerA, selectSpread(t, f.a), "requeue still pins the ordinary pick")
		f.claim(f.a, fanoutConsumerA)
		f.prepare(fanoutConsumerB)
		require.Empty(t, selectAhead(t, f.a, fanoutConsumerA, 1), "both copies name the running task")
		require.Equal(t, fanoutConsumerB, selectSpread(t, f.b))
	})
}

func TestCompiledFrontierFanoutWithRequiredPreparation(t *testing.T) {
	t.Run("both prepared before return preserve the ordinary share", func(t *testing.T) {
		f := newFanoutFrontierFixture(t, false)
		f.selectProviderContinuation()
		f.finish(fanoutProvider, true)
		f.prepare(fanoutConsumerA)
		f.prepare(fanoutConsumerB)
		f.a.ReturnContinuation(fanoutConsumerA)
		require.ElementsMatch(t, []string{fanoutConsumerA, fanoutConsumerA, fanoutConsumerB}, f.a.ready[f.a.head:])
		require.Equal(t, fanoutConsumerA, selectSpread(t, f.a))
		f.claim(f.a, fanoutConsumerA)
		require.Empty(t, selectAhead(t, f.a, fanoutConsumerA, 1))
		require.Equal(t, fanoutConsumerB, selectSpread(t, f.b))
	})
	t.Run("only conzb prepared before return gives the peer conza", func(t *testing.T) {
		f := fanoutWithDuplicateConsumer(t)
		require.Equal(t, fanoutConsumerA+"-prepared", f.b.PreparedInputOID(fanoutConsumerA))
		require.Empty(t, selectAhead(t, f.a, fanoutConsumerB, 1))
		require.Equal(t, fanoutConsumerA, selectSpread(t, f.b))
		f.claim(f.b, fanoutConsumerA)
	})
	for _, otherReadyTask := range []bool{false, true} {
		name := "only one distinct task for the idle peer"
		if otherReadyTask {
			name = "an ahead pick leaves another distinct task for the idle peer"
		}
		t.Run(name, func(t *testing.T) {
			f := newFanoutFrontierFixture(t, otherReadyTask)
			f.selectProviderContinuation()
			f.a.ReturnContinuation(fanoutConsumerA)
			f.finish(fanoutProvider, true)
			f.prepare(fanoutConsumerB)
			require.Equal(t, fanoutConsumerB, selectSpread(t, f.a))
			f.claim(f.a, fanoutConsumerB)
			f.prepare(fanoutConsumerA)
			if otherReadyTask {
				f.prepare(fanoutConsumerC)
				require.ElementsMatch(t, []string{fanoutConsumerA, fanoutConsumerC}, f.a.ready[f.a.head:])
				ahead := selectAhead(t, f.a, fanoutConsumerB, 1)
				require.Equal(t, fanoutConsumerC, ahead)
				f.claim(f.a, ahead)
			} else {
				require.Equal(t, []string{fanoutConsumerA}, f.a.ready[f.a.head:])
				require.Empty(t, selectAhead(t, f.a, fanoutConsumerB, 1))
			}
			require.Equal(t, fanoutConsumerA, selectSpread(t, f.b))
			f.claim(f.b, fanoutConsumerA)
		})
	}
}
