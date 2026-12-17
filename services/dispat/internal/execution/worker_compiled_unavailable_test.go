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

type uncertainCompiledDrainClient struct {
	*staleCompiledJoinClient
	proposals []ChoreographyDrainProposal
}

func (c *uncertainCompiledDrainClient) SubmitDrain(_ context.Context,
	proposal ChoreographyDrainProposal) (ChoreographyDrainReceipt, error) {
	c.proposals = append(c.proposals, proposal)
	if len(c.proposals) == 1 {
		return ChoreographyDrainReceipt{}, errors.New("reply lost")
	}
	query, err := FormatChoreographyDrainReceiptQuery(proposal)
	if err != nil {
		return ChoreographyDrainReceipt{}, err
	}
	return ChoreographyDrainReceipt{ChoreographyRunBinding: proposal.ChoreographyRunBinding,
		BootstrapOID: proposal.BootstrapOID, GraphRootOID: proposal.GraphRootOID,
		Node: proposal.Node, RequestID: proposal.RequestID,
		RequestDigest: query.RequestDigest, Accepted: true,
		Cursor: ChoreographyEventCursor{OID: "signed-drain"}}, nil
}

func (*uncertainCompiledDrainClient) LookupDrain(context.Context,
	ChoreographyDrainReceiptQuery) (ChoreographyDrainReceipt, bool, error) {
	return ChoreographyDrainReceipt{}, false, nil
}

func TestCompiledUnavailableDrainKeepsExactProposalAfterUnknownReply(t *testing.T) {
	client := &uncertainCompiledDrainClient{staleCompiledJoinClient: &staleCompiledJoinClient{}}
	proposal := ChoreographyDrainProposal{ChoreographyRunBinding: ChoreographyRunBinding{
		Run: "run", Generation: "generation", PlanDigest: "plan", GraphDigest: "graph"},
		BootstrapOID: "bootstrap", GraphRootOID: "complete-root", Node: "peer",
		CapacityAuthorityID: "authority", MembershipEpochOID: "initial-epoch",
		ExpectedLedgerOID: "current-head", RequestID: "exact-unavailability"}
	state := &workerCompiledUnavailable{bootstrapOID: proposal.BootstrapOID,
		rootOID: proposal.GraphRootOID, channel: &workerReturnChannel{client: client},
		proposal: &proposal}
	w := &Worker{}
	settled, err := w.settleCompiledUnavailableDrain(t.Context(), state)
	require.ErrorContains(t, err, "no signed receipt")
	require.False(t, settled)
	require.False(t, state.drained)
	require.Same(t, &proposal, state.proposal)
	settled, err = w.settleCompiledUnavailableDrain(t.Context(), state)
	require.NoError(t, err)
	require.True(t, settled)
	require.True(t, state.drained)
	require.Nil(t, state.proposal)
	require.Nil(t, state.channel)
	require.Equal(t, []ChoreographyDrainProposal{proposal, proposal}, client.proposals,
		"an unknown reply cannot authorize a new drain identity")
}

// scriptedLeaveDrainClient answers each drain with the next scripted
// outcome: a receipt, or a transport failure when the receipt is empty.
type scriptedLeaveDrainClient struct {
	*staleCompiledJoinClient
	outcomes  []ChoreographyDrainReceipt
	proposals []ChoreographyDrainProposal
}

func (c *scriptedLeaveDrainClient) SubmitDrain(_ context.Context,
	proposal ChoreographyDrainProposal) (ChoreographyDrainReceipt, error) {
	c.proposals = append(c.proposals, proposal)
	outcome := c.outcomes[min(len(c.proposals), len(c.outcomes))-1]
	if !outcome.Accepted && !outcome.Refused {
		return ChoreographyDrainReceipt{}, errors.New("first node unreachable")
	}
	query, err := FormatChoreographyDrainReceiptQuery(proposal)
	if err != nil {
		return ChoreographyDrainReceipt{}, err
	}
	outcome.ChoreographyRunBinding, outcome.BootstrapOID, outcome.GraphRootOID = proposal.ChoreographyRunBinding,
		proposal.BootstrapOID, proposal.GraphRootOID
	outcome.Node, outcome.RequestID, outcome.RequestDigest = proposal.Node, proposal.RequestID, query.RequestDigest
	outcome.Cursor = ChoreographyEventCursor{OID: "signed-drain"}
	return outcome, nil
}

func (*scriptedLeaveDrainClient) LookupDrain(context.Context,
	ChoreographyDrainReceiptQuery) (ChoreographyDrainReceipt, bool, error) {
	return ChoreographyDrainReceipt{}, false, nil
}

// A node leaving a run that admitted its name as another member says once
// what became of it: a warning when it left or could not, a debug line when
// the run had already stopped; it tries an unreachable first node a bounded
// number of times and then stops.
func TestWorkerLeavesARunThatAdmittedItAsAnotherMember(t *testing.T) {
	for _, tc := range []struct {
		name      string
		outcomes  []ChoreographyDrainReceipt
		polls     int
		proposals int
		warnings  int
		verify    string
	}{
		{name: "left", outcomes: []ChoreographyDrainReceipt{{Accepted: true}}, polls: 3, proposals: 1,
			warnings: 1, verify: compiledOtherMemberLeftVerify},
		{name: "run already stopping", outcomes: []ChoreographyDrainReceipt{{Refused: true,
			Reason: choreographyDrainRefusalStopping}}, polls: 3, proposals: 1},
		{name: "first node unreachable", outcomes: []ChoreographyDrainReceipt{{}}, polls: 5,
			proposals: compiledLeaveAttemptLimit, warnings: 1, verify: compiledOtherMemberUnsentVerify},
		{name: "reached on a later poll", outcomes: []ChoreographyDrainReceipt{{}, {Accepted: true}}, polls: 3,
			proposals: 2, warnings: 2, verify: compiledOtherMemberLeftVerify},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &scriptedLeaveDrainClient{staleCompiledJoinClient: &staleCompiledJoinClient{},
				outcomes: tc.outcomes}
			proposal := ChoreographyDrainProposal{ChoreographyRunBinding: ChoreographyRunBinding{
				Run: "run", Generation: "generation", PlanDigest: "plan", GraphDigest: "graph"},
				BootstrapOID: "bootstrap", GraphRootOID: "complete-root", Node: "peer",
				CapacityAuthorityID: "earlier-authority", MembershipEpochOID: "initial-epoch",
				ExpectedLedgerOID: "current-head", RequestID: "leave"}
			logs := &lockedBuffer{}
			w := &Worker{Log: zerolog.New(logs).Level(zerolog.DebugLevel)}
			leave := &workerCompiledLeave{admitted: ChoreographyRuntimeNode{Name: "peer", AuthorityID: "earlier-authority"},
				drain: &workerCompiledUnavailable{bootstrapOID: proposal.BootstrapOID, rootOID: proposal.GraphRootOID,
					channel: &workerReturnChannel{client: client}, proposal: &proposal}}
			w.leavingRuns = map[string]*workerCompiledLeave{proposal.Run: leave}
			for range tc.polls {
				w.leaveRunAdmittedAsAnotherNode(t.Context(), proposal.Run)
			}
			require.Len(t, client.proposals, tc.proposals)
			require.True(t, leave.isEnded)
			require.Nil(t, leave.drain.channel, "the drain's return channel is closed")
			warnings := logs.lines(t, compiledOtherMemberMessage)
			require.Len(t, warnings, tc.warnings)
			if tc.warnings > 0 {
				require.Equal(t, tc.verify, warnings[len(warnings)-1][compiledOtherMemberVerifyLogField])
				require.Equal(t, "warn", warnings[0]["level"])
				return
			}
			require.Len(t, logs.lines(t, compiledOtherMemberEndedMessage), 1)
		})
	}
}
