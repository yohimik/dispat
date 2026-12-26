// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

const choreographyReturnJoinErrorsAuthority = "22222222222222222222222222222222"

func TestChoreographyReturnJoinErrorsLookupAnswersOnlyASettledReceipt(t *testing.T) {
	broker := &choreographyReturnDrainErrorsBroker{}
	client, binding := newChoreographyReturnDrainErrorsClient(t, broker)
	query := ChoreographyJoinReceiptQuery{ChoreographyRunBinding: binding, GraphRootOID: choreographyReturnDrainErrorsOID,
		Node: choreographyReturnDrainErrorsNode, RequestID: choreographyReturnDrainErrorsRequest,
		RequestDigest: choreographyReturnDrainErrorsDigest, ExpectedLedgerOID: choreographyReturnDrainErrorsOID}
	settled := ChoreographyJoinReceipt{ChoreographyRunBinding: binding, GraphRootOID: query.GraphRootOID,
		Node: query.Node, RequestID: query.RequestID, RequestDigest: query.RequestDigest, Accepted: true,
		Member: ChoreographyRuntimeNode{Name: query.Node, AuthorityID: choreographyReturnJoinErrorsAuthority},
		Cursor: ChoreographyEventCursor{OID: choreographyReturnDrainErrorsOID}}
	undecided := settled
	undecided.Accepted = false
	anonymous := settled
	anonymous.Member.AuthorityID = ""
	incomplete := query
	incomplete.RequestDigest = ""
	tests := []struct {
		name    string
		query   ChoreographyJoinReceiptQuery
		receipt ChoreographyJoinReceipt
		found   bool
		err     error
		want    string
	}{
		{name: "incomplete query", query: incomplete, want: "HTTP 400"},
		{name: "unreadable ledger", query: query, err: choreographyReturnDrainErrorsCause, want: "HTTP 503"},
		{name: "receipt that is neither accepted nor refused", query: query, receipt: undecided, found: true,
			want: "HTTP 500"},
		{name: "accepted member without an authority", query: query, receipt: anonymous, found: true,
			want: joinResponseInvalid},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			broker.join, broker.found, broker.err = test.receipt, test.found, test.err
			receipt, found, err := client.LookupJoin(t.Context(), test.query)
			require.ErrorContains(t, err, test.want)
			require.False(t, found)
			require.Zero(t, receipt)
		})
	}
	broker.join, broker.found, broker.err = ChoreographyJoinReceipt{}, false, nil
	receipt, found, err := client.LookupJoin(t.Context(), query)
	require.NoError(t, err, "an unsettled join is no error")
	require.False(t, found)
	require.Zero(t, receipt)
	require.Equal(t, query, broker.joinQuery)
	broker.join, broker.found = settled, true
	receipt, found, err = client.LookupJoin(t.Context(), query)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, settled, receipt)
}
