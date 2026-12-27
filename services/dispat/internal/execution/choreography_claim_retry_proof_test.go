// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

func TestUnresolvedChoreographyClaimReusesOnlyItsExactPreparedAssignment(t *testing.T) {
	f, persist, _, task := newChoreographyLedgerFixture(t)
	ctx := t.Context()
	claim := choreographyGitErrorsClaim(t, persist, task)
	head, err := persist.LedgerHead(ctx)
	require.NoError(t, err)
	for _, test := range []struct {
		name, want string
		change     func(*ChoreographyClaimProposal)
	}{
		{name: "incorrect immutable graph", want: choreographyGitClaimNamesNoTaskInTheCompleteSignedGraphRootError,
			change: func(p *ChoreographyClaimProposal) { p.GraphRootOID = persist.opts.BootstrapOID }},
		{name: "missing first-node bindings", want: choreographyGitCompiledClaimHasNoFirstNodeResolvedEffectiveBindingsError,
			change: func(p *ChoreographyClaimProposal) { p.resolvedBindings = nil }},
		{name: "different compiled template", want: choreographyGitClaimTemplateDiffersFromSignedGraphError,
			change: func(p *ChoreographyClaimProposal) { p.TemplateDigest = "other-template" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			proposal := claim
			test.change(&proposal)
			got, err := persist.PersistClaim(t.Context(), proposal)
			require.EqualError(t, err, test.want)
			require.Zero(t, got)
			require.Equal(t, task.ReservationOID, remoteChoreographyOID(t, f, task.Branch))
			require.Equal(t, head.OID, remoteChoreographyOID(t, f, persist.opts.Ledger.Branch))
		})
	}

	wire := &choreographyAtomicUnknownTransport{transportx: f.mailbox.remote}
	f.mailbox.remote = wire
	got, err := persist.PersistClaim(ctx, claim)
	require.ErrorIs(t, err, gitx.ErrPushUnknown)
	require.Zero(t, got)
	require.Equal(t, task.ReservationOID, remoteChoreographyOID(t, f, task.Branch))
	require.Equal(t, head.OID, remoteChoreographyOID(t, f, persist.opts.Ledger.Branch))
	digest, err := ChoreographyProposalDigest(claim)
	require.NoError(t, err)
	preparedAssignment := persist.pendingClaimAssignmentOID(digest)
	preparedClaim := persist.pendingTaskOID(digest)
	require.NotEmpty(t, preparedAssignment)
	require.NotEmpty(t, preparedClaim)

	// A repeated signed proposal may see different ambient binding values.
	// Its unresolved assignment already fixed the values the node may use.
	changed := claim
	changed.resolvedBindings = &ChoreographyTaskBindings{Env: []string{"BUILD_SOURCE=other"}}
	changedDigest, err := ChoreographyProposalDigest(changed)
	require.NoError(t, err)
	require.Equal(t, digest, changedDigest)
	got, err = persist.PersistClaim(ctx, changed)
	require.EqualError(t, err, choreographyGitUnresolvedExactClaimHasDifferentPreparedAssignmentInputsError)
	require.Zero(t, got)
	require.Equal(t, 1, wire.calls)
	require.Equal(t, task.ReservationOID, remoteChoreographyOID(t, f, task.Branch))
	require.Equal(t, head.OID, remoteChoreographyOID(t, f, persist.opts.Ledger.Branch))

	got, err = persist.PersistClaim(ctx, claim)
	require.NoError(t, err)
	require.True(t, got.Accepted)
	require.Equal(t, preparedAssignment, got.AssignmentOID)
	require.Equal(t, preparedClaim, got.OID)
	require.Equal(t, got.OID, remoteChoreographyOID(t, f, task.Branch))
	query, err := FormatClaimReceiptQuery(claim)
	require.NoError(t, err)
	cold, err := NewGitChoreographyPersist(persist.opts)
	require.NoError(t, err)
	receipt, found, err := cold.LookupReceipt(ctx, query)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, got, receipt)
}
