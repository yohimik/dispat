// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	coldRetryNode          = "node-a"
	coldRetryFirstAttempt  = 1
	coldRetryNextAttempt   = 2
	coldRetryDocumentBytes = 1 << 20
)

type coldRetryFixture struct {
	mailbox       *mailboxFixture
	persist       *GitChoreographyPersist
	spec          ChoreographyTaskSpec
	retryHead     ChoreographyEventCursor
	decisionOID   string
	settledAckOID string
}

func newColdRetryFixture(t *testing.T) coldRetryFixture {
	t.Helper()
	const (
		claimID = "cold-retry-claim"
		ackID   = "cold-retry-ack"
	)
	mailbox, persist, broker, binding, spec, offered := newCompiledCancellationFixture(t)
	claim := ChoreographyClaimProposal{ChoreographyRunBinding: binding, Task: spec.Task,
		Attempt: coldRetryFirstAttempt, Node: coldRetryNode, Branch: spec.Branch,
		ExpectedOID: offered.AssignmentOID, InputsDigest: spec.InputsDigest,
		PickupID: NewChoreographyPickupID(), ProposalID: claimID}
	completeChoreographyFixtureClaim(t, persist, &claim)
	accepted, err := broker.AcceptClaim(t.Context(), claim)
	require.NoError(t, err)
	cancel, err := broker.CancelClaim(t.Context(), ChoreographyCancellation{
		ChoreographyRunBinding: binding, Task: spec.Task, Branch: spec.Branch,
		Attempt: claim.Attempt, Node: claim.Node, AssignmentOID: accepted.AssignmentOID, ClaimOID: accepted.OID})
	require.NoError(t, err)
	ack, err := broker.AcceptAck(t.Context(), ChoreographyAckProposal{
		ChoreographyRunBinding: binding, Task: spec.Task, Branch: spec.Branch,
		Attempt: claim.Attempt, Node: claim.Node, AssignmentOID: accepted.AssignmentOID,
		CancelOID: cancel, Phase: PhaseAuthorizationWait, ProposalID: ackID})
	require.NoError(t, err)
	require.NoError(t, broker.DecideAttempt(t.Context(), ChoreographyDecision{
		ChoreographyRunBinding: binding, Task: spec.Task, Branch: spec.Branch,
		Attempt: claim.Attempt, Node: claim.Node, ResultOID: ack.OID, Retry: true}))
	head, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)
	return coldRetryFixture{mailbox: mailbox, persist: persist, spec: spec,
		retryHead: head, decisionOID: remoteChoreographyOID(t, mailbox, spec.Branch), settledAckOID: ack.OID}
}

func TestColdCarriedRetryAssignmentAuthenticatesFirstParentHistory(t *testing.T) {
	const (
		anotherTask = "another-build"
		packageName = "consumer"
		provider    = "provider"
		otherSecret = "other-cold-retry-signer"
		fetchBranch = "dispat-cold-carrier-fixture"
		issuedAt    = "2026-01-01T00:00:00Z"
	)
	f := newColdRetryFixture(t)
	mailbox, opts := f.mailbox.mailbox, f.persist.opts
	decision := ChoreographyDecision{ChoreographyRunBinding: opts.Binding,
		Task: f.spec.Task, Branch: f.spec.Branch, Attempt: coldRetryFirstAttempt,
		Node: coldRetryNode, ResultOID: f.settledAckOID, Retry: true}
	assignment := &Assignment{Header: Header{Protocol: ChoreographyProtocolVersion,
		Kind: f.spec.Kind, Run: decision.Run, Generation: decision.Generation, PlanDigest: decision.PlanDigest,
		Task: decision.Task, Attempt: coldRetryNextAttempt, Node: decision.Node, Branch: decision.Branch,
		IssuedAt: issuedAt}, BootstrapOID: opts.BootstrapOID, GraphRootOID: opts.GraphRootOID,
		GraphDigest: decision.GraphDigest, Weight: f.spec.Weight}
	decisionDocument, err := json.Marshal(decision)
	require.NoError(t, err)
	blockedDocument, err := json.Marshal(ChoreographyBlockedOutcome{ChoreographyRunBinding: opts.Binding,
		Task: f.spec.Task, Attempt: coldRetryFirstAttempt, ExpectedOID: f.settledAckOID,
		Package: packageName, BlockedBy: provider, PackageOutcome: choreographyGitOutcomeSkipped})
	require.NoError(t, err)
	foreignDecision := decision
	foreignDecision.Task = anotherTask
	foreignDocument, err := json.Marshal(foreignDecision)
	require.NoError(t, err)
	foreignSigner, err := NewSigner(otherSecret)
	require.NoError(t, err)

	for _, row := range []struct {
		name     string
		kind     MessageKind
		document []byte
		parents  []string
		signer   *Signer
		want     RejectReason
	}{
		{name: "exact retained retry", want: ReasonAccepted},
		{name: "signed state cannot reopen a blocked task", kind: choreographyBlockedKind,
			document: blockedDocument, parents: []string{f.settledAckOID}, signer: f.mailbox.signer, want: ReasonChain},
		{name: "retry decision names another task", kind: choreographyDecisionKind,
			document: foreignDocument, parents: []string{f.settledAckOID}, signer: f.mailbox.signer, want: ReasonChain},
		{name: "retry decision signed by a different key", kind: choreographyDecisionKind,
			document: decisionDocument, parents: []string{f.settledAckOID}, signer: foreignSigner, want: ReasonSignature},
		{name: "retry decision detached from its reservation", kind: choreographyDecisionKind,
			document: decisionDocument, signer: f.mailbox.signer, want: ReasonChain},
	} {
		t.Run(row.name, func(t *testing.T) {
			before := f.decisionOID
			if row.kind != "" {
				oid, err := formatMessageCommit(t.Context(), f.mailbox.git, row.signer, row.kind, row.document, row.parents, nil)
				require.NoError(t, err)
				before = oid
			}
			oid, err := mailbox.PrepareAssignmentOnReservation(t.Context(), assignment, before)
			require.NoError(t, err)
			// Transfer the test state to a fresh store without moving the real task ref.
			branch := fetchBranch + FormatRunID()
			_, err = mailbox.Offer(t.Context(), branch, oid)
			require.NoError(t, err)
			cold := f.mailbox.second(t).mailbox
			head, err := cold.Reread(t.Context(), branch)
			require.NoError(t, err)
			view, err := cold.OpenCarriedAssignment(t.Context(), head.OID, coldRetryDocumentBytes)
			if row.want == ReasonAccepted {
				require.NoError(t, err)
				require.Equal(t, *assignment, view.Assignment)
				return
			}
			require.Equal(t, row.want, RejectionReason(err), "%v", err)
			require.Nil(t, view)
		})
	}
}

func TestColdReceiptLookupFencesOnlyNextAttemptOfSignedRetry(t *testing.T) {
	const delayedClaimID = "claim-bound-before-stop"
	f := newColdRetryFixture(t)
	stopped, err := f.persist.StopClaims(t.Context())
	require.NoError(t, err)
	opts := f.persist.opts
	opts.Mailbox = f.mailbox.second(t).mailbox
	cold, err := NewGitChoreographyPersist(opts)
	require.NoError(t, err)
	claim := ChoreographyClaimProposal{ChoreographyRunBinding: opts.Binding,
		Task: f.spec.Task, Attempt: coldRetryNextAttempt, Branch: f.spec.Branch, Node: coldRetryNode,
		GraphRootOID: opts.GraphRootOID, ExpectedOID: f.decisionOID,
		ExpectedLedgerOID: f.retryHead.OID, ProposalID: delayedClaimID}
	query, err := FormatClaimReceiptQuery(claim)
	require.NoError(t, err)
	receipt, found, err := cold.LookupReceipt(t.Context(), query)
	require.NoError(t, err)
	require.True(t, found)
	require.True(t, receipt.Refused)
	require.Equal(t, ChoreographyRefusalStale, receipt.RefusalReason)
	require.Equal(t, f.decisionOID, receipt.OID)
	require.Equal(t, stopped.OID, receipt.FenceOID)
	require.Equal(t, stopped.Sequence, receipt.FenceSequence)

	t.Run("retry decision belongs to the previous attempt", func(t *testing.T) {
		wrong := claim
		wrong.Attempt = coldRetryFirstAttempt
		query, err := FormatClaimReceiptQuery(wrong)
		require.NoError(t, err)
		receipt, found, err := cold.LookupReceipt(t.Context(), query)
		require.EqualError(t, err, choreographyGitStaleClaimNamesAnotherSignedRetryDecisionError)
		require.False(t, found)
		require.Empty(t, receipt)
	})
	t.Run("original reservation grants only attempt one", func(t *testing.T) {
		wrong := claim
		wrong.ExpectedOID = f.spec.ReservationOID
		query, err := FormatClaimReceiptQuery(wrong)
		require.NoError(t, err)
		receipt, found, err := cold.LookupReceipt(t.Context(), query)
		require.EqualError(t, err, fmt.Sprintf(choreographyGitStaleClaimAttemptCountNamesAttemptOneReservationErrorFormat, wrong.Attempt))
		require.False(t, found)
		require.Empty(t, receipt)
	})
}

func TestColdReceiptLookupRejectsUnrecordedCopyOfAcceptedClaim(t *testing.T) {
	fixture, persist, _, spec := newChoreographyLedgerFixture(t)
	claim := choreographyGitErrorsClaim(t, persist, spec)
	accepted, err := persist.PersistClaim(t.Context(), claim)
	require.NoError(t, err)
	require.True(t, accepted.Accepted)
	query, err := FormatClaimReceiptQuery(claim)
	require.NoError(t, err)
	opts := persist.opts
	opts.Mailbox = fixture.second(t).mailbox
	cold, err := NewGitChoreographyPersist(opts)
	require.NoError(t, err)
	recovered, found, err := cold.LookupReceipt(t.Context(), query)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, accepted, recovered)

	// The signed claim bytes still match the proposal, but the live task
	// ref now names a copy without the assignment parent the ledger accepted.
	document, err := readChoreographyFinalityDocument(t.Context(), choreographyFinalityDocumentQuery{
		Mailbox: fixture.mailbox, OID: accepted.OID, Kind: choreographyClaimKind, MaxBytes: coldRetryDocumentBytes})
	require.NoError(t, err)
	copyOID, err := fixture.mailbox.commitMessage(t.Context(), choreographyClaimKind,
		document, []string{spec.ReservationOID}, nil)
	require.NoError(t, err)
	require.NoError(t, fixture.git.PushAdvance(t.Context(), fixture.endpoint, copyOID, spec.Branch, accepted.OID))

	receipt, found, err := cold.LookupReceipt(t.Context(), query)
	require.EqualError(t, err, choreographyGitAcceptedProposalIdentityDiffersError)
	require.False(t, found)
	require.Empty(t, receipt)
}
