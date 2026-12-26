// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// The fleet record preflight. A fleet release publishes one package after
// another, and a record setting that cannot be carried out used to surface at
// the package that first needed it, after the ones before it were published.
// Everything those settings need is known once the plan is: these scenarios
// assert that a fleet whose settings cannot carry out its plan is refused in
// one line, naming every repository and setting at fault, before any package
// is built or published, and that a fleet whose settings can is not.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

// recordPreflightRefusal is the message of the preflight's one error line.
const recordPreflightRefusal = "refusing to release: the fleet's record settings cannot carry out this plan"

// detachedFleet is a control repository with one source per name, the way a
// CI runner checks it out: every source a detached submodule with its own
// remote holding its branch, the control on its branch with its own remote.
type detachedFleet struct {
	control       *harness.Repo
	controlRemote string
	remotes       map[string]string
	// published is the file every publish script appends its package to.
	published string
}

func newDetachedFleet(t *testing.T, names ...string) *detachedFleet {
	t.Helper()
	fleet := &detachedFleet{control: harness.New(t), remotes: map[string]string{},
		published: filepath.Join(t.TempDir(), "published.log")}
	for _, name := range names {
		source := harness.New(t)
		source.SeedPackage("packages", name)
		source.Commit("feat(" + name + "): bootstrap " + name)
		path := "sources/" + name
		addPolyrepoSource(t, fleet.control, name+"-source", path, source)
		remote := filepath.Join(t.TempDir(), name+"-source.git")
		fleet.control.Git("init", "-q", "--bare", remote)
		fleet.control.Git("-C", remote, "symbolic-ref", "HEAD", "refs/heads/"+harness.DefaultBranch)
		fleet.control.Git("-C", path, "remote", "set-url", "origin", remote)
		fleet.control.Git("-C", path, "push", "-q", "origin", "HEAD:refs/heads/"+harness.DefaultBranch)
		fleet.control.Git("-C", path, "checkout", "-q", "--detach")
		fleet.remotes[name] = remote
	}
	fleet.controlRemote = fleet.control.AddBareRemote()
	return fleet
}

// config is the fleet's starting configuration: a space per source, a
// changelog so every release writes a commit, and a publish script that
// leaves a trace outside every repository.
func (f *detachedFleet) config(names ...string) models.File {
	cfg := polyrepoModelFile()
	paths := make(map[string]string, len(names))
	for _, name := range names {
		paths[name] = "sources/" + name + "/packages"
	}
	cfg.Spaces = polyrepoModelSpaces(paths)
	cfg.Changelog = &models.ChangelogConfig{Enabled: models.Bool(true)}
	cfg.Scripts["publish"] = models.Script{"echo $DISPAT_PACKAGE >> " + shellQuote(f.published)}
	return cfg
}

// write commits the configuration and pushes the control branch, so the
// control checkout is what a CI runner would clone.
func (f *detachedFleet) write(cfg models.File) {
	f.control.WriteConfigModel(cfg)
	f.control.Commit("chore: configure the fleet")
	f.control.Git("push", "-q", "origin", "HEAD:refs/heads/"+harness.DefaultBranch)
}

// publishedPackages is every package a publish script ran for.
func (f *detachedFleet) publishedPackages(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(f.published)
	if os.IsNotExist(err) {
		return nil
	}
	require.NoError(t, err)
	return strings.Fields(string(data))
}

// remoteTags lists the tags one source's remote holds.
func (f *detachedFleet) remoteTags(t *testing.T, name string) string {
	t.Helper()
	return bareGit(t, f.remotes[name], "tag", "--list")
}

// preflightRefusals are the preflight's error lines in one run.
func preflightRefusals(res harness.RunResult) []harness.Event {
	var out []harness.Event
	for _, event := range res.Events {
		if event.Str("message") == recordPreflightRefusal {
			out = append(out, event)
		}
	}
	return out
}

// TestFleetRecordPreflightRefusesDetachedPushesBeforePublishing (F1): the
// control-repository page's example, run from a CI checkout, gives the
// sources that inherit the control's commit policy no branch to push on. The
// run refuses with one E337 line naming both of them before any package is
// published; with the corrected example, which names the branch once on the
// control's policy, the same checkout releases every package.
func TestFleetRecordPreflightRefusesDetachedPushesBeforePublishing(t *testing.T) {
	docsExample := func(f *detachedFleet, controlBranch string) models.File {
		cfg := f.config()
		cfg.Spaces = map[string]models.SpaceConfig{
			"libraries": {Path: models.PathList{"sources/sdk/packages"}},
			"services":  {Path: models.PathList{"sources/api/packages", "sources/web/packages"}},
		}
		cfg.Dependencies = models.Dependencies{
			{Consumer: "api", Provider: "sdk"},
			{Consumer: "web", Provider: "api"},
		}
		cfg.Commit = &models.CommitConfig{Enabled: models.Bool(true), Push: true, Branch: controlBranch}
		cfg.RepositoryOverrides = map[string]models.RepositoryOverrideConfig{
			"sdk-source": {Commit: &models.CommitConfig{
				Enabled: models.Bool(true), Push: true, Branch: harness.DefaultBranch}},
		}
		return cfg
	}

	t.Run("the example as it was", func(t *testing.T) {
		fleet := newDetachedFleet(t, "sdk", "api", "web")
		fleet.write(docsExample(fleet, ""))
		controlBefore := fleet.control.Git("rev-parse", "HEAD")

		res := fleet.control.Release()
		assert.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
		refusals := preflightRefusals(res)
		require.Len(t, refusals, 1, "one refusal line for the whole fleet")
		assert.Equal(t, "error", refusals[0].Str("level"))
		assert.Equal(t, "E337", refusals[0].Code())
		assert.Equal(t, []string{"api-source", "web-source"}, eventStrings(refusals[0], "repositories"))
		assert.Equal(t, []string{
			"commit.branch, or repositoryOverrides.api-source.commit.branch",
			"commit.branch, or repositoryOverrides.web-source.commit.branch",
		}, eventStrings(refusals[0], "settings"), "the shared policy they inherit, or an override of their own")
		assert.Empty(t, fleet.publishedPackages(t), "nothing is published")
		for _, name := range []string{"sdk", "api", "web"} {
			assert.Empty(t, polyrepoTags(fleet.control, "sources/"+name), "no %s release is recorded", name)
			assert.Empty(t, fleet.remoteTags(t, name))
		}
		assert.Equal(t, controlBefore, fleet.control.Git("rev-parse", "HEAD"))
	})

	t.Run("the corrected example", func(t *testing.T) {
		fleet := newDetachedFleet(t, "sdk", "api", "web")
		fleet.write(docsExample(fleet, harness.DefaultBranch))

		res := fleet.control.Release()
		require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
		assert.ElementsMatch(t, []string{"sdk", "api", "web"}, fleet.publishedPackages(t))
		for _, name := range []string{"sdk", "api", "web"} {
			assert.Contains(t, fleet.remoteTags(t, name), name+"@", "the %s release reached its remote", name)
		}
		assert.Equal(t, fleet.control.Git("rev-parse", "HEAD"),
			strings.TrimSpace(bareGit(t, fleet.controlRemote, "rev-parse", "refs/heads/"+harness.DefaultBranch)),
			"the checkpoint is pushed")
	})
}

// TestFleetTagOnlySourcesPushTheirTags (F4): a source with release commits
// off and push on records its release as a tag alone, and pushes that tag to
// its own remote, as a single repository with the same settings does. Before,
// the fleet left every tag local and exited 0.
func TestFleetTagOnlySourcesPushTheirTags(t *testing.T) {
	fleet := newDetachedFleet(t, "sdk", "api")
	cfg := fleet.config("sdk", "api")
	cfg.Changelog = &models.ChangelogConfig{Enabled: models.Bool(false)}
	cfg.Commit = &models.CommitConfig{Enabled: models.Bool(false), Push: true}
	fleet.write(cfg)
	sdkBefore := fleet.control.Git("-C", "sources/sdk", "rev-parse", "HEAD")

	res := fleet.control.Release()
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	for _, name := range []string{"sdk", "api"} {
		assert.Contains(t, fleet.remoteTags(t, name), name+"@", "the %s tag reached its remote", name)
	}
	assert.Equal(t, sdkBefore, fleet.control.Git("-C", "sources/sdk", "rev-parse", "HEAD"), "no commit was written")
	assert.Equal(t, sdkBefore, strings.TrimSpace(bareGit(t, fleet.remotes["sdk"], "rev-parse", "refs/heads/"+harness.DefaultBranch)),
		"and no branch was pushed")
}

// TestFleetBranchGuardReadsTheBranchADetachedSourceReleasesTo (B1): every
// source checkout of a fleet is detached, so run.allowBranch judges a
// detached source by the commit.branch it releases to, and refuses, in the
// one preflight line, only the sources that name none, before anything is
// published.
func TestFleetBranchGuardReadsTheBranchADetachedSourceReleasesTo(t *testing.T) {
	t.Run("the sources name an allowed branch", func(t *testing.T) {
		fleet := newDetachedFleet(t, "sdk", "api")
		cfg := fleet.config("sdk", "api")
		cfg.Run = &models.RunConfig{AllowBranch: []string{harness.DefaultBranch}}
		cfg.Commit = &models.CommitConfig{Enabled: models.Bool(true), Branch: harness.DefaultBranch}
		fleet.write(cfg)

		res := fleet.control.Release()
		require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
		assert.ElementsMatch(t, []string{"sdk", "api"}, fleet.publishedPackages(t))
	})

	t.Run("the sources name no branch", func(t *testing.T) {
		fleet := newDetachedFleet(t, "sdk", "api")
		cfg := fleet.config("sdk", "api")
		cfg.Run = &models.RunConfig{AllowBranch: []string{harness.DefaultBranch}}
		cfg.Commit = &models.CommitConfig{Enabled: models.Bool(true)}
		fleet.write(cfg)

		res := fleet.control.Release()
		assert.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
		refusals := preflightRefusals(res)
		require.Len(t, refusals, 1)
		assert.Equal(t, []string{"api-source", "sdk-source"}, eventStrings(refusals[0], "repositories"))
		assert.Contains(t, refusals[0].Str("error"), "no commit.branch names the branch it releases to")
		assert.Empty(t, fleet.publishedPackages(t), "nothing is published")
		assert.Empty(t, polyrepoTags(fleet.control, "sources/sdk"))
	})
}

// TestChoreographyRefusesADetachedProviderPushBeforePublishing (L7): a peer
// whose own configuration pushes its release commits without naming a branch
// is detached inside every fleet link, so a release that would publish its
// package is refused with E337 before anything is published, not after the
// packages before it.
func TestChoreographyRefusesADetachedProviderPushBeforePublishing(t *testing.T) {
	fleet := crossRepositoryFleet(t)
	fleet.writeConfig("sdk", func(cfg *models.File) {
		cfg.Commit = &models.CommitConfig{Enabled: models.Bool(true), Push: true}
	})
	fleet.peer("sdk").Commit("fix(sdk-pkg): push releases without naming a branch")
	fleet.push("sdk")
	fleet.follow("api", "sdk")
	api := fleet.peer("api")

	res := api.CommandEnv(fileProtocolEnv(), "--package", "*")
	assert.NotZero(t, res.Code, "stdout:\n%s", res.Stdout)
	requireDiagnostic(t, res, "E337")
	refusals := preflightRefusals(res)
	require.Len(t, refusals, 1)
	assert.Contains(t, eventStrings(refusals[0], "repositories"), "sdk")
	assert.Empty(t, tagsIn(api.Repo, ".links/sdk"), "the provider never published")
	assert.Empty(t, api.TagList(), "nor did the consumer")
}

// TestChoreographyRefusesALinkToAProviderThatKeepsItsRecordLocal (L7): a
// consumer that pushes would pin a provider revision the provider's own
// remote will never hold, because the provider records without pushing. The
// release is refused naming the provider and its setting before either
// package is published, where it used to fail after the provider published.
func TestChoreographyRefusesALinkToAProviderThatKeepsItsRecordLocal(t *testing.T) {
	fleet := crossRepositoryFleet(t)
	fleet.writeConfig("api", func(cfg *models.File) {
		cfg.Dependencies = models.Dependencies{{Consumer: "api-pkg", Provider: "sdk-pkg"}}
		cfg.Commit = &models.CommitConfig{Enabled: models.Bool(true), Push: true, Branch: harness.DefaultBranch}
	})
	fleet.peer("api").Commit("chore: push api releases")
	fleet.push("api")
	fleet.workOnly("sdk", "fix(sdk-pkg): something to release")
	fleet.push("sdk")
	fleet.follow("api", "sdk")
	api := fleet.peer("api")

	res := api.CommandEnv(fileProtocolEnv(), "--package", "*")
	assert.NotZero(t, res.Code, "stdout:\n%s", res.Stdout)
	refusals := preflightRefusals(res)
	require.Len(t, refusals, 1, "stdout:\n%s", res.Stdout)
	assert.Contains(t, refusals[0].Str("error"), "repository sdk does not push the commit it writes")
	assert.Contains(t, eventStrings(refusals[0], "settings"), "commit.push in sdk's own configuration")
	assert.Empty(t, tagsIn(api.Repo, ".links/sdk"), "the provider never published")
	assert.Empty(t, api.TagList(), "nor did the consumer")
}
