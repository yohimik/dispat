// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	mailboxPollRecoveryFirstRef  = "dispat-poll-first"
	mailboxPollRecoverySecondRef = "dispat-poll-second"
	mailboxPollRecoveryBatchSize = 2
	mailboxPollRecoveryWarn      = "warn"
	mailboxPollRecoveryTrace     = "trace"
	mailboxPollRecoveryDebug     = "debug"
	mailboxPollRecoveryNode      = "poll-recovery-worker"
)

type mailboxInterruptedPollTransport struct {
	transportx
	calls   [][]string
	before  func([]string) error
	listErr error
}

func (transport *mailboxInterruptedPollTransport) FetchRefs(ctx context.Context, endpoint string, branches []string) error {
	transport.calls = append(transport.calls, slices.Clone(branches))
	if transport.before != nil {
		if err := transport.before(branches); err != nil {
			return err
		}
	}
	return transport.transportx.FetchRefs(ctx, endpoint, branches)
}

func (transport *mailboxInterruptedPollTransport) ListRemoteHeads(ctx context.Context, endpoint, pattern string) ([]gitx.RemoteHead, error) {
	if transport.listErr != nil {
		return nil, transport.listErr
	}
	return transport.transportx.ListRemoteHeads(ctx, endpoint, pattern)
}

func TestMailboxInterruptedFallbackResumesWithoutQuarantiningRef(t *testing.T) {
	fixture := newMailboxFixture(t)
	ctx := t.Context()
	var offered []gitx.RemoteHead
	for _, branch := range []string{mailboxPollRecoveryFirstRef, mailboxPollRecoverySecondRef} {
		oid, err := fixture.mailbox.PrepareAssignment(ctx, probeAssignment(mailboxPollRecoveryNode, branch))
		require.NoError(t, err)
		_, err = fixture.mailbox.Offer(ctx, branch, oid)
		require.NoError(t, err)
		offered = append(offered, gitx.RemoteHead{Name: branch, OID: oid})
	}
	reader := fixture.second(t).mailbox
	logs := &lockedBuffer{}
	reader.log = zerolog.New(logs).Level(zerolog.TraceLevel)
	poll, stop := context.WithCancel(ctx)
	defer stop()
	batchErr := errors.New("shared fetch disconnected")
	transport := &mailboxInterruptedPollTransport{transportx: reader.remote, before: func(branches []string) error {
		if len(branches) == mailboxPollRecoveryBatchSize {
			return batchErr
		}
		// The first individual fetch has already returned to the mailbox.
		if branches[0] == mailboxPollRecoverySecondRef {
			stop()
			return poll.Err()
		}
		return nil
	}}
	reader.remote = transport

	first, second := offered[0], offered[1]
	heads, err := reader.ObserveManyExact(poll, []string{first.Name, second.Name})
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, []gitx.RemoteHead{first}, heads)
	require.Equal(t, [][]string{{first.Name, second.Name}, {first.Name}, {second.Name}}, transport.calls)
	require.Empty(t, reader.quarantined)

	transport.before = nil
	heads, err = reader.ObserveManyExact(ctx, []string{first.Name, second.Name})
	require.NoError(t, err)
	require.Equal(t, []gitx.RemoteHead{second}, heads)
	require.Equal(t, []string{second.Name}, transport.calls[len(transport.calls)-1])
}

func TestMailboxQuarantinesUnreadableTipOnceAndRetriesWithoutRefMovement(t *testing.T) {
	fixture, branch, oid := newAssignedFixture(t)
	reader := fixture.second(t).mailbox
	logs := &lockedBuffer{}
	reader.log = zerolog.New(logs).Level(zerolog.TraceLevel)
	fetchErr := errors.New("transport could not read the advertised object")
	transport := &mailboxInterruptedPollTransport{transportx: reader.remote, before: func([]string) error {
		return fetchErr
	}}
	reader.remote = transport
	for range mailboxPollRecoveryBatchSize {
		heads, err := reader.ObserveManyExact(t.Context(), []string{branch})
		require.ErrorIs(t, err, fetchErr)
		require.ErrorContains(t, err, branch)
		require.Empty(t, heads)
	}
	warnings := logs.lines(t, "a coordination branch could not be fetched or handled; this fault is logged once")
	require.Len(t, warnings, 1)
	require.Equal(t, mailboxPollRecoveryWarn, warnings[0]["level"])
	require.Equal(t, branch, warnings[0]["branch"])
	require.Equal(t, oid, warnings[0]["commit"])
	traces := logs.lines(t, "the coordination branch is still unreadable")
	require.Len(t, traces, 1)
	require.Equal(t, mailboxPollRecoveryTrace, traces[0]["level"])

	transport.before = nil
	heads, err := reader.ObserveManyExact(t.Context(), []string{branch})
	require.NoError(t, err)
	require.Equal(t, []gitx.RemoteHead{{Name: branch, OID: oid}}, heads)
	require.Empty(t, reader.quarantined)
}

type mailboxWithdrawRecoveryTransport struct {
	transportx
	remoteFault error
	localFault  error
}

func (transport *mailboxWithdrawRecoveryTransport) DeleteRemoteBranchesLease(ctx context.Context, endpoint string, leases []gitx.BranchLease) ([]gitx.BranchOutcome, error) {
	if transport.remoteFault != nil {
		return nil, transport.remoteFault
	}
	return transport.transportx.DeleteRemoteBranchesLease(ctx, endpoint, leases)
}

func (transport *mailboxWithdrawRecoveryTransport) DeleteLocalTransportRefs(ctx context.Context, branches []string) error {
	if transport.localFault != nil {
		return transport.localFault
	}
	return transport.transportx.DeleteLocalTransportRefs(ctx, branches)
}

func TestMailboxWithdrawDistinguishesFailedFenceFromRetainedPrivateRef(t *testing.T) {
	fixture, branch, oid := newAssignedFixture(t)
	reader := fixture.second(t).mailbox
	logs := &lockedBuffer{}
	reader.log = zerolog.New(logs).Level(zerolog.DebugLevel)
	head, err := reader.Reread(t.Context(), branch)
	require.NoError(t, err)
	require.Equal(t, oid, head.OID)
	remoteFault := errors.New("cannot submit a leased deletion")
	localFault := errors.New("private transport refs cannot be cleared")
	transport := &mailboxWithdrawRecoveryTransport{transportx: reader.remote, remoteFault: remoteFault, localFault: localFault}
	reader.remote = transport

	revoked, err := reader.Withdraw(t.Context(), branch, oid)
	require.ErrorIs(t, err, remoteFault)
	require.ErrorContains(t, err, branch)
	require.False(t, revoked)
	require.Contains(t, fixture.remoteBranches(t), branch)
	require.True(t, reader.fetched[branch])

	transport.remoteFault = nil
	revoked, err = reader.Withdraw(t.Context(), branch, oid)
	require.NoError(t, err)
	require.True(t, revoked)
	require.NotContains(t, fixture.remoteBranches(t), branch)
	require.True(t, reader.fetched[branch])
	messages := logs.lines(t, "the fetched ref of a revoked branch was not removed")
	require.Len(t, messages, 1)
	require.Equal(t, mailboxPollRecoveryDebug, messages[0]["level"])
	require.Equal(t, localFault.Error(), messages[0]["error"])
	require.Equal(t, branch, messages[0]["branch"])

	transport.localFault = nil
	heads, err := reader.ObserveManyExact(t.Context(), []string{branch})
	require.NoError(t, err)
	require.Empty(t, heads)
	require.NotContains(t, reader.fetched, branch)
}

func TestMailboxExactReadNeverClassifiesAnUnreadableRefAsMissing(t *testing.T) {
	fixture, branch, oid := newAssignedFixture(t)
	reader := fixture.second(t).mailbox
	fetchErr := errors.New("exact ref fetch was interrupted")
	listErr := errors.New("cannot establish whether the same ref still exists")
	transport := &mailboxInterruptedPollTransport{transportx: reader.remote, before: func([]string) error {
		return fetchErr
	}}
	reader.remote = transport

	head, err := reader.Reread(t.Context(), branch)
	require.ErrorIs(t, err, fetchErr)
	require.ErrorContains(t, err, branch)
	require.Equal(t, gitx.RemoteHead{}, head)
	require.NotContains(t, reader.observed, branch)

	transport.listErr = listErr
	present, err := reader.fetchPresentBranch(t.Context(), branch)
	require.ErrorIs(t, err, fetchErr)
	require.ErrorIs(t, err, listErr)
	require.False(t, present)
	require.NotContains(t, reader.observed, branch)

	transport.listErr = nil
	transport.before = nil
	head, err = reader.Reread(t.Context(), branch)
	require.NoError(t, err)
	require.Equal(t, gitx.RemoteHead{Name: branch, OID: oid}, head)
	tip, err := reader.Inspect(t.Context(), head)
	require.NoError(t, err)
	require.Equal(t, MessageAssignment, tip.Kind)
}
