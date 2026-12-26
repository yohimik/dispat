//go:build !tinygo

package sonictest

import (
	"testing"

	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/stretchr/testify/require"
)

func TestRequestsCountClientCallsAndLeaveOutTheTestsOwn(t *testing.T) {
	n := New()
	server, err := n.Serve()
	require.NoError(t, err)
	defer server.Close()
	client, err := rpc.DialHTTP(server.URL)
	require.NoError(t, err)
	defer client.Close()
	var methods []string
	require.NoError(t, client.Call(&methods, "fake_methods"))
	require.Zero(t, n.Requests(), "a test's own fake_ call is not a client's request")
	var chainID hexutil.Uint64
	require.NoError(t, client.Call(&chainID, "eth_chainId"))
	require.Equal(t, int64(1), n.Requests())
	batch := []rpc.BatchElem{{Method: "eth_chainId", Result: &chainID}, {Method: "fake_methods", Result: &methods}}
	require.NoError(t, client.BatchCall(batch))
	require.Equal(t, int64(2), n.Requests(), "a batch with one client call counts once")
	var counted int64
	require.NoError(t, client.Call(&counted, "fake_requests"))
	require.Equal(t, int64(2), counted)
}

func TestRequestsCountEveryBodyButAFakeCall(t *testing.T) {
	for _, tc := range []struct {
		body      string
		isCounted bool
	}{
		{`null`, true}, {`[]`, true}, {`not json`, true}, {`{"method":"eth_chainId"}`, true},
		{`[{"method":"fake_methods"},{"method":"eth_call"}]`, true},
		{`{"method":"fake_methods"}`, false}, {`[{"method":"fake_methods"}]`, false},
	} {
		require.Equal(t, tc.isCounted, isClientRequest([]byte(tc.body)), tc.body)
	}
}
