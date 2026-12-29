//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func TestWorkerAcknowledgementRequiresItsExactCancellationReceipt(t *testing.T) {
	binding := testReturnBinding()
	fixture := newMailboxFixture(t)
	task := &claimedTask{assignment: Assignment{Header: Header{Run: binding.Run, Generation: binding.Generation, PlanDigest: binding.PlanDigest, Task: "build", Attempt: 1}},
		tip: ChainTip{Branch: "dispat-task", OID: "assignment"}, claimed: "claim"}
	client := &fakeWorkerReturn{}
	channel := &workerReturnChannel{binding: binding, client: client}
	worker := &Worker{Node: "node-a", ReturnSigner: fixture.signer, Log: zerolog.Nop(),
		returnChannels: map[string]*workerReturnChannel{binding.Run: channel}}
	request := taskAckReturnRequest{Task: task, CancelOID: "exact-cancel", Phase: "build", CommandStarted: true}
	var submitted []ChoreographyAckProposal
	lost := errors.New("ack reply unavailable")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	client.ack = func(p ChoreographyAckProposal) (ChoreographyReceipt, error) {
		submitted = append(submitted, p)
		return ChoreographyReceipt{}, lost
	}
	client.lookup = func(query ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error) {
		want, err := FormatAckReceiptQuery(submitted[0])
		require.NoError(t, err)
		require.Equal(t, want, query)
		cancel()
		return ChoreographyReceipt{}, false, nil
	}
	ack, err := worker.returnTaskAck(ctx, request)
	require.ErrorIs(t, err, context.Canceled)
	require.Empty(t, ack)
	require.Len(t, submitted, 1)

	exact := submitted[0]
	query, err := FormatAckReceiptQuery(exact)
	require.NoError(t, err)
	answer := testReturnReceipt(MessageAck, binding, exact.Task, exact.Attempt, exact.Node, exact.Branch,
		exact.ProposalID, query.ProposalDigest, "ack-oid")
	client.ack = func(got ChoreographyAckProposal) (ChoreographyReceipt, error) {
		require.Equal(t, exact, got)
		foreign := answer
		foreign.ProposalDigest = "another-cancel"
		return foreign, nil
	}
	ack, err = worker.returnTaskAck(t.Context(), request)
	require.ErrorContains(t, err, workerReturnAckReceiptError)
	require.Empty(t, ack)

	client.ack = func(got ChoreographyAckProposal) (ChoreographyReceipt, error) {
		require.Equal(t, exact, got)
		return answer, nil
	}
	ack, err = worker.returnTaskAck(t.Context(), request)
	require.NoError(t, err)
	require.Equal(t, "ack-oid", ack)
	require.Empty(t, fixture.remoteBranches(t))
}

func TestWorkerKeepsTheSlotWithoutContiguousTerminalEvidence(t *testing.T) {
	fixture, _, task, terminal, receipt := newHeldFinalityFixture(t)
	request := workerFinalityWaitRequest{Task: task, Channel: fixture.run.channel, Receipt: receipt, ProbeOnly: true}
	initial := receipt.Cursor
	for _, tc := range []struct {
		name string
		poll func(ChoreographyEventRequest) (ChoreographyEventPage, error)
		want string
	}{
		{name: "unavailable first node", poll: func(ChoreographyEventRequest) (ChoreographyEventPage, error) {
			return ChoreographyEventPage{}, errors.New("feed unavailable")
		}, want: "feed unavailable"},
		{name: "noncontiguous event", poll: func(ChoreographyEventRequest) (ChoreographyEventPage, error) {
			page := fixture.page(terminal)
			page.Events[0].Sequence++
			return page, nil
		}, want: workerReturnSequenceError},
		{name: "accepted result is not a terminal", poll: func(req ChoreographyEventRequest) (ChoreographyEventPage, error) {
			if req.Cursor != initial {
				return ChoreographyEventPage{Cursor: req.Cursor, Head: req.Cursor}, nil
			}
			result := terminal
			result.Kind = ChoreographyResultAccepted
			return fixture.page(result), nil
		}, want: "context canceled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture.client.poll = tc.poll
			err := fixture.worker.awaitNodeSlotDecisionUntil(t.Context(), request)
			require.ErrorContains(t, err, tc.want)
			held, err := fixture.worker.NodeSlots.Held(t.Context())
			require.NoError(t, err)
			require.Equal(t, []NodeSlotLease{task.slotLease}, held)
			require.False(t, task.slotSettled)
		})
	}
	fixture.client.poll = func(ChoreographyEventRequest) (ChoreographyEventPage, error) {
		return fixture.page(terminal), nil
	}
	require.NoError(t, fixture.worker.awaitNodeSlotDecisionUntil(t.Context(), request))
	require.True(t, task.slotSettled)
	fixture.requireNoHeldSlots(t)
	// The verified terminal was already applied. A repeat must not debit a
	// newly allocated lease, after the first release.
	require.NoError(t, fixture.worker.settleClaimedNodeSlot(t.Context(), task, strings.Repeat("d", 40)))
	fixture.requireNoHeldSlots(t)
}

func TestWorkerSlotRecoveryLocatorRejectsMismatchedBootstrapAndEndpoint(t *testing.T) {
	fixture := newCompiledRefreshFixture(t)
	ctx := t.Context()
	clientFailure := errors.New("claim response unavailable")
	fixture.client.claim = func(p ChoreographyClaimProposal) (ChoreographyReceipt, error) {
		fixture.proposals = append(fixture.proposals, p)
		return ChoreographyReceipt{}, clientFailure
	}
	_, err := fixture.worker.pickCompiledTasks(ctx, fixture.run)
	require.ErrorIs(t, err, clientFailure)
	require.Len(t, fixture.proposals, 1)
	proposal := fixture.proposals[0]
	pending := fixture.run.pending[proposal.Task]
	require.NotNil(t, pending)
	assignment := Assignment{Header: Header{Protocol: ChoreographyProtocolVersion, Kind: KindBuild,
		Run: proposal.Run, Task: proposal.Task, Attempt: proposal.Attempt, Branch: proposal.Branch},
		Weight: 1, BootstrapOID: fixture.run.bootstrapOID, GraphRootOID: fixture.run.rootOID}
	channel := fixture.run.channel
	want, err := fixture.worker.formatNodeSlotIntent(assignment, channel, proposal)
	require.NoError(t, err)
	require.Equal(t, pending.lease.Intent, want)

	broken := assignment
	broken.BootstrapOID = "different-bootstrap"
	got, err := fixture.worker.formatNodeSlotIntent(broken, channel, proposal)
	require.ErrorContains(t, err, workerReturnRecoveryIdentityError)
	require.Zero(t, got)

	otherBootstrap := *channel.bootstrap
	otherBootstrap.CoordinationEndpoint = "different-endpoint"
	other := &workerReturnChannel{binding: channel.binding, bootstrapOID: channel.bootstrapOID, bootstrap: &otherBootstrap}
	got, err = fixture.worker.formatNodeSlotIntent(assignment, other, proposal)
	require.ErrorContains(t, err, workerReturnRecoveryIdentityError)
	require.Zero(t, got)
	held, err := fixture.worker.NodeSlots.Held(ctx)
	require.NoError(t, err)
	require.Equal(t, []NodeSlotLease{pending.lease}, held)
}

func TestWorkerReconsidersARefusalWhoseFenceWasAlreadyPassed(t *testing.T) {
	binding := testReturnBinding()
	mailbox := &fakeMailbox{}
	worker := &Worker{Node: "node-a", Mailbox: mailbox, Log: zerolog.Nop(),
		slotForTask: map[string]string{"build-branch": "slot"}}
	channel := &workerReturnChannel{binding: binding,
		client: &fakeWorkerReturn{poll: func(ChoreographyEventRequest) (ChoreographyEventPage, error) {
			t.Error("no entries were parked, so there should be no retest poll")
			return ChoreographyEventPage{}, errors.New("unexpected poll")
		}}}
	run := &parkedReturnRun{channel: channel, cursor: ChoreographyEventCursor{OID: "already-applied", Sequence: 3},
		entries: map[string]*parkedReturnClaim{}}
	worker.parkedReturn = map[string]*parkedReturnRun{binding.Run: run}

	worker.parkRefusedClaim(parkedClaimRequest{Channel: channel, Branch: "build-branch",
		Assignment: Assignment{Header: Header{Run: binding.Run, Task: "build"}},
		Receipt: ChoreographyReceipt{Refused: true, RefusalReason: ChoreographyRefusalNotReady,
			FenceOID: "prior", FenceSequence: 2}})
	require.Equal(t, []string{"build-branch", "slot"}, mailbox.reconsidered)
	require.Empty(t, run.entries)
	require.False(t, worker.pollParkedReturnClaims(t.Context()))
	require.Empty(t, worker.parkedReturn)
	require.Empty(t, mailbox.written)
}
