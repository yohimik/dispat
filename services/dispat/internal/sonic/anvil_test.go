//go:build !tinygo && !windows

package sonic

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"math/big"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/accounts/abi/bind/v2"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/stretchr/testify/require"
)

// Use only an ephemeral local EVM. No RPC from the environment, existing wallet
// or persistent blockchain is eligible for this integration test.
func localChain(t *testing.T, ctx context.Context) *ethclient.Client {
	t.Helper()
	anvil := os.Getenv("DISPAT_TEST_ANVIL")
	if anvil == "" {
		t.Skip("set DISPAT_TEST_ANVIL to the Anvil executable after building contracts/sonic")
	}
	node := exec.CommandContext(ctx, anvil, "--host", "127.0.0.1", "--port", "0", "--accounts", "0", "--chain-id", "31337")
	stdout, err := node.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, node.Start())
	t.Cleanup(func() { _ = node.Process.Kill(); _ = node.Wait() })
	lines := bufio.NewReader(stdout)
	const prefix = "Listening on 127.0.0.1:"
	for {
		line, err := lines.ReadString('\n')
		require.NoError(t, err)
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		go func() { _, _ = io.Copy(io.Discard, lines) }()
		endpoint := "http://127.0.0.1:" + strings.TrimSpace(line[len(prefix):])
		t.Setenv("SONIC_LOCAL_RPC", endpoint)
		rpc, err := ethclient.DialContext(ctx, endpoint)
		require.NoError(t, err)
		t.Cleanup(rpc.Close)
		return rpc
	}
}

func TestLocalEVMEscrowAndRankedSettlement(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	rpc := localChain(t, ctx)
	artifact, err := os.ReadFile("../../../../contracts/sonic/out/DispatMarketplace.sol/DispatMarketplace.json")
	require.NoError(t, err)
	var build struct {
		Bytecode struct{ Object hexutil.Bytes }
	}
	require.NoError(t, json.Unmarshal(artifact, &build))
	require.NotEmpty(t, build.Bytecode.Object)
	const chainID = 31337
	one := big.NewInt(1_000_000_000_000_000_000)
	conf := Config{ChainID: chainID, RPCEnv: "SONIC_LOCAL_RPC", MaximumGasWei: one, JournalDir: t.TempDir()}
	require.NoError(t, os.Chmod(conf.JournalDir, 0700))
	var clients []*Client
	var wallets []common.Address
	treasury := common.HexToAddress("0x5500")
	for index, env := range []string{"LOCAL_FIRST_NODE", "LOCAL_MINER_A", "LOCAL_MINER_B"} {
		key, err := crypto.GenerateKey()
		require.NoError(t, err)
		wallet := crypto.PubkeyToAddress(key.PublicKey)
		wallets = append(wallets, wallet)
		conf.SignerEnv = env
		t.Setenv(env, hexutil.Encode(crypto.FromECDSA(key)))
		var response any
		require.NoError(t, rpc.Client().CallContext(ctx, &response, "anvil_setBalance", wallet, "0x56bc75e2d63100000"))
		if index == 0 {
			opts := bind.NewKeyedTransactor(key, big.NewInt(chainID))
			opts.Context = ctx
			address, tx, err := bind.DeployContract(opts, build.Bytecode.Object, rpc, common.LeftPadBytes(treasury.Bytes(), 32))
			require.NoError(t, err)
			receipt, err := bind.WaitMined(ctx, rpc, tx.Hash())
			require.NoError(t, err)
			require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
			conf.Marketplace = address.Hex()
		}
		c, err := NewClient(ctx, conf)
		require.NoError(t, err)
		t.Cleanup(c.Close)
		clients = append(clients, c)
	}
	first, miners := clients[0], clients[1:]
	spec := JobSpec{Run: [32]byte{1}, Task: [32]byte{2}, Recipe: [32]byte{3}, Policy: [32]byte{4}, Attempt: 1, Timeout: 300, ExpiresAt: uint64(time.Now().Unix()) + 3600, Matches: 2, MaximumMiners: 3, Reward: one}
	raw, _, err := first.OpenJob(ctx, spec)
	require.NoError(t, err)
	jobs, err := first.Jobs(ctx)
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	require.Equal(t, raw, jobs[0].ID)
	id := common.HexToHash(raw)
	funded, err := first.IsFunded(ctx, id)
	require.NoError(t, err)
	require.True(t, funded)
	var results []Result
	digest := [32]byte{42}
	for i, miner := range miners {
		_, err = miner.Claim(ctx, id)
		require.NoError(t, err)
		_, err = first.Confirm(ctx, id, wallets[i+1].Hex())
		require.NoError(t, err)
		a, err := miner.Assignment(ctx, id, wallets[i+1].Hex())
		require.NoError(t, err)
		require.Equal(t, uint8(2), a.Phase)
		results = append(results, Result{JobID: id, Digest: digest, Salt: [32]byte{byte(i + 1)}})
		_, err = miner.CommitResult(ctx, results[i])
		require.NoError(t, err)
	}
	_, err = first.Seal(ctx, id)
	require.NoError(t, err)
	for i := len(miners) - 1; i >= 0; i-- {
		_, err = miners[i].Reveal(ctx, results[i])
		require.NoError(t, err)
	}
	_, err = first.Accept(ctx, id, digest)
	require.NoError(t, err)
	for index, recipient := range []common.Address{wallets[1], wallets[2], treasury} {
		account, err := first.Account(ctx, recipient.Hex())
		require.NoError(t, err)
		want := []string{"357500000000000000", "292500000000000000", "350000000000000000"}
		require.Equal(t, want[index], account.CreditWei.String())
	}
	_, err = miners[0].Withdraw(ctx, "")
	require.NoError(t, err)
	account, err := miners[0].Account(ctx, "")
	require.NoError(t, err)
	require.Zero(t, account.CreditWei.Sign())
	require.Equal(t, uint8(1), account.MinerScore)
	require.Equal(t, uint64(1), account.CompletedTasks)
}
