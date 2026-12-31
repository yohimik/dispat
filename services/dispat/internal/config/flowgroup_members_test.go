// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFlowGroupMemberKeepsItsOwnPlacement(t *testing.T) {
	pkgs, err := loadRawFlow(t, map[string]any{
		"build": "build", "unit": "check", "scan": "check", "summary": "report",
		"lint":   map[string]any{"script": "lint", "after": "scan", "before": "summary"},
		"checks": map[string]any{"group": []string{"unit", "lint"}, "after": "build"},
	})
	require.NoError(t, err)
	require.NoError(t, CheckStageGraphs(pkgs))
	graph := coreOf(t, pkgs).StageGraph
	require.Equal(t, []string{"version", "build", "scan"}, graph.Predecessors("lint"))
	require.Equal(t, []string{"version", "build"}, graph.Predecessors("unit"))
	require.Equal(t, []string{"version", "build", "lint"}, graph.Predecessors("summary"))
}

func TestFlowGroupMemberTakesBothGroupsPlacements(t *testing.T) {
	pkgs, err := loadRawFlow(t, map[string]any{
		"build": "build", "unit": "check", "lint": "lint", "scan": "check", "summary": "report",
		"checks": map[string]any{"group": []string{"unit", "lint"}, "before": "build"},
		"audits": map[string]any{"group": []string{"lint", "scan"}, "before": "summary"},
	})
	require.NoError(t, err)
	require.NoError(t, CheckStageGraphs(pkgs))
	graph := coreOf(t, pkgs).StageGraph
	require.Equal(t, []string{"version", "lint", "unit"}, graph.Predecessors("build"))
	require.Equal(t, []string{"version", "build", "lint", "scan"}, graph.Predecessors("summary"))
	require.False(t, graph.IsNode("checks"))
	require.False(t, graph.IsNode("audits"))
}

func TestFlowGroupPlacesPreparingMembersInTOML(t *testing.T) {
	const document = `[scripts]
work = "echo prepare"
[spaces.libs]
path = "packages"
[spaces.libs.flow]
sign = "work"
version = "work"
build = "work"
prepare = {group = ["version", "sign"], before = "build"}
`
	root := t.TempDir()
	path := filepath.Join(root, "dispat.toml")
	require.NoError(t, os.MkdirAll(filepath.Join(root, "packages", "core"), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(document), 0o600))
	loaded, err := Load(path, nil)
	require.NoError(t, err)
	pkgs, _, _, err := DiscoverPackages(loaded, root)
	require.NoError(t, err)
	require.NoError(t, CheckStageGraphs(pkgs))
	graph := coreOf(t, pkgs).StageGraph
	require.Equal(t, []string{"sign", "version", "build"}, graph.Stages())
	// Placing both stages explicitly removes the default sign-to-version edge.
	require.False(t, graph.IsBefore("sign", "version"))
	require.False(t, graph.IsBefore("version", "sign"))
	require.Equal(t, []string{"sign", "version"}, graph.Predecessors("build"))
}
