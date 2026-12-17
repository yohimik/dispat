//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 60, continued: which contributions survive a failure (SPEC 19.3,
// vectors 70 and 79). `docs` consumes `ui`, which consumes `core`, and the
// plan comes from `feat(core)^^` alone, so `docs` is in it only through the
// contribution `core` makes through `ui`. When `ui`'s publication fails, that
// contribution still reaches `docs` over an `optionalDependencies` edge, a
// kind outside publish.blockingKinds, so `docs` publishes on `ui`'s baseline
// and its version frame waits for `ui`'s outcome rather than reading the
// planned version that never shipped. Over a `dependencies` edge the same
// failure cuts the contribution, and `docs` is blocked with W194.
//
// When `docs`'s build reads `ui`'s folder before `ui` fails or is blocked, and
// that folder is restored, the restoration is no change to what `docs` was
// built from: `docs` still publishes, on one machine and when its build ran
// on another.

import (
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
	contributionBaselineVersion = "1.0.0"
	contributionBuildSleep      = 100 * time.Millisecond
	contributionGateSleep       = 200 * time.Millisecond
	contributionConcurrency     = 4
	// contributionWorkerCapacity is the one choreographer's slots in the
	// distributed case: room for every build at once.
	contributionWorkerCapacity = 2
)

// contributionRig is `core <- ui <- docs`, every package released once at
// 1.0.0 and reconciling its manifests natively, so `docs`'s version frame
// writes the `ui` version it picks up. `ui`'s prepublication gate fails while
// failFile exists.
type contributionRig struct {
	repo     *harness.Repo
	registry string
	failFile string
}

func newContributionRig(t *testing.T, docsKind string) *contributionRig {
	t.Helper()
	r := harness.New(t)
	dir := t.TempDir()
	rig := &contributionRig{repo: r, registry: filepath.Join(dir, "registry"), failFile: filepath.Join(dir, "fail-ui")}
	upload := `printf '%s\n' "$DISPAT_PACKAGE@$DISPAT_NEW_VERSION" >> ` + harness.ShQuote(rig.registry)
	gate := `if [ "$DISPAT_PACKAGE" = ui ] && [ -f ` + harness.ShQuote(rig.failFile) + ` ]; then exit 1; fi`
	cfg := harness.BaseFile(contributionConcurrency)
	cfg.Scripts = map[string]models.Script{
		"build": {r.TsmarkScript("timeline.log", "$DISPAT_PACKAGE-build", contributionBuildSleep)},
		"gate": {r.TsmarkCommandScript(harness.TsmarkCommandOptions{LogFile: "timeline.log",
			Label: "$DISPAT_PACKAGE-prepublish", Sleep: contributionGateSleep, Command: gate})},
		"publish": {upload},
	}
	cfg.Spaces = map[string]models.SpaceConfig{
		"libs": {Path: models.PathList{"packages/libs"}, IsBuildWaitingPublish: models.StageRelationOf(false),
			AutoVersion: &models.AutoVersionConfig{Match: []string{"workspace:*"}},
			Flow: &models.SpaceFlowConfig{Build: []string{"build"}, BeforePublish: []string{"gate"},
				Publish: []string{"publish"}}},
	}
	cfg.Dependencies = []models.DependencyConfig{
		{Consumer: "ui", Provider: "core"}, {Consumer: "docs", Provider: "ui", Kind: docsKind},
	}
	r.WriteConfigModel(cfg)
	r.WriteFile("packages/libs/core/package.json",
		`{"name": "@acme/core", "version": "`+contributionBaselineVersion+`"}`)
	r.WriteFile("packages/libs/ui/package.json", `{"name": "@acme/ui", "version": "`+
		contributionBaselineVersion+`", "dependencies": {"@acme/core": "workspace:*"}}`)
	r.WriteFile("packages/libs/docs/package.json", `{"name": "@acme/docs", "version": "`+
		contributionBaselineVersion+`", "`+docsKind+`": {"@acme/ui": "workspace:*"}}`)
	r.Commit("chore: lay out the workspace")
	for _, name := range []string{"core", "ui", "docs"} {
		r.Git("tag", name+"@"+contributionBaselineVersion)
	}
	r.WriteFile("packages/libs/core/change.txt", "x\n")
	r.Commit("feat(core)^^: the change reaches docs through ui")
	return rig
}

func (c *contributionRig) uploads(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(c.registry)
	if os.IsNotExist(err) {
		return ""
	}
	require.NoError(t, err)
	return string(data)
}

func (c *contributionRig) docsManifest(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(c.repo.Path("packages", "libs", "docs", "package.json"))
	require.NoError(t, err)
	return string(data)
}

// TestReleaseContributionPassesAFailedOptionalDependency: vector 79. `ui`
// fails; `docs`, which reaches it only over an optional edge, keeps `core`'s
// contribution and publishes naming `ui`'s baseline. Its build, which follows
// its version frame, starts only after `ui`'s publication frame has ended.
// The next run releases `ui` alone, as a catch-up from `core`: `core`
// delivered its contribution to `docs` in the first run, and `ui` owes `docs`
// nothing of its own.
func TestReleaseContributionPassesAFailedOptionalDependency(t *testing.T) {
	rig := newContributionRig(t, "optionalDependencies")
	require.NoError(t, os.WriteFile(rig.failFile, nil, 0o644))

	res := rig.repo.Release()
	require.Equal(t, 1, res.Code, "ui's failure fails the run\nstdout:\n%s", res.Stdout)
	assert.False(t, harness.IsCodePresentForPackage(res.Events, "W194", "docs"), "stdout:\n%s", res.Stdout)
	assert.True(t, rig.repo.IsTagged("core@1.1.0"), "tags: %v", rig.repo.TagList())
	assert.True(t, rig.repo.IsTagged("docs@1.0.1"), "tags: %v", rig.repo.TagList())
	assert.Zero(t, rig.repo.TagCount("ui@1.0.1"))
	assert.Contains(t, rig.uploads(t), "docs@1.0.1")
	assert.NotContains(t, rig.uploads(t), "ui@")
	manifest := rig.docsManifest(t)
	assert.Contains(t, manifest, `"@acme/ui": "^1.0.0"`, "docs names what ui has published")
	assert.NotContains(t, manifest, `"@acme/ui": "^1.0.1"`, "docs never names ui's planned version")

	tl := rig.repo.Timeline("timeline.log")
	harness.AssertSequential(t, harness.Find(t, tl, "ui-prepublish"), harness.Find(t, tl, "docs-build"))

	require.NoError(t, os.Remove(rig.failFile))
	retry := rig.repo.Release()
	require.Zero(t, retry.Code, "stdout:\n%s", retry.Stdout)
	assert.True(t, harness.IsCodePresentForPackage(retry.Events, "W193", "ui"), "stdout:\n%s", retry.Stdout)
	assert.True(t, rig.repo.IsTagged("ui@1.0.1"), "tags: %v", rig.repo.TagList())
	assert.Equal(t, 1, strings.Count(rig.uploads(t), "docs@"), "registry:\n%s", rig.uploads(t))
	assert.Equal(t, 2, rig.repo.TagCount("docs@"), "tags: %v", rig.repo.TagList())
}

// TestReleaseContributionCutByAFailedRequiredDependency: vector 70's edge
// under vector 79's plan. Over `dependencies` the contribution reaches `docs`
// only through `ui`, a package it depends on over publish.blockingKinds, so
// `ui`'s failure blocks `docs`: W194 names `ui`, nothing of `docs` is
// uploaded or tagged, and the next run releases both at their planned
// versions.
func TestReleaseContributionCutByAFailedRequiredDependency(t *testing.T) {
	rig := newContributionRig(t, "dependencies")
	require.NoError(t, os.WriteFile(rig.failFile, nil, 0o644))

	res := rig.repo.Release()
	require.Equal(t, 1, res.Code, "stdout:\n%s", res.Stdout)
	assert.True(t, harness.IsCodePresentForPackage(res.Events, "W194", "docs"), "stdout:\n%s", res.Stdout)
	assert.Contains(t, blockedReason(res.Events, "docs"), "provider ui")
	assert.True(t, rig.repo.IsTagged("core@1.1.0"), "tags: %v", rig.repo.TagList())
	assert.Zero(t, rig.repo.TagCount("docs@1.0.1"))
	assert.NotContains(t, rig.uploads(t), "docs@")

	require.NoError(t, os.Remove(rig.failFile))
	retry := rig.repo.Release()
	require.Zero(t, retry.Code, "stdout:\n%s", retry.Stdout)
	assert.True(t, rig.repo.IsTagged("ui@1.0.1"), "tags: %v", rig.repo.TagList())
	assert.True(t, rig.repo.IsTagged("docs@1.0.1"), "tags: %v", rig.repo.TagList())
}

// restoredContributionCase is one shape of vector 79's plan in which
// `docs`'s build reads `ui`'s folder, `ui`'s version edit included, before
// `ui` fails or is blocked and its folder is restored. `docs` sits in a space
// of its own that reconciles no manifest, so its version frame reads nothing
// of `ui` and waits for nothing of it, while its build reads `ui`'s build (the
// `build` relation). A gate waits until `docs`'s build has started and then
// fails: `ui`'s own prepublication gate, or a gate of `theme`, a provider of
// `ui` whose relation blocks its consumers, so that `ui` is skipped after its
// build. `theme`'s gate is its test stage, which runs beside the builds, or,
// with isProviderGatePrepublish, its prepublication gate. A publication holds
// one of the first node's slots for its whole frame, hooks included, and
// `ui`'s version frame needs one too, so that case gives the first node two
// slots (execution.concurrency defaults to one). `revertOnFail` restores every
// folder that failed or was skipped. isDistributed places the builds and tests
// on a choreographer while publication stays here.
type restoredContributionCase struct {
	name                     string
	isBlocked                bool
	isDistributed            bool
	isProviderGatePrepublish bool
}

// restoredContributionFirstNodeCapacity is the first node's slots in the case
// whose provider fails at its prepublication gate: one for the publication
// waiting at the gate and one for `ui`'s version frame beside it.
const restoredContributionFirstNodeCapacity = 2

// failing is the package whose gate fails.
func (c restoredContributionCase) failing() string {
	if c.isBlocked {
		return "theme"
	}
	return "ui"
}

// writeRestoredContributionWorkspace lays the case's workspace out in repo
// and returns the file its publications are uploaded to.
func writeRestoredContributionWorkspace(t *testing.T, repo *harness.Repo, scenario restoredContributionCase,
	adjust func(*models.File)) string {
	t.Helper()
	gate := t.TempDir()
	registry := filepath.Join(gate, "registry")
	building := harness.ShQuote(filepath.Join(gate, "docs.building"))
	cfg := harness.BaseFile(contributionConcurrency)
	cfg.Scripts = map[string]models.Script{
		"build": {repo.TsmarkCommandScript(harness.TsmarkCommandOptions{LogFile: "timeline.log",
			Label: "$DISPAT_PACKAGE-build", Sleep: contributionBuildSleep,
			Command: `[ "$DISPAT_PACKAGE" != docs ] || touch ` + building})},
		"gate": {repo.TsmarkCommandScript(harness.TsmarkCommandOptions{LogFile: "timeline.log",
			Label: "$DISPAT_PACKAGE-gate", Command: `[ "$DISPAT_PACKAGE" != ` + scenario.failing() +
				` ] || { ` + lockLossWait("[ -f "+building+" ]") + `; exit 1; }`})},
		"publish": {`printf '%s\n' "$DISPAT_PACKAGE@$DISPAT_NEW_VERSION" >> ` + harness.ShQuote(registry)},
	}
	libraryFlow := &models.SpaceFlowConfig{Build: []string{"build"}, BeforePublish: []string{"gate"},
		Publish: []string{"publish"}}
	cfg.Spaces = map[string]models.SpaceConfig{
		"libs": {Path: models.PathList{"packages/libs"}, IsBuildWaitingPublish: models.StageRelationOf(false),
			RevertOnFail: models.Bool(true), AutoVersion: &models.AutoVersionConfig{Match: []string{"workspace:*"}},
			Flow: libraryFlow},
		"site": {Path: models.PathList{"packages/site"}, IsBuildWaitingPublish: models.StageRelationOf(false),
			Flow: &models.SpaceFlowConfig{Build: []string{"build"}, Publish: []string{"publish"}}},
	}
	cfg.Dependencies = []models.DependencyConfig{
		{Consumer: "ui", Provider: "core"}, {Consumer: "docs", Provider: "ui", Kind: "optionalDependencies"},
	}
	if scenario.isBlocked {
		cfg.Spaces["themes"] = models.SpaceConfig{Path: models.PathList{"packages/themes"},
			IsBuildWaitingPublish: &models.StageRelation{Build: models.StageWaitBuild, IsBlocking: models.Bool(true)},
			RevertOnFail:          models.Bool(true), Flow: &models.SpaceFlowConfig{Build: []string{"build"},
				Test: []string{"gate"}, Publish: []string{"publish"}}}
		if scenario.isProviderGatePrepublish {
			cfg.Spaces["themes"].Flow.Test, cfg.Spaces["themes"].Flow.BeforePublish = nil, []string{"gate"}
		}
		cfg.Dependencies = append(cfg.Dependencies, models.DependencyConfig{Consumer: "ui", Provider: "theme"})
	}
	adjust(&cfg)
	repo.WriteConfigModel(cfg)
	repo.WriteFile("packages/libs/core/package.json",
		`{"name": "@acme/core", "version": "`+contributionBaselineVersion+`"}`)
	repo.WriteFile("packages/libs/ui/package.json", `{"name": "@acme/ui", "version": "`+
		contributionBaselineVersion+`", "dependencies": {"@acme/core": "workspace:*"}}`)
	repo.WriteFile("packages/site/docs/package.json",
		`{"name": "@acme/docs", "version": "`+contributionBaselineVersion+`"}`)
	packages := []string{"core", "ui", "docs"}
	if scenario.isBlocked {
		repo.WriteFile("packages/themes/theme/package.json",
			`{"name": "@acme/theme", "version": "`+contributionBaselineVersion+`"}`)
		packages = append(packages, "theme")
	}
	repo.Commit("chore: lay out the workspace")
	for _, name := range packages {
		repo.Git("tag", name+"@"+contributionBaselineVersion)
	}
	if scenario.isBlocked {
		repo.WriteFile("packages/themes/theme/change.txt", "x\n")
		repo.Commit("fix(theme): a change of the theme's own")
	}
	repo.WriteFile("packages/libs/core/change.txt", "x\n")
	repo.Commit("feat(core)^^: the change reaches docs through ui")
	return registry
}

// placeRestoredContributionBuilds places the builds and tests on one
// choreographer reading mailbox, and records where each build ran.
func placeRestoredContributionBuilds(mailbox string) func(*models.File) {
	return func(cfg *models.File) {
		cfg.Scripts["build"] = append(models.Script{executionRecordingScript}, cfg.Scripts["build"]...)
		cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker, Publish: models.RunOnlyBoth}
		cfg.Execution = &models.ExecutionConfig{
			SecretEnv: executionSecretEnv,
			Workers:   []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
			Timeouts:  &models.ExecutionTimeoutsConfig{Preflight: 30},
		}
	}
}

// releaseRestoredContribution runs the case's release: here, or with one
// choreographer that must have built `docs`.
func releaseRestoredContribution(t *testing.T, repo *harness.Repo, scenario restoredContributionCase,
	mailbox string) harness.RunResult {
	t.Helper()
	if !scenario.isDistributed {
		return repo.Release()
	}
	execution := newExecutionRigOver(t, repo, mailbox)
	workers := execution.startWorkers([]string{executionNode}, contributionWorkerCapacity)
	res := execution.release()
	stopAll(t, workers)
	assert.Equal(t, executionNode, execution.nodesByPackage()["docs"],
		"docs built on the choreographer: %v", execution.runs())
	return res
}

// TestReleaseContributionSurvivesTheRestorationOfAFailedOptionalDependency:
// vector 79 where `docs`'s build read `ui`'s folder, `ui`'s version edit
// included, before `ui` failed at its prepublication gate, or was skipped
// behind a blocking provider whose test or prepublication gate failed, and
// `revertOnFail` restored that folder. The restoration takes back a
// version that never shipped and is no change to what `docs` was built from,
// so `docs` publishes without W194 or E227, here and with its build on a
// choreographer, and `ui`'s folder is back at its baseline.
func TestReleaseContributionSurvivesTheRestorationOfAFailedOptionalDependency(t *testing.T) {
	for _, scenario := range []restoredContributionCase{
		{name: "ui fails, local"},
		{name: "ui fails, distributed", isDistributed: true},
		{name: "ui blocked, local", isBlocked: true},
		{name: "ui blocked, distributed", isBlocked: true, isDistributed: true},
		{name: "ui blocked at the provider's prepublication gate, distributed", isBlocked: true,
			isDistributed: true, isProviderGatePrepublish: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			repo := harness.New(t)
			var mailbox string
			adjust := func(*models.File) {}
			if scenario.isDistributed {
				mailbox = executionMailbox(t)
				place := placeRestoredContributionBuilds(mailbox)
				adjust = func(cfg *models.File) {
					place(cfg)
					if scenario.isProviderGatePrepublish {
						cfg.Execution.Concurrency = models.Int(restoredContributionFirstNodeCapacity)
					}
				}
			}
			registry := writeRestoredContributionWorkspace(t, repo, scenario, adjust)

			res := releaseRestoredContribution(t, repo, scenario, mailbox)

			require.Equal(t, 1, res.Code, "the failure fails the run\nstdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
			assert.False(t, harness.IsCodePresentForPackage(res.Events, executionIntegrityCode, "docs"),
				"the restoration of ui's folder withholds nothing\nstdout:\n%s", res.Stdout)
			assert.False(t, harness.IsCodePresentForPackage(res.Events, "W194", "docs"), "stdout:\n%s", res.Stdout)
			assert.Equal(t, scenario.isBlocked, harness.IsCodePresentForPackage(res.Events, "W194", "ui"),
				"stdout:\n%s", res.Stdout)
			tl := repo.Timeline("timeline.log")
			assert.True(t, harness.Find(t, tl, "docs-build").Start.Before(
				harness.Find(t, tl, scenario.failing()+"-gate").End),
				"docs's build read ui's folder before %s failed", scenario.failing())
			assert.True(t, repo.IsTagged("core@1.1.0"), "tags: %v", repo.TagList())
			assert.True(t, repo.IsTagged("docs@1.0.1"), "tags: %v", repo.TagList())
			assert.Zero(t, repo.TagCount("ui@1.0.1"))
			uploads, err := os.ReadFile(registry)
			require.NoError(t, err)
			assert.Contains(t, string(uploads), "docs@1.0.1")
			assert.NotContains(t, string(uploads), "ui@")
			manifest, err := os.ReadFile(repo.Path("packages", "libs", "ui", "package.json"))
			require.NoError(t, err)
			assert.Contains(t, string(manifest), `"version": "`+contributionBaselineVersion+`"`,
				"ui's folder is restored")
		})
	}
}

// TestExecutionContributionRestorationStillReportsALaterWrite: the
// restoration of `ui`'s folder is admitted as exactly what it rewrote. When
// `docs`'s own prepublication hook then writes a file into `ui`'s folder,
// `docs`'s check reads that write as a change to what it was built from and
// withholds `docs` with E227, as it would without the restoration.
func TestExecutionContributionRestorationStillReportsALaterWrite(t *testing.T) {
	scenario := restoredContributionCase{isDistributed: true}
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	place := placeRestoredContributionBuilds(mailbox)
	registry := writeRestoredContributionWorkspace(t, repo, scenario, func(cfg *models.File) {
		place(cfg)
		cfg.Scripts["stray"] = models.Script{`printf 'stray\n' > ../../libs/ui/stray.txt`}
		site := cfg.Spaces["site"]
		site.Flow.BeforePublish = []string{"stray"}
		cfg.Spaces["site"] = site
	})

	res := releaseRestoredContribution(t, repo, scenario, mailbox)

	require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.True(t, harness.IsCodePresentForPackage(res.Events, executionIntegrityCode, "docs"),
		"a write into the restored folder after its restoration is reported\nstdout:\n%s", res.Stdout)
	assert.Contains(t, res.Stdout, "changed after it was built (packages/libs/ui/stray.txt)",
		"the restoration's own rewrite of ui's manifest is not among the changes")
	assert.Zero(t, repo.TagCount("docs@1.0.1"), "tags: %v", repo.TagList())
	uploads, err := os.ReadFile(registry)
	require.NoError(t, err)
	assert.NotContains(t, string(uploads), "docs@")
}
