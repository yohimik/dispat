//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package sonic

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

type claimSeatRPCFault struct {
	method     string
	reply      map[string]any
	dropStatus bool
}

func TestClaimSeatClassifiesOnlyDefiniteExecutionReverts(t *testing.T) {
	structured := map[string]any{"code": 3, "message": "execution reverted", "data": "0x11223344"}
	for _, tc := range []struct {
		name       string
		fault      claimSeatRPCFault
		isRevert   bool
		isRejected bool
		isSigned   bool
	}{
		{
			name: "structured estimate revert", fault: claimSeatRPCFault{method: "eth_estimateGas", reply: map[string]any{"error": structured}}, isRevert: true, isRejected: true,
		},
		{
			name: "same RPC error from the code read", fault: claimSeatRPCFault{method: "eth_getCode", reply: map[string]any{"error": structured}}, isRejected: true,
		},
		{
			name: "generic RPC refusal", fault: claimSeatRPCFault{method: "eth_estimateGas", reply: map[string]any{"error": map[string]any{"code": -32000, "message": "execution reverted"}}},
			isRejected: true,
		},
		{
			name: "malformed revert data", fault: claimSeatRPCFault{method: "eth_estimateGas", reply: map[string]any{"error": map[string]any{"code": 3, "message": "execution reverted", "data": "0xzz"}}},
			isRejected: true,
		},
		{
			name: "no contract code", fault: claimSeatRPCFault{method: "eth_getCode", reply: map[string]any{"result": "0x"}}, isRejected: true,
		},
		{name: "estimate transport failure", fault: claimSeatRPCFault{method: "eth_estimateGas"}},
		{name: "submission outcome is unknown", fault: claimSeatRPCFault{method: "eth_sendRawTransaction"}, isSigned: true},
		{name: "matching failed mined receipt", isRevert: true, isSigned: true},
		{name: "matching receipt missing its status", fault: claimSeatRPCFault{method: "eth_getTransactionReceipt", dropStatus: true}, isSigned: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newBondedMarket(t)
			ctx := t.Context()
			id := common.HexToHash("0x4a20")
			miners := []common.Address{common.HexToAddress("0x01"), common.HexToAddress("0x02")}
			for _, miner := range miners {
				m.node.Deposit(miner, sonictest.Wei(100))
			}
			m.node.AddJob(sonictest.JobOptions{
				ID: id, Client: m.clientAt, Miners: miners, Reward: (*hexutil.Big)(sonictest.Wei(10)),
				Status: sonictest.StatusChallengeable, Result: m.paid, DisclosedAgo: 60,
			})
			_, err := m.other.Challenge(ctx, id)
			require.NoError(t, err)
			m.node.Mine(6)
			_, err = m.juror.Draw(ctx, id)
			require.NoError(t, err)
			before := len(m.node.Transactions())
			isMined := tc.fault.method == "" || tc.fault.dropStatus
			if isMined {
				m.node.RevertNext("jury.claimSeat", m.jurorAt)
			}
			if tc.fault.method != "" {
				overrideClaimSeatRPC(t, m, tc.fault)
			}

			runtime := &runtimeClient{Client: m.juror}
			hash, err := runtime.ClaimSeat(ctx, id.Hex(), 0)
			require.Error(t, err)
			if tc.isRevert {
				require.ErrorIs(t, err, marketplace.ErrContractReverted)
			} else {
				require.NotErrorIs(t, err, marketplace.ErrContractReverted)
			}
			if tc.isRejected {
				require.ErrorIs(t, err, marketplace.ErrRejectedEstimate)
				require.ErrorIs(t, err, ErrRejectedEstimate)
				require.ErrorContains(t, err, gasEstimationError)
			} else {
				require.NotErrorIs(t, err, marketplace.ErrRejectedEstimate)
			}
			if tc.isSigned {
				require.NotEmpty(t, hash)
			} else {
				require.Empty(t, hash)
			}
			if isMined {
				require.ErrorContains(t, err, "Sonic transaction "+hash+" reverted")
				mined := m.node.Transactions()
				require.Len(t, mined, before+1)
				require.True(t, mined[before].IsReverted)
				require.Equal(t, hash, mined[before].Hash.Hex())
				replayErr := settledSeatReplayError(t, m, mined[before].Hash)
				if tc.isRevert {
					require.ErrorIs(t, replayErr, marketplace.ErrContractReverted)
				} else {
					require.NotErrorIs(t, replayErr, marketplace.ErrContractReverted)
				}
				require.Len(t, m.node.Transactions(), before+1, "replay must send nothing")
			} else {
				require.Len(t, m.node.Transactions(), before)
			}
		})
	}
}

// A failed transaction is normally never set aside. Inject its exact signed
// bytes to exercise the defensive receipt check on the settled replay path.
func settledSeatReplayError(t *testing.T, m *bondedMarket, hash common.Hash) error {
	t.Helper()
	ctx := t.Context()
	receipt, err := m.juror.rpc.TransactionReceipt(ctx, hash)
	require.NoError(t, err)
	require.True(t, isMinedReceipt(hash, receipt))
	tx, _, err := m.juror.rpc.TransactionByHash(ctx, hash)
	require.NoError(t, err)
	require.Equal(t, hash, tx.Hash())
	raw, err := tx.MarshalBinary()
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "settled")
	require.NoError(t, os.WriteFile(path, raw, 0o600))

	replayedHash, err := m.juror.answerFromSettled(ctx, settledRecord{path: path})
	require.Equal(t, hash.Hex(), replayedHash)
	require.EqualError(t, err, "Sonic transaction "+hash.Hex()+" reverted")
	require.NoFileExists(t, path)
	return err
}

func overrideClaimSeatRPC(t *testing.T, m *bondedMarket, fault claimSeatRPCFault) {
	t.Helper()
	handler, err := m.node.Handler()
	require.NoError(t, err)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		var request struct {
			Method string          `json:"method"`
			ID     json.RawMessage `json:"id"`
		}
		if err := json.Unmarshal(raw, &request); err != nil {
			t.Error(err)
			return
		}
		if request.Method != fault.method {
			r.Body = io.NopCloser(bytes.NewReader(raw))
			handler.ServeHTTP(w, r)
			return
		}
		if fault.dropStatus {
			r.Body = io.NopCloser(bytes.NewReader(raw))
			recorded := httptest.NewRecorder()
			handler.ServeHTTP(recorded, r)
			var response struct {
				JSONRPC string                     `json:"jsonrpc"`
				ID      json.RawMessage            `json:"id"`
				Result  map[string]json.RawMessage `json:"result"`
			}
			if err := json.Unmarshal(recorded.Body.Bytes(), &response); err != nil {
				t.Error(err)
				return
			}
			delete(response.Result, "status")
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(response); err != nil {
				t.Error(err)
			}
			return
		}
		if fault.reply == nil {
			http.Error(w, "fixture unavailable", http.StatusBadGateway)
			return
		}
		response := map[string]any{"jsonrpc": "2.0", "id": request.ID}
		for key, value := range fault.reply {
			response[key] = value
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(response); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)
	rpc, err := ethclient.DialContext(t.Context(), server.URL)
	require.NoError(t, err)
	original := m.juror.rpc
	m.juror.rpc = rpc
	t.Cleanup(func() {
		m.juror.rpc = original
		rpc.Close()
	})
}
