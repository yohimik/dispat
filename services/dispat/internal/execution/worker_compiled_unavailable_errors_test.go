// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

var (
	workerCompiledUnavailableErrorsSubmit = errors.New("drain reply lost")
	workerCompiledUnavailableErrorsLookup = errors.New("drain lookup refused")
)

// workerCompiledUnavailableErrorsClient answers a drain with the exact
// receipt of the proposal, edited by spoil, after the failures it is given.
type workerCompiledUnavailableErrorsClient struct {
	workerReturnx
	submitErr error
	lookupErr error
	found     bool
	spoil     func(*ChoreographyDrainReceipt)
	submitted int
	looked    int
}

func (c *workerCompiledUnavailableErrorsClient) receipt(p ChoreographyDrainProposal) ChoreographyDrainReceipt {
	query, _ := FormatChoreographyDrainReceiptQuery(p)
	receipt := ChoreographyDrainReceipt{ChoreographyRunBinding: p.ChoreographyRunBinding, BootstrapOID: p.BootstrapOID,
		GraphRootOID: p.GraphRootOID, Node: p.Node, RequestID: p.RequestID, RequestDigest: query.RequestDigest,
		Accepted: true, Cursor: ChoreographyEventCursor{OID: "drain-event", Sequence: 2}}
	if c.spoil != nil {
		c.spoil(&receipt)
	}
	return receipt
}

func (c *workerCompiledUnavailableErrorsClient) SubmitDrain(_ context.Context,
	p ChoreographyDrainProposal) (ChoreographyDrainReceipt, error) {
	c.submitted++
	if c.submitErr != nil {
		return ChoreographyDrainReceipt{}, c.submitErr
	}
	return c.receipt(p), nil
}

func (c *workerCompiledUnavailableErrorsClient) LookupDrain(_ context.Context,
	_ ChoreographyDrainReceiptQuery) (ChoreographyDrainReceipt, bool, error) {
	c.looked++
	if c.lookupErr != nil || !c.found {
		return ChoreographyDrainReceipt{}, false, c.lookupErr
	}
	return c.receipt(workerCompiledUnavailableErrorsProposal()), true, nil
}

func workerCompiledUnavailableErrorsProposal() ChoreographyDrainProposal {
	return ChoreographyDrainProposal{ChoreographyRunBinding: ChoreographyRunBinding{
		Run: "run", Generation: "generation", PlanDigest: "plan", GraphDigest: "graph"},
		BootstrapOID: "bootstrap", GraphRootOID: "complete-root", Node: "peer",
		CapacityAuthorityID: "authority", MembershipEpochOID: "initial-epoch",
		ExpectedLedgerOID: "current-head", RequestID: "exact-unavailability"}
}

func workerCompiledUnavailableErrorsState(client workerReturnx) *workerCompiledUnavailable {
	proposal := workerCompiledUnavailableErrorsProposal()
	return &workerCompiledUnavailable{bootstrapOID: proposal.BootstrapOID, rootOID: proposal.GraphRootOID,
		channel: &workerReturnChannel{client: client}, proposal: &proposal}
}

func TestWorkerCompiledUnavailableErrorsDrainNeedsItsExactIdentity(t *testing.T) {
	type plainReturn struct{ workerReturnx }
	tests := []struct {
		name  string
		state func() *workerCompiledUnavailable
	}{
		{name: "no state", state: func() *workerCompiledUnavailable { return nil }},
		{name: "no channel", state: func() *workerCompiledUnavailable {
			state := workerCompiledUnavailableErrorsState(nil)
			state.channel = nil
			return state
		}},
		{name: "no proposal", state: func() *workerCompiledUnavailable {
			state := workerCompiledUnavailableErrorsState(&workerCompiledUnavailableErrorsClient{})
			state.proposal = nil
			return state
		}},
		{name: "first node without drains", state: func() *workerCompiledUnavailable {
			return workerCompiledUnavailableErrorsState(plainReturn{})
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			receipt, err := exchangeCompiledDrain(t.Context(), test.state())
			require.ErrorContains(t, err, compiledGraphDrainIdentityError)
			require.Equal(t, ChoreographyDrainReceipt{}, receipt)
		})
	}
}

func TestWorkerCompiledUnavailableErrorsDrainExchangeAnswersOnlyTheExactReceipt(t *testing.T) {
	tests := []struct {
		name      string
		client    *workerCompiledUnavailableErrorsClient
		proposal  func(*ChoreographyDrainProposal)
		want      string
		cause     error
		submitted int
		looked    int
	}{
		{name: "invalid proposal is never sent", client: &workerCompiledUnavailableErrorsClient{},
			proposal: func(p *ChoreographyDrainProposal) { p.RequestID = "" }, want: "drain"},
		{name: "lost reply and failed lookup", want: workerCompiledUnavailableErrorsLookup.Error(),
			cause: workerCompiledUnavailableErrorsLookup, submitted: 1, looked: 1,
			client: &workerCompiledUnavailableErrorsClient{submitErr: workerCompiledUnavailableErrorsSubmit,
				lookupErr: workerCompiledUnavailableErrorsLookup}},
		{name: "lost reply and no receipt", want: "has no signed receipt",
			cause: workerCompiledUnavailableErrorsSubmit, submitted: 1, looked: 1,
			client: &workerCompiledUnavailableErrorsClient{submitErr: workerCompiledUnavailableErrorsSubmit}},
		{name: "receipt for another node", want: compiledGraphDrainIdentityError, submitted: 1,
			client: &workerCompiledUnavailableErrorsClient{spoil: func(r *ChoreographyDrainReceipt) { r.Node = "other" }}},
		{name: "receipt without a cursor", want: compiledGraphDrainIdentityError, submitted: 1,
			client: &workerCompiledUnavailableErrorsClient{spoil: func(r *ChoreographyDrainReceipt) { r.Cursor.OID = "" }}},
		{name: "lost reply read back", submitted: 1, looked: 1,
			client: &workerCompiledUnavailableErrorsClient{submitErr: workerCompiledUnavailableErrorsSubmit, found: true}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			state := workerCompiledUnavailableErrorsState(test.client)
			if test.proposal != nil {
				test.proposal(state.proposal)
			}

			receipt, err := exchangeCompiledDrain(t.Context(), state)

			require.Equal(t, test.submitted, test.client.submitted)
			require.Equal(t, test.looked, test.client.looked)
			if test.want == "" {
				require.NoError(t, err)
				require.Equal(t, state.proposal.RequestID, receipt.RequestID)
				return
			}
			require.ErrorContains(t, err, test.want)
			if test.cause != nil {
				require.ErrorIs(t, err, test.cause)
			}
			require.Equal(t, ChoreographyDrainReceipt{}, receipt)
		})
	}
}
