// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	explicitOfferWorkerName           = "node-a"
	explicitOfferSlotIndex            = 0
	explicitOfferActiveSlotSequence   = 1
	explicitOfferWorkerCapacity       = 1
	explicitOfferMaximumManifestBytes = 1 << 20
)

func TestWorkerHandlesSignedExplicitOffer(t *testing.T) {
	for _, fixture := range []struct {
		name            string
		reservationNode string
		claimCount      int
		rejection       RejectReason
	}{
		{name: "first node refuses compatible offer", claimCount: 1},
		{name: "reservation naming a node is rejected", reservationNode: explicitOfferWorkerName, rejection: ReasonChain},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			ctx := t.Context()
			firstNode := newMailboxFixture(t)
			header := reservationHeader("")
			header.Branch = FormatChoreographyTaskBranch(header.Run, header.Task)
			header.Node = fixture.reservationNode
			reservationOID, err := prepareTestReservation(ctx, firstNode.mailbox, &Reservation{Header: header})
			require.NoError(t, err)

			header.Node = explicitOfferWorkerName
			assignment := Assignment{Header: header, Weight: explicitOfferWorkerCapacity}
			assignmentOID, err := firstNode.mailbox.PrepareAssignmentOnReservation(ctx, &assignment, reservationOID)
			require.NoError(t, err)
			slotHeader := header
			slotHeader.Kind = KindSlot
			slotHeader.Branch = FormatSlotBranch(header.Node, header.Run, explicitOfferSlotIndex)
			inertSlotOID, err := firstNode.mailbox.PrepareSlotNotice(ctx, &SlotNotice{Header: slotHeader}, "")
			require.NoError(t, err)
			slot := SlotNotice{Header: slotHeader, Sequence: explicitOfferActiveSlotSequence,
				TaskBranch: header.Branch, AssignmentOID: assignmentOID}
			slotOID, err := firstNode.mailbox.PrepareSlotNotice(ctx, &slot, inertSlotOID)
			require.NoError(t, err)
			require.NoError(t, firstNode.git.PushCreateAtomic(ctx, firstNode.endpoint, []gitx.CreateRef{
				{Branch: header.Branch, OID: assignmentOID}, {Branch: slotHeader.Branch, OID: slotOID},
			}))

			peer := firstNode.second(t)
			binding := testReturnBinding()
			binding.Run, binding.Generation, binding.PlanDigest = header.Run, header.Generation, header.PlanDigest
			slots := make(chan struct{}, explicitOfferWorkerCapacity)
			var claims []ChoreographyClaimProposal
			firstNodeReturn := &fakeWorkerReturn{claim: func(proposal ChoreographyClaimProposal) (ChoreographyReceipt, error) {
				claims = append(claims, proposal)
				require.Len(t, slots, explicitOfferWorkerCapacity, "the proposal reserves the peer's slot")
				require.Equal(t, assignmentOID, proposal.ExpectedOID)
				require.Equal(t, header.Node, proposal.Node)
				receipt := refusedReturnClaim(t, binding, proposal)
				receipt.RefusalReason = ChoreographyRefusalTerminal
				return receipt, nil
			}}
			worker := &Worker{Node: header.Node, Mailbox: peer.mailbox, ReturnSigner: peer.signer, Log: zerolog.Nop(),
				slots: slots, Seen: newWorkerReplayRecord(t), isStorePrepared: true,
				returnChannels: map[string]*workerReturnChannel{header.Run: {binding: binding, client: firstNodeReturn}}}
			worker.Report.Limits.MaxManifestBytes = explicitOfferMaximumManifestBytes

			started, err := worker.inspectMailbox(ctx)
			if fixture.rejection == "" {
				require.NoError(t, err)
				startedAgain, nextErr := worker.inspectMailbox(ctx)
				require.NoError(t, nextErr)
				require.False(t, startedAgain, "an unchanged refused offer stays idle")
			} else {
				require.Equal(t, fixture.rejection, RejectionReason(err))
			}
			require.Len(t, claims, fixture.claimCount)
			require.False(t, started)
			require.False(t, worker.Seen.IsSeen(header.Run, header.Task, header.Attempt), "the worker never reached command startup")
			require.Empty(t, worker.pendingReturn)
			require.Empty(t, slots)
		})
	}
}
