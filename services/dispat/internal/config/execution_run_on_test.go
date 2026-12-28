// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoadRunOnPreservesAnExplicitBoolean(t *testing.T) {
	for _, test := range []struct {
		name    string
		enabled bool
		want    string
	}{
		{name: "disabled", enabled: false, want: `{"runOn":false}`},
		{name: "enabled", enabled: true, want: `{"runOn":true}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := writeRawRepo(t, map[string]any{
				"packages":  map[string]any{"core": map[string]any{"path": "pkgs/core"}},
				"execution": map[string]any{"runOn": test.enabled},
			}, "pkgs/core")
			cfg, err := Load(filepath.Join(root, "dispat.json"), nil)
			require.NoError(t, err)
			require.Equal(t, test.enabled, cfg.Execution.IsRunOnRequested())
			data, err := json.Marshal(cfg.Execution)
			require.NoError(t, err)
			require.JSONEq(t, test.want, string(data))
		})
	}
}

func TestLoadRunOnRejectsNonBooleans(t *testing.T) {
	for _, test := range []struct {
		name  string
		value any
	}{
		{name: "string", value: "false"},
		{name: "number", value: 1},
		{name: "null", value: nil},
		{name: "object", value: map[string]any{"enabled": true}},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := writeRawRepo(t, map[string]any{
				"packages":  map[string]any{"core": map[string]any{"path": "pkgs/core"}},
				"execution": map[string]any{"RuNoN": test.value},
			}, "pkgs/core")
			_, err := Load(filepath.Join(root, "dispat.json"), nil)
			require.ErrorContains(t, err, "execution.runOn must be a boolean")
			require.Equal(t, DiagnosticExecution, DiagnosticCode(err))
		})
	}
}

func TestLoadRunOnRejectsNullInADottedKey(t *testing.T) {
	root := writeRawRepo(t, map[string]any{
		"packages":        map[string]any{"core": map[string]any{"path": "pkgs/core"}},
		"execution.runOn": nil,
	}, "pkgs/core")
	_, err := Load(filepath.Join(root, "dispat.json"), nil)
	require.ErrorContains(t, err, "execution.runOn must be a boolean")
	require.Equal(t, DiagnosticExecution, DiagnosticCode(err))
}

func TestRunOnPreferenceDefaultsToEnabled(t *testing.T) {
	var unset *ExecutionConfig
	require.True(t, unset.IsRunOnRequested())
	require.True(t, (&ExecutionConfig{}).IsRunOnRequested())
}

func TestLinkedPeerCannotSetRunOnForTheEntry(t *testing.T) {
	api, sdk := choreoPair(t)
	path := filepath.Join(sdk, "dispat.json")
	config, err := os.ReadFile(path)
	require.NoError(t, err)
	var tree map[string]any
	require.NoError(t, json.Unmarshal(config, &tree))
	tree["execution"] = map[string]any{"runOn": false}
	document, err := json.Marshal(tree)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, document, 0o644))
	workspaceGit(t, sdk, "add", "dispat.json")
	workspaceGit(t, sdk, "commit", "-m", "test: set runOn")

	_, _, err = choreoCompose(t, sdk, LinkedOptions{})
	require.NoError(t, err, "the owner may set runOn when serving as entry")

	choreoFollowRemote(t, api, DefaultLinkPath("sdk"))
	_, _, err = choreoCompose(t, api, LinkedOptions{})
	require.ErrorContains(t, err, "repository \"sdk\" cannot set execution.runOn outside the entry configuration")
	require.Equal(t, DiagnosticExecution, DiagnosticCode(err))
}

func TestLoadRunOnRejectsDelegatedPackagePolicy(t *testing.T) {
	root := writeRawRepo(t, map[string]any{
		"packages": map[string]any{
			"core": map[string]any{"path": "pkgs/core", "execution": map[string]any{"runOn": false}},
		},
	}, "pkgs/core")
	_, err := Load(filepath.Join(root, "dispat.json"), nil)
	require.ErrorContains(t, err, "execution")

	var folder PackageConfig
	require.ErrorContains(t, decodePackageConfig(map[string]any{
		"execution": map[string]any{"runOn": true},
	}, &folder), "execution")
}
