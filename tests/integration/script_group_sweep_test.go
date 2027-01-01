// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

// With two slots both shells must overlap. The second waits for the first to exit,
// not merely to write an export. Signal zero only probes the process.
// The poll bounds are cleanup limits if a member fails to start or finish.
const scriptGroupMember = `set -eu
member=$1
peer=$2
shift 2
log=$DISPAT_IT_EXECUTION_LOG
test "$DISPAT_PACKAGE" = core
test "$DISPAT_STAGE" = "run:$member"
test -z "${DISPAT_OUTPUTS:-}"
test "${DISPAT_EXECUTION_NODE:-local}" = "$DISPAT_IT_LOCATION"
if [ "$member" = zeta ]; then test -f "$log.setup"; fi
if [ "$DISPAT_IT_FAILURE" = no ]; then
  test "$#" -eq 2
  test "$1" = --watch
  test "$2" = "two words"
fi
if [ "$DISPAT_IT_FIRST" = serial ]; then
  mkdir "$log.running"
  trap 'rmdir "$log.running"' 0
else
  printf '%s\n' "$$" > "$log.$member.tmp"
  mv "$log.$member.tmp" "$log.$member.pid"
  i=0
  while [ ! -f "$log.$peer.pid" ]; do
    i=$((i+1)); test "$i" -lt 600; sleep .05
  done
  if [ "$member" != "$DISPAT_IT_FIRST" ] && [ "$DISPAT_IT_FAILURE" = yes ]; then
    while [ ! -f "$log.release" ]; do
      i=$((i+1)); test "$i" -lt 900; sleep .05
    done
  elif [ "$member" != "$DISPAT_IT_FIRST" ]; then
    pid=$(cat "$log.$peer.pid")
    while kill -0 "$pid" 2>/dev/null; do
      i=$((i+1)); test "$i" -lt 600; sleep .05
    done
  fi
fi
test "$DISPAT_OUTPUT" = "$DISPAT_ARTIFACT"
test ! -s "$DISPAT_OUTPUT"
case "$member" in
  zeta) echo ZETA=z >> "$DISPAT_ARTIFACT" ;;
  alpha) echo ALPHA=a >> "$DISPAT_OUTPUT" ;;
esac
echo "SHARED=$member" >> "$DISPAT_OUTPUT"
mkdir -p ../../out-zeta ../../out-alpha ../../out-group
echo "$member" > "../../out-$member/$member"
echo "$member" > "../../out-$peer/$member"
echo "$member" > "../../out-group/$member"
printf '%s %s %s\n' "$member" "$DISPAT_PACKAGE" "$DISPAT_STAGE" >> "$log"
if [ "$DISPAT_IT_FAILURE" = yes ] && [ "$member" = zeta ]; then exit 7; fi
`

const scriptGroupConsumer = `if [ "$DISPAT_IT_FAILURE" = yes ] && [ "$DISPAT_IT_FIRST" != alpha ] && [ -z "${DISPAT_OUTPUT_ALPHA:-}" ]; then
  test "$DISPAT_OUTPUTS" = "ZETA SHARED" && test "$DISPAT_ARTIFACTS" = "$DISPAT_OUTPUTS" &&
  test "$DISPAT_OUTPUT_ZETA" = z && test "$DISPAT_ARTIFACT_SHARED" = zeta &&
  test "$DISPAT_ARTIFACT_SOURCE_SHARED" = core:run:zeta &&
  { { test "$DISPAT_IT_LOCATION" = local && test "$DISPAT_IT_FIRST" = serial; } || test ! -f ../../out-alpha/alpha; } &&
  printf 'partial %s %s\n' "$DISPAT_PACKAGE" "$DISPAT_STAGE" >> "$DISPAT_IT_EXECUTION_LOG"
  exit $?
fi
test "$DISPAT_OUTPUTS" = "ZETA SHARED ALPHA" &&
test "$DISPAT_ARTIFACTS" = "$DISPAT_OUTPUTS" &&
test "$DISPAT_OUTPUT_ZETA" = z && test "$DISPAT_ARTIFACT_ALPHA" = a &&
test "$DISPAT_OUTPUT_SHARED" = alpha &&
test "$DISPAT_OUTPUT_SOURCE_SHARED" = core:run:alpha &&
test "$DISPAT_ARTIFACT_SOURCE_ZETA" = core:run:zeta &&
printf 'received %s %s\n' "$DISPAT_PACKAGE" "$DISPAT_STAGE" >> "$DISPAT_IT_EXECUTION_LOG"`

type scriptGroupSweep struct {
	mode, first, failurePolicy string
}

func TestRunScriptGroupJoinsInDeclaredOrder(t *testing.T) {
	for _, mode := range []string{"local", executionCompilationModeName} {
		for _, trial := range []scriptGroupSweep{
			{mode: mode, first: "zeta"}, {mode: mode, first: "alpha"},
			{mode: mode, first: "zeta", failurePolicy: "skip"},
			{mode: mode, first: "zeta", failurePolicy: "continue"},
			{mode: mode, first: "alpha", failurePolicy: "skip"},
			{mode: mode, first: "alpha", failurePolicy: "continue"},
			{mode: mode, first: "serial"},
			{mode: mode, first: "serial", failurePolicy: "continue"},
		} {
			t.Run(mode+"/"+trial.first+"/"+trial.failurePolicy, trial.check)
		}
	}
}

func (trial scriptGroupSweep) check(t *testing.T) {
	distributed := trial.mode == executionCompilationModeName
	if distributed {
		skipDistributedModeOnWindows(t)
	}
	slots := 2
	if trial.first == "serial" {
		slots = 1
	}
	rig := newExecutionRig(t, func(cfg *models.File) {
		cfg.Concurrency = []int{slots, 1}
		cfg.Dependencies = models.Dependencies{{Consumer: "api", Provider: "core"}}
		cfg.Scripts["zeta"] = models.Script{
			`touch "$DISPAT_IT_EXECUTION_LOG.setup" && test -f "$DISPAT_IT_EXECUTION_LOG.setup"`,
			"exec sh ../../member.sh zeta alpha",
		}
		cfg.Scripts["alpha"] = models.Script{"exec sh ../../member.sh alpha zeta"}
		if trial.failurePolicy != "" {
			cfg.Scripts["zeta"] = append(cfg.Scripts["zeta"], `touch "$DISPAT_IT_EXECUTION_LOG.unreachable"`)
		}
		cfg.RunOutputs = map[string][]string{"alpha": {"out-alpha"}, "zeta": {"out-zeta"}}
		if trial.first == "alpha" {
			cfg.RunOutputs["checks"] = []string{"out-group"}
		}
		if distributed {
			executionSweepPinnedToWorkers(cfg)
			cfg.Execution.Concurrency = models.Int(slots)
		} else {
			cfg.Execution = nil
		}
	})
	rig.repo.SeedPackage("packages", "api")
	rig.repo.WriteFile("packages/api/dispat.json", `{"scripts":{"checks":"exec sh ../../consumer.sh"}}`)
	rig.repo.WriteFile("consumer.sh", scriptGroupConsumer)
	rig.repo.WriteFile("member.sh", scriptGroupMember)
	rig.repo.WriteFile(".gitignore", "/out-*/\n")
	declareScriptGroup(t, rig.repo, `{"group":["zeta","alpha"]}`)
	rig.repo.Commit("feat(core,api): group provider checks")

	node := "local"
	if distributed {
		node = executionNode
	}
	env := []string{"DISPAT_IT_FIRST=" + trial.first, "DISPAT_IT_FAILURE=no", "DISPAT_IT_LOCATION=" + node}
	args := []string{"run", "checks", "--since", "all"}
	if distributed {
		args = append(args, "--return-endpoint", rig.returnURL)
	}
	if trial.failurePolicy == "" {
		args = append(args, "--", "--watch", "two words")
	} else {
		env[1] = "DISPAT_IT_FAILURE=yes"
		args = append(args, "--on-error", trial.failurePolicy)
	}
	if distributed {
		workers := rig.startWorkersHolding([]string{executionNode}, slots, env...)
		defer stopAll(t, workers)
	}
	proc := rig.repo.StartCommandEnv(rig.env(env...), args...)
	if trial.failurePolicy != "" && slots > 1 {
		// Freeze the other shell until the first completed member is visible.
		// In the fail-first case the consumer (or its skip) must precede drain.
		assert.Eventually(t, func() bool {
			stdout, stderr := proc.CapturedOutput()
			if trial.first == "alpha" {
				for _, event := range executionEvents(harness.RunResult{Stdout: stdout, Stderr: stderr}) {
					if event.Str("message") == "script group member finished" && event.Str("member") == "alpha" {
						return true
					}
				}
				return false
			}
			if trial.failurePolicy == "skip" {
				_, found := executionLine(harness.RunResult{Stdout: stdout, Stderr: stderr}, "package skipped: a dependency failed or was skipped")
				return found
			}
			data, _ := os.ReadFile(rig.builds)
			return strings.Contains(string(data), "partial api run:checks")
		}, 30*time.Second, 25*time.Millisecond)
		require.NoError(t, os.WriteFile(rig.builds+".release", nil, 0o600))
	}
	result := proc.Wait()
	finished, ok := executionLine(result, "run finished")
	require.True(t, ok, "stdout:\n%s\nstderr:\n%s", result.Stdout, result.Stderr)
	want := []executionRun{{"zeta", "core", "run:zeta"}, {"alpha", "core", "run:alpha"}}
	if trial.first == "alpha" {
		want[0], want[1] = want[1], want[0]
	}
	got := rig.runs()
	early := trial.first == "zeta" && trial.failurePolicy != ""
	if trial.failurePolicy != "skip" {
		if early {
			want = []executionRun{want[0], {"partial", "api", "run:checks"}, want[1]}
		} else {
			want = append(want, executionRun{"received", "api", "run:checks"})
		}
	}
	if slots == 1 && trial.failurePolicy != "" {
		require.Len(t, got, 3)
		early = got[0].Node == "zeta"
		if early {
			want[2].Node = "partial"
		}
		assert.ElementsMatch(t, want, got)
	} else if slots == 1 {
		require.Len(t, got, len(want), "stdout:\n%s\nstderr:\n%s", result.Stdout, result.Stderr)
		assert.ElementsMatch(t, want[:2], got[:2])
		assert.Equal(t, want[2:], got[2:])
	} else {
		assert.Equal(t, want, got, "stdout:\n%s\nstderr:\n%s", result.Stdout, result.Stderr)
	}
	for _, member := range []string{"alpha", "zeta"} {
		eligible := !(early && member == "alpha" || trial.failurePolicy == "skip" && member == "zeta")
		for _, root := range []string{"out-alpha", "out-zeta", "out-group"} {
			selected := root == "out-"+member
			if trial.first == "alpha" {
				selected = root == "out-group"
			}
			if !distributed || (eligible && selected) {
				assert.Equal(t, member+"\n", readRepoFile(t, rig.repo, root+"/"+member))
			} else {
				assert.NoFileExists(t, rig.repo.Path(root, member))
			}
		}
	}
	assert.NoFileExists(t, rig.builds+".unreachable")
	if trial.failurePolicy != "" {
		assert.Equal(t, 1, result.Code)
		assert.EqualValues(t, 1, finished["failed"])
		if trial.failurePolicy == "skip" {
			assert.EqualValues(t, 1, finished["skipped"])
		} else {
			assert.EqualValues(t, 1, finished["ran"])
		}
		return
	}
	require.Zero(t, result.Code, "stdout:\n%s\nstderr:\n%s", result.Stdout, result.Stderr)
	assert.EqualValues(t, 2, finished["ran"])
}

func declareScriptGroup(t *testing.T, repo *harness.Repo, group string) {
	t.Helper()
	declareNamedScriptGroup(t, repo, "checks", group)
}

func declareNamedScriptGroup(t *testing.T, repo *harness.Repo, name, group string) {
	t.Helper()
	raw, err := os.ReadFile(repo.Path("dispat.json"))
	require.NoError(t, err)
	var cfg map[string]any
	require.NoError(t, json.Unmarshal(raw, &cfg))
	scripts, ok := cfg["scripts"].(map[string]any)
	require.True(t, ok)
	scripts[name] = json.RawMessage(group)
	repo.WriteConfigRaw(cfg)
}

func TestExecutionScriptGroupRejectsConflictingFiles(t *testing.T) {
	skipDistributedModeOnWindows(t)
	rig := newExecutionRig(t, func(cfg *models.File) {
		cfg.Concurrency = []int{2, 1}
		executionSweepPinnedToWorkers(cfg)
		cfg.RunOutputs = map[string][]string{"checks": {"coverage"}}
		for _, member := range []string{"alpha", "zeta"} {
			cfg.Scripts[member] = models.Script{`mkdir -p ../../coverage &&
echo "$DISPAT_STAGE" > ../../coverage/shared.txt &&
echo "$DISPAT_STAGE" > ../../coverage/` + member}
		}
	})
	declareScriptGroup(t, rig.repo, `{"group":["zeta","alpha"]}`)
	rig.repo.WriteFile(".gitignore", "/coverage/\n")
	rig.repo.Commit("feat(core): two producers write to one path")
	rig.repo.WriteFile("coverage/shared.txt", "original\n")
	workers := rig.startWorkers([]string{executionNode}, 2)
	defer stopAll(t, workers)
	result := rig.repo.CommandEnv(rig.env(), "run", "checks", "--since", "all", "--return-endpoint", rig.returnURL)
	require.Equal(t, 1, result.Code, "stdout:\n%s\nstderr:\n%s", result.Stdout, result.Stderr)
	rejected, ok := executionLine(result, "artifacts rejected")
	require.True(t, ok, "stdout:\n%s\nstderr:\n%s", result.Stdout, result.Stderr)
	assert.Equal(t, "path-conflict", rejected.Str("reason"))
	assert.Equal(t, executionIntegrityCode, rejected.Code())
	assert.Contains(t, diagnosticText(result), "coverage/shared.txt")
	assert.Equal(t, "original\n", readRepoFile(t, rig.repo, "coverage/shared.txt"))
	assert.NoFileExists(t, rig.repo.Path("coverage", "alpha"))
	assert.NoFileExists(t, rig.repo.Path("coverage", "zeta"))
}

func TestFlowScriptGroupRetainsStageAndHooks(t *testing.T) {
	for _, trial := range []struct {
		name, stage, group string
		want               []string
	}{
		{name: "build", stage: "build", group: `{"group":["zeta","alpha"]}`,
			want: []string{"beforeBuild", "build", "build", "postBuild", "publish"}},
		{name: "test", stage: "test", group: `{"group":["zeta","alpha"]}`,
			want: []string{"build", "beforeTest", "test", "test", "postTest", "publish"}},
		{name: "build explicit all", stage: "build", group: `{"group":["zeta","alpha"],"settle":"all"}`,
			want: []string{"beforeBuild", "build", "build", "postBuild", "publish"}},
	} {
		t.Run(trial.name, func(t *testing.T) {
			repo := harness.New(t)
			cfg := libsConfig(echoBuild, 2, 1)
			cfg.Scripts = flowStageLog("build", "publish", "before", "after", "alpha", "zeta")
			cfg.Scripts["before"] = append(cfg.Scripts["before"], `echo HOOK=ready >> "$DISPAT_OUTPUT"`)
			for _, name := range []string{"zeta", "alpha"} {
				cfg.Scripts[name] = append(cfg.Scripts[name], `test "$DISPAT_OUTPUT_HOOK" = ready &&
test -z "$DISPAT_OUTPUT_SHARED" &&
printf '`+strings.ToUpper(name)+`=done\nSHARED=`+name+`\n' >> "$DISPAT_OUTPUT"`)
			}
			cfg.Scripts["after"] = append(cfg.Scripts["after"], `test "$DISPAT_OUTPUT_ZETA" = done &&
test "$DISPAT_OUTPUT_ALPHA" = done && test "$DISPAT_OUTPUT_SHARED" = alpha &&
test "$DISPAT_OUTPUT_SOURCE_SHARED" = core:`+trial.stage+` &&
echo joined > ../../joined`)
			flow := cfg.Spaces["libs"].Flow
			if trial.stage == "build" {
				flow.Build = []string{"checks"}
				flow.BeforeBuild, flow.PostBuild = []string{"before"}, []string{"after"}
			} else {
				flow.Test = []string{"checks"}
				flow.BeforeTest, flow.PostTest = []string{"before"}, []string{"after"}
			}
			repo.WriteConfigModel(cfg)
			declareScriptGroup(t, repo, trial.group)
			seedIndependentPackages(repo, []string{"core"})
			result := repo.Release()
			require.Zero(t, result.Code, "stdout:\n%s\nstderr:\n%s", result.Stdout, result.Stderr)
			assert.Equal(t, trial.want, flowStageSequence(t, repo, "core"))
			assert.FileExists(t, repo.Path("joined"), "the post hook saw both exports in declaration order")
			assert.True(t, repo.IsTagged("core@0.1.0"))
		})
	}
}

func TestRunScriptGroupUsesReservedNamesAndFilters(t *testing.T) {
	for _, filter := range [][]string{{"--package", "core"}, {"--space", "libs"}, {"--group", "selected"}} {
		t.Run(filter[0], func(t *testing.T) {
			repo := harness.New(t)
			cfg := libsConfig(echoBuild, 1)
			cfg.VersionGroups = map[string]models.VersionGroupConfig{"selected": {Versioning: "fixed"}}
			cfg.Spaces["libs"] = models.SpaceConfig{Path: models.PathList{"packages"}, Flow: buildPublish(), VersionGroup: "selected"}
			cfg.Spaces["other"] = models.SpaceConfig{Path: models.PathList{"extras"}, Flow: buildPublish()}
			cfg.Scripts["test:unit"] = models.Script{`test "$DISPAT_PACKAGE" = core && touch ../../unit`}
			cfg.Scripts["test:integration"] = models.Script{`test "$DISPAT_PACKAGE" = core && touch ../../integration`}
			repo.WriteConfigModel(cfg)
			declareNamedScriptGroup(t, repo, "test", `{"group":["test:unit","test:integration"]}`)
			repo.SeedPackage("packages", "core")
			repo.SeedPackage("extras", "web")
			repo.Commit("feat(core,web): declare test scripts")
			result := repo.Command("run", "test", "--since", "all", "--ignore-order", filter[0], filter[1])
			require.Zero(t, result.Code, "%s\n%s", result.Stdout, result.Stderr)
			require.FileExists(t, repo.Path("unit"))
			require.FileExists(t, repo.Path("integration"))
			finished, ok := executionLine(result, "run finished")
			require.True(t, ok)
			require.EqualValues(t, 1, finished["ran"])
		})
	}
}

func TestExecutionScriptGroupRetainsSignedMemberRoots(t *testing.T) {
	skipDistributedModeOnWindows(t)
	rig := newExecutionRig(t, func(cfg *models.File) {
		cfg.Concurrency = []int{1, 1}
		executionSweepPinnedToWorkers(cfg)
		cfg.RunOutputs = map[string][]string{"wide": {"out"}, "narrow": {"out/nested"}}
		cfg.Scripts["wide"] = models.Script{`mkdir -p ../../out/nested && echo wide > ../../out/nested/wide`}
		cfg.Scripts["narrow"] = models.Script{`mkdir -p ../../out/nested && echo narrow > ../../out/nested/narrow && echo forbidden > ../../out/escape`}
	})
	declareScriptGroup(t, rig.repo, `{"group":["wide","narrow"]}`)
	rig.repo.WriteFile(".gitignore", "/out/\n")
	rig.repo.Commit("feat(core): check nested artifact roots")
	workers := rig.startWorkers([]string{executionNode}, 1)
	defer stopAll(t, workers)
	run := func() {
		result := rig.repo.CommandEnv(rig.env(), "run", "checks", "--since", "all", "--return-endpoint", rig.returnURL)
		require.Zero(t, result.Code, "%s\n%s", result.Stdout, result.Stderr)
		require.Equal(t, "wide\n", readRepoFile(t, rig.repo, "out/nested/wide"))
		require.Equal(t, "narrow\n", readRepoFile(t, rig.repo, "out/nested/narrow"))
		require.NoFileExists(t, rig.repo.Path("out", "escape"))
	}
	run()
	var claimed []string
	for _, event := range executionLateJoinLedgerEvents(t, rig.mailbox) {
		if event.Kind == executionQueueClaimKind && event.Node == executionNode {
			claimed = append(claimed, event.Task)
		}
	}
	require.Len(t, claimed, 2)
	require.NotEqual(t, claimed[0], claimed[1])
	base := filepath.Join(rig.repo.Root, ".git", "dispat", "return-runs")
	entries, err := os.ReadDir(base)
	require.NoError(t, err)
	var prior string
	for _, entry := range entries {
		if entry.IsDir() && len(entry.Name()) == 32 {
			require.Empty(t, prior)
			prior = entry.Name()
		}
	}
	require.NotEmpty(t, prior)
	require.NoError(t, os.WriteFile(filepath.Join(base, "active-run"), []byte(prior), 0o600))
	run()
	require.NoFileExists(t, filepath.Join(base, "active-run"))
}

func TestExecutionScriptGroupCarriesBothSignedMemberFiles(t *testing.T) {
	skipDistributedModeOnWindows(t)
	for _, mode := range executionAllModeNames {
		for _, trial := range []struct {
			name, other string
			roots       []string
		}{
			{name: "reports", other: "reports"},
			{name: "out/nested", other: "out/nested"},
			{name: "group/reports", other: "reports", roots: []string{"out", "reports"}},
			{name: "group/out/nested", other: "out/nested", roots: []string{"out"}},
		} {
			t.Run(mode+"/"+trial.name, func(t *testing.T) {
				other := trial.other
				rig := newExecutionRig(t, func(cfg *models.File) {
					cfg.Concurrency = []int{2, 1}
					cfg.Dependencies = models.Dependencies{{Consumer: "api", Provider: "core"}}
					executionSweepPinnedToWorkers(cfg)
					cfg.RunOutputs = map[string][]string{"wide": {"out"}, "other": {other}}
					if trial.roots != nil {
						cfg.RunOutputs["checks"] = trial.roots
					}
					cfg.Scripts["wide"] = models.Script{`cd ../.. && mkdir -p out && echo wide > out/a &&
echo "WIDE=$(pwd -P)/out/a" >> "$DISPAT_OUTPUT"`}
					cfg.Scripts["other"] = models.Script{`cd ../.. && mkdir -p ` + other + ` && echo other > ` + other + `/b &&
echo "OTHER=$(pwd -P)/` + other + `/b" >> "$DISPAT_ARTIFACT"`}
				})
				rig.repo.SeedPackage("packages", "api")
				rig.repo.WriteFile("packages/api/dispat.json", `{"scripts":{"checks":"exec sh ../../verify.sh"}}`)
				rig.repo.WriteFile("verify.sh", `set -eu
touch "$DISPAT_IT_EXECUTION_LOG.started"
cd ../..
test "$DISPAT_OUTPUT_SOURCE_WIDE" = core:run:wide
test "$DISPAT_ARTIFACT_SOURCE_OTHER" = core:run:other
test "$DISPAT_OUTPUT_WIDE" = "$(pwd -P)/out/a"
test "$DISPAT_ARTIFACT_OTHER" = "$(pwd -P)/`+other+`/b"
test "$(cat "$DISPAT_OUTPUT_WIDE")" = wide
test "$(cat "$DISPAT_ARTIFACT_OTHER")" = other
printf 'verified %s %s\n' "$DISPAT_PACKAGE" "$DISPAT_STAGE" >> "$DISPAT_IT_EXECUTION_LOG"`)
				declareScriptGroup(t, rig.repo, `{"group":["wide","other"]}`)
				rig.repo.WriteFile(".gitignore", "/out/\n/reports/\n")
				rig.repo.Commit("feat(core,api): consume two declared script paths")
				workers := rig.startWorkers([]string{executionNode}, 2)
				args := append([]string{"run", "checks", "--since", "all", "--return-endpoint", rig.returnURL}, executionModeArgs(mode)...)
				result := rig.repo.CommandEnv(rig.env(), args...)
				stopped := stopAll(t, workers)
				if trial.roots == nil {
					require.Equal(t, 1, result.Code, "%s\n%s", result.Stdout, result.Stderr)
					event, found := executionLine(stopped[0], "the task's inputs could not be installed")
					require.True(t, found, "%s\n%s", stopped[0].Stdout, stopped[0].Stderr)
					require.Equal(t, "api:run", event.Str("task"))
					require.Equal(t, "E227", event.Str("code"))
					require.Equal(t, "execution: incompatible output sets for one package", event.Str("error"))
					require.NoFileExists(t, rig.builds+".started")
					require.Empty(t, rig.runs())
				} else {
					require.Zero(t, result.Code, "%s\n%s", result.Stdout, result.Stderr)
					require.Equal(t, []executionRun{{"verified", "api", "run:checks"}}, rig.runs())
				}
				require.Equal(t, "wide\n", readRepoFile(t, rig.repo, "out/a"))
				require.Equal(t, "other\n", readRepoFile(t, rig.repo, other+"/b"))
			})
		}
	}
}

func TestExecutionScriptGroupDrainsFailedSibling(t *testing.T) {
	skipDistributedModeOnWindows(t)
	for _, mode := range executionAllModeNames {
		t.Run(mode, func(t *testing.T) {
			rig := newExecutionRig(t, func(cfg *models.File) {
				cfg.Concurrency = []int{2, 1}
				cfg.Dependencies = models.Dependencies{{Consumer: "api", Provider: "core"}}
				executionSweepPinnedToWorkers(cfg)
				cfg.Execution.Concurrency = models.Int(2)
				cfg.Scripts["zeta"] = models.Script{`echo EARLY=visible >> "$DISPAT_OUTPUT" && exit 7`}
				cfg.Scripts["alpha"] = models.Script{`i=0
while [ ! -f "$DISPAT_IT_EXECUTION_LOG.received" ]; do
  i=$((i+1)); test "$i" -lt 600 || exit 9; sleep .05
done
mkdir -p ../../out && echo late > ../../out/late
echo LATE=hidden >> "$DISPAT_OUTPUT"
printf 'drained %s %s\n' "$DISPAT_PACKAGE" "$DISPAT_STAGE" >> "$DISPAT_IT_EXECUTION_LOG"
exit 8`}
				cfg.RunOutputs = map[string][]string{"alpha": {"out"}}
			})
			rig.repo.SeedPackage("packages", "api")
			rig.repo.WriteFile("packages/api/dispat.json", `{"scripts":{"checks":"exec sh ../../verify.sh"}}`)
			rig.repo.WriteFile("verify.sh", `set -eu
test "$DISPAT_OUTPUT_EARLY" = visible
test -z "${DISPAT_OUTPUT_LATE:-}"
printf 'received %s %s\n' "$DISPAT_PACKAGE" "$DISPAT_STAGE" >> "$DISPAT_IT_EXECUTION_LOG"
touch "$DISPAT_IT_EXECUTION_LOG.received"`)
			declareScriptGroup(t, rig.repo, `{"group":["zeta","alpha"]}`)
			rig.repo.WriteFile(".gitignore", "/out/\n")
			rig.repo.Commit("feat(core,api): drain another failed member after a consumer")
			workers := rig.startWorkers([]string{executionNode}, 2)
			defer stopAll(t, workers)
			args := append([]string{"run", "checks", "--since", "all", "--on-error", "continue", "--return-endpoint", rig.returnURL}, executionModeArgs(mode)...)
			result := rig.repo.CommandEnv(rig.env(), args...)
			require.Equal(t, 1, result.Code, "%s\n%s", result.Stdout, result.Stderr)
			require.Equal(t, []executionRun{{"received", "api", "run:checks"}, {"drained", "core", "run:alpha"}}, rig.runs(), "%s\n%s", result.Stdout, result.Stderr)
			warning, found := executionLine(result, "script group member failed after settlement")
			require.True(t, found)
			require.Equal(t, "alpha", warning.Str("member"))
			require.Equal(t, "warn", warning.Str("level"))
			require.NoFileExists(t, rig.repo.Path("out", "late"))
			finished, ok := executionLine(result, "run finished")
			require.True(t, ok)
			require.EqualValues(t, 1, finished["failed"])
			require.EqualValues(t, 1, finished["ran"])
		})
	}
}

func TestExecutionScriptGroupRehomesMemberFromDefaultRoot(t *testing.T) {
	skipDistributedModeOnWindows(t)
	for _, mode := range executionAllModeNames {
		t.Run(mode, func(t *testing.T) {
			rig := newExecutionRig(t, func(cfg *models.File) {
				cfg.Concurrency = []int{2, 1}
				cfg.Dependencies = models.Dependencies{{Consumer: "api", Provider: "core"}}
				executionSweepPinnedToWorkers(cfg)
				cfg.RunOutputs = map[string][]string{"wide": {"out"}, "other": {"reports"}}
				cfg.Scripts["wide"] = models.Script{`cd ../.. && mkdir -p out && echo wide > out/a &&
echo "WIDE=$(pwd -P)/out/a" >> "$DISPAT_OUTPUT"`}
				cfg.Scripts["other"] = models.Script{`cd ../.. && mkdir -p reports && echo other > reports/b &&
echo "OTHER=scalar" >> "$DISPAT_OUTPUT"`}
			})
			rig.repo.SeedPackage("packages", "api")
			rig.repo.WriteFile("packages/api/dispat.json", `{"scripts":{"checks":"exec sh ../../verify.sh"}}`)
			rig.repo.WriteFile("verify.sh", `set -eu
cd ../..
test "$DISPAT_OUTPUT_SOURCE_WIDE" = core:run:wide
test "$DISPAT_OUTPUT_SOURCE_OTHER" = core:run:other
test "$DISPAT_OUTPUT_WIDE" = "$(pwd -P)/out/a"
test "$DISPAT_OUTPUT_OTHER" = scalar
test "$(cat "$DISPAT_OUTPUT_WIDE")" = wide
printf 'verified %s %s\n' "$DISPAT_PACKAGE" "$DISPAT_STAGE" >> "$DISPAT_IT_EXECUTION_LOG"`)
			declareScriptGroup(t, rig.repo, `{"group":["wide","other"]}`)
			rig.repo.WriteFile(".gitignore", "/out/\n/reports/\n")
			rig.repo.Commit("feat(core,api): consume script path and scalar")
			workers := rig.startWorkers([]string{executionNode}, 2)
			defer stopAll(t, workers)
			args := append([]string{"run", "checks", "--since", "all", "--return-endpoint", rig.returnURL}, executionModeArgs(mode)...)
			result := rig.repo.CommandHere(rig.env(), args...)
			require.Zero(t, result.Code, "%s\n%s", result.Stdout, result.Stderr)
			require.Equal(t, []executionRun{{"verified", "api", "run:checks"}}, rig.runs())
			require.Equal(t, "wide\n", readRepoFile(t, rig.repo, "out/a"))
			require.Equal(t, "other\n", readRepoFile(t, rig.repo, "reports/b"))
		})
	}
}
