// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"encoding/json"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// TestResultVerifyClaimErrorsRefusesResultsWithoutTheirSignedClaim verifies
// one Result per row whose claim, as the proposal names it, is not the
// signed accepted claim of an assignment.
func TestResultVerifyClaimErrorsRefusesResultsWithoutTheirSignedClaim(t *testing.T) {
	fixture := newMailboxFixture(t)
	chain := resultReadErrorsBuild(t, fixture, resultReadErrorsBreak{outputsOnResult: true, outputsOnReceipt: true})
	signer, err := NewSigner(resultReadErrorsForeignKey)
	require.NoError(t, err)
	forged := NewGitMailbox(fixture.endpoint, fixture.git, signer, zerolog.Nop())
	proposal := ChoreographyResultProposal{ChoreographyRunBinding: chain.binding, Task: resultReadErrorsTask, Attempt: 1,
		Node: resultReadErrorsNode, Branch: FormatChoreographyTaskBranch(chain.binding.Run, resultReadErrorsTask)}
	claimOn := func(mailbox *GitMailbox, kind MessageKind, claim any, parents ...string) string {
		document, err := json.Marshal(claim)
		require.NoError(t, err)
		oid, err := mailbox.commitMessage(t.Context(), kind, document, parents, nil)
		require.NoError(t, err)
		return oid
	}
	matching := ChoreographyClaimProposal{ChoreographyRunBinding: chain.binding, Task: resultReadErrorsTask, Attempt: 1,
		Node: resultReadErrorsNode, Branch: proposal.Branch, GraphRootOID: "graph-root"}
	rows := []struct {
		name  string
		claim func() string
		want  string
	}{
		{name: "claim without assignment parent", claim: func() string { return chain.claim },
			want: choreographyResultProofClaimParentError},
		{name: "claim of another kind", claim: func() string {
			return claimOn(fixture.mailbox, choreographyDecisionKind, matching, chain.claim)
		}, want: choreographyResultProofUnsignedClaimError},
		{name: "claim signed by another key", claim: func() string {
			return claimOn(forged, choreographyClaimKind, matching, chain.claim)
		}},
		{name: "claim of another node", claim: func() string {
			other := matching
			other.Node = "other"
			return claimOn(fixture.mailbox, choreographyClaimKind, other, chain.claim)
		}, want: choreographyResultProofClaimMismatchError},
		{name: "claim whose parent is no assignment", claim: func() string {
			return claimOn(fixture.mailbox, choreographyClaimKind, matching, chain.claim)
		}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			p := proposal
			p.ClaimOID = row.claim()
			err := fixture.mailbox.VerifyChoreographyResultFromClaim(t.Context(), ChoreographyResultClaimProof{
				Proposal: p, Store: fixture.git, MaxDocumentBytes: resultReadErrorsLimitBytes})
			if row.want == "" {
				require.Error(t, err)
				return
			}
			require.EqualError(t, err, row.want)
		})
	}
	err = fixture.mailbox.VerifyChoreographyResultFromClaim(t.Context(), ChoreographyResultClaimProof{Proposal: proposal})
	require.EqualError(t, err, choreographyResultProofIncompleteError)

	result, err := fixture.mailbox.ReadVerifiedChoreographyAcceptedResultFromAssignment(t.Context(), chain.binding,
		chain.accepted(), resultReadErrorsLimitBytes)
	require.EqualError(t, err, choreographyResultProofClaimParentError, "a readable Result still needs its assignment")
	require.Equal(t, Result{}, result)
	broken := chain.accepted()
	broken.OutputOID = chain.claim
	_, err = fixture.mailbox.ReadVerifiedChoreographyAcceptedResultFromAssignment(t.Context(), chain.binding,
		broken, resultReadErrorsLimitBytes)
	var rejection *Rejection
	require.ErrorAs(t, err, &rejection)
	require.Equal(t, ReasonChain, rejection.Reason)
}
