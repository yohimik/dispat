// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 18: the signed miner offer carries the same planned input values as
// the first node's authorized fallback.

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const miningListingsCommand = `test -f "$DISPAT_OUTPUT" && test -w "$DISPAT_OUTPUT" && printf '%s\n' 'PROBE=written' >> "$DISPAT_OUTPUT" && awk 'BEGIN { for (name in ENVIRON) if (name ~ /^DISPAT_/) printf "%s=%s%c", name, ENVIRON[name], 0 }'`

func TestMinerListingsMatchTheLocalFallback(t *testing.T) {
	if os.Getuid() <= 0 {
		t.Skip("requires non-root POSIX Docker client")
	}
	project, env := runtimeDockerFixture(t)
	fallbackPath := filepath.Join(t.TempDir(), "fallback.env")
	minerPath := filepath.Join(t.TempDir(), "miner.env")
	installMiningListingsDocker(t, project, fallbackPath, minerPath)
	source := project.AddBareRemote()
	miner := harness.New(t)
	miner.WorkFrom()
	const url = "git@project.invalid:team/listing-source.git"
	projectKey, projectSeed := minerIdentity(t)
	minerKey, minerSeed := minerIdentity(t)
	index := "alpine@sha256:" + strings.Repeat("a", 64)
	selected := "alpine@sha256:" + strings.Repeat("b", 64)
	project.WriteConfig(fmt.Sprintf(`{
 "execution":{"timeouts":{"admission":"12s","task":"30s"},"decentralized":{
 "identityKeyEnv":"PROJECT_SEED","enabled":true,"tasks":true,"visibility":"private",
 "scheduling":{"fallback":"local"},"minReputation":0,"minerKeys":{"builder":"%s"}}},
 "runtime":{"type":"docker","image":"%s"},
 "scripts":{"verify":%q},
 "mining":{"scripts":{"verify":{"placement":"preferMiner"}}},
 "dependencies":{"api":["app"]},
 "spaces":{"libs":{"path":"packages"}}}`, minerKey, index, miningListingsCommand))
	project.Commit("feat(api,app): introduce packages")
	project.Git("tag", "api@0.1.0")
	project.Git("tag", "app@0.1.0")
	project.WriteFile("packages/app/provider.txt", "provider\n")
	project.Commit("feat(app): change the provider")
	project.WriteFile("packages/api/first.txt", "x=y\n")
	project.Commit("fix(api): keep x=y")
	project.WriteFile("packages/api/second.txt", "second\n")
	project.Commit("fix(api): add a second line")
	project.Git("push", "origin", "HEAD:refs/heads/main")
	project.Git("remote", "set-url", "origin", url)
	miner.WriteConfig(fmt.Sprintf(`{"miner":{"name":"builder","identityKeyEnv":"MINER_SEED","concurrency":1,"maxTryDuration":"1m",
 "repositories":{"include":[{"url":"%s","projectKey":"%s","allowUnpaid":true}]}}}`, url, projectKey))
	env = append(env, "GIT_ALLOW_PROTOCOL=file", "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=url.file://"+source+".insteadOf", "GIT_CONFIG_VALUE_0="+url)
	projectEnv := append(append([]string{}, env...), "PROJECT_SEED="+projectSeed)
	minerEnv := append(append([]string{}, env...), "MINER_SEED="+minerSeed)
	args := []string{"run", "verify", "--since", "all", "--package", "api"}

	fallback := project.CommandEnv(projectEnv, args...)
	require.Equal(t, 0, fallback.Code, "%s\n%s", fallback.Stdout, fallback.Stderr)
	require.Contains(t, fallback.Stdout+fallback.Stderr, "falling back to the configured local runtime")
	require.NoFileExists(t, minerPath)

	// A TinyGo build refuses to serve as a miner, so there the test holds
	// the refusal.
	if harness.IsTinyGo() {
		refused := miner.StartCommandEnv(minerEnv, "miner").WaitFor(tinyGoMinerRefusalWait)
		require.NotZero(t, refused.Code)
		require.Contains(t, refused.Stdout+refused.Stderr, tinyGoMinerWorkspaceRefusal)
		require.NotContains(t, refused.Stdout+refused.Stderr, minerSeed)
		return
	}
	worker := miner.StartCommandEnv(minerEnv, "miner")
	defer func() {
		worker.Signal(os.Interrupt)
		worker.WaitFor(10 * time.Second)
	}()
	require.Eventually(t, func() bool {
		stdout, stderr := worker.CapturedOutput()
		return strings.Contains(stdout+stderr, "miner started")
	}, 10*time.Second, 25*time.Millisecond)
	mined := project.CommandEnv(projectEnv, args...)
	stdout, stderr := worker.CapturedOutput()
	require.Equal(t, 0, mined.Code, "%s\n%s\nworker:\n%s\n%s", mined.Stdout, mined.Stderr, stdout, stderr)
	require.NotContains(t, mined.Stdout+mined.Stderr, "falling back to the configured local runtime")
	require.Contains(t, project.Git("ls-remote", source), "/verified", "the live miner delivered a verified result")

	localEnv := readMiningListingsEnv(t, fallbackPath)
	minedEnv := readMiningListingsEnv(t, minerPath)
	requireMiningListingsRunnerEnv(t, localEnv, minedEnv, index, selected)
	require.Equal(t, localEnv, minedEnv, "the script saw exact planned listing bytes")
	require.Equal(t, "api", minedEnv["DISPAT_PACKAGE"])
	require.Equal(t, "run:verify", minedEnv["DISPAT_STAGE"])
	require.Contains(t, minedEnv["DISPAT_WORKSPACE_PACKAGES"], "APP")
	require.Equal(t, "APP", minedEnv["DISPAT_UPDATED_PACKAGES"])
	require.Equal(t, "app: 0.1.0 -> 0.2.0", minedEnv["DISPAT_DEPENDENCIES"])
	require.Contains(t, minedEnv["DISPAT_FIXES"], "keep x=y")
	require.Contains(t, minedEnv["DISPAT_FIXES"], "add a second line")
	require.Contains(t, minedEnv["DISPAT_FIXES"], "\n")
	require.Contains(t, minedEnv, "DISPAT_BREAKING_CHANGES")
	require.Empty(t, minedEnv["DISPAT_BREAKING_CHANGES"])
}

// The Docker client is a fixture. It applies both real Docker environment
// transports and launches the same shell command in the supplied directory.
func installMiningListingsDocker(t *testing.T, project *harness.Repo, fallback, mined string) {
	t.Helper()
	fake := fmt.Sprintf(`#!/bin/bash
set -euo pipefail
case "$1" in
 version|image|pull|rm) exit 0 ;;
 buildx) [[ "$2" == imagetools && "$3" == inspect && "$4" == --raw ]]; echo "$MANIFEST_INDEX"; exit 0 ;;
 context) echo default; exit 0 ;;
 run) shift ;;
 *) exit 82 ;;
esac
destination=%s
environment=("PATH=$PATH")
while (( $# )); do
 case "$1" in
  --env-file)
   while IFS= read -r pair; do environment+=("$pair"); done < "$2"
   shift 2 ;;
  --env)
   pair="$2"
   if [[ "$pair" != *=* ]]; then pair="$pair=${!pair}"; fi
   environment+=("$pair")
   shift 2 ;;
  --network)
   [[ "$2" == none ]]
   destination=%s
   shift 2 ;;
  --workdir) cd "$2"; shift 2 ;;
  --entrypoint) shell="$2"; shift 3; break ;;
  --rm|--init|--read-only) shift ;;
  --name|--mount|--label|--user|--platform|--cap-drop|--security-opt|--tmpfs|--cpus|--memory|--memory-swap|--pids-limit|--pull) shift 2 ;;
  *) exit 83 ;;
 esac
done
set -o noclobber
exec env -i "${environment[@]}" "$shell" "$@" > "$destination"
`, harness.ShQuote(fallback), harness.ShQuote(mined))
	project.WriteFile("bin/docker", fake)
	require.NoError(t, os.Chmod(project.Path("bin/docker"), 0o755))
}

func readMiningListingsEnv(t *testing.T, path string) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NotEmpty(t, raw)
	environment := make(map[string]string)
	rows := bytes.Split(raw, []byte{0})
	require.Empty(t, rows[len(rows)-1], "every row is NUL-terminated")
	for _, row := range rows[:len(rows)-1] {
		name, value, found := strings.Cut(string(row), "=")
		require.True(t, found)
		require.NotContains(t, environment, name)
		environment[name] = value
	}
	return environment
}

func requireMiningListingsRunnerEnv(t *testing.T, local, mined map[string]string, index, selected string) {
	t.Helper()
	for key, want := range map[string]string{
		"DISPAT_TASK_ID": "api:verify", "DISPAT_SHARD_INDEX": "0", "DISPAT_SHARD_COUNT": "1",
	} {
		require.Equal(t, want, mined[key], key)
		require.NotContains(t, local, key, "fallback is neither an assigned task nor a shard")
		delete(mined, key)
	}
	require.Regexp(t, `^(?:[a-f0-9]{40}|[a-f0-9]{64})$`, mined["DISPAT_ASSIGNMENT_ID"])
	require.NotContains(t, local, "DISPAT_ASSIGNMENT_ID")
	delete(mined, "DISPAT_ASSIGNMENT_ID")
	require.NotEmpty(t, local["DISPAT_OUTPUT"], "the command already proved the file exists and is writable")
	require.NotEmpty(t, mined["DISPAT_OUTPUT"])
	require.NotEqual(t, local["DISPAT_OUTPUT"], mined["DISPAT_OUTPUT"])
	require.Equal(t, index, local["DISPAT_INTERNAL_RUNTIME_IMAGE"])
	require.Equal(t, selected, mined["DISPAT_INTERNAL_RUNTIME_IMAGE"])
	for _, environment := range []map[string]string{local, mined} {
		require.Contains(t, environment, "DISPAT_OUTPUTS")
		require.Empty(t, environment["DISPAT_OUTPUTS"], "no inherited outputs")
		require.Contains(t, environment, "DISPAT_ARTIFACT")
		require.Equal(t, environment["DISPAT_OUTPUT"], environment["DISPAT_ARTIFACT"])
		require.Contains(t, environment, "DISPAT_ARTIFACTS")
		require.Equal(t, environment["DISPAT_OUTPUTS"], environment["DISPAT_ARTIFACTS"])
		delete(environment, "DISPAT_ARTIFACT")
		delete(environment, "DISPAT_ARTIFACTS")
		delete(environment, "DISPAT_OUTPUT")
		delete(environment, "DISPAT_OUTPUTS")
		delete(environment, "DISPAT_INTERNAL_RUNTIME_IMAGE")
	}
}
