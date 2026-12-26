// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
)

// peerRosterLinkPath is where sdk's own roster asks for its link to api.
const peerRosterLinkPath = "peers/api"

// TestApplyLinkChangesPutsTheBackLinkWhereThePeerRosterAsks: the other half
// of a link is declared inside the peer, so it lives at the path the peer's
// own roster states for the linking repository, not at the fleet default.
func TestApplyLinkChangesPutsTheBackLinkWhereThePeerRosterAsks(t *testing.T) {
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "protocol.file.allow")
	t.Setenv("GIT_CONFIG_VALUE_0", "always")
	base := t.TempDir()
	api, sdk := filepath.Join(base, "api"), filepath.Join(base, "sdk")
	apiCfg := &config.File{Repository: "api", Polyrepo: true, Commit: &config.CommitConfig{}, Run: &config.RunConfig{},
		Packages:     map[string]config.PackageConfig{"api": {Path: "pkg"}},
		Repositories: []config.RepositoryLinkConfig{{Name: "sdk", URL: sdk, Branch: "main"}}}
	sdkCfg := &config.File{Repository: "sdk", Polyrepo: true, Commit: &config.CommitConfig{}, Run: &config.RunConfig{},
		Packages:     map[string]config.PackageConfig{"sdk": {Path: "pkg"}},
		Repositories: []config.RepositoryLinkConfig{{Name: "api", URL: api, Path: peerRosterLinkPath, Branch: "main"}}}
	settleRepo(t, api, apiCfg)
	settleRepo(t, sdk, sdkCfg)
	for root, cfg := range map[string]*config.File{api: apiCfg, sdk: sdkCfg} {
		data, err := json.Marshal(cfg)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(root, "dispat.json"), data, 0o644))
		settleGit(t, root, "add", "dispat.json")
		settleGit(t, root, "commit", "-qm", "chore: configure fleet")
	}
	origin := filepath.Join(base, "api.git")
	settleGit(t, base, "init", "-q", "--bare", origin)
	settleGit(t, api, "remote", "add", "origin", origin)
	settleGit(t, api, "push", "-q", "origin", "HEAD:refs/heads/main")

	a := newTestApp(api, apiCfg, zerolog.Nop())
	a.workspace = &config.Workspace{ControlRoot: api,
		Repositories: []config.Repository{
			{Name: "api", Root: api, ConfigPath: filepath.Join(api, "dispat.json"), Config: apiCfg, Commit: apiCfg.Commit, Imported: true, Entry: true},
		}}
	var out bytes.Buffer
	require.NoError(t, a.applyLinkChanges(t.Context(), applyLinkChangesOptions{configPath: filepath.Join(api, "dispat.json"), changes: []linkSuggestion{{
		kind: linkChangeLink, repository: "api", peer: "sdk", path: ".links/sdk", url: sdk, branch: "main",
	}}, topology: "chain", isFollowing: true, output: &out}))

	nested := filepath.Join(api, ".links", "sdk")
	assert.Equal(t, peerRosterLinkPath, settleGit(t, nested, "config", "--file", ".gitmodules", "submodule.api.path"))
	assert.DirExists(t, filepath.Join(nested, "peers", "api"))
	assert.NoDirExists(t, filepath.Join(nested, ".links", "api"))
	assert.Contains(t, out.String(), "declared api inside sdk at "+peerRosterLinkPath)
}

// TestBackLinkPathFallsBackToTheDefaultWithoutAPeerConfiguration: a checkout
// holding no configuration states no path, and the fleet default is used.
func TestBackLinkPathFallsBackToTheDefaultWithoutAPeerConfiguration(t *testing.T) {
	a := computeFleet(t, fleetPeer("api", []string{"sdk"}, nil))

	assert.Equal(t, config.DefaultLinkPath("api"), a.backLinkPath(t.TempDir(), "sdk", "api"))
}

// TestBackLinkPathReadsAComposedPeerRoster: a peer the workspace already
// composed answers from its roster without reading its checkout again.
func TestBackLinkPathReadsAComposedPeerRoster(t *testing.T) {
	sdk := fleetPeer("sdk", []string{"api"}, nil)
	sdk.Config.Repositories[0].Path = peerRosterLinkPath
	a := computeFleet(t, fleetPeer("api", []string{"sdk"}, nil), sdk)

	assert.Equal(t, peerRosterLinkPath, a.backLinkPath(filepath.Join(t.TempDir(), "missing"), "sdk", "api"))
}
