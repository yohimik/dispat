// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

// The provider cannot reach its deliberate failure before the consumer is
// running. Only the exit trap on that failure lets the consumer complete.
// Both workers see the same gate directory outside their private checkouts.
func independentSweepScript(dir string) string {
	const consumer = `"$gate/consumer"`
	return `gate=` + harness.ShQuote(dir) + `
case "$DISPAT_PACKAGE" in
  core)
    ` + stageRelationRendezvous(`"$gate/provider"`, consumer) + ` || exit 8
    trap 'touch "$gate/failed"' 0
    exit 7 ;;
  api)
    ` + stageRelationRendezvous(consumer, `"$gate/failed"`) + ` &&
    touch "$gate/done" ;;
  *) exit 9 ;;
esac`
}

func requireIndependentSweepFailure(t *testing.T, dir string, result harness.RunResult) {
	t.Helper()
	require.Equal(t, 1, result.Code, "stdout:\n%s\nstderr:\n%s", result.Stdout, result.Stderr)
	finished, ok := executionLine(result, "run finished")
	require.True(t, ok, "stdout:\n%s\nstderr:\n%s", result.Stdout, result.Stderr)
	require.EqualValues(t, 1, finished["failed"])
	require.EqualValues(t, 1, finished["ran"])
	require.EqualValues(t, 0, finished["skipped"])
	require.FileExists(t, filepath.Join(dir, "done"))
}

func independentSweepRepo(t *testing.T, cfg models.File) *harness.Repo {
	t.Helper()
	repo := harness.New(t)
	cfg.Dependencies = []models.DependencyConfig{{Consumer: "api", Provider: "core"}}
	repo.WriteConfigModel(cfg)
	for _, name := range executionSweepPackages {
		repo.SeedPackage("packages", name)
	}
	repo.Commit("feat(core,api,web): declare a provider and one consumer")
	return repo
}

func TestRunIgnoreOrderKeepsConsumerRunningThroughProviderFailure(t *testing.T) {
	dir := t.TempDir()
	cfg := libsConfig(echoBuild, 2)
	cfg.Scripts["probe"] = models.Script{independentSweepScript(dir)}
	repo := independentSweepRepo(t, cfg)
	result := repo.RunScript("probe", "--package", "core", "--consumers", "--ignore-order")
	requireIndependentSweepFailure(t, dir, result)
}

func TestRunIgnoreOrderKeepsArrayOrderAndIsolatesExportsAtOneSlot(t *testing.T) {
	for _, test := range []struct {
		flag string
		want string
	}{
		{"--ignore-order=false", "provider/provider"},
		{"--ignore-order", "absent/absent"},
	} {
		t.Run(test.flag, func(t *testing.T) {
			cfg := libsConfig(echoBuild, 1)
			cfg.Scripts["probe"] = models.Script{
				`echo "$DISPAT_PACKAGE" > first && if [ "$DISPAT_PACKAGE" = core ]; then echo "STAMP=provider" >> "$DISPAT_ARTIFACT"; fi`,
				`test "$(cat first)" = "$DISPAT_PACKAGE" && case "$DISPAT_PACKAGE" in
  core) grep -qx STAMP=provider "$DISPAT_OUTPUT" && touch ../../core-done && exit 7 ;;
  api) test -f ../../core-done && printf '%s/%s' "${DISPAT_ARTIFACT_STAMP:-absent}" "${DISPAT_OUTPUT_STAMP:-absent}" > ../../seen ;;
  *) exit 9 ;;
esac`,
				`test "$DISPAT_PACKAGE" != core || touch ../../past-failure`,
			}
			repo := independentSweepRepo(t, cfg)
			result := repo.Command("probe", "--package", "core,api", test.flag, "--on-error", "continue")
			require.Equal(t, 1, result.Code, "stdout:\n%s\nstderr:\n%s", result.Stdout, result.Stderr)
			seen, err := os.ReadFile(repo.Path("seen"))
			require.NoError(t, err)
			require.Equal(t, test.want, string(seen))
			require.NoFileExists(t, repo.Path("past-failure"))
		})
	}
}

func TestExecutionRunIgnoreOrderOnChoreographers(t *testing.T) {
	for _, mode := range []string{"compilation", "interpretation", "hybrid"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			rig := newExecutionSweepRig(t, independentSweepScript(dir), executionSweepPinnedToWorkers)
			workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 1)
			defer stopAll(t, workers)

			result := rig.sweep(nil, "--ignore-order", "--package", "core,api", "--distribution-mode", mode)
			requireIndependentSweepFailure(t, dir, result)
			outcomes := executionTaskOutcomes(result)
			require.Equal(t, "failed", outcomes["core"].Str("computation"))
			require.Equal(t, "completed", outcomes["api"].Str("computation"))
			require.ElementsMatch(t, []string{executionNode, executionSecondNode},
				[]string{outcomes["core"].Str("worker"), outcomes["api"].Str("worker")})
			var listed []string
			for _, event := range executionEvents(result) {
				if event.Str("message") == "task outcome" {
					listed = append(listed, event.Package())
				}
			}
			require.Equal(t, []string{"core", "api"}, listed)
		})
	}
}
