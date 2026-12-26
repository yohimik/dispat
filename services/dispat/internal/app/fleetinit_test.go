// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
)

// initFleet is two peers linked both ways, each pushed to its own bare
// remote, and a plain clone of api: the checkout a colleague or a CI job
// starts from, with the link to sdk declared and not checked out.
type initFleet struct {
	base, sdk, sdkRemote, clone string
}

func newInitFleet(t *testing.T) *initFleet {
	t.Helper()
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "protocol.file.allow")
	t.Setenv("GIT_CONFIG_VALUE_0", "always")
	base := t.TempDir()
	f := &initFleet{base: base, sdk: filepath.Join(base, "sdk"), sdkRemote: filepath.Join(base, "sdk.git"),
		clone: filepath.Join(base, "clone")}
	api, apiRemote := filepath.Join(base, "api"), filepath.Join(base, "api.git")
	remotes := map[string]string{"api": apiRemote, "sdk": f.sdkRemote}
	roots := map[string]string{"api": api, "sdk": f.sdk}
	for name, root := range roots {
		other := "sdk"
		if name == "sdk" {
			other = "api"
		}
		cfg := &config.File{Repository: name, Commit: &config.CommitConfig{}, Run: &config.RunConfig{},
			Packages:     map[string]config.PackageConfig{name: {Path: "pkg"}},
			Repositories: []config.RepositoryLinkConfig{{Name: other, URL: remotes[other], Branch: "main"}}}
		settleRepo(t, root, cfg)
		data, err := json.Marshal(cfg)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(root, "dispat.json"), data, 0o644))
		settleGit(t, root, "add", "dispat.json")
		settleGit(t, root, "commit", "-qm", "chore: configure fleet")
		settleGit(t, base, "init", "-q", "--bare", remotes[name])
		settleGit(t, remotes[name], "symbolic-ref", "HEAD", "refs/heads/main")
		settleGit(t, root, "remote", "add", "origin", remotes[name])
		settleGit(t, root, "push", "-q", "origin", "HEAD:refs/heads/main")
	}
	for name, root := range roots {
		other := "sdk"
		if name == "sdk" {
			other = "api"
		}
		settleGit(t, root, "submodule", "add", "-q", "--name", other, "-b", "main", "--", remotes[other], ".links/"+other)
		settleGit(t, root, "commit", "-qm", "chore: link "+other)
		settleGit(t, root, "push", "-q", "origin", "HEAD:refs/heads/main")
	}
	settleGit(t, base, "clone", "-q", apiRemote, f.clone)
	return f
}

// app composes the clone the way compute does, leniently, so a link with no
// checkout is a finding rather than a refusal.
func (f *initFleet) app(t *testing.T) *App {
	t.Helper()
	path := filepath.Join(f.clone, "dispat.json")
	cfg, err := config.Load(path, nil)
	require.NoError(t, err)
	a := newTestApp(f.clone, cfg, zerolog.Nop())
	a.workspace, err = config.ComposeWorkspaceForRepair(context.Background(), cfg, path, f.clone, nil, nil, nil)
	require.NoError(t, err)
	return a
}

func (f *initFleet) initLinks(t *testing.T) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := f.app(t).InitFleetLinks(t.Context(), filepath.Join(f.clone, "dispat.json"), &out)
	return out.String(), err
}

// TestInitFleetLinksInitializesAtTheTipAndRepeats: a link with no checkout is
// initialized at its branch tip, the back-link inside it stays an empty
// folder, and running it again changes nothing.
func TestInitFleetLinksInitializesAtTheTipAndRepeats(t *testing.T) {
	f := newInitFleet(t)
	out, err := f.initLinks(t)
	require.NoError(t, err)
	assert.Contains(t, out, "initialized api .links/sdk")
	assert.Contains(t, out, "1 initialized, 0 updated, 0 already current")
	link := filepath.Join(f.clone, ".links", "sdk")
	assert.Equal(t, settleGit(t, f.sdk, "rev-parse", "HEAD"), settleGit(t, link, "rev-parse", "HEAD"),
		"the link is at sdk's branch tip, which holds its own link back")
	backLink, err := os.ReadDir(filepath.Join(link, ".links", "api"))
	require.NoError(t, err)
	assert.Empty(t, backLink, "the back-link is never checked out")

	out, err = f.initLinks(t)
	require.NoError(t, err)
	assert.Contains(t, out, "current api .links/sdk")
	assert.Contains(t, out, "0 initialized, 0 updated, 1 already current")
}

// TestInitFleetLinksMovesAStaleLinkToItsTip: a checkout behind its branch is
// moved forward.
func TestInitFleetLinksMovesAStaleLinkToItsTip(t *testing.T) {
	f := newInitFleet(t)
	_, err := f.initLinks(t)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(f.sdk, "pkg", "input"), []byte("two"), 0o644))
	settleGit(t, f.sdk, "commit", "-qam", "feat(pkg): two")
	settleGit(t, f.sdk, "push", "-q", "origin", "HEAD:refs/heads/main")

	out, err := f.initLinks(t)
	require.NoError(t, err)
	assert.Contains(t, out, "updated api .links/sdk")
	assert.Equal(t, settleGit(t, f.sdk, "rev-parse", "HEAD"),
		settleGit(t, filepath.Join(f.clone, ".links", "sdk"), "rev-parse", "HEAD"))
}

// TestInitFleetLinksNeverDiscardsWork: uncommitted changes and commits the
// remote lacks are refused by name, and the checkout is left where it was.
func TestInitFleetLinksNeverDiscardsWork(t *testing.T) {
	f := newInitFleet(t)
	_, err := f.initLinks(t)
	require.NoError(t, err)
	link := filepath.Join(f.clone, ".links", "sdk")
	settleGit(t, link, "config", "user.email", "test@example.com")
	settleGit(t, link, "config", "user.name", "Test")
	require.NoError(t, os.WriteFile(filepath.Join(link, "pkg", "input"), []byte("edited"), 0o644))

	_, err = f.initLinks(t)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "repository sdk at "+link+" has uncommitted changes (pkg/input)")
	assert.Contains(t, err.Error(), config.FleetLinksInitCommand)

	settleGit(t, link, "commit", "-qam", "feat(pkg): local only")
	local := settleGit(t, link, "rev-parse", "HEAD")
	_, err = f.initLinks(t)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "repository sdk at "+link+" holds commits its remote does not have")
	assert.Equal(t, local, settleGit(t, link, "rev-parse", "HEAD"), "the local commit is still checked out")
}

// TestInitFleetLinksFailsClosedOffline: a remote that cannot be fetched stops
// the command with the repository named, before anything moves.
func TestInitFleetLinksFailsClosedOffline(t *testing.T) {
	f := newInitFleet(t)
	_, err := f.initLinks(t)
	require.NoError(t, err)
	require.NoError(t, os.Rename(f.sdkRemote, f.sdkRemote+".gone"))

	_, err = f.initLinks(t)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "repository sdk at "+filepath.Join(f.clone, ".links", "sdk")+": fetching its remote")
}

// TestInitFleetLinksRefusesAWorkspaceThatIsNotLinked: a single repository or
// a control repository has nothing for it to do, and says which command does.
func TestInitFleetLinksRefusesAWorkspaceThatIsNotLinked(t *testing.T) {
	a := newTestApp(t.TempDir(), &config.File{}, zerolog.Nop())
	err := a.InitFleetLinks(t.Context(), "dispat.json", &bytes.Buffer{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "git submodule update --init")
}

// setSDKCommitBranch gives sdk its own commit.branch, committed and pushed to
// main, so a clone composes it with that setting.
func (f *initFleet) setSDKCommitBranch(t *testing.T, branch string) {
	t.Helper()
	path := filepath.Join(f.sdk, "dispat.json")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var cfg config.File
	require.NoError(t, json.Unmarshal(data, &cfg))
	cfg.Commit = &config.CommitConfig{Branch: branch}
	data, err = json.Marshal(&cfg)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0o644))
	settleGit(t, f.sdk, "commit", "-qam", "chore: release from "+branch)
	settleGit(t, f.sdk, "push", "-q", "origin", "HEAD:refs/heads/main")
}

// TestInitFleetLinksChecksOutTheBranchTheStaleCheckReads: a peer's own
// commit.branch wins over the branch its link follows, so the link lands on
// the tip the stale check compares it with.
func TestInitFleetLinksChecksOutTheBranchTheStaleCheckReads(t *testing.T) {
	f := newInitFleet(t)
	f.setSDKCommitBranch(t, "release")
	settleGit(t, f.sdk, "commit", "-q", "--allow-empty", "-m", "chore: release line")
	settleGit(t, f.sdk, "push", "-q", "origin", "HEAD:refs/heads/release")
	releaseTip := settleGit(t, f.sdk, "rev-parse", "HEAD")

	_, err := f.initLinks(t)
	require.NoError(t, err)
	link := filepath.Join(f.clone, ".links", "sdk")
	assert.Equal(t, releaseTip, settleGit(t, link, "rev-parse", "HEAD"))

	out, err := f.initLinks(t)
	require.NoError(t, err)
	assert.Contains(t, out, "0 initialized, 0 updated, 1 already current")
}

// TestInitFleetLinksRefusesABranchItsRemoteLacks: a commit.branch the remote
// does not have is refused with both settings named, not papered over.
func TestInitFleetLinksRefusesABranchItsRemoteLacks(t *testing.T) {
	f := newInitFleet(t)
	f.setSDKCommitBranch(t, "release")

	_, err := f.initLinks(t)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "repository sdk: its `commit.branch` names branch release, which its remote origin does not have, while the fleet link follows main")
	assert.Contains(t, err.Error(), "the roster's `branch`")
}

// TestLinkFindingMessageFallsBackToASentence: a link composition reports
// nothing about still gets a sentence, never an empty tail.
func TestLinkFindingMessageFallsBackToASentence(t *testing.T) {
	f := newInitFleet(t)
	assert.Equal(t, fleetInitNoFindingText, f.app(t).linkFindingMessage("api", "nobody"))
}
