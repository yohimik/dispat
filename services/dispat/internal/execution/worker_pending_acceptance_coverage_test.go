//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	pendingAcceptanceTask      = "core:compile"
	pendingAcceptanceAccepted  = "accepted-exact-claim"
	pendingAcceptanceAnother   = "other-attempt"
	pendingAcceptanceCancel    = "accepted-cancel"
	pendingAcceptanceCapacity  = 1
	pendingAcceptanceEpochHex  = "c"
	pendingAcceptanceAckHex    = "d"
	pendingAcceptanceEndHex    = "e"
	pendingAcceptanceBootstrap = "f"
	pendingAcceptanceEpochSeq  = uint64(1)
	pendingAcceptanceAckSeq    = uint64(2)
	pendingAcceptanceEndSeq    = uint64(3)
	pendingAcceptanceCallCount = 4
	pendingAcceptanceAckCount  = 1
)

func TestPendingAcceptedClaimKeepsCapacityUntilExactCancellationSettles(t *testing.T) {
	ctx := t.Context()
	binding := testReturnBinding()
	branch := FormatChoreographyTaskBranch(binding.Run, pendingAcceptanceTask)
	tip := ChainTip{Branch: branch, OID: nodeSlotsErrorsEvidenceOID, Kind: MessageAssignment}
	assignment := validProbe(branch)
	assignment.Protocol, assignment.Kind, assignment.Task = ChoreographyProtocolVersion, KindBuild, pendingAcceptanceTask
	assignment.PlanDigest, assignment.GraphDigest = binding.PlanDigest, binding.GraphDigest
	assignment.BootstrapOID = strings.Repeat(pendingAcceptanceBootstrap, nodeSlotSHA1HexCharacters)
	assignment.Weight = nodeSlotMinimumWeight
	worker, mailbox := newWorkerFixture(t, branch, tip, assignment)
	authority, err := OpenNodeSlotAuthority(ctx, nodeSlotsErrorsRoot(t), worker.Node, pendingAcceptanceCapacity)
	require.NoError(t, err)
	worker.NodeSlots, worker.Report.AuthorityID = authority, authority.AuthorityID()
	worker.ReturnSigner, err = NewSigner(t.Name())
	require.NoError(t, err)
	worker.slots = make(chan struct{}, pendingAcceptanceCapacity)
	var logs bytes.Buffer
	worker.Log = zerolog.New(&logs)
	epoch := ChoreographyEventCursor{OID: strings.Repeat(pendingAcceptanceEpochHex, nodeSlotSHA1HexCharacters), Sequence: pendingAcceptanceEpochSeq}
	ack := ChoreographyEventCursor{OID: strings.Repeat(pendingAcceptanceAckHex, nodeSlotSHA1HexCharacters), Sequence: pendingAcceptanceAckSeq}
	terminal := ChoreographyEventCursor{OID: strings.Repeat(pendingAcceptanceEndHex, nodeSlotSHA1HexCharacters), Sequence: pendingAcceptanceEndSeq}
	var original ChoreographyClaimProposal
	var submits, acks int
	client := &fakeWorkerReturn{
		claim: func(proposal ChoreographyClaimProposal) (ChoreographyReceipt, error) {
			if submits == 0 {
				original = proposal
			}
			submits++
			require.Equal(t, original, proposal)
			query, err := FormatClaimReceiptQuery(proposal)
			require.NoError(t, err)
			return testReturnReceipt(choreographyClaimKind, binding, proposal.Task, proposal.Attempt, proposal.Node,
				proposal.Branch, proposal.ProposalID, query.ProposalDigest, pendingAcceptanceAccepted), nil
		},
		ack: func(proposal ChoreographyAckProposal) (ChoreographyReceipt, error) {
			acks++
			require.Equal(t, pendingAcceptanceCancel, proposal.CancelOID)
			require.False(t, proposal.CommandStarted)
			require.Equal(t, release.PartInputs, proposal.Phase)
			query, err := FormatAckReceiptQuery(proposal)
			require.NoError(t, err)
			receipt := testReturnReceipt(MessageAck, binding, proposal.Task, proposal.Attempt, proposal.Node,
				proposal.Branch, proposal.ProposalID, query.ProposalDigest, ack.OID)
			receipt.Cursor = ack
			return receipt, nil
		},
		poll: func(request ChoreographyEventRequest) (ChoreographyEventPage, error) {
			if request.Cursor == (ChoreographyEventCursor{}) {
				return ChoreographyEventPage{Head: epoch}, nil
			}
			require.Equal(t, ack, request.Cursor)
			return ChoreographyEventPage{Cursor: terminal, Events: []ChoreographyEvent{{
				Sequence: terminal.Sequence, Kind: ChoreographyTerminal, Task: assignment.Task,
				Attempt: assignment.Attempt, Node: assignment.Node, TaskOID: terminal.OID, ResultReceiptOID: ack.OID,
			}}}, nil
		},
	}
	worker.returnChannels = map[string]*workerReturnChannel{binding.Run: {binding: binding, client: client,
		bootstrapOID: assignment.BootstrapOID, bootstrap: &RunBootstrap{Protocol: ChoreographyProtocolVersion,
			Mode: workerCompiledBootstrapMode, ChoreographyRunBinding: binding, CoordinationEndpoint: worker.Endpoint}}}
	delete(mailbox.tips, branch)
	started, err := worker.takeTask(ctx, tip, assignment)
	require.NoError(t, err)
	require.False(t, started)
	pending := worker.pendingReturn[branch]
	require.NotNil(t, pending)

	mailbox.tips[branch] = ChainTip{Branch: branch, OID: pendingAcceptanceAnother, Kind: MessageClaim}
	require.False(t, worker.settlePendingReturnClaims(ctx))
	require.Contains(t, logs.String(), workerReturnClaimAwaitTaskMessage)
	mailbox.tips[branch] = ChainTip{Branch: branch, OID: pendingAcceptanceCancel,
		Kind: MessageCancel, Previous: MessageClaim, PreviousOID: pendingAcceptanceAccepted}
	mailbox.documents[branch] = mustMarshal(t, Withdrawal{Header: assignment.Header,
		Assignment: pendingAcceptanceAnother, Tip: pendingAcceptanceAccepted})
	require.False(t, worker.settlePendingReturnClaims(ctx))
	require.Contains(t, logs.String(), string(ReasonReplay))
	require.Same(t, pending, worker.pendingReturn[branch])
	require.Zero(t, acks)
	require.Len(t, worker.slots, pendingAcceptanceCapacity)
	held, err := authority.Held(ctx)
	require.NoError(t, err)
	require.Equal(t, []NodeSlotLease{pending.lease}, held)

	mailbox.documents[branch] = mustMarshal(t, Withdrawal{Header: assignment.Header,
		Assignment: tip.OID, Tip: pendingAcceptanceAccepted})
	require.True(t, worker.settlePendingReturnClaims(ctx))
	require.Equal(t, pendingAcceptanceCallCount, submits)
	require.Equal(t, pendingAcceptanceAckCount, acks)
	require.Empty(t, worker.pendingReturn)
	require.Empty(t, worker.slots)
	held, err = authority.Held(ctx)
	require.NoError(t, err)
	require.Empty(t, held)
	require.True(t, worker.Seen.IsSeen(assignment.Run, assignment.Task, assignment.Attempt))
	require.Empty(t, mailbox.written)
}
