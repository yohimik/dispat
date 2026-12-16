// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLedgerReadStepCoalescesWithinOneStepOnly: inside one admission step the
// ledger branch is listed once however often the step reads its head, and
// every new step, or a read outside any step, lists it again, so nothing is
// remembered from one step to the next.
func TestLedgerReadStepCoalescesWithinOneStepOnly(t *testing.T) {
	remote, persist, _, _ := newChoreographyLedgerFixture(t)
	_, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)
	counter := &ledgerListingCounter{transportx: remote.mailbox.remote}
	remote.mailbox.remote = counter

	step := withLedgerReadStep(t.Context())
	for range 3 {
		_, err := persist.LedgerHead(step)
		require.NoError(t, err)
	}
	assert.EqualValues(t, 1, counter.listings.Load(), "one listing per step")

	_, err = persist.LedgerHead(withLedgerReadStep(t.Context()))
	require.NoError(t, err)
	assert.EqualValues(t, 2, counter.listings.Load(), "a new step lists again")
	_, err = persist.LedgerHead(t.Context())
	require.NoError(t, err)
	_, err = persist.LedgerHead(t.Context())
	require.NoError(t, err)
	assert.EqualValues(t, 4, counter.listings.Load(), "a read outside a step always lists")
}
