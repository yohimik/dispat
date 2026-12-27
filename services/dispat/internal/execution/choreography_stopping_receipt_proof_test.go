// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStoppingRefusalCanBeRetriedOnlyWithTheExactRetainedTaskState(t *testing.T) {
	f, writer, _, spec := newChoreographyLedgerFixture(t)
	ctx := t.Context()
	claim := choreographyGitErrorsClaim(t, writer, spec)
	start, err := writer.LedgerHead(ctx)
	require.NoError(t, err)
	wrongTip := claim
	wrongTip.ExpectedOID = writer.opts.BootstrapOID
	receipt, err := writer.PersistRefusal(ctx, wrongTip, ChoreographyRefusalCapacity)
	require.EqualError(t, err, choreographyGitRefusalCannotFenceAnInconsistentTaskRefError)
	require.Zero(t, receipt)
	require.Equal(t, start.OID, remoteChoreographyOID(t, f, writer.opts.Ledger.Branch))

	stopped, err := writer.StopClaims(ctx)
	require.NoError(t, err)
	receipt, err = writer.PersistRefusal(ctx, wrongTip, ChoreographyRefusalStopping)
	require.EqualError(t, err, choreographyGitStoppedRefusalCannotFenceAnInconsistentTaskRefError)
	require.Zero(t, receipt)
	require.Equal(t, stopped.OID, remoteChoreographyOID(t, f, writer.opts.Ledger.Branch))

	t.Run("a refused publication has no durable proposal event", func(t *testing.T) {
		choreographyGitErrorsInstall(t, writer, choreographyGitErrorsAtomicPush, 0)
		receipt, err := writer.PersistRefusal(t.Context(), claim, ChoreographyRefusalStopping)
		require.ErrorIs(t, err, choreographyGitErrorsRemoteCause)
		require.Zero(t, receipt)
		require.Equal(t, stopped.OID, remoteChoreographyOID(t, f, writer.opts.Ledger.Branch))
	})

	refused, err := writer.PersistRefusal(ctx, claim, ChoreographyRefusalStopping)
	require.NoError(t, err)
	require.True(t, refused.Refused)
	require.Equal(t, stopped.Sequence+1, refused.FenceSequence)
	require.Equal(t, refused.FenceOID, remoteChoreographyOID(t, f, writer.opts.Ledger.Branch))
	require.Equal(t, spec.ReservationOID, remoteChoreographyOID(t, f, spec.Branch))

	peer := f.second(t)
	opts := writer.opts
	opts.Mailbox = peer.mailbox
	cold, err := NewGitChoreographyPersist(opts)
	require.NoError(t, err)
	real := peer.mailbox.remote
	readFailure := errors.New("retained task is temporarily unreadable")
	peer.mailbox.remote = &cleanupExactListingFailure{transportx: real, branch: spec.Branch, err: readFailure}
	receipt, err = cold.PersistRefusal(ctx, claim, ChoreographyRefusalStopping)
	require.ErrorIs(t, err, readFailure)
	require.Zero(t, receipt)
	peer.mailbox.remote = real

	receipt, err = cold.PersistRefusal(ctx, claim, ChoreographyRefusalStopping)
	require.NoError(t, err)
	require.Equal(t, refused, receipt)
	query, err := FormatClaimReceiptQuery(claim)
	require.NoError(t, err)
	query.Node = "different-node"
	receipt, found, err := cold.LookupReceipt(ctx, query)
	require.EqualError(t, err, choreographyGitRefusedProposalIdentityDiffersError)
	require.False(t, found)
	require.Zero(t, receipt)
	require.Equal(t, refused.FenceOID, remoteChoreographyOID(t, f, writer.opts.Ledger.Branch))
	require.Equal(t, spec.ReservationOID, remoteChoreographyOID(t, f, spec.Branch))
}
