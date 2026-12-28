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

func TestLoadRunOnValidatesEveryRawSpelling(t *testing.T) {
	for _, test := range []struct {
		name      string
		extension string
		document  string
	}{
		{"json nested empty", "json", `{"execution":{"concurrency":2,"runOn":{}}}`},
		{"json dotted empty", "json", `{"execution.concurrency":2,"Execution.RunOn":{}}`},
		{"json dotted descend", "json", `{"execution.runOn.nested":{}}`},
		{"json nested dotted descend", "json", `{"execution":{"runOn.nested":{}}}`},
		{"json recursively empty", "json", `{"execution":{"runOn":{"nested":{"map":{}}}}}`},
		{"json invalid nested valid dotted", "json", `{"execution":{"runOn":"false"},"execution.runOn":false}`},
		{"json valid nested invalid dotted", "json", `{"execution":{"runOn":false},"execution.runOn":{}}`},
		{"yaml nested empty", "yaml", "execution: {concurrency: 2, runOn: {}}\n"},
		{"yaml dotted empty", "yaml", "execution.concurrency: 2\nexecution.runOn: {}\n"},
		{"yaml recursively empty", "yaml", "execution:\n  runOn:\n    nested: {}\n"},
		{"yaml invalid nested valid dotted", "yaml", "execution: {runOn: {}}\nexecution.runOn: false\n"},
		{"yaml valid nested invalid dotted", "yaml", "execution: {runOn: false}\nexecution.runOn: {}\n"},
		{"toml nested empty", "toml", "[execution]\nconcurrency = 2\nrunOn = {}\n"},
		{"toml dotted empty", "toml", "\"execution.concurrency\" = 2\n\"Execution.RunOn\" = {}\n"},
		{"toml recursively empty", "toml", "[execution.runOn.nested.map]\n"},
		{"toml invalid nested valid dotted", "toml", "\"execution.runOn\" = false\n[execution]\nrunOn = {}\n"},
		{"toml valid nested invalid dotted", "toml", "\"execution.runOn\" = {}\n[execution]\nrunOn = false\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "dispat."+test.extension)
			require.NoError(t, os.Mkdir(filepath.Join(root, "core"), 0o755))
			document := test.document
			switch test.extension {
			case "json":
				document = `{"packages":{"core":{"path":"core"}},` + document[1:]
			case "yaml":
				document = "packages: {core: {path: core}}\n" + document
			case "toml":
				document += "\n[packages.core]\npath = \"core\"\n"
			}
			require.NoError(t, os.WriteFile(path, []byte(document), 0o644))
			_, err := Load(path, nil)
			require.ErrorContains(t, err, "execution.runOn must be a boolean")
			require.Equal(t, DiagnosticExecution, DiagnosticCode(err))
		})
	}
}

func TestRepairReportsDisallowedLinkedRunOn(t *testing.T) {
	api, sdk := choreoPair(t)
	path := filepath.Join(sdk, "dispat.json")
	document, err := os.ReadFile(path)
	require.NoError(t, err)
	var tree map[string]any
	require.NoError(t, json.Unmarshal(document, &tree))
	tree["execution"] = map[string]any{"runOn": true}
	document, err = json.Marshal(tree)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, document, 0o644))
	workspaceGit(t, sdk, "add", "dispat.json")
	workspaceGit(t, sdk, "commit", "-m", "test: set linked runOn")
	choreoFollowRemote(t, api, DefaultLinkPath("sdk"))

	entry := filepath.Join(api, "dispat.json")
	config, err := Load(entry, nil)
	require.NoError(t, err)
	workspace, err := ComposeWorkspaceForRepair(t.Context(), config, entry, api, nil, nil, nil)
	require.NoError(t, err)
	require.Equal(t, []string{"api"}, choreoNames(workspace))
	findings := workspace.LinkFindings()
	require.Len(t, findings, 1)
	require.Equal(t, DiagnosticExecution, findings[0].Code)
	require.Equal(t, "api", findings[0].Repository)
	require.Equal(t, "sdk", findings[0].Peer)
	require.Contains(t, findings[0].Message, "cannot set execution.runOn outside the entry configuration")
}
