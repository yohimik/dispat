// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	fakeSonicChainHex = "0x3909"
	fakeSonicChainID  = 14601
	// tinyGoSonicRefusal is how a TinyGo build answers every marketplace
	// command and every miner command but serving: it has no Sonic client.
	tinyGoSonicRefusal = "Sonic marketplace commands require a standard Go build of dispat"
)

// requireRefusedByTinyGo runs a marketplace or miner command on a TinyGo
// build and requires its refusal, before it reads a chain or spends anything.
func requireRefusedByTinyGo(t *testing.T, r *harness.Repo, args ...string) {
	t.Helper()
	refused := r.Command(args...)
	require.Equal(t, 1, refused.Code, args)
	require.Contains(t, refused.Stdout+refused.Stderr, tinyGoSonicRefusal, args)
}

// newFakeSonicNode answers the chain ID and the marketplace's two contract
// lookups, and refuses every other call, so a command gets exactly as far as
// its first read of a job, an account or a transaction.
func newFakeSonicNode(t *testing.T) *httptest.Server {
	t.Helper()
	var mutex sync.Mutex
	contracts := map[string]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		var call struct {
			ID     json.RawMessage   `json:"id"`
			Method string            `json:"method"`
			Params []json.RawMessage `json:"params"`
		}
		if err := json.NewDecoder(request.Body).Decode(&call); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		reply := map[string]any{"jsonrpc": "2.0", "id": call.ID}
		switch call.Method {
		case "eth_chainId":
			reply["result"] = fakeSonicChainHex
		case "eth_call":
			mutex.Lock()
			data := string(call.Params[0])
			address, known := contracts[data]
			if !known && len(contracts) < 2 {
				address = fmt.Sprintf("0x%064x", 0xaa+len(contracts))
				contracts[data] = address
				known = true
			}
			mutex.Unlock()
			if known {
				reply["result"] = address
				break
			}
			reply["error"] = map[string]any{"code": -32000, "message": "execution reverted"}
		default:
			reply["error"] = map[string]any{"code": -32601, "message": "method not found"}
		}
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(reply))
	}))
	t.Cleanup(server.Close)
	return server
}

func TestMarketplaceCommandsRefuseBeforeSpending(t *testing.T) {
	r := harness.New(t)
	const sonic = `"sonic":{"chainId":%d,"rpcEnv":"SONIC_RPC","signerEnv":"PROJECT_SIGNER","marketplace":"0x1111111111111111111111111111111111111111"}`
	project := fmt.Sprintf(`{"execution":{"decentralized":{`+sonic+`,"rewards":{"perTask":"10 S","maximumPerRun":"200 S","maximumGasPerRun":"4 S"}}},
 "miner":{"name":"alpha","payoutWallet":"0x2222222222222222222222222222222222222222",`+sonic+`}}`, fakeSonicChainID, fakeSonicChainID)
	output := func(result harness.RunResult) string { return result.Stdout + result.Stderr }
	r.WriteConfig("{}")
	if harness.IsTinyGo() {
		r.WriteConfig(project)
		for _, args := range [][]string{{"marketplace", "jobs"}, {"miner", "jobs"}, {"marketplace", "fund", "0x01", "1 S"}} {
			requireRefusedByTinyGo(t, r, args...)
		}
		return
	}
	for _, args := range [][]string{{"marketplace", "jobs"}, {"miner", "jobs"}} {
		refused := r.Command(args...)
		require.Equal(t, 1, refused.Code, args)
		require.Contains(t, output(refused), "configure the Sonic marketplace, chain ID and RPC environment variable", args)
	}
	for _, args := range [][]string{{"miner", "balance"}, {"marketplace", "fund", "job"}, {"marketplace", "withdraw", "a", "b"}, {"miner", "estimate"}} {
		refused := r.Command(args...)
		require.Equal(t, 1, refused.Code, args)
		require.Contains(t, output(refused), "invalid Sonic command or arguments", args)
	}
	r.WriteConfig(project)
	unset := r.Command("marketplace", "jobs")
	require.Equal(t, 1, unset.Code)
	require.Contains(t, output(unset), "Sonic RPC requires a configured HTTPS endpoint or loopback HTTP endpoint")
	node := newFakeSonicNode(t)
	r.WriteConfig(strings.ReplaceAll(project, fmt.Sprint(fakeSonicChainID), "146"))
	wrongChain := r.CommandEnv([]string{"SONIC_RPC=" + node.URL}, "marketplace", "jobs")
	require.Equal(t, 1, wrongChain.Code)
	require.Contains(t, output(wrongChain), "configured chain ID differs from the network")
	r.WriteConfig(project)
	env := []string{"SONIC_RPC=" + node.URL}
	overBudget := r.CommandEnv(env, "marketplace", "fund", "0x01", "500 S")
	require.Equal(t, 1, overBudget.Code)
	require.Contains(t, output(overBudget), "marketplace fund requires a positive amount within the configured maximumPerRun budget")
	for _, args := range [][]string{
		{"marketplace", "fund", "0x01", "1 S"}, {"marketplace", "refund", "0x01"}, {"marketplace", "jobs"},
		{"marketplace", "jobs", "0x01"}, {"marketplace", "balance", "0x2222222222222222222222222222222222222222"},
		{"miner", "status", "0x01"}, {"miner", "earnings"}, {"miner", "reputation"}, {"miner", "withdraw"},
	} {
		failed := r.CommandEnv(env, args...)
		require.Equal(t, 1, failed.Code, args)
		require.Contains(t, output(failed), "marketplace command failed", args)
		require.NotContains(t, output(failed), "transaction=", args)
		require.NotContains(t, output(failed), "configured chain ID differs", args)
	}
}
