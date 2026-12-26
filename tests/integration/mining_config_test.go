// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

func TestMiningConfigurationAndSpendingAuthority(t *testing.T) {
	r := harness.New(t)
	r.WorkFrom()
	r.SeedPackage("packages", "api")
	const project = `{
  "runtime":{"type":"os"},
  "scripts":{"verify":"echo command-started"},
  "spaces":{"libs":{"path":"packages","mining":{"timeout":"30m"},"packages":{"api":{"mining":{"placement":"local"}}}}},
  "execution":{"decentralized":{
   "enabled":true,"tasks":true,"visibility":"private","minReputation":1,
   "identityKeyEnv":"PROJECT_IDENTITY","minerKeys":{"alpha":"%s","beta":"%s"},
   "artifactsRepository":"git@example.org:acme/artifacts.git","artifactsVisibility":"private",
   "verification":{"mode":"quorum","requiredMatches":2,"maximumMiners":2},
   "pools":{"prod":{"minimumCPU":"400%%","minimumMemory":"4GB","minReputation":10,
    "platforms":["linux/amd64"],"allowedMiners":["alpha","beta"]}},
   "scheduling":{"strategy":"balanced","fallback":"fail","maxConcurrentMiners":3,"maxConcurrentAssignments":4},
   "sonic":{"chainId":14601,"rpcEnv":"RPC","signerEnv":"PROJECT_SIGNER","marketplace":"0x1111111111111111111111111111111111111111"},
   "rewards":{"perTask":"10 S","maximumPerRun":"200 S","maximumGasPerRun":"4 S","maximumCommission":"35%%"}
  }},
  "mining":{"pool":"prod","scripts":{"verify":{"reward":"5 S","verification":"quorum","shards":{"count":2}}}},
  "miner":{
   "name":"alpha","identityKeyEnv":"MINER_IDENTITY","signerEnv":"MINER_SIGNER",
   "payoutWallet":"0x2222222222222222222222222222222222222222",
   "sonic":{"chainId":14601,"rpcEnv":"RPC","marketplace":"0x1111111111111111111111111111111111111111"},
   "repositories":{"include":[{"url":"ssh://git@example.org/acme/private.git",
    "projectKey":"%s","artifactsRepository":"git@example.org:acme/artifacts.git","maxTryDuration":"20m","minimumReward":"1 S"}]},
   "concurrency":2,"maxTryDuration":"1h","resources":{"cpu":"800%%","memory":"32GB","storage":"200GB"},
   "isolation":{"runtime":"docker","network":"disabled","cpu":"200%%","memory":"4GiB"},
   "economics":{"minimumReward":"1 S","minimumRewardPerHour":"3 S/h","maximumGasPerAttempt":"0.1 S","minimumProjectReputation":1}
  }
 }`
	key := func(b byte) string {
		return base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat(string(b), 32)))
	}
	valid := fmt.Sprintf(project, key('a'), key('b'), key('p'))
	r.WriteConfig(valid)
	success := r.Command("exec", "verify")
	require.Equal(t, 0, success.Code, success.Stderr)
	require.Contains(t, success.Stdout, "command-started")
	for _, bad := range []struct{ from, to string }{
		{`"minimumCPU":"400%"`, `"visibility":"invalid"`},
		{`"minimumCPU":"400%"`, `"minimumCompletedJobs":-1`},
		{`"pools":{"prod"`, `"pools":{"invalid..pool"`},
		{`"pool":"prod"`, `"miners":["unknown"]`},
		{`"pool":"prod"`, `"minReputation":-1`},
		{`"maximumPerRun":"200 S"`, `"maximumPerRun":"bad"`},
		{"MINER_SIGNER", "!"},
		{`"artifactsRepository":"git@example.org:acme/artifacts.git","maxTryDuration"`, `"artifactsRepository":"http://unauthorized","maxTryDuration"`},
		{"400%", "4"}, {"4GB", "-1GB"}, {"4GB", "500000000000000000GB"}, {"4GB", "4.25GB"},
		{"4GiB", "64GiB"}, {"200GB", "200"}, {"200%", "2000%"}, {"20m", "20"}, {"1h", "1"}, {"30m", "-30s"},
		{"1h", "0s"}, {"30m", "1.5s"}, {"1h", "9999999999999999999999h"}, {"1 S", "-1 S"},
		{"3 S/h", "3 S"}, {"0.1 S", "0.1 USD"}, {"35%", "34%"}, {"35%", "101%"}, {"35%", "35"},
		{"200 S", "9 S"}, {"5 S", "500 S"}, {"5 S", "0.000000000000000001 S"}, {"5 S", "1.0000000000000000001 S"},
		{"4 S", "0 S"}, {"PROJECT_SIGNER", "NOT A VARIABLE"}, {"PROJECT_IDENTITY", "!invalid"}, {"MINER_IDENTITY", "!invalid"},
		{"0x1111111111111111111111111111111111111111", "0x01"}, {"0x2222222222222222222222222222222222222222", "0x0000000000000000000000000000000000000000"},
		{"14601", "0"}, {"linux/amd64", "amd64"}, {"private\"", "untrusted\""},
		{`"minReputation":1`, `"minReputation":101`}, {`"minReputation":10`, `"minReputation":-1`},
		{`"minimumProjectReputation":1`, `"minimumProjectReputation":-1`},
		{`"requiredMatches":2`, `"requiredMatches":0`}, {`"maximumMiners":2`, `"maximumMiners":4`},
		{`"maximumMiners":2`, `"maximumMiners":1`}, {`"requiredMatches":2`, `"requiredMatches":1`},
		{`"mode":"quorum"`, `"mode":"single"`}, {`"mode":"quorum"`, `"mode":"unknown"`},
		{`"verification":"quorum"`, `"verification":"other"`}, {`"pool":"prod"`, `"pool":"absent"`},
		{"balanced", "unknown"}, {`"fallback":"fail"`, `"fallback":"other"`},
		{`"maxConcurrentMiners":3`, `"maxConcurrentMiners":1`}, {`"concurrency":2`, `"concurrency":false`},
		{`"count":2`, `"count":1025`}, {`"count":2`, `"count":0`},
		{`"placement":"local"`, `"placement":"unknown"`}, {`"placement":"local"`, `"sonic":{"chainId":146}`},
		{`"reward":"5 S"`, `"stages":{"test":{"reward":"0 S"}}`}, {`"timeout":"30m"`, `"timeout":"0"`},
		{"alpha\",\"beta", "alpha\",\"ALPHA"}, {"alpha\",\"beta", "alpha\",\"unknown"},
		{key('a'), "bad-key"}, {key('a'), key('b')}, {key('p'), "bad-project"},
		{"git@example.org:acme/artifacts.git", "http://example.org/acme/artifacts.git"},
		{"ssh://git@example.org/acme/private.git", "https://secret:never-display@example.org/acme/private.git"},
		{"ssh://git@example.org/acme/private.git", "file:///tmp/private.git"},
		{`"artifactsVisibility":"private"`, `"artifactsVisibility":"public"`},
		{`"artifactsVisibility":"private"`, `"artifactsVisibility":"other"`},
		{`"visibility":"private"`, `"visibility":"public"`},
		{`"name":"alpha"`, `"name":"alpha..invalid"`},
		{`"network":"disabled"`, `"network":"host"`},
		{`"path":"packages"`, `"path":"packages","miner":{"name":"other"}`},
		{`"enabled":true,"tasks":true`, `"enabled":true,"openMarket":true,"tasks":true`},
	} {
		require.Contains(t, valid, bad.from)
		r.WriteConfig(strings.Replace(valid, bad.from, bad.to, 1))
		result := r.Command("exec", "verify")
		require.NotZero(t, result.Code, "%s -> %s", bad.from, bad.to)
		require.NotContains(t, result.Stdout, "command-started")
		require.NotContains(t, result.Stdout+result.Stderr, "never-display")
	}

	// Release mining publishes what miners return: pinned private miners may run it, one public miner may not.
	pinnedRelease := strings.Replace(valid, `"enabled":true,"tasks":true`, `"enabled":true,"tasks":true,"releases":true`, 1)
	r.WriteConfig(pinnedRelease)
	pinned := r.Command("exec", "verify")
	require.Equal(t, 0, pinned.Code, pinned.Stderr)
	single := strings.NewReplacer(`"visibility":"private"`, `"visibility":"public"`, `"artifactsVisibility":"private"`, `"artifactsVisibility":"public"`,
		`"mode":"quorum","requiredMatches":2,"maximumMiners":2`, `"mode":"single","requiredMatches":1,"maximumMiners":1`).Replace(pinnedRelease)
	r.WriteConfig(single)
	refused := r.Command("exec", "verify")
	require.NotZero(t, refused.Code)
	require.Contains(t, refused.Stdout+refused.Stderr, "release mining publishes what miners return: set visibility private with minerKeys, or verification quorum with requiredMatches of at least 2")
	require.NotContains(t, refused.Stdout, "command-started")

	// A package inherits the placement and can narrow it for a named script.
	r.WriteConfig(strings.Replace(valid, `"placement":"local"`, `"enabled":true,"placement":"local","pool":"prod","miners":["alpha","beta"],"reward":"1 S","timeout":"30s","minReputation":1,"verification":"quorum","shards":{"count":2},"scripts":{"VERIFY":{"timeout":"2m"},"another":{"reward":"0 S"}}`, 1))
	r.Commit("feat(api): exercise local placement")
	local := r.Command("run", "verify", "--since", "all")
	require.Equal(t, 0, local.Code, local.Stderr)
	// Read-only lookups and estimates do not require a key or a gas budget.
	for _, policy := range []string{
		`"execution":{"decentralized":{"rewards":{"perTask":"1 S"}}}`,
		`"miner":{"sonic":{"chainId":14601,"rpcEnv":"RPC","marketplace":"0x1111111111111111111111111111111111111111"}}`,
		`"miner":{"name":"private","repositories":{"include":[{"url":"git@example.org:team/project.git"}]}}`,
		`"mining":{"reward":"0 S"}`,
	} {
		r.WriteConfig(`{"spaces":{"libs":{"path":"packages"}},"scripts":{"verify":"echo ok"},"runtime":{"type":"os"},` + policy + `}`)
		result := r.Command("exec", "verify")
		require.Equal(t, 0, result.Code, result.Stderr)
	}
}

func TestRunPrivateMinerUnclaimedFallback(t *testing.T) {
	// A free quorum nobody claims falls back too: the project trusts its own machine more than any miner.
	for _, tc := range []struct{ name, placement, verification string }{
		{"miner", "miner", ""},
		{"preferMiner", "preferMiner", ""},
		{"preferMiner quorum", "preferMiner", `,"verification":{"requiredMatches":2,"maximumMiners":3}`},
	} {
		placement := tc.placement
		t.Run(tc.name, func(t *testing.T) {
			project, env := runtimeDockerFixture(t)
			source := project.AddBareRemote()
			const url = "git@project.invalid:team/source.git"
			_, seed := minerIdentity(t)
			minerKey, _ := minerIdentity(t)
			checkerKey, _ := minerIdentity(t)
			auditorKey, _ := minerIdentity(t)
			project.WriteConfig(fmt.Sprintf(`{
 "execution":{"timeouts":{"admission":"1s","task":"5s"},"decentralized":{
 "identityKeyEnv":"PROJECT_SEED","enabled":true,"tasks":true,"visibility":"private",
 "scheduling":{"fallback":"local"},"minReputation":0,"minerKeys":{"builder":"%s","checker":"%s","auditor":"%s"}%s}},
 "runtime":{"type":"docker","image":"alpine@sha256:%s"},
 "scripts":{"verify":"touch forbidden-host-run"},
 "mining":{"scripts":{"verify":{"placement":"%s"}}},
 "spaces":{"libs":{"path":"packages"}}}`, minerKey, checkerKey, auditorKey, tc.verification, strings.Repeat("a", 64), placement))
			project.Commit("feat(api,app): introduce packages")
			project.Git("push", "origin", "HEAD:refs/heads/main")
			project.Git("remote", "set-url", "origin", url)
			env = append(env, "GIT_ALLOW_PROTOCOL=file", "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=url.file://"+source+".insteadOf", "GIT_CONFIG_VALUE_0="+url, "PROJECT_SEED="+seed)
			args := []string{"run", "verify", "--since", "all", "--package", "api"}
			blocked := project.CommandEnv(env, append(args, "--runtime", "os")...)
			require.NotZero(t, blocked.Code)
			require.NotContains(t, blocked.Stdout+blocked.Stderr, seed)
			require.NoFileExists(t, project.Path("packages/api/forbidden-host-run"))
			require.NoFileExists(t, project.Path("calls"))
			run := project.CommandEnv(env, args...)
			require.NotContains(t, run.Stdout+run.Stderr, seed)
			require.NoFileExists(t, project.Path("packages/api/forbidden-host-run"))
			if placement == "miner" {
				require.NotZero(t, run.Code)
				calls := readDockerCalls(t, project)
				require.Contains(t, calls, "imagetools inspect --raw")
				require.NotContains(t, calls, "run --rm")
			} else {
				require.Equal(t, 0, run.Code, "%s %s", run.Stdout, run.Stderr)
				calls := readDockerCalls(t, project)
				require.Equal(t, 1, strings.Count(calls, "run --rm "))
				require.Contains(t, calls, "alpine@sha256:"+strings.Repeat("a", 64))
			}
			require.NotContains(t, project.Git("ls-remote", source), "/offer")
		})
	}
}

func TestMiningCannotCompeteWithChoreography(t *testing.T) {
	r := harness.New(t)
	r.WorkFrom()
	r.SeedPackage("packages", "api")
	key, _ := minerIdentity(t)
	for _, flag := range []string{"tasks", "releases"} {
		r.WriteConfig(fmt.Sprintf(`{"execution":{"secretEnv":"SECRET","choreographers":[{"name":"peer","endpoint":"file:///tmp/peer"}],"decentralized":{"enabled":true,"%s":true,"identityKeyEnv":"PROJECT_IDENTITY","minerKeys":{"alpha":"%s"}}},"spaces":{"libs":{"path":"packages"}}}`, flag, key))
		r.Commit("feat(api): configure execution")
		result := r.Command("status")
		require.Contains(t, result.Stdout+result.Stderr, "cannot combine execution.choreographers")
		require.NotZero(t, result.Code)
	}
}
