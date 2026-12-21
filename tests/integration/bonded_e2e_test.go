// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	bondedE2ESourceURL    = "git@project.invalid:team/source.git"
	bondedE2EArtifactsURL = "git@project.invalid:team/artifacts.git"
	// The miners every test adds, and the Git URL rewrites the network sets before a juror adds its own.
	bondedE2EFirstMiner     = "alpha"
	bondedE2ESecondMiner    = "beta"
	bondedE2EGitConfigCount = 4
	bondedE2EReport         = "from a bonded miner"
	// Twelve passive juror wallets of seven 1.1 S seat locks each make a deep pool for a 2 S job.
	bondedE2EPoolWallets = 12
	bondedE2EPoolBond    = 77
	bondedE2EJurorBond   = "7.7 S"
	// Eleven 1.1 S seat locks per wallet: a pool whose dependable bond holds two 2 S jobs of one client at 32 times.
	bondedE2EDeepPoolBond = 121
	// A miner sums one client's bonded rewards over 40 days.
	bondedE2EExposureWindowSeconds = 40 * 86400
	// Bond counts as dependable once it is 72 hours old when a job is created.
	bondedE2EBondAgeSeconds = 73 * 3600
	// Five open 2 S jobs reserve 88 S of the default 92.4 S pool: a sixth does not fit.
	bondedE2EReservedJobs = 5
	// A slow juror's re-execution takes this long.
	bondedE2ESlowRunSeconds = 40
	// A placed job expires an hour after it opens.
	bondedE2EPlacedJobSeconds = 3601
	bondedE2EWait             = 60 * time.Second
	bondedE2EPoll             = 100 * time.Millisecond
	bondedE2EStopLimit        = 10 * time.Second
	// A failure prints the last lines of each node's log.
	bondedE2ELogLines = 12
)

// bondedE2EMirrorURL is the HTTPS URL of a miner's source mirror.
func bondedE2EMirrorURL(miner string) string {
	return "https://mirror.invalid/" + miner + "/sources.git"
}

// bondedNode is one dispat process of the bonded network: a miner, a juror or the project.
type bondedNode struct {
	repo   *harness.Repo
	env    []string
	wallet string
	proc   *harness.Proc
	// output is what the node's last background process printed once it ended.
	output string
}

// bondedNetwork is a project that runs bonded jobs against one fake chain, with miner and juror daemons of the
// real binary built with short duty pauses. Every step under test goes through dispat's own commands and loops.
type bondedNetwork struct {
	t       *testing.T
	chain   *harness.FakeSonic
	bin     string
	project *bondedNode
	// dockerEnv routes Git to the bare remotes and puts the fake docker on PATH.
	dockerEnv          []string
	source, artifacts  string
	projectIdentityKey string
	// mirrors are the miners' source mirrors by miner name; sourceMirrors configures the miners to push to them.
	mirrors       map[string]string
	sourceMirrors bool
}

type bondedNetworkOptions struct {
	budget, reward    string
	matches           int
	allowShallowPool  bool
	stakeMultiple     int
	visibility, image string
	// poolWallets passive juror wallets bond poolBondTenths tenths of S each; zero means the deep default.
	poolWallets, poolBondTenths int
	// sourceMirrors has the miners alpha and beta push every bonded job's source to their own mirror.
	sourceMirrors bool
}

func newBondedNetwork(t *testing.T, options bondedNetworkOptions) *bondedNetwork {
	t.Helper()
	if os.Getuid() <= 0 {
		t.Skip("requires non-root POSIX Docker client")
	}
	repo, env := runtimeDockerFixture(t)
	script, err := os.ReadFile(repo.Path("bin/docker"))
	require.NoError(t, err)
	reported := strings.Replace(string(script), `printf 'from verified miner'`, `printf '%s' "${REPORT_TEXT:-`+bondedE2EReport+`}"`, 1)
	// A node whose SLOW_FLAG file exists runs each task for bondedE2ESlowRunSeconds, as a juror re-executing a long job.
	reported = strings.Replace(reported, `   echo "container ran"; exit`, fmt.Sprintf(`   if [ -n "${SLOW_FLAG:-}" ] && [ -e "$SLOW_FLAG" ]; then sleep %d; fi
   echo "container ran"; exit`, bondedE2ESlowRunSeconds), 1)
	require.NoError(t, os.WriteFile(repo.Path("bin/docker"), []byte(reported), 0o755))
	n := &bondedNetwork{t: t, chain: harness.StartFakeSonic(t), bin: harness.BuildVariant(t, harness.BondedPacedLDFlag)}
	n.source, n.artifacts = repo.AddBareRemote(), t.TempDir()
	repo.Git("init", "-q", "--bare", n.artifacts)
	// Each miner's source mirror is an HTTPS URL served from a bare repository.
	n.mirrors = map[string]string{}
	for _, name := range []string{bondedE2EFirstMiner, bondedE2ESecondMiner} {
		n.mirrors[name] = t.TempDir()
		repo.Git("init", "-q", "--bare", n.mirrors[name])
	}
	n.dockerEnv = append(env, "GIT_ALLOW_PROTOCOL=file", "GIT_CONFIG_COUNT="+strconv.Itoa(bondedE2EGitConfigCount),
		"GIT_CONFIG_KEY_0=url.file://"+n.source+".insteadOf", "GIT_CONFIG_VALUE_0="+bondedE2ESourceURL,
		"GIT_CONFIG_KEY_1=url.file://"+n.artifacts+".insteadOf", "GIT_CONFIG_VALUE_1="+bondedE2EArtifactsURL,
		"GIT_CONFIG_KEY_2=url.file://"+n.mirrors[bondedE2EFirstMiner]+".insteadOf", "GIT_CONFIG_VALUE_2="+bondedE2EMirrorURL(bondedE2EFirstMiner),
		"GIT_CONFIG_KEY_3=url.file://"+n.mirrors[bondedE2ESecondMiner]+".insteadOf", "GIT_CONFIG_VALUE_3="+bondedE2EMirrorURL(bondedE2ESecondMiner))
	n.sourceMirrors = options.sourceMirrors
	public, seed := minerIdentity(t)
	n.projectIdentityKey = public
	n.project = n.node(repo, "PROJECT_SIGNER", "PROJECT_SEED="+seed)
	n.writeProject(options)
	repo.Commit("feat(api,app): introduce packages")
	repo.Git("push", "origin", "HEAD:refs/heads/main")
	repo.Git("remote", "set-url", "origin", bondedE2ESourceURL)
	n.pool(options)
	return n
}

// node funds a new wallet on the chain and gives the repository the environment that signs with it.
func (n *bondedNetwork) node(repo *harness.Repo, signerEnv string, extra ...string) *bondedNode {
	key := bondedKey(n.t)
	node := &bondedNode{repo: repo}
	n.chain.Call(&node.wallet, "fake_wallet", key, sonicWei(1000))
	home := n.t.TempDir()
	require.NoError(n.t, os.Chmod(home, 0o700))
	node.env = append(append(append([]string{}, n.dockerEnv...), extra...), "SONIC_RPC="+n.chain.URL, signerEnv+"="+key, "HOME="+home, "XDG_CONFIG_HOME="+home)
	return node
}

func (n *bondedNetwork) writeProject(options bondedNetworkOptions) {
	defaults := bondedNetworkOptions{budget: "20 S", reward: "2 S", matches: 2, stakeMultiple: 9, visibility: "public", image: "alpine@sha256:" + strings.Repeat("a", 64)}
	if options.budget == "" {
		options.budget = defaults.budget
	}
	if options.reward == "" {
		options.reward = defaults.reward
	}
	if options.matches == 0 {
		options.matches = defaults.matches
	}
	if options.stakeMultiple == 0 {
		options.stakeMultiple = defaults.stakeMultiple
	}
	if options.visibility == "" {
		options.visibility = defaults.visibility
	}
	if options.image == "" {
		options.image = defaults.image
	}
	n.project.repo.WriteConfig(fmt.Sprintf(`{"logFormat":"json",
 "execution":{"timeouts":{"admission":"25s","task":"2m"},"decentralized":{
 "identityKeyEnv":"PROJECT_SEED","enabled":true,"tasks":true,"visibility":"%s","openMarket":true,
 "bonded":{"challengeProbability":"1","stakeMultiple":%d,"allowShallowPool":%t},
 "verification":{"requiredMatches":%d,"maximumMiners":%d},
 "artifactsRepository":"%s","artifactsVisibility":"%s",
 "sonic":{"chainId":%d,"rpcEnv":"SONIC_RPC","signerEnv":"PROJECT_SIGNER","marketplace":"%s"},
 "rewards":{"perTask":"%s","maximumPerRun":"%s","maximumGasPerRun":"1 S"}}},
 "runtime":{"type":"docker","image":"%s"},
 "scripts":{"report":"write-report"},
 "runOutputs":{"Report":["coverage"]},
 "mining":{"scripts":{"report":{"placement":"miner"}}},
 "spaces":{"libs":{"path":"packages"}}}`, options.visibility, options.stakeMultiple, options.allowShallowPool, options.matches, options.matches,
		bondedE2EArtifactsURL, options.visibility, bondedChainID, bondedMarketAddress, options.reward, options.budget, options.image))
}

// pool bonds the passive juror wallets and ages every bond past the dependable age.
func (n *bondedNetwork) pool(options bondedNetworkOptions) {
	wallets, bond := bondedE2EPoolWallets, int64(bondedE2EPoolBond)
	if options.poolWallets != 0 {
		wallets, bond = options.poolWallets, int64(options.poolBondTenths)
	}
	for i := range wallets {
		n.chain.Call(nil, "fake_bond", fmt.Sprintf("0x%040x", 0xb100+i), sonicTenths(bond))
	}
	n.chain.Call(nil, "fake_rewind", bondedE2EBondAgeSeconds)
}

// minerConfig is a miner of the project's public jobs; a juror lists its own empty repository so it never mines.
func (n *bondedNetwork) minerConfig(name, url string, isJuror bool) string {
	mirror := ""
	if _, ok := n.mirrors[name]; ok && n.sourceMirrors {
		mirror = fmt.Sprintf(`"sourceMirror":%q,`, bondedE2EMirrorURL(name))
	}
	return fmt.Sprintf(`{"logFormat":"json","miner":{"name":"%s","identityKeyEnv":"MINER_SEED","payoutWallet":"0x2222222222222222222222222222222222222222",
 "concurrency":1,"maxTryDuration":"5m","juror":%t,`+mirror+`
 "sonic":{"chainId":%d,"rpcEnv":"SONIC_RPC","signerEnv":"MINER_SIGNER","marketplace":"%s"},
 "economics":{"maximumGasPerAttempt":"0.05 S"},
 "repositories":{"allowPublic":true,"include":[{"url":"%s","artifactsRepository":"%s","projectKey":"%s"}]}}}`,
		name, isJuror, bondedChainID, bondedMarketAddress, url, bondedE2EArtifactsURL, n.projectIdentityKey)
}

// addMiner stakes a new miner wallet through dispat miner stake deposit; start serves it.
func (n *bondedNetwork) addMiner(name string, extra ...string) *bondedNode {
	repo := harness.New(n.t)
	repo.WorkFrom()
	_, seed := minerIdentity(n.t)
	node := n.node(repo, "MINER_SIGNER", append([]string{"MINER_SEED=" + seed}, extra...)...)
	repo.WriteConfig(n.minerConfig(name, bondedE2ESourceURL, false))
	n.ok(node, "miner", "stake", "deposit", "60 S")
	return node
}

// addJuror bonds a juror wallet through dispat miner stake deposit and juror bond, before the bonds are aged.
func (n *bondedNetwork) addJuror(name string, extra ...string) *bondedNode {
	repo := harness.New(n.t)
	repo.WorkFrom()
	own := n.t.TempDir()
	repo.Git("init", "-q", "--bare", own)
	_, seed := minerIdentity(n.t)
	url := "git@juror.invalid:" + name + "/idle.git"
	node := n.node(repo, "MINER_SIGNER", append([]string{"MINER_SEED=" + seed, "GIT_CONFIG_COUNT=" + strconv.Itoa(bondedE2EGitConfigCount+1),
		"GIT_CONFIG_KEY_" + strconv.Itoa(bondedE2EGitConfigCount) + "=url.file://" + own + ".insteadOf", "GIT_CONFIG_VALUE_" + strconv.Itoa(bondedE2EGitConfigCount) + "=" + url}, extra...)...)
	repo.WriteConfig(n.minerConfig(name, url, true))
	n.ok(node, "miner", "stake", "deposit", "20 S")
	n.ok(node, "miner", "juror", "bond", bondedE2EJurorBond)
	return node
}

func (n *bondedNetwork) run(node *bondedNode, args ...string) (int, string) {
	result := node.repo.CommandBinEnv(n.bin, node.env, args...)
	return result.Code, result.Stdout + result.Stderr
}

func (n *bondedNetwork) ok(node *bondedNode, args ...string) string {
	n.t.Helper()
	code, output := n.run(node, args...)
	require.Equal(n.t, 0, code, "%v: %s", args, output)
	return output
}

// start runs a dispat daemon or a long command of the node in the background; the test's end interrupts it.
func (n *bondedNetwork) start(node *bondedNode, args ...string) {
	n.startBinary(node, n.bin, args...)
}

// startBinary is start with another build of dispat.
func (n *bondedNetwork) startBinary(node *bondedNode, binary string, args ...string) {
	node.proc, node.output = node.repo.StartCommandBinEnv(binary, node.env, args...), ""
	n.t.Cleanup(func() {
		if node.proc != nil {
			n.stop(node)
		}
	})
}

// stop interrupts the node's background process and returns its result.
func (n *bondedNetwork) stop(node *bondedNode) harness.RunResult {
	node.proc.Signal(os.Interrupt)
	return n.wait(node)
}

// wait lets the node's background process end by itself and returns its result.
func (n *bondedNetwork) wait(node *bondedNode) harness.RunResult {
	result := node.proc.WaitFor(bondedE2EWait)
	node.proc, node.output = nil, result.Stdout+result.Stderr
	return result
}

func (n *bondedNetwork) logs(nodes ...*bondedNode) string {
	var all strings.Builder
	for _, node := range nodes {
		output := node.output
		if node.proc != nil {
			stdout, stderr := node.proc.CapturedOutput()
			output = stdout + stderr
		}
		lines := strings.Split(strings.TrimSpace(output), "\n")
		lines = lines[max(0, len(lines)-bondedE2ELogLines):]
		fmt.Fprintf(&all, "--- %s\n%s\n", node.wallet, strings.Join(lines, "\n"))
	}
	return all.String()
}

// eventually waits for the chain to reach a state, printing the nodes' logs when it does not.
func (n *bondedNetwork) eventually(what string, condition func() bool, nodes ...*bondedNode) {
	n.t.Helper()
	started := time.Now()
	defer func() { n.t.Logf("%s after %s", what, time.Since(started).Round(time.Millisecond)) }()
	deadline := time.Now().Add(bondedE2EWait)
	for !condition() {
		if time.Now().After(deadline) {
			n.t.Fatalf("%s did not happen:\n%s", what, n.logs(append(nodes, n.project)...))
		}
		time.Sleep(bondedE2EPoll)
	}
}

// job is the only job on the chain, once a client opened one.
func (n *bondedNetwork) job() string {
	var ids []string
	n.chain.Call(&ids, "fake_jobs")
	if len(ids) != 1 {
		return ""
	}
	return ids[0]
}

func (n *bondedNetwork) status(job string) int {
	var state struct{ Status int }
	n.chain.Call(&state, "fake_job", job)
	return state.Status
}

func (n *bondedNetwork) hasStatus(status int) func() bool {
	return func() bool {
		job := n.job()
		return job != "" && n.status(job) == status
	}
}

func (n *bondedNetwork) funds(wallet string) bondedFunds {
	var funds bondedFunds
	n.chain.Call(&funds, "fake_stake", wallet)
	return funds
}

// deliveries are the miners' outcome refs in the artifacts repository: the client can read nothing else.
func (n *bondedNetwork) deliveries() int {
	return strings.Count(n.project.repo.Git("ls-remote", n.artifacts), "/outcome/")
}

func (n *bondedNetwork) count(method string) int {
	count := 0
	for _, applied := range n.chain.Methods() {
		if applied == method {
			count++
		}
	}
	return count
}

func TestBondedRunDeliversOnlyAfterTheChallengeWindowIsFinalized(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{})
	first, second := n.addMiner("alpha"), n.addMiner("beta")
	n.start(first, "miner")
	n.start(second, "miner")
	n.start(n.project, "run", "report", "--since", "all", "--package", "api")
	n.eventually("both miners disclose", n.hasStatus(bondedStatusChallengeable), first, second)
	job := n.job()
	time.Sleep(time.Second)
	require.Zero(t, n.deliveries(), "no miner delivers before the payout is final")
	require.NoFileExists(t, n.project.repo.Path("coverage/api.out"))
	require.Zero(t, n.count("market.finalize"))
	n.chain.Call(nil, "fake_rewind", bondedClaimSeconds)
	result := n.wait(n.project)
	require.Equal(t, 0, result.Code, "%s%s\n%s", result.Stdout, result.Stderr, n.logs(first, second))
	require.Equal(t, bondedStatusAccepted, n.status(job))
	require.Equal(t, 1, n.count("market.finalize"))
	data, err := os.ReadFile(n.project.repo.Path("coverage/api.out"))
	require.NoError(t, err)
	require.Equal(t, bondedE2EReport, string(data))
	for _, miner := range []*bondedNode{first, second} {
		require.NotEqual(t, "0x0", n.funds(miner.wallet).EscrowCredits, "each miner is paid its share")
		require.Equal(t, "0x0", n.funds(miner.wallet).Locked, "and its stake is unlocked")
	}
}

const (
	bondedE2EBadReport = "REPORT_TEXT=not what the task writes"
	bondedPhaseSeeding = 1
	bondedPhaseVoting  = 3
	bondedPhaseRuled   = 4
	bondedAppealSeats  = 11
	bondedFirstSeats   = 5
	bondedE2EMinePause = 300 * time.Millisecond
)

type bondedCase struct {
	Phase, Round                     int
	VotingSeconds                    int64
	IsUpheld, IsSettled, HasMajority bool
}

func (n *bondedNetwork) caseOf(job string) bondedCase {
	var current bondedCase
	n.chain.Call(&current, "fake_case", job)
	return current
}

func (n *bondedNetwork) inPhase(job string, round, phase int) func() bool {
	return func() bool {
		current := n.caseOf(job)
		return current.Round == round && current.Phase == phase
	}
}

// mining keeps blocks coming while a duty loop waits for a seed block, as a live chain does.
func (n *bondedNetwork) mining(condition func() bool) func() bool {
	last := time.Now()
	return func() bool {
		if time.Since(last) > bondedE2EMinePause {
			n.chain.Call(nil, "fake_mine", 1)
			last = time.Now()
		}
		return condition()
	}
}

func (n *bondedNetwork) methodCount(method string, count int) func() bool {
	return func() bool { return n.count(method) >= count }
}

// juryRound waits for the daemons to seed the round and claim its seats, then has them vote through the
// commit and reveal windows until the round is ruled or ends; seats is how many seats the daemons fill. Every
// wallet the chain seated votes once: a first-round juror may hold appeal seats with its other tickets, so the
// windows close only after each of them committed and revealed.
func (n *bondedNetwork) juryRound(job string, round, seats int, nodes ...*bondedNode) {
	n.t.Helper()
	claimed := n.count("jury.claimSeat")
	n.eventually(fmt.Sprintf("round %d seeds", round), n.mining(func() bool { return n.caseOf(job).Phase > bondedPhaseSeeding }), nodes...)
	if seats > 0 {
		n.eventually(fmt.Sprintf("round %d seats claimed", round), n.methodCount("jury.claimSeat", claimed+seats), nodes...)
	}
	var jurors []string
	n.chain.Call(&jurors, "fake_jurors", job, round)
	voters := len(jurors)
	if seats > 0 {
		require.NotZero(n.t, voters, "round %d seats its claimants", round)
	}
	committed := n.count("jury.commitVote")
	n.chain.Call(nil, "fake_rewind", bondedClaimSeconds)
	if seats == 0 {
		n.eventually(fmt.Sprintf("round %d ends unseated", round), func() bool { return n.caseOf(job).Phase != bondedPhaseClaiming }, nodes...)
		return
	}
	n.eventually(fmt.Sprintf("round %d votes committed", round), n.methodCount("jury.commitVote", committed+voters), nodes...)
	revealed := n.count("jury.revealVote")
	n.chain.Call(nil, "fake_rewind", n.caseOf(job).VotingSeconds+1)
	n.eventually(fmt.Sprintf("round %d votes revealed", round), n.methodCount("jury.revealVote", revealed+voters), nodes...)
	n.chain.Call(nil, "fake_rewind", bondedRevealSeconds)
	n.eventually(fmt.Sprintf("round %d ruled", round), func() bool {
		current := n.caseOf(job)
		return current.Round > round || current.Phase >= bondedPhaseRuled
	}, nodes...)
}

func TestBondedRunChallengeConvictsWrongMinersThroughTheDaemons(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{})
	first, second := n.addMiner("alpha", bondedE2EBadReport), n.addMiner("beta", bondedE2EBadReport)
	juror := n.addJuror("juror-a")
	n.chain.Call(nil, "fake_rewind", bondedE2EBondAgeSeconds)
	for _, node := range []*bondedNode{first, second, juror} {
		n.start(node, "miner")
	}
	n.start(n.project, "run", "report", "--since", "all", "--package", "api")
	daemons := []*bondedNode{first, second, juror}
	n.eventually("the client's sample challenges the paid digest", n.hasStatus(bondedStatusDisputed), daemons...)
	job := n.job()
	result := n.wait(n.project)
	require.Equal(t, 1, result.Code, "a challenged payout fails the task: %s", n.logs(daemons...))
	n.start(n.project, "marketplace", "duty")
	n.juryRound(job, 0, bondedFirstSeats, daemons...)
	require.False(t, n.caseOf(job).IsUpheld, "the juror's re-execution convicts the paid digest")
	n.eventually("the convicted miners appeal from their reserve", func() bool { return n.caseOf(job).Round == 1 }, daemons...)
	n.juryRound(job, 1, 0, daemons...)
	n.chain.Call(nil, "fake_rewind", bondedAppealSeconds)
	n.eventually("the case resolves", func() bool { return n.status(job) == bondedStatusCancelled }, daemons...)
	require.Zero(t, n.deliveries(), "a convicted digest is never delivered")
	require.NoFileExists(t, n.project.repo.Path("coverage/api.out"))
	for _, miner := range []*bondedNode{first, second} {
		funds := n.funds(miner.wallet)
		require.Equal(t, "0x0", funds.Locked, "the convicted lock is slashed, not held")
		require.Equal(t, "0x0", funds.EscrowCredits, "and no share is paid")
	}
	n.eventually("the client's duty refunds the escrow", func() bool { return n.funds(n.project.wallet).EscrowCredits == sonicWei(2) }, daemons...)
	require.Equal(t, sonicTenths(5), n.funds(n.project.wallet).Credits, "and the jury repays the challenge bond")
}

// holdings is a wallet's free stake and credits together.
func (n *bondedNetwork) holdings(wallet string) *big.Int {
	funds := n.funds(wallet)
	total := new(big.Int)
	for _, amount := range []string{funds.Free, funds.Credits, funds.EscrowCredits} {
		value, ok := new(big.Int).SetString(strings.TrimPrefix(amount, "0x"), 16)
		require.True(n.t, ok, amount)
		total.Add(total, value)
	}
	return total
}

// kill ends the node's background process at once, as a crash does: no deferred step runs.
func (n *bondedNetwork) kill(node *bondedNode) {
	result := node.proc.KillForDiagnostic(bondedE2EStopLimit)
	node.proc, node.output = nil, result.Stdout+result.Stderr
}

// silenceSecond runs a job whose second miner commits and then cannot reveal; the client crashes after the
// commitments, so only the daemons and the client's duty move the job on.
func (n *bondedNetwork) silenceSecond(first, second *bondedNode, more ...*bondedNode) string {
	n.t.Helper()
	n.chain.Call(nil, "fake_failFrom", "market.reveal", second.wallet)
	daemons := append([]*bondedNode{first, second}, more...)
	for _, node := range daemons {
		n.start(node, "miner")
	}
	n.start(n.project, "run", "report", "--since", "all", "--package", "api")
	n.eventually("the first miner reveals", n.methodCount("market.reveal", 1), daemons...)
	job := n.job()
	n.kill(n.project)
	n.start(n.project, "marketplace", "duty")
	n.chain.Call(nil, "fake_rewind", bondedDisclosureWindowSeconds)
	n.eventually("the silence rule ends the job", func() bool {
		status := n.status(job)
		return status == bondedStatusSilenced || status == bondedStatusDisputed
	}, daemons...)
	return job
}

const bondedDisclosureWindowSeconds = 15*60 + 1

func TestBondedSilentMinerRefundsTheSponsorsAtOnceAndPaysTheDiscloserAfterTheWindow(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{})
	first, second := n.addMiner("alpha"), n.addMiner("beta")
	job := n.silenceSecond(first, second)
	n.eventually("the client's duty refunds the sponsors at once", func() bool { return n.funds(n.project.wallet).EscrowCredits == sonicWei(2) }, first, second)
	require.Equal(t, 1, n.count("escrow.refund"), "exactly once, however many passes the duty makes")
	require.Equal(t, "0x0", n.funds(first.wallet).Credits, "the discloser's compensation waits for the window")
	time.Sleep(time.Second)
	require.Equal(t, 1, n.count("escrow.refund"))
	n.chain.Call(nil, "fake_rewind", bondedClaimSeconds)
	n.eventually("the window's end pays the discloser", func() bool { return n.funds(first.wallet).Credits != "0x0" }, first, second)
	require.Equal(t, bondedStatusExpired, n.status(job))
	require.Zero(t, n.count("jury.open"), "an honest silence opens no case")
	require.Zero(t, n.deliveries(), "a silenced job delivers nothing")
}

func TestBondedSilentMinerChallengesAWrongDiscloserThroughItsDutyAndWins(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{})
	first, second := n.addMiner("alpha", bondedE2EBadReport), n.addMiner("beta")
	juror := n.addJuror("juror-a")
	n.chain.Call(nil, "fake_rewind", bondedE2EBondAgeSeconds)
	job := n.silenceSecond(first, second, juror)
	daemons := []*bondedNode{first, second, juror}
	n.eventually("the silent miner challenges the wrong disclosure", func() bool { return n.status(job) == bondedStatusDisputed }, daemons...)
	n.eventually("the client's duty refunds the sponsors while the case is open", func() bool { return n.funds(n.project.wallet).EscrowCredits == sonicWei(2) }, daemons...)
	n.juryRound(job, 0, bondedFirstSeats, daemons...)
	require.False(t, n.caseOf(job).IsUpheld, "the juror's re-execution convicts the discloser's digest")
	n.eventually("the wrong discloser, whose double run agreed, appeals", func() bool { return n.caseOf(job).Round == 1 }, daemons...)
	n.juryRound(job, 1, 0, daemons...)
	n.chain.Call(nil, "fake_rewind", bondedAppealSeconds)
	n.eventually("the case resolves", func() bool { return n.caseOf(job).IsSettled }, daemons...)
	require.Equal(t, "0x0", n.funds(first.wallet).Locked)
	require.Equal(t, 1, n.holdings(second.wallet).Cmp(n.holdings(first.wallet)), "the challenger ends richer than the wrong discloser it convicted")
	require.Equal(t, -1, n.holdings(first.wallet).Cmp(new(big.Int).Mul(big.NewInt(60), big.NewInt(1e18))), "the wrong discloser lost part of its 60 S stake")
	require.Equal(t, sonicWei(2), n.funds(n.project.wallet).EscrowCredits, "the sponsors were refunded once")
	require.Zero(t, n.deliveries())
}

// disputedRun runs the job to its challenge by the client's sample with the given daemons serving.
func (n *bondedNetwork) disputedRun(daemons ...*bondedNode) string {
	n.t.Helper()
	for _, node := range daemons {
		n.start(node, "miner")
	}
	n.start(n.project, "run", "report", "--since", "all", "--package", "api")
	n.eventually("the client's sample challenges the paid digest", n.hasStatus(bondedStatusDisputed), daemons...)
	result := n.wait(n.project)
	require.Equal(n.t, 1, result.Code, "a challenged payout fails the task: %s", n.logs(daemons...))
	return n.job()
}

// appealJurors bond two more juror wallets, whose daemons start only once the first jury sits, so the appeal finds
// fourteen tickets no first-round juror holds.
func (n *bondedNetwork) appealJurors(extra ...string) []*bondedNode {
	return []*bondedNode{n.addJuror("juror-b", extra...), n.addJuror("juror-c", extra...)}
}

func TestBondedRunFalseChallengeIsUpheldTwiceAfterTheClientAppealsFromItsReserve(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{})
	n.project.env = append(n.project.env, bondedE2EBadReport)
	first, second := n.addMiner("alpha"), n.addMiner("beta")
	juror := n.addJuror("juror-a")
	appeal := n.appealJurors()
	n.chain.Call(nil, "fake_rewind", bondedE2EBondAgeSeconds)
	daemons := []*bondedNode{first, second, juror}
	job := n.disputedRun(daemons...)
	n.start(n.project, "marketplace", "duty")
	n.juryRound(job, 0, bondedFirstSeats, daemons...)
	require.True(t, n.caseOf(job).IsUpheld, "the juror's re-execution matches the miners")
	n.eventually("the client's duty appeals the upheld digest its sample disputes", func() bool { return n.caseOf(job).Round == 1 }, daemons...)
	for _, node := range appeal {
		n.start(node, "miner")
	}
	daemons = append(daemons, appeal...)
	n.juryRound(job, 1, bondedAppealSeats, daemons...)
	require.True(t, n.caseOf(job).IsUpheld, "the appeal jury upholds the paid digest again")
	n.eventually("the miners' duty delivers the paid artifacts", func() bool { return n.deliveries() > 0 }, daemons...)
	require.Equal(t, bondedStatusAccepted, n.status(job))
	for _, miner := range []*bondedNode{first, second} {
		require.NotEqual(t, "0x0", n.funds(miner.wallet).EscrowCredits, "each miner is paid its share")
	}
	require.Equal(t, "0x0", n.funds(n.project.wallet).Credits, "the client lost its challenge and appeal bonds")
	require.Equal(t, 1, n.count("jury.appeal"), "one appeal, however many duty passes")
}

func TestBondedRunConvictedHonestMinersAppealFromTheirReserveAndWin(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{})
	n.project.env = append(n.project.env, bondedE2EBadReport)
	first, second := n.addMiner("alpha"), n.addMiner("beta")
	juror := n.addJuror("juror-a", bondedE2EBadReport)
	appeal := n.appealJurors()
	n.chain.Call(nil, "fake_rewind", bondedE2EBondAgeSeconds)
	daemons := []*bondedNode{first, second, juror}
	job := n.disputedRun(daemons...)
	n.start(n.project, "marketplace", "duty")
	n.juryRound(job, 0, bondedFirstSeats, daemons...)
	require.False(t, n.caseOf(job).IsUpheld, "a juror that runs what the client runs convicts")
	// The first-round juror's other tickets may sit in the appeal, and its vote would join the two the round
	// below waits for: the clock would then move on before both appeal jurors revealed, and an appeal changes
	// the first ruling only by a strict majority of its eleven seats. Its duty ends with its round.
	n.stop(juror)
	daemons = []*bondedNode{first, second}
	n.eventually("the miners appeal the conviction of their reproduced result", func() bool { return n.caseOf(job).Round == 1 }, daemons...)
	for _, node := range appeal {
		n.start(node, "miner")
	}
	daemons = append(daemons, appeal...)
	n.juryRound(job, 1, bondedAppealSeats, daemons...)
	require.True(t, n.caseOf(job).IsUpheld, "the appeal jury overturns the conviction: %+v\n%s", n.caseOf(job), n.logs(daemons...))
	n.eventually("the miners' duty delivers the paid artifacts", func() bool { return n.deliveries() > 0 }, daemons...)
	require.Equal(t, bondedStatusAccepted, n.status(job))
	for _, miner := range []*bondedNode{first, second} {
		require.NotEqual(t, "0x0", n.funds(miner.wallet).EscrowCredits, "each miner is paid its share")
	}
	require.Equal(t, 1, n.count("jury.appeal"), "the second miner's duty finds the appeal made")
}

// TestBondedMinersMirrorTheSourceSoAWithholdingClientCannotHangTheAppeal is C3 of the R5 economics review (its
// N4): a client challenges the honest result and then withholds its repository. The miners pushed the source they
// ran to their own mirrors and announce them with the offer; the jurors fetch the commit the offer names from
// there, the first round's juror convicts as the client wants, and the appeal jurors re-execute and overturn it
// instead of voting NO_INPUTS and leaving the conviction in force.
func TestBondedMinersMirrorTheSourceSoAWithholdingClientCannotHangTheAppeal(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{sourceMirrors: true})
	n.project.env = append(n.project.env, bondedE2EBadReport)
	first, second := n.addMiner(bondedE2EFirstMiner), n.addMiner(bondedE2ESecondMiner)
	juror := n.addJuror("juror-a", bondedE2EBadReport)
	appeal := n.appealJurors()
	n.chain.Call(nil, "fake_rewind", bondedE2EBondAgeSeconds)
	daemons := []*bondedNode{first, second, juror}
	job := n.disputedRun(daemons...)
	for name, mirror := range n.mirrors {
		require.Contains(t, n.project.repo.Git("--git-dir="+mirror, "for-each-ref"), "refs/dispat/sources/"+job, "miner %s mirrored the source", name)
	}
	require.NoError(t, os.RemoveAll(n.source), "the client withholds its repository")
	n.start(n.project, "marketplace", "duty")
	n.juryRound(job, 0, bondedFirstSeats, daemons...)
	require.False(t, n.caseOf(job).IsUpheld, "the client's juror convicts")
	n.eventually("the miners appeal", func() bool { return n.caseOf(job).Round == 1 }, daemons...)
	for _, node := range appeal {
		n.start(node, "miner")
	}
	daemons = append(daemons, appeal...)
	n.juryRound(job, 1, bondedAppealSeats, daemons...)
	require.True(t, n.caseOf(job).IsUpheld, "the appeal jury re-executes from the mirrors and overturns the conviction")
	require.Contains(t, n.output(appeal[0]), `"sourceMirrors":2`)
	require.NotContains(t, n.output(appeal[0]), "voting NO_INPUTS")
	n.eventually("the miners' duty delivers the paid artifacts", func() bool { return n.deliveries() > 0 }, daemons...)
}

func TestBondedRunDisagreeingMinersEscalateToTheJury(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{})
	first, second := n.addMiner("alpha"), n.addMiner("beta", bondedE2EBadReport)
	juror := n.addJuror("juror-a")
	n.chain.Call(nil, "fake_rewind", bondedE2EBondAgeSeconds)
	daemons := []*bondedNode{first, second, juror}
	for _, node := range daemons {
		n.start(node, "miner")
	}
	n.start(n.project, "run", "report", "--since", "all", "--package", "api")
	n.eventually("the disagreement goes to the jury", n.hasStatus(bondedStatusDisputed), daemons...)
	job := n.job()
	result := n.wait(n.project)
	require.Equal(t, 1, result.Code)
	require.Contains(t, result.Stdout+result.Stderr, "independent miner results disagree")
	n.start(n.project, "marketplace", "duty")
	n.juryRound(job, 0, bondedFirstSeats, daemons...)
	require.True(t, n.caseOf(job).HasMajority)
	n.chain.Call(nil, "fake_rewind", bondedAppealSeconds)
	n.eventually("the case resolves", func() bool { return n.caseOf(job).IsSettled }, daemons...)
	require.Equal(t, 1, n.holdings(first.wallet).Cmp(n.holdings(second.wallet)), "the miner the jury agrees with ends richer")
	require.Equal(t, "0x0", n.funds(second.wallet).Locked)
}

// seedsRescheduleAndLapse has one loop alone keep a disputed job's seed alive: a seed block past the hash horizon is
// rescheduled, and a day without a drawable block lapses the round, which upholds the paid digest.
func (n *bondedNetwork) seedsRescheduleAndLapse(job string, loop *bondedNode, args ...string) {
	n.t.Helper()
	require.Equal(n.t, bondedPhaseSeeding, n.caseOf(job).Phase)
	n.chain.Call(nil, "fake_mine", bondedPastHorizonBlocks)
	draws := n.count("jury.draw")
	n.start(loop, args...)
	n.eventually("the loop reschedules the stale seed block", n.methodCount("jury.draw", draws+1), loop)
	require.Equal(n.t, bondedPhaseSeeding, n.caseOf(job).Phase, "a rescheduled round still seeds")
	n.chain.Call(nil, "fake_rewind", bondedSeedSeconds)
	n.eventually("the loop lapses the round a day later", func() bool { return n.caseOf(job).Phase == bondedPhaseFinal }, loop)
	require.True(n.t, n.caseOf(job).IsUpheld, "a lapsed challenge leaves the paid digest standing")
	require.Contains(n.t, n.stop(loop).Stdout, `"step":"lapse"`)
}

const bondedPastHorizonBlocks = 300

func TestBondedClientDutyReschedulesAndLapsesTheSeedAlone(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{})
	n.project.env = append(n.project.env, bondedE2EBadReport)
	first, second := n.addMiner("alpha"), n.addMiner("beta")
	job := n.disputedRun(first, second)
	n.stop(first)
	n.stop(second)
	n.seedsRescheduleAndLapse(job, n.project, "marketplace", "duty")
}

func TestBondedMinerDutyReschedulesAndLapsesTheSeedAlone(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{})
	n.project.env = append(n.project.env, bondedE2EBadReport)
	first, second := n.addMiner("alpha"), n.addMiner("beta")
	job := n.disputedRun(first, second)
	n.stop(first)
	n.stop(second)
	n.seedsRescheduleAndLapse(job, first, "miner")
}

func TestBondedJurorDutyReschedulesAndLapsesTheSeedAlone(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{})
	n.project.env = append(n.project.env, bondedE2EBadReport)
	first, second := n.addMiner("alpha"), n.addMiner("beta")
	juror := n.addJuror("juror-a")
	n.chain.Call(nil, "fake_rewind", bondedE2EBondAgeSeconds)
	job := n.disputedRun(first, second)
	n.stop(first)
	n.stop(second)
	n.seedsRescheduleAndLapse(job, juror, "miner")
}

func TestBondedEscalationNobodySeedsLapsesNeutralAndRefundsTheSponsors(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{})
	first, second := n.addMiner("alpha"), n.addMiner("beta", bondedE2EBadReport)
	daemons := []*bondedNode{first, second}
	for _, node := range daemons {
		n.start(node, "miner")
	}
	n.start(n.project, "run", "report", "--since", "all", "--package", "api")
	n.eventually("the disagreement goes to the jury", n.hasStatus(bondedStatusDisputed), daemons...)
	job := n.job()
	require.Equal(t, 1, n.wait(n.project).Code)
	n.start(n.project, "marketplace", "duty")
	n.chain.Call(nil, "fake_rewind", bondedSeedSeconds)
	n.eventually("the unseeded escalation lapses", func() bool { return n.caseOf(job).Phase == bondedPhaseFinal }, daemons...)
	require.False(t, n.caseOf(job).HasMajority, "a lapsed escalation decides nothing")
	n.eventually("the job ends and the duty refunds the sponsors", func() bool { return n.funds(n.project.wallet).EscrowCredits == sonicWei(2) }, daemons...)
	require.Zero(t, n.deliveries())
}

func TestBondedAppealNobodySeedsLapsesAndTheFirstRulingStands(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{})
	n.project.env = append(n.project.env, bondedE2EBadReport)
	first, second := n.addMiner("alpha"), n.addMiner("beta")
	juror := n.addJuror("juror-a")
	n.chain.Call(nil, "fake_rewind", bondedE2EBondAgeSeconds)
	daemons := []*bondedNode{first, second, juror}
	job := n.disputedRun(daemons...)
	n.start(n.project, "marketplace", "duty")
	n.juryRound(job, 0, bondedFirstSeats, daemons...)
	n.eventually("the client's duty appeals", func() bool { return n.caseOf(job).Round == 1 }, daemons...)
	n.chain.Call(nil, "fake_rewind", bondedSeedSeconds)
	n.eventually("the unseeded appeal lapses", func() bool { return n.caseOf(job).Phase == bondedPhaseFinal }, daemons...)
	require.True(t, n.caseOf(job).IsUpheld, "the first ruling stands")
	n.eventually("the miners' duty delivers the upheld result", func() bool { return n.deliveries() > 0 }, daemons...)
	require.Equal(t, bondedStatusAccepted, n.status(job))
	require.Equal(t, "0x0", n.funds(n.project.wallet).Credits, "the appellant's bond is lost")
}

func TestBondedMinerRestartedWithAnOpenJobStillDeliversWithoutASecondCommit(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{})
	first, second := n.addMiner("alpha"), n.addMiner("beta")
	n.start(first, "miner")
	n.start(second, "miner")
	n.start(n.project, "run", "report", "--since", "all", "--package", "api")
	n.eventually("both miners disclose", n.hasStatus(bondedStatusChallengeable), first, second)
	job := n.job()
	n.eventually("the first miner holds its artifacts", func() bool { return strings.Contains(n.logs(first), "bonded artifacts held") })
	n.kill(first)
	n.stop(second)
	n.start(first, "miner")
	time.Sleep(time.Second)
	require.Equal(t, 2, n.count("market.commitResult"), "a restarted miner does not commit again")
	require.Zero(t, n.deliveries(), "nor deliver before the payout is final")
	n.chain.Call(nil, "fake_rewind", bondedClaimSeconds)
	result := n.wait(n.project)
	require.Equal(t, 0, result.Code, "the restarted miner's journal delivers the held result: %s", n.logs(first))
	require.Equal(t, bondedStatusAccepted, n.status(job))
	data, err := os.ReadFile(n.project.repo.Path("coverage/api.out"))
	require.NoError(t, err)
	require.Equal(t, bondedE2EReport, string(data), "the only running miner delivered it")
}

func TestBondedJurorRestartedMidVoteRevealsItsJournaledVoteOnce(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{})
	first, second := n.addMiner("alpha", bondedE2EBadReport), n.addMiner("beta", bondedE2EBadReport)
	juror := n.addJuror("juror-a")
	n.chain.Call(nil, "fake_rewind", bondedE2EBondAgeSeconds)
	daemons := []*bondedNode{first, second, juror}
	job := n.disputedRun(daemons...)
	n.start(n.project, "marketplace", "duty")
	n.eventually("the juror seats", n.mining(n.methodCount("jury.claimSeat", bondedFirstSeats)), daemons...)
	// The node mines the commit but answers no receipt for it, so the juror is killed with its commit still
	// journaled as its pending transaction: the restarted juror must go on to reveal all the same.
	n.chain.Call(nil, "fake_withholdReceipts", "jury.commitVote")
	n.chain.Call(nil, "fake_rewind", bondedClaimSeconds)
	n.eventually("the juror commits", n.methodCount("jury.commitVote", 1), daemons...)
	n.kill(juror)
	n.chain.Call(nil, "fake_releaseReceipts")
	n.start(juror, "miner")
	n.chain.Call(nil, "fake_rewind", n.caseOf(job).VotingSeconds+1)
	n.eventually("the restarted juror reveals", n.methodCount("jury.revealVote", 1), daemons...)
	n.chain.Call(nil, "fake_rewind", bondedRevealSeconds)
	n.eventually("the round is ruled", func() bool { return n.caseOf(job).Phase >= bondedPhaseRuled || n.caseOf(job).Round > 0 }, daemons...)
	require.Equal(t, 1, n.count("jury.commitVote"), "no second vote after the restart")
	require.Equal(t, 1, n.count("jury.revealVote"))
	require.True(t, n.caseOf(job).Round > 0 || !n.caseOf(job).IsUpheld, "the revealed vote convicts: its salt survived the restart")
}

func TestBondedClientDutyRestartedMidCaseAppealsAndChallengesOnce(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{})
	n.project.env = append(n.project.env, bondedE2EBadReport)
	first, second := n.addMiner("alpha"), n.addMiner("beta")
	juror := n.addJuror("juror-a")
	n.chain.Call(nil, "fake_rewind", bondedE2EBondAgeSeconds)
	daemons := []*bondedNode{first, second, juror}
	job := n.disputedRun(daemons...)
	n.start(n.project, "marketplace", "duty")
	n.juryRound(job, 0, bondedFirstSeats, daemons...)
	n.eventually("the client's duty appeals", func() bool { return n.caseOf(job).Round == 1 }, daemons...)
	n.kill(n.project)
	n.start(n.project, "marketplace", "duty")
	time.Sleep(time.Second)
	n.stop(n.project)
	n.start(n.project, "marketplace", "duty")
	time.Sleep(time.Second)
	require.Equal(t, 1, n.count("market.challenge"), "no second challenge after restarts")
	require.Equal(t, 1, n.count("jury.appeal"), "no second appeal after restarts")
	require.Equal(t, 1, n.caseOf(job).Round)
}

// TestBondedRunEndingWithACaseOnItsJobWarnsToKeepTheDutyRunning is G3: a third wallet challenges the run's
// payout, so `dispat run` ends unpaid; before it exits it warns, for that job, that `marketplace duty` must keep
// running and until when. A duty killed before it drew and started again picks the job up from the journal and
// records the seed alone.
func TestBondedRunEndingWithACaseOnItsJobWarnsToKeepTheDutyRunning(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{})
	first, second := n.addMiner("alpha"), n.addMiner("beta")
	watcher := n.addJuror("watcher")
	n.start(first, "miner")
	n.start(second, "miner")
	n.start(n.project, "run", "report", "--since", "all", "--package", "api")
	n.eventually("both miners disclose", n.hasStatus(bondedStatusChallengeable), first, second, n.project)
	n.kill(first)
	n.kill(second)
	job := n.job()
	n.ok(watcher, "miner", "case", "challenge", job)
	result := n.wait(n.project)
	require.NotEqual(t, 0, result.Code, "the payout was not made")
	output := result.Stdout + result.Stderr
	require.Contains(t, output, "bonded job "+job+" has an open jury case: keep `dispat marketplace duty` running from this project with the same signer until at least ")
	require.Contains(t, output, "and then until `dispat marketplace case status "+job+"` shows the job final")
	require.Contains(t, output, `"level":"warn"`)
	n.start(n.project, "marketplace", "duty")
	time.Sleep(time.Second)
	n.kill(n.project)
	require.Zero(t, n.count("jury.draw"), "the seed block is not mined yet")
	n.start(n.project, "marketplace", "duty")
	n.eventually("the restarted duty records the seed alone", n.mining(func() bool { return n.caseOf(job).Phase > bondedPhaseSeeding }), n.project)
	require.Equal(t, 1, n.count("jury.draw"))
	n.kill(n.project)
}

// runRefused runs the project's task and requires it to fail naming text, with no job opened on the chain.
func (n *bondedNetwork) runRefused(text string) {
	n.t.Helper()
	code, output := n.run(n.project, "run", "report", "--since", "all", "--package", "api")
	require.NotEqual(n.t, 0, code, output)
	require.Contains(n.t, output, text)
	require.Empty(n.t, n.jobIDs(), "nothing is opened")
}

func (n *bondedNetwork) jobIDs() []string {
	var ids []string
	n.chain.Call(&ids, "fake_jobs")
	return ids
}

func TestBondedRunRefusesWorkTheOpenMarketCannotCarry(t *testing.T) {
	for _, refusal := range []struct {
		name    string
		options bondedNetworkOptions
		text    string
	}{
		{"reward below 2 S", bondedNetworkOptions{reward: "1 S"}, "a bonded job's reward is 1 S, below the marketplace's 2 S floor"},
		{"trio below stake multiple 5", bondedNetworkOptions{matches: 3, stakeMultiple: 4}, "bonded.stakeMultiple must be at least 5 for a three-miner quorum"},
		{"budget below reward and 16 fees", bondedNetworkOptions{budget: "3.5 S"}, "a bonded run budget (rewards.maximumPerRun) must cover the rewards"},
		{"private visibility", bondedNetworkOptions{visibility: "private"}, "openMarket runs bonded jobs that jurors must re-execute, so it needs public visibility"},
		{"pool below the chain's gate", bondedNetworkOptions{poolWallets: 1, poolBondTenths: 77}, "the juror pool's capacity is exhausted (ShallowPool): open bonded jobs reserve 0 S of the 7.7 S"},
		{"pool below 64 dependable tickets", bondedNetworkOptions{poolWallets: 14, poolBondTenths: 33}, "the juror pool for this job holds 42 dependable seat-equivalents"},
	} {
		t.Run(refusal.name, func(t *testing.T) {
			n := newBondedNetwork(t, refusal.options)
			n.runRefused(refusal.text)
		})
	}
}

func TestBondedShallowPoolIsOfferedWithAllowShallowPoolAndRefusedByAMinerWithoutIt(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{poolWallets: 14, poolBondTenths: 33, allowShallowPool: true})
	miner := n.addMiner("alpha")
	n.start(miner, "miner")
	n.start(n.project, "run", "report", "--since", "all", "--package", "api")
	refusal := "the juror pool for this job holds 42 dependable seat-equivalents"
	n.eventually("the miner applies its own 64-ticket rule", func() bool { return strings.Contains(n.logs(miner), refusal) }, miner)
	require.Len(t, n.jobIDs(), 1, "allowShallowPool opens the job on 42 tickets")
	require.Contains(t, n.logs(n.project), "bonded job on a shallow juror pool", "and says what it risks")
	require.Zero(t, n.count("market.claim"), "a miner without allowShallowJuryPool does not claim it")
}

func TestBondedRunAndMinersRefuseAFailingDeployment(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{})
	n.chain.Call(nil, "fake_rewire", "stake.jury", "0x0000000000000000000000000000000000000bad")
	n.runRefused("fails its deployment check")
}

func TestBondedMinerWithoutAnAppealReserveIsRefusedAtAdmission(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{})
	poor := n.addMiner("alpha")
	n.chain.Call(nil, "fake_setBalance", poor.wallet, sonicTenths(10))
	n.start(poor, "miner")
	n.start(n.project, "run", "report", "--since", "all", "--package", "api")
	n.eventually("the miner refuses the job", func() bool { return strings.Contains(n.logs(poor), "keeps an appeal bond per open bonded job") }, poor)
	require.NotEqual(t, 0, n.wait(n.project).Code)
	require.Zero(t, n.count("market.claim"), "the miner claimed nothing")
}

func TestBondedModeRefusedBuildRefusesTheRunTheDutyAndBondedJobs(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{})
	miner := n.addMiner("alpha")
	refused := harness.BuildVariant(t, harness.BondedRefusedLDFlag)
	for _, args := range [][]string{{"run", "report", "--since", "all", "--package", "api"}, {"marketplace", "duty"}} {
		result := n.project.repo.CommandBinEnv(refused, n.project.env, args...)
		require.NotEqual(t, 0, result.Code, args)
		require.Contains(t, result.Stdout+result.Stderr, bondedRefusedText, args)
	}
	require.Empty(t, n.jobIDs())
	n.startBinary(miner, refused, "miner")
	n.start(n.project, "run", "report", "--since", "all", "--package", "api")
	n.eventually("a miner of a refused build refuses the bonded job", func() bool { return strings.Contains(n.logs(miner), bondedRefusedText) }, miner)
	require.Zero(t, n.count("market.claim"))
}

// TestBondedFirstRoundJurorSeatsTheAppealOnlyWithItsOtherTickets: DispatJury bars from an appeal the tickets that
// sat in the first round, not the wallet, so the first round's juror claims appeal seats with its other tickets.
func TestBondedFirstRoundJurorSeatsTheAppealOnlyWithItsOtherTickets(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{})
	n.project.env = append(n.project.env, bondedE2EBadReport)
	first, second := n.addMiner("alpha"), n.addMiner("beta")
	juror := n.addJuror("juror-a")
	n.chain.Call(nil, "fake_rewind", bondedE2EBondAgeSeconds)
	daemons := []*bondedNode{first, second, juror}
	job := n.disputedRun(daemons...)
	n.start(n.project, "marketplace", "duty")
	n.juryRound(job, 0, bondedFirstSeats, daemons...)
	n.stop(juror)
	sat := claimedTickets(n.logs(juror), "claimed a jury seat")
	require.NotEmpty(t, sat, "the juror sat in the first round")
	n.eventually("the client's appeal is drawn", n.mining(n.inPhase(job, 1, bondedPhaseClaiming)), daemons...)
	claimed := n.count("jury.claimSeat")
	output := n.ok(juror, "miner", "case", "claim-seat", job)
	appeal := claimedTickets(output, "jury seats claimed")
	require.NotEmpty(t, appeal, output)
	for _, ticket := range appeal {
		require.NotContains(t, sat, ticket, "a ticket that sat in the first round stays out of the appeal")
	}
	require.Equal(t, claimed+len(appeal), n.count("jury.claimSeat"))
}

// claimedTickets reads the tickets of the JSON log lines with the given message: one "ticket" each, or a
// "tickets" list.
func claimedTickets(logs, message string) []uint64 {
	var tickets []uint64
	for _, line := range strings.Split(logs, "\n") {
		var entry struct {
			Message string   `json:"message"`
			Ticket  *uint64  `json:"ticket"`
			Tickets []uint64 `json:"tickets"`
		}
		if json.Unmarshal([]byte(line), &entry) != nil || entry.Message != message {
			continue
		}
		if entry.Ticket != nil {
			tickets = append(tickets, *entry.Ticket)
		}
		tickets = append(tickets, entry.Tickets...)
	}
	return tickets
}

// TestBondedRunWaitsForTheJurorPoolsCapacity: five open 2 S jobs of the project reserve 88 S of the 92.4 S pool
// (DispatJury.admit at full funding), so `dispat run` refuses a sixth in words and opens nothing; once one of them
// ends through `marketplace refund`, its reservation is released and the run opens its job.
func TestBondedRunWaitsForTheJurorPoolsCapacity(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{})
	var placed []string
	for i := range bondedE2EReservedJobs {
		id := fmt.Sprintf("0x%064x", 0x5e00+i)
		n.chain.Call(nil, "fake_openJob", map[string]any{"ID": id, "Client": n.project.wallet, "Reward": sonicWei(2)})
		placed = append(placed, id)
	}
	code, output := n.run(n.project, "run", "report", "--since", "all", "--package", "api")
	require.NotEqual(t, 0, code, output)
	require.Contains(t, output, "the juror pool's capacity is exhausted (ShallowPool): open bonded jobs reserve 88 S of the 92.4 S")
	require.Contains(t, output, "the pool must hold 8.8 times the rewards of all open bonded jobs")
	require.Len(t, n.jobIDs(), bondedE2EReservedJobs, "nothing is opened")
	n.chain.Call(nil, "fake_rewind", bondedE2EPlacedJobSeconds)
	n.ok(n.project, "marketplace", "refund", placed[0])
	n.start(n.project, "run", "report", "--since", "all", "--package", "api")
	n.eventually("the run opens its job once a reservation is released", func() bool { return len(n.jobIDs()) == bondedE2EReservedJobs+1 })
	n.kill(n.project)
}

func TestBondedMinerRestartedWithAnOpenJobStillCountsItsAppealReserve(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{})
	first, second := n.addMiner("alpha"), n.addMiner("beta")
	n.chain.Call(nil, "fake_setBalance", first.wallet, sonicTenths(15))
	n.start(first, "miner")
	n.start(second, "miner")
	n.start(n.project, "run", "report", "--since", "all", "--package", "api")
	n.eventually("both miners disclose", n.hasStatus(bondedStatusChallengeable), first, second)
	n.kill(n.project)
	n.kill(first)
	n.start(first, "miner")
	n.start(n.project, "run", "report", "--since", "all", "--package", "api")
	refusal := "keeps an appeal bond per open bonded job in its wallet, 2.2 S for 2 jobs with this one"
	n.eventually("the restarted miner counts the held job's reserve", func() bool { return strings.Contains(n.logs(first), refusal) }, first)
	require.NotContains(t, n.logs(first), "miner started task", "the restarted miner takes no job it cannot appeal")
}

// TestBondedMinersCapOneClientsRewardsByTheDependablePoolUntilTheWindowEnds: the default pool passes every pool
// check for a 2 S job, but its 92.4 S of dependable bond, divided by 32, holds only one of the client's jobs per
// miner: both miners refuse the second run's job with the numbers, and take the client's work again once the first
// job is final and 40 days old.
func TestBondedMinersCapOneClientsRewardsByTheDependablePoolUntilTheWindowEnds(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{})
	first, second := n.addMiner("alpha"), n.addMiner("beta")
	n.start(first, "miner")
	n.start(second, "miner")
	n.start(n.project, "run", "report", "--since", "all", "--package", "api")
	n.eventually("both miners disclose", n.hasStatus(bondedStatusChallengeable), first, second)
	n.kill(n.project)
	n.start(n.project, "run", "report", "--since", "all", "--package", "api")
	refusal := "would hold 4 S of rewards within 40 days with this job of 2 S: the juror pool's dependable bond of 92.4 S divided by economics.clientExposureMultiple 32 allows 2.8875 S"
	n.eventually("both miners refuse the client's second job", func() bool {
		return strings.Contains(n.logs(first), refusal) && strings.Contains(n.logs(second), refusal)
	}, first, second)
	require.Equal(t, 2, n.count("market.commitResult"), "only the first job's commitments")
	n.kill(n.project)
	n.chain.Call(nil, "fake_rewind", bondedE2EExposureWindowSeconds)
	final := "journaled job final, its record removed"
	n.eventually("the miners finalize the first job", func() bool {
		return strings.Contains(n.logs(first), final) && strings.Contains(n.logs(second), final)
	}, first, second)
	n.start(n.project, "run", "report", "--since", "all", "--package", "api")
	n.eventually("the miners take the client's work again", n.methodCount("market.commitResult", 4), first, second)
	n.kill(n.project)
}

// TestBondedJurorSeedsAndClaimsASecondCaseWhileItsFirstReexecutionRuns: a juror re-executes beside its duty loop,
// so a slow run of one case does not hold back the seed or the claims of the next. The pool holds both jobs'
// reservations (DispatJury.admit: 17.6 S each of 152.9 S) and, at 32 times, both jobs' 4 S of the miners'
// exposure to the client.
func TestBondedJurorSeedsAndClaimsASecondCaseWhileItsFirstReexecutionRuns(t *testing.T) {
	n := newBondedNetwork(t, bondedNetworkOptions{poolWallets: bondedE2EPoolWallets, poolBondTenths: bondedE2EDeepPoolBond})
	n.project.env = append(n.project.env, bondedE2EBadReport)
	slow := filepath.Join(t.TempDir(), "slow")
	require.NoError(t, os.WriteFile(slow, nil, 0o600))
	first, second := n.addMiner("alpha"), n.addMiner("beta")
	juror := n.addJuror("juror-a", "SLOW_FLAG="+slow)
	n.chain.Call(nil, "fake_rewind", bondedE2EBondAgeSeconds)
	daemons := []*bondedNode{first, second, juror}
	job := n.disputedRun(daemons...)
	n.eventually("the first round seeds", n.mining(func() bool { return n.caseOf(job).Phase > bondedPhaseSeeding }), daemons...)
	n.eventually("the juror claims its first seats", n.methodCount("jury.claimSeat", bondedFirstSeats), daemons...)
	n.chain.Call(nil, "fake_rewind", bondedClaimSeconds)
	n.eventually("the jury is seated and the juror starts its slow re-execution", func() bool {
		return n.caseOf(job).Phase == bondedPhaseVoting && strings.Contains(n.output(juror), "re-executing a disputed bonded job")
	}, daemons...)
	started := time.Now()
	n.start(n.project, "run", "report", "--since", "all", "--package", "api")
	n.eventually("the second run is challenged", func() bool {
		ids := n.jobIDs()
		return len(ids) == 2 && n.status(ids[0]) == bondedStatusDisputed && n.status(ids[1]) == bondedStatusDisputed
	}, daemons...)
	n.eventually("the busy juror seeds and claims the second case", n.mining(n.methodCount("jury.claimSeat", bondedFirstSeats+1)), daemons...)
	require.Less(t, time.Since(started), bondedE2ESlowRunSeconds*time.Second, "within the first case's re-execution")
	require.Zero(t, n.count("jury.commitVote"), "the first case's vote waits for its run")
}

// output is what the node's running process printed so far.
func (n *bondedNetwork) output(node *bondedNode) string {
	stdout, stderr := node.proc.CapturedOutput()
	return stdout + stderr
}
