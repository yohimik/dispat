// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// closeLedgerListings is how often a close lists the ledger: once for the
// fence, once for the refused normal seal and once for the aborted seal.
// Each write's own reads are answered by the tip its step read or saw land.
const closeLedgerListings = 3

func TestCloseListsTheLedgerOncePerDecision(t *testing.T) {
	remote, persist, _, _ := newChoreographyLedgerFixture(t)
	broker, err := RecoverFirstNodeBroker(t.Context(), choreographyFixtureBrokerOptions(persist))
	require.NoError(t, err)
	coordinator := &Coordinator{GraphRootOID: persist.opts.GraphRootOID,
		choreographyBroker: broker, choreographyPersist: persist,
		canonicalMailbox: remote.mailbox, choreographyInitialized: true}
	counter := &ledgerListingCounter{transportx: remote.mailbox.remote}
	remote.mailbox.remote = counter

	require.NoError(t, coordinator.closeChoreography(t.Context()))

	require.EqualValues(t, closeLedgerListings, counter.listings.Load())
	persist.mu.Lock()
	kinds := make([]string, 0, len(persist.events))
	for _, event := range persist.events {
		kinds = append(kinds, string(event.Kind))
	}
	persist.mu.Unlock()
	require.Contains(t, kinds, string(ChoreographyRunStopping))
	require.Contains(t, kinds, string(ChoreographyRunSealed), "the run is still fenced and sealed")
}
