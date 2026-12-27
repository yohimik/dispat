// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResultTransferRetainsClaimWhenPackCannotBeReadOrImported(t *testing.T) {
	f, persist, binding, spec := newChoreographyLedgerFixture(t)
	ctx := t.Context()
	claim := choreographyGitErrorsClaim(t, persist, spec)
	accepted, err := persist.PersistClaim(ctx, claim)
	require.NoError(t, err)
	require.True(t, accepted.Accepted)
	worker := f.second(t)
	document, err := json.Marshal(Result{Header: Header{Protocol: ChoreographyProtocolVersion, Kind: spec.Kind,
		Run: binding.Run, Generation: binding.Generation, PlanDigest: binding.PlanDigest,
		Task: spec.Task, Attempt: claim.Attempt, Node: claim.Node, Branch: spec.Branch},
		Assignment: accepted.OID, Status: StatusSucceeded})
	require.NoError(t, err)
	oid, err := formatMessageCommit(ctx, worker.git, worker.signer, MessageResult, document, nil, nil)
	require.NoError(t, err)
	proposal := ChoreographyResultProposal{ChoreographyRunBinding: binding, Task: spec.Task,
		Attempt: claim.Attempt, Node: claim.Node, Branch: spec.Branch,
		ClaimOID: accepted.OID, InputsDigest: claim.InputsDigest, ProposalID: "recover-pack", ResultDigest: oid}

	path := filepath.Join(t.TempDir(), "result.pack")
	exact, err := os.Create(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = exact.Close() })
	require.NoError(t, worker.git.ExportCommitPack(ctx, oid, exact))
	exactProposal, err := PrepareChoreographyResult(ctx, proposal, exact, persist.opts.MaxPackBytes)
	require.NoError(t, err)
	writeOnly, err := os.OpenFile(path, os.O_WRONLY, 0)
	require.NoError(t, err)
	t.Cleanup(func() { _ = writeOnly.Close() })

	invalidPack, err := os.Create(filepath.Join(t.TempDir(), "invalid.pack"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = invalidPack.Close() })
	_, err = invalidPack.WriteString("an authenticated transfer of unusable contents")
	require.NoError(t, err)
	invalidPackProposal, err := PrepareChoreographyResult(ctx, proposal, invalidPack, persist.opts.MaxPackBytes)
	require.NoError(t, err)
	unsignedLength := exactProposal
	unsignedLength.PayloadBytes = persist.opts.MaxPackBytes + 1

	for _, test := range []struct {
		name, want string
		p          ChoreographyResultProposal
		payload    *os.File
	}{
		{name: "transfer exceeds signed size limit", want: choreographyProtocolResultIncompleteError, p: unsignedLength, payload: exact},
		{name: "transfer can rewind but cannot read", want: "result pack differs from signed transfer identity", p: exactProposal, payload: writeOnly},
		{name: "signed bytes cannot be unpacked", want: "importing result pack", p: invalidPackProposal, payload: invalidPack},
	} {
		t.Run(test.name, func(t *testing.T) {
			receipt, err := persist.PersistResult(t.Context(), test.p, test.payload)
			require.ErrorContains(t, err, test.want)
			require.Zero(t, receipt)
			require.Equal(t, accepted.OID, remoteChoreographyOID(t, f, spec.Branch))
			require.Equal(t, accepted.Cursor.OID, remoteChoreographyOID(t, f, persist.opts.Ledger.Branch))
		})
	}
	query, err := FormatResultReceiptQuery(exactProposal)
	require.NoError(t, err)
	receipt, found, err := persist.LookupReceipt(ctx, query)
	require.NoError(t, err)
	require.False(t, found)
	require.Zero(t, receipt)

	receipt, err = persist.PersistResult(ctx, exactProposal, exact)
	require.NoError(t, err)
	require.True(t, receipt.Accepted)
	require.Equal(t, receipt.OID, remoteChoreographyOID(t, f, spec.Branch))
	require.Equal(t, receipt.Cursor.OID, remoteChoreographyOID(t, f, persist.opts.Ledger.Branch))
	retained, found, err := persist.LookupReceipt(ctx, query)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, receipt, retained)
}

func TestRetainedResultFinalityChecksTheAcceptedClaimAndResultCarriers(t *testing.T) {
	f, persist, binding, spec := newChoreographyLedgerFixture(t)
	ctx := t.Context()
	claim := choreographyGitErrorsClaim(t, persist, spec)
	accepted, err := persist.PersistClaim(ctx, claim)
	require.NoError(t, err)
	require.True(t, accepted.Accepted)
	var exactClaim ChoreographyClaimProposal
	readRetainedEvidence(t, f.mailbox, accepted.OID, choreographyClaimKind, &exactClaim)
	worker := f.second(t)
	rawResult := writeRetainedEvidence(t, worker, worker.signer, MessageResult, Result{
		Header: Header{Protocol: ChoreographyProtocolVersion, Kind: spec.Kind, Run: binding.Run,
			Generation: binding.Generation, PlanDigest: binding.PlanDigest, Task: spec.Task,
			Attempt: claim.Attempt, Node: claim.Node, Branch: spec.Branch},
		Assignment: accepted.OID, Status: StatusSucceeded})
	pack, err := os.Create(filepath.Join(t.TempDir(), "result.pack"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = pack.Close() })
	require.NoError(t, worker.git.ExportCommitPack(ctx, rawResult, pack))
	proposal, err := PrepareChoreographyResult(ctx, ChoreographyResultProposal{
		ChoreographyRunBinding: binding, Task: spec.Task, Attempt: claim.Attempt,
		Node: claim.Node, Branch: spec.Branch, ClaimOID: accepted.OID, InputsDigest: claim.InputsDigest,
		ProposalID: "finality-result", ResultDigest: rawResult}, pack, persist.opts.MaxPackBytes)
	require.NoError(t, err)
	result, err := persist.PersistResult(ctx, proposal, pack)
	require.NoError(t, err)
	require.True(t, result.Accepted)
	decision := ChoreographyDecision{ChoreographyRunBinding: binding, Task: spec.Task, Branch: spec.Branch,
		Node: claim.Node, Attempt: claim.Attempt, ResultOID: result.OID, Succeeded: true}
	_, err = persist.PersistDecision(ctx, decision)
	require.NoError(t, err)
	cold := coldNativeFinalityFeed(t, f, persist.opts)
	page, err := cold.ReadEvents(ctx, result.Cursor, 1)
	require.NoError(t, err)
	require.Len(t, page.Events, 1)
	term := page.Events[0]
	proof := ChoreographyAttemptFinalityProof{Event: term, ReceiptOID: result.OID,
		ClaimOID: accepted.OID, AssignmentOID: accepted.AssignmentOID}
	locator := NodeSlotNativeRecoveryLocator{Binding: binding, CanonicalEndpoint: f.endpoint,
		BootstrapOID: persist.opts.BootstrapOID, LedgerRootOID: persist.opts.Ledger.OID,
		TaskBranch: spec.Branch, ReservationOID: spec.ReservationOID, Kind: spec.Kind, Node: claim.Node}
	require.NoError(t, cold.VerifyAttemptFinality(ctx, proof))
	require.NoError(t, cold.VerifyNativeTaskFinality(ctx, spec.Task, locator, term))

	var assignment Assignment
	readRetainedEvidence(t, f.mailbox, accepted.AssignmentOID, MessageAssignment, &assignment)
	foreign, err := NewSigner("different retained result signer")
	require.NoError(t, err)
	for _, test := range []struct {
		name       string
		signer     *Signer
		claim      func(*ChoreographyClaimProposal)
		assignment func(*Assignment)
		want       RejectReason
	}{
		{name: "claim signer differs", signer: foreign, want: ReasonSignature},
		{name: "claim names another node", claim: func(c *ChoreographyClaimProposal) { c.Node = "other-node" }, want: ReasonChain},
		{name: "claim names another predecessor", claim: func(c *ChoreographyClaimProposal) { c.ExpectedOID = persist.opts.GraphRootOID }, want: ReasonChain},
		{name: "assignment names another compiled graph", assignment: func(a *Assignment) { a.GraphRootOID = persist.opts.BootstrapOID }, want: ReasonChain},
	} {
		t.Run(test.name, func(t *testing.T) {
			mailbox := cold.reader.opts.Mailbox
			claim, assigned := exactClaim, assignment
			if test.claim != nil {
				test.claim(&claim)
			}
			if test.assignment != nil {
				test.assignment(&assigned)
			}
			candidate := proof
			assignmentOID, err := mailbox.PrepareAssignmentOnReservation(ctx, &assigned, spec.ReservationOID)
			require.NoError(t, err)
			candidate.AssignmentOID = assignmentOID
			signer := f.signer
			if test.signer != nil {
				signer = test.signer
			}
			document, err := json.Marshal(claim)
			require.NoError(t, err)
			candidate.ClaimOID, err = formatMessageCommit(ctx, mailbox.plumbing, signer, choreographyClaimKind, document, []string{assignmentOID}, nil)
			require.NoError(t, err)
			err = cold.VerifyAttemptFinality(ctx, candidate)
			require.Equal(t, test.want, RejectionReason(err), "%v", err)
			require.NoError(t, cold.VerifyAttemptFinality(ctx, proof))
		})
	}

	t.Run("ledger replay rejects a signed result receipt missing its output parent", func(t *testing.T) {
		candidateReceipt := writeRetainedEvidence(t, f, f.signer, choreographyResultKind, proposal, accepted.OID)
		changedDecision := decision
		changedDecision.ResultOID = candidateReceipt
		candidateDecision := writeRetainedEvidence(t, f, f.signer, choreographyDecisionKind, changedDecision, candidateReceipt)
		candidate := term
		candidate.TaskOID, candidate.ResultReceiptOID, candidate.LedgerOID = candidateDecision, candidateReceipt, ""
		record := choreographyLedgerRecord{ChoreographyRunBinding: binding, Sequence: candidate.Sequence,
			Event: &candidate, Node: candidate.Node, Budget: candidate.Budget, CapacityDelta: -spec.Weight}
		head := writeRetainedEvidence(t, f, f.signer, choreographyLedgerKind, record, result.Cursor.OID, candidateDecision)
		require.NoError(t, f.git.PushAdvance(ctx, f.endpoint, head, persist.opts.Ledger.Branch, term.LedgerOID))
		t.Cleanup(func() {
			require.NoError(t, f.git.PushAdvance(ctx, f.endpoint, term.LedgerOID, persist.opts.Ledger.Branch, head))
		})
		newCold := coldNativeFinalityFeed(t, f, persist.opts)
		page, err := newCold.ReadEvents(ctx, result.Cursor, 1)
		require.Equal(t, ReasonChain, RejectionReason(err), "%v", err)
		require.Zero(t, page)
	})
}
