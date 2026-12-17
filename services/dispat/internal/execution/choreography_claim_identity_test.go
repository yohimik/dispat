// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// restartClaimBindingFixture is the fixture's first node after a restart: a
// new persistence over the same remote ledger and a broker recovered from it.
func restartClaimBindingFixture(t *testing.T, f claimBindingFixture) (*GitChoreographyPersist, *FirstNodeBroker) {
	t.Helper()
	restarted, err := NewGitChoreographyPersist(f.persist.opts)
	require.NoError(t, err)
	opts := f.opts
	opts.Persist = restarted
	recovered, err := RecoverFirstNodeBroker(t.Context(), opts)
	require.NoError(t, err)
	return restarted, recovered
}

// TestClaimBindingAnAdmittedProposalDeliveredAgainGetsItsReceipt: the first
// node looks a proposal's identity up among its claims before it judges the
// bound position. An admitted proposal delivered again after a lost receipt,
// when its own claim, an event naming its task, and another node's claim
// follow its bound position, gets its receipt again, before and after a
// restart, and nothing is written.
func TestClaimBindingAnAdmittedProposalDeliveredAgainGetsItsReceipt(t *testing.T) {
	f := newClaimBindingFixture(t, ChoreographyDependencyScopedProtocolVersion, 2)
	proposal := f.proposal(t, claimBindingPeerA, "a")
	admitted := f.accept(t, proposal)
	require.True(t, admitted.Accepted)
	require.True(t, f.accept(t, f.proposal(t, claimBindingPeerB, "b")).Accepted)
	before := f.head(t)
	again := f.accept(t, proposal)
	require.True(t, again.Accepted, "a lost receipt is settled by the proposal's identity, not refused as stale")
	require.False(t, again.Refused)
	require.Equal(t, admitted.OID, again.OID)
	require.Equal(t, admitted.AssignmentOID, again.AssignmentOID)
	require.Equal(t, before, f.head(t))
	restarted, recovered := restartClaimBindingFixture(t, f)
	afterRestart, err := recovered.AcceptClaim(t.Context(), proposal)
	require.NoError(t, err)
	require.True(t, afterRestart.Accepted)
	require.Equal(t, admitted.OID, afterRestart.OID)
	head, err := restarted.LedgerHead(t.Context())
	require.NoError(t, err)
	require.Equal(t, before, head)
}

// TestClaimBindingAnswersAWrittenRefusalOnlyAfterItsEventIsDurable: the
// first node answers with a written refusal only after the refusal event is
// on the remote ledger. While the push stays unknown it gives no answer; a
// restart then finds no refusal and decides the proposal again, and the
// refusal it then writes is the remote head its reply names.
func TestClaimBindingAnswersAWrittenRefusalOnlyAfterItsEventIsDurable(t *testing.T) {
	f := newClaimBindingFixture(t, ChoreographyDependencyScopedProtocolVersion, 1)
	require.True(t, f.accept(t, f.proposal(t, claimBindingPeerA, "a")).Accepted)
	refused := f.proposal(t, claimBindingPeerB, "b")
	mailbox := f.persist.opts.Mailbox
	durable := mailbox.remote
	mailbox.remote = &choreographyAtomicUnknownTransport{transportx: durable, always: true}
	receipt, err := f.broker.AcceptClaim(t.Context(), refused)
	require.ErrorIs(t, err, gitx.ErrPushUnknown, "no answer while the refusal event is not durable")
	require.False(t, receipt.Refused)
	mailbox.remote = durable

	_, recovered := restartClaimBindingFixture(t, f)
	written, err := recovered.AcceptClaim(t.Context(), refused)
	require.NoError(t, err)
	require.Equal(t, ChoreographyRefusalCapacity, written.RefusalReason)
	reader, err := NewGitChoreographyPersist(f.persist.opts)
	require.NoError(t, err)
	head, err := reader.LedgerHead(t.Context())
	require.NoError(t, err)
	require.Equal(t, written.FenceOID, head.OID, "the reply names a refusal event already on the remote ledger")
	query, err := FormatClaimReceiptQuery(refused)
	require.NoError(t, err)
	_, found := reader.refused[query.ProposalDigest]
	require.True(t, found)
}

// TestClaimBindingReaderRejectsAClaimOfARefusedProposal: a ledger reader
// rejects a claim made from a proposal that an earlier refusal event binds,
// although the refusal is no dependency. The persistence below the broker
// writes such a claim when it is handed one; the broker never does.
func TestClaimBindingReaderRejectsAClaimOfARefusedProposal(t *testing.T) {
	f := newClaimBindingFixture(t, ChoreographyDependencyScopedProtocolVersion, 1)
	require.True(t, f.accept(t, f.proposal(t, claimBindingPeerA, "a")).Accepted)
	refused := f.proposal(t, claimBindingPeerB, "b")
	require.Equal(t, ChoreographyRefusalCapacity, f.accept(t, refused).RefusalReason)
	refused.resolvedBindings = &ChoreographyTaskBindings{}
	_, err := f.persist.PersistClaim(t.Context(), refused)
	require.NoError(t, err)
	reader, err := NewGitChoreographyPersist(f.persist.opts)
	require.NoError(t, err)
	_, err = reader.LedgerHead(t.Context())
	require.ErrorContains(t, err, choreographyClaimReplayRefusedProposalError)
}

// TestClaimBindingRefusesAReusedProposalIDWithoutASignedAnswer: a proposal ID
// names one proposal. A proposal under the ID of a refused one but with other
// fields gets no signed answer, as one under the ID of an admitted one does.
func TestClaimBindingRefusesAReusedProposalIDWithoutASignedAnswer(t *testing.T) {
	f := newClaimBindingFixture(t, ChoreographyDependencyScopedProtocolVersion, 1)
	admitted := f.proposal(t, claimBindingPeerA, "a")
	require.True(t, f.accept(t, admitted).Accepted)
	refused := f.proposal(t, claimBindingPeerB, "b")
	require.Equal(t, ChoreographyRefusalCapacity, f.accept(t, refused).RefusalReason)
	before := f.head(t)
	for _, original := range []ChoreographyClaimProposal{refused, admitted} {
		reused := f.proposal(t, original.Node, original.Task)
		reused.ProposalID = original.ProposalID
		_, err := f.broker.AcceptClaim(t.Context(), reused)
		require.ErrorContains(t, err, choreographyGitProposalIdReusedOnTaskRefError)
	}
	require.Equal(t, before, f.head(t))
}

// TestClaimBindingReaderRejectsAClaimUnderAReusedProposalID: a ledger reader
// rejects a claim under a proposal ID that an earlier claim or refusal event
// of the task binds with another digest. The broker gives such a proposal no
// signed answer; the persistence below it writes the claim when handed one.
func TestClaimBindingReaderRejectsAClaimUnderAReusedProposalID(t *testing.T) {
	f := newClaimBindingFixture(t, ChoreographyDependencyScopedProtocolVersion, 1)
	require.True(t, f.accept(t, f.proposal(t, claimBindingPeerA, "a")).Accepted)
	refused := f.proposal(t, claimBindingPeerB, "b")
	require.Equal(t, ChoreographyRefusalCapacity, f.accept(t, refused).RefusalReason)
	reused := f.proposal(t, claimBindingPeerB, "b")
	reused.ProposalID = refused.ProposalID
	reused.resolvedBindings = &ChoreographyTaskBindings{}
	_, err := f.persist.PersistClaim(t.Context(), reused)
	require.NoError(t, err)
	reader, err := NewGitChoreographyPersist(f.persist.opts)
	require.NoError(t, err)
	_, err = reader.LedgerHead(t.Context())
	require.ErrorContains(t, err, choreographyClaimReplayReusedProposalIDError)
}
