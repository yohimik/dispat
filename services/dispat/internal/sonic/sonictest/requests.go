//go:build !tinygo

package sonictest

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
)

const (
	// adminMethodPrefix marks the fake_ namespace a test steers the node with; it is not a client's request.
	adminMethodPrefix = "fake_"
	// maximumRequestBytes bounds the body the counter reads, as the RPC server bounds it.
	maximumRequestBytes = 5 << 20
)

// clientRequests counts the requests a client sent to the node: reads and transactions alike.
type clientRequests struct{ count atomic.Int64 }

// countingHandler counts each HTTP request that carries at least one call outside the fake_ namespace.
type countingHandler struct {
	counter *clientRequests
	next    http.Handler
}

func (h countingHandler) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	body, err := io.ReadAll(io.LimitReader(request.Body, maximumRequestBytes))
	if err != nil {
		http.Error(writer, err.Error(), http.StatusBadRequest)
		return
	}
	request.Body = io.NopCloser(bytes.NewReader(body))
	if isClientRequest(body) {
		h.counter.count.Add(1)
	}
	h.next.ServeHTTP(writer, request)
}

type rpcCall struct{ Method string }

// isClientRequest reports whether a JSON-RPC body, one call or a batch, names a method a client sends. A body
// that does not parse, a null body and an empty batch count: only a test's own fake_ calls are left out.
func isClientRequest(body []byte) bool {
	var calls []rpcCall
	if err := json.Unmarshal(body, &calls); err != nil {
		var call rpcCall
		if err := json.Unmarshal(body, &call); err != nil {
			return true
		}
		calls = []rpcCall{call}
	}
	return len(calls) == 0 || slices.ContainsFunc(calls, func(call rpcCall) bool { return !strings.HasPrefix(call.Method, adminMethodPrefix) })
}

// Requests counts the HTTP requests clients sent, reads and transactions alike; fake_ calls are not counted.
func (n *Node) Requests() int64 { return n.requests.count.Load() }

// Requests is Node.Requests for a test in another process.
func (s *adminService) Requests() int64 { return s.n.Requests() }
