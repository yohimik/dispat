// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestReadyPreparationListsTheLedgerOncePerStep: signing a ready task's
// preparation reads the ledger head, then writes the event by CAS on it and
// reads the write back. The step lists the ledger tip once before the write,
// not once for the head and again for the CAS: the first node is the ledger's
// only writer, and the CAS itself refuses a ledger someone else moved.
func TestReadyPreparationListsTheLedgerOncePerStep(t *testing.T) {
	fixture := newFrameReadyCASTestFixture(t)
	counter := &ledgerListingCounter{transportx: fixture.graph.endpoint.mailbox.remote}
	readback := &readbackListingCounter{transportx: counter}
	fixture.graph.endpoint.mailbox.remote = readback

	require.NoError(t, fixture.broker.prepareReadyTask(t.Context(), fixture.graph.spec.Task))

	require.True(t, fixture.broker.tasks[fixture.graph.spec.Task].frameReady)
	require.Equal(t, 1, readback.pushes, "one preparation event, one atomic push")
	assert.Equal(t, int64(2), counter.listings.Load(),
		"one ledger listing before the write and one read-back of the write")
}
