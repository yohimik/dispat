//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	continuationMismatchNodeCapacity = 1
	continuationMismatchUsedWeight   = 1
	continuationMismatchHeldLeases   = 2

	continuationMismatchDirectoryMode os.FileMode = 0o700
)

// requireNodeSlotUse asserts the node-slot journal's used capacity and
// the number of leases it holds.
func requireNodeSlotUse(t *testing.T, worker *Worker, used, leases int) {
	t.Helper()
	held, err := worker.NodeSlots.Held(t.Context())
	require.NoError(t, err)
	assert.Len(t, held, leases)
	summary, err := worker.NodeSlots.readSummary()
	require.NoError(t, err)
	assert.Equal(t, used, summary.Used)
}

// TestHandedOverContinuationWithAnotherIdentityKeepsTheSlotUntilFinality: on
// a one-slot node the granted continuation holds the lease the finished
// task handed over. Its assignment binds another inputs digest than the one
// the node derives, so nothing of it runs and the node reports the attempt
// failed; the journal's used capacity stays 1, the two leases sharing the
// weight, until both settle: the finished task's at its finality, the
// failed Result's at its own. The fixture's first node ends the report at
// its receipt, so the test settles both leases as finality would.
func TestHandedOverContinuationWithAnotherIdentityKeepsTheSlotUntilFinality(t *testing.T) {
	m := newContinuationMismatch(t)
	root := t.TempDir()
	require.NoError(t, os.Chmod(root, continuationMismatchDirectoryMode))
	slots, err := OpenNodeSlotAuthority(t.Context(), root, m.worker.Node, continuationMismatchNodeCapacity)
	require.NoError(t, err)
	m.worker.NodeSlots = slots
	binding := m.run.binding
	finished, ok, err := slots.TryReserve(t.Context(),
		handoverTestIntentFor(binding, m.worker.Node, continuationMismatchFinished, continuationMismatchUsedWeight))
	require.NoError(t, err)
	require.True(t, ok)
	intent := handoverTestIntentFor(binding, m.worker.Node, m.fixture.assignment.Task, continuationMismatchUsedWeight)
	intent.PickupID = m.fixture.claim.PickupID
	successor, ok, err := slots.TryReserveHandover(t.Context(), finished, intent)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, m.fixture.claim.LeaseIntentID, successor.ID)
	m.pending.lease, m.pending.isHandedOver = successor, true
	requireNodeSlotUse(t, m.worker, continuationMismatchUsedWeight, continuationMismatchHeldLeases)

	assert.Equal(t, compiledClaimSettled, m.start(t))
	m.mu.Lock()
	reported := len(*m.reported)
	m.mu.Unlock()
	require.Equal(t, 1, reported, "the attempt is reported once")
	assert.False(t, m.seen.IsSeen(m.fixture.assignment.Run, m.fixture.assignment.Task, m.fixture.assignment.Attempt),
		"nothing of the task began")
	requireNodeSlotUse(t, m.worker, continuationMismatchUsedWeight, continuationMismatchHeldLeases)
	_, ok, err = slots.TryReserve(t.Context(),
		handoverTestIntentFor(binding, m.worker.Node, "other:build", continuationMismatchUsedWeight))
	require.NoError(t, err)
	assert.False(t, ok, "no other lease fits while the failed Result is not final")

	require.NoError(t, slots.ReleaseSettled(t.Context(), finished.ID, handoverTestEvidence))
	requireNodeSlotUse(t, m.worker, continuationMismatchUsedWeight, 1)
	require.NoError(t, slots.ReleaseSettled(t.Context(), successor.ID, handoverTestEvidence))
	requireNodeSlotUse(t, m.worker, 0, 0)
}
