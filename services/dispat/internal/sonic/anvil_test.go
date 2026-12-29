//go:build !tinygo && !windows

package sonic_test

import (
	"bufio"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"path/filepath"

	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/mining"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"

	"bytes"
	"context"
	"encoding/json"
	"io"
	"math/big"
	"os"
	"os/exec"
	"regexp"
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
	const chainID = 31337
	one := big.NewInt(1_000_000_000_000_000_000)
	conf := sonic.Config{ChainID: chainID, RPCEnv: "SONIC_LOCAL_RPC", MaximumGasWei: one, JournalDir: t.TempDir()}
	require.NoError(t, os.Chmod(conf.JournalDir, 0700))
	var clients []*sonic.Client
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
			conf.Marketplace = deployMarketplace(t, ctx, opts, rpc, treasury).Hex()
		}
		c, err := sonic.NewClient(ctx, conf)
		require.NoError(t, err)
		t.Cleanup(c.Close)
		clients = append(clients, c)
	}
	first, miners := clients[0], clients[1:]
	spec := sonic.JobSpec{Run: [32]byte{1}, Task: [32]byte{2}, Recipe: [32]byte{3}, Policy: [32]byte{4}, Attempt: 1, Timeout: 300, ExpiresAt: uint64(time.Now().Unix()) + 3600, Matches: 2, MaximumMiners: 3, Reward: one}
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
	var results []sonic.Result
	digest := [32]byte{42}
	for i, miner := range miners {
		_, err = miner.Claim(ctx, id)
		require.NoError(t, err)
		_, err = first.Confirm(ctx, id, wallets[i+1].Hex())
		require.NoError(t, err)
		a, err := miner.Assignment(ctx, id, wallets[i+1].Hex())
		require.NoError(t, err)
		require.Equal(t, uint8(2), a.Phase)
		results = append(results, sonic.Result{JobID: id, Digest: digest, Salt: [32]byte{byte(i + 1)}})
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
	t.Run("ExcusedFailureAndSponsorExit", func(t *testing.T) { excusedFailureAndSponsorExit(t, ctx, first, miners[0], wallets[1].Hex()) })
	if os.Getenv("DISPAT_TEST_MINER_DOCKER") == "1" {
		t.Run("GitDockerQuorum", func(t *testing.T) { paidGitQuorum(t, conf, clients, treasury) })
	}
}

// This stage uses the reputations earned in the first round and distinct
// Git signing identities. The only Docker input is a fixed test image.
func paidGitQuorum(t *testing.T, conf sonic.Config, clients []*sonic.Client, treasury common.Address) {
	const image = "alpine@sha256:49340b346798875b5592e5d420241f2f9cfba5f47e62ebb1446a1b34734e898f"
	const project = "git@project.invalid:team/source.git"
	const artifacts = "git@project.invalid:team/artifacts.git"
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(dir, "gitconfig"))
	git := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", out)
	}
	git("init", "-q")
	git("config", "--global", "url.file://"+dir+"/.insteadOf", "git@project.invalid:team/")
	git("remote", "add", "origin", project)
	git("init", "--bare", "source.git")
	git("init", "--bare", "artifacts.git")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "input"), []byte("verified"), 0600))
	git("add", "input")
	git("-c", "user.name=test", "-c", "user.email=test@example.org", "commit", "-qm", "fixture")
	git("push", "origin", "HEAD:refs/heads/main")
	identity := func(name string) string {
		key, secret, err := ed25519.GenerateKey(rand.Reader)
		require.NoError(t, err)
		t.Setenv(name, base64.RawURLEncoding.EncodeToString(secret.Seed()))
		return base64.RawURLEncoding.EncodeToString(key)
	}
	projectKey := identity("TEST_PROJECT_ID")
	network := &models.SonicConfig{ChainID: conf.ChainID, RPCEnv: conf.RPCEnv, Marketplace: conf.Marketplace, SignerEnv: "LOCAL_FIRST_NODE"}
	market := &models.MarketplaceConfig{IdentityKeyEnv: "TEST_PROJECT_ID", Enabled: true, Tasks: true, ArtifactsRepository: artifacts, ArtifactsVisibility: "private", MinerKeys: map[string]string{}, Sonic: network,
		Verification: &models.Verification{RequiredMatches: 2, MaximumMiners: 3}, Rewards: &models.RewardConfig{MaximumPerRun: "1 S", PerTask: "1 S", MaximumGasPerRun: "0.1 S"}}
	var workers []*models.MinerConfig
	for _, env := range []string{"LOCAL_MINER_A", "LOCAL_MINER_B"} {
		id := env + "_ID"
		market.MinerKeys[env] = identity(id)
		workers = append(workers, &models.MinerConfig{Name: env, IdentityKeyEnv: id, SignerEnv: env, Sonic: network, Economics: &models.MinerEconomics{MaximumGasPerAttempt: "0.1 S"}, Repositories: &models.MinerRepositories{Include: []models.MinerRepository{{URL: project, ArtifactsRepository: artifacts, ProjectKey: projectKey}}}})
	}
	log := zerolog.New(os.Stderr)
	session := mining.NewSession(dir, &models.ExecutionConfig{Decentralized: market, Timeouts: &models.ExecutionTimeoutsConfig{Admission: 45, Task: 45}}, log, false, sonic.MarketplaceFactory{})
	defer session.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Second)
	defer cancel()
	done := make(chan error, len(workers))
	for _, worker := range workers {
		go func() { done <- mining.Serve(ctx, worker, log, sonic.MarketplaceFactory{}) }()
	}
	started := time.Now()
	err := session.Execute(ctx, mining.Task{Name: "compiler:test", Dir: dir, Commands: []string{"test -z \"$LOCAL_FIRST_NODE$LOCAL_MINER_A$LOCAL_MINER_B\" && test ! -e /var/run/docker.sock && cat input > output"}, Outputs: []string{"output"}, Runtime: &models.Runtime{Type: "docker", Image: image}})
	cancel()
	for range workers {
		if stopped := <-done; stopped != nil {
			t.Logf("worker shutdown: %v", stopped)
		}
	}
	require.NoError(t, err)
	t.Logf("two-worker paid round: %s", time.Since(started))
	data, err := os.ReadFile(filepath.Join(dir, "output"))
	require.NoError(t, err)
	require.Equal(t, "verified", string(data))
	fees, err := clients[0].Account(t.Context(), treasury.Hex())
	require.NoError(t, err)
	require.Equal(t, "700000000000000000", fees.CreditWei.String())
	for _, worker := range clients[1:] {
		account, err := worker.Account(t.Context(), "")
		require.NoError(t, err)
		require.Equal(t, uint64(2), account.CompletedTasks)
	}
}

// The client excuses a reported failure it verified, takes its deposit back
// while no miner holds a slot, and the escrow reports the deployed fee.
func excusedFailureAndSponsorExit(t *testing.T, ctx context.Context, client, miner *sonic.Client, wallet string) {
	fee, err := client.CommissionBasisPoints(ctx)
	require.NoError(t, err)
	require.Equal(t, int64(3500), fee.Int64())
	spec := sonic.JobSpec{Run: [32]byte{5}, Task: [32]byte{6}, Recipe: [32]byte{7}, Policy: [32]byte{8}, Attempt: 1, Timeout: 300, ExpiresAt: uint64(time.Now().Unix()) + 3600, Matches: 1, MaximumMiners: 1, Reward: big.NewInt(1000)}
	raw, _, err := client.OpenJob(ctx, spec)
	require.NoError(t, err)
	id := common.HexToHash(raw)
	_, err = miner.Claim(ctx, id)
	require.NoError(t, err)
	_, err = client.Confirm(ctx, id, wallet)
	require.NoError(t, err)
	active, err := client.ActiveMiners(ctx, id)
	require.NoError(t, err)
	require.Equal(t, []string{common.HexToAddress(wallet).Hex()}, active)
	disclosable, err := miner.IsDisclosable(ctx, id)
	require.NoError(t, err)
	require.False(t, disclosable)
	_, err = miner.ReportFailure(ctx, id, [32]byte{9})
	require.NoError(t, err)
	_, err = client.WithdrawFunding(ctx, id)
	require.Error(t, err, "a failed miner holds its slot until excused")
	_, err = client.ExcuseFailure(ctx, id, wallet)
	require.NoError(t, err)
	deposit, err := client.Contribution(ctx, id)
	require.NoError(t, err)
	require.Equal(t, int64(1000), deposit.Int64())
	_, err = client.WithdrawFunding(ctx, id)
	require.NoError(t, err)
	deposit, err = client.Contribution(ctx, id)
	require.NoError(t, err)
	require.Zero(t, deposit.Sign())
	history, err := miner.Account(ctx, "")
	require.NoError(t, err)
	require.Equal(t, uint8(1), history.MinerScore, "an excused failure costs no points")
}

var libraryPlaceholder = regexp.MustCompile(`__\$[0-9a-f]{34}\$__`)

// deployArtifact deploys a Forge artifact, linking its one library placeholder to `library` when it has one.
func deployArtifact(t *testing.T, ctx context.Context, opts *bind.TransactOpts, rpc *ethclient.Client, name string, library common.Address, arguments ...[]byte) common.Address {
	t.Helper()
	artifact, err := os.ReadFile("../../../../contracts/sonic/out/" + name + ".sol/" + name + ".json")
	require.NoError(t, err)
	var build struct {
		Bytecode struct{ Object string }
	}
	require.NoError(t, json.Unmarshal(artifact, &build))
	linked := libraryPlaceholder.ReplaceAllString(build.Bytecode.Object, strings.TrimPrefix(strings.ToLower(library.Hex()), "0x"))
	code, err := hexutil.Decode(linked)
	require.NoError(t, err)
	require.NotEmpty(t, code)
	address, tx, err := bind.DeployContract(opts, code, rpc, bytes.Join(arguments, nil))
	require.NoError(t, err)
	receipt, err := bind.WaitMined(ctx, rpc, tx.Hash())
	require.NoError(t, err)
	require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
	return address
}

// deployMarketplace deploys in script/DeployBondedMarket.s.sol's order, all from one account: the settlement
// library, the jury (whose runtime code the vault pins), then the marketplace, which attaches the jury.
func deployMarketplace(t *testing.T, ctx context.Context, opts *bind.TransactOpts, rpc *ethclient.Client, treasury common.Address) common.Address {
	t.Helper()
	settlement := deployArtifact(t, ctx, opts, rpc, "DispatBondedSettlement", common.Address{})
	jury := deployArtifact(t, ctx, opts, rpc, "DispatJury", common.Address{})
	return deployArtifact(t, ctx, opts, rpc, "DispatMarketplace", settlement, common.LeftPadBytes(treasury.Bytes(), 32), common.LeftPadBytes(jury.Bytes(), 32))
}
