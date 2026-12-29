// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"crypto/ed25519"
	"errors"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

type compiledJoinBoundaryClient struct {
	fakeWorkerReturn
	head      string
	proposals []ChoreographyJoinProposal
	queries   []ChoreographyJoinReceiptQuery
	reply     func(ChoreographyJoinReceipt) (ChoreographyJoinReceipt, error)
	lookup    func(ChoreographyJoinReceiptQuery) (ChoreographyJoinReceipt, bool, error)
}

func (c *compiledJoinBoundaryClient) PollEvents(context.Context, ChoreographyEventRequest) (ChoreographyEventPage, error) {
	return ChoreographyEventPage{Head: ChoreographyEventCursor{OID: c.head, Sequence: 1}}, nil
}

func (c *compiledJoinBoundaryClient) SubmitJoin(_ context.Context, p ChoreographyJoinProposal) (ChoreographyJoinReceipt, error) {
	c.proposals = append(c.proposals, p)
	query, err := FormatChoreographyJoinReceiptQuery(p)
	if err != nil {
		return ChoreographyJoinReceipt{}, err
	}
	receipt := ChoreographyJoinReceipt{
		ChoreographyRunBinding: p.ChoreographyRunBinding,
		BootstrapOID:           p.BootstrapOID, GraphRootOID: p.GraphRootOID, Node: p.Node,
		RequestID: p.RequestID, RequestDigest: query.RequestDigest,
		Accepted: true, Cursor: ChoreographyEventCursor{OID: "accepted-head", Sequence: 2},
		Member: ChoreographyRuntimeNode{Name: p.Node, Platform: p.Report.OS + "/" + p.Report.Arch,
			Capacity: p.Report.Capacity, AuthorityID: p.Report.AuthorityID},
	}
	if c.reply != nil {
		return c.reply(receipt)
	}
	return receipt, nil
}

func (c *compiledJoinBoundaryClient) LookupJoin(_ context.Context, query ChoreographyJoinReceiptQuery) (ChoreographyJoinReceipt, bool, error) {
	c.queries = append(c.queries, query)
	return c.lookup(query)
}

func compiledJoinBoundaryWorker(client *compiledJoinBoundaryClient) (*Worker, *workerCompiledRun) {
	binding := ChoreographyRunBinding{Run: "run", Generation: "generation", PlanDigest: "plan", GraphDigest: "graph"}
	worker := &Worker{Node: "late", Endpoint: "https://canonical.example", Log: zerolog.Nop(),
		Report:          NodeReport{Protocol: ProtocolVersion, OS: "linux", Arch: "amd64", Capacity: 1, AuthorityID: "authority"},
		JoinIdentityKey: ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))}
	run := &workerCompiledRun{binding: binding, bootstrapOID: "bootstrap", rootOID: "graph-root",
		bootstrap: RunBootstrap{AlgorithmVersion: ChoreographyGraphAlgorithmVersion},
		carrier:   ChoreographyGraphCarrier{Tasks: []ChoreographyTaskSpec{{Task: "gate", Virtual: true}}},
		channel:   &workerReturnChannel{client: client}, joining: true}
	return worker, run
}

func TestCompiledLateJoinWithoutHeadOrSigningKeySendsNothing(t *testing.T) {
	client := &compiledJoinBoundaryClient{}
	worker, run := compiledJoinBoundaryWorker(client)

	progress, err := worker.joinCompiledRun(t.Context(), run)
	require.EqualError(t, err, compiledNoticeIdentityError)
	require.False(t, progress)
	require.Empty(t, client.proposals)
	require.Nil(t, run.joinProposal)
	require.Nil(t, run.frontier)

	client.head = "signed-head"
	key := worker.JoinIdentityKey
	worker.JoinIdentityKey = nil
	progress, err = worker.joinCompiledRun(t.Context(), run)
	require.ErrorContains(t, err, joinIdentityKeySizeErrorMessage)
	require.False(t, progress)
	require.Empty(t, client.proposals)
	require.Nil(t, run.joinProposal)
	require.True(t, run.joining)

	worker.JoinIdentityKey = key
	progress, err = worker.joinCompiledRun(t.Context(), run)
	require.NoError(t, err)
	require.True(t, progress)
	require.Len(t, client.proposals, 1)
	require.Equal(t, "signed-head", client.proposals[0].ExpectedLedgerOID)
	require.False(t, run.joining)
	require.NotNil(t, run.frontier)
}

func TestCompiledLateJoinRetainsItsExactProposalUntilAnAcceptedReceipt(t *testing.T) {
	transportErr := errors.New("join reply was lost")
	lookupErr := errors.New("receipt store unavailable")
	for _, tc := range []struct {
		name   string
		reply  func(ChoreographyJoinReceipt) (ChoreographyJoinReceipt, error)
		lookup func(ChoreographyJoinReceiptQuery) (ChoreographyJoinReceipt, bool, error)
		want   string
	}{
		{name: "ambiguous write and unavailable receipt", reply: func(ChoreographyJoinReceipt) (ChoreographyJoinReceipt, error) {
			return ChoreographyJoinReceipt{}, transportErr
		}, lookup: func(ChoreographyJoinReceiptQuery) (ChoreographyJoinReceipt, bool, error) {
			return ChoreographyJoinReceipt{}, false, lookupErr
		}, want: lookupErr.Error()},
		{name: "definitive non-stale refusal", reply: func(r ChoreographyJoinReceipt) (ChoreographyJoinReceipt, error) {
			r.Accepted, r.Refused, r.Reason = false, true, choreographyJoinRefusalIdentity
			return r, nil
		}, want: choreographyJoinRefusalIdentity},
		{name: "receipt names another request", reply: func(r ChoreographyJoinReceipt) (ChoreographyJoinReceipt, error) {
			r.RequestDigest = "different-request"
			return r, nil
		}, want: compiledNoticeIdentityError},
		{name: "accepted member has no usable capacity", reply: func(r ChoreographyJoinReceipt) (ChoreographyJoinReceipt, error) {
			r.Member.Capacity = 0
			return r, nil
		}, want: frontierInvalidNodePolicyError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &compiledJoinBoundaryClient{head: "signed-head", reply: tc.reply, lookup: tc.lookup}
			worker, run := compiledJoinBoundaryWorker(client)
			progress, err := worker.joinCompiledRun(t.Context(), run)
			require.ErrorContains(t, err, tc.want)
			require.False(t, progress)
			require.True(t, run.joining)
			require.Nil(t, run.frontier)
			require.Len(t, client.proposals, 1)
			exact := client.proposals[0]
			require.Equal(t, exact, *run.joinProposal)
			if tc.lookup != nil {
				query, err := FormatChoreographyJoinReceiptQuery(exact)
				require.NoError(t, err)
				require.Equal(t, []ChoreographyJoinReceiptQuery{query}, client.queries)
			}

			client.reply = nil
			client.head = "other-head"
			progress, err = worker.joinCompiledRun(t.Context(), run)
			require.NoError(t, err)
			require.True(t, progress)
			require.Equal(t, []ChoreographyJoinProposal{exact, exact}, client.proposals)
			require.False(t, run.joining)
			require.Nil(t, run.joinProposal)
			require.NotNil(t, run.frontier)
			require.Equal(t, "accepted-head", run.membershipEpoch)
		})
	}
}
