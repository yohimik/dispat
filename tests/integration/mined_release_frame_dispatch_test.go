// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

//go:build linux || darwin

package integration

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	minedFrameURL          = "git@project.invalid:team/release-frame.git"
	minedFrameBeforeOne    = "f1-frame-before-one"
	minedFrameBeforeTwo    = "f1-frame-before-two"
	minedFrameMainOne      = "f1-frame-main-one"
	minedFrameMainTwo      = "f1-frame-main-two"
	minedFrameAfterOne     = "f1-frame-after-one"
	minedFrameAfterTwo     = "f1-frame-after-two"
	minedFrameBeforeFailed = "f1-frame-before-failed"
	minedFrameMainFailed   = "f1-frame-main-failed"
)

type minedFrameDispatchCase struct {
	name, mode                                        string
	shards, exit, beforeRuns, mainRuns, afterRuns     int
	verified                                          int
	mixed, plainMain, failsBefore, noMiner, failsMain bool
	local, hookOnly                                   bool
}

func TestReleaseDispatchesOneMinedFramePerPartition(t *testing.T) {
	if harness.IsTinyGo() {
		t.Run("tinygo refuses miner work", func(t *testing.T) {
			testMinedFrameDispatch(t, minedFrameDispatchCase{mode: "all"})
		})
		return
	}
	if os.Getuid() == 0 {
		t.Skip("requires a non-root Docker client")
	}
	for _, tc := range []minedFrameDispatchCase{
		{name: "explicit local grouped main", mode: "all", local: true, beforeRuns: 1, mainRuns: 1, afterRuns: 1},
		{name: "ordinary release preserves the existing partition", mode: "all", plainMain: true, beforeRuns: 1, mainRuns: 1, afterRuns: 1, verified: 1},
		{name: "a compatible grouped hook is the whole signed stage", mode: "all", hookOnly: true, afterRuns: 1, verified: 1},
		{name: "same runtime with a grouped main", mode: "any", beforeRuns: 1, mainRuns: 1, afterRuns: 1, verified: 1},
		{name: "mixed hooks around two isolated partitions", mode: "race", mixed: true, shards: 2, beforeRuns: 1, mainRuns: 2, afterRuns: 1, verified: 2},
		{name: "plain main and only different runtime groups", mode: "all", mixed: true, plainMain: true, beforeRuns: 1, mainRuns: 1, afterRuns: 1, verified: 1},
		{name: "local before hook failure refuses dispatch", mode: "all", mixed: true, failsBefore: true, beforeRuns: 1, exit: 1},
		{name: "race failure drains the other member and skips post", mode: "race", mixed: true, failsMain: true, beforeRuns: 1, mainRuns: 1, exit: 1},
		{name: "unclaimed grouped offer has no local replay", mode: "all", noMiner: true, exit: 1},
	} {
		t.Run(tc.name, func(t *testing.T) { testMinedFrameDispatch(t, tc) })
	}
}

func testMinedFrameDispatch(t *testing.T, tc minedFrameDispatchCase) {
	t.Helper()
	project, dockerEnv := runtimeDockerFixture(t)
	source := project.AddBareRemote()
	projectKey, projectSeed := minerIdentity(t)
	minerKey, minerSeed := minerIdentity(t)
	mainImage := "stage.invalid/test@sha256:" + strings.Repeat("a", 64)
	manifest := "stage.invalid/test@sha256:" + strings.Repeat("b", 64)
	hookImage := "hook.invalid/test@sha256:" + strings.Repeat("c", 64)
	hostTrace := project.Path("host-hooks")

	script := func(marker string) string { return "echo " + marker }
	hostScript := func(marker string) string { return fmt.Sprintf("%s >> %q", script(marker), hostTrace) }
	group := func(settle, first, second string) map[string]any {
		return map[string]any{"group": []string{first, second}, "settle": settle}
	}
	scripts := map[string]any{
		"pre": script(minedFrameBeforeOne), "post": script(minedFrameAfterOne),
		"main":  group(tc.mode, "main1", "main2"),
		"main1": script(minedFrameMainOne), "main2": script(minedFrameMainTwo),
	}
	if tc.mode == "any" || tc.failsMain {
		scripts["main1"] = script(minedFrameMainFailed)
	}
	if tc.mode == "race" && !tc.failsMain {
		scripts["main2"] = script(minedFrameMainTwo) + "; exit 17"
	}
	if tc.plainMain {
		scripts["main"] = script(minedFrameMainOne)
	}
	var runtimes map[string]any
	if tc.mixed {
		scripts["pre"] = group("all", "pre1", "pre2")
		scripts["post"] = group("all", "post1", "post2")
		scripts["pre1"], scripts["pre2"] = hostScript(minedFrameBeforeOne), hostScript(minedFrameBeforeTwo)
		scripts["post1"], scripts["post2"] = script(minedFrameAfterOne), script(minedFrameAfterTwo)
		if tc.failsBefore {
			scripts["pre1"] = hostScript(minedFrameBeforeFailed) + "; exit 17"
		}
		runtimes = map[string]any{"stages": map[string]any{
			"beforeBuild": map[string]string{"type": "os"},
			"postBuild":   map[string]string{"type": "docker", "image": hookImage},
		}}
	}
	fallback, admission := "fail", "16s"
	policy := map[string]any{"placement": "miner"}
	if tc.local {
		policy["placement"] = "local"
	}
	if tc.noMiner {
		fallback, admission = "local", "1s"
		policy["placement"] = "preferMiner"
	}
	if tc.shards != 0 {
		policy["shards"] = map[string]int{"count": tc.shards}
	}
	flow := map[string]string{"beforeBuild": "pre", "build": "main", "postBuild": "post"}
	if tc.hookOnly {
		flow = map[string]string{"postBuild": "post"}
		scripts["post"] = group("all", "post1", "post2")
		scripts["post1"], scripts["post2"] = script(minedFrameAfterOne), script(minedFrameAfterTwo)
	}
	config := map[string]any{
		"logFormat": "json", "logLevel": "debug", "updateCheck": false,
		"github": map[string]bool{"enabled": false}, "runtime": map[string]string{"type": "docker", "image": mainImage},
		"scripts": scripts, "mining": map[string]any{"stages": map[string]any{"build": policy}},
		"spaces": map[string]any{"libs": map[string]any{"path": "packages", "flow": flow}},
		"execution": map[string]any{
			"timeouts": map[string]string{"admission": admission, "task": "25s"}, "maxAttempts": 1,
			"decentralized": map[string]any{"enabled": true, "releases": true, "visibility": "private",
				"identityKeyEnv": "PROJECT_SEED", "minReputation": 0, "minerKeys": map[string]string{"builder": minerKey},
				"scheduling": map[string]string{"fallback": fallback}},
		},
	}
	if runtimes != nil {
		config["runtimes"] = runtimes
	}
	configBytes, err := json.Marshal(config)
	require.NoError(t, err)
	project.WriteConfig(string(configBytes))

	docker := project.Path("bin", "docker")
	original, err := os.ReadFile(docker)
	require.NoError(t, err)
	const caseAnchor = `   case "$*" in`
	const traceShard = `   previous=
   for arg in "$@"; do
     if test "$previous" = --env-file; then
       shard=$(sed -n 's/^DISPAT_SHARD_INDEX=//p' "$arg")
       if test -n "$shard"; then printf '%s %s\n' "$shard" "$*" >> "$CALLS.parts"; fi
     fi
     previous=$arg
   done
`
	patched := strings.Replace(string(original), caseAnchor,
		traceShard+caseAnchor+"\n    *"+minedFrameMainFailed+"*|*'exit 17'*) exit 17 ;;", 1)
	require.NotEqual(t, string(original), patched)
	const idleDocker = " image|pull) exit 0 ;;"
	require.Contains(t, patched, idleDocker)
	// No container is created by the stand-in, so each stop is established.
	patched = strings.Replace(patched, idleDocker, " image|pull|ps|rm) exit 0 ;;", 1)
	require.NoError(t, os.WriteFile(docker, []byte(patched), 0o755))
	project.Commit("feat(api): synthetic grouped release")
	project.Git("push", "-u", "origin", "HEAD:refs/heads/main")
	project.Git("remote", "set-url", "origin", minedFrameURL)

	env := append(dockerEnv, "GIT_ALLOW_PROTOCOL=file", "GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=url.file://"+source+".insteadOf", "GIT_CONFIG_VALUE_0="+minedFrameURL)
	var node *harness.Proc
	if !tc.noMiner && !tc.failsBefore && !tc.local {
		miner := harness.New(t)
		miner.WorkFrom()
		miner.WriteConfig(fmt.Sprintf(`{"logFormat":"json","miner":{"name":"builder","identityKeyEnv":"MINER_SEED","concurrency":2,"maxTryDuration":"1m","repositories":{"include":[{"url":%q,"projectKey":%q,"allowUnpaid":true}]}}}`, minedFrameURL, projectKey))
		node = miner.StartCommandEnv(append(env, "MINER_SEED="+minerSeed), "miner")
		if harness.IsTinyGo() {
			refused := node.WaitFor(tinyGoMinerRefusalWait)
			require.NotZero(t, refused.Code)
			logs := refused.Stdout + refused.Stderr
			require.Contains(t, logs, tinyGoMinerWorkspaceRefusal)
			require.NotContains(t, logs, minerSeed)
			return
		}
		defer func() {
			node.Signal(os.Interrupt)
			node.WaitFor(10 * time.Second)
		}()
		require.Eventually(t, func() bool {
			stdout, stderr := node.CapturedOutput()
			return strings.Contains(stdout+stderr, "miner started")
		}, 10*time.Second, 25*time.Millisecond)
	}
	res := project.StartReleaseEnv(append(env, "PROJECT_SEED="+projectSeed), "release", "--package", "api").WaitFor(65 * time.Second)
	if tc.exit != res.Code && node != nil {
		stdout, stderr := node.CapturedOutput()
		t.Logf("miner logs:\n%s\n%s", stdout, stderr)
	}
	require.Equal(t, tc.exit, res.Code, "%s\n%s", res.Stdout, res.Stderr)
	logs := res.Stdout + res.Stderr
	require.NotContains(t, logs, "falling back to the configured local runtime")
	if tc.noMiner {
		require.Contains(t, logs, "opened miner assignment")
		require.Contains(t, logs, "no miner claimed the task before the admission deadline")
	}
	if tc.failsBefore {
		require.Contains(t, logs, "beforeBuild hook failed")
		require.NotContains(t, logs, "opened miner assignment")
	}
	if tc.failsMain {
		require.Contains(t, logs, "miner reported command failure")
	}
	assertMinedFrameDispatch(t, minedFrameWitness{
		project: project, source: source, hostTrace: hostTrace, mainImage: mainImage, manifest: manifest, hookImage: hookImage, trial: tc,
	})
}

type minedFrameWitness struct {
	project                                           *harness.Repo
	source, hostTrace, mainImage, manifest, hookImage string
	trial                                             minedFrameDispatchCase
}

func assertMinedFrameDispatch(t *testing.T, w minedFrameWitness) {
	t.Helper()
	read := func(path string) string {
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			return ""
		}
		require.NoError(t, err)
		return string(data)
	}
	tc := w.trial
	hostTrace := read(w.hostTrace)
	calls := read(w.project.Path("calls"))
	before, main, after := minedFrameBeforeOne, minedFrameMainOne, minedFrameAfterOne
	if tc.failsBefore {
		before = minedFrameBeforeFailed
	}
	if tc.mode == "any" || tc.failsMain {
		main = minedFrameMainFailed
	}
	mainImage, mainIsMined := w.manifest, !tc.local
	if tc.local {
		mainImage = w.mainImage
	}
	hookImage, hooksAreMined := w.mainImage, false
	if !tc.local && !tc.plainMain {
		hookImage, hooksAreMined = w.manifest, true
	}
	if tc.mixed {
		require.Equal(t, tc.beforeRuns, strings.Count(hostTrace, before), hostTrace)
		require.Equal(t, tc.beforeRuns, strings.Count(hostTrace, minedFrameBeforeTwo), hostTrace)
		require.NotContains(t, calls, before, calls)
		require.NotContains(t, calls, minedFrameBeforeTwo, calls)
		assertMinedFrameDockerCalls(t, calls, minedFrameAfterTwo, w.hookImage, tc.afterRuns, false)
		hookImage, hooksAreMined = w.hookImage, false
	} else {
		require.Empty(t, hostTrace)
		assertMinedFrameDockerCalls(t, calls, before, hookImage, tc.beforeRuns, hooksAreMined)
	}
	assertMinedFrameDockerCalls(t, calls, after, hookImage, tc.afterRuns, hooksAreMined)
	if tc.hookOnly {
		assertMinedFrameDockerCalls(t, calls, minedFrameAfterTwo, hookImage, tc.afterRuns, hooksAreMined)
	}
	assertMinedFrameDockerCalls(t, calls, main, mainImage, tc.mainRuns, mainIsMined)
	second := tc.mainRuns
	if tc.plainMain {
		second = 0
	}
	assertMinedFrameDockerCalls(t, calls, minedFrameMainTwo, mainImage, second, mainIsMined)
	if tc.mixed && second > 0 && tc.afterRuns != 0 {
		require.Less(t, strings.LastIndex(calls, minedFrameMainTwo), strings.Index(calls, after),
			"post hooks follow the drained stage in this fixture")
	}
	refs := bareGit(t, w.source, "for-each-ref", "--format=%(refname)", "refs/heads/dispat-mining/")
	require.Equal(t, tc.verified, strings.Count(refs, "/verified\n"), refs)
	if tc.exit == 0 {
		require.Contains(t, w.project.TagList(), "api@0.1.0")
	} else {
		require.Empty(t, w.project.TagList())
	}
	if tc.shards > 1 {
		var indexes []string
		for _, row := range strings.Split(read(w.project.Path("calls.parts")), "\n") {
			if strings.Contains(row, main) {
				index, _, _ := strings.Cut(row, " ")
				indexes = append(indexes, index)
			}
		}
		require.ElementsMatch(t, []string{"0", "1"}, indexes)
	}
}

func assertMinedFrameDockerCalls(t *testing.T, calls, marker, image string, count int, mined bool) {
	t.Helper()
	var matching []string
	for _, row := range strings.Split(calls, "\n") {
		if strings.Contains(row, marker) {
			matching = append(matching, row)
			require.Contains(t, row, image)
			require.Equal(t, mined, strings.Contains(row, "--network none"), row)
		}
	}
	require.Len(t, matching, count, "%s: %s", marker, calls)
}
