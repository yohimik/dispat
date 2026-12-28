//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	claimAheadOtherRunningTask = "other:build"
	claimAheadSelectedTask     = "api:build"
	claimAheadContinuationTask = "cli:build"
)

func TestClaimAheadPredecessorDoesNotAttachAContinuationOnAnotherSlot(t *testing.T) {
	for _, result := range []struct {
		name      string
		isRefused bool
	}{
		{name: "ahead slot still held"},
		{name: "ahead slot returned after refusal", isRefused: true},
	} {
		t.Run(result.name, func(t *testing.T) {
			fixture := newWorkerClaimAheadFixture(t)
			worker, predecessor := fixture.worker, fixture.running
			fixture.run.channel.client = &fakeContinuationReturn{fakeWorkerReturn: fixture.client}

			fixture.pick(t)
			require.True(t, predecessor.hasHandedOverSlot())
			require.Contains(t, fixture.run.pending, claimAheadSelectedTask)
			fixture.requireUsed(t, 2, 3)
			if result.isRefused {
				fixture.answer = func(proposal ChoreographyClaimProposal) (ChoreographyReceipt, error) {
					return fixture.refusal(t, proposal, ChoreographyRefusalBusy), nil
				}
				fixture.pick(t)
				require.False(t, predecessor.hasHandedOverSlot())
				require.NotContains(t, fixture.run.pending, claimAheadSelectedTask)
			}

			leases, err := worker.NodeSlots.Held(t.Context())
			require.NoError(t, err)
			for _, lease := range leases {
				if lease.Intent.Task == claimAheadOtherRunningTask {
					require.NoError(t, worker.NodeSlots.ReleaseSettled(t.Context(), lease.ID, continuationTestSettleOID))
					worker.releaseTaskSlot(&claimedTask{slotLease: lease})
					break
				}
			}
			require.Len(t, worker.slots, 1, "the unrelated task returned its slot")
			predecessor.markProcessGroupEnded()
			worker.signalCommandEnd(predecessor)
			predecessor.markResultPrepared()

			offer, err := worker.offerContinuation(t.Context(), predecessor)
			require.NoError(t, err)
			if result.isRefused {
				require.NotNil(t, offer, "refusal returned the predecessor's slot to ordinary continuation eligibility")
				require.Equal(t, claimAheadContinuationTask, offer.proposal.Task)
				fixture.requireUsed(t, 2, 2)
				return
			}
			require.Nil(t, offer, "a predecessor with a claim held ahead cannot attach a continuation")
			require.NotContains(t, fixture.run.pending, claimAheadContinuationTask)
			fixture.requireUsed(t, 1, 2)
		})
	}
}
