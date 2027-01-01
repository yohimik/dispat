// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScriptGroupSettleTravelsOnlyWithTheGroupSpan(t *testing.T) {
	for _, fixture := range []struct{ format, document string }{
		{"json", `{"spaces":{"libs":{"path":"pkgs"}},"scripts":{"a":"start","b":"check","check":{"group":["a","b"],"SETTLE":"race"}},
			"run":{"postAll":["a","CHECK","b"]}}`},
		{"yaml", `spaces: {libs: {path: pkgs}}
scripts:
  a: start
  b: check
  check: {group: [a, b], settle: race}
run: {postAll: [a, CHECK, b]}
`},
		{"toml", `[spaces.libs]
path = "pkgs"
[scripts]
a = "start"
b = "check"
check = {group = ["a","b"], settle = "race"}
[run]
postAll = ["a","CHECK","b"]
`},
	} {
		t.Run(fixture.format, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "dispat."+fixture.format)
			require.NoError(t, os.WriteFile(path, []byte(fixture.document), 0o644))
			cfg, err := Load(path, nil)
			require.NoError(t, err)
			data, err := json.Marshal(ScriptSpans(cfg, cfg.Run.PostAll))
			require.NoError(t, err)
			require.JSONEq(t, `[{"commands":["start"]},{"settle":"race","members":[
				{"name":"a","commands":["start"]},{"name":"b","commands":["check"]}]},{"commands":["check"]}]`, string(data))
		})
	}
}

func TestScriptGroupSettleResetsOnNearerDeclaration(t *testing.T) {
	root := writeRawFile(t, `{
		"scripts":{"check":{"group":["a","b"],"settle":"race"},"a":"start","b":"check"},
		"flow":{"build":"check","beforeBuild":"CHECK"},
		"autoVersion":{"syncLock":"check"},
		"spaces":{"libs":{"path":"pkgs","scripts":{"CHECK":{"group":["a","b"],"settle":"any"}},
			"packages":{"middle":{"scripts":{"Check":{"group":["a","b"]}}}}}}
	}`, "pkgs/core", "pkgs/middle", "pkgs/other")
	require.NoError(t, os.WriteFile(filepath.Join(root, "pkgs", "core", "dispat.json"),
		[]byte(`{"scripts":{"check":{"group":["a","b"],"settle":"all"}}}`), 0o644))
	packages, err := discoverPackages(t, root)
	require.NoError(t, err)
	byName := packagesByName(packages)
	for name, mode := range map[string]string{"core": "all", "middle": "", "other": "any"} {
		for _, stage := range []string{"build", "beforeBuild", "syncLock"} {
			spans := byName[name].Space.StageScriptGroups[stage]
			require.Len(t, spans, 1)
			data, err := json.Marshal(spans[0])
			require.NoError(t, err)
			var span map[string]any
			require.NoError(t, json.Unmarshal(data, &span))
			if mode == "" {
				require.NotContains(t, span, "settle")
			} else {
				require.Equal(t, mode, span["settle"])
			}
		}
	}
}
