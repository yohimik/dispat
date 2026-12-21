// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	// tinyGoMinerWorkspaceRefusal is how a TinyGo build refuses to serve as a
	// miner: its os has no Root to keep storage scans and artifact writes
	// inside the workspace.
	tinyGoMinerWorkspaceRefusal = "miner storage and artifact installation require the standard Go build of dispat"
	// tinyGoMinerRefusalWait bounds the refused miner's start: it clones its
	// mailboxes before it measures their storage.
	tinyGoMinerRefusalWait = time.Minute
)

func minerIdentity(t *testing.T) (string, string) {
	t.Helper()
	public, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	return base64.RawURLEncoding.EncodeToString(public), base64.RawURLEncoding.EncodeToString(key.Seed())
}

func TestRunPrivateMinerSeparateArtifacts(t *testing.T) {
	if os.Getuid() <= 0 {
		t.Skip("requires non-root POSIX Docker client")
	}
	project, env := runtimeDockerFixture(t)
	miner := harness.New(t)
	miner.WorkFrom()
	source := project.AddBareRemote()
	artifacts := miner.AddBareRemote()
	const url = "git@project.invalid:team/source.git"
	const dest = "git@project.invalid:team/artifacts.git"
	projectKey, projectSeed := minerIdentity(t)
	minerKey, minerSeed := minerIdentity(t)
	project.WriteConfig(fmt.Sprintf(`{
 "execution":{"timeouts":{"admission":"25s","task":"30s"},"decentralized":{
 "identityKeyEnv":"PROJECT_SEED","enabled":true,"tasks":true,"visibility":"private",
 "artifactsRepository":"%s","artifactsVisibility":"private","minReputation":0,"minerKeys":{"builder":"%s"}}},
 "runtime":{"type":"docker","image":"alpine@sha256:%s"},
 "scripts":{"verify":"echo work","report":"write-report"},
 "runOutputs":{"Report":["coverage"]},
 "mining":{"scripts":{"report":{"placement":"miner"},"verify":{"placement":"miner","shards":{"count":2}}}},
 "spaces":{"libs":{"path":"packages"}}}`, dest, minerKey, strings.Repeat("a", 64)))
	project.Commit("feat(api,app): introduce packages")
	project.Git("push", "origin", "HEAD:refs/heads/main")
	project.Git("remote", "set-url", "origin", url)
	miner.WriteConfig(fmt.Sprintf(`{"miner":{"name":"builder","identityKeyEnv":"MINER_SEED","concurrency":2,"maxTryDuration":"1m",
 "repositories":{"include":[{"url":"%s","artifactsRepository":"%s","projectKey":"%s","allowUnpaid":true}]}}}`, url, dest, projectKey))
	routing := []string{"GIT_ALLOW_PROTOCOL=file", "GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=url.file://" + source + ".insteadOf", "GIT_CONFIG_VALUE_0=" + url, "GIT_CONFIG_KEY_1=url.file://" + artifacts + ".insteadOf", "GIT_CONFIG_VALUE_1=" + dest}
	projectEnv := append(append(append([]string{}, env...), routing...), "PROJECT_SEED="+projectSeed)
	minerEnv := append(append(env, routing...), "MINER_SEED="+minerSeed)
	if harness.IsTinyGo() {
		refused := miner.StartCommandEnv(minerEnv, "miner").WaitFor(tinyGoMinerRefusalWait)
		require.NotZero(t, refused.Code)
		require.Contains(t, refused.Stdout+refused.Stderr, tinyGoMinerWorkspaceRefusal)
		require.NotContains(t, refused.Stdout+refused.Stderr, minerSeed)
		return
	}
	worker := miner.StartCommandEnv(minerEnv, "miner")
	defer func() { worker.Signal(os.Interrupt); worker.WaitFor(10 * time.Second) }()
	run := project.CommandEnv(projectEnv, "run", "verify", "--since", "all", "--package", "api")
	stdout, stderr := worker.CapturedOutput()
	require.Equal(t, 0, run.Code, "%s %s %s %s", run.Stdout, run.Stderr, stdout, stderr)
	require.NotContains(t, stdout+stderr, minerSeed)
	require.NotContains(t, run.Stdout+run.Stderr, projectSeed)
	calls := readDockerCalls(t, project)
	require.Equal(t, 2, strings.Count(calls, "--network none"))
	require.Equal(t, 2, strings.Count(calls, "--platform linux/"+runtime.GOARCH))
	require.Equal(t, 2, strings.Count(calls, "--entrypoint /bin/sh alpine@sha256:"+strings.Repeat("b", 64)))
	require.Equal(t, 2, strings.Count(calls, "imagetools inspect --raw alpine@sha256:"+strings.Repeat("a", 64)))
	require.Zero(t, strings.Count(project.Git("ls-remote", artifacts), "/outcome/"), "settled evidence is pruned")
	refs := project.Git("ls-remote", source)
	require.Equal(t, 2, strings.Count(refs, "/verified"))
	require.NotContains(t, refs, "/offer")
	require.NotContains(t, refs, "/outcome/")
	report := project.CommandEnv(projectEnv, "run", "report", "--since", "all", "--package", "api")
	require.Equal(t, 0, report.Code, "%s %s", report.Stdout, report.Stderr)
	data, err := os.ReadFile(project.Path("coverage/api.out"))
	require.NoError(t, err)
	require.Equal(t, "from verified miner", string(data))
}

func TestMarketplaceEstimateUsesGrossBudget(t *testing.T) {
	r := harness.New(t)
	r.WriteConfig("{}")
	if harness.IsTinyGo() {
		requireRefusedByTinyGo(t, r, "marketplace", "estimate", "100 S", "2")
		return
	}
	for i, expected := range []string{"65 S", "29.25 S", "16.25 S"} {
		result := r.Command("marketplace", "estimate", "100 S", fmt.Sprint(i+1))
		require.Equal(t, 0, result.Code, result.Stderr)
		require.Contains(t, result.Stdout+result.Stderr, "35 S")
		require.Contains(t, result.Stdout+result.Stderr, expected)
	}
	require.NotZero(t, r.Command("marketplace", "estimate", "-1 S", "2").Code)
	single := r.Command("marketplace", "estimate", "100 S")
	require.Equal(t, 0, single.Code, single.Stderr)
	require.Contains(t, single.Stdout+single.Stderr, "65 S", "a project without verification runs one of one")
	require.Contains(t, single.Stdout+single.Stderr, "pinned miners only", "the estimate names the trust mode")
	withdraw := r.Command("marketplace", "withdraw")
	require.NotZero(t, withdraw.Code)
	require.Contains(t, withdraw.Stdout+withdraw.Stderr, "configure the Sonic marketplace", "project-only withdrawal is a command")
}

func TestMarketplaceEstimateRunsOutsideAProjectWithOfferDefaults(t *testing.T) {
	outside := harness.New(t)
	if harness.IsTinyGo() {
		requireRefusedByTinyGo(t, outside, "marketplace", "estimate", "100 S")
		return
	}
	offline := outside.Command("marketplace", "estimate", "100 S")
	require.Equal(t, 0, offline.Code, offline.Stdout+offline.Stderr)
	require.Contains(t, offline.Stdout+offline.Stderr, "65 S")
	require.NotContains(t, offline.Stdout+offline.Stderr, "29.25 S")
	pair := outside.Command("marketplace", "estimate", "100 S", "2")
	require.Equal(t, 0, pair.Code, pair.Stdout+pair.Stderr)
	require.Contains(t, pair.Stdout+pair.Stderr, "29.25 S")
	jobs := outside.Command("marketplace", "jobs")
	require.Equal(t, 1, jobs.Code)
	require.Contains(t, jobs.Stdout+jobs.Stderr, "config file not found")
	project := harness.New(t)
	project.WriteConfig("{}")
	defaults := project.Command("marketplace", "estimate", "100 S")
	require.Equal(t, 0, defaults.Code, defaults.Stdout+defaults.Stderr)
	require.NotContains(t, defaults.Stdout+defaults.Stderr, "29.25 S")
}
