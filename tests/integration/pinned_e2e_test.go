// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	pinnedReward = "2 S"
	// pinnedShards split the output-less verify script into three partitions of one task group.
	pinnedShards = 3
	// pinnedTreasury is the fake chain's commission recipient.
	pinnedTreasury = "0x00000000000000000000000000000000000a0007"
)

// pinnedIdentity is a miner the project pins by its key before the miner exists.
type pinnedIdentity struct{ name, public, seed string }

type pinnedNetworkOptions struct {
	matches, maximum int
	reward, budget   string
	minReputation    int
	// miners are the names the project pins in minerKeys.
	miners []string
	binary string
}

// pinnedNetwork is a bonded network whose project pays only miners it pins by key, privately: no stake, no jury.
type pinnedNetwork struct {
	*bondedNetwork
	identities map[string]pinnedIdentity
}

func newPinnedNetwork(t *testing.T, options pinnedNetworkOptions) *pinnedNetwork {
	t.Helper()
	if os.Getuid() <= 0 {
		t.Skip("requires non-root POSIX Docker client")
	}
	repo, env := runtimeDockerFixture(t)
	script, err := os.ReadFile(repo.Path("bin/docker"))
	require.NoError(t, err)
	reported := strings.Replace(string(script), `printf 'from verified miner'`, `printf '%s' "${REPORT_TEXT:-`+bondedE2EReport+`}"`, 1)
	require.NoError(t, os.WriteFile(repo.Path("bin/docker"), []byte(reported), 0o755))
	if options.binary == "" {
		options.binary = harness.BuildVariant(t, harness.BondedPacedLDFlag)
	}
	n := &pinnedNetwork{bondedNetwork: &bondedNetwork{t: t, chain: harness.StartFakeSonic(t), bin: options.binary}, identities: map[string]pinnedIdentity{}}
	n.source, n.results = repo.AddBareRemote(), t.TempDir()
	repo.Git("init", "-q", "--bare", n.results)
	n.dockerEnv = append(env, "GIT_ALLOW_PROTOCOL=file", "GIT_CONFIG_COUNT=2",
		"GIT_CONFIG_KEY_0=url.file://"+n.source+".insteadOf", "GIT_CONFIG_VALUE_0="+bondedE2ESourceURL,
		"GIT_CONFIG_KEY_1=url.file://"+n.results+".insteadOf", "GIT_CONFIG_VALUE_1="+bondedE2EResultURL)
	public, seed := minerIdentity(t)
	n.projectIdentityKey = public
	n.project = n.node(repo, "PROJECT_SIGNER", "PROJECT_SEED="+seed)
	keys := map[string]string{}
	for _, name := range options.miners {
		public, seed := minerIdentity(t)
		n.identities[name] = pinnedIdentity{name: name, public: public, seed: seed}
		keys[name] = public
	}
	n.writePinnedProject(options, keys)
	repo.Commit("feat(api,app): introduce packages")
	repo.Git("push", "origin", "HEAD:refs/heads/main")
	repo.Git("remote", "set-url", "origin", bondedE2ESourceURL)
	return n
}

func (n *pinnedNetwork) writePinnedProject(options pinnedNetworkOptions, keys map[string]string) {
	if options.matches == 0 {
		options.matches, options.maximum = 2, 2
	}
	if options.reward == "" {
		options.reward = pinnedReward
	}
	if options.budget == "" {
		options.budget = "20 S"
	}
	var pinned []string
	for name, key := range keys {
		pinned = append(pinned, fmt.Sprintf("%q:%q", name, key))
	}
	n.project.repo.WriteConfig(fmt.Sprintf(`{"logFormat":"json",
 "execution":{"timeouts":{"admission":"25s","task":"2m"},"decentralized":{
 "identityKeyEnv":"PROJECT_SEED","enabled":true,"tasks":true,"visibility":"private","minReputation":%d,
 "minerKeys":{%s},
 "verification":{"requiredMatches":%d,"maximumMiners":%d},
 "resultRepository":"%s","resultVisibility":"private",
 "sonic":{"chainId":%d,"rpcEnv":"SONIC_RPC","signerEnv":"PROJECT_SIGNER","marketplace":"%s"},
 "rewards":{"perTask":"%s","maximumPerRun":"%s","maximumGasPerRun":"1 S"}}},
 "runtime":{"type":"docker","image":"alpine@sha256:%s"},
 "scripts":{"report":"write-report","verify":"echo work"},
 "runOutputs":{"Report":["coverage"]},
 "mining":{"scripts":{"report":{"placement":"miner"},"verify":{"placement":"miner","shards":{"count":%d}}}},
 "spaces":{"libs":{"path":"packages"}}}`, options.minReputation, strings.Join(pinned, ","), options.matches, options.maximum,
		bondedE2EResultURL, bondedChainID, bondedMarketAddress, options.reward, options.budget, strings.Repeat("a", 64), pinnedShards))
}

// addPinned starts nothing: it gives a pinned miner its own repository and wallet, serving only this project.
func (n *pinnedNetwork) addPinned(name string, extra ...string) *bondedNode {
	identity, ok := n.identities[name]
	require.True(n.t, ok, name)
	return n.addUnpinned(name, identity.seed, extra...)
}

// addUnpinned is a miner the project did not pin, with its own key.
func (n *pinnedNetwork) addUnpinned(name, seed string, extra ...string) *bondedNode {
	repo := harness.New(n.t)
	repo.WorkFrom()
	node := n.node(repo, "MINER_SIGNER", append([]string{"MINER_SEED=" + seed}, extra...)...)
	repo.WriteConfig(fmt.Sprintf(`{"logFormat":"json","miner":{"name":"%s","identityKeyEnv":"MINER_SEED","payoutWallet":"0x2222222222222222222222222222222222222222",
 "concurrency":%d,"maxTryDuration":"5m",
 "sonic":{"chainId":%d,"rpcEnv":"SONIC_RPC","signerEnv":"MINER_SIGNER","marketplace":"%s"},
 "economics":{"maximumGasPerAttempt":"0.05 S","minimumProjectReputation":0},
 "repositories":{"include":[{"url":"%s","resultRepository":"%s","projectKey":"%s"}]}}}`,
		name, pinnedShards, bondedChainID, bondedMarketAddress, bondedE2ESourceURL, bondedE2EResultURL, n.projectIdentityKey))
	return node
}

func (n *pinnedNetwork) serve(miners ...*bondedNode) {
	for _, miner := range miners {
		n.start(miner, "miner")
	}
}

// reputation is a wallet's miner and client history on the chain.
type pinnedReputation struct {
	MinerScore, ClientScore                       int
	MinerCompleted, MinerTimedOut, ClientDisputes int
}

func (n *pinnedNetwork) reputation(wallet string) pinnedReputation {
	var r pinnedReputation
	n.chain.Call(&r, "fake_reputation", wallet)
	return r
}

// runOK runs the project's report task and fails with the miners' logs when it does not succeed.
func (n *pinnedNetwork) runOK(miners ...*bondedNode) {
	n.t.Helper()
	code, output := n.run(n.project, "run", "report", "--since", "all", "--package", "api")
	require.Equal(n.t, 0, code, "%s\n%s", output, n.logs(miners...))
}

func TestPinnedRunPaysTheRankedPairItsShareAndInstallsTheDelivery(t *testing.T) {
	n := newPinnedNetwork(t, pinnedNetworkOptions{miners: []string{"alpha", "beta"}})
	first, second := n.addPinned("alpha"), n.addPinned("beta")
	n.serve(first, second)
	n.runOK(first, second)
	data, err := os.ReadFile(n.project.repo.Path("coverage/api.out"))
	require.NoError(t, err)
	require.Equal(t, bondedE2EReport, string(data))
	job := n.job()
	require.Equal(t, bondedStatusAccepted, n.status(job))
	// 2 S: 0.7 S commission, 1.3 S net split 55/45 in commitment order.
	shares := []string{n.funds(first.wallet).EscrowCredits, n.funds(second.wallet).EscrowCredits}
	require.ElementsMatch(t, []string{sonicMilli(715), sonicMilli(585)}, shares)
	require.Equal(t, sonicMilli(700), n.funds(pinnedTreasury).EscrowCredits)
	for _, miner := range []*bondedNode{first, second} {
		require.Equal(t, 2, n.reputation(miner.wallet).MinerScore, "2 S earns each paid miner two points")
	}
	require.Equal(t, 2, n.reputation(n.project.wallet).ClientScore)
}

// output is what the node's running process printed so far.
func (n *pinnedNetwork) output(node *bondedNode) string {
	stdout, stderr := node.proc.CapturedOutput()
	return stdout + stderr
}

func TestPinnedMinerRestartedBeforeItsRevealStillDeliversThePaidResult(t *testing.T) {
	n := newPinnedNetwork(t, pinnedNetworkOptions{matches: 1, maximum: 1, miners: []string{"alpha"}})
	miner := n.addPinned("alpha")
	n.chain.Call(nil, "fake_failFrom", "market.reveal", miner.wallet)
	n.serve(miner)
	n.start(n.project, "run", "report", "--since", "all", "--package", "api")
	n.eventually("the miner commits and cannot reveal", func() bool {
		return strings.Contains(n.output(miner), "miner assignment skipped or interrupted")
	}, miner)
	require.Equal(t, 1, n.count("market.commitResult"))
	n.kill(miner)
	n.chain.Call(nil, "fake_failFrom", "", "0x0000000000000000000000000000000000000000")
	n.serve(miner)
	result := n.wait(n.project)
	require.Equal(t, 0, result.Code, "%s%s\n%s", result.Stdout, result.Stderr, n.logs(miner))
	data, err := os.ReadFile(n.project.repo.Path("coverage/api.out"))
	require.NoError(t, err)
	require.Equal(t, bondedE2EReport, string(data), "the restarted miner delivers the result it committed before the restart")
	require.Equal(t, 1, n.count("market.commitResult"), "without a second commitment")
	require.Equal(t, 1, n.count("market.reveal"))
	require.Zero(t, n.count("market.dispute"), "and the client has nothing to dispute")
}
