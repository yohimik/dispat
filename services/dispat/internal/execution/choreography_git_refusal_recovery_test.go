// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	choreographyRefusalRecoveryRefPrefix    = "refs/heads/"
	choreographyRefusalRecoveryListError    = "canonical task ref is temporarily unreadable"
	choreographyRefusalRecoveryActiveError  = "refusal cannot read the task ref it fences"
	choreographyRefusalRecoveryStoppedError = "stopped refusal cannot read the task ref it fences"
)

type choreographyRefusalRecoveryTransport struct {
	transportx
	branch string
	cause  error
}

func (r choreographyRefusalRecoveryTransport) ListRemoteHeads(ctx context.Context, endpoint, pattern string) ([]gitx.RemoteHead, error) {
	if pattern == choreographyRefusalRecoveryRefPrefix+r.branch {
		return nil, r.cause
	}
	return r.transportx.ListRemoteHeads(ctx, endpoint, pattern)
}

func TestChoreographyGitRefusalNeedsAReadableTaskRefBeforeSigning(t *testing.T) {
	for _, row := range []struct {
		name       string
		reason     string
		diagnostic string
		stopFirst  bool
	}{
		{name: "active run capacity fence", reason: ChoreographyRefusalCapacity,
			diagnostic: choreographyRefusalRecoveryActiveError},
		{name: "stopping run fence", reason: ChoreographyRefusalStopping, stopFirst: true,
			diagnostic: choreographyRefusalRecoveryStoppedError},
	} {
		t.Run(row.name, func(t *testing.T) {
			ctx := t.Context()
			fixture, persist, _, spec := newChoreographyLedgerFixture(t)
			proposal := choreographyGitErrorsClaim(t, persist, spec)
			if row.stopFirst {
				_, err := persist.StopClaims(ctx)
				require.NoError(t, err)
			}
			before, err := persist.LedgerHead(ctx)
			require.NoError(t, err)
			mailbox := fixture.mailbox
			real := mailbox.remote
			cause := errors.New(choreographyRefusalRecoveryListError)
			mailbox.remote = choreographyRefusalRecoveryTransport{transportx: real, branch: spec.Branch, cause: cause}
			refused, err := persist.PersistRefusal(ctx, proposal, row.reason)
			require.ErrorIs(t, err, cause)
			require.ErrorContains(t, err, row.diagnostic)
			require.Zero(t, refused)

			mailbox.remote = real
			unchanged, err := persist.LedgerHead(ctx)
			require.NoError(t, err)
			require.Equal(t, before, unchanged)
			require.Equal(t, spec.ReservationOID, remoteChoreographyOID(t, fixture, spec.Branch))

			refused, err = persist.PersistRefusal(ctx, proposal, row.reason)
			require.NoError(t, err)
			require.True(t, refused.Refused)
			require.Equal(t, row.reason, refused.RefusalReason)
			require.Equal(t, spec.ReservationOID, refused.OID)
			page, err := persist.ReadEvents(ctx, before, compiledStageRecoveryLedgerEvents)
			require.NoError(t, err)
			event := requireStageRecoverySingleEvent(t, page)
			require.Equal(t, ChoreographyClaimRefused, event.Kind)
			require.Equal(t, refused.ProposalDigest, event.ProposalDigest)
			require.Equal(t, refused.FenceOID, page.Cursor.OID)
			require.Equal(t, refused.FenceSequence, page.Cursor.Sequence)
			require.Equal(t, spec.ReservationOID, remoteChoreographyOID(t, fixture, spec.Branch))
		})
	}
}

func TestChoreographyGitFrameReadyRetryKeepsOneExactLedgerEvent(t *testing.T) {
	f := newFrameReadyCASTestFixture(t)
	ctx := t.Context()
	before, err := f.persist.LedgerHead(ctx)
	require.NoError(t, err)
	request := ChoreographyFrameReadyRequest{TaskID: f.proposal.Task, Attempt: f.proposal.Attempt,
		TaskOID: f.proposal.ExpectedOID, InputsDigest: f.proposal.InputsDigest, PreparedInputOID: f.carrierOID}
	require.NoError(t, f.persist.PersistFrameReady(ctx, request))
	page, err := f.persist.ReadEvents(ctx, before, compiledStageRecoveryLedgerEvents)
	require.NoError(t, err)
	event := requireStageRecoverySingleEvent(t, page)
	require.Equal(t, ChoreographyFrameReady, event.Kind)
	require.Equal(t, request.TaskOID, event.TaskOID)
	require.Equal(t, request.Attempt, event.Attempt)
	require.Equal(t, request.PreparedInputOID, event.PreparedInputOID)
	require.Equal(t, request.InputsDigest, event.InputsDigest)

	cold, err := NewGitChoreographyPersist(f.persist.opts)
	require.NoError(t, err)
	require.NoError(t, cold.PersistFrameReady(ctx, request))
	after, err := cold.LedgerHead(ctx)
	require.NoError(t, err)
	require.Equal(t, page.Cursor, after)
	require.Equal(t, page.Cursor.OID, remoteChoreographyOID(t, f.graph.endpoint, f.persist.opts.Ledger.Branch))
	require.Equal(t, request.TaskOID, remoteChoreographyOID(t, f.graph.endpoint, f.proposal.Branch))
}
