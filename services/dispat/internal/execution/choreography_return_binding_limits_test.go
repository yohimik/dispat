// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

type returnRequestCounter struct {
	calls int
}

func (c *returnRequestCounter) RoundTrip(*http.Request) (*http.Response, error) {
	c.calls++
	return nil, fmt.Errorf("unexpected request across the local validation boundary")
}

func TestReturnClientRefusesInvalidInputsBeforeTransport(t *testing.T) {
	client, _ := newReturnEvidenceClient(t)
	counter := &returnRequestCounter{}
	client.client.Transport = counter
	ctx := t.Context()
	other := client.binding
	other.Generation = "not-this-generation"

	probe, err := client.SubmitProbe(ctx, ChoreographyProbeReply{ChoreographyRunBinding: other,
		Node: "node", Branch: "probe", AssignmentOID: "assignment"})
	require.EqualError(t, err, returnProbeReplyRunMismatchError)
	require.Zero(t, probe)

	ack, err := client.SubmitAck(ctx, ChoreographyAckProposal{ChoreographyRunBinding: client.binding,
		Node: "node", Task: "build", Branch: "task", Attempt: 1, CancelOID: "cancel", ProposalID: "ack"})
	require.EqualError(t, err, returnAckIdentityMissingError)
	require.Zero(t, ack)

	claim, err := client.SubmitClaim(ctx, ChoreographyClaimProposal{ChoreographyRunBinding: client.binding,
		Node: "node", Task: "build", Branch: "task", Attempt: 1, ExpectedOID: "reservation"})
	require.EqualError(t, err, returnClaimRunMismatchError)
	require.Zero(t, claim)

	receipt, found, err := client.LookupReceipt(ctx, ChoreographyReceiptQuery{ChoreographyRunBinding: client.binding,
		Kind: MessageAssignment, Task: "build", Attempt: 1, Branch: "task", Node: "node",
		ProposalID: "proposal", ProposalDigest: "digest"})
	require.EqualError(t, err, returnReceiptQueryIdentityError)
	require.False(t, found)
	require.Zero(t, receipt)

	events, err := client.PollEvents(ctx, ChoreographyEventRequest{ChoreographyRunBinding: client.binding,
		Node: "node", MaxEvents: returnMaximumEventPageSize + 1})
	require.EqualError(t, err, returnEventRequestInvalidError)
	require.Zero(t, events)
	require.Zero(t, counter.calls)
}
