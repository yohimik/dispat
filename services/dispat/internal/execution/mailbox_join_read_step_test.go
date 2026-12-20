// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestJoinReadStepAnswersAKnownPairWithoutAListing: within one join's read
// step, branches read together are listed once; a second read of the same
// branches is answered from the step, as a single branch already is. Outside
// a step every read lists the remote.
func TestJoinReadStepAnswersAKnownPairWithoutAListing(t *testing.T) {
	fixture := newMailboxFixture(t)
	branches := []string{"dispat-join-step-a", "dispat-join-step-b"}
	listings := &ledgerListingCounter{transportx: fixture.mailbox.remote}
	fixture.mailbox.remote = listings
	step := withJoinReadStep(t.Context())
	for range 2 {
		tips, err := fixture.mailbox.readRemoteTips(step, branches)
		require.NoError(t, err)
		require.Equal(t, map[string]string{branches[0]: "", branches[1]: ""}, tips)
	}
	require.Equal(t, int64(1), listings.remote.Load(), "the step lists the pair once")
	_, err := fixture.mailbox.readRemoteTips(t.Context(), branches)
	require.NoError(t, err)
	require.Equal(t, int64(2), listings.remote.Load(), "a read outside the step lists the remote")
}
