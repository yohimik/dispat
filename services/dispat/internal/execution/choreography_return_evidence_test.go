// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type returnEvidenceTransport struct {
	status    int
	reply     []byte
	signature string
}

func (rt *returnEvidenceTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		_ = req.Body.Close()
	}
	header := make(http.Header)
	header.Set(returnSignatureHeader, rt.signature)
	return &http.Response{StatusCode: rt.status, Header: header,
		Body: io.NopCloser(bytes.NewReader(rt.reply))}, nil
}

func newReturnEvidenceClient(t *testing.T) (*ChoreographyReturnClient, *returnEvidenceTransport) {
	t.Helper()
	signer, err := NewSigner("return evidence test key")
	require.NoError(t, err)
	client, err := NewChoreographyReturnClient(ReturnClientOptions{
		BaseURL: "https://first.invalid", PinnedCertSHA256: strings.Repeat("a", 64),
		Signer: signer, Binding: ChoreographyRunBinding{
			Run: FormatRunID(), Generation: "generation", PlanDigest: "plan", GraphDigest: "graph",
		}, MaxResultBytes: 1024,
	})
	require.NoError(t, err)
	transport := &returnEvidenceTransport{status: http.StatusOK}
	client.client.Transport = transport
	t.Cleanup(client.Close)
	return client, transport
}

func (rt *returnEvidenceTransport) answer(t *testing.T, signer *Signer, kind MessageKind, document any) {
	t.Helper()
	var err error
	rt.reply, err = json.Marshal(document)
	require.NoError(t, err)
	rt.signature = signer.Sign(kind, rt.reply)
}

func TestChoreographyReturnRequiresReceiptsForTheExactSubmission(t *testing.T) {
	client, transport := newReturnEvidenceClient(t)
	binding := client.binding
	node, task := "node-a", "build"
	branch := FormatChoreographyTaskBranch(binding.Run, task)
	probe := ChoreographyProbeReply{ChoreographyRunBinding: binding, Node: node,
		Branch: "dispat-probe", AssignmentOID: "probe-assignment"}
	claim := ChoreographyClaimProposal{ChoreographyRunBinding: binding, Node: node, Task: task,
		Attempt: 1, Branch: branch, ProposalID: "claim-proposal", InputsDigest: "inputs",
		ExpectedOID: "reservation", ExpectedLedgerOID: "ledger", GraphRootOID: "graph-root",
		MembershipEpochOID: "membership", CapacityAuthorityID: "authority", LeaseIntentID: "lease", LeaseWeight: 1}
	ack := ChoreographyAckProposal{ChoreographyRunBinding: binding, Node: node, Task: task,
		Attempt: 1, Branch: branch, ProposalID: "ack-proposal", CancelOID: "cancel", AssignmentOID: "claim"}
	payload := strings.NewReader("worker result payload")
	result, err := PrepareChoreographyResult(t.Context(), ChoreographyResultProposal{
		ChoreographyRunBinding: binding, Node: node, Task: task, Attempt: 1, Branch: branch,
		ClaimOID: "claim", InputsDigest: "inputs", ProposalID: "result-proposal", ResultDigest: "result",
	}, payload, client.maxResultBytes)
	require.NoError(t, err)
	claimQuery, err := FormatClaimReceiptQuery(claim)
	require.NoError(t, err)
	ackQuery, err := FormatAckReceiptQuery(ack)
	require.NoError(t, err)
	resultQuery, err := FormatResultReceiptQuery(result)
	require.NoError(t, err)
	probeQuery := ChoreographyReceiptQuery{ChoreographyRunBinding: binding, Kind: MessageResult,
		Node: node, Task: PreflightTask, Branch: probe.Branch, ProposalID: probe.AssignmentOID}

	for _, test := range []struct {
		name   string
		submit func(*testing.T) (ChoreographyReceipt, error)
		query  ChoreographyReceiptQuery
		change func(*ChoreographyReceipt)
		want   string
	}{
		{name: "probe receipt answers a different assignment", query: probeQuery,
			submit: func(t *testing.T) (ChoreographyReceipt, error) { return client.SubmitProbe(t.Context(), probe) },
			change: func(r *ChoreographyReceipt) { r.ProposalID = "previous-assignment" },
			want:   returnProbeReceiptMismatchError},
		{name: "claim receipt binds different inputs", query: claimQuery,
			submit: func(t *testing.T) (ChoreographyReceipt, error) { return client.SubmitClaim(t.Context(), claim) },
			change: func(r *ChoreographyReceipt) { r.ProposalDigest = "other-claim-digest" },
			want:   returnClaimReceiptMismatchError},
		{name: "ack receipt comes from a different branch", query: ackQuery,
			submit: func(t *testing.T) (ChoreographyReceipt, error) { return client.SubmitAck(t.Context(), ack) },
			change: func(r *ChoreographyReceipt) { r.Branch = "dispat-other-task" },
			want:   returnAckReceiptMismatchError},
		{name: "result receipt is from a previous attempt", query: resultQuery,
			submit: func(t *testing.T) (ChoreographyReceipt, error) {
				return client.SubmitResult(t.Context(), result, payload)
			},
			change: func(r *ChoreographyReceipt) { r.Attempt++ },
			want:   returnResultReceiptMismatchError},
		{name: "lookup returns a receipt for a different proposal digest", query: resultQuery,
			submit: func(t *testing.T) (ChoreographyReceipt, error) {
				r, found, err := client.LookupReceipt(t.Context(), resultQuery)
				require.Equal(t, err == nil, found)
				return r, err
			},
			change: func(r *ChoreographyReceipt) { r.ProposalDigest = "other-result-digest" },
			want:   returnQueriedReceiptIdentityError},
	} {
		t.Run(test.name, func(t *testing.T) {
			q := test.query
			exact := ChoreographyReceipt{ChoreographyRunBinding: binding,
				Kind: q.Kind, Task: q.Task, Attempt: q.Attempt, Node: q.Node,
				Branch: q.Branch, ProposalID: q.ProposalID, ProposalDigest: q.ProposalDigest,
				OID: "accepted-object", Accepted: true}
			unrelated := exact
			test.change(&unrelated)
			transport.answer(t, client.signer, returnReplyKind, unrelated)
			got, err := test.submit(t)
			require.EqualError(t, err, test.want)
			require.Zero(t, got)

			transport.answer(t, client.signer, returnReplyKind, exact)
			got, err = test.submit(t)
			require.NoError(t, err)
			require.Equal(t, exact, got)
		})
	}
	t.Run("lookup distinguishes explicit absence from a failed response", func(t *testing.T) {
		transport.status = http.StatusNotFound
		receipt, found, err := client.LookupReceipt(t.Context(), resultQuery)
		require.NoError(t, err)
		require.False(t, found)
		require.Zero(t, receipt)

		transport.status = http.StatusServiceUnavailable
		receipt, found, err = client.LookupReceipt(t.Context(), resultQuery)
		require.EqualError(t, err, fmt.Sprintf(returnResponseUnsettledFormat, http.StatusServiceUnavailable))
		require.False(t, found)
		require.Zero(t, receipt)
	})
}

func TestChoreographyReturnDoesNotAdvanceCursorOnUntrustedEventPage(t *testing.T) {
	client, transport := newReturnEvidenceClient(t)
	request := ChoreographyEventRequest{ChoreographyRunBinding: client.binding, Node: "node-a",
		Cursor: ChoreographyEventCursor{OID: "prior", Sequence: 4}, MaxEvents: 1}
	tip := ChoreographyEventCursor{OID: "next", Sequence: 5}
	event := ChoreographyEvent{Sequence: 5, Kind: ChoreographyClaimAccepted, Task: "build", TaskOID: "claim"}
	exact := ChoreographyEventPage{Events: []ChoreographyEvent{event}, Cursor: tip, Head: tip}

	t.Run("event lacks task commit", func(t *testing.T) {
		malformed := event
		malformed.TaskOID = ""
		page := exact
		page.Events = []ChoreographyEvent{malformed}
		transport.answer(t, client.signer, returnPageKind, page)
		got, err := client.PollEvents(t.Context(), request)
		require.EqualError(t, err, returnEventPageStateError)
		require.Zero(t, got)
	})
	t.Run("page is signed as a receipt", func(t *testing.T) {
		transport.answer(t, client.signer, returnReplyKind, exact)
		got, err := client.PollEvents(t.Context(), request)
		require.EqualError(t, err, returnEventPageSignatureError)
		require.Zero(t, got)
	})
	t.Run("non-success status carries a valid page", func(t *testing.T) {
		transport.answer(t, client.signer, returnPageKind, exact)
		transport.status = http.StatusServiceUnavailable
		t.Cleanup(func() { transport.status = http.StatusOK })
		got, err := client.PollEvents(t.Context(), request)
		require.EqualError(t, err, fmt.Sprintf(returnEventFeedStatusFormat, http.StatusServiceUnavailable))
		require.Zero(t, got)
	})

	got, err := client.PollEvents(t.Context(), request)
	require.NoError(t, err)
	require.Equal(t, exact, got)
}
