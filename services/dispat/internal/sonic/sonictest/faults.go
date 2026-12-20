//go:build !tinygo

package sonictest

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
)

const (
	// FaultMessage is the error text of every request the endpoint drops.
	FaultMessage            = "injected endpoint fault"
	faultCode               = -32000
	jsonRPCVersion          = "2.0"
	jsonContentType         = "application/json"
	contentTypeHeader       = "Content-Type"
	batchOpeningByte        = '['
	noFaultIndex            = -1
	maximumRequestBodyBytes = 1 << 20
)

// Faults is a JSON-RPC endpoint in front of the node that drops one chosen request, as a flaky provider does: a
// test arms the nth call of a method from now and learns whether that call was made.
type Faults struct {
	next    http.Handler
	mu      sync.Mutex
	method  string
	pending int
	isFired bool
	calls   map[string]int
}

type faultRequest struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
}

type faultResponse struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Error   faultError      `json:"error"`
}

type faultError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// ServeFaults starts the node on loopback behind a Faults endpoint; the caller closes the server.
func (n *Node) ServeFaults() (*httptest.Server, *Faults, error) {
	handler, err := n.Handler()
	if err != nil {
		return nil, nil, err
	}
	faults := &Faults{next: handler, pending: noFaultIndex, calls: map[string]int{}}
	return httptest.NewServer(faults), faults, nil
}

// Fail drops the call of the JSON-RPC method (such as eth_call) that comes after skip others of it; skip 0 drops
// the next one.
func (f *Faults) Fail(method string, skip int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.method, f.pending, f.isFired = method, skip, false
}

// Clear disarms the endpoint.
func (f *Faults) Clear() { f.Fail("", noFaultIndex) }

// IsFired reports whether the armed call was dropped.
func (f *Faults) IsFired() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.isFired
}

// Calls counts the requests of the JSON-RPC method the endpoint has seen.
func (f *Faults) Calls(method string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[method]
}

func (f *Faults) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	body, err := io.ReadAll(io.LimitReader(request.Body, maximumRequestBodyBytes))
	if err != nil || len(body) == 0 || body[0] == batchOpeningByte {
		request.Body = io.NopCloser(bytes.NewReader(body))
		f.next.ServeHTTP(writer, request)
		return
	}
	var call faultRequest
	if json.Unmarshal(body, &call) == nil && f.isDropped(call.Method) {
		writer.Header().Set(contentTypeHeader, jsonContentType)
		_ = json.NewEncoder(writer).Encode(faultResponse{Version: jsonRPCVersion, ID: call.ID, Error: faultError{Code: faultCode, Message: FaultMessage}})
		return
	}
	request.Body = io.NopCloser(bytes.NewReader(body))
	f.next.ServeHTTP(writer, request)
}

func (f *Faults) isDropped(method string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls[method]++
	if method != f.method || f.pending == noFaultIndex {
		return false
	}
	if f.pending > 0 {
		f.pending--
		return false
	}
	f.pending, f.isFired = noFaultIndex, true
	return true
}
