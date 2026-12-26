// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// A fleet publishes each package version at most once, whichever checkout
// runs next (CCME SPEC.md §19.4, §27.7).
//
// Every scenario counts the publish command itself: the script appends one
// line per run to a file outside every repository, so a second publication of
// one version is a second line whatever the tags say.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

// publishCountScript appends "<package> <version>" to log on each publish.
func publishCountScript(log string) string {
	return fmt.Sprintf(`printf '%%s %%s\n' "$DISPAT_PACKAGE" "$DISPAT_NEW_VERSION" >> %q`, log)
}

// integrityBuildScript exports a stable artefact identity, which turns a
// receipt on the run's own head into a pending publication (§19.4 case 2).
const integrityBuildScript = `printf 'INTEGRITY=sha512-%s-%s\n' "$DISPAT_PACKAGE" "$DISPAT_NEW_VERSION" >> "$DISPAT_OUTPUT"`

// publishCount is how many times the publish command ran for one version.
func publishCount(t *testing.T, log, pkg, version string) int {
	t.Helper()
	data, err := os.ReadFile(log)
	if os.IsNotExist(err) {
		return 0
	}
	require.NoError(t, err)
	return strings.Count(string(data), pkg+" "+version+"\n")
}

// refuseBranchPushes makes a bare remote refuse every update of its default
// branch while it still accepts tags and receipts.
func refuseBranchPushes(t *testing.T, remote string) func() {
	t.Helper()
	hook := filepath.Join(remote, "hooks", "pre-receive")
	script := fmt.Sprintf("#!/bin/sh\nwhile read old new ref; do [ \"$ref\" = refs/heads/%s ] && { echo \"%s is protected\" >&2; exit 1; }; done\nexit 0\n",
		harness.DefaultBranch, harness.DefaultBranch)
	require.NoError(t, os.WriteFile(hook, []byte(script), 0o755))
	return func() { require.NoError(t, os.Remove(hook)) }
}

// remoteRefsUnder lists a bare remote's refs under a prefix.
func remoteRefsUnder(repo *harness.Repo, remote, prefix string) string {
	return repo.Git("-C", remote, "for-each-ref", "--format=%(refname)", prefix)
}

// countingFleetOptions are the variations of the counting fleet.
type countingFleetOptions struct {
	// isIdentity adds a build that exports an artefact identity.
	isIdentity bool
	// isProviderUnverified turns commit.verify off in the provider.
	isProviderUnverified bool
}

// countingFleet is the pushing fleet (api consumes sdk, both push to main),
// with a publish command that counts itself.
func countingFleet(t *testing.T, options countingFleetOptions) (*choreographyFleet, string) {
	t.Helper()
	fleet := pushingFleet(t)
	log := filepath.Join(t.TempDir(), "published.log")
	for _, name := range []string{"api", "sdk"} {
		fleet.writeConfig(name, func(cfg *models.File) {
			if name == "api" {
				cfg.Dependencies = models.Dependencies{{Consumer: "api-pkg", Provider: "sdk-pkg"}}
			}
			cfg.Commit = &models.CommitConfig{Enabled: models.Bool(true), Push: true, Branch: harness.DefaultBranch}
			if name == "sdk" && options.isProviderUnverified {
				cfg.Commit.Verify = models.Bool(false)
			}
			cfg.Scripts["publish"] = models.Script{publishCountScript(log)}
			if options.isIdentity {
				cfg.Scripts["build"] = models.Script{integrityBuildScript}
			}
		})
		fleet.peer(name).Commit("chore: count " + name + " publications")
		fleet.push(name)
	}
	fleet.follow("api", "sdk")
	return fleet, log
}

// TestFleetRefusedProviderPushIsAdoptedByAFreshCheckout: the provider's branch
// push is refused after its publish command ran. Its receipt is on its remote,
// so a fresh clone composed by `dispat compute --init` records that
// publication instead of repeating it: at the planned commit without an
// artefact identity (case 3, W246), and on a new release commit when the retry
// reproduces the identity (case 2).
func TestFleetRefusedProviderPushIsAdoptedByAFreshCheckout(t *testing.T) {
	for _, row := range []struct {
		name       string
		isIdentity bool
	}{
		{name: "without an artefact identity"},
		{name: "with an artefact identity", isIdentity: true},
	} {
		t.Run(row.name, func(t *testing.T) {
			fleet, log := countingFleet(t, countingFleetOptions{isIdentity: row.isIdentity})
			sdk := fleet.peer("sdk")
			planned := sdk.Git("-C", sdk.remote, "rev-parse", "refs/heads/"+harness.DefaultBranch)
			heal := refuseBranchPushes(t, sdk.remote)

			failed := fleet.enter("api").CommandEnv(fileProtocolEnv(), "--package", "*")
			require.NotZero(t, failed.Code, "stdout:\n%s", failed.Stdout)
			requireDiagnostic(t, failed, "E335")
			assert.Equal(t, 1, publishCount(t, log, "sdk-pkg", "0.1.0"))
			assert.Zero(t, publishCount(t, log, "api-pkg", "0.1.0"), "the consumer is blocked")
			assert.Empty(t, sdk.Git("-C", sdk.remote, "tag", "--list"), "no record reached the remote")
			assert.Equal(t, "refs/dispat/receipts/sdk-pkg@0.1.0", remoteRefsUnder(sdk.Repo, sdk.remote, "refs/dispat/receipts"),
				"the receipt stands in for the record")

			heal()
			clone := fleet.enter("api")
			freshInitLinks(t, clone)
			fresh := clone.CommandEnv(fileProtocolEnv(), "--package", "*")
			require.Equal(t, 0, fresh.Code, "stdout:\n%s\nstderr:\n%s", fresh.Stdout, fresh.Stderr)
			requireDiagnostic(t, fresh, "W246")
			assert.Equal(t, 1, publishCount(t, log, "sdk-pkg", "0.1.0"), "the fresh checkout did not publish again")
			assert.Equal(t, 1, publishCount(t, log, "api-pkg", "0.1.0"))
			tagged := sdk.Git("-C", sdk.remote, "rev-parse", "refs/tags/sdk-pkg@0.1.0^{commit}")
			if row.isIdentity {
				assert.Equal(t, planned, sdk.Git("-C", sdk.remote, "rev-parse", tagged+"^"),
					"a reproduced identity finishes the record on a new release commit")
			} else {
				assert.Equal(t, planned, tagged, "the record names the commit the publication was planned on")
			}
			api := fleet.peer("api")
			assert.Empty(t, remoteRefsUnder(sdk.Repo, sdk.remote, "refs/dispat/receipts"))
			assert.Empty(t, remoteRefsUnder(api.Repo, api.remote, "refs/dispat/receipts"),
				"the consumer's own receipt left with its record")
		})
	}
}

// TestFleetRefusedProviderPushConvergesInTheSameCheckout: the checkout that
// failed holds the release commit, the tag and the prepared record. While the
// remote still refuses, a rerun publishes nothing; once it heals, the rerun
// pushes exactly that record with the receipt's removal and releases the
// consumer.
func TestFleetRefusedProviderPushConvergesInTheSameCheckout(t *testing.T) {
	fleet, log := countingFleet(t, countingFleetOptions{})
	sdk := fleet.peer("sdk")
	heal := refuseBranchPushes(t, sdk.remote)
	entry := fleet.enter("api")

	failed := entry.CommandEnv(fileProtocolEnv(), "--package", "*")
	require.NotZero(t, failed.Code, "stdout:\n%s", failed.Stdout)
	stuck := entry.CommandEnv(fileProtocolEnv(), "--package", "*")
	require.NotZero(t, stuck.Code, "stdout:\n%s", stuck.Stdout)
	assert.Equal(t, 1, publishCount(t, log, "sdk-pkg", "0.1.0"), "a rerun against the refusing remote publishes nothing")
	assert.Zero(t, publishCount(t, log, "api-pkg", "0.1.0"))

	heal()
	healed := entry.CommandEnv(fileProtocolEnv(), "--package", "*")
	require.Equal(t, 0, healed.Code, "stdout:\n%s\nstderr:\n%s", healed.Stdout, healed.Stderr)
	assert.Equal(t, 1, publishCount(t, log, "sdk-pkg", "0.1.0"))
	assert.Equal(t, 1, publishCount(t, log, "api-pkg", "0.1.0"))
	released := entry.Git("-C", ".links/sdk", "rev-parse", "HEAD")
	assert.Equal(t, released, sdk.Git("-C", sdk.remote, "rev-parse", "refs/heads/"+harness.DefaultBranch),
		"the release commit the first run made is the one pushed")
	assert.Equal(t, released, sdk.Git("-C", sdk.remote, "rev-parse", "refs/tags/sdk-pkg@0.1.0^{commit}"))
	assert.Empty(t, remoteRefsUnder(sdk.Repo, sdk.remote, "refs/dispat/receipts"))
	assert.Empty(t, entry.Git("-C", ".links/sdk", "for-each-ref", "refs/dispat"), "no local receipt or prepared record is left")
}

// TestFleetRefusedReceiptBlocksTheRecordAndItsConsumers: a receipt the remote
// refuses leaves the package published with its record incomplete (E335),
// writes no record and keeps every consumer from publishing.
func TestFleetRefusedReceiptBlocksTheRecordAndItsConsumers(t *testing.T) {
	fleet, log := countingFleet(t, countingFleetOptions{})
	sdk := fleet.peer("sdk")
	before := sdk.Git("-C", sdk.remote, "rev-parse", "refs/heads/"+harness.DefaultBranch)
	hook := "#!/bin/sh\nwhile read old new ref; do case \"$ref\" in refs/dispat/receipts/*) exit 1;; esac; done\nexit 0\n"
	require.NoError(t, os.WriteFile(filepath.Join(sdk.remote, "hooks", "pre-receive"), []byte(hook), 0o755))

	res := fleet.enter("api").CommandEnv(fileProtocolEnv(), "--package", "*")
	require.NotZero(t, res.Code, "stdout:\n%s", res.Stdout)
	requireDiagnostic(t, res, "E335")
	requireDiagnostic(t, res, "W194")
	assert.Contains(t, res.Stdout, "receipt")
	assert.Equal(t, 1, publishCount(t, log, "sdk-pkg", "0.1.0"))
	assert.Zero(t, publishCount(t, log, "api-pkg", "0.1.0"))
	assert.Equal(t, before, sdk.Git("-C", sdk.remote, "rev-parse", "refs/heads/"+harness.DefaultBranch))
	assert.Empty(t, sdk.Git("-C", sdk.remote, "tag", "--list"))
}

// TestFleetEntriesRacingForAReceiptPublishOnce: two fresh clones, each composed
// by `dispat compute --init`, start at once after a run left a receipt. The
// fleet lock lets one settle it; the other is refused, and no version
// publishes twice.
func TestFleetEntriesRacingForAReceiptPublishOnce(t *testing.T) {
	fleet, log := countingFleet(t, countingFleetOptions{})
	sdk := fleet.peer("sdk")
	heal := refuseBranchPushes(t, sdk.remote)
	failed := fleet.enter("api").CommandEnv(fileProtocolEnv(), "--package", "*")
	require.NotZero(t, failed.Code, "stdout:\n%s", failed.Stdout)
	heal()

	env := append(fileProtocolEnv(), harness.LockEnabled...)
	first, second := fleet.enter("api"), fleet.enter("api")
	freshInitLinks(t, first)
	freshInitLinks(t, second)
	procs := []*harness.Proc{first.StartCommandEnv(env, "--package", "*"), second.StartCommandEnv(env, "--package", "*")}
	succeeded := 0
	for _, proc := range procs {
		// The other entry is refused by the lock, or, starting late, by
		// its checkout having fallen behind the winner's push.
		if res := proc.Wait(); res.Code == 0 {
			succeeded++
		}
	}
	assert.GreaterOrEqual(t, succeeded, 1, "one entry settles the receipt")
	assert.Equal(t, 1, publishCount(t, log, "sdk-pkg", "0.1.0"))
	assert.Equal(t, 1, publishCount(t, log, "api-pkg", "0.1.0"))
	assert.Empty(t, remoteRefsUnder(sdk.Repo, sdk.remote, "refs/dispat/receipts"))
}

// TestFleetStaleLinkRefusesAVersionAReceiptHolds: a checkout whose provider
// link sits before the receipt's planned commit cannot settle that receipt
// (§19.4 case 4), and with commit.verify off nothing else reads the remote. The
// version is still published already, so the run refuses it with E335 rather
// than publishing it again.
func TestFleetStaleLinkRefusesAVersionAReceiptHolds(t *testing.T) {
	fleet, log := countingFleet(t, countingFleetOptions{isProviderUnverified: true})
	sdk := fleet.peer("sdk")
	fleet.work("sdk", "feat(sdk-pkg): more")
	heal := refuseBranchPushes(t, sdk.remote)

	current := fleet.enter("api")
	current.Git("-c", "protocol.file.allow=always", "submodule", "update", "--remote", "--", ".links/sdk")
	failed := current.CommandEnv(fileProtocolEnv(), "--package", "*")
	require.NotZero(t, failed.Code, "stdout:\n%s", failed.Stdout)
	require.Equal(t, 1, publishCount(t, log, "sdk-pkg", "0.1.0"))
	heal()

	stale := fleet.enter("api")
	res := stale.CommandEnv(fileProtocolEnv(), "--package", "*")
	require.NotZero(t, res.Code, "stdout:\n%s", res.Stdout)
	requireDiagnostic(t, res, "E335")
	assert.Contains(t, res.Stdout, "sdk-pkg@0.1.0")
	assert.Equal(t, 1, publishCount(t, log, "sdk-pkg", "0.1.0"), "the stale checkout did not publish again")
	assert.Zero(t, publishCount(t, log, "api-pkg", "0.1.0"))
}

// countingControlFleet is a control repository with one source, both on bare
// remotes, the submodule recorded with the source remote's URL so a fresh
// clone finds it, and a publish command that counts itself.
func countingControlFleet(t *testing.T, verify bool) (control *harness.Repo, sourceBare, controlBare, log string) {
	t.Helper()
	source := harness.New(t)
	source.SeedPackage("packages", "lib")
	source.Commit("feat(lib): bootstrap library")
	sourceBare = source.AddBareRemote()
	source.Git("push", "-q", "origin", "HEAD:refs/heads/"+harness.DefaultBranch)

	control = harness.New(t)
	control.Git("-c", "protocol.file.allow=always", "submodule", "add", "-q", "--name", "lib-source", sourceBare, "sources/lib")
	configureControlSource(control)
	log = filepath.Join(t.TempDir(), "published.log")
	cfg := polyrepoModelFile()
	cfg.Spaces = polyrepoModelSpaces(map[string]string{"libs": "sources/lib/packages"})
	cfg.Changelog = &models.ChangelogConfig{Enabled: models.Bool(true)}
	cfg.Commit = &models.CommitConfig{Enabled: models.Bool(true), Push: true, Remote: "origin",
		Branch: harness.DefaultBranch, Verify: models.Bool(verify)}
	cfg.Scripts["publish"] = models.Script{publishCountScript(log)}
	control.WriteConfigModel(cfg)
	control.Commit("chore(release): assemble")
	controlBare = control.AddBareRemote()
	control.Git("push", "-q", "origin", "HEAD:refs/heads/"+harness.DefaultBranch)
	return control, sourceBare, controlBare, log
}

// configureControlSource gives a control checkout's source the identity its
// release commit is written under.
func configureControlSource(control *harness.Repo) {
	control.Git("-C", "sources/lib", "config", "user.email", "integration@dispat.test")
	control.Git("-C", "sources/lib", "config", "user.name", "dispat integration")
}

// freshControlClone is a CI checkout of the control repository with its
// source initialised at the pinned commit.
func freshControlClone(t *testing.T, controlBare string) *harness.Repo {
	t.Helper()
	clone := harness.Clone(t, controlBare)
	clone.Git("-c", "protocol.file.allow=always", "submodule", "update", "--init")
	configureControlSource(clone)
	return clone
}

// TestPolyrepoRefusedCheckpointIsNotRepublishedFromAFreshClone: the source
// record reached the source remote and the control checkpoint push was
// refused. A fresh clone pins the source before that record, plans the same
// version and, with commit.verify off, reads no remote; the tag it holds off
// its history is the record, so the run refuses with E335 (§27.7: the source is
// never republished) instead of publishing again.
func TestPolyrepoRefusedCheckpointIsNotRepublishedFromAFreshClone(t *testing.T) {
	control, sourceBare, controlBare, log := countingControlFleet(t, false)
	refuseBranchPushes(t, controlBare)

	failed := control.Release()
	require.NotZero(t, failed.Code, "stdout:\n%s", failed.Stdout)
	requireDiagnostic(t, failed, "E335")
	require.Equal(t, 1, publishCount(t, log, "lib", "0.1.0"))
	assert.Contains(t, control.Git("-C", sourceBare, "tag", "--list"), "lib@0.1.0")
	assert.Empty(t, remoteRefsUnder(control, sourceBare, "refs/dispat/receipts"),
		"the source push removed its receipt with the record")

	fresh := freshControlClone(t, controlBare)
	res := fresh.Release()
	require.NotZero(t, res.Code, "stdout:\n%s", res.Stdout)
	requireDiagnostic(t, res, "E335")
	assert.Contains(t, res.Stdout, "already records lib@0.1.0")
	assert.Equal(t, 1, publishCount(t, log, "lib", "0.1.0"), "the fresh clone did not publish again")
}

// TestPolyrepoRefusedSourcePushIsAdoptedByAFreshClone: the source's branch
// push is refused after publication. The same checkout cannot compose any
// more (its source is ahead of the gitlink, E330), and a fresh clone, pinned
// at the planned commit, records the receipt instead of publishing (W246).
func TestPolyrepoRefusedSourcePushIsAdoptedByAFreshClone(t *testing.T) {
	control, sourceBare, controlBare, log := countingControlFleet(t, true)
	planned := control.Git("-C", sourceBare, "rev-parse", "refs/heads/"+harness.DefaultBranch)
	heal := refuseBranchPushes(t, sourceBare)

	failed := control.Release()
	require.NotZero(t, failed.Code, "stdout:\n%s", failed.Stdout)
	requireDiagnostic(t, failed, "E335")
	require.Equal(t, 1, publishCount(t, log, "lib", "0.1.0"))
	heal()

	again := control.Release()
	require.NotZero(t, again.Code, "the same checkout is unpinned\nstdout:\n%s", again.Stdout)
	assert.Equal(t, 1, publishCount(t, log, "lib", "0.1.0"))

	fresh := freshControlClone(t, controlBare)
	res := fresh.Release()
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	requireDiagnostic(t, res, "W246")
	assert.Equal(t, 1, publishCount(t, log, "lib", "0.1.0"), "the fresh clone did not publish again")
	assert.Equal(t, planned, control.Git("-C", sourceBare, "rev-parse", "refs/tags/lib@0.1.0^{commit}"))
	assert.Empty(t, remoteRefsUnder(control, sourceBare, "refs/dispat/receipts"))
}
