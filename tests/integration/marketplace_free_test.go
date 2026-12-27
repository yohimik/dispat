// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	freeReport = "from a free miner"
	// freeDissent is what a miner that disagrees with the quorum reports.
	freeDissent = "from a dissenting miner"
	// freeTaskTimeout bounds each assignment; a killed miner's run fails once it passes.
	freeTaskTimeout = "30s"
	// freeJournalPath is where a Sonic signer's journal would live under a node's configuration folder.
	freeJournalPath = "dispat/sonic"
	// freeAssigned and freeStarted are the info lines of a task taken, on the first node and on the miner.
	freeAssigned = "assigned miner"
	freeStarted  = "miner started task"
	// freeRoundDecision and freeOfferDecision are the debug lines that say no transaction is sent.
	freeRoundDecision = "free task for pinned miners runs over Git alone: no Sonic job is opened and no transaction is sent"
	freeOfferDecision = "free offer carries no Sonic job: this miner sends no transaction for it"
	freeUnpaidRefusal = "miner does not accept unpaid assignments"
	freeDisagreement  = "independent miner results disagree"
	freeReplacement   = "replacing a miner that returned no usable result"
)

// freeNetwork is a project and pinned miners that use the marketplace with a reward of zero and no wallet. A fake
// chain runs beside them and counts every request. A node reads the endpoint only through a sonic block, so a node
// without one cannot reach it; the miner that also serves Sonic projects shows what a node with one does.
type freeNetwork struct {
	*bondedNetwork
	identities map[string]pinnedIdentity
	// homes are the configuration folders of the nodes, where a Sonic journal would be written.
	homes []string
	// seeds are the identity seeds no log may carry.
	seeds []string
}

type freeNetworkOptions struct {
	matches, maximum int
	miners           []string
}

// newFreeNetwork builds the project and the identities of its pinned miners. For a TinyGo build it returns nil,
// after it requires that build's refusal to serve as a miner: the scenario after it does not apply.
func newFreeNetwork(t *testing.T, options freeNetworkOptions) *freeNetwork {
	t.Helper()
	if os.Getuid() <= 0 {
		t.Skip("requires non-root POSIX Docker client")
	}
	repo, env := runtimeDockerFixture(t)
	script, err := os.ReadFile(repo.Path("bin/docker"))
	require.NoError(t, err)
	reported := strings.Replace(string(script), `printf 'from verified miner'`, `printf '%s' "${REPORT_TEXT:-`+freeReport+`}"`, 1)
	// A node whose SLOW_FLAG file exists runs its task until the miner is killed.
	reported = strings.Replace(reported, `   echo "container ran"; exit`, `   while [ -n "${SLOW_FLAG:-}" ] && [ -e "$SLOW_FLAG" ]; do sleep 1; done
   echo "container ran"; exit`, 1)
	reported = strings.Replace(reported, " image|pull) exit 0 ;;", " image|pull|rm) exit 0 ;;", 1)
	require.NoError(t, os.WriteFile(repo.Path("bin/docker"), []byte(reported), 0o755))
	bin, _ := harness.Build(t)
	n := &freeNetwork{bondedNetwork: &bondedNetwork{t: t, chain: harness.StartFakeSonic(t), bin: bin}, identities: map[string]pinnedIdentity{}}
	n.source, n.artifacts = repo.AddBareRemote(), t.TempDir()
	repo.Git("init", "-q", "--bare", n.artifacts)
	n.dockerEnv = append(env, "GIT_ALLOW_PROTOCOL=file", "GIT_CONFIG_COUNT=2",
		"GIT_CONFIG_KEY_0=url.file://"+n.source+".insteadOf", "GIT_CONFIG_VALUE_0="+bondedE2ESourceURL,
		"GIT_CONFIG_KEY_1=url.file://"+n.artifacts+".insteadOf", "GIT_CONFIG_VALUE_1="+bondedE2EArtifactsURL)
	public, seed := minerIdentity(t)
	n.projectIdentityKey = public
	n.project = n.node(repo, "PROJECT_SEED="+seed)
	var pinned []string
	for _, name := range options.miners {
		public, seed := minerIdentity(t)
		n.identities[name] = pinnedIdentity{name: name, public: public, seed: seed}
		pinned = append(pinned, fmt.Sprintf("%q:%q", name, public))
	}
	repo.WriteConfig(fmt.Sprintf(`{"logFormat":"json","logLevel":"debug",
 "execution":{"timeouts":{"admission":"25s","task":"%s"},"decentralized":{
 "identityKeyEnv":"PROJECT_SEED","enabled":true,"tasks":true,"visibility":"private","minReputation":0,
 "minerKeys":{%s},
 "verification":{"requiredMatches":%d,"maximumMiners":%d},
 "artifactsRepository":"%s","artifactsVisibility":"private"}},
 "runtime":{"type":"docker","image":"alpine@sha256:%s"},
 "scripts":{"report":"write-report"},
 "runOutputs":{"Report":["coverage"]},
 "mining":{"scripts":{"report":{"placement":"miner"}}},
 "spaces":{"libs":{"path":"packages"}}}`, freeTaskTimeout, strings.Join(pinned, ","), options.matches, options.maximum,
		bondedE2EArtifactsURL, strings.Repeat("a", 64)))
	repo.Commit("feat(api,app): introduce packages")
	repo.Git("push", "origin", "HEAD:refs/heads/main")
	repo.Git("remote", "set-url", "origin", bondedE2ESourceURL)
	if harness.IsTinyGo() {
		n.requireMinerRefusedByTinyGo(options.miners[0])
		return nil
	}
	return n
}

// requireMinerRefusedByTinyGo requires that a TinyGo build refuses to serve free work as the pinned miner name,
// without a transaction, a read of the chain, a journal or a seed in its output.
func (n *freeNetwork) requireMinerRefusedByTinyGo(name string) {
	n.t.Helper()
	miner := n.addMiner(name, true)
	refused := miner.repo.StartCommandEnv(miner.env, "miner").WaitFor(tinyGoMinerRefusalWait)
	require.NotZero(n.t, refused.Code)
	output := refused.Stdout + refused.Stderr
	require.Contains(n.t, output, tinyGoMinerWorkspaceRefusal)
	n.requireNoChain(output)
}

// node gives a repository an environment with the chain's endpoint and no wallet key.
func (n *freeNetwork) node(repo *harness.Repo, extra ...string) *bondedNode {
	home := n.t.TempDir()
	require.NoError(n.t, os.Chmod(home, 0o700))
	n.homes = append(n.homes, home)
	for _, variable := range extra {
		if seed, ok := strings.CutPrefix(variable, "PROJECT_SEED="); ok {
			n.seeds = append(n.seeds, seed)
		}
		if seed, ok := strings.CutPrefix(variable, "MINER_SEED="); ok {
			n.seeds = append(n.seeds, seed)
		}
	}
	env := append(append(append([]string{}, n.dockerEnv...), extra...), "SONIC_RPC="+n.chain.URL, "HOME="+home, "XDG_CONFIG_HOME="+home)
	return &bondedNode{repo: repo, env: env}
}

// addMiner is a pinned miner daemon's repository; isFreeAllowed writes allowUnpaid: true for the project.
func (n *freeNetwork) addMiner(name string, isFreeAllowed bool, extra ...string) *bondedNode {
	identity, ok := n.identities[name]
	require.True(n.t, ok, name)
	repo := harness.New(n.t)
	repo.WorkFrom()
	node := n.node(repo, append([]string{"MINER_SEED=" + identity.seed}, extra...)...)
	allow := ""
	if isFreeAllowed {
		allow = `,"allowUnpaid":true`
	}
	repo.WriteConfig(fmt.Sprintf(`{"logFormat":"json","logLevel":"debug","miner":{"name":"%s","identityKeyEnv":"MINER_SEED","concurrency":1,"maxTryDuration":"5m",
 "repositories":{"include":[{"url":"%s","artifactsRepository":"%s","projectKey":"%s"%s}]}}}`,
		name, bondedE2ESourceURL, bondedE2EArtifactsURL, n.projectIdentityKey, allow))
	return node
}

// addSonicMiner is a pinned miner that also serves paid Sonic projects: it has a sonic block, economics and a
// funded signer key, and allows unpaid work for this project.
func (n *freeNetwork) addSonicMiner(name string) *bondedNode {
	identity, ok := n.identities[name]
	require.True(n.t, ok, name)
	repo := harness.New(n.t)
	repo.WorkFrom()
	signer := bondedKey(n.t)
	var wallet string
	n.chain.Call(&wallet, "fake_wallet", signer, sonicWei(1000))
	n.seeds = append(n.seeds, strings.TrimPrefix(signer, "0x"))
	node := n.node(repo, "MINER_SEED="+identity.seed, "MINER_SIGNER="+signer)
	repo.WriteConfig(fmt.Sprintf(`{"logFormat":"json","logLevel":"debug","miner":{"name":"%s","identityKeyEnv":"MINER_SEED","payoutWallet":"%s",
 "concurrency":1,"maxTryDuration":"5m","sonic":%s,"economics":{"maximumGasPerAttempt":"0.05 S"},
 "repositories":{"include":[{"url":"%s","artifactsRepository":"%s","projectKey":"%s","allowUnpaid":true}]}}}`,
		name, wallet, pinnedSonicBlock("MINER_SIGNER"), bondedE2ESourceURL, bondedE2EArtifactsURL, n.projectIdentityKey))
	return node
}

// requests is how many client requests the fake chain has answered.
func (n *freeNetwork) requests() int64 {
	var requests int64
	n.chain.Call(&requests, "fake_requests")
	return requests
}

// output is what a node's running or last process printed.
func (n *freeNetwork) output(node *bondedNode) string {
	if node.proc == nil {
		return node.output
	}
	stdout, stderr := node.proc.CapturedOutput()
	return stdout + stderr
}

// runReport runs the project's report task and returns its exit code and output.
func (n *freeNetwork) runReport() (int, string) {
	return n.run(n.project, "run", "report", "--since", "all", "--package", "api")
}

// installed is the report the first node installed from the miners.
func (n *freeNetwork) installed() string {
	data, err := os.ReadFile(n.project.repo.Path("coverage/api.out"))
	require.NoError(n.t, err)
	return string(data)
}

// requireNoChain proves that no node used the chain: no transaction, no read, no journal, and no seed in a log.
func (n *freeNetwork) requireNoChain(outputs ...string) {
	n.t.Helper()
	require.Empty(n.t, n.chain.Methods(), "no party sent a transaction")
	var requests int64
	n.chain.Call(&requests, "fake_requests")
	require.Zero(n.t, requests, "no party read the chain")
	for _, home := range n.homes {
		require.NoDirExists(n.t, filepath.Join(home, freeJournalPath), "no party keeps a Sonic journal")
	}
	for _, output := range outputs {
		require.NotContains(n.t, output, `"message":"Sonic network"`)
		for _, seed := range n.seeds {
			require.NotContains(n.t, output, seed)
		}
	}
}

// freeLines are the JSON log lines of output with message, decoded.
func freeLines(output, message string) []map[string]any {
	var lines []map[string]any
	for _, line := range strings.Split(output, "\n") {
		var fields map[string]any
		if json.Unmarshal([]byte(strings.TrimSpace(line)), &fields) != nil || fields["message"] != message {
			continue
		}
		lines = append(lines, fields)
	}
	return lines
}

// requireFreeAtInfo checks that each line with message says at info that the task is free.
func requireFreeAtInfo(t *testing.T, output, message string, count int) {
	t.Helper()
	lines := freeLines(output, message)
	require.Len(t, lines, count, output)
	for _, fields := range lines {
		require.Equal(t, "info", fields["level"])
		require.Equal(t, true, fields["free"])
	}
}

func TestFreeRunHandsATaskToAPinnedMinerWithoutAWalletOrAChain(t *testing.T) {
	n := newFreeNetwork(t, freeNetworkOptions{matches: 1, maximum: 1, miners: []string{"alpha", "beta"}})
	if n == nil {
		return
	}
	willing, unwilling := n.addMiner("alpha", true), n.addMiner("beta", false)
	n.start(unwilling, "miner")
	n.start(n.project, "run", "report", "--since", "all", "--package", "api")
	n.eventually("the miner without allowUnpaid refuses the free offer", func() bool {
		return strings.Contains(n.output(unwilling), freeUnpaidRefusal)
	}, unwilling)
	n.start(willing, "miner")
	result := n.wait(n.project)
	output := result.Stdout + result.Stderr
	require.Equal(t, 0, result.Code, "%s\n%s", output, n.logs(willing, unwilling))
	require.Equal(t, freeReport, n.installed())
	willingOutput, unwillingOutput := n.output(willing), n.output(unwilling)
	require.Empty(t, freeLines(unwillingOutput, freeStarted), "free work is refused unless the miner allows it")
	requireFreeAtInfo(t, output, freeAssigned, 1)
	requireFreeAtInfo(t, willingOutput, freeStarted, 1)
	require.Len(t, freeLines(output, freeRoundDecision), 1, "the first node says at debug that it sends no transaction")
	require.NotEmpty(t, freeLines(willingOutput, freeOfferDecision), "and so does the miner")
	n.requireNoChain(output, willingOutput, unwillingOutput)
}

func TestFreeQuorumOfPinnedMinersAgreesWithoutAChain(t *testing.T) {
	for _, tc := range []struct {
		name             string
		matches, maximum int
		miners           []string
	}{
		{"two of two", 2, 2, []string{"alpha", "beta"}},
		{"three of three", 3, 3, []string{"alpha", "beta", "gamma"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := newFreeNetwork(t, freeNetworkOptions{matches: tc.matches, maximum: tc.maximum, miners: tc.miners})
			if n == nil {
				return
			}
			var miners []*bondedNode
			for _, name := range tc.miners {
				miner := n.addMiner(name, true)
				n.start(miner, "miner")
				miners = append(miners, miner)
			}
			code, output := n.runReport()
			require.Equal(t, 0, code, "%s\n%s", output, n.logs(miners...))
			require.Equal(t, freeReport, n.installed())
			requireFreeAtInfo(t, output, freeAssigned, tc.matches)
			outputs := []string{output}
			for _, miner := range miners {
				requireFreeAtInfo(t, n.output(miner), freeStarted, 1)
				outputs = append(outputs, n.output(miner))
			}
			n.requireNoChain(outputs...)
		})
	}
}

func TestFreeQuorumAdmitsAThirdMinerWhenTheFirstTwoDisagree(t *testing.T) {
	n := newFreeNetwork(t, freeNetworkOptions{matches: 2, maximum: 3, miners: []string{"alpha", "beta", "gamma"}})
	if n == nil {
		return
	}
	dissenter, agreeing, third := n.addMiner("alpha", true, "REPORT_TEXT="+freeDissent), n.addMiner("beta", true), n.addMiner("gamma", true)
	n.start(dissenter, "miner")
	n.start(agreeing, "miner")
	n.start(n.project, "run", "report", "--since", "all", "--package", "api")
	n.eventually("the first two results disagree", func() bool {
		return len(freeLines(n.output(n.project), freeDisagreement)) == 1
	}, dissenter, agreeing)
	n.start(third, "miner")
	result := n.wait(n.project)
	require.Equal(t, 0, result.Code, "%s%s\n%s", result.Stdout, result.Stderr, n.logs(dissenter, agreeing, third))
	require.Equal(t, freeReport, n.installed(), "the matching pair decides, not the first admitted miner")
	output := result.Stdout + result.Stderr
	requireFreeAtInfo(t, output, freeAssigned, 3)
	n.requireNoChain(output, n.output(dissenter), n.output(agreeing), n.output(third))
}

func TestFreeMinerKilledDuringItsTaskLeavesNothingToRecover(t *testing.T) {
	n := newFreeNetwork(t, freeNetworkOptions{matches: 1, maximum: 1, miners: []string{"alpha"}})
	if n == nil {
		return
	}
	slow := filepath.Join(t.TempDir(), "slow")
	require.NoError(t, os.WriteFile(slow, nil, 0o600))
	miner := n.addMiner("alpha", true, "SLOW_FLAG="+slow)
	n.start(miner, "miner")
	n.start(n.project, "run", "report", "--since", "all", "--package", "api")
	n.eventually("the miner starts the free task", func() bool {
		return len(freeLines(n.output(miner), freeStarted)) == 1
	}, miner)
	n.kill(miner)
	killed := miner.output
	require.NoError(t, os.Remove(slow))
	n.start(miner, "miner")
	failed := n.wait(n.project)
	require.NotEqual(t, 0, failed.Code, "the killed miner's assignment passes its deadline: %s%s", failed.Stdout, failed.Stderr)
	failure := failed.Stdout + failed.Stderr
	require.Contains(t, failure, "miner alpha (key "+n.identities["alpha"].public[:8]+") sent no usable result for assignment ", "the error names the miner")
	require.Contains(t, failure, "its assignment deadline passed; 0 of 1 required results arrived", "and the deadline that passed")
	require.NotContains(t, failure, `"error":"context deadline exceeded"`)
	code, output := n.runReport()
	require.Equal(t, 0, code, "the restarted miner serves the next run: %s\n%s", output, n.logs(miner))
	require.Equal(t, freeReport, n.installed())
	n.requireNoChain(failed.Stdout+failed.Stderr, output, killed, n.output(miner))
}

func TestFreeQuorumReplacesASilentMinerWithTheNextProposal(t *testing.T) {
	n := newFreeNetwork(t, freeNetworkOptions{matches: 2, maximum: 3, miners: []string{"alpha", "beta", "gamma"}})
	if n == nil {
		return
	}
	// alpha's task runs until its assignment's deadline stops it: it never returns a result.
	slow := filepath.Join(t.TempDir(), "slow")
	require.NoError(t, os.WriteFile(slow, nil, 0o600))
	silent, answering, third := n.addMiner("alpha", true, "SLOW_FLAG="+slow), n.addMiner("beta", true), n.addMiner("gamma", true)
	n.start(silent, "miner")
	n.start(answering, "miner")
	n.start(n.project, "run", "report", "--since", "all", "--package", "api")
	n.eventually("both seats are assigned", func() bool {
		return len(freeLines(n.output(n.project), freeAssigned)) == 2
	}, silent, answering)
	n.start(third, "miner")
	result := n.wait(n.project)
	output := result.Stdout + result.Stderr
	require.Equal(t, 0, result.Code, "%s\n%s", output, n.logs(silent, answering, third))
	require.Equal(t, freeReport, n.installed(), "the two miners that answered decide")
	replaced := freeLines(output, freeReplacement)
	require.Len(t, replaced, 1, output)
	require.Equal(t, "alpha", replaced[0]["miner"], "the silent miner gives up its seat")
	require.Equal(t, "warn", replaced[0]["level"])
	requireFreeAtInfo(t, output, freeAssigned, 3)
	requireFreeAtInfo(t, n.output(third), freeStarted, 1)
	n.requireNoChain(output, n.output(silent), n.output(answering), n.output(third))
}

// TestFreeTaskSendsNothingFromAMinerThatAlsoServesSonic gives a free task to a miner configured for paid work too:
// it reads the chain when it starts, and the free task adds no request, no transaction and no journal.
func TestFreeTaskSendsNothingFromAMinerThatAlsoServesSonic(t *testing.T) {
	n := newFreeNetwork(t, freeNetworkOptions{matches: 1, maximum: 1, miners: []string{"alpha"}})
	if n == nil {
		return
	}
	miner := n.addSonicMiner("alpha")
	n.start(miner, "miner")
	startup, unchanged := int64(0), 0
	n.eventually("the miner's start-up reads end", func() bool {
		requests := n.requests()
		if requests == 0 || requests != startup {
			startup, unchanged = requests, 0
			return false
		}
		unchanged++
		return unchanged >= 20 && len(freeLines(n.output(miner), "miner started")) == 1
	}, miner)
	t.Logf("the miner sent %d requests at start-up", startup)
	code, output := n.runReport()
	require.Equal(t, 0, code, "%s\n%s", output, n.logs(miner))
	require.Equal(t, freeReport, n.installed())
	minerOutput := n.output(miner)
	requireFreeAtInfo(t, minerOutput, freeStarted, 1)
	require.NotEmpty(t, freeLines(minerOutput, freeOfferDecision), "the miner says it sends no transaction")
	require.Equal(t, startup, n.requests(), "the free task adds no chain request")
	require.Empty(t, n.chain.Methods(), "nobody sent a transaction")
	for _, home := range n.homes {
		require.NoDirExists(t, filepath.Join(home, freeJournalPath), "no party keeps a Sonic journal")
	}
	for _, text := range []string{output, minerOutput} {
		for _, seed := range n.seeds {
			require.NotContains(t, text, seed)
		}
	}
}
