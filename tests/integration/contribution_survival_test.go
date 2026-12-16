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
