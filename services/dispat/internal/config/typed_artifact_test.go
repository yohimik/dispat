// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package config

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func typedArtifactFixture(t *testing.T) (string, File) {
	t.Helper()
	root := writeModelRepo(t, minimalConfig(), "pkgs/core", "pkgs/other")
	cfg, err := Load(filepath.Join(root, "dispat.json"), nil)
	require.NoError(t, err)
	return root, *cfg
}

func TestTypedArtifactLadder(t *testing.T) {
	root, cfg := typedArtifactFixture(t)
	cfg.BuildArtifacts = []string{"root"}
	outputs := func() []string {
		t.Helper()
		pkgs, _, _, err := DiscoverPackages(&cfg, root)
		require.NoError(t, err)
		byName := packagesByName(pkgs)
		require.Contains(t, byName, "core")
		return byName["core"].Space.BuildOutputs
	}
	require.Equal(t, []string{"root"}, outputs())
	withLibs(&cfg, func(s *SpaceConfig) { s.BuildArtifacts = []string{"space"} })
	require.Equal(t, []string{"space"}, outputs())
	cfg.Packages = map[string]PackageConfig{"core": {BuildArtifacts: []string{"package"}}}
	require.Equal(t, []string{"package"}, outputs())
	cfg.Packages["core"] = PackageConfig{BuildArtifacts: []string{}}
	require.Equal(t, []string{}, outputs())
	cfg.Packages["core"] = PackageConfig{BuildOutputs: []string{"legacy"}}
	require.Equal(t, []string{"legacy"}, outputs())
	require.Nil(t, cfg.BuildOutputs)
	require.Nil(t, cfg.Spaces["libs"].BuildOutputs)

	override := spaceOverride(SpaceFile{BuildArtifacts: []string{"folder"}})
	merged := mergePackageOverride(rootDefaults(&cfg), override)
	require.Equal(t, []string{"folder"}, merged.BuildOutputs)
	require.Equal(t, merged.BuildOutputs, merged.BuildArtifacts)
}

func TestTypedArtifactConflictsBeforeMerge(t *testing.T) {
	for name, change := range map[string]func(*File){
		"root": func(c *File) {
			c.BuildArtifacts, c.BuildOutputs = []string{}, []string{"dist"}
			withLibs(c, func(s *SpaceConfig) { s.BuildOutputs = []string{"nearer"} })
		},
		"space": func(c *File) {
			withLibs(c, func(s *SpaceConfig) { s.BuildArtifacts, s.BuildOutputs = []string{"a"}, []string{"b"} })
		},
		"package": func(c *File) {
			c.Packages = map[string]PackageConfig{"core": {BuildArtifacts: []string{"a"}, BuildOutputs: []string{"b"}}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			root, cfg := typedArtifactFixture(t)
			change(&cfg)
			_, _, _, err := DiscoverPackages(&cfg, root)
			require.ErrorContains(t, err, "buildArtifacts")
			require.ErrorContains(t, err, "buildOutputs")
		})
	}
}

func TestTypedArtifactRunRoots(t *testing.T) {
	root, cfg := typedArtifactFixture(t)
	cfg.RunArtifacts = map[string][]string{"test": {"pkgs/core"}}
	_, _, _, err := DiscoverPackages(&cfg, root)
	require.ErrorContains(t, err, "runArtifacts")
	cfg.RunArtifacts = map[string][]string{"test": {"coverage"}}
	cfg.RunOutputs = map[string][]string{}
	_, _, _, err = DiscoverPackages(&cfg, root)
	require.ErrorContains(t, err, "runArtifacts")
	require.ErrorContains(t, err, "runOutputs")
}

func TestTypedArtifactValidationUsesCanonicalValues(t *testing.T) {
	_, cfg := typedArtifactFixture(t)
	cfg.BuildArtifacts = []string{"../outside"}
	require.ErrorContains(t, validateRootKeys(&cfg), "buildArtifacts")
	space := cfg.Spaces["libs"]
	space.BuildArtifacts = cfg.BuildArtifacts
	_, err := validateSpace("libs", space)
	require.ErrorContains(t, err, "buildArtifacts")
	require.ErrorContains(t, validatePackageLayer("core", PackageConfig{BuildArtifacts: cfg.BuildArtifacts}), "buildArtifacts")
	cfg.RunArtifacts = map[string][]string{"test": {"../outside"}}
	require.ErrorContains(t, validateRunOutputs(&cfg), "runArtifacts")
}
