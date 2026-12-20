// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// TestReadyPreparationListsTheLedgerOncePerStep: signing a ready task's
// preparation reads the ledger head, then writes the event by CAS on it. The
// step lists the ledger tip once before the write, not once for the head and
// again for the CAS: the first node is the ledger's only writer, and the CAS
// itself refuses a ledger someone else moved. A CAS the push reports applied
// is not read back.
func TestReadyPreparationListsTheLedgerOncePerStep(t *testing.T) {
	fixture := newFrameReadyCASTestFixture(t)
	counter := &ledgerListingCounter{transportx: fixture.graph.endpoint.mailbox.remote}
	readback := &readbackListingCounter{transportx: counter}
	fixture.graph.endpoint.mailbox.remote = readback

	require.NoError(t, fixture.broker.prepareReadyTask(t.Context(), fixture.graph.spec.Task))

	require.True(t, fixture.broker.tasks[fixture.graph.spec.Task].frameReady)
	require.Equal(t, 1, readback.pushes, "one preparation event, one atomic push")
	assert.Equal(t, int64(1), counter.listings.Load(),
		"one ledger listing before the write and no read-back of an applied write")
}

// BenchmarkReadyPreparationLedgerListings reports the ledger listings and
// git invocations of signing one ready task's preparation on the first node.
func BenchmarkReadyPreparationLedgerListings(b *testing.B) {
	var listings, invocations int64
	for range b.N {
		b.StopTimer()
		fixture := newFrameReadyCASTestFixture(b)
		counter := &ledgerListingCounter{transportx: fixture.graph.endpoint.mailbox.remote}
		fixture.graph.endpoint.mailbox.remote = counter
		before := gitx.GitInvocations()
		b.StartTimer()
		err := fixture.broker.prepareReadyTask(b.Context(), fixture.graph.spec.Task)
		b.StopTimer()
		if err != nil || !fixture.broker.tasks[fixture.graph.spec.Task].frameReady {
			b.Fatalf("the task was not prepared: %v", err)
		}
		invocations += int64(gitx.GitInvocations() - before)
		listings += counter.listings.Load()
		b.StartTimer()
	}
	b.ReportMetric(float64(listings)/float64(b.N), "ledger-listings/preparation")
	b.ReportMetric(float64(invocations)/float64(b.N), "git-invocations/preparation")
}
