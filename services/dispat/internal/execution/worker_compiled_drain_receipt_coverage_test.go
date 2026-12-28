// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	compiledDrainRecoveryAdvancedHead = "advanced-ledger-head"
	compiledDrainRecoveryOtherRoot    = "unrelated-graph-root"
	compiledDrainRecoveryKeyByte      = "s"
)

type compiledGraphDrainReceiptClient struct {
	*acceptingUnavailableDrainClient
	pollErr     error
	refusal     string
	refusalHead string
	polls       int
	closed      int
}

func (client *compiledGraphDrainReceiptClient) PollEvents(ctx context.Context, request ChoreographyEventRequest) (ChoreographyEventPage, error) {
	client.polls++
	if client.pollErr != nil {
		return ChoreographyEventPage{}, client.pollErr
	}
	return client.acceptingUnavailableDrainClient.PollEvents(ctx, request)
}

func (client *compiledGraphDrainReceiptClient) SubmitDrain(ctx context.Context, proposal ChoreographyDrainProposal) (ChoreographyDrainReceipt, error) {
	receipt, err := client.acceptingUnavailableDrainClient.SubmitDrain(ctx, proposal)
	if err != nil || client.refusal == "" {
		return receipt, err
	}
	receipt.Accepted = false
	receipt.Refused = true
	receipt.Reason = client.refusal
	receipt.Cursor.OID = client.refusalHead
	return receipt, nil
}

func (client *compiledGraphDrainReceiptClient) Close() { client.closed++ }

func installCompiledDrainRecoveryClient(rig *compiledRunReadRig) *compiledGraphDrainReceiptClient {
	client := &compiledGraphDrainReceiptClient{acceptingUnavailableDrainClient: rig.client}
	rig.worker.returnChannels[rig.failure.Notice.Run].client = client
	return client
}

func TestCompiledGraphDrainWaitsForVerifiedInitializationBeforeSubmitting(t *testing.T) {
	rig := newCompiledRunReadRig(t)
	worker, failure := rig.worker, rig.failure
	client := installCompiledDrainRecoveryClient(rig)
	run := failure.Notice.Run
	for range compiledGraphReadFailureLimit - 1 {
		require.False(t, rig.fail(t))
	}
	state := worker.compiledUnavailable[run]
	other := failure
	other.Notice.GraphRootOID = compiledDrainRecoveryOtherRoot
	progress, err := worker.recordCompiledRunReadFailure(t.Context(), other)
	require.EqualError(t, err, compiledGraphDrainIdentityError)
	require.False(t, progress)
	require.Same(t, state, worker.compiledUnavailable[run])
	require.Zero(t, client.polls)

	channel := worker.returnChannels[run]
	channel.certSHA256 = compiledDrainRecoveryOtherRoot
	progress, err = worker.recordCompiledRunReadFailure(t.Context(), failure)
	require.EqualError(t, err, workerRuntimeReturnIdentityError)
	require.False(t, progress)
	require.Nil(t, state.channel)
	require.Empty(t, client.proposals)
	channel.certSHA256 = failure.Bootstrap.ReturnCertSHA256

	pollErr := errors.New("initialization event is temporarily unreadable")
	client.pollErr = pollErr
	progress, err = worker.recordCompiledRunReadFailure(t.Context(), failure)
	require.ErrorIs(t, err, pollErr)
	require.False(t, progress)
	require.Empty(t, client.proposals)
	require.Nil(t, state.proposal)
	client.pollErr = nil

	event := &client.page.Events[0]
	event.GraphRootOID = compiledDrainRecoveryOtherRoot
	progress, err = worker.recordCompiledRunReadFailure(t.Context(), failure)
	require.EqualError(t, err, compiledGraphDrainPageError)
	require.False(t, progress)
	require.Empty(t, client.proposals)
	require.False(t, state.drained)

	event.GraphRootOID = failure.Notice.GraphRootOID
	worker.JoinIdentityKey = ed25519.PrivateKey(compiledDrainRecoveryKeyByte)
	progress, err = worker.recordCompiledRunReadFailure(t.Context(), failure)
	require.EqualError(t, err, choreographyDrainIdentityError)
	require.False(t, progress)
	require.Empty(t, client.proposals)
	require.Nil(t, state.proposal)

	seed := []byte(strings.Repeat(compiledDrainRecoveryKeyByte, ed25519.SeedSize))
	key := ed25519.NewKeyFromSeed(seed)
	worker.JoinIdentityKey = key
	require.True(t, rig.fail(t))
	require.Len(t, client.proposals, 1)
	proposal := client.proposals[0]
	require.Equal(t, event.LedgerOID, proposal.MembershipEpochOID)
	require.Equal(t, client.page.Head.OID, proposal.ExpectedLedgerOID)
	require.Equal(t, failure.Notice.GraphRootOID, proposal.GraphRootOID)
	require.Equal(t, worker.Report.AuthorityID, proposal.CapacityAuthorityID)
	signed, err := ChoreographyDrainSignableBytes(proposal)
	require.NoError(t, err)
	signature, err := base64.RawURLEncoding.DecodeString(proposal.IdentitySignature)
	require.NoError(t, err)
	require.True(t, ed25519.Verify(key.Public().(ed25519.PublicKey), signed, signature))
	require.Equal(t, 1, client.closed)
	require.True(t, state.drained)
}

func TestCompiledGraphDrainChangesProposalOnlyAfterSignedCursorAdvances(t *testing.T) {
	rig := newCompiledRunReadRig(t)
	worker, failure := rig.worker, rig.failure
	client := installCompiledDrainRecoveryClient(rig)
	for range compiledGraphReadFailureLimit - 1 {
		require.False(t, rig.fail(t))
	}
	state := worker.compiledUnavailable[failure.Notice.Run]
	client.refusal = choreographyDrainRefusalStale
	client.refusalHead = client.page.Head.OID

	progress, err := worker.recordCompiledRunReadFailure(t.Context(), failure)
	require.ErrorContains(t, err, choreographyDrainRefusalStale)
	require.False(t, progress)
	require.Len(t, client.proposals, 1)
	prior := client.proposals[0]
	require.NotNil(t, state.proposal)
	require.Equal(t, prior, *state.proposal)
	require.False(t, state.drained)

	client.refusalHead = compiledDrainRecoveryAdvancedHead
	progress, err = worker.recordCompiledRunReadFailure(t.Context(), failure)
	require.ErrorContains(t, err, choreographyDrainRefusalStale)
	require.False(t, progress)
	require.Equal(t, []ChoreographyDrainProposal{prior, prior}, client.proposals)
	require.Nil(t, state.proposal)
	require.False(t, state.drained)
	require.Equal(t, 1, client.polls)
	require.Zero(t, client.closed)

	client.page.Head.OID = compiledDrainRecoveryAdvancedHead
	client.refusal = ""
	require.True(t, rig.fail(t))
	require.Len(t, client.proposals, 3)
	replacement := client.proposals[2]
	require.NotEqual(t, prior.RequestID, replacement.RequestID)
	require.Equal(t, prior.MembershipEpochOID, replacement.MembershipEpochOID)
	require.Equal(t, compiledDrainRecoveryAdvancedHead, replacement.ExpectedLedgerOID)
	require.True(t, state.drained)
	require.Equal(t, 1, client.closed)
}
