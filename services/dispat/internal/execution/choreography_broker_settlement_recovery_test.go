// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	brokerRecoveryFirstClaim       = "broker-recovery-first"
	brokerRecoverySecondClaim      = "broker-recovery-successor"
	brokerRecoveryPackageResult    = "broker-recovery-package-result"
	brokerRecoveryAck              = "broker-recovery-late-ack"
	brokerRecoveryClaimAttempt     = 1
	brokerRecoverySuccessorAttempt = 2
	brokerRecoveryPackageOutcome   = "failed"
	brokerRecoveryContactDeadline  = "2024-01-02T03:04:05.001Z"
	brokerRecoveryOtherDeadline    = "2024-01-02T03:04:06.001Z"
	brokerRecoveryContactWaitLimit = 5 * time.Second
)

func TestBrokerPackageSettlementRetainsExactAdmissionAfterALostResponse(t *testing.T) {
	f := newCompiledStageRecoveryFixture(t, KindBuild)
	ctx := t.Context()
	proposal, claim := f.acceptClaim(t)
	result := acceptPackageFixtureResult(t, f.mailbox, f.broker, f.binding, f.provider,
		claim, proposal, brokerRecoveryPackageResult, StatusSucceeded)
	require.True(t, result.Accepted)
	disposition := ChoreographyTaskPackageSettlement{TaskID: f.provider.Task, TerminalOID: claim.OID,
		PackageOutcome: brokerRecoveryPackageOutcome, OutputAdmissionRejected: true}
	require.ErrorContains(t, f.persist.PersistTaskPackageSettlement(ctx, disposition), choreographyTaskPackageSettlementStateError)
	require.Equal(t, f.provider.Weight, f.broker.nodeUsed[proposal.Node])
	require.Equal(t, result.Cursor.OID, remoteChoreographyOID(t, f.mailbox, f.persist.opts.Ledger.Branch))

	require.NoError(t, f.broker.DecideAttempt(ctx, ChoreographyDecision{ChoreographyRunBinding: f.binding,
		Task: f.provider.Task, Attempt: proposal.Attempt, Node: proposal.Node, Branch: f.provider.Branch,
		ResultOID: result.OID, Succeeded: true}))
	disposition.TerminalOID = f.broker.tasks[f.provider.Task].tip
	before, err := f.persist.LedgerHead(ctx)
	require.NoError(t, err)
	require.True(t, f.broker.tasks[f.provider.Task].pendingPackageSettlement)
	require.Zero(t, f.broker.nodeUsed[proposal.Node])
	require.Positive(t, f.broker.tasks[f.consumer.Task].remaining)

	fault := choreographyGitErrorsInstall(t, f.persist, choreographyGitErrorsListing, choreographyGitErrorsNoEarlyCalls)
	_, found, err := f.persist.LookupTaskPackageSettlement(ctx, f.provider.Task, disposition.TerminalOID)
	require.ErrorIs(t, err, choreographyGitErrorsRemoteCause)
	require.False(t, found)
	require.ErrorIs(t, f.persist.PersistTaskPackageSettlement(ctx, disposition), choreographyGitErrorsRemoteCause)
	f.mailbox.mailbox.remote = fault.transportx
	require.Equal(t, before.OID, remoteChoreographyOID(t, f.mailbox, f.persist.opts.Ledger.Branch))

	// Persist the exact transaction while the in-memory broker still holds its edge.
	require.NoError(t, f.persist.PersistTaskPackageSettlement(ctx, disposition))
	require.True(t, f.broker.tasks[f.provider.Task].pendingPackageSettlement)
	require.Positive(t, f.broker.tasks[f.consumer.Task].remaining)
	page, err := f.persist.ReadEvents(ctx, before, compiledStageRecoveryLedgerEvents)
	require.NoError(t, err)
	settled := requireStageRecoverySingleEvent(t, page)
	require.Equal(t, ChoreographyTaskPackageSettled, settled.Kind)
	require.Equal(t, disposition.TerminalOID, settled.TaskOID)
	require.True(t, settled.OutputAdmissionRejected)

	cold, err := NewGitChoreographyPersist(f.persist.opts)
	require.NoError(t, err)
	require.NoError(t, cold.PersistTaskPackageSettlement(ctx, disposition), "an exact durable settlement needs no new write")
	wrong := disposition
	wrong.OutputAdmissionRejected = false
	require.ErrorContains(t, cold.PersistTaskPackageSettlement(ctx, wrong), choreographyTaskPackageSettlementOutcomeMismatch)
	require.ErrorContains(t, f.broker.SettleTaskPackage(ctx, wrong), choreographyTaskPackageSettlementOutcomeMismatch)
	require.Positive(t, f.broker.tasks[f.consumer.Task].remaining)

	require.NoError(t, f.broker.SettleTaskPackage(ctx, disposition))
	require.NoError(t, f.broker.SettleTaskPackage(ctx, disposition))
	require.Zero(t, f.broker.tasks[f.consumer.Task].remaining)
	require.Equal(t, brokerRecoveryPackageOutcome, f.broker.packageState[f.provider.Package])
	require.Equal(t, disposition.TerminalOID, remoteChoreographyOID(t, f.mailbox, f.provider.Branch))
	require.Equal(t, page.Cursor.OID, remoteChoreographyOID(t, f.mailbox, f.persist.opts.Ledger.Branch))
}

func TestBrokerContactLossAndLosingAckCanEachBeRetriedExactly(t *testing.T) {
	ctx := t.Context()
	fixture, persist, binding, spec := newChoreographyLedgerFixtureWithSettings(t,
		choreographyLedgerFixtureSettings{AuthorityID: compiledStageRecoveryAuthorityID,
			AdmissionSeconds: choreographyTestAdmissionSeconds, RetryAfterUncertainAttempt: true,
			Capacity: choreographyContactTestCapacity, DeadlineSeconds: compiledStageRecoveryDeadlineSeconds})
	opts := choreographyContactBrokerOptions(persist, spec)
	broker, err := RecoverFirstNodeBroker(ctx, opts)
	require.NoError(t, err)

	first := ChoreographyClaimProposal{ChoreographyRunBinding: binding, Task: spec.Task, Branch: spec.Branch,
		Attempt: brokerRecoveryClaimAttempt, Node: broker.firstNode, ExpectedOID: spec.ReservationOID,
		InputsDigest: spec.InputsDigest, PickupID: NewChoreographyPickupID(), ProposalID: brokerRecoveryFirstClaim}
	completeChoreographyFixtureClaim(t, persist, &first)
	claim, err := broker.AcceptClaim(ctx, first)
	require.NoError(t, err)
	require.True(t, claim.Accepted)
	require.ErrorContains(t, broker.MarkPickupContactLost(ctx, spec.Task, first.PickupID),
		choreographyPickupContactNoActiveClaimError)
	// Reopen a ledger that already holds an expired signed cancellation.
	// The production replay verifies the exact claim, task ref and deadline.
	cancellation, err := persist.PersistCancel(ctx, ChoreographyCancellation{ChoreographyRunBinding: binding,
		Task: spec.Task, Branch: spec.Branch, Attempt: first.Attempt, Node: first.Node,
		ClaimOID: claim.OID, AssignmentOID: claim.AssignmentOID,
		CancelReplyDeadlineUTC: brokerRecoveryContactDeadline})
	require.NoError(t, err)
	cancelOID := cancellation.OID
	require.Equal(t, brokerRecoveryContactDeadline, cancellation.CancelReplyDeadlineUTC)
	persist, err = NewGitChoreographyPersist(persist.opts)
	require.NoError(t, err)
	opts.Persist = persist
	broker, err = RecoverFirstNodeBroker(ctx, opts)
	require.NoError(t, err)
	task := broker.tasks[spec.Task]
	require.Equal(t, claim.OID, task.claim)
	require.Equal(t, cancelOID, task.cancel)
	require.Equal(t, cancellation.CancelReplyDeadlineUTC, task.pickups[first.PickupID].cancelReplyDeadlineUTC)
	require.Equal(t, spec.Weight, broker.nodeUsed[first.Node])

	loss := ChoreographyPickupContactLoss{ChoreographyRunBinding: binding, Task: spec.Task,
		Attempt: first.Attempt, Node: first.Node, Branch: spec.Branch, TaskOID: cancelOID,
		ClaimOID: claim.OID, PickupID: first.PickupID, CancelOID: cancelOID,
		CancelReplyDeadlineUTC: cancellation.CancelReplyDeadlineUTC}
	cancelHead, err := persist.LedgerHead(ctx)
	require.NoError(t, err)
	mismatched := loss
	mismatched.CancelReplyDeadlineUTC = brokerRecoveryOtherDeadline
	require.ErrorContains(t, persist.PersistPickupContactLost(ctx, mismatched), choreographyPickupContactSignedClaimError)

	fault := choreographyGitErrorsInstall(t, persist, choreographyGitErrorsAtomicPush, choreographyGitErrorsNoEarlyCalls)
	require.ErrorIs(t, broker.MarkPickupContactLost(ctx, spec.Task, first.PickupID), choreographyGitErrorsRemoteCause)
	require.Equal(t, first.Attempt, task.attempt)
	require.Equal(t, spec.Weight, broker.nodeUsed[first.Node])
	require.False(t, task.pickups[first.PickupID].contactLost)
	fixture.mailbox.remote = fault.transportx
	require.Equal(t, cancelHead.OID, remoteChoreographyOID(t, fixture, persist.opts.Ledger.Branch))

	require.NoError(t, broker.MarkPickupContactLost(ctx, spec.Task, first.PickupID))
	require.NoError(t, broker.MarkPickupContactLost(ctx, spec.Task, first.PickupID))
	require.Equal(t, brokerRecoverySuccessorAttempt, task.attempt)
	require.Equal(t, spec.Weight, broker.nodeUsed[first.Node], "contact loss keeps the physical lease")
	page, err := persist.ReadEvents(ctx, cancelHead, compiledStageRecoveryLedgerEvents)
	require.NoError(t, err)
	lost := requireStageRecoverySingleEvent(t, page)
	require.Equal(t, ChoreographyPickupContactLost, lost.Kind)
	require.Equal(t, claim.OID, lost.ClaimOID)

	second := ChoreographyClaimProposal{ChoreographyRunBinding: binding, Task: spec.Task, Branch: spec.Branch,
		Attempt: task.attempt, Node: first.Node, ExpectedOID: task.tip, InputsDigest: spec.InputsDigest,
		PickupID: NewChoreographyPickupID(), ProposalID: brokerRecoverySecondClaim}
	completeChoreographyFixtureClaim(t, persist, &second)
	successor, err := broker.AcceptClaim(ctx, second)
	require.NoError(t, err)
	require.True(t, successor.Accepted)
	ack, err := broker.AcceptAck(ctx, ChoreographyAckProposal{ChoreographyRunBinding: binding, Task: spec.Task,
		Branch: spec.Branch, Attempt: first.Attempt, Node: first.Node, AssignmentOID: claim.AssignmentOID,
		CancelOID: cancelOID, ProposalID: brokerRecoveryAck, Phase: PhaseAuthorizationWait})
	require.NoError(t, err)
	require.True(t, ack.Accepted)
	require.Equal(t, first.PickupID, ack.PickupID)
	require.ErrorContains(t, persist.PersistPickupContactLost(ctx, loss), choreographyPickupContactSignedClaimError,
		"a signed late acknowledgement supersedes contact loss")

	decision := ChoreographyDecision{ChoreographyRunBinding: binding, Task: spec.Task, Branch: spec.Branch,
		Attempt: first.Attempt, Node: first.Node, ResultOID: ack.OID}
	settlement := ChoreographyPickupSettlement{ChoreographyDecision: decision,
		PickupID: first.PickupID, ClaimOID: claim.OID, TaskOID: successor.OID,
		Budget: spec.Budget, Weight: spec.Weight}
	fault = choreographyGitErrorsInstall(t, persist, choreographyGitErrorsAtomicPush, choreographyGitErrorsNoEarlyCalls)
	require.ErrorIs(t, broker.DecideAttempt(ctx, decision), choreographyGitErrorsRemoteCause)
	require.False(t, task.pickups[first.PickupID].settled)
	require.Equal(t, choreographyContactTestCapacity*spec.Weight, broker.nodeUsed[first.Node])
	fixture.mailbox.remote = fault.transportx
	require.Equal(t, ack.Cursor.OID, remoteChoreographyOID(t, fixture, persist.opts.Ledger.Branch))

	settled, err := persist.PersistPickupSettlement(ctx, settlement)
	require.NoError(t, err)
	require.NoError(t, broker.DecideAttempt(ctx, decision))
	require.NoError(t, broker.DecideAttempt(ctx, decision))
	require.Equal(t, spec.Weight, broker.nodeUsed[first.Node])
	require.True(t, task.pickups[first.PickupID].settled)
	require.Equal(t, successor.OID, task.claim)
	require.Equal(t, successor.OID, remoteChoreographyOID(t, fixture, spec.Branch))

	cold, err := NewGitChoreographyPersist(persist.opts)
	require.NoError(t, err)
	again, err := cold.PersistPickupSettlement(ctx, settlement)
	require.NoError(t, err)
	require.Equal(t, settled, again)
	wrong := settlement
	wrong.OutputOID = claim.OID
	_, err = cold.PersistPickupSettlement(ctx, wrong)
	require.ErrorContains(t, err, choreographyPickupSettlementInvalidError)
	require.Equal(t, settled.OID, remoteChoreographyOID(t, fixture, persist.opts.Ledger.Branch))
	page, err = cold.ReadEvents(ctx, ack.Cursor, compiledStageRecoveryLedgerEvents)
	require.NoError(t, err)
	record := requireStageRecoverySingleEvent(t, page)
	require.Equal(t, ChoreographyPickupSettled, record.Kind)
	require.Equal(t, successor.OID, record.TaskOID)
	require.Equal(t, ack.OID, record.ResultReceiptOID)
	require.Equal(t, first.PickupID, record.PickupID)
}
