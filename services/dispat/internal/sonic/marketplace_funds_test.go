//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package sonic

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/chainprofile"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

const (
	fundsFixturePrior = iota
	fundsFixtureCurrent
	fundsFixtureValueCount    = 7
	fundsFixtureBlockStride   = 20
	fundsFixtureWordBytes     = 32
	fundsFixtureSelectorBytes = 4
)

type fundsCall struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type fundsFixture struct {
	calls      []fundsCall
	headers    [2]*types.Header
	want       [2][]fundsCall
	readCount  int
	failRead   int
	badRead    int
	badResult  json.RawMessage
	reorg      bool
	failHeader bool
	zero       bool
	request    marketplace.FundsRequest
}

func newFundsFixture(t *testing.T) (*fundsFixture, *runtimeClient) {
	t.Helper()
	profile := chainprofile.LegacySonic()
	deployment := marketplace.DeploymentRef{
		Network: marketplace.NetworkRef{Backend: "sonic", Token: "146"},
		Token:   common.HexToAddress("0xa100").Hex(),
	}
	asset := marketplace.AssetRef{Network: deployment.Network, Token: profile.PaymentAsset.ID}
	wallet, stake, escrow := common.HexToAddress("0xabcd"), common.HexToAddress("0xa200"), common.HexToAddress("0xa300")
	fixture := &fundsFixture{
		request: marketplace.FundsRequest{Account: marketplace.AssetAccount{
			Account: marketplace.AccountRef{Deployment: deployment, Token: wallet.Hex()}, Asset: asset,
		}},
		headers: [2]*types.Header{
			{Number: big.NewInt(41), Difficulty: big.NewInt(0), Extra: []byte("prior")},
			{Number: big.NewInt(42), Difficulty: big.NewInt(0), Extra: []byte("current")},
		},
	}
	for index, header := range fixture.headers {
		block := rpc.BlockNumberOrHashWithHash(header.Hash(), true)
		expected := []fundsCall{newFundsCall(t, "eth_getBalance", wallet, block)}
		for _, getter := range []struct {
			address   common.Address
			signature string
		}{
			{stake, "free(address)"},
			{stake, "locked(address)"},
			{stake, "jurorBond(address)"},
			{stake, "releasingBond(address)"},
			{escrow, "credits(address)"},
			{stake, "credits(address)"},
		} {
			const selectorBytes = fundsFixtureSelectorBytes
			input := append(crypto.Keccak256([]byte(getter.signature))[:selectorBytes:selectorBytes],
				common.LeftPadBytes(wallet.Bytes(), fundsFixtureWordBytes)...)
			args := map[string]any{"to": getter.address, "input": hexutil.Bytes(input)}
			expected = append(expected, newFundsCall(t, "eth_call", args, block))
		}
		fixture.want[index] = expected
	}
	raw, err := rpc.DialOptions(t.Context(), "http://127.0.0.1", rpc.WithHTTPClient(&http.Client{Transport: fixture}))
	require.NoError(t, err)
	t.Cleanup(raw.Close)
	client := &runtimeClient{
		Client: &Client{
			rpc: ethclient.NewClient(raw), chainID: big.NewInt(146),
			market: common.HexToAddress(deployment.Token), stake: stake, escrow: escrow,
			vault: bindings.NewStake(), rewards: bindings.NewEscrow(),
		},
		profile: profile,
	}
	client.discovery = newMarketplaceDiscovery(client.Client, deployment, asset)
	return fixture, client
}

func newFundsCall(t *testing.T, method string, params ...any) fundsCall {
	t.Helper()
	input, err := json.Marshal(params)
	require.NoError(t, err)
	return fundsCall{Method: method, Params: input}
}

func (fixture *fundsFixture) RoundTrip(request *http.Request) (*http.Response, error) {
	defer request.Body.Close()
	var message struct {
		fundsCall
		ID json.RawMessage `json:"id"`
	}
	if err := json.NewDecoder(request.Body).Decode(&message); err != nil {
		return nil, err
	}
	fixture.calls = append(fixture.calls, message.fundsCall)
	result, problem := fixture.answer(message.fundsCall)
	reply := map[string]any{"jsonrpc": "2.0", "id": message.ID}
	if problem == "" {
		reply["result"] = result
	} else {
		reply["error"] = map[string]any{"code": -32000, "message": problem}
	}
	encoded, err := json.Marshal(reply)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(bytes.NewReader(encoded)), Request: request}, nil
}

func (fixture *fundsFixture) answer(call fundsCall) (any, string) {
	if call.Method == "eth_getBlockByNumber" {
		if fixture.readCount > 0 && fixture.failHeader {
			return nil, "final header failure"
		}
		for index, header := range fixture.headers {
			exact := fmt.Sprintf(`[%q,false]`, hexutil.EncodeBig(header.Number))
			latest := index == fundsFixtureCurrent && string(call.Params) == `["latest",false]`
			if string(call.Params) == exact || latest {
				if fixture.reorg && fixture.readCount == fundsFixtureValueCount {
					replacement := types.CopyHeader(header)
					replacement.Extra = []byte("reorganized")
					return replacement, ""
				}
				return header, ""
			}
		}
	}
	for block, calls := range fixture.want {
		for position, expected := range calls {
			if expected.Method != call.Method || !bytes.Equal(expected.Params, call.Params) {
				continue
			}
			fixture.readCount++
			if fixture.readCount == fixture.failRead {
				return nil, "funds RPC failure"
			}
			if fixture.readCount == fixture.badRead {
				return fixture.badResult, ""
			}
			value := int64(block*fundsFixtureBlockStride + position + 1)
			if fixture.zero {
				value = 0
			}
			if position == 0 {
				return (*hexutil.Big)(big.NewInt(value)), ""
			}
			return hexutil.Bytes(big.NewInt(value).FillBytes(make([]byte, fundsFixtureWordBytes))), ""
		}
	}
	return nil, fmt.Sprintf("unexpected funds call %s %s", call.Method, call.Params)
}

func (fixture *fundsFixture) anchor(index int) marketplace.AnchorRef {
	header := fixture.headers[index]
	return marketplace.AnchorRef{Deployment: fixture.request.Account.Account.Deployment,
		Token: header.Number.String() + "/" + header.Hash().Hex()}
}

func (fixture *fundsFixture) assertTrace(t *testing.T, block int, first string, limit int, recheck bool) {
	t.Helper()
	expected := []fundsCall{newFundsCall(t, "eth_getBlockByNumber", first, false)}
	expected = append(expected, fixture.want[block][:limit]...)
	if recheck {
		expected = append(expected, newFundsCall(t, "eth_getBlockByNumber", hexutil.EncodeBig(fixture.headers[block].Number), false))
	}
	require.Equal(t, expected, fixture.calls)
}

func TestMarketplaceFundsReadBindsEachValueToOneCanonicalHash(t *testing.T) {
	for _, test := range []struct {
		name     string
		explicit bool
		zero     bool
		block    int
		first    string
		values   [fundsFixtureValueCount]string
	}{
		{name: "latest", block: fundsFixtureCurrent, first: "latest", values: [fundsFixtureValueCount]string{"21", "22", "23", "24", "25", "26", "27"}},
		{name: "historical", explicit: true, block: fundsFixturePrior, first: "0x29", values: [fundsFixtureValueCount]string{"1", "2", "3", "4", "5", "6", "7"}},
		{name: "zero", zero: true, block: fundsFixtureCurrent, first: "latest", values: [fundsFixtureValueCount]string{"0", "0", "0", "0", "0", "0", "0"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture, client := newFundsFixture(t)
			fixture.zero = test.zero
			if test.explicit {
				fixture.request.Anchor = fixture.anchor(test.block)
			}
			result, err := client.ReadFunds(t.Context(), fixture.request)
			require.NoError(t, err)
			require.Equal(t, fixture.anchor(test.block), result.Anchor)
			actual := [...]marketplace.Amount{result.WalletBalance, result.FreeStake, result.LockedStake,
				result.JurorBond, result.ReleasingBond, result.EscrowCredit, result.StakeCredit}
			for index, value := range test.values {
				expected, err := marketplace.NewAmount(fixture.request.Account.Asset, value)
				require.NoError(t, err)
				require.Equal(t, expected, actual[index], "amount index %d", index)
			}
			fixture.assertTrace(t, test.block, test.first, fundsFixtureValueCount, true)
		})
	}
}

func TestMarketplaceFundsReadRefusesInvalidScopeBeforeAnyFundsCall(t *testing.T) {
	for _, test := range []struct {
		name       string
		fail       string
		wantHeader bool
		configure  func(*fundsFixture, *runtimeClient)
	}{
		{"unverified", fundsProfileError, false, func(_ *fundsFixture, client *runtimeClient) {
			client.discovery = nil
		}},
		{"deployment", fundsScopeError, false, func(fixture *fundsFixture, _ *runtimeClient) {
			fixture.request.Account.Account.Deployment.Token = "other"
		}},
		{"network", fundsScopeError, false, func(fixture *fundsFixture, _ *runtimeClient) {
			fixture.request.Account.Asset.Network.Token = "other"
		}},
		{"asset", fundsScopeError, false, func(fixture *fundsFixture, _ *runtimeClient) {
			fixture.request.Account.Asset.Token = "token"
		}},
		{"wallet", unknownAddressError, false, func(fixture *fundsFixture, _ *runtimeClient) {
			fixture.request.Account.Account.Token = common.Address{}.Hex()
		}},
		{"noncanonical wallet", fundsWalletError, false, func(fixture *fundsFixture, _ *runtimeClient) {
			account := &fixture.request.Account.Account
			account.Token = strings.TrimPrefix(account.Token, "0x")
		}},
		{"anchor deployment", discoveryScopeError, false, func(fixture *fundsFixture, _ *runtimeClient) {
			fixture.request.Anchor = fixture.anchor(fundsFixturePrior)
			fixture.request.Anchor.Deployment.Token = "other"
		}},
		{"anchor syntax", discoveryAnchorError, false, func(fixture *fundsFixture, _ *runtimeClient) {
			fixture.request.Anchor = fixture.anchor(fundsFixturePrior)
			fixture.request.Anchor.Token = "bad-token"
		}},
		{"anchor is not canonical", discoveryAnchorError, true, func(fixture *fundsFixture, _ *runtimeClient) {
			fixture.request.Anchor = fixture.anchor(fundsFixturePrior)
			fixture.request.Anchor.Token = "41/" + fixture.headers[fundsFixtureCurrent].Hash().Hex()
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture, client := newFundsFixture(t)
			test.configure(fixture, client)
			result, err := client.ReadFunds(t.Context(), fixture.request)
			require.ErrorContains(t, err, test.fail)
			require.Equal(t, marketplace.FundsSnapshot{}, result)
			if test.wantHeader {
				fixture.assertTrace(t, fundsFixturePrior, "0x29", 0, false)
			} else {
				require.Empty(t, fixture.calls)
			}
		})
	}
}

func TestMarketplaceFundsReadDiscardsTheSnapshotOnAnyRPCFailure(t *testing.T) {
	labels := []string{"wallet", "free", "locked", "bond", "releasing", "escrow-credit", "stake-credit"}
	for index, name := range labels {
		t.Run(name, func(t *testing.T) {
			fixture, client := newFundsFixture(t)
			fixture.failRead = index + 1
			result, err := client.ReadFunds(t.Context(), fixture.request)
			require.ErrorContains(t, err, "funds RPC failure")
			require.Equal(t, marketplace.FundsSnapshot{}, result)
			fixture.assertTrace(t, fundsFixtureCurrent, "latest", fixture.failRead, false)
		})
	}

	t.Run("header replaced after last read", func(t *testing.T) {
		fixture, client := newFundsFixture(t)
		fixture.reorg = true
		result, err := client.ReadFunds(t.Context(), fixture.request)
		require.ErrorContains(t, err, discoveryAnchorError)
		require.Equal(t, marketplace.FundsSnapshot{}, result)
		fixture.assertTrace(t, fundsFixtureCurrent, "latest", fundsFixtureValueCount, true)
	})
	t.Run("final header unavailable", func(t *testing.T) {
		fixture, client := newFundsFixture(t)
		fixture.failHeader = true
		result, err := client.ReadFunds(t.Context(), fixture.request)
		require.ErrorContains(t, err, "final header failure")
		require.Equal(t, marketplace.FundsSnapshot{}, result)
		fixture.assertTrace(t, fundsFixtureCurrent, "latest", fundsFixtureValueCount, true)
	})
}

func TestMarketplaceFundsReadRejectsMalformedCanonicalValues(t *testing.T) {
	const walletRead, firstVaultRead = 1, 2
	for _, test := range []struct {
		name   string
		at     int
		result string
	}{
		{"wallet-null", walletRead, "null"},
		{"wallet-noncanonical", walletRead, `"0x01"`},
		{"wallet-overflow", walletRead, `"0x` + strings.Repeat("ff", 33) + `"`},
		{"contract-predeployment-empty", firstVaultRead, `"0x"`},
		{"contract-truncated", firstVaultRead, `"0x` + strings.Repeat("ff", 31) + `"`},
		{"contract-trailing-byte", firstVaultRead, `"0x` + strings.Repeat("ff", 33) + `"`},
		{"contract-invalid-hex", firstVaultRead, `"0xz0"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture, client := newFundsFixture(t)
			fixture.badRead, fixture.badResult = test.at, json.RawMessage(test.result)
			result, err := client.ReadFunds(t.Context(), fixture.request)
			require.Error(t, err)
			require.Equal(t, marketplace.FundsSnapshot{}, result)
			fixture.assertTrace(t, fundsFixtureCurrent, "latest", test.at, false)
		})
	}
}
