// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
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
	// task is the task timeout; two minutes unless set.
	task string
	// miners are the names the project pins in minerKeys.
	miners []string
	binary string
	// sonic is the project's sonic block; one network on the fake chain unless set.
	sonic string
}

// pinnedNetwork is a bonded network whose project pays only miners it pins by key, privately: no stake, no jury.
type pinnedNetwork struct {
	*bondedNetwork
	identities map[string]pinnedIdentity
	// config is the project's first configuration.
	config string
	// minerSonic is the sonic block of the miners added from now on; one network on the fake chain unless set.
	minerSonic string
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
	// A failing task's container is removed, as a real Docker daemon does.
	reported = strings.Replace(reported, " image|pull) exit 0 ;;", " image|pull|rm) exit 0 ;;", 1)
	require.NoError(t, os.WriteFile(repo.Path("bin/docker"), []byte(reported), 0o755))
	if options.binary == "" {
		options.binary = harness.BuildVariant(t, harness.BondedPacedLDFlag)
	}
	n := &pinnedNetwork{bondedNetwork: &bondedNetwork{t: t, chain: harness.StartFakeSonic(t), bin: options.binary}, identities: map[string]pinnedIdentity{}}
	n.source, n.artifacts = repo.AddBareRemote(), t.TempDir()
	repo.Git("init", "-q", "--bare", n.artifacts)
	n.dockerEnv = append(env, "GIT_ALLOW_PROTOCOL=file", "GIT_CONFIG_COUNT=2",
		"GIT_CONFIG_KEY_0=url.file://"+n.source+".insteadOf", "GIT_CONFIG_VALUE_0="+bondedE2ESourceURL,
		"GIT_CONFIG_KEY_1=url.file://"+n.artifacts+".insteadOf", "GIT_CONFIG_VALUE_1="+bondedE2EArtifactsURL)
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
	config, err := os.ReadFile(repo.Path("dispat.json"))
	require.NoError(t, err)
	n.config = string(config)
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
	if options.task == "" {
		options.task = "2m"
	}
	if options.sonic == "" {
		options.sonic = pinnedSonicBlock("PROJECT_SIGNER")
	}
	var pinned []string
	for name, key := range keys {
		pinned = append(pinned, fmt.Sprintf("%q:%q", name, key))
	}
	n.project.repo.WriteConfig(fmt.Sprintf(`{"logFormat":"json",
 "execution":{"timeouts":{"admission":"25s","task":"%s"},"decentralized":{
 "identityKeyEnv":"PROJECT_SEED","enabled":true,"tasks":true,"visibility":"private","minReputation":%d,
 "minerKeys":{%s},
 "verification":{"requiredMatches":%d,"maximumMiners":%d},
 "artifactsRepository":"%s","artifactsVisibility":"private",
 "sonic":%s,
 "rewards":{"perTask":"%s","maximumPerRun":"%s","maximumGasPerRun":"1 S"}}},
 "runtime":{"type":"docker","image":"alpine@sha256:%s"},
 "scripts":{"report":"write-report","verify":"echo work"},
 "runOutputs":{"Report":["coverage"]},
 "mining":{"scripts":{"report":{"placement":"miner"},"verify":{"placement":"miner","shards":{"count":%d}}}},
 "spaces":{"libs":{"path":"packages"}}}`, options.task, options.minReputation, strings.Join(pinned, ","), options.matches, options.maximum,
		bondedE2EArtifactsURL, options.sonic, options.reward, options.budget, strings.Repeat("a", 64), pinnedShards))
}

// pinnedSonicBlock is one network on the fake chain, signed by the key in signerEnv.
func pinnedSonicBlock(signerEnv string) string {
	return fmt.Sprintf(`{"chainId":%d,"rpcEnv":"SONIC_RPC","signerEnv":"%s","marketplace":"%s"}`, bondedChainID, signerEnv, bondedMarketAddress)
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
	sonic := n.minerSonic
	if sonic == "" {
		sonic = pinnedSonicBlock("MINER_SIGNER")
	}
	repo.WriteConfig(fmt.Sprintf(`{"logFormat":"json","miner":{"name":"%s","identityKeyEnv":"MINER_SEED","payoutWallet":"0x2222222222222222222222222222222222222222",
 "concurrency":%d,"maxTryDuration":"5m",
 "sonic":%s,
 "economics":{"maximumGasPerAttempt":"0.05 S"},
 "repositories":{"include":[{"url":"%s","artifactsRepository":"%s","projectKey":"%s"}]}}}`,
		name, pinnedShards, sonic, bondedE2ESourceURL, bondedE2EArtifactsURL, n.projectIdentityKey))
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
	config, err := os.ReadFile(first.repo.Path("dispat.json"))
	require.NoError(t, err)
	require.NotContains(t, string(config), "minimumProjectReputation", "a miner that names the new project by its key needs no client-score setting")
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

func TestPinnedMinerRestartedBeforeItsRevealStillDeliversThePaidArtifacts(t *testing.T) {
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

func TestPinnedRunPaysARankedTrioFortyThirtyFiveTwentyFive(t *testing.T) {
	n := newPinnedNetwork(t, pinnedNetworkOptions{matches: 3, maximum: 3, miners: []string{"alpha", "beta", "gamma"}})
	miners := []*bondedNode{n.addPinned("alpha"), n.addPinned("beta"), n.addPinned("gamma")}
	n.serve(miners...)
	n.runOK(miners...)
	var shares []string
	for _, miner := range miners {
		shares = append(shares, n.funds(miner.wallet).EscrowCredits)
	}
	// 2 S: 1.3 S net split 40/35/25 in commitment order.
	require.ElementsMatch(t, []string{sonicMilli(520), sonicMilli(455), sonicMilli(325)}, shares)
	require.Equal(t, sonicMilli(700), n.funds(pinnedTreasury).EscrowCredits)
}

func TestPinnedShardsOfAnOutputlessTaskCarryTheCommissionRemainder(t *testing.T) {
	// 3 S + 3 wei over three shards: each settles 1 S + 1 wei, whose 0.35 wei of commission carries to the next.
	n := newPinnedNetwork(t, pinnedNetworkOptions{matches: 1, maximum: 1, reward: "3.000000000000000003 S", miners: []string{"alpha"}})
	miner := n.addPinned("alpha")
	n.serve(miner)
	code, output := n.run(n.project, "run", "verify", "--since", "all", "--package", "api")
	require.Equal(t, 0, code, "%s\n%s", output, n.logs(miner))
	var ids []string
	n.chain.Call(&ids, "fake_jobs")
	require.Len(t, ids, pinnedShards)
	for _, id := range ids {
		require.Equal(t, bondedStatusAccepted, n.status(id))
	}
	commission := new(big.Int).Add(new(big.Int).Mul(big.NewInt(105), big.NewInt(1e16)), big.NewInt(1))
	require.Equal(t, "0x"+commission.Text(16), n.funds(pinnedTreasury).EscrowCredits, "three settlements of one task pay one more wei than each alone")
	gross := new(big.Int).Add(new(big.Int).Mul(big.NewInt(3), big.NewInt(1e18)), big.NewInt(3))
	require.Equal(t, "0x"+gross.Sub(gross, commission).Text(16), n.funds(miner.wallet).EscrowCredits)
	require.Equal(t, 1, n.reputation(miner.wallet).MinerScore, "the task's partitions score once")
}

func TestPinnedDisagreementAdmitsAThirdMinerAndPaysTheMatchingPair(t *testing.T) {
	n := newPinnedNetwork(t, pinnedNetworkOptions{matches: 2, maximum: 3, miners: []string{"alpha", "beta", "gamma"}})
	// The project admits by score, then by name: alpha and beta first, and alpha's result differs.
	wrong, first, third := n.addPinned("alpha", bondedE2EBadReport), n.addPinned("beta"), n.addPinned("gamma")
	n.serve(wrong, first, third)
	n.runOK(wrong, first, third)
	require.Equal(t, 1, n.count("market.recordDisagreement"))
	require.Equal(t, 3, n.count("market.confirm"), "the recorded disagreement opens the third slot")
	require.Equal(t, sonicMilli(715), n.funds(first.wallet).EscrowCredits)
	require.Equal(t, sonicMilli(585), n.funds(third.wallet).EscrowCredits, "the matching third miner takes the second rank")
	require.Equal(t, "0x0", n.funds(wrong.wallet).EscrowCredits)
	require.Equal(t, 1, n.reputation(wrong.wallet).MinerTimedOut, "an outvoted result costs what a missed deadline costs")
	require.Equal(t, 2, n.reputation(n.project.wallet).ClientScore, "a disagreement the reveals confirm costs the project nothing")
	data, err := os.ReadFile(n.project.repo.Path("coverage/api.out"))
	require.NoError(t, err)
	require.Equal(t, bondedE2EReport, string(data))
}

const (
	pinnedFailingTask = "TASK_EXIT=1"
	// pinnedPastExpirySeconds is past the run's whole lifetime: admission, the task's two minutes and the windows.
	pinnedPastExpirySeconds = 3600
	pinnedNoAddress         = "0x0000000000000000000000000000000000000000"
)

func TestPinnedFailedMinerIsExcusedAndTheEscrowRefundedAtOnce(t *testing.T) {
	n := newPinnedNetwork(t, pinnedNetworkOptions{matches: 1, maximum: 1, miners: []string{"alpha"}})
	miner := n.addPinned("alpha", pinnedFailingTask)
	n.serve(miner)
	n.start(n.project, "run", "report", "--since", "all", "--package", "api")
	n.eventually("the project excuses the reported failure", n.methodCount("market.excuseFailure", 1), miner)
	result := n.wait(n.project)
	require.Equal(t, 1, result.Code, "a failed task fails the run: %s", n.logs(miner))
	require.Contains(t, result.Stdout+result.Stderr, "miner reported command failure")
	job := n.job()
	require.Equal(t, 1, n.count("market.reportFailure"))
	require.Equal(t, 1, n.count("market.excuseFailure"), "the project verified the failure evidence and excused it")
	require.Equal(t, bondedStatusCancelled, n.status(job), "with no miner left the run cancels its job")
	require.Equal(t, sonicWei(2), n.funds(n.project.wallet).EscrowCredits, "and takes its deposit back")
	reputation := n.reputation(miner.wallet)
	require.Zero(t, reputation.MinerTimedOut, "an excused failure costs no points")
}

func TestPinnedFailureTheProjectCannotExcuseTimesOutAndExpiresToARefund(t *testing.T) {
	n := newPinnedNetwork(t, pinnedNetworkOptions{matches: 1, maximum: 1, miners: []string{"alpha"}})
	miner := n.addPinned("alpha", pinnedFailingTask)
	n.chain.Call(nil, "fake_failFrom", "market.excuseFailure", n.project.wallet)
	n.serve(miner)
	code, output := n.run(n.project, "run", "report", "--since", "all", "--package", "api")
	require.Equal(t, 1, code, "%s", n.logs(miner))
	require.Contains(t, output, "Sonic escrow stays locked until the job expires", "a failed miner still holds its slot")
	job := n.job()
	refused, output := n.run(n.project, "marketplace", "refund", job)
	require.Equal(t, 1, refused, output)
	require.Contains(t, output, "Sonic job is still active")
	n.chain.Call(nil, "fake_rewind", pinnedPastExpirySeconds)
	n.ok(n.project, "marketplace", "refund", job)
	require.Equal(t, bondedStatusExpired, n.status(job))
	require.Equal(t, 1, n.reputation(miner.wallet).MinerTimedOut, "an unexcused failure times out like a missed deadline")
	require.Equal(t, sonicWei(2), n.funds(n.project.wallet).EscrowCredits)
	recipient := "0x3333333333333333333333333333333333333333"
	n.ok(n.project, "marketplace", "withdraw", recipient)
	require.Equal(t, "0x0", n.funds(n.project.wallet).EscrowCredits, "the refund left the escrow")
	var balance string
	n.chain.Call(&balance, "eth_getBalance", recipient, "latest")
	require.Equal(t, sonicWei(2), balance)
}

func TestPinnedRunKilledDuringAdmissionIsRecoveredByTheNextRun(t *testing.T) {
	n := newPinnedNetwork(t, pinnedNetworkOptions{matches: 1, maximum: 1, miners: []string{"alpha"}})
	n.start(n.project, "run", "report", "--since", "all", "--package", "api")
	n.eventually("the run opens its job", func() bool { return n.job() != "" })
	job := n.job()
	n.kill(n.project)
	n.chain.Call(nil, "fake_rewind", pinnedPastExpirySeconds)
	code, output := n.run(n.project, "run", "report", "--since", "all", "--package", "api")
	require.Equal(t, 1, code, "nobody mines the second run's job either")
	require.Contains(t, output, "recovered the escrow of an earlier Sonic job")
	require.Equal(t, bondedStatusExpired, n.status(job), "the next run expires the job the killed run left funded")
	var ids []string
	n.chain.Call(&ids, "fake_jobs")
	require.Len(t, ids, 2)
	require.Equal(t, sonicWei(4), n.funds(n.project.wallet).EscrowCredits, "both deposits are back with the project")
}

// refuseDeliveries makes the artifacts repository refuse every miner's outcome push, as a miner that never delivers.
func (n *pinnedNetwork) refuseDeliveries() {
	hook := filepath.Join(n.artifacts, "hooks", "pre-receive")
	require.NoError(n.t, os.WriteFile(hook, []byte(`#!/bin/sh
while read old new ref; do
  case "$ref" in */outcome/*) [ "$new" = 0000000000000000000000000000000000000000 ] || exit 1 ;; esac
done
`), 0o755))
}

func TestPinnedPaidMinersThatNeverDeliverAreDisputedOnce(t *testing.T) {
	n := newPinnedNetwork(t, pinnedNetworkOptions{miners: []string{"alpha", "beta"}, binary: harness.BuildVariant(t, harness.PinnedGracedLDFlag)})
	first, second := n.addPinned("alpha"), n.addPinned("beta")
	n.refuseDeliveries()
	n.serve(first, second)
	code, output := n.run(n.project, "run", "report", "--since", "all", "--package", "api")
	require.Equal(t, 1, code, n.logs(first, second))
	require.Contains(t, output, "no paid miner delivered artifacts that match the accepted digest")
	require.NoFileExists(t, n.project.repo.Path("coverage/api.out"))
	require.Equal(t, bondedStatusAccepted, n.status(n.job()))
	require.Equal(t, 2, n.count("market.dispute"), "each paid miner is disputed once")
	for _, miner := range []*bondedNode{first, second} {
		reputation := n.reputation(miner.wallet)
		require.Equal(t, 1, reputation.MinerTimedOut, "a dispute costs what a timeout costs")
		require.Zero(t, reputation.MinerScore)
		require.NotEqual(t, "0x0", n.funds(miner.wallet).EscrowCredits, "and moves no money")
	}
	require.Equal(t, 2, n.reputation(n.project.wallet).ClientDisputes, "the disputes count publicly against the project")
}

func TestPinnedSilentMinerIsTimedOutAndTheEscrowReturns(t *testing.T) {
	n := newPinnedNetwork(t, pinnedNetworkOptions{matches: 1, maximum: 1, task: "35s", miners: []string{"alpha"},
		binary: harness.BuildVariant(t, harness.PinnedGracedLDFlag)})
	miner := n.addPinned("alpha")
	n.chain.Call(nil, "fake_failFrom", "market.commitResult", miner.wallet)
	n.serve(miner)
	code, output := n.run(n.project, "run", "report", "--since", "all", "--package", "api")
	require.Equal(t, 1, code, n.logs(miner))
	require.Contains(t, output, "confirmed miner published no outcome before its deadline")
	require.Equal(t, 1, n.count("market.timeoutAssignment"), "the run times the silent miner out to replace it")
	require.Equal(t, 1, n.reputation(miner.wallet).MinerTimedOut)
	require.Equal(t, bondedStatusCancelled, n.status(n.job()), "with nobody to replace it the run cancels the job")
	require.Equal(t, sonicWei(2), n.funds(n.project.wallet).EscrowCredits)
}

// reconfigure commits a change of the project's first configuration, so the sources still match the commit.
func (n *pinnedNetwork) reconfigure(change func(decentralized, mining map[string]any)) {
	n.t.Helper()
	var cfg map[string]any
	require.NoError(n.t, json.Unmarshal([]byte(n.config), &cfg))
	decentralized := cfg["execution"].(map[string]any)["decentralized"].(map[string]any)
	scripts := cfg["mining"].(map[string]any)["scripts"].(map[string]any)
	change(decentralized, scripts["report"].(map[string]any))
	n.project.repo.WriteConfigRaw(cfg)
	n.project.repo.Commit("chore: reconfigure mining")
}

func TestPinnedRunRefusesWorkItsMinersCannotCarryBeforeSpending(t *testing.T) {
	n := newPinnedNetwork(t, pinnedNetworkOptions{matches: 1, maximum: 1, miners: []string{"alpha"}})
	refused := func(text, script string, change func(decentralized, mining map[string]any)) {
		t.Helper()
		n.reconfigure(change)
		code, output := n.run(n.project, "run", script, "--since", "all", "--package", "api")
		require.Equal(t, 1, code, output)
		require.Contains(t, output, text)
		require.Empty(t, n.jobIDs(), "refused before any job is opened")
	}
	refused(`mining.pool \"missing\" is undefined`, "report", func(_, rule map[string]any) { rule["pool"] = "missing" })
	refused(`miner \"beta\" requires a matching entry in execution.decentralized.minerKeys`, "report", func(decentralized, rule map[string]any) {
		decentralized["pools"] = map[string]any{"trusted": map[string]any{"allowedMiners": []string{"alpha"}}}
		rule["pool"], rule["miners"] = "trusted", []string{"beta"}
	})
	refused("paid work requires Sonic and a maximumPerRun budget covering the gross reward", "report", func(decentralized, rule map[string]any) {
		rule["reward"] = "30 S"
	})
	refused("private execution requires pinned minerKeys", "report", func(decentralized, rule map[string]any) {
		delete(decentralized, "minerKeys")
	})
	refused("paid work runs only on miners pinned in minerKeys with private visibility", "report", func(decentralized, _ map[string]any) {
		decentralized["visibility"], decentralized["artifactsVisibility"] = "public", "public"
	})
	refused("a mined task without declared outputs, every sharded task included, runs only on miners pinned in minerKeys", "verify",
		func(decentralized, _ map[string]any) {
			decentralized["visibility"], decentralized["artifactsVisibility"] = "public", "public"
			decentralized["rewards"].(map[string]any)["perTask"] = "0 S"
		})
}

func TestPinnedRunAdmitsOnlyMinersPinnedByKeyAndAboveItsScore(t *testing.T) {
	n := newPinnedNetwork(t, pinnedNetworkOptions{matches: 1, maximum: 1, miners: []string{"alpha"}})
	// A miner that claims the pinned name with its own key, and the pinned miner itself below the project's floor.
	_, seed := minerIdentity(t)
	impostor := n.addUnpinned("alpha", seed)
	n.serve(impostor)
	code, output := n.run(n.project, "run", "report", "--since", "all", "--package", "api")
	require.Equal(t, 1, code, output)
	require.Contains(t, output, "no miner claimed the task before the admission deadline")
	require.Zero(t, n.count("market.confirm"), "a proposal signed by another key is never confirmed")
	n.stop(impostor)
	n.reconfigure(func(decentralized, _ map[string]any) { decentralized["minReputation"] = 1 })
	pinned := n.addPinned("alpha")
	claims := n.count("market.claim")
	n.serve(pinned)
	code, output = n.run(n.project, "run", "report", "--since", "all", "--package", "api")
	require.Equal(t, 1, code, output)
	require.Contains(t, output, "no miner claimed the task before the admission deadline")
	require.Equal(t, claims, n.count("market.claim"), "a miner below the job's on-chain floor does not claim it")
	require.Contains(t, n.output(pinned), "miner reputation 0 is below the required 1")
}
