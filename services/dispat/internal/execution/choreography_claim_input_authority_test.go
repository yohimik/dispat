// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSignedClaimRejectsUnusablePickupModeAndTemplateBeforeWritingRefs(t *testing.T) {
	fixture, persist, binding, spec := newChoreographyLedgerFixture(t)
	ctx := t.Context()
	p := ChoreographyClaimProposal{ChoreographyRunBinding: binding, Task: spec.Task, Attempt: 1,
		Node: "node-a", Branch: spec.Branch, ExpectedOID: spec.ReservationOID,
		InputsDigest: spec.InputsDigest, ProposalID: "claim-after-validation"}
	completeChoreographyFixtureClaim(t, persist, &p)
	head, err := persist.LedgerHead(ctx)
	require.NoError(t, err)
	original := persist.templates[spec.Task]
	for _, tc := range []struct {
		name   string
		change func(*ChoreographyClaimProposal)
		want   string
	}{
		{"wrong pickup mode", func(bad *ChoreographyClaimProposal) {
			bad.PickupID = NewInterpretedChoreographyPickupID()
		}, choreographyAttemptPickupIdentityError},
		{"undigestible template", func(*ChoreographyClaimProposal) {
			broken := original
			broken.Weight = 0
			persist.templates[spec.Task] = broken
		}, "cannot be digested"},
		{"missing resolved bindings", func(bad *ChoreographyClaimProposal) {
			bad.resolvedBindings = nil
		}, choreographyGitCompiledClaimHasNoFirstNodeResolvedEffectiveBindingsError},
		{"unwritable reservation identity", func(bad *ChoreographyClaimProposal) {
			bad.ExpectedOID = "not-a-git-object"
		}, "invalid transport parent object id"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(func() { persist.templates[spec.Task] = original })
			bad := p
			tc.change(&bad)
			receipt, err := persist.PersistClaim(ctx, bad)
			require.ErrorContains(t, err, tc.want)
			require.Zero(t, receipt)
			require.Equal(t, head.OID, remoteChoreographyOID(t, fixture, persist.opts.Ledger.Branch))
			require.Equal(t, spec.ReservationOID, remoteChoreographyOID(t, fixture, spec.Branch))
		})
	}

	receipt, err := persist.PersistClaim(ctx, p)
	require.NoError(t, err)
	require.True(t, receipt.Accepted)
	require.Equal(t, receipt.OID, remoteChoreographyOID(t, fixture, spec.Branch))
}

func TestFetchedClaimVerifiesTheExactSignedDocumentBeforeUse(t *testing.T) {
	fixture, persist, _, spec := newChoreographyLedgerFixture(t)
	ctx := t.Context()
	claim := choreographyGitErrorsClaim(t, persist, spec)
	receipt, err := persist.PersistClaim(ctx, claim)
	require.NoError(t, err)
	require.True(t, receipt.Accepted)
	require.NoError(t, verifyFetchedCompiledClaimDocument(ctx, fixture.mailbox, claim, receipt))

	different := claim
	different.InputsDigest = "another-input"
	other, err := json.Marshal(different)
	require.NoError(t, err)
	for _, tc := range []struct {
		name     string
		kind     MessageKind
		document []byte
	}{
		{"another signed kind", MessageAck, []byte("{}")},
		{"invalid claim shape", choreographyClaimKind, []byte(`{"unexpected":true}`)},
		{"different complete claim", choreographyClaimKind, other},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := receipt
			bad.OID, err = fixture.mailbox.commitMessage(ctx, tc.kind, tc.document, []string{receipt.AssignmentOID}, nil)
			require.NoError(t, err)
			var rejection *Rejection
			require.ErrorAs(t, verifyFetchedCompiledClaimDocument(ctx, fixture.mailbox, claim, bad), &rejection)
			require.Equal(t, ReasonChain, rejection.Reason)
			require.Equal(t, receipt.OID, remoteChoreographyOID(t, fixture, spec.Branch))
		})
	}
}
