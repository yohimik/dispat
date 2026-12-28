// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChoreographyClaimReceiptRetainsItsSignedPickupDeadline(t *testing.T) {
	const deadlineSeconds = 120
	_, persist, binding, spec := newChoreographyLedgerFixtureWithSettings(t,
		choreographyLedgerFixtureSettings{AuthorityID: compiledStageRecoveryAuthorityID,
			AdmissionSeconds: choreographyTestAdmissionSeconds, DeadlineSeconds: deadlineSeconds})
	ctx := t.Context()
	start := choreographyFixtureStartCursor(t, persist)
	claim := ChoreographyClaimProposal{ChoreographyRunBinding: binding, Task: spec.Task,
		Attempt: 1, Node: "node-a", Branch: spec.Branch, ExpectedOID: spec.ReservationOID,
		InputsDigest: spec.InputsDigest, PickupID: NewChoreographyPickupID(), ProposalID: "deadline-receipt"}
	completeChoreographyFixtureClaim(t, persist, &claim)
	fresh, err := persist.PersistClaim(ctx, claim)
	require.NoError(t, err)
	require.True(t, fresh.Accepted)
	require.NotEmpty(t, fresh.PickupDeadlineUTC)
	page, err := persist.ReadEvents(ctx, start, 1)
	require.NoError(t, err)
	require.Len(t, page.Events, 1)
	event := page.Events[0]
	require.Equal(t, ChoreographyClaimAccepted, event.Kind)
	require.Equal(t, fresh.PickupDeadlineUTC, event.PickupDeadlineUTC)
	query, err := FormatClaimReceiptQuery(claim)
	require.NoError(t, err)

	restarted, err := NewGitChoreographyPersist(persist.opts)
	require.NoError(t, err)
	for _, store := range []struct {
		name    string
		persist *GitChoreographyPersist
	}{
		{name: "original store", persist: persist},
		{name: "restarted store", persist: restarted},
	} {
		t.Run(store.name, func(t *testing.T) {
			lookedUp, found, err := store.persist.LookupReceipt(t.Context(), query)
			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, event.PickupDeadlineUTC, lookedUp.PickupDeadlineUTC)
			require.Equal(t, fresh, lookedUp)
		})
	}
}
