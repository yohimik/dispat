// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScriptGroupSettleFileKeepsTheSettingsBoundary(t *testing.T) {
	for _, test := range []struct{ name, mode string }{
		{"empty object", "{}"}, {"empty list", "[]"}, {"null", "null"},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := writeConfigFile(t, "dispat.json", `{
				"spaces":{"libs":{"path":"pkgs"}},
				"scripts":{"checks":{"group":["a","b"],"settle":`+test.mode+`},"a":"make","b":"check"}
			}`)
			tree, err := readTree(path)
			require.NoError(t, err)
			require.Contains(t, rawEntries(tree.Root, "scripts", "checks"), "settle")
			group := rawEntries(settings(tree.Root), "scripts", "checks")
			cfg, err := Load(path, nil)
			if test.mode == "{}" {
				// The file language prunes empty objects before decoding any declaration.
				require.NotContains(t, group, "settle")
				require.NoError(t, err)
				require.Equal(t, []string{"a", "b"}, cfg.ScriptGroups["checks"].Members)
				require.Empty(t, cfg.ScriptGroups["checks"].Settle)
				return
			}
			require.Contains(t, group, "settle")
			if test.mode == "null" {
				require.NoError(t, err)
				require.Equal(t, []string{"a", "b"}, cfg.ScriptGroups["checks"].Members)
				require.Empty(t, cfg.ScriptGroups["checks"].Settle)
				return
			}
			require.ErrorContains(t, err, "checks.settle")
		})
	}
}
