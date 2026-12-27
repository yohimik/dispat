//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	ackRecoveryReplyLost = "the signed Ack reply was lost"
	ackRecoveryFeedLost  = "the local finality subscription ended"
	ackRecoveryPhase     = "inputs"
)

func TestWorkerAckKeepsItsPickupUntilExactFinality(t *testing.T) {
	ctx := t.Context()
	authority, err := OpenNodeSlotAuthority(ctx, nodeSlotsErrorsRoot(t), workerPickupTestNode, nodeSlotDurableWeight)
	require.NoError(t, err)
	canonical, persist, binding, spec := newChoreographyLedgerFixtureWithAuthority(t, authority.AuthorityID())
	claim := ChoreographyClaimProposal{ChoreographyRunBinding: binding, Task: spec.Task,
		Attempt: nodeSlotMinimumAttemptCount, Node: workerPickupTestNode, Branch: spec.Branch,
		ExpectedOID: spec.ReservationOID, InputsDigest: spec.InputsDigest,
		PickupID: NewChoreographyPickupID(), ProposalID: t.Name()}
	completeChoreographyFixtureClaim(t, persist, &claim)
	accepted, err := persist.PersistClaim(ctx, claim)
	require.NoError(t, err)
	require.True(t, accepted.Accepted)
	assignment, err := canonical.mailbox.VerifyAssignmentCarriers(ctx, accepted.AssignmentOID, workerPickupTestDocumentLimit)
	require.NoError(t, err)
	require.NotNil(t, assignment)
	w := &Worker{Node: claim.Node, Endpoint: canonical.endpoint, StateDir: t.TempDir(), NodeSlots: authority,
		Mailbox: canonical.mailbox, Cache: canonical.git, ReturnSigner: canonical.signer,
		Report: NodeReport{AuthorityID: authority.AuthorityID(),
			Limits: TransferLimits{MaxManifestBytes: workerPickupTestDocumentLimit}}}
	task := &claimedTask{assignment: *assignment, claimed: accepted.OID,
		tip: ChainTip{Branch: spec.Branch, OID: accepted.AssignmentOID, Kind: MessageAssignment}}
	bootstrap, err := canonical.mailbox.ReadChoreographyBootstrap(ctx, assignment.BootstrapOID,
		workerPickupTestDocumentLimit, workerPickupTestDocumentLimit)
	require.NoError(t, err)
	client := &returnRecoveryTaskWaiter{fakeWorkerReturn: &fakeWorkerReturn{}}
	channel := &workerReturnChannel{binding: claim.ChoreographyRunBinding, client: client,
		bootstrapOID: assignment.BootstrapOID, bootstrap: &bootstrap}
	lease, acquired, err := w.reserveNodeSlot(ctx, *assignment, channel, claim)
	require.NoError(t, err)
	require.True(t, acquired)
	task.slotLease = lease

	cancellation, err := persist.PersistCancel(ctx, ChoreographyCancellation{ChoreographyRunBinding: binding,
		Task: claim.Task, Branch: claim.Branch, Attempt: claim.Attempt, Node: claim.Node,
		AssignmentOID: task.tip.OID, ClaimOID: task.claimed,
		CancelReplyDeadlineUTC: time.Now().Add(time.Minute).UTC().Format(time.RFC3339)})
	require.NoError(t, err)
	cancelOID := cancellation.OID
	request := taskAckReturnRequest{Task: task, CancelOID: cancelOID, Phase: ackRecoveryPhase}
	_, err = w.returnTaskAck(ctx, request)
	require.ErrorContains(t, err, workerRuntimeTaskPreflightError)
	w.returnChannels = map[string]*workerReturnChannel{assignment.Run: channel}
	_, err = w.returnTaskAck(ctx, taskAckReturnRequest{Task: task})
	require.EqualError(t, err, workerReturnCancelIdentityError)

	var proposals []ChoreographyAckProposal
	var firstAck ChoreographyReceipt
	client.ack = func(proposal ChoreographyAckProposal) (ChoreographyReceipt, error) {
		proposals = append(proposals, proposal)
		require.Equal(t, cancelOID, proposal.CancelOID)
		require.Equal(t, task.tip.OID, proposal.AssignmentOID)
		require.Equal(t, ackRecoveryPhase, proposal.Phase)
		require.False(t, proposal.CommandStarted)
		if len(proposals) == 1 {
			firstAck, err = persist.PersistAck(ctx, proposal)
			require.NoError(t, err)
			require.True(t, firstAck.Accepted)
		}
		return ChoreographyReceipt{}, errors.New(ackRecoveryReplyLost)
	}
	client.lookup = func(query ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error) {
		last := proposals[len(proposals)-1]
		want, err := FormatAckReceiptQuery(last)
		require.NoError(t, err)
		require.Equal(t, want, query)
		return persist.LookupReceipt(ctx, query)
	}
	readErr := errors.New(ackRecoveryFeedLost)
	client.wait = func(task string, cursor ChoreographyEventCursor) (ChoreographyEvent, ChoreographyEventCursor, error) {
		require.Equal(t, assignment.Task, task)
		require.Equal(t, firstAck.Cursor, cursor)
		return ChoreographyEvent{}, ChoreographyEventCursor{}, readErr
	}
	_, err = w.returnTaskAck(ctx, request)
	require.ErrorIs(t, err, readErr)
	held, err := authority.Held(ctx)
	require.NoError(t, err)
	require.Equal(t, []NodeSlotLease{lease}, held)
	prior, found, err := w.readPickupState(lease.ID)
	require.NoError(t, err)
	require.True(t, found)
	require.NotEmpty(t, prior.PendingOID)
	require.NotEmpty(t, prior.ResultOID)

	terminal, err := persist.PersistDecision(ctx, ChoreographyDecision{ChoreographyRunBinding: binding,
		Task: claim.Task, Branch: claim.Branch, Attempt: claim.Attempt, Node: claim.Node, ResultOID: firstAck.OID})
	require.NoError(t, err)
	client.wait = func(task string, cursor ChoreographyEventCursor) (ChoreographyEvent, ChoreographyEventCursor, error) {
		require.Equal(t, assignment.Task, task)
		require.Equal(t, firstAck.Cursor, cursor)
		page, err := persist.ReadEvents(ctx, cursor, 1)
		require.NoError(t, err)
		require.Len(t, page.Events, 1)
		require.Equal(t, terminal, page.Events[0].TaskOID)
		return page.Events[0], page.Cursor, nil
	}
	offline := filepath.Join(t.TempDir(), compiledRecoveryOfflineSlots)
	require.NoError(t, os.Rename(authority.dir, offline))
	_, err = w.returnTaskAck(ctx, request)
	require.ErrorIs(t, err, os.ErrNotExist)
	require.False(t, task.slotSettled)
	require.NoError(t, os.Rename(offline, authority.dir))

	ack, err := w.returnTaskAck(ctx, request)
	require.NoError(t, err)
	require.Equal(t, firstAck.OID, ack)
	require.Equal(t, []ChoreographyAckProposal{proposals[0], proposals[0], proposals[0]}, proposals)
	after, found, err := w.readPickupState(lease.ID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, prior, after)
	outcome, err := w.pickupRemoteTip(ctx, after.OutcomeBranch)
	require.NoError(t, err)
	require.Equal(t, after.ResultOID, outcome)
	held, err = authority.Held(ctx)
	require.NoError(t, err)
	require.Empty(t, held)
	require.True(t, task.slotSettled)
}
