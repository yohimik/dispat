// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScriptGroupSettleSurvivesComputeDependencyEdit(t *testing.T) {
	for _, fixture := range []struct{ format, document string }{
		{"json", `{"spaces":{"libs":{"path":"pkgs"}},"scripts":{"check":{"group":["a","b"],"settle":"any"},"a":"make","b":"check"}}`},
		{"yaml", `spaces: {libs: {path: pkgs}}
scripts:
  check: {group: [a, b], settle: any} # local choice
  a: make
  b: check
`},
		{"toml", `[spaces.libs]
path = "pkgs"
[scripts]
check = { group = ["a","b"], settle = "any" }
a = "make"
b = "check"
`},
	} {
		t.Run(fixture.format, func(t *testing.T) {
			path := writeConfigFile(t, "dispat."+fixture.format, fixture.document)
			err := applyConfigEdit(path, []string{"dependencies"}, Dependencies{{Consumer: "app", Provider: "core"}})
			if fixture.format == "toml" {
				require.ErrorIs(t, err, ErrTOMLEdit)
				require.Equal(t, fixture.document, readFile(t, path))
			} else {
				require.NoError(t, err)
				require.Equal(t, fixture.document, readFile(t, path+BackupSuffix))
			}
			cfg, err := Load(path, nil)
			require.NoError(t, err)
			require.Equal(t, "any", cfg.ScriptGroups["check"].Settle)
			require.Equal(t, []string{"a", "b"}, cfg.ScriptGroups["check"].Members)
		})
	}
}
