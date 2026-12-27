// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type returnPersistenceLimitBroker struct {
	ChoreographyReturnBrokerx
	read func(ChoreographyEventCursor, int) (ChoreographyEventPage, error)
}

func (b *returnPersistenceLimitBroker) ReadEvents(_ context.Context,
	cursor ChoreographyEventCursor, limit int) (ChoreographyEventPage, error) {
	return b.read(cursor, limit)
}

func TestChoreographyReturnNeverSignsAnOversizeOrUnsettledLedgerPage(t *testing.T) {
	signer, err := NewSigner("page limit test key")
	require.NoError(t, err)
	binding := ChoreographyRunBinding{Run: FormatRunID(), Generation: "generation", PlanDigest: "plan", GraphDigest: "graph"}
	broker := &returnPersistenceLimitBroker{}
	handler, err := NewChoreographyReturnHandler(ReturnHandlerOptions{
		Broker: broker, Signer: signer, Binding: binding, MaxClaimBytes: returnReplyLimit,
		MaxResultBytes: returnReplyLimit, TempDir: t.TempDir(),
	})
	require.NoError(t, err)
	cursor := ChoreographyEventCursor{OID: "prior", Sequence: 5}
	request := ChoreographyEventRequest{ChoreographyRunBinding: binding, Node: "node-a", Cursor: cursor, MaxEvents: 2}
	document, err := json.Marshal(request)
	require.NoError(t, err)
	poll := func(t *testing.T) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "https://first.invalid"+returnEventsPath,
			bytes.NewReader(document))
		req.Header.Set(returnSignatureHeader, signer.Sign(returnEventsKind, document))
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, req)
		return resp
	}
	exact := ChoreographyEventPage{Cursor: ChoreographyEventCursor{OID: "next", Sequence: 6},
		Head: ChoreographyEventCursor{OID: "next", Sequence: 6}, Events: []ChoreographyEvent{
			{Kind: ChoreographyTerminal, Task: "build", TaskOID: "terminal", Sequence: 6},
		}}
	t.Run("reader cannot authenticate the next page", func(t *testing.T) {
		broker.read = func(at ChoreographyEventCursor, limit int) (ChoreographyEventPage, error) {
			require.Equal(t, cursor, at)
			require.Equal(t, request.MaxEvents, limit)
			return ChoreographyEventPage{}, errors.New("retained ledger unavailable")
		}
		resp := poll(t)
		require.Equal(t, http.StatusServiceUnavailable, resp.Code)
		require.Empty(t, resp.Header().Get(returnSignatureHeader))
	})
	t.Run("even one event exceeds the wire limit", func(t *testing.T) {
		var limits []int
		broker.read = func(at ChoreographyEventCursor, limit int) (ChoreographyEventPage, error) {
			require.Equal(t, cursor, at)
			limits = append(limits, limit)
			page := exact
			event := exact.Events[0]
			event.Task = strings.Repeat("x", returnEventPageLimit)
			page.Events = []ChoreographyEvent{event}
			return page, nil
		}
		resp := poll(t)
		require.Equal(t, http.StatusServiceUnavailable, resp.Code)
		require.Empty(t, resp.Header().Get(returnSignatureHeader))
		require.Equal(t, []int{2, 1}, limits)
	})
	broker.read = func(at ChoreographyEventCursor, limit int) (ChoreographyEventPage, error) {
		require.Equal(t, cursor, at)
		require.Equal(t, request.MaxEvents, limit)
		return exact, nil
	}
	resp := poll(t)
	require.Equal(t, http.StatusOK, resp.Code)
	require.True(t, signer.IsSignatureValid(returnPageKind, resp.Body.Bytes(), resp.Header().Get(returnSignatureHeader)))
	var page ChoreographyEventPage
	require.NoError(t, strictJSON(resp.Body.Bytes(), &page))
	require.Equal(t, exact, page)
}
