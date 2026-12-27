// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestColdReceiptFencesOnlyTheAuthenticatedOfferedAssignment(t *testing.T) {
	f, persist, binding, spec := newChoreographyLedgerFixture(t)
	ctx := t.Context()
	claim := choreographyGitErrorsClaim(t, persist, spec)
	assignment := Assignment{Header: Header{Protocol: ChoreographyProtocolVersion,
		Kind: spec.Kind, Run: binding.Run, PlanDigest: binding.PlanDigest, Task: spec.Task,
		Attempt: claim.Attempt, Generation: binding.Generation, Node: claim.Node,
		Branch: spec.Branch, IssuedAt: "2026-01-01T00:00:00Z"},
		BootstrapOID: persist.opts.BootstrapOID, GraphRootOID: persist.opts.GraphRootOID,
		GraphDigest: binding.GraphDigest, Weight: spec.Weight}
	offer, err := f.mailbox.PrepareAssignmentOnReservation(ctx, &assignment, spec.ReservationOID)
	require.NoError(t, err)
	require.NoError(t, persist.persistAtomic(ctx, choreographyLedgerMutation{
		Identity: "stale-signed-offer", TaskBranch: spec.Branch, OldTaskOID: spec.ReservationOID, NewTaskOID: offer,
		Event: ChoreographyEvent{Kind: ChoreographyAssignmentOffered, Task: spec.Task,
			Attempt: claim.Attempt, Node: claim.Node, TaskOID: offer,
			PriorTaskOID: spec.ReservationOID, GraphRootOID: persist.opts.GraphRootOID},
	}))
	offeredHead, err := persist.LedgerHead(ctx)
	require.NoError(t, err)
	claim.ExpectedOID = offer
	claim.ExpectedLedgerOID = offeredHead.OID
	stoppedHead, err := persist.StopClaims(ctx)
	require.NoError(t, err)

	opts := persist.opts
	opts.Mailbox = f.second(t).mailbox
	cold, err := NewGitChoreographyPersist(opts)
	require.NoError(t, err)
	query, err := FormatClaimReceiptQuery(claim)
	require.NoError(t, err)
	receipt, found, err := cold.LookupReceipt(ctx, query)
	require.NoError(t, err)
	require.True(t, found)
	require.True(t, receipt.Refused)
	require.Equal(t, ChoreographyRefusalStale, receipt.RefusalReason)
	require.Equal(t, offer, receipt.OID)
	require.Equal(t, stoppedHead.Sequence, receipt.FenceSequence)
	require.Equal(t, stoppedHead.OID, receipt.FenceOID)

	wrongNode := claim
	wrongNode.Node = "another-node"
	query, err = FormatClaimReceiptQuery(wrongNode)
	require.NoError(t, err)
	receipt, found, err = cold.LookupReceipt(ctx, query)
	require.EqualError(t, err, choreographyStaleAssignmentMismatchError)
	require.False(t, found)
	require.Zero(t, receipt)

	// A signed offer can appear on the exact branch while carrying a
	// bootstrap that the reservation never authorized.
	damaged := assignment
	damaged.BootstrapOID = persist.opts.GraphRootOID
	damagedOffer, err := f.mailbox.PrepareAssignmentOnReservation(ctx, &damaged, offer)
	require.NoError(t, err)
	require.NoError(t, f.git.PushAdvance(ctx, f.endpoint, damagedOffer, spec.Branch, offer))
	badClaim := claim
	badClaim.ExpectedOID = damagedOffer
	query, err = FormatClaimReceiptQuery(badClaim)
	require.NoError(t, err)
	receipt, found, err = cold.LookupReceipt(ctx, query)
	require.ErrorContains(t, err, "stale claim query names another signed assignment")
	require.Equal(t, ReasonChain, RejectionReason(err))
	require.False(t, found)
	require.Zero(t, receipt)
	require.Equal(t, stoppedHead.OID, remoteChoreographyOID(t, f, persist.opts.Ledger.Branch))
	require.Equal(t, damagedOffer, remoteChoreographyOID(t, f, spec.Branch))
}
