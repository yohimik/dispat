//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	cancelRecoveryTask           = "core:build"
	cancelRecoveryForeignTip     = "different-claim"
	cancelRecoveryClaimOID       = "accepted-claim"
	cancelRecoveryCancelOID      = "signed-cancel"
	cancelRecoveryBootstrapDigit = "c"
	cancelRecoveryReadFailure    = "cannot read the cancellation object"
	cancelRecoveryIgnoredMessage = "withdrawn work this node is not running"
	cancelRecoveryReadPrefix     = "read:"
	cancelRecoveryAckFailure     = "the cancelled task could not be acknowledged"
	cancelRecoveryOnce           = 1
	cancelRecoveryFirstLink      = 0
	cancelRecoverySlotCount      = 1
	cancelRecoveryOfferFailure   = "offering"
)

func TestProbeRefusalDropsOnlyTheUncreatedCleanupLease(t *testing.T) {
	ctx := t.Context()
	fixture := newCoordinatorFixture(t, testLimits, answeredPreflight)
	coordinator := fixture.coordinator
	mailbox := fixture.orchestrator
	node := coordinator.Links[cancelRecoveryFirstLink].Name
	controlBranch := FormatBranch(node, KindBuild, time.Now())
	controlOID, err := assign(ctx, mailbox.mailbox, probeAssignment(node, controlBranch))
	require.NoError(t, err)
	coordinator.recordOwnedRef(ctx, ownedRefStep{node: node, branch: controlBranch, oid: controlOID})
	transport := &faultyTransport{LocalGitx: mailbox.git, answer: gitx.ErrRemoteRefused}
	mailbox.mailbox.remote = transport

	err = coordinator.Preflight(ctx, nil)

	require.ErrorContains(t, err, cancelRecoveryOfferFailure)
	require.Equal(t, cancelRecoveryOnce, transport.pushes)
	require.Equal(t, []gitx.BranchLease{{Branch: controlBranch, ExpectedOld: controlOID}}, coordinator.owned[node])
	require.Equal(t, []string{controlBranch}, mailbox.remoteBranches(t))
	mailbox.mailbox.remote = mailbox.git
	require.NoError(t, coordinator.Close(ctx))
	require.Empty(t, mailbox.remoteBranches(t))
}

func TestWorkerWithdrawalLeavesCapacityHeldWhenAcknowledgementCannotSettle(t *testing.T) {
	ctx := t.Context()
	binding := testReturnBinding()
	branch := FormatChoreographyTaskBranch(binding.Run, cancelRecoveryTask)
	assignment := validProbe(branch)
	assignment.Protocol, assignment.Kind, assignment.Task = ChoreographyProtocolVersion, KindBuild, cancelRecoveryTask
	assignment.PlanDigest, assignment.GraphDigest = binding.PlanDigest, binding.GraphDigest
	assignment.BootstrapOID = strings.Repeat(cancelRecoveryBootstrapDigit, nodeSlotSHA1HexCharacters)
	tip := ChainTip{Branch: branch, Kind: MessageAssignment, OID: nodeSlotsErrorsEvidenceOID}
	worker, mailbox := newWorkerFixture(t, branch, tip, assignment)
	authority, err := OpenNodeSlotAuthority(ctx, nodeSlotsErrorsRoot(t), worker.Node, cancelRecoverySlotCount)
	require.NoError(t, err)
	lease, acquired, err := authority.TryReserve(ctx, NodeSlotIntent{Run: assignment.Run, Task: assignment.Task,
		Attempt: assignment.Attempt, Weight: nodeSlotMinimumWeight})
	require.NoError(t, err)
	require.True(t, acquired)
	worker.NodeSlots = authority
	worker.ReturnSigner, err = NewSigner(t.Name())
	require.NoError(t, err)
	var logs bytes.Buffer
	worker.Log = zerolog.New(&logs)
	work, stop := context.WithCancel(ctx)
	defer stop()
	var stops, acknowledgements int
	task := &claimedTask{assignment: assignment, tip: tip, claimed: cancelRecoveryClaimOID, expectedTip: cancelRecoveryClaimOID,
		slotLease: lease, stop: func() { stops++; stop() }}
	t.Cleanup(worker.registerClaim(task))
	task.reportPhase(release.PartCommands, true)
	client := &fakeWorkerReturn{ack: func(proposal ChoreographyAckProposal) (ChoreographyReceipt, error) {
		acknowledgements++
		require.Equal(t, cancelRecoveryCancelOID, proposal.CancelOID)
		require.True(t, proposal.CommandStarted)
		require.Equal(t, release.PartCommands, proposal.Phase)
		query, err := FormatAckReceiptQuery(proposal)
		require.NoError(t, err)
		return testReturnReceipt(MessageAck, binding, proposal.Task, proposal.Attempt, proposal.Node,
			proposal.Branch, proposal.ProposalID, query.ProposalDigest, handoverTestEvidence), nil
	}}
	worker.returnChannels = map[string]*workerReturnChannel{assignment.Run: {binding: binding, client: client,
		bootstrapOID: assignment.BootstrapOID, bootstrap: &RunBootstrap{Protocol: ChoreographyProtocolVersion,
			Mode: workerCompiledBootstrapMode, ChoreographyRunBinding: binding, CoordinationEndpoint: worker.Endpoint}}}
	cancel := ChainTip{Branch: branch, Kind: MessageCancel, OID: cancelRecoveryCancelOID,
		Previous: MessageClaim, PreviousOID: cancelRecoveryClaimOID}
	wrong := cancel
	wrong.PreviousOID = cancelRecoveryForeignTip
	require.False(t, worker.observeWithdrawal(ctx, wrong))
	require.Contains(t, logs.String(), cancelRecoveryIgnoredMessage)

	mailbox.unreadable[cancelRecoveryReadPrefix+branch] = errors.New(cancelRecoveryReadFailure)
	require.False(t, worker.observeWithdrawal(ctx, cancel))
	require.Contains(t, logs.String(), string(ReasonUnreadable))
	require.NoError(t, work.Err())
	delete(mailbox.unreadable, cancelRecoveryReadPrefix+branch)
	mailbox.documents[branch] = mustMarshal(t, Withdrawal{Header: assignment.Header, Assignment: tip.OID, Tip: task.claimed})
	require.True(t, worker.observeWithdrawal(ctx, cancel))
	require.ErrorIs(t, work.Err(), context.Canceled)
	require.False(t, worker.observeWithdrawal(ctx, cancel))
	require.Equal(t, cancelRecoveryOnce, stops)
	require.Zero(t, acknowledgements)

	worker.acknowledgeCancellation(work, task, worker.Log)

	require.Equal(t, cancelRecoveryOnce, acknowledgements)
	require.ErrorContains(t, worker.Err(), workerReturnCursorError)
	require.Contains(t, logs.String(), cancelRecoveryAckFailure)
	require.Empty(t, mailbox.written)
	held, err := authority.Held(ctx)
	require.NoError(t, err)
	require.Equal(t, []NodeSlotLease{lease}, held)
}
