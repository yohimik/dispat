// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/yohimik/dispat/services/dispat/internal/config"
)

func TestScriptGroupComputePreservesDeclarations(t *testing.T) {
	for _, fixture := range []struct{ format, document string }{
		{"json", `{
			"scripts":{"Checks":{"group":["lint","test:unit"],"settle":"any"},
				"lint":"lint command","test:unit":["prepare","check"]},
			"spaces":{"libs":{"path":"packages","flow":{"build":"lint","beforeBuild":"checks"}}}
		}`},
		{"yaml", `scripts:
  Checks: {group: [lint, "test:unit"], settle: any}
  lint: lint command
  test:unit: [prepare, check]
spaces:
  libs:
    path: packages
    flow: {build: lint, beforeBuild: checks}
`},
		{"toml", `[scripts]
Checks = { group = ["lint", "test:unit"], settle = "any" }
lint = "lint command"
"test:unit" = ["prepare", "check"]
[spaces.libs]
path = "packages"
flow = { build = "lint", beforeBuild = "checks" }
`},
	} {
		t.Run(fixture.format, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "dispat."+fixture.format)
			require.NoError(t, os.WriteFile(path, []byte(fixture.document), 0o644))
			seedManifest(t, root, "packages/core/package.json", `{"name":"core"}`)
			seedManifest(t, root, "packages/web/package.json", `{"name":"web","dependencies":{"core":"^1"}}`)
			compute := func(output *bytes.Buffer) error {
				t.Helper()
				cfg, err := config.Load(path, nil)
				require.NoError(t, err)
				require.Equal(t, []string{"lint command", "prepare", "check"}, cfg.Commands([]string{"checks"}))
				app := newTestApp(root, cfg, zerolog.Nop())
				_, err = app.Compute(t.Context(), path, ComputeOptions{Write: true, Out: output})
				return err
			}
			var output bytes.Buffer
			err := compute(&output)
			written, readErr := os.ReadFile(path)
			require.NoError(t, readErr)
			if fixture.format == "toml" {
				require.ErrorIs(t, err, config.ErrTOMLEdit)
				require.Contains(t, output.String(), "[[dependencies.web]]")
				require.Equal(t, fixture.document, string(written))
				return
			}
			require.NoError(t, err)
			require.NotEqual(t, fixture.document, string(written))
			var original, changed map[string]any
			require.NoError(t, yaml.Unmarshal([]byte(fixture.document), &original))
			require.NoError(t, yaml.Unmarshal(written, &changed))
			require.Contains(t, changed, "dependencies")
			require.Equal(t, original["scripts"], changed["scripts"])
			require.Equal(t, original["spaces"], changed["spaces"])
			backup, err := os.ReadFile(path + config.BackupSuffix)
			require.NoError(t, err)
			require.Equal(t, fixture.document, string(backup))

			old := time.Unix(1700000000, 0)
			require.NoError(t, os.Chtimes(path, old, old))
			before, err := os.Stat(path)
			require.NoError(t, err)
			output.Reset()
			require.NoError(t, compute(&output))
			require.Contains(t, output.String(), "in sync")
			after, err := os.Stat(path)
			require.NoError(t, err)
			require.Equal(t, before.ModTime(), after.ModTime())
			second, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, written, second)
		})
	}
}
