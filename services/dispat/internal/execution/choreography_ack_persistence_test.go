// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

func TestChoreographyCancellationPersistenceRequiresExactAcceptedClaim(t *testing.T) {
	f, persist, binding, spec := newChoreographyLedgerFixture(t)
	ctx := t.Context()
	claim := choreographyGitErrorsClaim(t, persist, spec)
	accepted, err := persist.PersistClaim(ctx, claim)
	require.NoError(t, err)
	head, err := persist.LedgerHead(ctx)
	require.NoError(t, err)
	cancel := ChoreographyCancellation{ChoreographyRunBinding: binding, Task: spec.Task, Branch: spec.Branch,
		Node: claim.Node, Attempt: claim.Attempt, ClaimOID: accepted.OID, AssignmentOID: accepted.AssignmentOID,
		CancelReplyDeadlineUTC: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339)}
	foreignSigner, err := NewSigner("different claim signing key")
	require.NoError(t, err)
	doc, err := json.Marshal(claim)
	require.NoError(t, err)
	foreignClaim, err := formatMessageCommit(ctx, f.git, foreignSigner, choreographyClaimKind,
		doc, []string{accepted.AssignmentOID}, nil)
	require.NoError(t, err)

	for _, test := range []struct {
		name, want string
		reject     RejectReason
		change     func(*ChoreographyCancellation)
	}{
		{name: "invalid reply deadline", want: choreographyGitInvalidCompiledCancellationError,
			change: func(c *ChoreographyCancellation) { c.CancelReplyDeadlineUTC = "next month" }},
		{name: "signed reservation is not an assignment", reject: ReasonChain,
			change: func(c *ChoreographyCancellation) { c.AssignmentOID = spec.ReservationOID }},
		{name: "assignment names another worker", want: choreographyGitCancellationAssignmentDiffersFromActiveAttemptError,
			change: func(c *ChoreographyCancellation) { c.Node = "other-node" }},
		{name: "claim does not descend from assignment", want: choreographyGitCancellationClaimIsNotDescendedFromOfferedAssignmentError,
			change: func(c *ChoreographyCancellation) { c.ClaimOID = spec.ReservationOID }},
		{name: "claim with exact parent is signed by a different key", reject: ReasonSignature,
			change: func(c *ChoreographyCancellation) { c.ClaimOID = foreignClaim }},
	} {
		t.Run(test.name, func(t *testing.T) {
			proposal := cancel
			test.change(&proposal)
			got, err := persist.PersistCancel(t.Context(), proposal)
			require.Error(t, err)
			if test.reject == "" {
				require.ErrorContains(t, err, test.want)
			} else {
				require.Equal(t, test.reject, RejectionReason(err))
			}
			require.Zero(t, got)
			require.Equal(t, accepted.OID, remoteChoreographyOID(t, f, spec.Branch))
			require.Equal(t, head.OID, remoteChoreographyOID(t, f, persist.opts.Ledger.Branch))
		})
	}

	got, err := persist.PersistCancel(ctx, cancel)
	require.NoError(t, err)
	require.NotEmpty(t, got.OID)
	require.Equal(t, cancel.CancelReplyDeadlineUTC, got.CancelReplyDeadlineUTC)
	page, err := persist.ReadEvents(ctx, head, 1)
	require.NoError(t, err)
	require.Len(t, page.Events, 1)
	require.Equal(t, ChoreographyCancelIssued, page.Events[0].Kind)
	require.Equal(t, accepted.OID, page.Events[0].PriorTaskOID)
	require.Equal(t, got.OID, remoteChoreographyOID(t, f, spec.Branch))
}

func TestChoreographyAckPersistenceRefusesDamagedCancellationAndAcceptsExactRetry(t *testing.T) {
	f, persist, _, binding, spec, _ := newCompiledCancellationFixture(t)
	ctx := t.Context()
	claim := choreographyGitErrorsClaim(t, persist, spec)
	accepted, err := persist.PersistClaim(ctx, claim)
	require.NoError(t, err)
	cancel, err := persist.PersistCancel(ctx, ChoreographyCancellation{ChoreographyRunBinding: binding,
		Task: spec.Task, Branch: spec.Branch, Node: claim.Node, Attempt: claim.Attempt,
		ClaimOID: accepted.OID, AssignmentOID: accepted.AssignmentOID,
		CancelReplyDeadlineUTC: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339)})
	require.NoError(t, err)
	head, err := persist.LedgerHead(ctx)
	require.NoError(t, err)
	ack := ChoreographyAckProposal{ChoreographyRunBinding: binding, Task: spec.Task, Branch: spec.Branch,
		Attempt: claim.Attempt, Node: claim.Node, AssignmentOID: accepted.AssignmentOID,
		CancelOID: cancel.OID, ProposalID: "exact-ack", Phase: PhaseAuthorizationWait}
	assertRefused := func(t *testing.T, got ChoreographyReceipt, current string) {
		t.Helper()
		require.Zero(t, got)
		require.Equal(t, current, remoteChoreographyOID(t, f, spec.Branch))
		require.Equal(t, head.OID, remoteChoreographyOID(t, f, persist.opts.Ledger.Branch))
	}

	t.Run("canonical cancellation listing fails", func(t *testing.T) {
		choreographyGitErrorsInstall(t, persist, choreographyGitErrorsListing, 0)
		got, err := persist.PersistAck(t.Context(), ack)
		require.EqualError(t, err, choreographyGitCancellationRefIsNotAtTheObservedCancelError)
		require.Zero(t, got)
		heads, err := f.git.ListRemoteHeads(t.Context(), f.endpoint, "refs/heads/"+spec.Branch)
		require.NoError(t, err)
		require.Equal(t, []gitx.RemoteHead{{Name: spec.Branch, OID: cancel.OID}}, heads)
	})
	t.Run("ack names a different assignment", func(t *testing.T) {
		bad := ack
		bad.AssignmentOID = spec.ReservationOID
		got, err := persist.PersistAck(t.Context(), bad)
		require.EqualError(t, err, choreographyGitCancellationDoesNotMatchAcknowledgementError)
		assertRefused(t, got, cancel.OID)
	})

	tree, err := f.mailbox.readTree(ctx, cancel.OID)
	require.NoError(t, err)
	document, err := f.mailbox.Read(ctx, ChainTip{Kind: tree.kind, document: tree.document, signature: tree.signature}, returnReplyLimit)
	require.NoError(t, err)
	var withdrawal Withdrawal
	require.NoError(t, json.Unmarshal(document, &withdrawal))
	foreignSigner, err := NewSigner("different cancellation signing key")
	require.NoError(t, err)
	unknownClaim := withdrawal
	unknownClaim.Tip = spec.ReservationOID
	mismatchedTip, err := json.Marshal(unknownClaim)
	require.NoError(t, err)
	for _, test := range []struct {
		name, want string
		kind       MessageKind
		signer     *Signer
		document   []byte
		reject     RejectReason
	}{
		{name: "canonical object is of the wrong kind", kind: MessageAck, signer: f.signer, document: document,
			want: choreographyGitExpectedASignedCancellationError},
		{name: "cancellation is signed by a different key", kind: MessageCancel, signer: foreignSigner, document: document, reject: ReasonSignature},
		{name: "signed cancellation names a reservation as its claim", kind: MessageCancel, signer: f.signer, document: mismatchedTip, reject: ReasonChain},
	} {
		t.Run(test.name, func(t *testing.T) {
			oid, err := formatMessageCommit(t.Context(), f.git, test.signer, test.kind, test.document,
				[]string{accepted.OID}, nil)
			require.NoError(t, err)
			require.NoError(t, f.git.PushAtomicAdvances(t.Context(), f.endpoint, []gitx.BranchAdvance{
				{Branch: spec.Branch, ExpectedOld: cancel.OID, OID: oid},
			}))
			t.Cleanup(func() {
				require.NoError(t, f.git.PushAtomicAdvances(ctx, f.endpoint, []gitx.BranchAdvance{
					{Branch: spec.Branch, ExpectedOld: oid, OID: cancel.OID},
				}))
			})
			bad := ack
			bad.CancelOID = oid
			got, err := persist.PersistAck(t.Context(), bad)
			require.Error(t, err)
			if test.reject == "" {
				require.ErrorContains(t, err, test.want)
			} else {
				require.Equal(t, test.reject, RejectionReason(err))
			}
			assertRefused(t, got, oid)
		})
	}

	signed, err := persist.PersistAck(ctx, ack)
	require.NoError(t, err)
	require.True(t, signed.Accepted)
	require.Equal(t, signed.OID, remoteChoreographyOID(t, f, spec.Branch))
	decision := ChoreographyDecision{ChoreographyRunBinding: binding, Task: spec.Task, Branch: spec.Branch,
		Attempt: claim.Attempt, Node: claim.Node, ResultOID: signed.OID}
	invalid := decision
	invalid.Succeeded = true
	oid, err := persist.PersistDecision(ctx, invalid)
	require.EqualError(t, err, choreographyGitSuccessfulDecisionHasNoResultOutputError)
	require.Empty(t, oid)
	require.Equal(t, signed.OID, remoteChoreographyOID(t, f, spec.Branch))
	require.Equal(t, signed.Cursor.OID, remoteChoreographyOID(t, f, persist.opts.Ledger.Branch))
	oid, err = persist.PersistDecision(ctx, decision)
	require.NoError(t, err)
	require.Equal(t, oid, remoteChoreographyOID(t, f, spec.Branch))
	page, err := persist.ReadEvents(ctx, head, 2)
	require.NoError(t, err)
	require.Len(t, page.Events, 2)
	require.Equal(t, ChoreographyAckAccepted, page.Events[0].Kind)
	require.Equal(t, ChoreographyTerminal, page.Events[1].Kind)
	require.Equal(t, signed.OID, page.Events[1].ResultReceiptOID)
}
