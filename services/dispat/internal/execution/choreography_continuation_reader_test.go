// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// continuationReaderForgedInputsDigest is an inputs digest no reader derives.
const continuationReaderForgedInputsDigest = "7777777777777777777777777777777777777777777777777777777777777777"

// writeNamedClaimTransaction writes the build's package settlement, the
// consumer's preparation and a claim of proposal that names the settlement,
// as one transaction. The persistence below the broker writes what it is
// handed, so a ledger only the broker's rules keep valid can be forged here.
func (f settlementTransactionFixture) writeNamedClaimTransaction(t *testing.T,
	proposal ChoreographyClaimProposal) {
	t.Helper()
	f.broker.mu.Lock()
	terminal := f.broker.tasks[f.build.Task].tip
	inputs, err := f.broker.readyInputsDigest(f.broker.tasks[f.consumer.Task])
	f.broker.mu.Unlock()
	require.NoError(t, err)
	settlement, isSettled, err := f.persist.prepareTaskPackageSettlementMutation(t.Context(),
		ChoreographyTaskPackageSettlement{TaskID: f.build.Task, TerminalOID: terminal,
			PackageOutcome: resultSettlementBuiltOutcome})
	require.NoError(t, err)
	require.False(t, isSettled)
	prepared, isWritten, err := f.persist.prepareFrameReadyMutation(t.Context(), ChoreographyFrameReadyRequest{
		TaskID: f.consumer.Task, Attempt: 1, TaskOID: f.consumer.ReservationOID,
		PreparedInputOID: f.carrierOID, InputsDigest: inputs})
	require.NoError(t, err)
	require.False(t, isWritten)
	claim, _, err := f.persist.prepareClaimMutation(t.Context(), proposal)
	require.NoError(t, err)
	claim.IsContinuation = true
	require.NoError(t, f.persist.persistChain(t.Context(), []choreographyLedgerMutation{settlement, prepared, claim}))
}

// ordinaryConsumerProposal is the continuation's twin in the ordinary form:
// it binds the identity the first node would have bound in the claim.
func (f settlementTransactionFixture) ordinaryConsumerProposal(t *testing.T) ChoreographyClaimProposal {
	t.Helper()
	continuation := f.continuationProposal(t)
	ordinary := continuation
	ordinary.Continuation = false
	ordinary.InputsDigest, ordinary.boundInputsDigest = continuation.boundInputsDigest, ""
	ordinary.Bindings = *continuation.resolvedBindings
	digest, err := DigestChoreographyTaskBindings(ordinary.Bindings)
	require.NoError(t, err)
	ordinary.BindingsDigest = digest
	require.NoError(t, ordinary.validate())
	return ordinary
}

// requireLedgerReadersRefuseClaim opens every reader that replays the ledger
// (a cold reader, a restarted first node, the retained feed that verifies
// attempt finality) and, where the claim's document has the wrong form, the
// input invalidation reader of the claim event: each refuses the claim. The
// input invalidation reader reads only events its replay verified, so it
// checks the form and leaves the derived digest to that replay.
func (f settlementTransactionFixture) requireLedgerReadersRefuseClaim(t *testing.T, isFormForged bool) {
	t.Helper()
	event := f.lastEvents(1)[0]
	require.Equal(t, ChoreographyClaimAccepted, event.Kind)
	reader, err := NewGitChoreographyPersist(f.persist.opts)
	require.NoError(t, err)
	_, err = reader.LedgerHead(t.Context())
	assert.ErrorContains(t, err, choreographyClaimReplayIdentityError, "cold ledger reader")

	restarted, err := NewGitChoreographyPersist(f.persist.opts)
	require.NoError(t, err)
	opts := f.opts
	opts.Persist = restarted
	_, err = RecoverFirstNodeBroker(t.Context(), opts)
	assert.ErrorContains(t, err, choreographyClaimReplayIdentityError, "restarted first node")

	_, err = OpenRetainedChoreographyFeed(t.Context(), RetainedChoreographyFeedOptions{
		Mailbox: f.persist.opts.Mailbox, Binding: f.binding, BootstrapOID: f.persist.opts.BootstrapOID,
		MaxDocumentBytes: returnReplyLimit, MaxTagBytes: returnReplyLimit})
	assert.ErrorContains(t, err, choreographyClaimReplayIdentityError, "retained feed (attempt finality)")

	if !isFormForged {
		return
	}
	_, err = f.persist.ReadAcceptedClaimSourceSnapshot(t.Context(), event, "repo")
	assert.ErrorContains(t, err, invalidInputLedgerError, "input invalidation reader")
}

// TestLedgerReadersRefuseANamedClaimOfAnOrdinaryProposal: a claim that names
// its settlement transaction must carry a continuation document. The same
// transaction ending with the ordinary twin of the continuation, binding the
// very identity the reader derives, is refused by every reader.
func TestLedgerReadersRefuseANamedClaimOfAnOrdinaryProposal(t *testing.T) {
	f := newSettlementTransactionFixture(t)
	f.writeNamedClaimTransaction(t, f.ordinaryConsumerProposal(t))
	f.requireLedgerReadersRefuseClaim(t, true)
}

// TestLedgerReadersRefuseAnUnnamedClaimOfAContinuation: a claim that names
// no settlement transaction must not carry a continuation document. Written
// singly at the head after the settlement, the same claim of the ordinary
// twin is valid, so the document's form is the only cause.
func TestLedgerReadersRefuseAnUnnamedClaimOfAContinuation(t *testing.T) {
	for _, row := range []struct {
		name           string
		isContinuation bool
	}{
		{name: "continuation document", isContinuation: true},
		{name: "ordinary twin"},
	} {
		t.Run(row.name, func(t *testing.T) {
			f := newSettlementTransactionFixture(t)
			require.NoError(t, f.settle(t))
			proposal := f.ordinaryConsumerProposal(t)
			if row.isContinuation {
				proposal = f.continuationProposal(t)
			}
			_, err := f.persist.PersistClaim(t.Context(), proposal)
			require.NoError(t, err)
			if row.isContinuation {
				f.requireLedgerReadersRefuseClaim(t, true)
				return
			}
			reader, err := NewGitChoreographyPersist(f.persist.opts)
			require.NoError(t, err)
			_, err = reader.LedgerHead(t.Context())
			require.NoError(t, err)
			_, err = f.persist.ReadAcceptedClaimSourceSnapshot(t.Context(), f.lastEvents(1)[0], "repo")
			require.NoError(t, err)
		})
	}
}

// TestLedgerReadersRefuseANamedClaimWithAnotherInputsDigest: a reader derives
// a named claim's inputs digest from the predecessors' last terminals, so a
// claim binding any other digest is refused although its own assignment and
// event agree with each other.
func TestLedgerReadersRefuseANamedClaimWithAnotherInputsDigest(t *testing.T) {
	f := newSettlementTransactionFixture(t)
	proposal := f.continuationProposal(t)
	proposal.boundInputsDigest = continuationReaderForgedInputsDigest
	f.writeNamedClaimTransaction(t, proposal)
	f.requireLedgerReadersRefuseClaim(t, false)
}

// TestLedgerReadersAcceptANamedClaimOfAContinuation is the control: the
// continuation document under a claim that names its transaction, binding
// the derived digest, passes every reader.
func TestLedgerReadersAcceptANamedClaimOfAContinuation(t *testing.T) {
	f := newSettlementTransactionFixture(t)
	f.writeNamedClaimTransaction(t, f.continuationProposal(t))
	reader, err := NewGitChoreographyPersist(f.persist.opts)
	require.NoError(t, err)
	_, err = reader.LedgerHead(t.Context())
	require.NoError(t, err)
	restarted, err := NewGitChoreographyPersist(f.persist.opts)
	require.NoError(t, err)
	opts := f.opts
	opts.Persist = restarted
	_, err = RecoverFirstNodeBroker(t.Context(), opts)
	require.NoError(t, err)
	_, err = OpenRetainedChoreographyFeed(t.Context(), RetainedChoreographyFeedOptions{
		Mailbox: f.persist.opts.Mailbox, Binding: f.binding, BootstrapOID: f.persist.opts.BootstrapOID,
		MaxDocumentBytes: returnReplyLimit, MaxTagBytes: returnReplyLimit})
	require.NoError(t, err)
	_, err = f.persist.ReadAcceptedClaimSourceSnapshot(t.Context(), f.lastEvents(1)[0], "repo")
	require.NoError(t, err)
}
