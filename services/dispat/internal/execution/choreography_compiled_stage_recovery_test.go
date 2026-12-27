// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	compiledStageRecoveryAuthorityID                            = "0123456789abcdef0123456789abcdef"
	compiledStageRecoveryProvider                               = "assets"
	compiledStageRecoveryConsumerTask                           = "ui:build"
	compiledStageRecoveryConsumer                               = "ui"
	compiledStageRecoveryClaimID                                = "stage-recovery-claim"
	compiledStageRecoveryAckID                                  = "stage-recovery-ack"
	compiledStageRecoveryResultID                               = "stage-recovery-result"
	compiledStageRecoveryLedgerEvents                           = 16
	compiledStageRecoveryDeadlineSeconds                        = 60
	compiledStageRecoveryDeferredOutcome release.PackageOutcome = ""
	compiledStageRecoveryBound                                  = 5 * time.Second
	compiledStageRecoveryIntervalFailure                        = "signed stop interval could not be read"
	compiledStageRecoveryWriteFailure                           = "signed stage settlement could not be written"
	compiledStageRecoveryAdmissionFail                          = "prepared output could not be admitted"
)

type compiledStageRecoveryFixture struct {
	mailbox     *mailboxFixture
	persist     *GitChoreographyPersist
	broker      *FirstNodeBroker
	coordinator *Coordinator
	binding     ChoreographyRunBinding
	provider    ChoreographyTaskSpec
	consumer    ChoreographyTaskSpec
}

func newCompiledStageRecoveryFixture(t *testing.T, kind string) compiledStageRecoveryFixture {
	t.Helper()
	taskID := compiledStageRecoveryProvider + ":" + kind
	consumer := ChoreographyTaskSpec{Task: compiledStageRecoveryConsumerTask, Package: compiledStageRecoveryConsumer,
		Predecessors: []string{taskID}}
	if kind == KindPrepare {
		consumer.PreparedProviders = []string{compiledStageRecoveryProvider}
	}
	mailbox, persist, binding, provider := newChoreographyLedgerFixtureWithSettings(t, choreographyLedgerFixtureSettings{
		AuthorityID: compiledStageRecoveryAuthorityID, AdmissionSeconds: choreographyTestAdmissionSeconds,
		DeadlineSeconds: compiledStageRecoveryDeadlineSeconds, Tasks: []ChoreographyTaskSpec{
			{Task: taskID, Package: compiledStageRecoveryProvider, Kind: kind}, consumer}})
	opts := choreographyFixtureBrokerOptions(persist)
	opts.Members[0].AuthorityID = compiledStageRecoveryAuthorityID
	opts.OutcomePolicy = preparedBrokerPolicy{}
	broker, err := RecoverFirstNodeBroker(t.Context(), opts)
	require.NoError(t, err)
	coordinator := &Coordinator{Run: binding.Run, GraphRootOID: persist.opts.GraphRootOID,
		choreographyBroker: broker, choreographyPersist: persist,
		canonicalMailbox: mailbox.mailbox, choreographyInitialized: true, Log: zerolog.Nop(),
		Limits: TransferLimits{MaxManifestBytes: choreographyFixtureDefaultPackBytes}, outputs: newOutputRegistry()}
	return compiledStageRecoveryFixture{mailbox: mailbox, persist: persist, broker: broker,
		coordinator: coordinator, binding: binding, provider: provider, consumer: persist.opts.Tasks[1]}
}

func (f compiledStageRecoveryFixture) acceptClaim(t *testing.T) (ChoreographyClaimProposal, ChoreographyReceipt) {
	t.Helper()
	proposal := ChoreographyClaimProposal{ChoreographyRunBinding: f.binding,
		Task: f.provider.Task, Attempt: compiledStageFirstAttempt, Node: f.broker.firstNode, Branch: f.provider.Branch,
		ExpectedOID: f.provider.ReservationOID, InputsDigest: f.provider.InputsDigest,
		PickupID: NewChoreographyPickupID(), ProposalID: compiledStageRecoveryClaimID}
	completeChoreographyFixtureClaim(t, f.persist, &proposal)
	claim, err := f.broker.AcceptClaim(t.Context(), proposal)
	require.NoError(t, err)
	require.True(t, claim.Accepted)
	return proposal, claim
}

func compiledStageRecoveryWaitOptions(spec ChoreographyTaskSpec) compiledTaskWaitOptions {
	return compiledTaskWaitOptions{TaskID: spec.Task, Request: release.StageRequest{
		TaskID: spec.Task, Stage: spec.Kind, Release: &plan.Release{Pkg: &model.Package{Name: spec.Package}}}}
}

func (f compiledStageRecoveryFixture) refuseWrites(err error) func() {
	verify := f.persist.opts.VerifyFirst
	f.persist.opts.VerifyFirst = func(context.Context) error { return err }
	return func() { f.persist.opts.VerifyFirst = verify }
}

func TestCompiledStageRecoversPreparedAckSettlementAfterStop(t *testing.T) {
	f := newCompiledStageRecoveryFixture(t, KindPrepare)
	proposal, claim := f.acceptClaim(t)
	cancelOID, err := f.broker.CancelClaim(t.Context(), ChoreographyCancellation{
		ChoreographyRunBinding: f.binding, Task: f.provider.Task, Branch: f.provider.Branch,
		Attempt: proposal.Attempt, Node: proposal.Node, AssignmentOID: claim.AssignmentOID, ClaimOID: claim.OID})
	require.NoError(t, err)
	ack, err := f.broker.AcceptAck(t.Context(), ChoreographyAckProposal{
		ChoreographyRunBinding: f.binding, Task: f.provider.Task, Branch: f.provider.Branch,
		Attempt: proposal.Attempt, Node: proposal.Node, AssignmentOID: claim.AssignmentOID, CancelOID: cancelOID,
		ProposalID: compiledStageRecoveryAckID, Phase: PhaseAuthorizationWait})
	require.NoError(t, err)
	require.True(t, ack.Accepted)
	require.NoError(t, f.broker.DecideAttempt(t.Context(), ChoreographyDecision{
		ChoreographyRunBinding: f.binding, Task: proposal.Task, Branch: proposal.Branch,
		Attempt: proposal.Attempt, Node: proposal.Node, ResultOID: ack.OID}))
	terminalOID := f.broker.tasks[f.provider.Task].tip
	stop, err := f.broker.StopClaims(t.Context())
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(t.Context(), compiledStageRecoveryBound)
	defer cancel()
	options := compiledStageRecoveryWaitOptions(f.provider)
	options.Admit = func(context.Context, ChoreographyEvent, Result) (release.StageOutcome, error) {
		t.Fatal("an acknowledgement cannot admit outputs")
		return release.StageOutcome{}, nil
	}
	fault := choreographyGitErrorsInstall(t, f.persist, choreographyGitErrorsAtomicPush, choreographyGitErrorsNoEarlyCalls)
	outcome, err := f.coordinator.waitCompiledTask(ctx, options)
	require.ErrorIs(t, err, choreographyGitErrorsRemoteCause)
	require.True(t, outcome.UnresolvedOffer)
	require.Nil(t, outcome.NoClaim)
	require.True(t, f.broker.tasks[f.provider.Task].pendingPackageSettlement)
	require.Positive(t, f.broker.tasks[f.consumer.Task].remaining)
	head, err := f.persist.LedgerHead(ctx)
	require.NoError(t, err)
	require.Equal(t, stop, head)

	f.mailbox.mailbox.remote = fault.transportx
	outcome, err = f.coordinator.waitCompiledTask(ctx, options)
	require.ErrorContains(t, err, fmt.Sprintf(compiledStageAckErrorFormat, f.provider.Task))
	require.Equal(t, proposal.Node, outcome.Node)
	require.False(t, outcome.UnresolvedOffer)
	require.Nil(t, outcome.NoClaim)
	require.False(t, f.broker.tasks[f.provider.Task].pendingPackageSettlement)
	require.Zero(t, f.broker.tasks[f.consumer.Task].remaining)
	require.Equal(t, f.provider.Package, f.broker.tasks[f.consumer.Task].preparedBlockedBy)
	page, err := f.persist.ReadEvents(ctx, stop, compiledStageRecoveryLedgerEvents)
	require.NoError(t, err)
	settled := requireStageRecoverySingleEvent(t, page)
	require.Equal(t, ChoreographyTaskPackageSettled, settled.Kind)
	require.Equal(t, terminalOID, settled.TaskOID)
	require.Equal(t, f.provider.Task, settled.Task)
	require.False(t, settled.OutputAdmissionRejected)
}

func TestCompiledStageReportsPreparedAdmissionAndSettlementFailuresTogether(t *testing.T) {
	f := newCompiledStageRecoveryFixture(t, KindPrepare)
	proposal, claim := f.acceptClaim(t)
	result := acceptPackageFixtureResult(t, f.mailbox, f.broker, f.binding, f.provider, claim, proposal,
		compiledStageRecoveryResultID, StatusSucceeded)
	require.NoError(t, f.broker.DecideAttempt(t.Context(), ChoreographyDecision{
		ChoreographyRunBinding: f.binding, Task: proposal.Task, Branch: proposal.Branch,
		Attempt: proposal.Attempt, Node: proposal.Node, ResultOID: result.OID, Succeeded: true}))
	terminalOID := f.broker.tasks[f.provider.Task].tip
	terminal, err := f.persist.LedgerHead(t.Context())
	require.NoError(t, err)
	admissionErr := errors.New(compiledStageRecoveryAdmissionFail)
	options := compiledStageRecoveryWaitOptions(f.provider)
	options.Admit = func(_ context.Context, event ChoreographyEvent, verified Result) (release.StageOutcome, error) {
		require.Equal(t, result.OID, event.ResultReceiptOID)
		require.Equal(t, claim.OID, event.ClaimOID)
		require.Equal(t, StatusSucceeded, verified.Status)
		return release.StageOutcome{Node: event.Node, OutputAdmissionRejected: true}, admissionErr
	}

	ctx, cancel := context.WithTimeout(t.Context(), compiledStageRecoveryBound)
	defer cancel()
	writeErr := errors.New(compiledStageRecoveryWriteFailure)
	allowWrites := f.refuseWrites(writeErr)
	outcome, err := f.coordinator.waitCompiledTask(ctx, options)
	require.ErrorIs(t, err, admissionErr)
	require.ErrorIs(t, err, writeErr)
	require.True(t, outcome.UnresolvedOffer)
	require.True(t, f.broker.tasks[f.provider.Task].pendingPackageSettlement)
	require.Positive(t, f.broker.tasks[f.consumer.Task].remaining)
	head, err := f.persist.LedgerHead(ctx)
	require.NoError(t, err)
	require.Equal(t, terminal, head)

	allowWrites()
	outcome, err = f.coordinator.waitCompiledTask(ctx, options)
	require.ErrorIs(t, err, admissionErr)
	require.False(t, outcome.UnresolvedOffer)
	require.True(t, outcome.OutputAdmissionRejected)
	require.False(t, f.broker.tasks[f.provider.Task].pendingPackageSettlement)
	require.Equal(t, f.provider.Package, f.broker.tasks[f.consumer.Task].preparedBlockedBy)
	page, err := f.persist.ReadEvents(ctx, terminal, compiledStageRecoveryLedgerEvents)
	require.NoError(t, err)
	settled := requireStageRecoverySingleEvent(t, page)
	require.Equal(t, ChoreographyTaskPackageSettled, settled.Kind)
	require.Equal(t, terminalOID, settled.TaskOID)
	require.True(t, settled.OutputAdmissionRejected)

	consumerOptions := compiledStageRecoveryWaitOptions(f.consumer)
	fault := choreographyGitErrorsInstall(t, f.persist, choreographyGitErrorsListing, choreographyGitErrorsNoEarlyCalls)
	outcome, err = f.coordinator.waitCompiledTask(ctx, consumerOptions)
	require.ErrorIs(t, err, choreographyGitErrorsRemoteCause)
	require.True(t, outcome.UnresolvedOffer)
	require.Nil(t, outcome.NoClaim)

	f.mailbox.mailbox.remote = fault.transportx
	outcome, err = f.coordinator.waitCompiledTask(ctx, consumerOptions)
	require.ErrorContains(t, err, fmt.Sprintf(compiledStageBlockedErrorFormat, f.consumer.Task, f.provider.Package))
	require.False(t, outcome.UnresolvedOffer)
	require.Equal(t, &release.NoClaimFinality{Blocker: f.provider.Package}, outcome.NoClaim)
	require.Equal(t, f.consumer.ReservationOID, remoteChoreographyOID(t, f.mailbox, f.consumer.Branch))
}

func TestCompiledStageDefersPackageAfterRecoveringItsSignedDecision(t *testing.T) {
	f := newCompiledStageRecoveryFixture(t, KindBuild)
	proposal, claim := f.acceptClaim(t)
	result := acceptPackageFixtureResult(t, f.mailbox, f.broker, f.binding, f.provider, claim, proposal,
		compiledStageRecoveryResultID, StatusSucceeded)
	hasAdmitted := false
	options := compiledStageRecoveryWaitOptions(f.provider)
	options.Admit = func(_ context.Context, event ChoreographyEvent, verified Result) (release.StageOutcome, error) {
		require.False(t, hasAdmitted)
		hasAdmitted = true
		require.True(t, f.broker.tasks[f.provider.Task].terminal)
		require.Equal(t, result.OID, event.ResultReceiptOID)
		require.Equal(t, StatusSucceeded, verified.Status)
		return release.StageOutcome{Node: event.Node}, nil
	}

	ctx, cancel := context.WithTimeout(t.Context(), compiledStageRecoveryBound)
	defer cancel()
	writeErr := errors.New(compiledStageRecoveryWriteFailure)
	allowWrites := f.refuseWrites(writeErr)
	outcome, err := f.coordinator.waitCompiledTask(ctx, options)
	require.ErrorContains(t, err, "no verified signed task decision")
	require.ErrorIs(t, err, writeErr)
	require.True(t, outcome.UnresolvedOffer)
	require.Equal(t, proposal.Node, outcome.Node)
	require.False(t, hasAdmitted)
	require.Equal(t, f.provider.Weight, f.broker.nodeUsed[proposal.Node])
	head, err := f.persist.LedgerHead(ctx)
	require.NoError(t, err)
	require.Equal(t, result.Cursor, head)

	allowWrites()
	outcome, err = f.coordinator.waitCompiledTask(ctx, options)
	require.NoError(t, err)
	require.True(t, hasAdmitted)
	require.Equal(t, proposal.Node, outcome.Node)
	require.False(t, outcome.UnresolvedOffer)
	require.Zero(t, f.broker.nodeUsed[proposal.Node])
	require.Positive(t, f.broker.tasks[f.consumer.Task].remaining)
	page, err := f.persist.ReadEvents(ctx, result.Cursor, compiledStageRecoveryLedgerEvents)
	require.NoError(t, err)
	terminal := requireStageRecoverySingleEvent(t, page)
	require.Equal(t, ChoreographyTerminal, terminal.Kind)
	require.Equal(t, result.OID, terminal.ResultReceiptOID)
	require.Equal(t, proposal.PickupID, terminal.PickupID)

	require.NoError(t, f.coordinator.SettleChoreographyTask(ctx, f.provider.Task, compiledStageRecoveryDeferredOutcome))
	require.Zero(t, f.broker.tasks[f.consumer.Task].remaining)
	page, err = f.persist.ReadEvents(ctx, page.Cursor, compiledStageRecoveryLedgerEvents)
	require.NoError(t, err)
	settled := requireStageRecoverySingleEvent(t, page)
	require.Equal(t, ChoreographyTaskPackageSettled, settled.Kind)
	require.Equal(t, terminal.TaskOID, settled.TaskOID)
}

type compiledStageStopReadFailure struct {
	*GitChoreographyPersist
	err error
}

func (p *compiledStageStopReadFailure) TaskEventsThrough(context.Context, string,
	ChoreographyEventCursor, ChoreographyEventCursor) ([]ChoreographyEvent, error) {
	return nil, p.err
}

func TestCompiledStageRequiresSignedStopIntervalBeforeReportingNoClaim(t *testing.T) {
	f := newCompiledStageRecoveryFixture(t, KindBuild)
	stop, err := f.broker.StopClaims(t.Context())
	require.NoError(t, err)
	require.NoError(t, f.broker.CancelInertTask(t.Context(), f.provider.Task))
	page, err := f.persist.ReadEvents(t.Context(), stop, compiledStageRecoveryLedgerEvents)
	require.NoError(t, err)
	cancelled := requireStageRecoverySingleEvent(t, page)
	require.Equal(t, ChoreographyInertCancelled, cancelled.Kind)
	require.Equal(t, f.provider.ReservationOID, cancelled.PriorTaskOID)

	ctx, cancel := context.WithTimeout(t.Context(), compiledStageRecoveryBound)
	defer cancel()
	options := compiledStageRecoveryWaitOptions(f.provider)
	intervalErr := errors.New(compiledStageRecoveryIntervalFailure)
	f.broker.persist = &compiledStageStopReadFailure{GitChoreographyPersist: f.persist, err: intervalErr}
	outcome, err := f.coordinator.waitCompiledTask(ctx, options)
	require.ErrorIs(t, err, intervalErr)
	require.True(t, outcome.UnresolvedOffer)
	require.Nil(t, outcome.NoClaim)

	f.broker.persist = f.persist
	outcome, err = f.coordinator.waitCompiledTask(ctx, options)
	require.ErrorContains(t, err, fmt.Sprintf(compiledStageRunStoppedErrorFormat, f.provider.Task))
	require.Equal(t, &release.NoClaimFinality{Blocker: cancelled.BlockedBy, SignedTerminal: true}, outcome.NoClaim)
	require.False(t, outcome.UnresolvedOffer)
	require.Equal(t, cancelled.TaskOID, remoteChoreographyOID(t, f.mailbox, f.provider.Branch))
	head, err := f.persist.LedgerHead(ctx)
	require.NoError(t, err)
	require.Equal(t, page.Cursor, head, "observing a signed inert cancellation does not append another")
}

func requireStageRecoverySingleEvent(t *testing.T, page ChoreographyEventPage) ChoreographyEvent {
	t.Helper()
	require.Len(t, page.Events, 1)
	require.False(t, page.More)
	return page.Events[0]
}
