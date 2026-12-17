//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 60, continued: a cycle through devDependencies (SPEC 13.1, vectors 99a
// and 99d). `lib` depends on `core`, `testutils` depends on `lib`, and `lib`
// dev-depends on `testutils`, a cycle that is not one for E200. The plan comes
// from `feat(core)^^` alone, so `lib` has no cause of its own that survives
// every failure. The publication order puts `testutils` after `lib`, so `lib`
// cannot wait for `testutils`'s outcome without waiting for itself: it neither
// waits for nor takes up `testutils`'s new version in this run, publishes
// first on `core`'s, and keeps the `testutils` version that was published
// before the run. `testutils`'s space builds its consumers under `none`, so
// no build waits over the dev edge either (section 13.11, condition 4).

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	// devCycleRunLimit fails a run that hangs instead of letting it hold the
	// suite: the release finishes in a few seconds.
	devCycleRunLimit       = 60 * time.Second
	devCycleConcurrency    = 4
	devCycleWorkerCapacity = 2
)

// writeDevCycleWorkspace lays out the cycle at 1.0.0 with exact ranges that
// the version stage rewrites, and `core`'s prepublication gate failing while
// failFile exists.
func writeDevCycleWorkspace(t *testing.T, repo *harness.Repo, failFile string, adjust func(*models.File)) {
	t.Helper()
	cfg := harness.BaseFile(devCycleConcurrency)
	cfg.Scripts = map[string]models.Script{
		"build":   {`true`},
		"gate":    {`[ "$DISPAT_PACKAGE" != core ] || [ ! -f ` + harness.ShQuote(failFile) + ` ]`},
		"publish": {`true`},
	}
	flow := &models.SpaceFlowConfig{Build: []string{"build"}, BeforePublish: []string{"gate"},
		Publish: []string{"publish"}}
	versions := &models.AutoVersionConfig{Range: "exact"}
	cfg.Spaces = map[string]models.SpaceConfig{
		"libs": {Path: models.PathList{"packages/libs"}, Flow: flow, AutoVersion: versions},
		"tools": {Path: models.PathList{"packages/tools"}, Flow: flow, AutoVersion: versions,
			IsBuildWaitingPublish: &models.StageRelation{Build: models.StageWaitNone}},
	}
	cfg.Dependencies = []models.DependencyConfig{
		{Consumer: "lib", Provider: "core"}, {Consumer: "testutils", Provider: "lib"},
		{Consumer: "lib", Provider: "testutils", Kind: "devDependencies"},
	}
	adjust(&cfg)
	repo.WriteConfigModel(cfg)
	repo.WriteFile("packages/libs/core/package.json", `{"name": "@acme/core", "version": "1.0.0"}`)
	repo.WriteFile("packages/libs/lib/package.json", `{"name": "@acme/lib", "version": "1.0.0",
  "dependencies": {"@acme/core": "1.0.0"}, "devDependencies": {"@acme/testutils": "1.0.0"}}`)
	repo.WriteFile("packages/tools/testutils/package.json", `{"name": "@acme/testutils", "version": "1.0.0",
  "dependencies": {"@acme/lib": "1.0.0"}}`)
	repo.Commit("chore: lay out the workspace")
	for _, name := range []string{"core", "lib", "testutils"} {
		repo.Git("tag", name+"@1.0.0")
	}
	repo.WriteFile("packages/libs/core/change.txt", "x\n")
	repo.Commit("feat(core)^^: the change reaches lib and testutils")
}

// TestReleaseDevCycleLeavesTheBackPickupToALaterRelease: the cycle above,
// released here and with the builds on a choreographer, each with and
// without `core` failing, under a hard time limit. Nothing is refused with
// E233 and nothing waits for itself. Without a failure every package
// publishes, `testutils` on `lib`'s new version and `lib` on `core`'s and on
// the `testutils` version that was published before the run. With `core`
// failing, `lib` and `testutils` are blocked with W194 and nothing is tagged.
func TestReleaseDevCycleLeavesTheBackPickupToALaterRelease(t *testing.T) {
	for _, scenario := range []struct {
		name                   string
		isDistributed, isFatal bool
	}{
		{name: "here"}, {name: "here, core fails", isFatal: true},
		{name: "distributed", isDistributed: true},
		{name: "distributed, core fails", isDistributed: true, isFatal: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			repo := harness.New(t)
			failFile := filepath.Join(t.TempDir(), "fail-core")
			if scenario.isFatal {
				require.NoError(t, os.WriteFile(failFile, nil, 0o644))
			}
			var mailbox string
			adjust := func(*models.File) {}
			if scenario.isDistributed {
				mailbox = executionMailbox(t)
				adjust = func(cfg *models.File) {
					cfg.Scripts["build"] = models.Script{executionRecordingScript}
					cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyBoth)
					cfg.Execution = &models.ExecutionConfig{SecretEnv: executionSecretEnv,
						Workers:  []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
						Timeouts: &models.ExecutionTimeoutsConfig{Preflight: 30}}
				}
			}
			writeDevCycleWorkspace(t, repo, failFile, adjust)

			var res harness.RunResult
			if scenario.isDistributed {
				rig := newExecutionRigOver(t, repo, mailbox)
				workers := rig.startWorkers([]string{executionNode}, devCycleWorkerCapacity)
				res = repo.StartCommandEnv(rig.env(), "release", "--return-endpoint", rig.returnURL).
					WaitFor(devCycleRunLimit)
				stopAll(t, workers)
			} else {
				res = repo.StartRelease().WaitFor(devCycleRunLimit)
			}

			assert.False(t, harness.IsCodePresent(res.Events, "E233"), "stdout:\n%s", res.Stdout)
			if scenario.isFatal {
				require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
				assert.True(t, harness.IsCodePresentForPackage(res.Events, "W194", "lib"), "stdout:\n%s", res.Stdout)
				assert.True(t, harness.IsCodePresentForPackage(res.Events, "W194", "testutils"),
					"stdout:\n%s", res.Stdout)
				assert.ElementsMatch(t, []string{"core@1.0.0", "lib@1.0.0", "testutils@1.0.0"}, repo.TagList())
				return
			}
			require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
			for _, tag := range []string{"core@1.1.0", "lib@1.0.1", "testutils@1.0.1"} {
				assert.True(t, repo.IsTagged(tag), "tags: %v", repo.TagList())
			}
			lib, err := os.ReadFile(repo.Path("packages", "libs", "lib", "package.json"))
			require.NoError(t, err)
			assert.Contains(t, string(lib), `"@acme/core": "1.1.0"`)
			assert.Contains(t, string(lib), `"@acme/testutils": "1.0.0"`,
				"lib keeps the testutils version published before the run")
			testutils, err := os.ReadFile(repo.Path("packages", "tools", "testutils", "package.json"))
			require.NoError(t, err)
			assert.Contains(t, string(testutils), `"@acme/lib": "1.0.1"`)
		})
	}
}
