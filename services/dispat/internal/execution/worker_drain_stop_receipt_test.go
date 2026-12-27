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

func TestCompiledDrainRequiresExactStoppingReceiptAfterReplyLoss(t *testing.T) {
	ctx := t.Context()
	fixture := newChoreographyMembershipErrorsSetup(t)
	graph, persist := fixture.graph, fixture.persist
	join := fixture.join(t, choreographyMembershipErrorsLate, choreographyMembershipErrorsLateAuthority,
		"join-to-drain-on-stop", graph.complete, fixture.late)
	member, err := persist.PersistJoin(ctx, join)
	require.NoError(t, err)
	require.True(t, member.Accepted)
	stopped, err := persist.StopClaims(ctx)
	require.NoError(t, err)
	lost := errors.New("drain response was lost")
	unavailable := errors.New("drain receipt lookup failed")
	var submitted ChoreographyDrainProposal
	var receipt ChoreographyDrainReceipt
	client := &compiledDrainRecoveryClient{fakeWorkerReturn: fakeWorkerReturn{
		pollWithContext: func(ctx context.Context, request ChoreographyEventRequest) (ChoreographyEventPage, error) {
			require.Equal(t, join.Node, request.Node)
			head, err := persist.LedgerHead(ctx)
			return ChoreographyEventPage{Head: head}, err
		},
	}, submit: func(ctx context.Context, proposal ChoreographyDrainProposal) (ChoreographyDrainReceipt, error) {
		if submitted != (ChoreographyDrainProposal{}) {
			require.Equal(t, submitted, proposal, "an unsettled reply preserves the signed request")
		}
		submitted = proposal
		require.Equal(t, stopped.OID, proposal.ExpectedLedgerOID)
		var err error
		receipt, err = persist.PersistDrain(ctx, proposal, member.Member)
		require.NoError(t, err)
		require.True(t, receipt.Refused)
		require.Equal(t, choreographyDrainRefusalStopping, receipt.Reason)
		return ChoreographyDrainReceipt{}, lost
	}}
	client.lookup = func(_ context.Context, query ChoreographyDrainReceiptQuery) (ChoreographyDrainReceipt, bool, error) {
		want, err := FormatChoreographyDrainReceiptQuery(submitted)
		require.NoError(t, err)
		require.Equal(t, want, query)
		return ChoreographyDrainReceipt{}, false, unavailable
	}
	channel := &workerReturnChannel{binding: graph.binding, client: client}
	run := &workerCompiledRun{binding: graph.binding, bootstrapOID: graph.bootstrap, rootOID: graph.root,
		carrier: graph.carrier, member: member.Member, membershipEpoch: member.Cursor.OID, channel: channel}
	worker := &Worker{Node: join.Node, Report: join.Report, JoinIdentityKey: fixture.late, Log: zerolog.Nop()}
	installCompiledDrainRecoveryRun(t, worker, run)
	err = worker.drainCompiledRuns(ctx)
	require.ErrorIs(t, err, lost)
	require.ErrorIs(t, err, unavailable)
	require.False(t, run.frontier.draining)
	for _, tc := range []struct {
		name   string
		change func(*ChoreographyDrainReceipt)
	}{
		{"foreign receipt", func(r *ChoreographyDrainReceipt) { r.Node = "other-node" }},
		{"unsupported refusal", func(r *ChoreographyDrainReceipt) { r.Reason = "another-refusal" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client.lookup = func(_ context.Context, query ChoreographyDrainReceiptQuery) (ChoreographyDrainReceipt, bool, error) {
				require.Equal(t, receipt.RequestDigest, query.RequestDigest)
				wrong := receipt
				tc.change(&wrong)
				return wrong, true, nil
			}
			require.EqualError(t, worker.drainCompiledRuns(ctx), compiledNoticeIdentityError)
			require.False(t, run.frontier.draining)
			require.Same(t, run, worker.compiledRuns[graph.binding.Run])
		})
	}
	client.lookup = func(_ context.Context, query ChoreographyDrainReceiptQuery) (ChoreographyDrainReceipt, bool, error) {
		require.Equal(t, receipt.RequestDigest, query.RequestDigest)
		return receipt, true, nil
	}
	require.NoError(t, worker.drainCompiledRuns(ctx))
	require.True(t, run.frontier.draining)
	require.False(t, client.isClosed)
	head, err := persist.LedgerHead(ctx)
	require.NoError(t, err)
	require.Equal(t, stopped, head, "the already-stopping run acquires no new ledger step")
}
