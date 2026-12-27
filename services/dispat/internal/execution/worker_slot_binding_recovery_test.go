// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

func TestWorkerSlotRejectsOtherAssignmentAndRecoversExactRef(t *testing.T) {
	ctx := t.Context()
	canonical := newMailboxFixture(t)
	header := reservationHeader("")
	header.Branch = FormatChoreographyTaskBranch(header.Run, header.Task)
	reservation, err := prepareTestReservation(ctx, canonical.mailbox, &Reservation{Header: header})
	require.NoError(t, err)
	header.Node = explicitOfferWorkerName
	assignment := Assignment{Header: header, Weight: explicitOfferWorkerCapacity}
	assignmentOID, err := canonical.mailbox.PrepareAssignmentOnReservation(ctx, &assignment, reservation)
	require.NoError(t, err)
	other := assignment
	other.Node = "other-worker"
	otherOID, err := canonical.mailbox.PrepareAssignmentOnReservation(ctx, &other, reservation)
	require.NoError(t, err)
	slot := header
	slot.Kind = KindSlot
	slot.Branch = FormatSlotBranch(header.Node, header.Run, explicitOfferSlotIndex)
	binding := testReturnBinding()
	binding.Run, binding.Generation, binding.PlanDigest = header.Run, header.Generation, header.PlanDigest
	peer := canonical.second(t)
	var claims []ChoreographyClaimProposal
	client := &fakeWorkerReturn{claim: func(proposal ChoreographyClaimProposal) (ChoreographyReceipt, error) {
		claims = append(claims, proposal)
		reply := refusedReturnClaim(t, binding, proposal)
		reply.RefusalReason = ChoreographyRefusalTerminal
		return reply, nil
	}}
	worker := &Worker{Node: header.Node, Mailbox: peer.mailbox, ReturnSigner: peer.signer, Log: zerolog.Nop(),
		slots: make(chan struct{}, explicitOfferWorkerCapacity), Seen: newWorkerReplayRecord(t), isStorePrepared: true,
		Report:         NodeReport{Limits: TransferLimits{MaxManifestBytes: explicitOfferMaximumManifestBytes}},
		returnChannels: map[string]*workerReturnChannel{header.Run: {binding: binding, client: client}}}
	require.NoError(t, canonical.git.PushCreate(ctx, canonical.endpoint, otherOID, header.Branch))

	var slotOID string
	pushSlot := func(t *testing.T, doc SlotNotice, malformed bool) gitx.RemoteHead {
		t.Helper()
		var oid string
		var err error
		if malformed {
			oid, err = canonical.mailbox.commitMessage(ctx, MessageSlot, []byte("{"), []string{slotOID}, nil)
		} else {
			oid, err = canonical.mailbox.PrepareSlotNotice(ctx, &doc, slotOID)
		}
		require.NoError(t, err)
		require.NoError(t, canonical.git.PushAdvance(ctx, canonical.endpoint, oid, slot.Branch, slotOID))
		slotOID = oid
		head, err := peer.mailbox.Reread(ctx, slot.Branch)
		require.NoError(t, err)
		return head
	}
	notice := SlotNotice{Header: slot, Sequence: explicitOfferActiveSlotSequence,
		TaskBranch: header.Branch, AssignmentOID: assignmentOID}
	heads := []struct {
		name, reason string
		change       func(*SlotNotice)
		malformed    bool
	}{
		{"invalid slot binding", "dispatch slot did not authenticate", func(n *SlotNotice) { n.TaskBranch = "" }, false},
		{"unreadable slot document", "unexpected end of JSON input", func(*SlotNotice) {}, true},
		{"other signed worker", "dispatch slot named a different assignment", func(n *SlotNotice) { n.AssignmentOID = otherOID }, false},
		{"missing carrier", "chain", func(n *SlotNotice) { n.AssignmentOID = strings.Repeat("d", 40) }, false},
		{"right carrier absent from task branch", "assignment is absent from its branch", func(*SlotNotice) {}, false},
	}
	// The worker has the original signed carrier, but the observed task ref
	// initially contains only the other worker's sibling assignment.
	require.NoError(t, canonical.git.PushCreate(ctx, canonical.endpoint, assignmentOID, "test-carrier"))
	_, err = peer.mailbox.Reread(ctx, "test-carrier")
	require.NoError(t, err)
	for _, tc := range heads {
		t.Run(tc.name, func(t *testing.T) {
			wrong := notice
			tc.change(&wrong)
			head := pushSlot(t, wrong, tc.malformed)
			progress, err := worker.handleSlot(ctx, head)
			require.ErrorContains(t, err, tc.reason)
			require.False(t, progress)
			require.Empty(t, claims)
			require.Empty(t, worker.slots)
			require.Empty(t, worker.pendingReturn)
			require.False(t, worker.Seen.IsSeen(header.Run, header.Task, header.Attempt))
			peer.mailbox.Reconsider(header.Branch)
		})
	}
	actual := pushSlot(t, notice, false)
	worker.Report.Limits.MaxManifestBytes = 1
	progress, err := worker.handleSlot(ctx, actual)
	require.Error(t, err)
	require.False(t, progress)
	require.Empty(t, claims)
	worker.Report.Limits.MaxManifestBytes = explicitOfferMaximumManifestBytes
	require.NoError(t, canonical.git.PushAdvance(ctx, canonical.endpoint, assignmentOID, header.Branch, otherOID))
	_, err = worker.handleSlot(ctx, actual)
	require.NoError(t, err)
	require.Len(t, claims, 1)
	require.Equal(t, assignmentOID, claims[0].ExpectedOID)
	require.Equal(t, header.Branch, claims[0].Branch)
	require.Empty(t, worker.slots)
	require.Empty(t, worker.pendingReturn)
	require.False(t, worker.Seen.IsSeen(header.Run, header.Task, header.Attempt))
}
