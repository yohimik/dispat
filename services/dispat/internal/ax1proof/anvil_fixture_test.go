//go:build !tinygo && !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package ax1proof

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi/bind/v2"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/chainprofile"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

type fixtureConfig struct {
	label     string
	id        uint64
	startTime uint64
	blockTime time.Duration
	asset     chainprofile.Asset
}

type fixtureNode struct {
	t             *testing.T
	ctx           context.Context
	config        fixtureConfig
	rpc           *ethclient.Client
	rpcEnv        string
	market        common.Address
	treasury      common.Address
	network       chainprofile.Network
	deployment    chainprofile.Deployment
	signerCounter int
}

func startNode(t *testing.T, ctx context.Context, cfg fixtureConfig) *fixtureNode {
	t.Helper()
	anvil := os.Getenv("AX1_PROOF_ANVIL")
	require.NotEmpty(t, anvil)
	cmd := exec.CommandContext(ctx, anvil, "--host", "127.0.0.1", "--port", "0", "--accounts", "0",
		"--chain-id", strconv.FormatUint(cfg.id, 10), "--timestamp", strconv.FormatUint(cfg.startTime, 10),
		"--block-time", strconv.FormatInt(int64(cfg.blockTime/time.Second), 10))
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	cmd.Stderr = os.Stderr
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	lines := bufio.NewReader(stdout)
	const prefix = "Listening on 127.0.0.1:"
	var endpoint string
	for endpoint == "" {
		line, err := lines.ReadString('\n')
		require.NoError(t, err)
		if strings.HasPrefix(line, prefix) {
			endpoint = "http://127.0.0.1:" + strings.TrimSpace(line[len(prefix):])
		}
	}
	go func() { _, _ = io.Copy(io.Discard, lines) }()
	rpc, err := ethclient.DialContext(ctx, endpoint)
	require.NoError(t, err)
	t.Cleanup(rpc.Close)
	node := &fixtureNode{t: t, ctx: ctx, config: cfg, rpc: rpc, rpcEnv: "AX1_RPC_" + strings.ToUpper(cfg.label)}
	t.Setenv(node.rpcEnv, endpoint)

	chain, err := rpc.ChainID(ctx)
	require.NoError(t, err)
	require.Equal(t, cfg.id, chain.Uint64())
	genesis, err := rpc.HeaderByNumber(ctx, big.NewInt(0))
	require.NoError(t, err)
	require.Equal(t, cfg.startTime, genesis.Time)
	node.makeDeployment(genesis.Hash())

	// The receipt and its predecessor are produced by the configured interval miner.
	receipt, err := rpc.TransactionReceipt(ctx, common.HexToHash(node.deployment.Creation))
	require.NoError(t, err)
	head, err := rpc.HeaderByNumber(ctx, receipt.BlockNumber)
	require.NoError(t, err)
	parent, err := rpc.HeaderByHash(ctx, head.ParentHash)
	require.NoError(t, err)
	require.Equal(t, uint64(cfg.blockTime/time.Second), head.Time-parent.Time)
	t.Logf("%s identity chain=%d genesis=%s block_interval_seconds=%d creation=%s at_block=%d",
		cfg.label, chain.Uint64(), genesis.Hash(), head.Time-parent.Time, node.deployment.Creation, receipt.BlockNumber)
	return node
}

func (n *fixtureNode) makeDeployment(genesis common.Hash) {
	n.t.Helper()
	_, key, address := n.signer()
	opts := bind.NewKeyedTransactor(key, new(big.Int).SetUint64(n.config.id))
	opts.Context = n.ctx
	require.Equal(n.t, address, opts.From)
	settlement, _ := n.deploy(opts, "DispatBondedSettlement", common.Address{}, nil)
	jury, _ := n.deploy(opts, "DispatJury", common.Address{}, nil)
	n.treasury = common.HexToAddress("0x5500")
	args := append(common.LeftPadBytes(n.treasury.Bytes(), 32), common.LeftPadBytes(jury.Bytes(), 32)...)
	market, creation := n.deploy(opts, "DispatMarketplace", settlement, args)
	n.market = market

	profile := chainprofile.LegacySonic()
	profile.GasAsset, profile.PaymentAsset = n.config.asset, n.config.asset
	profile.Timing.MinBlockInterval, profile.Timing.MaxBlockInterval = n.config.blockTime, n.config.blockTime
	profile.Timing.FinalityBound = 20 * time.Second
	profile.Timing.Windows = []chainprofile.Window{{
		Name: "accept", Duration: 60 * time.Second, Observation: 20 * time.Second,
		Action: 30 * time.Second, SafetyMargin: 5 * time.Second,
	}}
	profile.Seed.DrawBlockBudget = 65
	profile.Seed.DrawActionBudget = 25 * time.Second
	profile.Seed.Reconcile = 30 * time.Second
	profile.Seed.ProofRetention = 27*time.Hour + time.Minute
	n.network = chainprofile.Network{
		Ref:     marketplace.NetworkRef{Backend: chainprofile.Sonic, Token: strconv.FormatUint(n.config.id, 10)},
		Genesis: genesis.Hex(), Finality: "finalized", History: true, Code: true, Events: true, Receipts: true,
		GasAsset: profile.GasAsset, Timing: profile.Timing, Seed: profile.Seed,
	}
	view := bindings.NewMarketplace()
	n.deployment = chainprofile.Deployment{
		Ref: marketplace.DeploymentRef{Network: n.network.Ref, Token: market.Hex()}, ProtocolVersion: "legacy-native",
		Escrow: n.marketPeer(view.PackEscrow(), view.UnpackEscrow), Reputation: n.marketPeer(view.PackReputation(), view.UnpackReputation),
		Stake: n.marketPeer(view.PackStake(), view.UnpackStake), Jury: n.marketPeer(view.PackJury(), view.UnpackJury),
		Creation: creation.Hex(), PaymentAsset: profile.PaymentAsset, Economics: profile.Economics,
	}
	require.Equal(n.t, jury.Hex(), n.deployment.Jury)
	// Let the creation receipt move behind the test node's finalized head before connecting the profile.
	n.call("anvil_mine", "0x80", hexutil.EncodeUint64(uint64(n.config.blockTime/time.Second)))
}

func (n *fixtureNode) marketPeer(input []byte, unpack func([]byte) (common.Address, error)) string {
	n.t.Helper()
	output, err := n.rpc.CallContract(n.ctx, ethereum.CallMsg{To: &n.market, Data: input}, nil)
	require.NoError(n.t, err)
	address, err := unpack(output)
	require.NoError(n.t, err)
	require.NotEqual(n.t, common.Address{}, address)
	return address.Hex()
}

var libraryPlaceholder = regexp.MustCompile(`__\$[0-9a-f]{34}\$__`)

func (n *fixtureNode) deploy(opts *bind.TransactOpts, name string, library common.Address, args []byte) (common.Address, common.Hash) {
	n.t.Helper()
	artifact := filepath.Join(os.Getenv("AX1_PROOF_ARTIFACTS"), name+".sol", name+".json")
	raw, err := os.ReadFile(artifact)
	require.NoError(n.t, err)
	var contract struct{ Bytecode struct{ Object string } }
	require.NoError(n.t, json.Unmarshal(raw, &contract))
	links := libraryPlaceholder.FindAllString(contract.Bytecode.Object, -1)
	if library != (common.Address{}) {
		require.NotEmpty(n.t, links)
		for _, other := range links[1:] {
			require.Equal(n.t, links[0], other, "fixture only links the legacy Settlement library")
		}
	} else {
		require.Empty(n.t, links)
	}
	output := libraryPlaceholder.ReplaceAllString(contract.Bytecode.Object, hexutil.Encode(library[:])[2:])
	code, err := hexutil.Decode(output)
	require.NoError(n.t, err)
	addr, tx, err := bind.DeployContract(opts, code, n.rpc, args)
	require.NoError(n.t, err)
	receipt, err := bind.WaitMined(n.ctx, n.rpc, tx.Hash())
	require.NoError(n.t, err)
	require.Equal(n.t, types.ReceiptStatusSuccessful, receipt.Status)
	require.Equal(n.t, addr, receipt.ContractAddress)
	return addr, tx.Hash()
}

func (n *fixtureNode) call(method string, args ...any) {
	n.t.Helper()
	var response any
	require.NoError(n.t, n.rpc.Client().CallContext(n.ctx, &response, method, args...))
}

func (n *fixtureNode) signer() (string, *ecdsa.PrivateKey, common.Address) {
	n.t.Helper()
	n.signerCounter++
	env := fmt.Sprintf("AX1_SIGNER_%s_%d", strings.ToUpper(n.config.label), n.signerCounter)
	key, err := crypto.GenerateKey()
	require.NoError(n.t, err)
	addr := crypto.PubkeyToAddress(key.PublicKey)
	n.call("anvil_setBalance", addr, "0x3635c9adc5dea00000")
	n.t.Setenv(env, hexutil.Encode(crypto.FromECDSA(key)))
	return env, key, addr
}

func (n *fixtureNode) now() uint64 {
	n.t.Helper()
	block, err := n.rpc.HeaderByNumber(n.ctx, nil)
	require.NoError(n.t, err)
	return block.Time
}
