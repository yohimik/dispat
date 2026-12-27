// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	compiledWaitReplayAckID         = "wait-replay-ack"
	compiledWaitReplayResultID      = "wait-replay-result"
	compiledWaitReplaySmallDocument = 1
	compiledWaitReplayWriteError    = "compiled wait cannot sign a ledger mutation"
)

func TestCompiledWaitReconcilesAReadLimitedAcceptedResult(t *testing.T) {
	f := newCompiledStageRecoveryFixture(t, KindBuild)
	proposal, claim := f.acceptClaim(t)
	result := acceptPackageFixtureResult(t, f.mailbox, f.broker, f.binding, f.provider, claim, proposal,
		compiledWaitReplayResultID, StatusSucceeded)
	ctx, cancel := context.WithTimeout(t.Context(), compiledStageRecoveryBound)
	defer cancel()
	options := compiledStageRecoveryWaitOptions(f.provider)
	var admitted []string
	options.Admit = func(_ context.Context, event ChoreographyEvent, verified Result) (release.StageOutcome, error) {
		require.Equal(t, claim.OID, verified.Assignment)
		require.Equal(t, StatusSucceeded, verified.Status)
		admitted = append(admitted, event.ResultReceiptOID)
		return release.StageOutcome{Node: event.Node}, nil
	}

	maxBytes := f.coordinator.Limits.MaxManifestBytes
	f.coordinator.Limits.MaxManifestBytes = compiledWaitReplaySmallDocument
	outcome, err := f.coordinator.waitCompiledTask(ctx, options)
	var rejected *Rejection
	require.ErrorAs(t, err, &rejected)
	require.Equal(t, ReasonOversize, rejected.Reason)
	require.True(t, outcome.UnresolvedOffer)
	require.Nil(t, outcome.NoClaim)
	require.Empty(t, admitted)
	require.Empty(t, f.coordinator.TaskRecords())
	require.Equal(t, f.provider.Weight, f.broker.nodeUsed[proposal.Node])
	require.Equal(t, claim.OID, remoteChoreographyOID(t, f.mailbox, f.provider.Branch))
	require.Equal(t, result.Cursor.OID, remoteChoreographyOID(t, f.mailbox, f.persist.opts.Ledger.Branch))

	f.coordinator.Limits.MaxManifestBytes = maxBytes
	outcome, err = f.coordinator.waitCompiledTask(ctx, options)
	require.NoError(t, err)
	require.Equal(t, []string{result.OID}, admitted)
	require.Equal(t, proposal.Node, outcome.Node)
	require.False(t, outcome.UnresolvedOffer)
	require.Zero(t, f.broker.nodeUsed[proposal.Node])
	page, err := f.persist.ReadEvents(ctx, result.Cursor, compiledStageRecoveryLedgerEvents)
	require.NoError(t, err)
	terminal := requireStageRecoverySingleEvent(t, page)
	require.Equal(t, ChoreographyTerminal, terminal.Kind)
	require.Equal(t, result.OID, terminal.ResultReceiptOID)
	require.Equal(t, proposal.PickupID, terminal.PickupID)
}

func TestCompiledWaitRetainsAnAckUntilItsDecisionIsSigned(t *testing.T) {
	f := newCompiledStageRecoveryFixture(t, KindBuild)
	proposal, claim := f.acceptClaim(t)
	cancelOID, err := f.broker.CancelClaim(t.Context(), ChoreographyCancellation{
		ChoreographyRunBinding: f.binding, Task: f.provider.Task, Branch: f.provider.Branch,
		Attempt: proposal.Attempt, Node: proposal.Node, AssignmentOID: claim.AssignmentOID, ClaimOID: claim.OID})
	require.NoError(t, err)
	ack, err := f.broker.AcceptAck(t.Context(), ChoreographyAckProposal{
		ChoreographyRunBinding: f.binding, Task: f.provider.Task, Branch: f.provider.Branch,
		Attempt: proposal.Attempt, Node: proposal.Node, AssignmentOID: claim.AssignmentOID, CancelOID: cancelOID,
		ProposalID: compiledWaitReplayAckID, Phase: PhaseAuthorizationWait})
	require.NoError(t, err)
	require.True(t, ack.Accepted)
	ctx, cancel := context.WithTimeout(t.Context(), compiledStageRecoveryBound)
	defer cancel()
	options := compiledStageRecoveryWaitOptions(f.provider)
	options.Admit = func(context.Context, ChoreographyEvent, Result) (release.StageOutcome, error) {
		t.Fatal("an accepted cancellation acknowledgement does not authorize outputs")
		return release.StageOutcome{}, nil
	}

	writeErr := errors.New(compiledWaitReplayWriteError)
	allowWrites := f.refuseWrites(writeErr)
	outcome, err := f.coordinator.waitCompiledTask(ctx, options)
	require.ErrorIs(t, err, writeErr)
	require.True(t, outcome.UnresolvedOffer)
	require.Equal(t, proposal.Node, outcome.Node)
	require.Equal(t, f.provider.Weight, f.broker.nodeUsed[proposal.Node])
	require.Empty(t, f.coordinator.TaskRecords())
	require.Equal(t, ack.Cursor.OID, remoteChoreographyOID(t, f.mailbox, f.persist.opts.Ledger.Branch))
	require.Equal(t, ack.OID, remoteChoreographyOID(t, f.mailbox, f.provider.Branch))

	allowWrites()
	outcome, err = f.coordinator.waitCompiledTask(ctx, options)
	require.ErrorContains(t, err, fmt.Sprintf(compiledStageAckErrorFormat, f.provider.Task))
	require.Equal(t, release.StageOutcome{Node: proposal.Node}, outcome)
	require.Zero(t, f.broker.nodeUsed[proposal.Node])
	require.Positive(t, f.broker.tasks[f.consumer.Task].remaining)
	page, err := f.persist.ReadEvents(ctx, ack.Cursor, compiledStageRecoveryLedgerEvents)
	require.NoError(t, err)
	terminal := requireStageRecoverySingleEvent(t, page)
	require.Equal(t, ChoreographyTerminal, terminal.Kind)
	require.Equal(t, ack.OID, terminal.ResultReceiptOID)
	require.Equal(t, claim.OID, terminal.ClaimOID)
	require.Empty(t, terminal.OutputOID)
	require.False(t, terminal.Succeeded)

	require.NoError(t, f.coordinator.SettleChoreographyTask(ctx, f.provider.Task, release.OutcomeFailed))
	require.Zero(t, f.broker.tasks[f.consumer.Task].remaining)
	page, err = f.persist.ReadEvents(ctx, page.Cursor, compiledStageRecoveryLedgerEvents)
	require.NoError(t, err)
	settlement := requireStageRecoverySingleEvent(t, page)
	require.Equal(t, ChoreographyTaskPackageSettled, settlement.Kind)
	require.Equal(t, terminal.TaskOID, settlement.TaskOID)
	require.Equal(t, string(release.OutcomeFailed), settlement.PackageOutcome)

	cold, err := NewGitChoreographyPersist(f.persist.opts)
	require.NoError(t, err)
	fault := choreographyGitErrorsInstall(t, cold, choreographyGitErrorsListing, choreographyGitErrorsNoEarlyCalls)
	cancelAndAck, err := cold.TaskEventsThrough(ctx, f.provider.Task, claim.Cursor, ack.Cursor)
	require.ErrorIs(t, err, choreographyGitErrorsRemoteCause)
	require.Empty(t, cancelAndAck)

	f.mailbox.mailbox.remote = fault.transportx
	cancelAndAck, err = cold.TaskEventsThrough(ctx, f.provider.Task, claim.Cursor, ack.Cursor)
	require.NoError(t, err)
	require.Len(t, cancelAndAck, 2)
	require.Equal(t, ChoreographyCancelIssued, cancelAndAck[0].Kind)
	require.Equal(t, cancelOID, cancelAndAck[0].TaskOID)
	require.Equal(t, ChoreographyAckAccepted, cancelAndAck[1].Kind)
	require.Equal(t, ack.OID, cancelAndAck[1].TaskOID)
}
