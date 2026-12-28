//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	handoverRecoveryOtherAuthority = "different-capacity-authority"
	handoverRecoveryOfflinePath    = "temporarily-offline-journal"
)

func TestContinuationRetainsFinishedLeaseWhenItsHandoverCannotBeRecorded(t *testing.T) {
	fixture := newContinuationFixture(t)
	finished := fixture.oneSlotNode(t)
	worker, run := fixture.worker, fixture.run
	assertRetained := func() {
		t.Helper()
		require.False(t, finished.hasHandedOverSlot())
		require.Len(t, worker.slots, 1)
		require.Empty(t, run.pending)
		require.Equal(t, frontierReady, run.frontier.tasks[continuationTestApp].state)
	}

	authorityID := worker.Report.AuthorityID
	worker.Report.AuthorityID = handoverRecoveryOtherAuthority
	offer, err := worker.offerContinuation(t.Context(), finished)
	require.ErrorContains(t, err, workerReturnAuthorityError)
	require.Nil(t, offer)
	assertRetained()
	worker.Report.AuthorityID = authorityID

	journal := worker.NodeSlots.dir
	offline := filepath.Join(t.TempDir(), handoverRecoveryOfflinePath)
	require.NoError(t, os.Rename(journal, offline))
	offer, err = worker.offerContinuation(t.Context(), finished)
	require.ErrorIs(t, err, os.ErrNotExist)
	require.Nil(t, offer)
	assertRetained()
	require.NoError(t, os.Rename(offline, journal))
	fixture.requireUsed(t, 1, 1)

	offer, err = worker.offerContinuation(t.Context(), finished)
	require.NoError(t, err)
	require.NotNil(t, offer)
	require.Equal(t, continuationTestApp, offer.proposal.Task)
	require.True(t, finished.hasHandedOverSlot())
	require.True(t, run.pending[continuationTestApp].isHandedOver)
	fixture.requireUsed(t, 1, 2)
}
