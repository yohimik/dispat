//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	compiledWorkerReplayWorkerCapacity    = 1
	compiledWorkerReplaySmallManifestSize = 1
	compiledWorkerReplayLedgerReadFailure = "the ledger ref cannot be listed"
	compiledWorkerReplayWorkerJoinID      = "join-before-stopping"
)

type compiledWorkerReplayLedgerListing struct {
	transportx
	branch   string
	err      error
	attempts int
}

func (listing *compiledWorkerReplayLedgerListing) ListRemoteHeadsExact(ctx context.Context, remote string,
	branches []string) ([]gitx.RemoteHead, error) {
	if slices.Contains(branches, listing.branch) {
		listing.attempts++
		return nil, listing.err
	}
	return listing.transportx.ListRemoteHeadsExact(ctx, remote, branches)
}

func TestCompiledWorkerOnlyInstallsItsRunAfterTheLedgerIsReadable(t *testing.T) {
	ctx := t.Context()
	slots, err := OpenNodeSlotAuthority(ctx, nodeSlotsErrorsRoot(t), workerCompiledChannelTestNode, compiledWorkerReplayWorkerCapacity)
	require.NoError(t, err)
	mailbox, persist, binding, _ := newChoreographyLedgerFixtureWithAuthority(t, slots.AuthorityID())
	node := workerCompiledChannelTestNode
	branch := FormatSlotBranch(node, binding.Run, compiledResumeNoticeSlot)
	head := gitx.RemoteHead{Name: branch}
	notice := SlotNotice{Header: Header{Protocol: ChoreographyProtocolVersion, Kind: KindSlot,
		Run: binding.Run, Generation: binding.Generation, PlanDigest: binding.PlanDigest,
		Node: node, Branch: branch}, Sequence: choreographyActivatedSlotSequence,
		BootstrapOID: persist.opts.BootstrapOID, GraphRootOID: persist.opts.GraphRootOID}
	worker := &Worker{Node: node, Endpoint: mailbox.endpoint, Mailbox: mailbox.mailbox,
		ReturnSigner: mailbox.signer, NodeSlots: slots, Log: zerolog.Nop(), isStorePrepared: true,
		Report: NodeReport{AuthorityID: slots.AuthorityID(), Capacity: compiledWorkerReplayWorkerCapacity,
			OS: compiledResumeNodeOS, Arch: compiledResumeNodeArch,
			Limits: TransferLimits{MaxManifestBytes: compiledWorkerReplaySmallManifestSize, MaxPackBytes: workerPickupTestDocumentLimit}}}
	t.Cleanup(worker.closeReturnChannels)
	wrong := notice
	wrong.Sequence--
	progress, err := worker.handleCompiledNotice(ctx, head, wrong)
	require.EqualError(t, err, compiledNoticeIdentityError)
	require.False(t, progress)
	progress, err = worker.handleCompiledNotice(ctx, head, notice)
	var rejected *Rejection
	require.ErrorAs(t, err, &rejected)
	require.Equal(t, ReasonOversize, rejected.Reason)
	require.False(t, progress)
	require.Empty(t, worker.compiledRuns)
	require.Empty(t, worker.returnChannels)
	worker.Report.Limits.MaxManifestBytes = workerPickupTestDocumentLimit

	transport := mailbox.mailbox.remote
	listing := &compiledWorkerReplayLedgerListing{transportx: transport, branch: persist.opts.Ledger.Branch,
		err: errors.New(compiledWorkerReplayLedgerReadFailure)}
	mailbox.mailbox.remote = listing
	t.Cleanup(func() { mailbox.mailbox.remote = transport })
	progress, err = worker.handleCompiledNotice(ctx, head, notice)
	require.NoError(t, err)
	require.False(t, progress)
	require.Positive(t, listing.attempts)
	require.Contains(t, worker.compiledUnavailable, binding.Run)
	require.Empty(t, worker.compiledRuns)
	require.Empty(t, worker.returnChannels)
	require.False(t, worker.isStorePrepared, "the next poll rebuilds the unreadable object store")

	mailbox.mailbox.remote = transport
	progress, err = worker.handleCompiledNotice(ctx, head, notice)
	require.NoError(t, err)
	require.True(t, progress)
	require.NotContains(t, worker.compiledUnavailable, binding.Run)
	run := worker.compiledRuns[binding.Run]
	require.NotNil(t, run)
	require.Equal(t, binding, run.binding)
	require.Equal(t, slots.AuthorityID(), run.member.AuthorityID)
	progress, err = worker.handleCompiledNotice(ctx, head, notice)
	require.NoError(t, err)
	require.False(t, progress)
	require.Same(t, run, worker.compiledRuns[binding.Run])
	held, err := slots.Held(ctx)
	require.NoError(t, err)
	require.Empty(t, held, "observing a notice does not spend capacity")
}

func TestCompiledWorkerDrainNeedsALedgerHeadAndHonorsAnExistingStop(t *testing.T) {
	ctx := t.Context()
	fixture := newChoreographyMembershipErrorsSetup(t)
	graph, persist := fixture.graph, fixture.persist
	join := fixture.join(t, choreographyMembershipErrorsLate, choreographyMembershipErrorsLateAuthority,
		compiledWorkerReplayWorkerJoinID, graph.complete, fixture.late)
	member, err := persist.PersistJoin(ctx, join)
	require.NoError(t, err)
	require.True(t, member.Accepted)
	var suppliedHead ChoreographyEventCursor
	var submissions []ChoreographyDrainProposal
	client := &compiledDrainRecoveryClient{
		fakeWorkerReturn: fakeWorkerReturn{poll: func(request ChoreographyEventRequest) (ChoreographyEventPage, error) {
			require.Equal(t, join.Node, request.Node)
			return ChoreographyEventPage{Head: suppliedHead}, nil
		}},
		submit: func(ctx context.Context, proposal ChoreographyDrainProposal) (ChoreographyDrainReceipt, error) {
			submissions = append(submissions, proposal)
			return persist.PersistDrain(ctx, proposal, member.Member)
		},
	}
	run := &workerCompiledRun{binding: graph.binding, bootstrapOID: graph.bootstrap, rootOID: graph.root,
		carrier: graph.carrier, member: member.Member, membershipEpoch: member.Cursor.OID,
		channel: &workerReturnChannel{binding: graph.binding, client: client}}
	worker := &Worker{Node: join.Node, Report: join.Report, JoinIdentityKey: fixture.late, Log: zerolog.Nop()}
	installCompiledDrainRecoveryRun(t, worker, run)
	require.EqualError(t, worker.drainCompiledRuns(ctx), compiledNoticeIdentityError)
	require.Empty(t, submissions)
	require.False(t, run.frontier.draining)

	stop, err := persist.StopClaims(ctx)
	require.NoError(t, err)
	suppliedHead = stop
	require.NoError(t, worker.drainCompiledRuns(ctx))
	require.Len(t, submissions, compiledWorkerReplayWorkerCapacity)
	require.Equal(t, stop.OID, submissions[0].ExpectedLedgerOID)
	require.Equal(t, member.Cursor.OID, submissions[0].MembershipEpochOID)
	require.True(t, run.frontier.draining)
	require.Same(t, run, worker.compiledRuns[graph.binding.Run])
	require.False(t, client.isClosed)
	actual, err := persist.LedgerHead(ctx)
	require.NoError(t, err)
	require.Equal(t, stop, actual, "a stopped run does not append another admission change")
}

func TestCompiledLocalPickerPreservesThePlanUntilItsGraphAndPlannerAreReady(t *testing.T) {
	ctx := t.Context()
	slots, err := OpenNodeSlotAuthority(ctx, nodeSlotsErrorsRoot(t), workerCompiledChannelTestNode, compiledWorkerReplayWorkerCapacity)
	require.NoError(t, err)
	mailbox, persist, binding, spec := newChoreographyLedgerFixtureWithSettings(t,
		choreographyLedgerFixtureSettings{AuthorityID: slots.AuthorityID(),
			AdmissionSeconds: choreographyTestAdmissionSeconds, Mode: bootstrapInterpretationModeName,
			MaxAttempts: choreographyAttemptPolicyFirstAttempt})
	opts := choreographyFixtureBrokerOptions(persist)
	opts.Members[0].AuthorityID = slots.AuthorityID()
	broker, err := RecoverFirstNodeBroker(ctx, opts)
	require.NoError(t, err)
	seen, err := LoadSeenSet(filepath.Join(t.TempDir(), "answered.json"), time.Now())
	require.NoError(t, err)
	worker := &Worker{Node: workerCompiledChannelTestNode, Endpoint: mailbox.endpoint, Mailbox: mailbox.mailbox,
		ReturnSigner: mailbox.signer, NodeSlots: slots, Cache: mailbox.git, Seen: seen, Log: zerolog.Nop(),
		Report: NodeReport{AuthorityID: slots.AuthorityID(), Capacity: compiledWorkerReplayWorkerCapacity,
			Limits: TransferLimits{MaxManifestBytes: workerPickupTestDocumentLimit, MaxPackBytes: workerPickupTestDocumentLimit}}}
	bootstrap, graph := persist.opts.BootstrapOID, persist.opts.GraphRootOID
	original := remoteChoreographyOID(t, mailbox, persist.opts.Ledger.Branch)
	worker.Report.Limits.MaxManifestBytes = compiledWorkerReplaySmallManifestSize
	var rejected *Rejection
	require.ErrorAs(t, worker.RunCompiledLocal(ctx, broker, bootstrap, graph), &rejected)
	require.Equal(t, ReasonOversize, rejected.Reason)
	worker.Report.Limits.MaxManifestBytes = workerPickupTestDocumentLimit
	require.EqualError(t, worker.RunCompiledLocal(ctx, broker, bootstrap, bootstrap), compiledLocalPickerIdentityError)
	require.EqualError(t, worker.RunCompiledLocal(ctx, broker, bootstrap, graph), interpretedRunMissingCallbackError)

	plannerErr := errors.New("the local planning checkout cannot be prepared")
	closeErr := errors.New("the temporary planning checkout could not be removed")
	var callCount, closeCount int
	worker.PrepareInterpretedRun = func(_ context.Context, options InterpretedRunOptions) (*InterpretedRun, error) {
		callCount++
		require.Equal(t, binding, options.Bootstrap.ChoreographyRunBinding)
		require.Equal(t, graph, options.GraphRootOID)
		require.Equal(t, mailbox.store, options.ObjectStoreDir)
		return &InterpretedRun{Close: func() error {
			closeCount++
			return closeErr
		}}, plannerErr
	}
	err = worker.RunCompiledLocal(ctx, broker, bootstrap, graph)
	require.ErrorIs(t, err, plannerErr)
	require.ErrorIs(t, err, closeErr)
	require.Equal(t, compiledWorkerReplayWorkerCapacity, callCount)
	require.Equal(t, callCount, closeCount)
	require.Empty(t, worker.compiledRuns)
	require.Empty(t, worker.returnChannels)
	require.Equal(t, original, remoteChoreographyOID(t, mailbox, persist.opts.Ledger.Branch))
	require.Equal(t, spec.ReservationOID, remoteChoreographyOID(t, mailbox, spec.Branch))
	held, err := slots.Held(ctx)
	require.NoError(t, err)
	require.Empty(t, held)
}

func TestCompiledLocalFinalityHonorsCancellationWithWorkAndCapacityStillHeld(t *testing.T) {
	ctx := t.Context()
	node := workerCompiledChannelTestNode
	slots, err := OpenNodeSlotAuthority(ctx, nodeSlotsErrorsRoot(t), node, compiledWorkerReplayWorkerCapacity)
	require.NoError(t, err)
	worker := &Worker{Node: node, NodeSlots: slots}
	lease, acquired, err := slots.TryReserve(ctx, NodeSlotIntent{Run: FormatRunID(),
		Task: compiledStageRecoveryConsumerTask, Attempt: compiledStageFirstAttempt, Weight: compiledWorkerReplayWorkerCapacity})
	require.NoError(t, err)
	require.True(t, acquired)
	worker.running.Add(1)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	err = worker.WaitCompiledLocalFinality(cancelled, lease.Intent.Run)
	worker.running.Done()
	require.ErrorIs(t, err, context.Canceled)
	require.ErrorContains(t, err, compiledLocalPickerSettlementTimeoutError)
	require.EqualError(t, worker.WaitCompiledLocalFinality(ctx, lease.Intent.Run), compiledLocalPickerHeldLeaseError)
	held, err := slots.Held(ctx)
	require.NoError(t, err)
	require.Equal(t, []NodeSlotLease{lease}, held)
	require.NoError(t, worker.WaitCompiledLocalFinality(ctx, FormatRunID()), "a lease from another run is outside this wait")
	require.NoError(t, slots.ReleaseLocalSettled(ctx, lease.ID, NodeSlotLocalCompletion{
		Run: lease.Intent.Run, Task: lease.Intent.Task, Attempt: lease.Intent.Attempt, Status: nodeSlotSucceededStatus}))
	require.NoError(t, worker.WaitCompiledLocalFinality(ctx, lease.Intent.Run))
}

type compiledLocalWithdrawalReadFault struct {
	*GitMailbox
	readErr    error
	inspectErr error
	isMissing  bool
}

func (fault *compiledLocalWithdrawalReadFault) Reread(ctx context.Context, branch string) (gitx.RemoteHead, error) {
	if fault.readErr != nil || fault.isMissing {
		return gitx.RemoteHead{}, fault.readErr
	}
	return fault.GitMailbox.Reread(ctx, branch)
}

func (fault *compiledLocalWithdrawalReadFault) Inspect(ctx context.Context, head gitx.RemoteHead) (ChainTip, error) {
	if fault.inspectErr != nil {
		return ChainTip{}, fault.inspectErr
	}
	return fault.GitMailbox.Inspect(ctx, head)
}

func TestCompiledLocalPickerKeepsAnAcceptedTaskThroughWithdrawalReadFailures(t *testing.T) {
	ctx := t.Context()
	fixture := newWorkerRetainedFinalityFixture(t, true)
	worker := fixture.worker
	unregister := worker.registerClaim(fixture.task)
	t.Cleanup(unregister)
	readErr := errors.New("the task ref could not be read")
	inspectErr := errors.New("the fetched task tree could not be read")
	rows := []struct {
		name  string
		fault *compiledLocalWithdrawalReadFault
		want  error
	}{
		{"listing", &compiledLocalWithdrawalReadFault{GitMailbox: fixture.mailbox, readErr: readErr}, readErr},
		{"missing ref", &compiledLocalWithdrawalReadFault{GitMailbox: fixture.mailbox, isMissing: true}, errors.New(compiledLocalPickerIdentityError)},
		{"unreadable tree", &compiledLocalWithdrawalReadFault{GitMailbox: fixture.mailbox, inspectErr: inspectErr}, inspectErr},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			worker.Mailbox = row.fault
			err := worker.passCompiledLocal(ctx)
			require.EqualError(t, err, row.want.Error())
			require.Len(t, worker.claimed, compiledWorkerReplayWorkerCapacity)
			held, err := worker.NodeSlots.Held(ctx)
			require.NoError(t, err)
			require.Equal(t, []NodeSlotLease{fixture.task.slotLease}, held)
		})
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	worker.Mailbox = rows[0].fault
	require.NoError(t, worker.passCompiledLocal(cancelled), "ending a pass does not report a cancellation as a new ref failure")
	worker.Mailbox = fixture.mailbox
	require.NoError(t, worker.passCompiledLocal(ctx))
	fixture.task.finalityCtx = cancelled
	require.NoError(t, worker.awaitNodeSlotDecision(ctx, fixture.task, fixture.channel, fixture.receipt))
	held, err := worker.NodeSlots.Held(ctx)
	require.NoError(t, err)
	require.Empty(t, held, "the restored feed proves the terminal for the original lease")
}
