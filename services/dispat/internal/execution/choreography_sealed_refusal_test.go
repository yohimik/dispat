// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestStoppingRefusalAfterTheSealWritesNothing: a claim decided only after
// the run's seal, as one whose resolution outlived the close's wait is, is
// refused for the stop. A sealed ledger takes no event, so the refusal names
// the seal as its fence, reads sealed, and the ledger's tip stays the seal.
func TestStoppingRefusalAfterTheSealWritesNothing(t *testing.T) {
	_, persist, binding, spec := newChoreographyLedgerFixture(t)
	claim := ChoreographyClaimProposal{ChoreographyRunBinding: binding, Task: spec.Task,
		Attempt: 1, Node: "node-a", Branch: spec.Branch, ExpectedOID: spec.ReservationOID,
		InputsDigest: spec.InputsDigest, PickupID: NewChoreographyPickupID(), ProposalID: "claim-decided-after-seal"}
	completeChoreographyFixtureClaim(t, persist, &claim)
	_, err := persist.StopClaims(t.Context())
	require.NoError(t, err)
	_, err = persist.SealRun(t.Context(), choreographyCloseAbortedSeal)
	require.NoError(t, err)
	sealed, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)

	receipt, err := persist.PersistRefusal(t.Context(), claim, ChoreographyRefusalStopping)

	require.NoError(t, err)
	require.True(t, receipt.Refused)
	require.Equal(t, ChoreographyRefusalSealed, receipt.RefusalReason)
	require.Equal(t, sealed.OID, receipt.FenceOID)
	after, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)
	require.Equal(t, sealed.OID, after.OID)
}
