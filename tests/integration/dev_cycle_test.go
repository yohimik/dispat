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
	"fmt"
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

// placeDevCycleBuilds places every build on one choreographer reading
// mailbox.
func placeDevCycleBuilds(mailbox string) func(*models.File) {
	return func(cfg *models.File) {
		cfg.Scripts["build"] = models.Script{executionRecordingScript}
		cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyBoth)
		cfg.Execution = &models.ExecutionConfig{SecretEnv: executionSecretEnv,
			Workers:  []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
			Timeouts: &models.ExecutionTimeoutsConfig{Preflight: 30}}
	}
}

// releaseDevCycle releases repo under devCycleRunLimit: here, or with the
// choreographer reading mailbox where there is one.
func releaseDevCycle(t *testing.T, repo *harness.Repo, mailbox string) harness.RunResult {
	t.Helper()
	if mailbox == "" {
		return repo.StartRelease().WaitFor(devCycleRunLimit)
	}
	rig := newExecutionRigOver(t, repo, mailbox)
	workers := rig.startWorkers([]string{executionNode}, devCycleWorkerCapacity)
	res := repo.StartCommandEnv(rig.env(), "release", "--return-endpoint", rig.returnURL).WaitFor(devCycleRunLimit)
	stopAll(t, workers)
	return res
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
				adjust = placeDevCycleBuilds(mailbox)
			}
			writeDevCycleWorkspace(t, repo, failFile, adjust)

			res := releaseDevCycle(t, repo, mailbox)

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
			assert.True(t, isDeferredPickupReported(res.Events, "lib", "testutils"),
				"the run says that lib gave up testutils's new version; stdout:\n%s", res.Stdout)
			testutils, err := os.ReadFile(repo.Path("packages", "tools", "testutils", "package.json"))
			require.NoError(t, err)
			assert.Contains(t, string(testutils), `"@acme/lib": "1.0.1"`)
		})
	}
}

// devCyclePairCase is one workspace of two packages that dev-depend on each
// other, with what each package's manifest must name afterwards.
type devCyclePairCase struct {
	name          string
	isDistributed bool
	isFatal       bool
	commits       []string
	tags          []string
	manifests     map[string][]string
}

// writeDevCyclePairWorkspace lays out `core`, `app` depending on it, and
// `fixtures`, with `app` and `fixtures` dev-depending on each other, every
// space building its consumers under `none` and reconciling exact ranges,
// and `core`'s prepublication gate failing while failFile exists.
func writeDevCyclePairWorkspace(t *testing.T, repo *harness.Repo, failFile string, commits []string,
	adjust func(*models.File)) {
	t.Helper()
	cfg := harness.BaseFile(devCycleConcurrency)
	cfg.Scripts = map[string]models.Script{
		"build":   {`true`},
		"gate":    {`[ "$DISPAT_PACKAGE" != core ] || [ ! -f ` + harness.ShQuote(failFile) + ` ]`},
		"publish": {`true`},
	}
	flow := &models.SpaceFlowConfig{Build: []string{"build"}, BeforePublish: []string{"gate"},
		Publish: []string{"publish"}}
	none := &models.StageRelation{Build: models.StageWaitNone}
	versions := &models.AutoVersionConfig{Range: "exact"}
	cfg.Spaces = map[string]models.SpaceConfig{
		"libs":  {Path: models.PathList{"packages/libs"}, Flow: flow, AutoVersion: versions, IsBuildWaitingPublish: none},
		"tools": {Path: models.PathList{"packages/tools"}, Flow: flow, AutoVersion: versions, IsBuildWaitingPublish: none},
	}
	cfg.Dependencies = []models.DependencyConfig{
		{Consumer: "app", Provider: "core"},
		{Consumer: "app", Provider: "fixtures", Kind: "devDependencies"},
		{Consumer: "fixtures", Provider: "app", Kind: "devDependencies"},
	}
	adjust(&cfg)
	repo.WriteConfigModel(cfg)
	repo.WriteFile("packages/libs/core/package.json", `{"name": "@acme/core", "version": "1.0.0"}`)
	repo.WriteFile("packages/libs/app/package.json", `{"name": "@acme/app", "version": "1.0.0",
  "dependencies": {"@acme/core": "1.0.0"}, "devDependencies": {"@acme/fixtures": "1.0.0"}}`)
	repo.WriteFile("packages/tools/fixtures/package.json", `{"name": "@acme/fixtures", "version": "1.0.0",
  "devDependencies": {"@acme/app": "1.0.0"}}`)
	repo.Commit("chore: lay out the workspace")
	for _, name := range []string{"core", "app", "fixtures"} {
		repo.Git("tag", name+"@1.0.0")
	}
	for i, message := range commits {
		repo.WriteFile(fmt.Sprintf("packages/%s/change-%d.txt", devCyclePairFolders[strings.SplitN(
			strings.SplitN(message, "(", 2)[1], ")", 2)[0]], i), "x\n")
		repo.Commit(message)
	}
}

// devCyclePairFolders is each package's folder under packages/.
var devCyclePairFolders = map[string]string{"core": "libs/core", "app": "libs/app", "fixtures": "tools/fixtures"}

// TestReleaseDevCycleKeepsEveryPickupThatClosesNoCycle: `app` depends on
// `core`, and `app` and `fixtures` dev-depend on each other, both version
// stages reconciling the other's range and no build waiting over the cycle.
// A picked-up version is given up only while its wait would close a cycle,
// in the plan's order and first by a package with a cause of its own, so the
// outcome never depends on which package publishes first. Checker C's case,
// `feat(fixtures)` and `feat(core)^`: `fixtures`, which has a cause of its
// own, gives up `app`'s new version, and `app`, whose only other cause is
// `core`'s contribution, keeps `fixtures`'s: it publishes on it whether or not
// `core` fails. Checker A's case, `feat(app)` and `feat(fixtures)`: `app`,
// first in the plan's order, gives up `fixtures`'s new version, and
// `fixtures` waits for `app`'s and names it. Each runs here and with the
// builds on a choreographer, under a hard time limit.
func TestReleaseDevCycleKeepsEveryPickupThatClosesNoCycle(t *testing.T) {
	cChecker := []string{"feat(fixtures): x", "feat(core)^: y"}
	aChecker := []string{"feat(app): x", "feat(fixtures): y"}
	cases := []devCyclePairCase{
		{name: "checker C's case", commits: cChecker,
			tags: []string{"core@1.1.0", "app@1.0.1", "fixtures@1.1.0"},
			manifests: map[string][]string{"libs/app": {`"@acme/core": "1.1.0"`, `"@acme/fixtures": "1.1.0"`},
				"tools/fixtures": {`"@acme/app": "1.0.0"`}}},
		{name: "checker C's case, core fails", commits: cChecker, isFatal: true,
			tags: []string{"app@1.0.1", "fixtures@1.1.0"},
			manifests: map[string][]string{"libs/app": {`"@acme/core": "1.0.0"`, `"@acme/fixtures": "1.1.0"`},
				"tools/fixtures": {`"@acme/app": "1.0.0"`}}},
		{name: "checker A's case", commits: aChecker,
			tags: []string{"app@1.1.0", "fixtures@1.1.0"},
			manifests: map[string][]string{"libs/app": {`"@acme/fixtures": "1.0.0"`},
				"tools/fixtures": {`"@acme/app": "1.1.0"`}}},
	}
	for _, c := range cases {
		for _, isDistributed := range []bool{false, true} {
			c, name := c, c.name
			if isDistributed {
				name += ", distributed"
			}
			t.Run(name, func(t *testing.T) {
				repo := harness.New(t)
				failFile := filepath.Join(t.TempDir(), "fail-core")
				if c.isFatal {
					require.NoError(t, os.WriteFile(failFile, nil, 0o644))
				}
				var mailbox string
				adjust := func(*models.File) {}
				if isDistributed {
					mailbox = executionMailbox(t)
					adjust = placeDevCycleBuilds(mailbox)
				}
				writeDevCyclePairWorkspace(t, repo, failFile, c.commits, adjust)

				res := releaseDevCycle(t, repo, mailbox)

				assert.False(t, harness.IsCodePresent(res.Events, "E233"), "stdout:\n%s", res.Stdout)
				assert.False(t, harness.IsCodePresent(res.Events, "W194"), "stdout:\n%s", res.Stdout)
				wantCode := 0
				if c.isFatal {
					wantCode = 1
				}
				require.Equal(t, wantCode, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
				for _, tag := range c.tags {
					assert.True(t, repo.IsTagged(tag), "tags: %v", repo.TagList())
				}
				for folder, lines := range c.manifests {
					manifest, err := os.ReadFile(repo.Path("packages", folder, "package.json"))
					require.NoError(t, err)
					for _, line := range lines {
						assert.Contains(t, string(manifest), line, folder)
					}
				}
			})
		}
	}
}

// isDeferredPickupReported reports whether the run logged that the package
// gave up the provider's new version for the run (§19.3).
func isDeferredPickupReported(events []harness.Event, pkg, provider string) bool {
	for _, e := range events {
		if e.Package() == pkg && e.Str("provider") == provider && strings.Contains(e.Str("message"), "given up for this run") {
			return true
		}
	}
	return false
}
