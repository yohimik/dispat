// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	choreographyReturnDrainErrorsSecret   = "return-drain-secret"
	choreographyReturnDrainErrorsMaxBytes = 1 << 20
	choreographyReturnDrainErrorsNode     = "peer"
	choreographyReturnDrainErrorsRequest  = "peer-stop"
	choreographyReturnDrainErrorsDigest   = "request-digest"
	choreographyReturnDrainErrorsOther    = "other"
	choreographyReturnDrainErrorsOID      = "ledger-oid"
)

var choreographyReturnDrainErrorsCause = errors.New("the ledger is unreadable")

// choreographyReturnDrainErrorsBroker answers drain and join receipt lookups
// with chosen outcomes; every other broker call is outside these tests.
type choreographyReturnDrainErrorsBroker struct {
	ChoreographyReturnBrokerx
	drain      ChoreographyDrainReceipt
	join       ChoreographyJoinReceipt
	found      bool
	err        error
	drainQuery ChoreographyDrainReceiptQuery
	joinQuery  ChoreographyJoinReceiptQuery
}

func (b *choreographyReturnDrainErrorsBroker) DrainNode(context.Context, ChoreographyDrainProposal) (ChoreographyDrainReceipt, error) {
	return b.drain, b.err
}

func (b *choreographyReturnDrainErrorsBroker) LookupDrainReceipt(_ context.Context,
	query ChoreographyDrainReceiptQuery) (ChoreographyDrainReceipt, bool, error) {
	b.drainQuery = query
	return b.drain, b.found, b.err
}

func (b *choreographyReturnDrainErrorsBroker) AdmitNode(context.Context, ChoreographyJoinProposal) (ChoreographyJoinReceipt, error) {
	return b.join, b.err
}

func (b *choreographyReturnDrainErrorsBroker) LookupJoinReceipt(_ context.Context,
	query ChoreographyJoinReceiptQuery) (ChoreographyJoinReceipt, bool, error) {
	b.joinQuery = query
	return b.join, b.found, b.err
}

// newChoreographyReturnDrainErrorsClient serves broker over pinned TLS and
// answers a client of the same run.
func newChoreographyReturnDrainErrorsClient(t *testing.T,
	broker *choreographyReturnDrainErrorsBroker) (*ChoreographyReturnClient, ChoreographyRunBinding) {
	t.Helper()
	signer, err := NewSigner(choreographyReturnDrainErrorsSecret)
	require.NoError(t, err)
	binding := ChoreographyRunBinding{Run: FormatRunID(), Generation: "generation", PlanDigest: "plan",
		GraphDigest: "graph"}
	handler, err := NewChoreographyReturnHandler(ReturnHandlerOptions{Broker: broker, Signer: signer,
		Binding: binding, MaxClaimBytes: choreographyReturnDrainErrorsMaxBytes,
		MaxResultBytes: choreographyReturnDrainErrorsMaxBytes, TempDir: t.TempDir()})
	require.NoError(t, err)
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	pinned := sha256.Sum256(server.Certificate().Raw)
	client, err := NewChoreographyReturnClient(ReturnClientOptions{BaseURL: server.URL,
		PinnedCertSHA256: hex.EncodeToString(pinned[:]), Signer: signer, Binding: binding,
		MaxResultBytes: choreographyReturnDrainErrorsMaxBytes})
	require.NoError(t, err)
	t.Cleanup(func() { client.Close() })
	return client, binding
}

func TestChoreographyReturnDrainErrorsLookupAnswersOnlyASettledReceipt(t *testing.T) {
	broker := &choreographyReturnDrainErrorsBroker{}
	client, binding := newChoreographyReturnDrainErrorsClient(t, broker)
	query := ChoreographyDrainReceiptQuery{ChoreographyRunBinding: binding, GraphRootOID: choreographyReturnDrainErrorsOID,
		Node: choreographyReturnDrainErrorsNode, RequestID: choreographyReturnDrainErrorsRequest,
		RequestDigest: choreographyReturnDrainErrorsDigest, ExpectedLedgerOID: choreographyReturnDrainErrorsOID}
	settled := ChoreographyDrainReceipt{ChoreographyRunBinding: binding, GraphRootOID: query.GraphRootOID,
		Node: query.Node, RequestID: query.RequestID, RequestDigest: query.RequestDigest, Accepted: true,
		Cursor: ChoreographyEventCursor{OID: choreographyReturnDrainErrorsOID}}
	undecided := settled
	undecided.Accepted = false
	foreign := settled
	foreign.RequestID = choreographyReturnDrainErrorsOther
	incomplete := query
	incomplete.Node = ""
	tests := []struct {
		name    string
		query   ChoreographyDrainReceiptQuery
		receipt ChoreographyDrainReceipt
		found   bool
		err     error
		want    string
	}{
		{name: "incomplete query", query: incomplete, want: "HTTP 400"},
		{name: "unreadable ledger", query: query, err: choreographyReturnDrainErrorsCause, want: "HTTP 503"},
		{name: "receipt that is neither accepted nor refused", query: query, receipt: undecided, found: true,
			want: "HTTP 500"},
		{name: "receipt of another request", query: query, receipt: foreign, found: true,
			want: returnDrainResponseInvalid},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			broker.drain, broker.found, broker.err = test.receipt, test.found, test.err
			receipt, found, err := client.LookupDrain(t.Context(), test.query)
			require.ErrorContains(t, err, test.want)
			require.False(t, found)
			require.Zero(t, receipt)
		})
	}
	broker.drain, broker.found, broker.err = ChoreographyDrainReceipt{}, false, nil
	receipt, found, err := client.LookupDrain(t.Context(), query)
	require.NoError(t, err, "an unsettled drain is no error")
	require.False(t, found)
	require.Zero(t, receipt)
	require.Equal(t, query, broker.drainQuery)
	broker.drain, broker.found = settled, true
	receipt, found, err = client.LookupDrain(t.Context(), query)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, settled, receipt)
}
