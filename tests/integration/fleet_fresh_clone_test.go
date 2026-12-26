// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// A linked fleet from a fresh clone of each kind of entry: the hub of a star,
// a leaf of a star, the far end of a chain. Every checkout here is a clone of a
// bare remote, made the way a colleague or a CI job makes one, never the
// complete and current tree the fixture assembles, because the defects these
// pin live exactly in the difference: links one level deep at stale pins.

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

// freshCloneEnv is what every dispat invocation of these scenarios needs: the
// file transport for submodule URLs that are local paths, and an identity for
// the release commits made inside link checkouts Git cloned on its own.
func freshCloneEnv() []string {
	return append(fileProtocolEnv(),
		"GIT_AUTHOR_NAME=dispat integration", "GIT_AUTHOR_EMAIL=integration@dispat.test",
		"GIT_COMMITTER_NAME=dispat integration", "GIT_COMMITTER_EMAIL=integration@dispat.test")
}

// freshPushingFleet is a fleet whose peers push their releases, with the edges
// given as consumer -> provider and every publication appended to one log
// outside all the repositories.
func freshPushingFleet(t *testing.T, edges map[string]string, names ...string) (*choreographyFleet, string) {
	t.Helper()
	fleet := newChoreographyFleet(t, names...)
	published := filepath.Join(t.TempDir(), "published.log")
	for _, name := range names {
		fleet.writeConfig(name, func(cfg *models.File) {
			cfg.Commit.Push = true
			cfg.Scripts["publish"] = models.Script{`echo "$DISPAT_PACKAGE@$DISPAT_NEW_VERSION" >> ` + shellQuote(published)}
			if provider, ok := edges[name]; ok {
				cfg.Dependencies = models.Dependencies{{Consumer: name + "-pkg", Provider: provider + "-pkg", Keep: true}}
			}
		})
		fleet.peer(name).Commit("chore: push releases of " + name)
		fleet.push(name)
	}
	return fleet, published
}

// freshStarFleet is api at the hub, sdk and web at the leaves: api consumes sdk
// and web consumes api, linked and followed the way the page describes.
func freshStarFleet(t *testing.T) (*choreographyFleet, string) {
	t.Helper()
	fleet, published := freshPushingFleet(t, map[string]string{"api": "sdk", "web": "api"}, "api", "sdk", "web")
	fleet.link("api", "sdk")
	fleet.link("api", "web")
	fleet.follow("sdk", "api")
	fleet.follow("web", "api")
	fleet.follow("api", "sdk")
	fleet.follow("api", "web")
	return fleet, published
}

// freshCICheckout is a clone of one peer with its submodules initialized one level
// deep at their pins: what `actions/checkout` with `submodules: true` gives.
func freshCICheckout(t *testing.T, fleet *choreographyFleet, name string) *harness.Repo {
	t.Helper()
	clone := harness.Clone(t, fleet.peer(name).remote)
	clone.Git("-c", "protocol.file.allow=always", "submodule", "update", "--init")
	return clone
}

// freshInitLinks runs `dispat compute --init` in a checkout and requires success.
func freshInitLinks(t *testing.T, repo *harness.Repo) harness.RunResult {
	t.Helper()
	res := repo.CommandEnv(freshCloneEnv(), "compute", "--init")
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	return res
}

func freshPublications(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	require.NoError(t, err)
	return strings.Fields(string(data))
}

func freshHasEvent(res harness.RunResult, message string) bool {
	for _, event := range res.Events {
		if event.Str("message") == message {
			return true
		}
	}
	return false
}

// TestFleetFreshCloneOfAStarLeafComposesAfterInit (L3): the documented CI
// checkout of a leaf initializes one level, so the hub's own link to the other
// leaf is missing. The refusal names the command that fixes the whole fleet,
// and after it the leaf composes all three repositories; running it again
// changes nothing.
func TestFleetFreshCloneOfAStarLeafComposesAfterInit(t *testing.T) {
	fleet, _ := freshStarFleet(t)
	web := freshCICheckout(t, fleet, "web")

	refused := web.CommandEnv(freshCloneEnv(), "status", "--package", "*")
	require.Equal(t, 1, refused.Code, "stdout:\n%s\nstderr:\n%s", refused.Stdout, refused.Stderr)
	assert.Contains(t, refused.Stdout+refused.Stderr, "E330")
	assert.Contains(t, refused.Stdout+refused.Stderr, "`dispat compute --init` in ",
		"the not-initialized refusal names the command that initializes every link")

	first := freshInitLinks(t, web)
	assert.Contains(t, first.Stdout, "initialized api .links/sdk")
	status := web.CommandEnv(freshCloneEnv(), "status", "--package", "*")
	require.Equal(t, 0, status.Code, "stdout:\n%s\nstderr:\n%s", status.Stdout, status.Stderr)
	assert.ElementsMatch(t, []string{"web", "api", "sdk"}, composedRepositories(status))
	requireNoDiagnostic(t, status, "W332")

	again := freshInitLinks(t, web)
	assert.Contains(t, again.Stdout, "0 initialized, 0 updated, 2 already current")
	assert.Empty(t, web.Git("status", "--porcelain=v1", "--untracked-files=no", "--ignore-submodules=none",
		"--", "packages", "dispat.json"), "nothing but link checkouts is touched")
}

// TestFleetFreshCloneOfTheLinkerPeersComposesAfterLinking (L2): after the
// documented linking steps, each peer's back-link pins the linker before its
// link commit. A clone of a peer at its pins is told that its checkout is
// stale; after `dispat compute --init` every peer composes the whole fleet.
func TestFleetFreshCloneOfTheLinkerPeersComposesAfterLinking(t *testing.T) {
	fleet, _ := freshPushingFleet(t, map[string]string{"api": "sdk", "web": "api"}, "api", "sdk", "web")
	api := fleet.peer("api")
	write := api.CommandEnv(fileProtocolEnv(), "compute", "--write")
	require.Equal(t, 0, write.Code, "stdout:\n%s\nstderr:\n%s", write.Stdout, write.Stderr)
	assert.Contains(t, write.Stdout, "once `dispat compute --init` has run in it",
		"the write says what a clone of any peer needs")
	for _, peer := range []string{"sdk", "web"} {
		commitLinked(api, ".links/"+peer, "chore: link api")
		api.Git("-C", ".links/"+peer, "push", "-q", "origin", "HEAD:refs/heads/"+harness.DefaultBranch)
	}
	api.Commit("chore: link sdk and web")
	fleet.push("api")

	pinned := freshCICheckout(t, fleet, "sdk")
	stale := pinned.CommandEnv(freshCloneEnv(), "status", "--package", "*")
	require.Equal(t, 1, stale.Code, "stdout:\n%s\nstderr:\n%s", stale.Stdout, stale.Stderr)
	assert.Contains(t, stale.Stdout, "the fleet checkout is stale")
	assert.Contains(t, stale.Stdout, "dispat compute --init")
	assert.False(t, freshHasEvent(stale, "release plan ready"), "no plan is printed from a stale checkout")

	for _, entry := range []string{"sdk", "web"} {
		clone := harness.Clone(t, fleet.peer(entry).remote)
		freshInitLinks(t, clone)
		status := clone.CommandEnv(freshCloneEnv(), "status", "--package", "*")
		require.Equal(t, 0, status.Code, "%s\nstdout:\n%s\nstderr:\n%s", entry, status.Stdout, status.Stderr)
		assert.ElementsMatch(t, []string{"api", "sdk", "web"}, composedRepositories(status), entry)
		requireNoDiagnostic(t, status, "W332")
		check := clone.CommandEnv(freshCloneEnv(), "compute", "--check")
		assert.Equal(t, 0, check.Code, "%s: compute --check finds nothing to do\nstdout:\n%s", entry, check.Stdout)
	}
}

// TestFleetFreshCloneOfTheHubRefusesAStaleSecondRelease (L4): after a first
// release from the hub, the hub's pin of the consumer leaf predates that
// leaf's release commit. A second CI checkout of the hub at its pins must not
// plan web-pkg 0.1.0 again: status and release both refuse it before a plan,
// name the stale repository and the remedy, and after the remedy there is
// nothing to release and nothing is published twice.
func TestFleetFreshCloneOfTheHubRefusesAStaleSecondRelease(t *testing.T) {
	fleet, published := freshStarFleet(t)
	first := freshCICheckout(t, fleet, "api")
	freshInitLinks(t, first)
	released := first.CommandEnv(freshCloneEnv(), "release", "--package", "*")
	require.Equal(t, 0, released.Code, "stdout:\n%s\nstderr:\n%s", released.Stdout, released.Stderr)
	require.ElementsMatch(t, []string{"sdk-pkg@0.1.0", "api-pkg@0.1.0", "web-pkg@0.1.0"}, freshPublications(t, published))

	second := freshCICheckout(t, fleet, "api")
	gate := second.CommandEnv(freshCloneEnv(), "status", "--require-release", "--package", "*")
	require.Equal(t, 1, gate.Code, "a stale checkout is not a plan\nstdout:\n%s\nstderr:\n%s", gate.Stdout, gate.Stderr)
	assert.Contains(t, gate.Stdout, "the fleet checkout is stale")
	assert.Contains(t, gate.Stdout, "repository web is behind remote branch main")
	assert.NotContains(t, gate.Stdout, "0.0.0 -> 0.1.0", "no version already published is planned")

	refused := second.CommandEnv(freshCloneEnv(), "release", "--package", "*")
	require.Equal(t, 1, refused.Code, "stdout:\n%s\nstderr:\n%s", refused.Stdout, refused.Stderr)
	assert.Contains(t, refused.Stdout, "repository web is behind remote branch main; run `dispat compute --init` in ")
	assert.False(t, freshHasEvent(refused, "release plan ready"), "release refuses before it plans")

	moved := freshInitLinks(t, second)
	assert.Contains(t, moved.Stdout, "updated api .links/web")
	nothing := second.CommandEnv(freshCloneEnv(), "status", "--require-release", "--package", "*")
	assert.Equal(t, 3, nothing.Code, "stdout:\n%s\nstderr:\n%s", nothing.Stdout, nothing.Stderr)
	again := second.CommandEnv(freshCloneEnv(), "release", "--package", "*")
	require.Equal(t, 0, again.Code, "stdout:\n%s\nstderr:\n%s", again.Stdout, again.Stderr)
	assert.ElementsMatch(t, []string{"sdk-pkg@0.1.0", "api-pkg@0.1.0", "web-pkg@0.1.0"}, freshPublications(t, published),
		"nothing is published twice")
}

// TestFleetFreshCloneOfAChainEndReleasesThenTheOtherEndHasNothing (L3, L4):
// a chain of four entered at one end needs links three levels deep. The CI
// checkout is refused with the remedy, the first release from that end
// publishes all four, and a fresh clone of the other end then finds nothing
// to release.
func TestFleetFreshCloneOfAChainEndReleasesThenTheOtherEndHasNothing(t *testing.T) {
	fleet, published := freshPushingFleet(t, map[string]string{"api": "sdk", "web": "api", "app": "web"},
		"sdk", "api", "web", "app")
	fleet.link("api", "sdk")
	fleet.link("web", "api")
	fleet.link("app", "web")

	app := freshCICheckout(t, fleet, "app")
	refused := app.CommandEnv(freshCloneEnv(), "status", "--package", "*")
	require.Equal(t, 1, refused.Code, "stdout:\n%s\nstderr:\n%s", refused.Stdout, refused.Stderr)
	assert.Contains(t, refused.Stdout+refused.Stderr, "`dispat compute --init` in ")

	freshInitLinks(t, app)
	assert.DirExists(t, app.Path(".links", "web", ".links", "api", ".links", "sdk", "packages"))
	released := app.CommandEnv(freshCloneEnv(), "release", "--package", "*")
	require.Equal(t, 0, released.Code, "stdout:\n%s\nstderr:\n%s", released.Stdout, released.Stderr)
	require.ElementsMatch(t, []string{"sdk-pkg@0.1.0", "api-pkg@0.1.0", "web-pkg@0.1.0", "app-pkg@0.1.0"},
		freshPublications(t, published))

	sdk := harness.Clone(t, fleet.peer("sdk").remote)
	freshInitLinks(t, sdk)
	gate := sdk.CommandEnv(freshCloneEnv(), "status", "--require-release", "--package", "*")
	assert.Equal(t, 3, gate.Code, "stdout:\n%s\nstderr:\n%s", gate.Stdout, gate.Stderr)
	assert.ElementsMatch(t, []string{"sdk", "api", "web", "app"}, composedRepositories(gate))
	again := sdk.CommandEnv(freshCloneEnv(), "release", "--package", "*")
	require.Equal(t, 0, again.Code, "stdout:\n%s\nstderr:\n%s", again.Stdout, again.Stderr)
	assert.Len(t, freshPublications(t, published), 4, "the second release from the other end publishes nothing")
}

// TestFleetFreshCloneOfAPeerWhoseCommitBranchIsNotTheDefaultIsCurrent: sdk
// releases from `release`, states it as its own `commit.branch`, and api's
// roster names no branch for it, so its link follows the remote's default
// branch, `main`, which `release` is ahead of. The stale check compares the
// link with `release`; `dispat compute --init` must check out that same
// branch, so the remedy it names is one that works: afterwards status plans
// and release publishes from a checkout nobody calls stale.
func TestFleetFreshCloneOfAPeerWhoseCommitBranchIsNotTheDefaultIsCurrent(t *testing.T) {
	const releaseBranch = "release"
	fleet := newChoreographyFleet(t, "api", "sdk")
	published := filepath.Join(t.TempDir(), "published.log")
	for _, name := range []string{"api", "sdk"} {
		fleet.writeConfig(name, func(cfg *models.File) {
			cfg.Commit.Push = true
			cfg.Scripts["publish"] = models.Script{`echo "$DISPAT_PACKAGE@$DISPAT_NEW_VERSION" >> ` + shellQuote(published)}
			if name == "api" {
				cfg.Dependencies = models.Dependencies{{Consumer: "api-pkg", Provider: "sdk-pkg", Keep: true}}
				for i := range cfg.Repositories {
					cfg.Repositories[i].Branch = ""
				}
			} else {
				cfg.Commit.Branch = releaseBranch
			}
		})
		fleet.peer(name).Commit("chore: push releases of " + name)
		fleet.push(name)
	}
	api, sdk := fleet.peer("api"), fleet.peer("sdk")
	api.Git("-c", "protocol.file.allow=always", "submodule", "add", "-q", "--name", "sdk", "--", sdk.remote, ".links/sdk")
	api.Commit("chore: link sdk")
	fleet.push("api")
	fleet.linkOneWay("sdk", "api")
	sdk.Git("push", "-q", "origin", "HEAD:refs/heads/"+releaseBranch)
	sdk.Git("commit", "-q", "--allow-empty", "-m", "chore: start the release line")
	sdk.Git("push", "-q", "origin", "HEAD:refs/heads/"+releaseBranch)

	clone := harness.Clone(t, api.remote)
	freshInitLinks(t, clone)
	assert.Equal(t, sdk.Git("rev-parse", "HEAD"), clone.Git("-C", ".links/sdk", "rev-parse", "HEAD"),
		"the link is at the tip of the branch the stale check compares it with")
	status := clone.CommandEnv(freshCloneEnv(), "status", "--package", "*")
	require.Equal(t, 0, status.Code, "stdout:\n%s\nstderr:\n%s", status.Stdout, status.Stderr)
	assert.NotContains(t, status.Stdout, "behind remote branch")
	assert.ElementsMatch(t, []string{"api", "sdk"}, composedRepositories(status))

	released := clone.CommandEnv(freshCloneEnv(), "release", "--package", "*")
	require.Equal(t, 0, released.Code, "stdout:\n%s\nstderr:\n%s", released.Stdout, released.Stderr)
	assert.ElementsMatch(t, []string{"sdk-pkg@0.1.0", "api-pkg@0.1.0"}, freshPublications(t, published))
}
