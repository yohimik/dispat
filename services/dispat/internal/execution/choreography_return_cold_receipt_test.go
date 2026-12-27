// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReturnReceiptSignsOnlyAfterReadingTheDurableLedger(t *testing.T) {
	f, writer, binding, spec := newChoreographyLedgerFixture(t)
	ctx := t.Context()
	claim := choreographyGitErrorsClaim(t, writer, spec)
	accepted, err := writer.PersistClaim(ctx, claim)
	require.NoError(t, err)
	require.True(t, accepted.Accepted)
	query, err := FormatClaimReceiptQuery(claim)
	require.NoError(t, err)
	document, err := json.Marshal(query)
	require.NoError(t, err)

	cold := f.second(t)
	opts := writer.opts
	opts.Mailbox = cold.mailbox
	reader, err := NewGitChoreographyPersist(opts)
	require.NoError(t, err)
	broker, err := RecoverFirstNodeBroker(ctx, choreographyFixtureBrokerOptions(reader))
	require.NoError(t, err)
	handler, err := NewChoreographyReturnHandler(ReturnHandlerOptions{
		Broker: broker, Signer: cold.signer, Binding: binding,
		MaxClaimBytes: returnReplyLimit, MaxResultBytes: opts.MaxPackBytes, TempDir: t.TempDir(),
	})
	require.NoError(t, err)

	request := func(scheme string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, scheme+"://first.example"+returnReceiptPath,
			bytes.NewReader(document))
		req.Header.Set(returnSignatureHeader, cold.signer.Sign(returnQueryKind, document))
		reply := httptest.NewRecorder()
		handler.ServeHTTP(reply, req)
		return reply
	}
	real := cold.mailbox.remote
	readFailure := errors.New("retained receipt ledger unavailable")
	fault := &retainedFeedIdentityFault{transportx: real, ledger: opts.Ledger.Branch, at: 1, listErr: readFailure}
	cold.mailbox.remote = fault
	cleartext := request("http")
	require.Equal(t, http.StatusUpgradeRequired, cleartext.Code)
	require.Empty(t, cleartext.Header().Get(returnSignatureHeader))
	require.Zero(t, fault.listings)

	uncertain := request("https")
	require.Equal(t, http.StatusServiceUnavailable, uncertain.Code)
	require.Equal(t, returnReceiptStatusUnknownMessage+"\n", uncertain.Body.String())
	require.Empty(t, uncertain.Header().Get(returnSignatureHeader))

	cold.mailbox.remote = real
	reply := request("https")
	require.Equal(t, http.StatusOK, reply.Code, "%s", reply.Body.String())
	require.True(t, cold.signer.IsSignatureValid(returnReplyKind, reply.Body.Bytes(), reply.Header().Get(returnSignatureHeader)))
	var proof ChoreographyReceipt
	require.NoError(t, json.Unmarshal(reply.Body.Bytes(), &proof))
	require.Equal(t, accepted, proof)
	require.Equal(t, accepted.OID, remoteChoreographyOID(t, f, spec.Branch))
	require.Equal(t, accepted.Cursor.OID, remoteChoreographyOID(t, f, opts.Ledger.Branch))
}
