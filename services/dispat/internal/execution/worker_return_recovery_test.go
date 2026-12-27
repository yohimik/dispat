//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

const (
	returnRecoveryNode              = "node-a"
	returnRecoveryBuildTask         = "pkg:build"
	returnRecoveryTestTask          = "pkg:test"
	returnRecoveryRecordTask        = "pkg:record"
	returnRecoveryFirstSlot         = "slot-build"
	returnRecoverySecondSlot        = "slot-test"
	returnRecoveryThirdSlot         = "slot-record"
	returnRecoveryEndpoint          = "file:///canonical-mailbox"
	returnRecoveryLookupFailure     = "receipt lookup disconnected"
	returnRecoveryClaimReplyFailure = "claim reply disconnected"
	returnRecoveryReadFailure       = "ledger event read disconnected"
	returnRecoveryFirstCursor       = uint64(1)
	returnRecoveryEarlierDecision   = uint64(2)
	returnRecoveryRefusalFence      = uint64(3)
	returnRecoveryRetryDecision     = uint64(4)
	returnRecoveryStopCursor        = uint64(5)
	returnRecoveryFirstOID          = "ledger-initial"
	returnRecoveryEarlierOID        = "ledger-earlier"
	returnRecoveryFenceOID          = "ledger-fence"
	returnRecoveryRetryOID          = "ledger-retry"
	returnRecoveryStopOID           = "ledger-stop"
	returnRecoveryEarlierTaskOID    = "earlier-task-decision"
	returnRecoveryTaskOID           = "task-decision"
	returnRecoverySlotCount         = 1
	returnRecoveryLookupCount       = 1
	returnRecoveryClaimCount        = 4
	returnRecoveryFirstClaimCall    = 1
	returnRecoverySecondAttempt     = 2
	returnRecoveryWrongEffect       = "other-effect"
	returnRecoveryLocalEffect       = "b"
	returnRecoveryLocalFinality     = "c"
	returnRecoveryLocalEpoch        = "d"
	returnRecoveryNotPolled         = "direct task waiter must use its task cursor"
)

func TestWorkerParkedRefusalsFollowOnlyNewContiguousDecisions(t *testing.T) {
	binding := testReturnBinding()
	buildBranch := FormatChoreographyTaskBranch(binding.Run, returnRecoveryBuildTask)
	testBranch := FormatChoreographyTaskBranch(binding.Run, returnRecoveryTestTask)
	recordBranch := FormatChoreographyTaskBranch(binding.Run, returnRecoveryRecordTask)
	initial := ChoreographyEventCursor{OID: returnRecoveryFirstOID, Sequence: returnRecoveryFirstCursor}
	earlier := ChoreographyEventCursor{OID: returnRecoveryEarlierOID, Sequence: returnRecoveryEarlierDecision}
	fence := ChoreographyEventCursor{OID: returnRecoveryFenceOID, Sequence: returnRecoveryRefusalFence}
	retried := ChoreographyEventCursor{OID: returnRecoveryRetryOID, Sequence: returnRecoveryRetryDecision}
	stopping := ChoreographyEventCursor{OID: returnRecoveryStopOID, Sequence: returnRecoveryStopCursor}
	var page ChoreographyEventPage
	var readError error
	wantCursor := initial
	mailbox := &fakeMailbox{}
	var logs bytes.Buffer
	client := &fakeWorkerReturn{poll: func(request ChoreographyEventRequest) (ChoreographyEventPage, error) {
		require.Equal(t, binding, request.ChoreographyRunBinding)
		require.Equal(t, wantCursor, request.Cursor)
		return page, readError
	}}
	channel := &workerReturnChannel{binding: binding, client: client}
	worker := &Worker{Node: returnRecoveryNode, Mailbox: mailbox, Log: zerolog.New(&logs),
		slotForTask: map[string]string{buildBranch: returnRecoveryFirstSlot, testBranch: returnRecoverySecondSlot,
			recordBranch: returnRecoveryThirdSlot}}
	for _, park := range []struct {
		task, branch, reason string
		fence                ChoreographyEventCursor
	}{
		{task: returnRecoveryTestTask, branch: testBranch, reason: ChoreographyRefusalBusy, fence: initial},
		{task: returnRecoveryBuildTask, branch: buildBranch, reason: ChoreographyRefusalBusy, fence: fence},
		{task: returnRecoveryRecordTask, branch: recordBranch, reason: ChoreographyRefusalNotReady, fence: fence},
	} {
		worker.parkRefusedClaim(parkedClaimRequest{Channel: channel, Branch: park.branch,
			Assignment: Assignment{Header: Header{Run: binding.Run, Task: park.task}}, Receipt: ChoreographyReceipt{
				Refused: true, RefusalReason: park.reason, FenceOID: park.fence.OID, FenceSequence: park.fence.Sequence}})
	}

	readError = errors.New(returnRecoveryReadFailure)
	require.False(t, worker.pollParkedReturnClaims(t.Context()))
	require.Contains(t, logs.String(), workerReturnParkedAwaitMessage)
	readError = nil
	event := ChoreographyEvent{Kind: ChoreographyRetryReady, Task: returnRecoveryBuildTask,
		Attempt: nodeSlotMinimumAttemptCount, TaskOID: returnRecoveryEarlierTaskOID}
	event.Sequence = earlier.Sequence
	page = ChoreographyEventPage{Cursor: fence, Events: []ChoreographyEvent{event}}
	require.False(t, worker.pollParkedReturnClaims(t.Context()))
	require.Contains(t, logs.String(), workerReturnParkedPageErrorMessage)
	page.Cursor = earlier
	page.Events[0].Sequence = fence.Sequence
	require.False(t, worker.pollParkedReturnClaims(t.Context()))
	require.Contains(t, logs.String(), workerReturnParkedSequenceErrorMessage)
	require.Empty(t, mailbox.reconsidered)

	page = ChoreographyEventPage{Cursor: earlier, Events: []ChoreographyEvent{event}}
	require.False(t, worker.pollParkedReturnClaims(t.Context()))
	require.Empty(t, mailbox.reconsidered, "a decision before the refusal fence cannot rearm the offer")
	wantCursor = earlier
	newDecision := event
	newDecision.Sequence, newDecision.Attempt = retried.Sequence, returnRecoverySecondAttempt
	newDecision.TaskOID = returnRecoveryTaskOID
	page = ChoreographyEventPage{Cursor: retried, Events: []ChoreographyEvent{
		{Sequence: fence.Sequence, Kind: ChoreographyClaimAccepted, Task: returnRecoveryBuildTask,
			Attempt: returnRecoverySecondAttempt, TaskOID: returnRecoveryTaskOID},
		newDecision,
	}}
	require.True(t, worker.pollParkedReturnClaims(t.Context()))
	require.ElementsMatch(t, []string{buildBranch, returnRecoveryFirstSlot, recordBranch, returnRecoveryThirdSlot},
		mailbox.reconsidered)
	require.Equal(t, map[string]string{testBranch: returnRecoverySecondSlot}, worker.slotForTask)
	require.Contains(t, worker.parkedReturn[binding.Run].entries, testBranch)

	wantCursor = retried
	page = ChoreographyEventPage{Cursor: stopping, Events: []ChoreographyEvent{
		{Sequence: stopping.Sequence, Kind: ChoreographyRunStopping},
	}}
	require.True(t, worker.pollParkedReturnClaims(t.Context()))
	require.Empty(t, worker.parkedReturn)
	require.Empty(t, worker.slotForTask)
	require.ElementsMatch(t, []string{buildBranch, returnRecoveryFirstSlot, recordBranch, returnRecoveryThirdSlot},
		mailbox.reconsidered, "stopping discards the parked offer without rearming it")
	require.Empty(t, mailbox.written)
}

func TestWorkerPendingRefusalRetriesAfterTheSlotJournalRecovers(t *testing.T) {
	ctx := t.Context()
	binding := testReturnBinding()
	branch := FormatChoreographyTaskBranch(binding.Run, returnRecoveryBuildTask)
	tip := ChainTip{Branch: branch, OID: nodeSlotsErrorsEvidenceOID, Kind: MessageAssignment}
	bootstrapOID := strings.Repeat(returnRecoveryLocalFinality, nodeSlotSHA1HexCharacters)
	assignment := Assignment{Header: Header{Protocol: ChoreographyProtocolVersion, Kind: KindBuild,
		Run: binding.Run, Generation: binding.Generation, PlanDigest: binding.PlanDigest,
		Task: returnRecoveryBuildTask, Node: returnRecoveryNode, Attempt: nodeSlotMinimumAttemptCount, Branch: branch},
		Weight: nodeSlotMinimumWeight, GraphDigest: binding.GraphDigest, BootstrapOID: bootstrapOID}
	authority, err := OpenNodeSlotAuthority(ctx, nodeSlotsErrorsRoot(t), returnRecoveryNode, returnRecoverySlotCount)
	require.NoError(t, err)
	signer, err := NewSigner(t.Name())
	require.NoError(t, err)
	var logs bytes.Buffer
	mailbox := &fakeMailbox{}
	worker := &Worker{Node: returnRecoveryNode, Endpoint: returnRecoveryEndpoint, ReturnSigner: signer,
		Report: NodeReport{AuthorityID: authority.AuthorityID()}, NodeSlots: authority, Log: zerolog.New(&logs),
		Seen: newWorkerReplayRecord(t), Mailbox: mailbox, slots: make(chan struct{}, returnRecoverySlotCount),
		slotForTask: map[string]string{branch: returnRecoveryFirstSlot}}
	var original ChoreographyClaimProposal
	var lookupCalls, claimCalls int
	isScopeWrong := true
	client := &fakeWorkerReturn{
		poll: func(ChoreographyEventRequest) (ChoreographyEventPage, error) {
			return ChoreographyEventPage{Head: ChoreographyEventCursor{
				OID: strings.Repeat(returnRecoveryLocalEpoch, nodeSlotSHA1HexCharacters)}}, nil
		},
		claim: func(proposal ChoreographyClaimProposal) (ChoreographyReceipt, error) {
			claimCalls++
			if claimCalls == returnRecoveryFirstClaimCall {
				original = proposal
				return ChoreographyReceipt{}, errors.New(returnRecoveryClaimReplyFailure)
			}
			require.Equal(t, original, proposal)
			receipt := refusedReturnClaim(t, binding, proposal)
			receipt.FenceOID = handoverTestEvidence
			receipt.RefusalReason = ChoreographyRefusalBusy
			if isScopeWrong {
				receipt.CapacityScope = compiledCapacityScopeNode
			}
			return receipt, nil
		},
		lookup: func(query ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error) {
			lookupCalls++
			want, err := FormatClaimReceiptQuery(original)
			require.NoError(t, err)
			require.Equal(t, want, query)
			return ChoreographyReceipt{}, false, errors.New(returnRecoveryLookupFailure)
		},
	}
	worker.returnChannels = map[string]*workerReturnChannel{binding.Run: {binding: binding, client: client,
		bootstrapOID: bootstrapOID, bootstrap: &RunBootstrap{Protocol: ChoreographyProtocolVersion,
			Mode: workerCompiledBootstrapMode, ChoreographyRunBinding: binding, CoordinationEndpoint: returnRecoveryEndpoint}}}

	started, err := worker.takeTask(ctx, tip, assignment)
	require.NoError(t, err)
	require.False(t, started)
	pending := worker.pendingReturn[branch]
	require.NotNil(t, pending)
	require.Contains(t, logs.String(), returnRecoveryLookupFailure)

	require.False(t, worker.settlePendingReturnClaims(ctx))
	require.Contains(t, logs.String(), workerReturnCapacityScopeError)
	isScopeWrong = false
	lock := filepath.Join(authority.dir, nodeSlotLockFileName)
	require.NoError(t, os.Chmod(lock, nodeSlotsErrorsPublicFile))
	require.False(t, worker.settlePendingReturnClaims(ctx))
	require.Contains(t, logs.String(), workerReturnRefusalSlotErrorMessage)
	require.NoError(t, os.Chmod(lock, nodeSlotPrivateFileMode))
	require.Same(t, pending, worker.pendingReturn[branch])
	require.Len(t, worker.slots, returnRecoverySlotCount)
	require.Empty(t, worker.parkedReturn)
	held, err := authority.Held(ctx)
	require.NoError(t, err)
	require.Equal(t, []NodeSlotLease{pending.lease}, held)

	require.True(t, worker.settlePendingReturnClaims(ctx))
	require.Equal(t, returnRecoveryClaimCount, claimCalls)
	require.Equal(t, returnRecoveryLookupCount, lookupCalls)
	require.Empty(t, worker.pendingReturn)
	require.Empty(t, worker.slots)
	held, err = authority.Held(ctx)
	require.NoError(t, err)
	require.Empty(t, held)
	require.Contains(t, worker.parkedReturn[binding.Run].entries, branch)
	require.Equal(t, returnRecoveryFirstSlot, worker.slotForTask[branch])
	require.False(t, worker.Seen.IsSeen(assignment.Run, assignment.Task, assignment.Attempt))
	require.Empty(t, mailbox.reconsidered)
	require.Empty(t, mailbox.written)
}

func TestWorkerDirectTaskWaitKeepsSlotUntilItsExactPickupDecision(t *testing.T) {
	ctx := t.Context()
	journal := newHandoverJournal(t, nodeSlotsErrorsCapacity)
	control := journal.reserve(returnRecoveryRecordTask, nodeSlotMinimumWeight)
	intent := nodeSlotsErrorsIntent(returnRecoveryBuildTask)
	intent.PickupID = NewChoreographyPickupID()
	lease, acquired, err := journal.a.TryReserve(ctx, intent)
	require.NoError(t, err)
	require.True(t, acquired)
	assignment := Assignment{Header: Header{Run: intent.Run, Task: intent.Task, Attempt: intent.Attempt}}
	task := &claimedTask{assignment: assignment, slotLease: lease}
	worker := &Worker{Node: nodeSlotsErrorsNode, NodeSlots: journal.a, Log: zerolog.Nop()}
	receipt := ChoreographyReceipt{Accepted: true, OID: nodeSlotsErrorsEvidenceOID,
		Cursor: ChoreographyEventCursor{OID: returnRecoveryFirstOID, Sequence: returnRecoveryFirstCursor}}
	client := &returnRecoveryTaskWaiter{fakeWorkerReturn: &fakeWorkerReturn{
		poll: func(ChoreographyEventRequest) (ChoreographyEventPage, error) {
			t.Fatal(returnRecoveryNotPolled)
			return ChoreographyEventPage{}, nil
		},
	}}
	channel := &workerReturnChannel{client: client}
	decision := ChoreographyEvent{Kind: ChoreographyTerminal, Task: intent.Task, Attempt: intent.Attempt, Node: worker.Node,
		PickupID: intent.PickupID, ResultReceiptOID: receipt.OID, TaskOID: strings.Repeat(returnRecoveryLocalEffect, nodeSlotSHA1HexCharacters)}
	invalidDecision := decision
	invalidDecision.Sequence = returnRecoveryEarlierDecision
	client.wait = func(taskID string, after ChoreographyEventCursor) (ChoreographyEvent, ChoreographyEventCursor, error) {
		require.Equal(t, intent.Task, taskID)
		require.Equal(t, receipt.Cursor, after)
		return invalidDecision, after, nil
	}
	require.EqualError(t, worker.awaitNodeSlotDecision(ctx, task, channel, receipt), workerReturnLocalEventError)
	journal.requireUsed(nodeSlotsErrorsCapacity, nodeSlotVersion, control, lease)

	otherPickup := NewChoreographyPickupID()
	client.wait = func(taskID string, after ChoreographyEventCursor) (ChoreographyEvent, ChoreographyEventCursor, error) {
		require.Equal(t, intent.Task, taskID)
		held, err := worker.NodeSlots.Held(ctx)
		require.NoError(t, err)
		require.ElementsMatch(t, []NodeSlotLease{control, lease}, held)
		next := decision
		var cursor ChoreographyEventCursor
		switch after.OID {
		case receipt.Cursor.OID:
			next.Kind = ChoreographyResultAccepted
			cursor = ChoreographyEventCursor{OID: returnRecoveryFenceOID, Sequence: returnRecoveryRefusalFence}
		case returnRecoveryFenceOID:
			next.PickupID = otherPickup
			cursor = ChoreographyEventCursor{OID: returnRecoveryRetryOID, Sequence: returnRecoveryRetryDecision}
		case returnRecoveryRetryOID:
			next.ResultReceiptOID = returnRecoveryWrongEffect
			cursor = ChoreographyEventCursor{OID: returnRecoveryStopOID, Sequence: returnRecoveryStopCursor}
		default:
			t.Fatalf("unexpected task event cursor: %+v", after)
		}
		next.Sequence = cursor.Sequence
		return next, cursor, nil
	}
	require.EqualError(t, worker.awaitNodeSlotDecision(ctx, task, channel, receipt), workerReturnLocalReleaseError)
	journal.requireUsed(nodeSlotsErrorsCapacity, nodeSlotVersion, control, lease)
	require.False(t, task.slotSettled)

	client.wait = func(taskID string, after ChoreographyEventCursor) (ChoreographyEvent, ChoreographyEventCursor, error) {
		require.Equal(t, intent.Task, taskID)
		require.Equal(t, receipt.Cursor, after)
		settlement := decision
		settlement.Sequence = returnRecoveryStopCursor
		settlement.Kind = ChoreographyPickupSettled
		return settlement, ChoreographyEventCursor{
			OID: strings.Repeat(returnRecoveryLocalFinality, nodeSlotSHA1HexCharacters), Sequence: settlement.Sequence,
		}, nil
	}
	require.NoError(t, worker.awaitNodeSlotDecision(ctx, task, channel, receipt))
	require.True(t, task.slotSettled)
	journal.requireUsed(nodeSlotMinimumWeight, nodeSlotVersion, control)
}

type returnRecoveryTaskWaiter struct {
	*fakeWorkerReturn
	wait func(string, ChoreographyEventCursor) (ChoreographyEvent, ChoreographyEventCursor, error)
}

func (f *returnRecoveryTaskWaiter) WaitTaskEvent(_ context.Context, task string,
	after ChoreographyEventCursor) (ChoreographyEvent, ChoreographyEventCursor, error) {
	return f.wait(task, after)
}
