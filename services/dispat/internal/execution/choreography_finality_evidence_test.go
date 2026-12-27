// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const retainedEvidenceSecret = "different-evidence-key"

func readRetainedEvidence(t *testing.T, mailbox *GitMailbox, oid string, kind MessageKind, value any) {
	t.Helper()
	document, err := readChoreographyFinalityDocument(t.Context(), choreographyFinalityDocumentQuery{
		Mailbox: mailbox, OID: oid, Kind: kind, MaxBytes: pickupEvidenceBytes})
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(document, value))
}

func writeRetainedEvidence(t *testing.T, fixture *mailboxFixture, signer *Signer, kind MessageKind, document any, parents ...string) string {
	t.Helper()
	data, err := json.Marshal(document)
	require.NoError(t, err)
	oid, err := formatMessageCommit(t.Context(), fixture.git, signer, kind, data, parents, nil)
	require.NoError(t, err)
	return oid
}

type retainedAckEvidenceEdit struct {
	decision     func(*ChoreographyDecision)
	ack          func(*Ack)
	cancel       func(*Withdrawal)
	decisionKind MessageKind
	receiptKind  MessageKind
	foreignKind  MessageKind
	mergeAck     bool
	mergeCancel  bool
}

type retainedAckEvidenceFixture struct {
	mailbox       *mailboxFixture
	persist       *GitChoreographyPersist
	spec          ChoreographyTaskSpec
	head          ChoreographyEventCursor
	decisionOID   string
	settledAckOID string
}

func newRetainedAckEvidenceFixture(t *testing.T) retainedAckEvidenceFixture {
	t.Helper()
	const (
		claimID = "retained-evidence-claim"
		ackID   = "retained-evidence-ack"
	)
	mailbox, persist, broker, binding, spec, offered := newCompiledCancellationFixture(t)
	claim := ChoreographyClaimProposal{ChoreographyRunBinding: binding, Task: spec.Task,
		Attempt: choreographyGitFirstAttempt, Node: pickupEvidenceNode, Branch: spec.Branch,
		ExpectedOID: offered.AssignmentOID, InputsDigest: spec.InputsDigest,
		PickupID: NewChoreographyPickupID(), ProposalID: claimID}
	completeChoreographyFixtureClaim(t, persist, &claim)
	accepted, err := broker.AcceptClaim(t.Context(), claim)
	require.NoError(t, err)
	_, err = broker.StopClaims(t.Context())
	require.NoError(t, err)
	cancel, err := broker.CancelClaim(t.Context(), ChoreographyCancellation{
		ChoreographyRunBinding: binding, Task: spec.Task, Branch: spec.Branch, Attempt: claim.Attempt,
		Node: claim.Node, AssignmentOID: accepted.AssignmentOID, ClaimOID: accepted.OID})
	require.NoError(t, err)
	ack, err := broker.AcceptAck(t.Context(), ChoreographyAckProposal{
		ChoreographyRunBinding: binding, Task: spec.Task, Branch: spec.Branch, Attempt: claim.Attempt,
		Node: claim.Node, AssignmentOID: accepted.AssignmentOID, CancelOID: cancel,
		ProposalID: ackID, Phase: PhaseAuthorizationWait})
	require.NoError(t, err)
	require.NoError(t, broker.DecideAttempt(t.Context(), ChoreographyDecision{
		ChoreographyRunBinding: binding, Task: spec.Task, Branch: spec.Branch, Attempt: claim.Attempt,
		Node: claim.Node, ResultOID: ack.OID}))
	head, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)
	return retainedAckEvidenceFixture{mailbox: mailbox, persist: persist, spec: spec,
		head: head, decisionOID: remoteChoreographyOID(t, mailbox, spec.Branch), settledAckOID: ack.OID}
}

func TestRetainedAttemptFinalityAuthenticatesTheFullAckChain(t *testing.T) {
	const (
		foreignNode  = "other-node"
		oneEvent     = 1
		ledgerOffset = 1
	)
	f := newRetainedAckEvidenceFixture(t)
	fixture, mailbox := f.mailbox, f.mailbox.mailbox
	parents, err := fixture.git.CommitParents(t.Context(), f.head.OID)
	require.NoError(t, err)
	prior := ChoreographyEventCursor{OID: parents[0], Sequence: f.head.Sequence - ledgerOffset}
	page, err := f.persist.ReadEvents(t.Context(), prior, oneEvent)
	require.NoError(t, err)
	require.Len(t, page.Events, oneEvent)
	event := page.Events[0]
	var signedAck Ack
	var signedCancel Withdrawal
	var signedDecision ChoreographyDecision
	readRetainedEvidence(t, mailbox, f.settledAckOID, MessageAck, &signedAck)
	readRetainedEvidence(t, mailbox, signedAck.Cancel, MessageCancel, &signedCancel)
	readRetainedEvidence(t, mailbox, f.decisionOID, choreographyDecisionKind, &signedDecision)
	foreignSigner, err := NewSigner(retainedEvidenceSecret)
	require.NoError(t, err)
	write := func(t *testing.T, foreign bool, kind MessageKind, body any, parents ...string) string {
		t.Helper()
		signer := fixture.signer
		if foreign {
			signer = foreignSigner
		}
		return writeRetainedEvidence(t, fixture, signer, kind, body, parents...)
	}

	for _, row := range []struct {
		name string
		edit retainedAckEvidenceEdit
		want RejectReason
	}{
		{name: "exact retained chain"},
		{name: "decision carries another document kind", edit: retainedAckEvidenceEdit{decisionKind: MessageCancel}, want: ReasonChain},
		{name: "decision names another node", edit: retainedAckEvidenceEdit{decision: func(d *ChoreographyDecision) { d.Node = foreignNode }}, want: ReasonChain},
		{name: "decision signed by another key", edit: retainedAckEvidenceEdit{foreignKind: choreographyDecisionKind}, want: ReasonSignature},
		{name: "receipt has another kind", edit: retainedAckEvidenceEdit{receiptKind: MessageCancel}, want: ReasonChain},
		{name: "ack merges another history", edit: retainedAckEvidenceEdit{mergeAck: true}, want: ReasonChain},
		{name: "ack signed by another key", edit: retainedAckEvidenceEdit{foreignKind: MessageAck}, want: ReasonSignature},
		{name: "ack names another node", edit: retainedAckEvidenceEdit{ack: func(a *Ack) { a.Node = foreignNode }}, want: ReasonChain},
		{name: "cancellation merges another history", edit: retainedAckEvidenceEdit{mergeCancel: true}, want: ReasonChain},
		{name: "cancellation signed by another key", edit: retainedAckEvidenceEdit{foreignKind: MessageCancel}, want: ReasonSignature},
		{name: "cancellation names another assignment", edit: retainedAckEvidenceEdit{cancel: func(c *Withdrawal) { c.Assignment = f.spec.ReservationOID }}, want: ReasonChain},
	} {
		t.Run(row.name, func(t *testing.T) {
			cancellation, ack, decision := signedCancel, signedAck, signedDecision
			if row.edit.cancel != nil {
				row.edit.cancel(&cancellation)
			}
			cancelParents := []string{signedCancel.Tip}
			if row.edit.mergeCancel {
				cancelParents = append(cancelParents, f.spec.ReservationOID)
			}
			ack.Cancel = write(t, row.edit.foreignKind == MessageCancel, MessageCancel, cancellation, cancelParents...)
			if row.edit.ack != nil {
				row.edit.ack(&ack)
			}
			ackParents := []string{ack.Cancel}
			if row.edit.mergeAck {
				ackParents = append(ackParents, f.spec.ReservationOID)
			}
			receiptKind := row.edit.receiptKind
			if receiptKind == "" {
				receiptKind = MessageAck
			}
			receiptOID := write(t, row.edit.foreignKind == MessageAck, receiptKind, ack, ackParents...)
			decision.ResultOID = receiptOID
			if row.edit.decision != nil {
				row.edit.decision(&decision)
			}
			decisionKind := row.edit.decisionKind
			if decisionKind == "" {
				decisionKind = choreographyDecisionKind
			}
			decisionOID := write(t, row.edit.foreignKind == choreographyDecisionKind, decisionKind, decision, receiptOID)
			candidate := event
			candidate.TaskOID, candidate.ResultReceiptOID, candidate.LedgerOID = decisionOID, receiptOID, ""
			record := choreographyLedgerRecord{ChoreographyRunBinding: f.persist.opts.Binding,
				Sequence: candidate.Sequence, Event: &candidate, Node: candidate.Node, Budget: candidate.Budget, CapacityDelta: -f.spec.Weight}
			ledgerOID := write(t, false, choreographyLedgerKind, record, prior.OID, decisionOID)
			branch := f.persist.opts.Ledger.Branch
			require.NoError(t, fixture.git.PushAdvance(t.Context(), fixture.endpoint, ledgerOID, branch, f.head.OID))
			defer func() {
				require.NoError(t, fixture.git.PushAdvance(t.Context(), fixture.endpoint, f.head.OID, branch, ledgerOID))
			}()
			opts := f.persist.opts
			opts.Mailbox = fixture.second(t).mailbox
			reader, err := NewGitChoreographyPersist(opts)
			require.NoError(t, err)
			retained, err := reader.ReadEvents(t.Context(), prior, oneEvent)
			require.NoError(t, err, "the altered event itself is retained in the signed ledger")
			require.Len(t, retained.Events, oneEvent)
			feed := &RetainedChoreographyFeed{reader: reader, maxDocumentBytes: pickupEvidenceBytes}
			proof := ChoreographyAttemptFinalityProof{Event: retained.Events[0], ReceiptOID: receiptOID,
				ClaimOID: signedCancel.Tip, AssignmentOID: signedCancel.Assignment}
			err = feed.VerifyAttemptFinality(t.Context(), proof)
			locator := NodeSlotNativeRecoveryLocator{Binding: opts.Binding, CanonicalEndpoint: fixture.endpoint,
				BootstrapOID: opts.BootstrapOID, LedgerRootOID: opts.Ledger.OID,
				TaskBranch: f.spec.Branch, ReservationOID: f.spec.ReservationOID, Kind: f.spec.Kind, Node: pickupEvidenceNode}
			nativeErr := feed.VerifyNativeTaskFinality(t.Context(), f.spec.Task, locator, proof.Event)
			if row.want == ReasonAccepted {
				require.NoError(t, err)
				require.NoError(t, nativeErr)
				wrong := locator
				wrong.CanonicalEndpoint = foreignNode
				require.EqualError(t, feed.VerifyNativeTaskFinality(t.Context(), f.spec.Task, wrong, proof.Event),
					choreographyNativeLocatorMismatchErrorMessage)
				wrong = locator
				wrong.Node = foreignNode
				require.Equal(t, ReasonChain, RejectionReason(feed.VerifyNativeTaskFinality(t.Context(), f.spec.Task, wrong, proof.Event)))
				proof.Event.PackageOutcome = "failed"
				require.EqualError(t, feed.VerifyAttemptFinality(t.Context(), proof), choreographyFinalityNotInLedgerError)
			} else {
				require.Equal(t, row.want, RejectionReason(err), "%v", err)
				require.Equal(t, row.want, RejectionReason(nativeErr), "%v", nativeErr)
			}
		})
	}
}

func TestColdLedgerRootRequiresTheExactSignedBootstrap(t *testing.T) {
	fixture, persist, binding, _ := newChoreographyLedgerFixture(t)
	opts := persist.opts
	head, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)
	root, err := readChoreographyLedgerRecord(t.Context(), fixture.mailbox, opts.Ledger.OID, binding)
	require.NoError(t, err)
	initialization, err := readChoreographyLedgerRecord(t.Context(), fixture.mailbox, opts.InitializationCompleteOID, binding)
	require.NoError(t, err)
	foreignSigner, err := NewSigner(retainedEvidenceSecret)
	require.NoError(t, err)
	for _, row := range []struct {
		name    string
		want    string
		edit    func(*choreographyLedgerRecord)
		foreign bool
		merge   bool
	}{
		{name: "root signed by another key", foreign: true, want: "reading the signed choreography ledger root"},
		{name: "root names another bootstrap", edit: func(r *choreographyLedgerRecord) { r.BootstrapOID = opts.GraphRootOID }, want: choreographyLedgerSignedRootErr},
		{name: "roster missing from signed root", edit: func(r *choreographyLedgerRecord) { r.Roster = nil }, want: choreographyLedgerSignedRootErr},
		{name: "root has a second parent", merge: true, want: choreographyLedgerRootParentErr},
	} {
		t.Run(row.name, func(t *testing.T) {
			candidate := root
			if row.edit != nil {
				row.edit(&candidate)
			}
			parents, signer := []string{opts.BootstrapOID}, fixture.signer
			if row.merge {
				parents = append(parents, opts.GraphRootOID)
			}
			if row.foreign {
				signer = foreignSigner
			}
			oid := writeRetainedEvidence(t, fixture, signer, choreographyLedgerKind, candidate, parents...)
			tip := writeRetainedEvidence(t, fixture, fixture.signer, choreographyLedgerKind, initialization, oid, initialization.Event.TaskOID)
			require.NoError(t, fixture.git.PushAdvance(t.Context(), fixture.endpoint, tip, opts.Ledger.Branch, head.OID))
			defer func() {
				require.NoError(t, fixture.git.PushAdvance(t.Context(), fixture.endpoint, head.OID, opts.Ledger.Branch, tip))
			}()
			cold := fixture.second(t).mailbox
			reservation, roster, err := ReadChoreographyLedgerRoot(t.Context(), cold, binding, opts.BootstrapOID)
			require.ErrorContains(t, err, row.want)
			require.Empty(t, reservation)
			require.Empty(t, roster)
			readerOptions := opts
			readerOptions.Mailbox = cold
			readerOptions.Ledger.OID = oid
			reader, err := NewGitChoreographyPersist(readerOptions)
			require.NoError(t, err)
			cursor, err := reader.LedgerHead(t.Context())
			require.ErrorContains(t, err, row.want)
			require.Empty(t, cursor)
		})
	}
	cold := fixture.second(t).mailbox
	reservation, _, err := ReadChoreographyLedgerRoot(t.Context(), cold, binding, opts.BootstrapOID)
	require.NoError(t, err)
	require.Equal(t, opts.Ledger, reservation)
}

func TestColdLedgerReaderRefusesAHeadOutsideItsRetainedHistory(t *testing.T) {
	fixture, persist, _, _ := newChoreographyLedgerFixture(t)
	opts := persist.opts
	opts.Mailbox = fixture.second(t).mailbox
	reader, err := NewGitChoreographyPersist(opts)
	require.NoError(t, err)
	head, err := reader.LedgerHead(t.Context())
	require.NoError(t, err)

	plumbing := gitx.NewPlumbing(fixture.git)
	sibling := plumbing.CommitTree(t.Context(), plumbing.MakeTree(t.Context(), nil), []string{opts.BootstrapOID}, "different ledger history")
	require.NoError(t, plumbing.Err())
	require.NoError(t, fixture.git.PushAdvance(t.Context(), fixture.endpoint, sibling, opts.Ledger.Branch, head.OID))
	rejected, err := reader.LedgerHead(t.Context())
	require.ErrorContains(t, err, "not on the raw first-parent chain")
	require.Empty(t, rejected)
	require.Equal(t, head.OID, reader.ledgerTip)
	require.Equal(t, head.Sequence, reader.sequence)

	require.NoError(t, fixture.git.PushAdvance(t.Context(), fixture.endpoint, head.OID, opts.Ledger.Branch, sibling))
	restored, err := reader.LedgerHead(t.Context())
	require.NoError(t, err)
	require.Equal(t, head, restored)
}

func TestColdLedgerDoesNotIndexClaimWithDifferentAssignmentInputs(t *testing.T) {
	const (
		foreignInputs = "another-inputs-digest"
		oneEvent      = 1
	)
	fixture, persist, binding, spec := newChoreographyLedgerFixture(t)
	before, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)
	proposal := choreographyGitErrorsClaim(t, persist, spec)
	accepted, err := persist.PersistClaim(t.Context(), proposal)
	require.NoError(t, err)
	require.True(t, accepted.Accepted)
	page, err := persist.ReadEvents(t.Context(), before, oneEvent)
	require.NoError(t, err)
	require.Len(t, page.Events, oneEvent)
	event := page.Events[0]
	event.InputsDigest, event.LedgerOID = foreignInputs, ""
	forged := choreographyLedgerRecord{ChoreographyRunBinding: binding, Sequence: event.Sequence,
		Event: &event, Budget: spec.Budget, Node: event.Node, CapacityDelta: spec.Weight}
	oid := writeRetainedEvidence(t, fixture, fixture.signer, choreographyLedgerKind, forged, before.OID, event.TaskOID)
	branch := persist.opts.Ledger.Branch
	require.NoError(t, fixture.git.PushAdvance(t.Context(), fixture.endpoint, oid, branch, accepted.Cursor.OID))
	opts := persist.opts
	opts.Mailbox = fixture.second(t).mailbox
	cold, err := NewGitChoreographyPersist(opts)
	require.NoError(t, err)

	rejected, err := cold.ReadEvents(t.Context(), before, oneEvent)

	require.ErrorContains(t, err, choreographyLedgerAssignmentGraphErr)
	require.Empty(t, rejected)
	require.Equal(t, before.OID, cold.ledgerTip)
	query, err := FormatClaimReceiptQuery(proposal)
	require.NoError(t, err)
	receipt, found, err := cold.LookupReceipt(t.Context(), query)
	require.ErrorContains(t, err, choreographyLedgerAssignmentGraphErr)
	require.False(t, found)
	require.Empty(t, receipt)

	require.NoError(t, fixture.git.PushAdvance(t.Context(), fixture.endpoint, accepted.Cursor.OID, branch, oid))
	receipt, found, err = cold.LookupReceipt(t.Context(), query)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, accepted, receipt)
}
