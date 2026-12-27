// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const pickupEvidenceBytes = 1 << 20
const pickupEvidenceNode = "node-a"

type pickupEvidenceFault struct {
	claimKind    MessageKind
	pendingKind  MessageKind
	outcomeKind  MessageKind
	foreignKind  MessageKind
	rewriteClaim func(ChoreographyClaimProposal) any
	rewriteState func(Pending) any
	pendingFork  bool
	outcomeFork  bool
	limit        int64
}

func signedPickupEvidence(t *testing.T, mode string, fault pickupEvidenceFault) (*GitMailbox, ChoreographyPickupResultProof) {
	t.Helper()
	const (
		claimID             = "cold-pickup-claim"
		interpretedAttempts = 2
	)
	maxAttempts := choreographyAttemptPolicyLegacyUnspecified
	if mode == bootstrapInterpretationModeName {
		maxAttempts = interpretedAttempts
	}
	fixture, persist, binding, spec := newChoreographyLedgerFixtureWithSettings(t,
		choreographyLedgerFixtureSettings{AuthorityID: "0123456789abcdef0123456789abcdef",
			AdmissionSeconds: choreographyTestAdmissionSeconds, Mode: mode, MaxAttempts: maxAttempts})
	broker, err := RecoverFirstNodeBroker(t.Context(), choreographyFixtureBrokerOptions(persist))
	require.NoError(t, err)
	identity := ChoreographyPickupIdentity{Run: binding.Run, Task: spec.Task,
		Node: pickupEvidenceNode, PickupID: newChoreographyPickupIDForMode(mode), Mode: mode}
	claim := ChoreographyClaimProposal{ChoreographyRunBinding: binding, Task: spec.Task,
		Attempt: choreographyGitFirstAttempt, Node: identity.Node, Branch: spec.Branch,
		ExpectedOID: spec.ReservationOID, InputsDigest: spec.InputsDigest, PickupID: identity.PickupID, ProposalID: claimID}
	completeChoreographyFixtureClaim(t, persist, &claim)
	accepted, err := broker.AcceptClaim(t.Context(), claim)
	require.NoError(t, err)
	require.True(t, accepted.Accepted)
	foreign, err := NewSigner(retainedEvidenceSecret)
	require.NoError(t, err)
	write := func(kind MessageKind, body any, parent string) string {
		signer := fixture.signer
		if kind == fault.foreignKind {
			signer = foreign
		}
		return writeRetainedEvidence(t, fixture, signer, kind, body, parent)
	}
	claimOID := accepted.OID
	if fault.rewriteClaim != nil {
		kind := choreographyClaimKind
		if fault.claimKind != "" {
			kind = fault.claimKind
		}
		claimOID = write(kind, fault.rewriteClaim(claim), accepted.AssignmentOID)
	}

	pendingBranch, err := FormatChoreographyPendingBranch(identity)
	require.NoError(t, err)
	outcomeBranch, err := FormatChoreographyOutcomeBranch(identity, StatusSucceeded)
	require.NoError(t, err)
	header := Header{Protocol: ChoreographyProtocolVersion, Kind: spec.Kind,
		Run: binding.Run, Generation: binding.Generation, PlanDigest: binding.PlanDigest,
		Task: spec.Task, Attempt: claim.Attempt, Node: claim.Node, Branch: pendingBranch}
	if mode == bootstrapInterpretationModeName {
		issuedAt, err := interpretedPickupTime(identity.PickupID)
		require.NoError(t, err)
		header.IssuedAt = issuedAt.Format(time.RFC3339Nano)
	}
	pending := Pending{Header: header, TaskBranch: spec.Branch, PickupID: identity.PickupID,
		ClaimOID: claimOID, AssignmentOID: accepted.AssignmentOID, GraphDigest: binding.GraphDigest,
		GraphRootOID: claim.GraphRootOID, InputsDigest: claim.InputsDigest,
		MembershipEpochOID: claim.MembershipEpochOID, CapacityAuthorityID: claim.CapacityAuthorityID,
		LeaseIntentID: claim.LeaseIntentID, LeaseWeight: claim.LeaseWeight}
	var pendingBody any = pending
	if fault.rewriteState != nil {
		pendingBody = fault.rewriteState(pending)
	}
	pendingParent, pendingKind := claimOID, MessagePending
	if fault.pendingFork {
		pendingParent = spec.ReservationOID
	}
	if fault.pendingKind != "" {
		pendingKind = fault.pendingKind
	}
	pendingOID := write(pendingKind, pendingBody, pendingParent)
	result := Result{Header: header, Assignment: claimOID, Status: StatusSucceeded, PickupID: identity.PickupID,
		PendingBranch: pendingBranch, PendingOID: pendingOID, OutcomeBranch: outcomeBranch}
	result.Branch = spec.Branch
	outcomeParent, outcomeKind := pendingOID, MessageResult
	if fault.outcomeFork {
		outcomeParent = claimOID
	}
	if fault.outcomeKind != "" {
		outcomeKind = fault.outcomeKind
	}
	resultOID := write(outcomeKind, result, outcomeParent)
	require.NoError(t, fixture.git.PushCreate(t.Context(), fixture.endpoint, pendingOID, pendingBranch))
	require.NoError(t, fixture.git.PushCreate(t.Context(), fixture.endpoint, resultOID, outcomeBranch))
	cold := fixture.second(t)
	require.NoError(t, cold.git.FetchRefs(t.Context(), fixture.endpoint, []string{pendingBranch, outcomeBranch}))
	limit := int64(pickupEvidenceBytes)
	if fault.limit > 0 {
		limit = fault.limit
	}
	proposal := ChoreographyResultProposal{ChoreographyRunBinding: binding, Task: spec.Task, Attempt: claim.Attempt,
		Node: claim.Node, Branch: spec.Branch, ClaimOID: claimOID, InputsDigest: claim.InputsDigest,
		PickupID: identity.PickupID, PendingBranch: pendingBranch, PendingOID: pendingOID,
		OutcomeBranch: outcomeBranch, ResultDigest: resultOID}
	return cold.mailbox, ChoreographyPickupResultProof{Proposal: proposal, Result: result, Mode: mode, MaxDocumentBytes: limit}
}

func TestColdPickupProofRefusesIncoherentSignedRefs(t *testing.T) {
	const (
		foreignLease = "another-lease"
		smallLimit   = 1
		foreignTime  = "2026-01-01T00:00:00Z"
	)
	for _, row := range []struct {
		name   string
		mode   string
		fault  pickupEvidenceFault
		want   string
		reject RejectReason
	}{
		{name: "exact compiled proof"},
		{name: "outcome carries another kind", fault: pickupEvidenceFault{outcomeKind: MessageAck}, want: choreographyPickupProofOutcomeDocumentError},
		{name: "pending signed by another key", fault: pickupEvidenceFault{foreignKind: MessagePending}, reject: ReasonSignature},
		{name: "claim signed by another key", fault: pickupEvidenceFault{foreignKind: choreographyClaimKind, rewriteClaim: func(c ChoreographyClaimProposal) any { return c }}, reject: ReasonSignature},
		{name: "outcome exceeds the document limit", fault: pickupEvidenceFault{limit: smallLimit}, reject: ReasonOversize},
		{name: "pending fork omits the accepted claim", fault: pickupEvidenceFault{pendingFork: true}, want: choreographyPickupProofPendingChainError},
		{name: "outcome fork skips its pending", fault: pickupEvidenceFault{outcomeFork: true}, want: choreographyPickupProofOutcomeChainError},
		{name: "pending parent carries no claim", fault: pickupEvidenceFault{claimKind: MessageAck,
			rewriteClaim: func(c ChoreographyClaimProposal) any { return c }}, want: choreographyPickupProofClaimError},
		{name: "claim document no longer decodes", fault: pickupEvidenceFault{
			rewriteClaim: func(ChoreographyClaimProposal) any { return json.RawMessage(`[]`) }}, want: "cannot unmarshal"},
		{name: "pending commit carries another kind", fault: pickupEvidenceFault{pendingKind: MessageAck}, want: choreographyPickupProofPendingDocumentError},
		{name: "pending document no longer decodes", fault: pickupEvidenceFault{
			rewriteState: func(Pending) any { return json.RawMessage(`[]`) }}, want: "cannot unmarshal"},
		{name: "pending names another durable lease", fault: pickupEvidenceFault{
			rewriteState: func(p Pending) any { p.LeaseIntentID = foreignLease; return p }}, want: choreographyPickupProofPendingIdentityError},
		{name: "exact interpreted proof", mode: bootstrapInterpretationModeName},
		{name: "interpreted pending time differs from the pickup ID", mode: bootstrapInterpretationModeName, fault: pickupEvidenceFault{
			rewriteState: func(p Pending) any { p.IssuedAt = foreignTime; return p }}, want: choreographyPickupProofPendingIdentityError},
	} {
		t.Run(row.name, func(t *testing.T) {
			mode := row.mode
			if mode == "" {
				mode = bootstrapCompilationModeName
			}
			mailbox, proof := signedPickupEvidence(t, mode, row.fault)
			err := mailbox.VerifyChoreographyPickupResult(t.Context(), proof)
			if row.reject != ReasonAccepted {
				require.Equal(t, row.reject, RejectionReason(err), "%v", err)
			} else if row.want != "" {
				require.ErrorContains(t, err, row.want)
			} else {
				require.NoError(t, err)
				proof.Result.Status = "not-an-outcome"
				require.EqualError(t, mailbox.VerifyChoreographyPickupResult(t.Context(), proof), choreographyPickupOutcomeStatusError)
			}
		})
	}
}
