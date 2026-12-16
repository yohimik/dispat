//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 60, continued: where a speculative version frame may run. A blocked
// consumer's folder is restored only where the run owns it; the repository
// root and a folder holding another package's folder are never restored, and
// a published package's folder is staged whole by the release commit. A
// consumer in such a folder, or held by another package's folder, therefore
// keeps waiting for its provider's record: its edit over a planned version
// would otherwise stay in the working tree, or reach the pushed release
// commit through the published package that holds it.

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

// sharedFolderGateIterations bounds how long the provider's beforePublish
// waits for the consumer's build: long enough for a speculative build to
// arrive, short enough that a consumer which waits costs the test little.
const sharedFolderGateIterations = "40"

// interruptedSpeculationWait and interruptedSpeculationPoll bound how long the
// interruption test waits for the consumer's speculative build to start.
const (
	interruptedSpeculationWait = 15 * time.Second
	interruptedSpeculationPoll = 20 * time.Millisecond
)

// sharedFolderLayout places one consumer of `core` in a folder the run cannot
// restore alone, beside the package that publishes in the same run.
type sharedFolderLayout struct {
	// consumer is the package of `core` under test, at consumerPath.
	consumer, consumerPath string
	// publisher has a change of its own and publishes, at publisherPath.
	publisher, publisherPath string
	// nested is a package that sits inside the consumer's folder, or empty.
	nested, nestedPath string
}

type sharedFolderRig struct {
	repo     *harness.Repo
	remote   string
	registry string
	failFile string
	layout   sharedFolderLayout
}

func newSharedFolderRig(t *testing.T, layout sharedFolderLayout) *sharedFolderRig {
	t.Helper()
	r := harness.New(t)
	dir := t.TempDir()
	rig := &sharedFolderRig{repo: r, registry: filepath.Join(dir, "registry"), failFile: filepath.Join(dir, "fail-core"),
		layout: layout}
	rig.remote = r.AddBareRemote()
	upload := `printf '%s\n' "$DISPAT_PACKAGE@$DISPAT_NEW_VERSION" >> ` + harness.ShQuote(rig.registry)
	built := filepath.Join(dir, "built-"+layout.consumer)
	gate := "i=0; while [ ! -f " + harness.ShQuote(built) + " ] && [ $i -lt " + sharedFolderGateIterations +
		" ]; do sleep 0.05; i=$((i+1)); done; if [ -f " + harness.ShQuote(rig.failFile) + " ]; then exit 1; fi"
	cfg := harness.BaseFile(4)
	cfg.Scripts = map[string]models.Script{
		"build":     {"touch " + harness.ShQuote(dir) + `/built-"$DISPAT_PACKAGE"`},
		"core-gate": {gate},
		"publish":   {upload},
	}
	cfg.Flow = &models.SpaceFlowConfig{Build: []string{"build"}, Publish: []string{"publish"}}
	cfg.Spaces = map[string]models.SpaceConfig{
		"core": {Path: models.PathList{"packages/core"}, IsBuildWaitingPublish: models.StageRelationOf(false),
			Flow: &models.SpaceFlowConfig{Build: []string{"build"}, BeforePublish: []string{"core-gate"},
				Publish: []string{"publish"}}},
	}
	cfg.Packages = map[string]models.PackageConfig{
		layout.consumer: {Path: layout.consumerPath,
			AutoVersion: &models.AutoVersionConfig{Match: []string{"workspace:*"}}},
		layout.publisher: {Path: layout.publisherPath},
	}
	if layout.nested != "" {
		cfg.Packages[layout.nested] = models.PackageConfig{Path: layout.nestedPath}
	}
	cfg.Dependencies = []models.DependencyConfig{{Consumer: layout.consumer, Provider: "core"}}
	cfg.Commit = &models.CommitConfig{Enabled: models.Bool(true), Push: true}
	r.WriteConfigModel(cfg)
	r.WriteFile("packages/core/core/package.json", `{"name": "@acme/core", "version": "0.0.0"}`)
	r.WriteFile(filepath.Join(layout.consumerPath, "package.json"), `{"name": "@acme/`+layout.consumer+
		`", "version": "0.0.0", "dependencies": {"@acme/core": "workspace:*"}}`)
	r.WriteFile(filepath.Join(layout.publisherPath, "package.json"),
		`{"name": "@acme/`+layout.publisher+`", "version": "0.0.0"}`)
	if layout.nested != "" {
		r.WriteFile(filepath.Join(layout.nestedPath, "package.json"),
			`{"name": "@acme/`+layout.nested+`", "version": "0.0.0"}`)
	}
	r.Commit("chore: lay out the workspace")
	r.Git("push", "-q", "origin", "HEAD:refs/heads/"+harness.DefaultBranch)
	r.WriteFile(filepath.Join(layout.publisherPath, "change.txt"), "its own change\n")
	r.Commit("fix(" + layout.publisher + "): a change of its own")
	r.WriteFile("packages/core/core/change.txt", "a feature\n")
	r.Commit("feat(core)^: the consumer follows the provider")
	return rig
}

func (s *sharedFolderRig) uploads(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(s.registry)
	if os.IsNotExist(err) {
		return ""
	}
	require.NoError(t, err)
	return string(data)
}

// consumerManifest is the consumer's manifest path relative to the root.
func (s *sharedFolderRig) consumerManifest() string {
	return filepath.ToSlash(filepath.Join(s.layout.consumerPath, "package.json"))
}

// TestReleaseConsumerInASharedFolderWaitsForProviderRecord: the provider
// fails in beforePublish. A consumer at the repository root, or one that holds
// another package's folder and sits inside a published package's folder, is
// blocked with W194 without ever having written the provider's planned
// version: the pushed release commit and the working tree keep its original
// range, the publishing package still ships, and the retry releases the
// provider and the consumer once each.
func TestReleaseConsumerInASharedFolderWaitsForProviderRecord(t *testing.T) {
	for name, layout := range map[string]sharedFolderLayout{
		"nested in a published package": {consumer: "cli", consumerPath: "packages/host/cli",
			publisher: "host", publisherPath: "packages/host", nested: "plugin", nestedPath: "packages/host/cli/plugin"},
		"repository root": {consumer: "app", consumerPath: ".", publisher: "docs", publisherPath: "packages/docs"},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newSharedFolderRig(t, layout)
			require.NoError(t, os.WriteFile(rig.failFile, nil, 0o644))

			res := rig.repo.Release()
			require.Equal(t, 1, res.Code, "stdout:\n%s", res.Stdout)
			assert.True(t, harness.IsCodePresentForPackage(res.Events, "W194", layout.consumer), "stdout:\n%s", res.Stdout)
			assert.NotContains(t, blockedReason(res.Events, layout.consumer), "planned version",
				"the consumer never read the planned version")
			assert.Equal(t, 1, rig.repo.TagCount(layout.publisher+"@"), "tags: %v", rig.repo.TagList())
			assert.NotContains(t, rig.uploads(t), layout.consumer+"@")
			pushed := bareGit(t, rig.remote, "show", "refs/heads/"+harness.DefaultBranch+":"+rig.consumerManifest())
			assert.Contains(t, pushed, `"@acme/core": "workspace:*"`, "the pushed release commit carries no edit of the consumer")
			assert.NotContains(t, pushed, "0.1.0")
			data, err := os.ReadFile(rig.repo.Path(rig.consumerManifest()))
			require.NoError(t, err)
			assert.Contains(t, string(data), `"@acme/core": "workspace:*"`, "the working tree carries no edit of the consumer")
			assert.Empty(t, strings.TrimSpace(rig.repo.Git("status", "--porcelain", "--", rig.consumerManifest())))

			require.NoError(t, os.Remove(rig.failFile))
			retry := rig.repo.Release()
			require.Zero(t, retry.Code, "stdout:\n%s", retry.Stdout)
			assert.True(t, rig.repo.IsTagged("core@0.1.0"), "tags: %v", rig.repo.TagList())
			assert.Equal(t, 1, rig.repo.TagCount(layout.consumer+"@"), "tags: %v", rig.repo.TagList())
			assert.Equal(t, 1, strings.Count(rig.uploads(t), layout.consumer+"@"), "registry:\n%s", rig.uploads(t))
			assert.Contains(t, bareGit(t, rig.remote, "show", "refs/heads/"+harness.DefaultBranch+":"+rig.consumerManifest()),
				`"@acme/core": "^0.1.0"`, "the retry records the version the provider published")
		})
	}
}

// TestReleaseInterruptedSpeculativeConsumerKeepsItsEditsOutOfTheReleaseCommit:
// the run is interrupted while a consumer builds over its provider's planned
// version. The consumer is cancelled, not restored: its folder is one no other
// package's folder holds, so no release commit stages it, and the edit stays
// in the working tree, where a release-commit retry refuses the folder until
// the operator restores it, as it does for every cancelled package. After
// that restore the retry releases it once.
func TestReleaseInterruptedSpeculativeConsumerKeepsItsEditsOutOfTheReleaseCommit(t *testing.T) {
	hold := filepath.Join(t.TempDir(), "hold-builds")
	require.NoError(t, os.WriteFile(hold, nil, 0o644))
	rig := newSpeculationRig(t, speculationOptions{relation: models.StageRelationOf(false), gate: "cli",
		commit:        &models.CommitConfig{Enabled: models.Bool(true), Push: true},
		consumerBuild: "if [ -f " + harness.ShQuote(hold) + " ]; then exec sleep 30; fi"})
	rig.change("apps", "docs", "fix(docs): an unrelated correction")
	rig.change("core", "core", "feat(core)^: the consumers follow the provider")
	built := filepath.Join(filepath.Dir(rig.failFile), "built-cli")

	proc := rig.repo.StartRelease()
	require.Eventually(t, func() bool {
		_, err := os.Stat(built)
		return err == nil
	}, interruptedSpeculationWait, interruptedSpeculationPoll, "cli's speculative build never started")
	proc.Signal(os.Interrupt)
	res := proc.Wait()

	require.NotZero(t, res.Code, "stdout:\n%s", res.Stdout)
	assert.Equal(t, "cancelled", summaryStatuses(res.Events)["cli"], "stdout:\n%s", res.Stdout)
	assert.Zero(t, rig.repo.TagCount("cli@"))
	assert.NotContains(t, rig.uploads(t), "cli@")
	pushed := bareGit(t, rig.remote, "show", "refs/heads/"+harness.DefaultBranch+":packages/apps/cli/package.json")
	assert.Contains(t, pushed, `"@acme/core": "workspace:*"`, "no release commit carries the cancelled consumer's edit")
	assert.Contains(t, rig.manifest(t, "cli"), "0.1.0", "the cancelled consumer keeps its edit in the working tree")

	require.NoError(t, os.Remove(hold))
	refused := rig.repo.Release()
	require.NotZero(t, refused.Code, "stdout:\n%s", refused.Stdout)
	assert.Contains(t, refused.Stdout+refused.Stderr, "packages/apps/cli/package.json")

	// Every cancelled package keeps what its stages wrote, the consumers and
	// docs alike; the operator restores the folders the refusal named.
	rig.repo.Git("checkout", "--", "packages/apps")
	retry := rig.repo.Release()
	require.Zero(t, retry.Code, "stdout:\n%s", retry.Stdout)
	assert.Equal(t, 1, rig.repo.TagCount("cli@"), "tags: %v", rig.repo.TagList())
	assert.Equal(t, 1, strings.Count(rig.uploads(t), "cli@"), "registry:\n%s", rig.uploads(t))
	assert.True(t, rig.repo.IsTagged("core@0.1.0"), "tags: %v", rig.repo.TagList())
}
