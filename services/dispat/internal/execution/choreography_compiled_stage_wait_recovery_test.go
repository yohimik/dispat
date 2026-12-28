// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	compiledStageReplayFirstClaimID  = "first-build-claim"
	compiledStageReplaySecondClaimID = "successor-build-claim"
	compiledStageReplayOldAckID      = "first-build-ack"
	compiledStageReplaySafetyLimit   = 15 * time.Second
)

func TestCompiledStageWaitReplaysTheExactAckBeforeAdmittingItsSuccessor(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), compiledStageReplaySafetyLimit)
	defer cancel()
	mailbox, persist, binding, spec := newChoreographyLedgerFixtureWithSettings(t,
		choreographyLedgerFixtureSettings{AuthorityID: compiledStageRecoveryAuthorityID,
			AdmissionSeconds: choreographyTestAdmissionSeconds, RetryAfterUncertainAttempt: true,
			Capacity: choreographyContactTestCapacity, DeadlineSeconds: compiledStageRecoveryDeadlineSeconds,
			Tasks: []ChoreographyTaskSpec{{Task: compiledStageRecoveryConsumerTask, Package: compiledStageRecoveryConsumer}}})
	opts := choreographyContactBrokerOptions(persist, spec)
	opts.OutcomePolicy = preparedBrokerPolicy{}
	broker, err := RecoverFirstNodeBroker(ctx, opts)
	require.NoError(t, err)
	claim := func(proposalID string) (ChoreographyClaimProposal, ChoreographyReceipt) {
		t.Helper()
		task := broker.tasks[spec.Task]
		proposal := ChoreographyClaimProposal{ChoreographyRunBinding: binding, Task: spec.Task,
			Attempt: task.attempt, Node: opts.FirstNode, Branch: spec.Branch, ExpectedOID: task.tip,
			InputsDigest: task.inputsDigest, PickupID: NewChoreographyPickupID(), ProposalID: proposalID}
		completeChoreographyFixtureClaim(t, persist, &proposal)
		receipt, err := broker.AcceptClaim(ctx, proposal)
		require.NoError(t, err)
		require.True(t, receipt.Accepted)
		return proposal, receipt
	}
	first, firstReceipt := claim(compiledStageReplayFirstClaimID)
	cancelOID, err := broker.CancelClaim(ctx, ChoreographyCancellation{
		ChoreographyRunBinding: binding, Task: spec.Task, Branch: spec.Branch,
		Attempt: first.Attempt, Node: first.Node, ClaimOID: firstReceipt.OID,
		AssignmentOID: firstReceipt.AssignmentOID})
	require.NoError(t, err)
	ack, err := broker.AcceptAck(ctx, ChoreographyAckProposal{ChoreographyRunBinding: binding,
		Task: spec.Task, Branch: spec.Branch, Attempt: first.Attempt, Node: first.Node,
		AssignmentOID: firstReceipt.AssignmentOID, CancelOID: cancelOID, ProposalID: compiledStageReplayOldAckID,
		Phase: PhaseAuthorizationWait})
	require.NoError(t, err)
	require.Equal(t, first.PickupID, ack.PickupID)
	require.NoError(t, broker.DecideAttempt(ctx, ChoreographyDecision{ChoreographyRunBinding: binding,
		Task: spec.Task, Branch: spec.Branch, Attempt: first.Attempt, Node: first.Node, ResultOID: ack.OID, Retry: true}))
	page, err := persist.ReadEvents(ctx, ack.Cursor, compiledStageRecoveryLedgerEvents)
	require.NoError(t, err)
	retry := requireStageRecoverySingleEvent(t, page)
	require.Equal(t, ChoreographyRetryReady, retry.Kind)
	require.Equal(t, first.PickupID, retry.PickupID)
	require.Equal(t, ack.OID, retry.ResultReceiptOID)
	second, secondReceipt := claim(compiledStageReplaySecondClaimID)
	result := choreographyContactAcceptPickupResult(t, mailbox, broker, binding, spec, second, secondReceipt)
	require.Equal(t, spec.Weight, broker.nodeUsed[opts.FirstNode])

	coordinator := &Coordinator{Run: binding.Run, GraphRootOID: persist.opts.GraphRootOID,
		choreographyBroker: broker, choreographyPersist: persist, canonicalMailbox: mailbox.mailbox,
		choreographyInitialized: true, Log: zerolog.Nop(), outputs: newOutputRegistry(),
		Limits: TransferLimits{MaxManifestBytes: choreographyFixtureDefaultPackBytes}}
	var admitted []string
	wait := compiledStageRecoveryWaitOptions(spec)
	wait.Admit = func(_ context.Context, event ChoreographyEvent, output Result) (release.StageOutcome, error) {
		admitted = append(admitted, event.PickupID)
		require.Equal(t, second.Attempt, event.Attempt)
		require.Equal(t, secondReceipt.OID, output.Assignment)
		return release.StageOutcome{Node: event.Node}, nil
	}
	outcome, err := coordinator.waitCompiledTask(ctx, wait)
	require.NoError(t, err)
	require.False(t, outcome.UnresolvedOffer)
	require.Equal(t, []string{second.PickupID}, admitted)
	require.Zero(t, broker.nodeUsed[opts.FirstNode])
	page, err = persist.ReadEvents(ctx, result.Cursor, compiledStageRecoveryLedgerEvents)
	require.NoError(t, err)
	successor := requireStageRecoverySingleEvent(t, page)
	require.Equal(t, ChoreographyTerminal, successor.Kind)
	require.Equal(t, result.OID, successor.ResultReceiptOID)
	require.Equal(t, second.PickupID, successor.PickupID)
}

func TestCompiledTaskWaitRejectsInconsistentCursorsAndRecoversTheExactClaim(t *testing.T) {
	ctx := t.Context()
	f := newCompiledStageRecoveryFixture(t, KindBuild)
	start, err := f.persist.LedgerHead(ctx)
	require.NoError(t, err)
	proposal, claim := f.acceptClaim(t)
	task := f.provider.Task
	wrongSequence := ChoreographyEventCursor{OID: start.OID, Sequence: claim.Cursor.Sequence}
	for _, cursor := range []ChoreographyEventCursor{{}, wrongSequence} {
		event, next, err := f.broker.WaitTaskEvent(ctx, task, cursor)
		require.Error(t, err)
		require.Empty(t, event)
		require.Empty(t, next)
	}
	_, _, err = f.broker.WaitTaskEvent(ctx, f.consumer.Task+":stale", start)
	require.ErrorContains(t, err, choreographyTaskWaitUnknownTaskError)
	_, err = f.broker.TaskEventsThrough(ctx, task, claim.Cursor, start)
	require.ErrorContains(t, err, choreographyTaskWaitIncompleteIntervalError)
	_, err = f.broker.TaskEventsThrough(ctx, f.consumer.Task+":stale", start, claim.Cursor)
	require.ErrorContains(t, err, choreographyTaskWaitUnknownIntervalTaskError)

	fault := choreographyGitErrorsInstall(t, f.persist, choreographyGitErrorsListing, choreographyGitErrorsNoEarlyCalls)
	_, _, err = f.broker.WaitTaskEvent(ctx, task, start)
	require.ErrorIs(t, err, choreographyGitErrorsRemoteCause)
	_, err = f.broker.TaskEventsThrough(ctx, task, start, claim.Cursor)
	require.ErrorIs(t, err, choreographyGitErrorsRemoteCause)
	f.mailbox.mailbox.remote = fault.transportx
	got, next, err := f.broker.WaitTaskEvent(ctx, task, start)
	require.NoError(t, err)
	require.Equal(t, claim.Cursor, next)
	require.Equal(t, claim.OID, got.TaskOID)
	require.Equal(t, proposal.PickupID, got.PickupID)
	interval, err := f.broker.TaskEventsThrough(ctx, task, start, claim.Cursor)
	require.NoError(t, err)
	require.Equal(t, []ChoreographyEvent{got}, interval)
	require.Equal(t, claim.Cursor.OID, remoteChoreographyOID(t, f.mailbox, f.persist.opts.Ledger.Branch))
}

func TestCompiledStageWaitRefusesARequestOutsideTheSignedGraph(t *testing.T) {
	f := newCompiledStageRecoveryFixture(t, KindBuild)
	unknown := f.provider
	unknown.Task += ":deleted"
	wrongRequest := compiledStageRecoveryWaitOptions(f.provider)
	wrongRequest.Request.TaskID = unknown.Task
	for _, wait := range []compiledTaskWaitOptions{wrongRequest, compiledStageRecoveryWaitOptions(unknown)} {
		wait.Admit = func(context.Context, ChoreographyEvent, Result) (release.StageOutcome, error) {
			t.Fatal("an absent task cannot admit work")
			return release.StageOutcome{}, nil
		}
		outcome, err := f.coordinator.waitCompiledTask(t.Context(), wait)
		require.EqualError(t, err, fmt.Sprintf(compiledStageWaitIdentityErrorFormat, wait.TaskID))
		require.Empty(t, outcome)
	}
	require.Empty(t, f.coordinator.TaskRecords())
	require.Equal(t, f.provider.ReservationOID, remoteChoreographyOID(t, f.mailbox, f.provider.Branch))
}
