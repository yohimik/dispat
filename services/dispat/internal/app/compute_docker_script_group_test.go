// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
)

func TestScriptGroupSurvivesDockerImagePin(t *testing.T) {
	pin := "node:24@sha256:" + strings.Repeat("a", 64)
	for _, fixture := range []struct{ format, document string }{
		{"json", `{"spaces":{"libs":{"path":"pkgs"}},"scripts":{"Checks":{"group":["lint","test:unit"],"settle":"race"},
			"lint":"scan","test:unit":["prepare","check"]},"runtime":{"type":"docker","image":"node:24"}}`},
		{"yaml", `spaces: {libs: {path: pkgs}}
scripts:
  Checks: {group: [lint, "test:unit"], settle: race}
  lint: scan
  test:unit: [prepare, check]
runtime: {type: docker, image: "node:24"}
`},
		{"toml", `[spaces.libs]
path = "pkgs"
[scripts]
Checks = { group = ["lint", "test:unit"], settle = "race" }
lint = "scan"
"test:unit" = ["prepare", "check"]
[runtime]
type = "docker"
image = "node:24"
`},
	} {
		t.Run(fixture.format, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "dispat."+fixture.format)
			require.NoError(t, os.WriteFile(path, []byte(fixture.document), 0o600))
			before, err := config.Load(path, nil)
			require.NoError(t, err)
			require.Equal(t, "node:24", before.Runtime.Image)
			apply, err := prepareDockerEdits(path, []config.Edit{{KeyPath: []string{"runtime", "image"}, Value: pin}})
			require.NoError(t, err)
			require.NoError(t, apply())
			after, err := config.Load(path, nil)
			require.NoError(t, err)
			require.Equal(t, pin, after.Runtime.Image)
			require.Equal(t, before.ScriptGroups, after.ScriptGroups)
			require.Equal(t, "race", after.ScriptGroups["Checks"].Settle)
			require.Equal(t, []string{"lint", "test:unit"}, after.ScriptGroups["Checks"].Members)
			require.Equal(t, []string{"scan", "prepare", "check"}, after.Commands([]string{"checks"}))
			saved, err := os.ReadFile(path + config.BackupSuffix)
			require.NoError(t, err)
			require.Equal(t, fixture.document, string(saved))
		})
	}
}
