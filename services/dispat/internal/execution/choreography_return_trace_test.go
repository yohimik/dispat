// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// lockedBuffer is a log sink two goroutines may write to.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) lines(t *testing.T, message string) []map[string]any {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	var found []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(b.buf.String()), "\n") {
		var event map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &event))
		if event["message"] == message {
			found = append(found, event)
		}
	}
	return found
}

// TestReturnExchangesAreTracedOnBothSides: every HTTPS exchange of the
// return channel is one trace line on the node that sends it and one on the
// first node that serves it, naming the path, the status and the bytes, and
// neither line carries a body, a signature or the secret.
func TestReturnExchangesAreTracedOnBothSides(t *testing.T) {
	signer, err := NewSigner(returnTransportTestSecret)
	require.NoError(t, err)
	feed := newHeldEventFeed()
	feed.append("assets")
	binding := ChoreographyRunBinding{Run: "transport-run", Generation: "transport-generation",
		PlanDigest: "transport-plan", GraphDigest: "transport-graph"}
	served := &lockedBuffer{}
	handler, err := NewChoreographyReturnHandler(ReturnHandlerOptions{Broker: feed, Signer: signer,
		Binding: binding, MaxClaimBytes: heldEventTestMaxDocument, MaxResultBytes: heldEventTestMaxDocument,
		TempDir: t.TempDir(), Log: zerolog.New(served).Level(zerolog.TraceLevel)})
	require.NoError(t, err)
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	sent := &lockedBuffer{}
	client, err := NewChoreographyReturnClient(ReturnClientOptions{BaseURL: server.URL,
		PinnedCertSHA256: returnTransportTestPin(server), Signer: signer, Binding: binding,
		MaxResultBytes: returnTransportTestMaxResultBytes, Log: zerolog.New(sent).Level(zerolog.TraceLevel)})
	require.NoError(t, err)
	defer client.Close()

	_, err = client.PollEvents(t.Context(), ChoreographyEventRequest{ChoreographyRunBinding: binding,
		Node: heldEventTestNode, MaxEvents: compiledEventPageSize})
	require.NoError(t, err)

	clientLines := sent.lines(t, returnExchangeLogMessage)
	require.Len(t, clientLines, 1)
	assert.Equal(t, returnEventsPath, clientLines[0][returnExchangePathLogKey])
	assert.Equal(t, string(returnEventsKind), clientLines[0][returnExchangeKindLogKey])
	assert.EqualValues(t, 200, clientLines[0][returnExchangeStatusLogKey])
	assert.Equal(t, true, clientLines[0][returnExchangeAnsweredLogKey])
	assert.Positive(t, clientLines[0][returnExchangeSentLogKey])
	serverLines := served.lines(t, returnExchangeServedLogMessage)
	require.Len(t, serverLines, 1)
	assert.Equal(t, returnEventsPath, serverLines[0][returnExchangePathLogKey])
	assert.EqualValues(t, 200, serverLines[0][returnExchangeStatusLogKey])
	assert.Positive(t, serverLines[0][returnExchangeSentLogKey], "the page's bytes are counted")
	for _, log := range []*lockedBuffer{sent, served} {
		text := log.buf.String()
		assert.NotContains(t, text, returnTransportTestSecret)
		assert.NotContains(t, text, "assets", "no body is logged")
	}
}
