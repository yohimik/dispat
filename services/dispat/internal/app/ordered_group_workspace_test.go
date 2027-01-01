// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

//go:build unix

package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRootGroupHooksUseLiveImportedRepositoryAndControl(t *testing.T) {
	app, dir := groupRunnerFixture(t)
	source := filepath.Dir(dir)
	cfg := app.workspace.Repositories[1].Config
	require.NoError(t, json.Unmarshal([]byte(`{"scripts":{
	  "first":"echo first > \"$DISPAT_INTERNAL_WORKSPACE_ROOT/shared\" && exit 7",
	  "late":"echo late >> \"$DISPAT_INTERNAL_WORKSPACE_ROOT/shared\" && echo late > \"$HOOK_OBSERVER\"",
	  "checks":{"group":["first","late"]}
	}}`), cfg))
	witness := filepath.Join(t.TempDir(), "witness")
	t.Setenv("HOOK_OBSERVER", witness)
	hooks := runHooks{cfg: cfg, root: source, runner: newWorkspacePins(app).runner(app.packageRunner()), log: app.log}
	err := hooks.runGating(t.Context(), "beforeAll", []string{"checks"})
	require.ErrorContains(t, err, "exit status 7")
	got, err := os.ReadFile(filepath.Join(app.root, "shared"))
	require.NoError(t, err)
	require.Equal(t, "first\nlate\n", string(got))
	require.NoFileExists(t, filepath.Join(source, "shared"))
	observed, err := os.ReadFile(witness)
	require.NoError(t, err)
	require.Equal(t, "late\n", string(observed))
}
