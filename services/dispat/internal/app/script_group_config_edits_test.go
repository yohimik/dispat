// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/ccme"

	"github.com/yohimik/dispat/services/dispat/internal/config"
)

// A non-default mode and reverse lexical order make loss and sorting visible.
func scriptGroupEditFile(t *testing.T, format string, linked bool) string {
	t.Helper()
	doc := map[string]string{
		"json": `{"spaces":{"libs":{"path":"pkgs"}},"scripts":{"checks":{"group":["zeta","alpha"],"settle":"race"},
			"zeta":"run z","alpha":"run a"},"runtime":{"type":"docker","image":"node:24"}}`,
		"yaml": `spaces: {libs: {path: pkgs}}
scripts:
  checks: {group: [zeta, alpha], settle: race}
  zeta: run z
  alpha: run a
runtime: {type: docker, image: "node:24"}
`,
		"toml": `[spaces.libs]
path = "pkgs"
[scripts]
checks = {group = ["zeta","alpha"], settle = "race"}
zeta = "run z"
alpha = "run a"
[runtime]
type = "docker"
image = "node:24"
`,
	}
	if linked {
		doc["json"] = `{"repository":"api",` + doc["json"][1:]
		doc["yaml"] = "repository: api\n" + doc["yaml"]
		doc["toml"] = "repository = 'api'\n" + doc["toml"]
	}
	path := filepath.Join(t.TempDir(), "dispat."+format)
	require.NoError(t, os.WriteFile(path, []byte(doc[format]), 0o600))
	return path
}

func readScriptGroupEdit(t *testing.T, path string) *config.File {
	t.Helper()
	cfg, err := config.Load(path, nil)
	require.NoError(t, err)
	require.Contains(t, cfg.ScriptGroups, "checks")
	require.Equal(t, []string{"zeta", "alpha"}, cfg.ScriptGroups["checks"].Members)
	require.Equal(t, "race", cfg.ScriptGroups["checks"].Settle)
	require.Equal(t, []string{"run z", "run a"}, cfg.Commands([]string{"checks"}))
	return cfg
}

func TestScriptGroupInitRefusesExistingConfig(t *testing.T) {
	for _, format := range []string{"json", "yaml", "toml"} {
		t.Run(format, func(t *testing.T) {
			path := scriptGroupEditFile(t, format, false)
			root := filepath.Dir(path)
			require.NoError(t, os.Mkdir(filepath.Join(root, ".git"), 0o700))
			before, err := os.ReadFile(path)
			require.NoError(t, err)
			_, err = InitConfig(root, format)
			require.ErrorContains(t, err, "already exists")
			after, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, before, after)
			readScriptGroupEdit(t, path)
		})
	}
}

func TestScriptGroupInteractiveConfigEdits(t *testing.T) {
	for _, format := range []string{"json", "yaml", "toml"} {
		t.Run(format, func(t *testing.T) {
			path := scriptGroupEditFile(t, format, false)
			root := filepath.Dir(path)
			seedManifest(t, root, "pkgs/core/package.json", `{"name":"core"}`)
			seedManifest(t, root, "pkgs/web/package.json", `{"name":"web","dependencies":{"core":"^1"}}`)
			cfg := readScriptGroupEdit(t, path)
			var out bytes.Buffer
			opts := ComputeOptions{Interactive: true, In: strings.NewReader("yes\n"), Out: &out}
			_, err := newTestApp(root, cfg, zerolog.Nop()).Compute(t.Context(), path, opts)
			if format == "toml" {
				require.ErrorIs(t, err, config.ErrTOMLEdit)
				require.Contains(t, out.String(), "[[dependencies.web]]")
				require.NoFileExists(t, path+config.BackupSuffix)
			} else {
				require.NoError(t, err)
			}
			cfg = readScriptGroupEdit(t, path)
			if format == "toml" {
				require.Empty(t, cfg.Dependencies)
			} else {
				require.Len(t, cfg.Dependencies, 1)
				require.Equal(t, "core", cfg.Dependencies[0].Provider)
			}

			pin := "node:24@sha256:" + strings.Repeat("a", 64)
			resolve := func(_ context.Context, tag string) (string, error) {
				require.Equal(t, "node:24", tag)
				return pin, nil
			}
			opts.In = strings.NewReader("yes\n")
			remaining, err := newTestApp(root, cfg, zerolog.Nop()).computeDocker(t.Context(), path, opts, resolve)
			require.NoError(t, err)
			require.Zero(t, remaining)
			require.Equal(t, pin, readScriptGroupEdit(t, path).Runtime.Image)
		})
	}
}

// Exercise the same collectors and per-file transaction as applySuggestions,
// without cloning a roster peer or asking Git to infer a baseline.
func TestScriptGroupBaselineAndRosterEdits(t *testing.T) {
	for _, format := range []string{"json", "yaml", "toml"} {
		t.Run(format, func(t *testing.T) {
			path := scriptGroupEditFile(t, format, true)
			cfg := readScriptGroupEdit(t, path)
			fleet := computeFleet(t, config.Repository{
				Name: "api", Root: filepath.Dir(path), ConfigPath: path, Config: cfg, Imported: true,
			})
			var edits fileEdits
			require.NoError(t, fleet.collectInitialEdits(&edits, path, []initialSuggestion{{
				repository: "api", pkg: "core", version: ccme.Version{Major: 2},
			}}))
			require.NoError(t, fleet.collectLinkEdits(&edits, path, []linkSuggestion{{
				kind: linkChangeRepository, repository: "api", peer: "sdk", url: "https://example.test/sdk.git",
			}}))
			require.Len(t, edits.byFile[path], 2)
			before, err := os.ReadFile(path)
			require.NoError(t, err)
			prepared, err := config.PrepareKeys(path, edits.byFile[path])
			if format == "toml" {
				require.ErrorIs(t, err, config.ErrTOMLEdit)
				after, err := os.ReadFile(path)
				require.NoError(t, err)
				require.Equal(t, before, after)
				readScriptGroupEdit(t, path)
				return
			}
			require.NoError(t, err)
			require.NoError(t, prepared.Commit())
			cfg = readScriptGroupEdit(t, path)
			require.Equal(t, "2.0.0", cfg.Initials["core"])
			require.Len(t, cfg.Repositories, 1)
			require.Equal(t, "sdk", cfg.Repositories[0].Name)
			saved, err := os.ReadFile(path + config.BackupSuffix)
			require.NoError(t, err)
			require.Equal(t, before, saved)
		})
	}
}
