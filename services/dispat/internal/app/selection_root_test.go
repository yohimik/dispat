// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
)

// defaultRoot is --root as an invocation that names none spells it.
const defaultRoot = "."

// TestSpacePathsOfAComposedWorkspaceUnderTheDefaultRoot: a composed
// workspace roots each repository at an absolute path while --root stays `.`,
// and every configured space is still named from the root, the entry's own
// and a peer's alike.
func TestSpacePathsOfAComposedWorkspaceUnderTheDefaultRoot(t *testing.T) {
	entry, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	t.Chdir(entry)
	apiCfg := &config.File{Repository: "api",
		Spaces: map[string]config.SpaceConfig{"api": {Path: config.PathList{"packages"}}}}
	sdkCfg := &config.File{Repository: "sdk",
		Spaces: map[string]config.SpaceConfig{"sdk": {Path: config.PathList{"packages"}}}}
	a := newTestApp(defaultRoot, apiCfg, zerolog.Nop())
	a.workspace = &config.Workspace{ControlRoot: entry, Repositories: []config.Repository{
		{Name: "api", Root: entry, Config: apiCfg, Imported: true, Entry: true},
		{Name: "sdk", Root: filepath.Join(entry, ".links", "sdk"), Config: sdkCfg, Imported: true, Linker: "api"},
	}}

	paths := a.spacePaths()

	assert.Equal(t, []string{"packages"}, paths["api"], "the entry's own space")
	assert.Equal(t, []string{".links/sdk/packages"}, paths["sdk"], "a peer's space")
}

// TestSpacePathsOfASingleRepositoryUnderTheDefaultRoot: without a composed
// workspace the paths are the configured ones, as they always were.
func TestSpacePathsOfASingleRepositoryUnderTheDefaultRoot(t *testing.T) {
	t.Chdir(t.TempDir())
	cfg := &config.File{Spaces: map[string]config.SpaceConfig{"libs": {Path: config.PathList{"packages/libs"}}}}
	a := newTestApp(defaultRoot, cfg, zerolog.Nop())

	assert.Equal(t, map[string][]string{"libs": {"packages/libs"}}, a.spacePaths())
}

// TestRelPathRelatesAnAbsolutePathToTheDefaultRoot: compute names a file of a
// composed workspace from the root the user typed, not by its absolute path.
func TestRelPathRelatesAnAbsolutePathToTheDefaultRoot(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	cwd, err := filepath.Abs(defaultRoot)
	require.NoError(t, err)

	assert.Equal(t, ".links/sdk/dispat.json", relPath(defaultRoot, filepath.Join(cwd, ".links", "sdk", "dispat.json")))
	assert.Equal(t, "packages/core", relPath(defaultRoot, "packages/core"), "a relative path keeps its spelling")
}
