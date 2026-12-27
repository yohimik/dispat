//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func TestWorkerKeepsColdClaimCapacityUntilExactReceipt(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	require.NoError(t, os.Chmod(root, 0o700))
	authority, err := OpenNodeSlotAuthority(ctx, root, "node-a", 1)
	require.NoError(t, err)
	rival, err := OpenNodeSlotAuthority(ctx, root, "node-a", 1)
	require.NoError(t, err)
	binding := testReturnBinding()
	branch := FormatChoreographyTaskBranch(binding.Run, "pkg:build")
	assignment := Assignment{Header: Header{Protocol: ChoreographyProtocolVersion, Kind: KindBuild,
		Run: binding.Run, Generation: binding.Generation, PlanDigest: binding.PlanDigest,
		Node: "node-a", Task: "pkg:build", Attempt: 1, Branch: branch},
		Weight: 1, GraphDigest: binding.GraphDigest, BootstrapOID: strings.Repeat("c", 40)}
	tip := ChainTip{Branch: branch, OID: strings.Repeat("a", 40)}
	signer, err := NewSigner("hunter2")
	require.NoError(t, err)
	var logs bytes.Buffer
	mailbox := &fakeMailbox{}
	lostReply := errors.New("claim response was interrupted")
	var original ChoreographyClaimProposal
	client := &fakeWorkerReturn{
		claim: func(proposal ChoreographyClaimProposal) (ChoreographyReceipt, error) {
			original = proposal
			return ChoreographyReceipt{}, lostReply
		},
		lookup: func(ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error) {
			return ChoreographyReceipt{}, false, nil
		},
		poll: func(ChoreographyEventRequest) (ChoreographyEventPage, error) {
			return ChoreographyEventPage{Head: ChoreographyEventCursor{OID: strings.Repeat("d", 40)}}, nil
		},
	}
	const endpoint = "file:///canonical-mailbox"
	channel := &workerReturnChannel{binding: binding, bootstrapOID: assignment.BootstrapOID, client: client,
		bootstrap: &RunBootstrap{Protocol: ChoreographyProtocolVersion, Mode: workerCompiledBootstrapMode,
			ChoreographyRunBinding: binding, CoordinationEndpoint: endpoint}}
	worker := &Worker{Node: assignment.Node, Endpoint: endpoint, ReturnSigner: signer, Mailbox: mailbox,
		Report: NodeReport{AuthorityID: authority.AuthorityID()}, NodeSlots: authority,
		returnChannels: map[string]*workerReturnChannel{binding.Run: channel},
		slots:          make(chan struct{}, 1), Seen: newWorkerReplayRecord(t), Log: zerolog.New(&logs).Level(zerolog.DebugLevel)}
	started, err := worker.takeTask(ctx, tip, assignment)
	require.NoError(t, err)
	require.False(t, started)
	pending := worker.pendingReturn[branch]
	require.NotNil(t, pending)
	require.Equal(t, original, pending.proposal)
	held, err := rival.Held(ctx)
	require.NoError(t, err)
	require.Len(t, held, 1)
	assertRetained := func(t *testing.T) {
		t.Helper()
		require.Same(t, pending, worker.pendingReturn[branch])
		require.Equal(t, original, pending.proposal)
		require.False(t, worker.Seen.IsSeen(assignment.Run, assignment.Task, assignment.Attempt))
		require.Len(t, worker.slots, 1)
		current, err := rival.Held(ctx)
		require.NoError(t, err)
		require.Equal(t, held, current)
		require.Empty(t, mailbox.written)
	}
	delete(worker.returnChannels, binding.Run)
	require.False(t, worker.settlePendingReturnClaims(ctx))
	require.Contains(t, logs.String(), workerReturnPendingChannelErrorMessage)
	assertRetained(t)
	worker.returnChannels[binding.Run] = channel

	validRefusal := refusedReturnClaim(t, binding, original)
	validRefusal.FenceOID = strings.Repeat("b", 40)
	query, err := FormatClaimReceiptQuery(original)
	require.NoError(t, err)
	accepted := testReturnReceipt(choreographyClaimKind, binding, original.Task, original.Attempt, original.Node,
		original.Branch, original.ProposalID, query.ProposalDigest, strings.Repeat("e", 40))
	for _, tc := range []struct {
		name, reason       string
		refusal, recovered bool
		change             func(*ChoreographyReceipt)
	}{
		{"missing commit", workerReturnClaimMissingOIDReason, false, false, func(r *ChoreographyReceipt) { r.OID = "" }},
		{"foreign run", workerReturnClaimWrongRunReason, false, true, func(r *ChoreographyReceipt) { r.Run = "other-run" }},
		{"different proposal digest", workerReturnClaimWrongIdentityReason, false, true, func(r *ChoreographyReceipt) { r.ProposalDigest = "another-digest" }},
		{"ambiguous status", workerReturnClaimWrongStateReason, false, true, func(r *ChoreographyReceipt) { r.Refused = true }},
		{"unadvanced commit", workerReturnClaimUnadvancedReason, false, false, func(r *ChoreographyReceipt) { r.OID = original.ExpectedOID }},
		{"contradictory fence", workerReturnClaimFenceReason, false, false, func(r *ChoreographyReceipt) { r.FenceOID = validRefusal.FenceOID }},
		{"wrong terminal flag", workerReturnRefusalTerminalReason, true, false, func(r *ChoreographyReceipt) { r.Terminal = true }},
		{"different ref for refusal", workerReturnRefusalWrongOIDReason, true, false, func(r *ChoreographyReceipt) { r.OID = accepted.OID }},
		{"missing refusal fence", workerReturnRefusalNoFenceReason, true, true, func(r *ChoreographyReceipt) { r.FenceOID = "" }},
		{"unbound capacity", workerReturnCapacityResourceError, true, true, func(r *ChoreographyReceipt) { r.RefusalReason = ChoreographyRefusalCapacity }},
		{"unknown refusal", workerReturnRefusalReasonError, true, false, func(r *ChoreographyReceipt) { r.RefusalReason = "unknown-reason" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := accepted
			if tc.refusal {
				response = validRefusal
			}
			tc.change(&response)
			client.claim = func(proposal ChoreographyClaimProposal) (ChoreographyReceipt, error) {
				require.Equal(t, original, proposal)
				if tc.recovered {
					return ChoreographyReceipt{}, lostReply
				}
				return response, nil
			}
			client.lookup = func(received ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error) {
				require.True(t, tc.recovered)
				require.Equal(t, query, received)
				return response, true, nil
			}
			logs.Reset()
			require.False(t, worker.settlePendingReturnClaims(ctx))
			require.Contains(t, logs.String(), tc.reason)
			assertRetained(t)
		})
	}

	rivalIntent := NodeSlotIntent{Run: "rival-run", Task: "rival:build", Attempt: 1, Weight: 1}
	_, available, err := rival.TryReserve(ctx, rivalIntent)
	require.NoError(t, err)
	require.False(t, available)
	client.claim = func(proposal ChoreographyClaimProposal) (ChoreographyReceipt, error) {
		require.Equal(t, original, proposal)
		return validRefusal, nil
	}
	require.True(t, worker.settlePendingReturnClaims(ctx))
	require.False(t, worker.settlePendingReturnClaims(ctx), "the exact refusal is consumed once")
	require.Empty(t, worker.pendingReturn)
	require.Empty(t, worker.slots)
	require.False(t, worker.Seen.IsSeen(assignment.Run, assignment.Task, assignment.Attempt))
	_, available, err = rival.TryReserve(ctx, rivalIntent)
	require.NoError(t, err)
	require.True(t, available)
}
