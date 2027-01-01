// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
)

func TestScriptGroupExecDrainsLateMembersInTheSelectedDirectory(t *testing.T) {
	var cfg config.File
	require.NoError(t, json.Unmarshal([]byte(`{"scripts":{
	  "first":"echo first > active && exit 7",
	  "late":["echo late > marker","echo late >> \"$GROUP_TARGET\" && echo late >> \"$GROUP_WITNESS\" && exit 3","echo tail >> \"$GROUP_WITNESS\""],
	  "last":"test -e marker && echo last >> \"$GROUP_WITNESS\"",
	  "checks":{"group":["first","late","last"]}
	}}`), &cfg))
	cfg.BuildConcurrency = 1 // The handler writes before the next queued member.
	app := execRepo(t, &cfg)
	dir := filepath.Join(app.root, "packages", "core")
	witness := filepath.Join(t.TempDir(), "witness")
	t.Setenv("GROUP_WITNESS", witness)
	cfg.Env = map[string]string{"GROUP_TARGET": filepath.Join(dir, "handled")}
	in := LocationPath("packages/core")
	code, err := app.Exec(t.Context(), ExecOptions{
		Dir: app.root, In: &in, Script: "checks",
		OnFailure: `echo handled >> "$GROUP_TARGET"`,
	})
	require.NoError(t, err)
	require.Zero(t, code)
	for path, want := range map[string]string{
		filepath.Join(dir, "active"):  "first\n",
		filepath.Join(dir, "handled"): "handled\nlate\n",
		witness:                       "late\nlast\n",
	} {
		got, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, want, string(got), path)
	}
	require.FileExists(t, filepath.Join(dir, "marker"))
}

func TestScriptGroupExecPreservesExplicitExternalDirectory(t *testing.T) {
	var cfg config.File
	require.NoError(t, json.Unmarshal([]byte(`{"scripts":{
	  "first":"echo one >> order && exit 7","late":"echo two >> order",
	  "checks":{"group":["first","late"]}
	}}`), &cfg))
	cfg.BuildConcurrency = 2
	app := execRepo(t, &cfg)
	external := t.TempDir()
	in := LocationPath(external)
	code, err := app.Exec(t.Context(), ExecOptions{Dir: app.root, In: &in, Script: "checks"})
	require.NoError(t, err)
	require.Equal(t, 7, code)
	got, err := os.ReadFile(filepath.Join(external, "order"))
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"one", "two", ""}, strings.Split(string(got), "\n"))
	require.NoFileExists(t, filepath.Join(app.root, "order"))
}
