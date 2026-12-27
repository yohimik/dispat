// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

const (
	compiledDrainRecoveryFirstJoinID  = "join-draining-node"
	compiledDrainRecoverySecondJoinID = "join-competing-node"
	compiledDrainRecoveryFirstSubmit  = 1
	compiledDrainRecoverySubmits      = 2
	compiledDrainRecoveryReplyLost    = "first node closed before the drain reply arrived"
	compiledDrainRecoveryLookupLost   = "the drain receipt endpoint is unavailable"
	compiledDrainRecoveryFeedLost     = "the first node event poll is unavailable"
)

type compiledDrainRecoveryClient struct {
	fakeWorkerReturn
	submit   func(context.Context, ChoreographyDrainProposal) (ChoreographyDrainReceipt, error)
	lookup   func(context.Context, ChoreographyDrainReceiptQuery) (ChoreographyDrainReceipt, bool, error)
	isClosed bool
}

func (c *compiledDrainRecoveryClient) SubmitDrain(ctx context.Context,
	proposal ChoreographyDrainProposal) (ChoreographyDrainReceipt, error) {
	return c.submit(ctx, proposal)
}

func (c *compiledDrainRecoveryClient) LookupDrain(ctx context.Context,
	query ChoreographyDrainReceiptQuery) (ChoreographyDrainReceipt, bool, error) {
	return c.lookup(ctx, query)
}

func (c *compiledDrainRecoveryClient) Close() {
	c.isClosed = true
}

func installCompiledDrainRecoveryRun(t *testing.T, worker *Worker, run *workerCompiledRun) {
	t.Helper()
	require.NoError(t, run.openFrontier(worker.Node))
	worker.compiledRuns = map[string]*workerCompiledRun{run.binding.Run: run}
	worker.returnChannels = map[string]*workerReturnChannel{run.binding.Run: run.channel}
}

func TestCompiledDrainRefreshesStaleHeadAndRecoversLostReply(t *testing.T) {
	fixture := newChoreographyMembershipErrorsSetup(t)
	graph, persist := fixture.graph, fixture.persist
	join := fixture.join(t, choreographyMembershipErrorsLate, choreographyMembershipErrorsLateAuthority,
		compiledDrainRecoveryFirstJoinID, graph.complete, fixture.late)
	member, err := persist.PersistJoin(t.Context(), join)
	require.NoError(t, err)
	require.True(t, member.Accepted)
	var competingHead ChoreographyEventCursor
	var proposals []ChoreographyDrainProposal
	var lookups []ChoreographyDrainReceiptQuery
	var polls []ChoreographyEventCursor
	client := &compiledDrainRecoveryClient{
		fakeWorkerReturn: fakeWorkerReturn{
			pollWithContext: func(ctx context.Context, request ChoreographyEventRequest) (ChoreographyEventPage, error) {
				require.Equal(t, join.Node, request.Node)
				require.Equal(t, graph.binding, request.ChoreographyRunBinding)
				require.Equal(t, ChoreographyEventCursor{}, request.Cursor)
				head, err := persist.LedgerHead(ctx)
				polls = append(polls, head)
				return ChoreographyEventPage{Head: head}, err
			},
		},
		submit: func(ctx context.Context, proposal ChoreographyDrainProposal) (ChoreographyDrainReceipt, error) {
			proposals = append(proposals, proposal)
			require.Equal(t, member.Cursor.OID, proposal.MembershipEpochOID)
			if len(proposals) == compiledDrainRecoveryFirstSubmit {
				competing := fixture.join(t, choreographyMembershipErrorsLater, choreographyMembershipErrorsLaterAuthority,
					compiledDrainRecoverySecondJoinID, member.Cursor.OID, fixture.later)
				joined, err := persist.PersistJoin(ctx, competing)
				require.NoError(t, err)
				require.True(t, joined.Accepted)
				competingHead = joined.Cursor
				refused, err := persist.PersistDrain(ctx, proposal, member.Member)
				require.NoError(t, err)
				require.True(t, refused.Refused)
				require.Equal(t, choreographyDrainRefusalStale, refused.Reason)
				require.Equal(t, competingHead, refused.Cursor)
				return refused, nil
			}
			require.Len(t, proposals, compiledDrainRecoverySubmits)
			accepted, err := persist.PersistDrain(ctx, proposal, member.Member)
			require.NoError(t, err)
			require.True(t, accepted.Accepted)
			return ChoreographyDrainReceipt{}, errors.New(compiledDrainRecoveryReplyLost)
		},
		lookup: func(ctx context.Context, query ChoreographyDrainReceiptQuery) (ChoreographyDrainReceipt, bool, error) {
			lookups = append(lookups, query)
			return persist.LookupDrainReceipt(ctx, query)
		},
	}
	channel := &workerReturnChannel{binding: graph.binding, client: client}
	run := &workerCompiledRun{binding: graph.binding, bootstrapOID: graph.bootstrap, rootOID: graph.root,
		carrier: graph.carrier, member: member.Member, membershipEpoch: member.Cursor.OID, channel: channel}
	worker := &Worker{Node: join.Node, Report: join.Report, JoinIdentityKey: fixture.late, Log: zerolog.Nop()}
	installCompiledDrainRecoveryRun(t, worker, run)

	require.NoError(t, worker.drainCompiledRuns(t.Context()))
	require.True(t, run.frontier.draining)
	require.False(t, client.isClosed)
	require.Equal(t, []ChoreographyEventCursor{member.Cursor, competingHead}, polls)
	require.Len(t, proposals, compiledDrainRecoverySubmits)
	require.Equal(t, member.Cursor.OID, proposals[0].ExpectedLedgerOID)
	require.Equal(t, competingHead.OID, proposals[1].ExpectedLedgerOID)
	require.NotEqual(t, proposals[0].RequestID, proposals[1].RequestID)
	expected, err := FormatChoreographyDrainReceiptQuery(proposals[1])
	require.NoError(t, err)
	require.Equal(t, []ChoreographyDrainReceiptQuery{expected}, lookups)
	page, err := persist.ReadEvents(t.Context(), competingHead, compiledSingleHeadEvent)
	require.NoError(t, err)
	require.False(t, page.More)
	require.Len(t, page.Events, compiledSingleHeadEvent)
	require.Equal(t, ChoreographyMemberDraining, page.Events[0].Kind)
	require.Equal(t, join.Node, page.Events[0].Node)
	require.Equal(t, expected.RequestDigest, page.Events[0].ProposalDigest)
}

func TestCompiledDrainRetriesRetainedStopAfterFeedFailures(t *testing.T) {
	fixture := newWorkerRetainedFinalityFixture(t, false)
	worker, persist := fixture.worker, fixture.persist
	binding := persist.opts.Binding
	pollErr := errors.New(compiledDrainRecoveryFeedLost)
	client := &compiledDrainRecoveryClient{fakeWorkerReturn: fakeWorkerReturn{
		poll: func(ChoreographyEventRequest) (ChoreographyEventPage, error) {
			return ChoreographyEventPage{}, pollErr
		},
	}}
	run := &workerCompiledRun{binding: binding, bootstrapOID: persist.opts.BootstrapOID,
		rootOID: persist.opts.GraphRootOID, member: fixture.options.Members[0],
		membershipEpoch: persist.opts.InitializationCompleteOID,
		carrier:         ChoreographyGraphCarrier{Tasks: persist.opts.Tasks},
		channel:         &workerReturnChannel{binding: binding, client: client}}
	installCompiledDrainRecoveryRun(t, worker, run)
	head, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)

	transport := fixture.mailbox.remote
	fixture.mailbox.remote = &workerRetainedFinalityReadFailure{transportx: transport, err: errWorkerRetainedFinalityGit}
	err = worker.drainCompiledRuns(t.Context())
	require.ErrorIs(t, err, pollErr)
	require.ErrorIs(t, err, errWorkerRetainedFinalityGit)
	require.False(t, run.frontier.stopped)
	require.Equal(t, ChoreographyEventCursor{}, run.frontier.Cursor())
	require.Same(t, run.channel, worker.returnChannels[binding.Run])
	require.False(t, client.isClosed)
	held, err := worker.NodeSlots.Held(t.Context())
	require.NoError(t, err)
	require.Equal(t, []NodeSlotLease{fixture.task.slotLease}, held)

	fixture.mailbox.remote = transport
	require.NoError(t, worker.drainCompiledRuns(t.Context()))
	require.True(t, run.frontier.stopped)
	require.False(t, run.frontier.sealed)
	require.Equal(t, head, run.frontier.Cursor())
	require.Same(t, run, worker.compiledRuns[binding.Run])
	require.False(t, client.isClosed)
	held, err = worker.NodeSlots.Held(t.Context())
	require.NoError(t, err)
	require.Equal(t, []NodeSlotLease{fixture.task.slotLease}, held)
}

func TestCompiledDrainUsesRetainedSealWhenReplyAndLookupFail(t *testing.T) {
	fixture := newWorkerRetainedFinalityFixture(t, true)
	worker, persist := fixture.worker, fixture.persist
	binding := persist.opts.Binding
	var submitted ChoreographyDrainProposal
	var queries []ChoreographyDrainReceiptQuery
	client := &compiledDrainRecoveryClient{
		fakeWorkerReturn: fakeWorkerReturn{
			pollWithContext: func(ctx context.Context, request ChoreographyEventRequest) (ChoreographyEventPage, error) {
				if request.Cursor != (ChoreographyEventCursor{}) {
					return fixture.channel.client.PollEvents(ctx, request)
				}
				return ChoreographyEventPage{Head: fixture.receipt.Cursor}, nil
			},
		},
		submit: func(_ context.Context, proposal ChoreographyDrainProposal) (ChoreographyDrainReceipt, error) {
			submitted = proposal
			return ChoreographyDrainReceipt{}, errors.New(compiledDrainRecoveryReplyLost)
		},
		lookup: func(_ context.Context, query ChoreographyDrainReceiptQuery) (ChoreographyDrainReceipt, bool, error) {
			queries = append(queries, query)
			return ChoreographyDrainReceipt{}, false, errors.New(compiledDrainRecoveryLookupLost)
		},
	}
	run := &workerCompiledRun{binding: binding, bootstrapOID: persist.opts.BootstrapOID,
		rootOID: persist.opts.GraphRootOID, member: fixture.options.Members[0],
		membershipEpoch: persist.opts.InitializationCompleteOID,
		carrier:         ChoreographyGraphCarrier{Tasks: persist.opts.Tasks},
		channel:         &workerReturnChannel{binding: binding, client: client}}
	installCompiledDrainRecoveryRun(t, worker, run)
	seal, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)

	require.NoError(t, worker.drainCompiledRuns(t.Context()))
	require.True(t, run.frontier.sealed)
	require.Equal(t, seal, run.frontier.Cursor())
	require.Same(t, run, worker.compiledRuns[binding.Run])
	require.False(t, client.isClosed)
	held, err := worker.NodeSlots.Held(t.Context())
	require.NoError(t, err)
	require.Equal(t, []NodeSlotLease{fixture.task.slotLease}, held)
	expected, err := FormatChoreographyDrainReceiptQuery(submitted)
	require.NoError(t, err)
	require.Equal(t, []ChoreographyDrainReceiptQuery{expected}, queries)

	finalityCtx, cancel := context.WithCancel(t.Context())
	cancel()
	fixture.task.finalityCtx = finalityCtx
	require.NoError(t, worker.awaitNodeSlotDecision(t.Context(), fixture.task, run.channel, fixture.receipt))
	require.True(t, fixture.task.slotSettled)
	require.NoError(t, worker.refreshSealedCompiledRuns(t.Context()))
	require.NotContains(t, worker.compiledRuns, binding.Run)
	require.NotContains(t, worker.returnChannels, binding.Run)
	require.True(t, client.isClosed)
}
