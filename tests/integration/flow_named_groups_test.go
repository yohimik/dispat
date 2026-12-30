// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

func TestFlowNamedGroupsRespectScopeAndSiblingIsolation(t *testing.T) {
	const before = `{"checks":{"group":["alpha","beta"],"before":"build"}}`
	const after = `{"checks":{"group":["alpha","beta"],"after":"build"}}`
	for _, scope := range []string{"root", "space", "space file", "package file", "grouped shared base", "ordinary shared base"} {
		t.Run(scope, func(t *testing.T) {
			repo := harness.New(t)
			cfg := harness.BaseFile(1)
			cfg.Scripts = flowStageLog("build", "alpha", "beta", "publish")
			cfg.Spaces = map[string]models.SpaceConfig{"libs": {Path: models.PathList{"packages"}}}
			raw, err := json.Marshal(cfg)
			require.NoError(t, err)
			var root map[string]any
			require.NoError(t, json.Unmarshal(raw, &root))
			// The broader declaration puts both stages after build. Keeping
			// that placement during replacement would add a cycle.
			rootPlacement := `"after":"build"`
			if scope == "root" {
				rootPlacement = `"before":"build"`
			}
			root["flow"] = json.RawMessage(`{
				"build":"build","publish":"publish","alpha":"alpha","beta":"beta",
				"checks":{"group":["alpha","beta"],` + rootPlacement + `}}`)
			if scope == "ordinary shared base" {
				root["flow"] = json.RawMessage(`{
					"build":"build","publish":"publish","alpha":"alpha","beta":"beta"
				}`)
			}
			if scope == "space" || scope == "space file" {
				root["spaces"] = map[string]any{"libs": map[string]any{
					"path": "packages", "flow": json.RawMessage(before),
				}}
			}
			encoded, err := json.Marshal(root)
			require.NoError(t, err)
			repo.WriteFile("dispat.json", string(encoded))
			repo.SeedPackage("packages", "core")
			repo.SeedPackage("packages", "extra")
			if scope == "space file" {
				repo.WriteFile("packages/dispat.json", `{"flow":`+after+`}`)
			}
			if scope == "package file" || scope == "ordinary shared base" {
				repo.WriteFile("packages/core/dispat.json", `{"flow":`+before+`}`)
			}
			repo.Commit("feat(core,extra): bootstrap")
			repo.ReleaseOK()
			for _, pkg := range []string{"core", "extra"} {
				sequence := flowStageSequence(t, repo, pkg)
				require.ElementsMatch(t, []string{"alpha", "beta", "build", "publish"}, sequence)
				beforeBuild := scope == "root" || scope == "space" || (scope == "package file" || scope == "ordinary shared base") && pkg == "core"
				for _, member := range []string{"alpha", "beta"} {
					assert.Equal(t, beforeBuild, slices.Index(sequence, member) < slices.Index(sequence, "build"),
						"%s sequence: %v", pkg, sequence)
					assert.Less(t, slices.Index(sequence, member), slices.Index(sequence, "publish"))
				}
				assert.True(t, repo.IsTagged(pkg+"@0.1.0"))
			}
		})
	}
}

func TestComputeWritePreservesNamedFlowGroups(t *testing.T) {
	for _, row := range []struct {
		name string
		body string
	}{
		{"json", `{
			"scripts":{"build":"echo building","ok":"echo checked"},
			"spaces":{"libs":{"path":"packages","flow":{
				"build":"build","alpha":"ok","beta":"ok",
				"checks":{"group":["alpha","beta"],"before":"build"}
			}}}
		}`},
		{"yaml", `scripts:
  build: echo building
  ok: echo checked
spaces:
  libs:
    path: packages
    flow:
      build: build
      alpha: ok
      beta: ok
      checks: {group: [alpha, beta], before: build}
`},
	} {
		t.Run(row.name, func(t *testing.T) {
			repo := harness.New(t)
			config := "dispat." + row.name
			repo.WriteFile(config, row.body)
			repo.SeedPackage("packages", "core")
			repo.WriteFile("packages/core/package.json", `{"name":"core","version":"1.4.2"}`)
			repo.Commit("feat(core): bootstrap")

			result := repo.Command("compute", "--write")
			require.Zero(t, result.Code, "stdout:\n%s\nstderr:\n%s", result.Stdout, result.Stderr)
			first, err := os.ReadFile(repo.Path(config))
			require.NoError(t, err)
			assert.Contains(t, string(first), "1.4.2")
			var configAfter struct {
				Spaces map[string]struct {
					Flow map[string]any
				}
			}
			require.NoError(t, yaml.Unmarshal(first, &configAfter))
			flow := configAfter.Spaces["libs"].Flow
			assert.Equal(t, map[string]any{
				"build": "build", "alpha": "ok", "beta": "ok",
				"checks": map[string]any{"group": []any{"alpha", "beta"}, "before": "build"},
			}, flow, "the authored flow survives without expanded stage entries")
			repo.StatusOK()

			// A write of identical bytes would still change the timestamp.
			old := time.Unix(1700000000, 0)
			require.NoError(t, os.Chtimes(repo.Path(config), old, old))
			beforeRetry, err := os.Stat(repo.Path(config))
			require.NoError(t, err)
			result = repo.Command("compute", "--write")
			require.Zero(t, result.Code, "stdout:\n%s\nstderr:\n%s", result.Stdout, result.Stderr)
			second, err := os.ReadFile(repo.Path(config))
			require.NoError(t, err)
			assert.Equal(t, first, second)
			afterRetry, err := os.Stat(repo.Path(config))
			require.NoError(t, err)
			assert.Equal(t, beforeRetry.ModTime(), afterRetry.ModTime(), "the second compute did not rewrite the file")
		})
	}
}

// The second member checks its admitted view after the first member's
// success was returned by the worker. Reversing the returns must still
// produce the same downstream duplicate resolution in stage order.
func TestExecutionNamedFlowGroupsPreservePeerIsolation(t *testing.T) {
	skipDistributedModeOnWindows(t)
	for _, mode := range executionAllModeNames {
		for _, first := range []string{"alpha", "beta"} {
			t.Run(mode+"/"+first+" first", func(t *testing.T) {
				const gateEnv = "DISPAT_IT_NAMED_FLOW_GATE"
				gate := filepath.Join(t.TempDir(), "group")
				rig := newExecutionRig(t, func(cfg *models.File) {
					cfg.Concurrency = []int{2, 1}
					cfg.Execution.Concurrency = models.Int(2)
					cfg.RunOnly = &models.RunOnly{
						Build: models.RunOnlyChoreographer, Publish: models.RunOnlyOrchestrator,
					}
					cfg.BuildOutputs = []string{"dist"}
					cfg.Scripts["build"] = models.Script{`mkdir -p dist && echo base > dist/base && printf 'BASE=base\n' >> "$DISPAT_OUTPUT"`}
					for _, member := range []string{"alpha", "beta"} {
						cfg.Scripts[member] = models.Script{`
test "$DISPAT_STAGE" = "` + member + `" &&
test "$DISPAT_EXECUTION_NODE" = build-a &&
touch "$DISPAT_IT_NAMED_FLOW_GATE.` + member + `.ready" &&
i=0 &&
while [ ! -f "$DISPAT_IT_NAMED_FLOW_GATE.` + member + `" ] && [ "$i" -lt 300 ]; do sleep 0.1; i=$((i+1)); done &&
test -f "$DISPAT_IT_NAMED_FLOW_GATE.` + member + `" &&
test "$DISPAT_OUTPUT_BASE" = base &&
test "$DISPAT_OUTPUT_SOURCE_BASE" = core:build &&
test "$(cat dist/base)" = base &&
test ! -e dist/alpha && test ! -e dist/beta &&
test -z "${DISPAT_OUTPUT_ALPHA:-}${DISPAT_OUTPUT_BETA:-}${DISPAT_OUTPUT_SHARED:-}" &&
echo "checked $DISPAT_STAGE" &&
echo "$DISPAT_STAGE" > "dist/$DISPAT_STAGE" &&
printf '` + strings.ToUpper(member) + `=` + member + `\nSHARED=` + member + `\n' >> "$DISPAT_OUTPUT"`}
					}
					cfg.Scripts["publish"] = models.Script{`
test "$(cat dist/base)" = base && test "$(cat dist/alpha)" = alpha && test "$(cat dist/beta)" = beta &&
test "$DISPAT_OUTPUT_ALPHA" = alpha && test "$DISPAT_OUTPUT_SOURCE_ALPHA" = core:alpha &&
test "$DISPAT_OUTPUT_BETA" = beta && test "$DISPAT_OUTPUT_SOURCE_BETA" = core:beta &&
test "$DISPAT_OUTPUT_SHARED" = beta && test "$DISPAT_OUTPUT_SOURCE_SHARED" = core:beta &&
for name in ALPHA BETA SHARED; do
  case " $DISPAT_OUTPUTS " in *" $name "*) ;; *) exit 1 ;; esac
done`}
					space := cfg.Spaces["libs"]
					space.Flow.Stages = map[string]models.StageConfig{
						"alpha": {Label: "Alpha check", Script: []string{"alpha"}},
						"beta":  {Label: "Beta check", Script: []string{"beta"}},
					}
					cfg.Spaces["libs"] = space
				})
				// Write the authored shorthand, so the binary exercises its real
				// config decoder and workers re-read the same pinned source.
				rig.repo.WriteFile(".gitignore", "dist/\n")
				z12AddNamedCheckGroup(t, rig.repo)
				workers := rig.startWorkersHolding([]string{executionNode}, 2, gateEnv+"="+gate)
				defer stopAll(t, workers)
				args := append([]string{"release", "--return-endpoint", rig.returnURL}, executionModeArgs(mode)...)
				started := rig.repo.StartReleaseEnv(rig.env(gateEnv+"="+gate), args...)
				require.Eventually(t, func() bool {
					_, alphaErr := os.Stat(gate + ".alpha.ready")
					_, betaErr := os.Stat(gate + ".beta.ready")
					return alphaErr == nil && betaErr == nil
				}, 20*time.Second, 25*time.Millisecond, "both members reach their gates")
				require.NoError(t, os.WriteFile(gate+"."+first, nil, 0o644))
				require.Eventually(t, func() bool {
					stdout, stderr := workers[0].proc.CapturedOutput()
					for _, ev := range executionEvents(harness.RunResult{Stdout: stdout, Stderr: stderr}) {
						if ev.Str("message") == "task finished" && ev.Str("status") == "succeeded" &&
							strings.HasSuffix(ev.Str("task"), ":"+first) {
							return true
						}
					}
					return false
				}, 10*time.Second, 25*time.Millisecond, "the first member successfully returns before the second is released")
				second := "beta"
				if first == "beta" {
					second = "alpha"
				}
				require.NoError(t, os.WriteFile(gate+"."+second, nil, 0o644))
				result := started.Wait()
				require.Zero(t, result.Code, "stdout:\n%s\nstderr:\n%s", result.Stdout, result.Stderr)
				assert.True(t, rig.repo.IsTagged("core@0.1.0"))
				assert.Contains(t, result.Stdout, `"label":"Alpha check"`)
				assert.Contains(t, result.Stdout, `"label":"Beta check"`)
				stdout, stderr := workers[0].proc.CapturedOutput()
				events := append(executionEvents(result), executionEvents(harness.RunResult{Stdout: stdout, Stderr: stderr})...)
				seen := map[string]bool{}
				for _, event := range events {
					switch event.Str("stage") {
					case "alpha", "beta":
						seen[event.Str("stage")] = true
					}
					assert.NotEqual(t, "checks", event.Str("stage"))
					assert.NotEqual(t, "checks", event.Str("label"))
				}
				assert.Equal(t, map[string]bool{"alpha": true, "beta": true}, seen)
			})
		}
	}
}

func z12AddNamedCheckGroup(t *testing.T, repo *harness.Repo) {
	t.Helper()
	raw, err := os.ReadFile(repo.Path("dispat.json"))
	require.NoError(t, err)
	var root map[string]any
	require.NoError(t, json.Unmarshal(raw, &root))
	spaces, ok := root["spaces"].(map[string]any)
	require.True(t, ok)
	libs, ok := spaces["libs"].(map[string]any)
	require.True(t, ok)
	flow, ok := libs["flow"].(map[string]any)
	require.True(t, ok)
	flow["checks"] = json.RawMessage(`{"group":["alpha","beta"],"after":"build"}`)
	encoded, err := json.Marshal(root)
	require.NoError(t, err)
	repo.WriteFile("dispat.json", string(encoded))
	repo.Commit("chore(core): group the checks")
}
