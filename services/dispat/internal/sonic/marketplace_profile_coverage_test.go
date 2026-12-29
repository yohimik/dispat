// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !tinygo

package sonic

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/chainprofile"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

const profileCreationHeight = 2

type profileCoverageFixture struct {
	mu        sync.Mutex
	node      *sonictest.Node
	entry     chainprofile.Entry
	connect   marketplace.Connection
	responses map[string]any
	fail      string
	seen      []string
}

func profileHeader(number int64) *types.Header {
	return &types.Header{Number: big.NewInt(number), Difficulty: big.NewInt(1), UncleHash: types.EmptyUncleHash, TxHash: types.EmptyTxsHash}
}

func profileWireObject(t *testing.T, value any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	var result map[string]any
	require.NoError(t, json.Unmarshal(raw, &result))
	return result
}

func newProfileCoverageFixture(t *testing.T) *profileCoverageFixture {
	t.Helper()
	node := sonictest.New()
	fallback, err := node.Handler()
	require.NoError(t, err)
	genesis, creationHeader, finalized := profileHeader(0), profileHeader(profileCreationHeight), profileHeader(profileCreationHeight+1)
	creationHeader.TxHash = common.Hash{1}
	chain := big.NewInt(sonictest.ChainID)
	key, err := crypto.ToECDSA(common.LeftPadBytes([]byte{1}, common.HashLength))
	require.NoError(t, err)
	tx, err := types.SignNewTx(key, types.LatestSignerForChainID(chain), &types.LegacyTx{Gas: 53000, GasPrice: big.NewInt(1)})
	require.NoError(t, err)
	txWire := profileWireObject(t, tx)
	txWire["blockNumber"] = "0x2"
	body := profileWireObject(t, creationHeader)
	body["transactions"] = []any{txWire}
	body["uncles"] = []any{}
	receipt := &types.Receipt{
		TxHash: tx.Hash(), BlockHash: creationHeader.Hash(), BlockNumber: creationHeader.Number,
		Status: types.ReceiptStatusSuccessful, ContractAddress: sonictest.MarketAddress, Logs: []*types.Log{},
	}
	fixture := &profileCoverageFixture{node: node, responses: map[string]any{
		"eth_getBlockByNumber:0x0": genesis, "eth_getBlockByNumber:0x2": creationHeader,
		"eth_getBlockByNumber:finalized": finalized,
		"eth_getTransactionByHash":       txWire, "eth_getTransactionReceipt": receipt, "eth_getBlockByHash": body,
	}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var request struct {
			ID     json.RawMessage
			Method string
			Params []json.RawMessage
		}
		if err := json.Unmarshal(raw, &request); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		method := request.Method
		if method == "eth_getBlockByNumber" && len(request.Params) > 0 {
			var tag string
			if err := json.Unmarshal(request.Params[0], &tag); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			method += ":" + tag
		}
		fixture.mu.Lock()
		defer fixture.mu.Unlock()
		reply, handled := fixture.responses[method]
		if !handled && fixture.fail != method {
			r.Body = io.NopCloser(bytes.NewReader(raw))
			fallback.ServeHTTP(w, r)
			return
		}
		var expectedHash common.Hash
		switch method {
		case "eth_getTransactionByHash", "eth_getTransactionReceipt":
			expectedHash = tx.Hash()
		case "eth_getBlockByHash":
			expectedHash = creationHeader.Hash()
		}
		if expectedHash != (common.Hash{}) {
			var actual common.Hash
			if len(request.Params) == 0 || json.Unmarshal(request.Params[0], &actual) != nil || actual != expectedHash {
				http.Error(w, "unexpected profile evidence hash", http.StatusBadRequest)
				return
			}
		}
		fixture.seen = append(fixture.seen, method)
		response := map[string]any{"jsonrpc": "2.0", "id": request.ID}
		if fixture.fail == method {
			response["error"] = map[string]any{"code": -32000, "message": "profile coverage endpoint refusal"}
		} else {
			response["result"] = reply
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	}))
	t.Cleanup(server.Close)
	const rpcEnv, signerEnv = "DISPAT_PROFILE_COVERAGE_RPC", "DISPAT_PROFILE_COVERAGE_SIGNER"
	t.Setenv(rpcEnv, server.URL)
	t.Setenv(signerEnv, "")
	fixture.connect = marketplace.Connection{
		ChainID: sonictest.ChainID, Marketplace: sonictest.MarketAddress.Hex(),
		RPCEnv: rpcEnv, SignerEnv: signerEnv, GasLimit: "1 S",
	}
	legacy := chainprofile.LegacySonic()
	legacy.Timing.MinBlockInterval = time.Second
	legacy.Timing.MaxBlockInterval = 2 * time.Second
	legacy.Timing.FinalityBound = 20 * time.Second
	legacy.Timing.Windows = []chainprofile.Window{{Name: "accept", Duration: 61 * time.Second, Observation: 20 * time.Second, Action: 40 * time.Second}}
	legacy.Seed.DrawBlockBudget = 62
	legacy.Seed.DrawActionBudget = 40 * time.Second
	legacy.Seed.Reconcile = 30 * time.Second
	legacy.Seed.ProofRetention = 27*time.Hour + time.Minute
	network := marketplace.NetworkRef{Backend: "sonic", Token: chain.String()}
	fixture.entry = chainprofile.Entry{
		Network: chainprofile.Network{
			Ref: network, Genesis: genesis.Hash().Hex(), Finality: verifiedLegacyFinality, History: true,
			Code: true, Events: true, Receipts: true, GasAsset: legacy.GasAsset, Timing: legacy.Timing, Seed: legacy.Seed,
		},
		Deployment: chainprofile.Deployment{
			Ref: marketplace.DeploymentRef{Network: network, Token: fixture.connect.Marketplace}, ProtocolVersion: verifiedLegacyProtocol,
			Escrow: sonictest.EscrowAddress.Hex(), Reputation: sonictest.ReputationAddress.Hex(),
			Stake: sonictest.StakeAddress.Hex(), Jury: sonictest.JuryAddress.Hex(), Creation: tx.Hash().Hex(),
			PaymentAsset: legacy.PaymentAsset, Economics: legacy.Economics,
		},
		Profile: legacy,
	}
	return fixture
}

func (fixture *profileCoverageFixture) factory(t *testing.T) MarketplaceFactory {
	t.Helper()
	book, err := chainprofile.NewAddressBook([]chainprofile.Network{fixture.entry.Network}, []chainprofile.Deployment{fixture.entry.Deployment})
	require.NoError(t, err)
	return MarketplaceFactory{Profiles: book}
}

func TestExplicitMarketplaceFactoryRequiresVerifiedProfile(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		fixture := newProfileCoverageFixture(t)
		// Gas and payment metadata can differ from legacy display while retaining the same authenticated economics.
		fixture.entry.Network.GasAsset.Symbol = "T"
		fixture.entry.Deployment.PaymentAsset.Symbol = "T"
		fixture.connect.GasLimit = "2 T"
		client, err := fixture.factory(t).Connect(t.Context(), fixture.connect, zerolog.Nop())
		require.NoError(t, err)
		t.Cleanup(client.Close)
		require.Equal(t, fixture.entry.Deployment.Ref, client.Deployment())
		gas, err := client.ConfiguredGasLimit()
		require.NoError(t, err)
		require.Equal(t, "2000000000000000000", gas.BaseUnits())
		display, err := client.FormatAmount(gas)
		require.NoError(t, err)
		require.Equal(t, "2 T", display)
		discovery, err := client.Discovery()
		require.NoError(t, err)
		require.NotNil(t, discovery)
		fixture.mu.Lock()
		defer fixture.mu.Unlock()
		require.Subset(t, fixture.seen, []string{"eth_getBlockByNumber:0x0", "eth_getTransactionByHash", "eth_getTransactionReceipt", "eth_getBlockByHash", "eth_getBlockByNumber:finalized", "eth_getBlockByNumber:0x2"})
		require.Empty(t, fixture.node.Sent())
	})
	for _, test := range []struct {
		name, diagnostic string
		change           func(*profileCoverageFixture)
	}{
		{"address", "address", func(f *profileCoverageFixture) { f.connect.Marketplace = "invalid" }},
		{"book scope", "absent from the explicit address book", func(f *profileCoverageFixture) { f.connect.ChainID++ }},
		{"gas syntax", "amount", func(f *profileCoverageFixture) { f.connect.GasLimit = "bad S" }},
		{"protocol", "unsupported deployment or finality policy", func(f *profileCoverageFixture) { f.entry.Deployment.ProtocolVersion = "another" }},
		{"noncanonical genesis", "invalid or noncanonical genesis", func(f *profileCoverageFixture) { f.entry.Network.Genesis = strings.ToUpper(f.entry.Network.Genesis) }},
		{"genesis RPC", "profile genesis unavailable", func(f *profileCoverageFixture) { f.fail = "eth_getBlockByNumber:0x0" }},
		{"genesis mismatch", "genesis differs from the endpoint", func(f *profileCoverageFixture) {
			other := profileHeader(0)
			other.Time = 1
			f.responses["eth_getBlockByNumber:0x0"] = other
		}},
		{"deployment lookup", "Sonic contract code unavailable", func(f *profileCoverageFixture) { f.fail = "eth_getCode" }},
		{"deployment code", "deployment check", func(f *profileCoverageFixture) { f.node.SetCode(sonictest.StakeAddress, []byte{1}) }},
		{"declared peer", "names different deployment peers", func(f *profileCoverageFixture) { f.entry.Deployment.Jury = common.Address{1}.Hex() }},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newProfileCoverageFixture(t)
			fixture.mu.Lock()
			test.change(fixture)
			fixture.mu.Unlock()
			client, err := fixture.factory(t).Connect(t.Context(), fixture.connect, zerolog.Nop())
			require.ErrorContains(t, err, test.diagnostic)
			require.Nil(t, client)
			require.Empty(t, fixture.node.Sent())
		})
	}
}

func TestMarketplaceProfileRejectsInvalidCreationEvidence(t *testing.T) {
	for _, test := range []struct {
		name, diagnostic string
		change           func(*profileCoverageFixture)
	}{
		{"hash encoding", "invalid or noncanonical creation", func(f *profileCoverageFixture) { f.entry.Deployment.Creation = "invalid" }},
		{"transaction unavailable", "creation transaction unavailable", func(f *profileCoverageFixture) { f.fail = "eth_getTransactionByHash" }},
		{"pending transaction", "requires a mined direct creation", func(f *profileCoverageFixture) {
			delete(f.responses["eth_getTransactionByHash"].(map[string]any), "blockNumber")
		}},
		{"receipt unavailable", "creation receipt unavailable", func(f *profileCoverageFixture) { f.fail = "eth_getTransactionReceipt" }},
		{"receipt bystander", "receipt does not identify this deployment", func(f *profileCoverageFixture) {
			f.responses["eth_getTransactionReceipt"].(*types.Receipt).ContractAddress = common.Address{1}
		}},
		{"block unavailable", "creation block body unavailable", func(f *profileCoverageFixture) { f.fail = "eth_getBlockByHash" }},
		{"wrong transaction position", "absent at its receipt position", func(f *profileCoverageFixture) {
			f.responses["eth_getTransactionReceipt"].(*types.Receipt).TransactionIndex++
		}},
		{"finalized unavailable", "finalized head unavailable", func(f *profileCoverageFixture) { f.fail = "eth_getBlockByNumber:finalized" }},
		{"shallow receipt", "has not reached finality", func(f *profileCoverageFixture) {
			f.responses["eth_getBlockByNumber:finalized"] = profileHeader(profileCreationHeight - 1)
		}},
		{"canonical head unavailable", "creation block unavailable", func(f *profileCoverageFixture) { f.fail = "eth_getBlockByNumber:0x2" }},
		{"orphaned block", "receipt is no longer canonical", func(f *profileCoverageFixture) {
			f.responses["eth_getBlockByNumber:0x2"] = profileHeader(profileCreationHeight)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newProfileCoverageFixture(t)
			fixture.mu.Lock()
			test.change(fixture)
			fixture.mu.Unlock()
			client, err := fixture.factory(t).Connect(t.Context(), fixture.connect, zerolog.Nop())
			require.ErrorContains(t, err, test.diagnostic)
			require.Nil(t, client)
			require.Empty(t, fixture.node.Sent())
		})
	}
}

func TestMarketplaceProfileEconomicAndDisplayScopes(t *testing.T) {
	legacy := chainprofile.LegacySonic()
	client := &runtimeClient{Client: &Client{chainID: big.NewInt(sonictest.ChainID), market: sonictest.MarketAddress}, profile: legacy}
	other := legacy
	other.Economics.CommissionBPS++
	require.False(t, sameNativeEconomics(legacy.Economics, other.Economics))
	other = legacy
	other.Economics.RankBPS[1] = []uint16{1, 2}
	require.False(t, sameNativeEconomics(legacy.Economics, other.Economics))
	entry := newProfileCoverageFixture(t).entry
	entry.Profile = other
	require.ErrorContains(t, client.verifyMarketplaceProfile(t.Context(), entry), "does not match the legacy native economic terms")
	client.profile.PaymentAsset.ID = "test-payment"
	payment := client.PaymentAsset()
	require.NotEqual(t, client.GasAsset(), payment)
	tagged, err := client.ParseAmount(payment, "2 S")
	require.NoError(t, err)
	require.Equal(t, payment, tagged.Asset())
	bad := payment
	bad.Network.Token = "other"
	_, err = client.ParseAmount(bad, "2 S")
	require.ErrorContains(t, err, "outside the selected deployment")
	tagged, err = marketplace.NewAmount(bad, "2")
	require.NoError(t, err)
	_, err = client.FormatAmount(tagged)
	require.ErrorContains(t, err, "outside the selected deployment")
	_, err = client.Discovery()
	require.ErrorContains(t, err, "requires an explicit verified marketplace profile")
	cause := errors.New("detail")
	classified := classifyRuntimeError(errors.Join(ErrUnknownJob, cause))
	require.ErrorIs(t, classified, ErrUnknownJob)
	require.ErrorIs(t, classified, marketplace.ErrUnknownJob)
	require.ErrorIs(t, classified, cause)
}
