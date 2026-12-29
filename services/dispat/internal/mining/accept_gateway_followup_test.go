//go:build !tinygo && !windows

package mining

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
)

const acceptGatewayRPCEnv = "FAKE_SONIC_ACCEPT_GATEWAY_RPC"

func TestStuckFollowupAcceptGatewayFailureIsLoggedWithoutSend(t *testing.T) {
	j := newRaceJob(t, 1)
	digest := common.HexToHash(raceDigest)
	j.reveal(t, digest)
	nodeHandler, err := j.f.node.Handler()
	require.NoError(t, err)
	var estimates, broadcasts atomic.Int32
	winnerResult := make(chan error, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "unreadable request", http.StatusBadRequest)
			return
		}
		var req struct{ Method string }
		if json.Unmarshal(body, &req) == nil {
			switch req.Method {
			case estimateGasMethod:
				estimates.Add(1)
				winnerResult <- j.client.Accept(t.Context(), j.id.Hex(), digest)
				http.Error(w, "accept estimate unavailable", http.StatusBadGateway)
				return
			case sendRawTransactionMethod:
				broadcasts.Add(1)
			}
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		nodeHandler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	t.Setenv(acceptGatewayRPCEnv, server.URL)
	cfg, _ := j.f.minerConfig("LATE_ACCEPT")
	cfg.Sonic.RPCEnv = acceptGatewayRPCEnv
	var logs bytes.Buffer
	chain, err := MinerChain(t.Context(), cfg, zerolog.New(&logs), sonic.MarketplaceFactory{})
	require.NoError(t, err)
	t.Cleanup(chain.Close)

	require.NoError(t, chain.Accept(t.Context(), j.id.Hex(), digest))
	require.EqualValues(t, 1, estimates.Load())
	require.NoError(t, <-winnerResult)
	require.Zero(t, broadcasts.Load())
	require.Equal(t, 1, j.accepts())
	require.Contains(t, logs.String(), settledByOtherPartyMessage)
	require.Contains(t, logs.String(), `"sent":false`)
	require.NotContains(t, logs.String(), `"sent":true`)
}
