// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func TestRootGroupHooksWriteInTheLiveWorkspace(t *testing.T) {
	var cfg config.File
	require.NoError(t, json.Unmarshal([]byte(`{"scripts":{
	  "first":"echo first > \"$DISPAT_INTERNAL_WORKSPACE_ROOT/order\" && exit 7",
	  "late":"echo late >> \"$DISPAT_INTERNAL_WORKSPACE_ROOT/order\" && echo late >> \"$HOOK_OBSERVER\"",
	  "checks":{"group":["first","late"]}
	}}`), &cfg))
	app := execRepo(t, &cfg)
	app.workspace = &config.Workspace{ControlRoot: app.root, Repositories: []config.Repository{
		{Name: config.ControlRepository, Root: app.root, Entry: true, Config: &cfg, ConfigPath: filepath.Join(app.root, "dispat.json")},
	}}
	witness := filepath.Join(t.TempDir(), "witness")
	t.Setenv("HOOK_OBSERVER", witness)
	host := app.packageRunner()
	for _, pinned := range []bool{false, true} {
		hooks := runHooks{cfg: &cfg, root: app.root, runner: host, log: app.log}
		if pinned {
			hooks.runner = newWorkspacePins(app).runner(host)
		}
		err := hooks.runGating(t.Context(), "beforeAll", []string{"checks"})
		require.ErrorContains(t, err, "exit status 7")
		data, err := os.ReadFile(filepath.Join(app.root, "order"))
		require.NoError(t, err)
		require.Equal(t, "first\nlate\n", string(data), "pinned=%t", pinned)
	}
	data, err := os.ReadFile(witness)
	require.NoError(t, err)
	require.Equal(t, "late\nlate\n", string(data))
}

func TestScriptGroupSyncLockSeesTheRepositoryAboveThePackage(t *testing.T) {
	const document = `{
	  "scripts":{
	    "build":"echo build",
	    "lock":"test -f ../../dispat.json && echo first > ../../shared-lock && exit 7",
	    "late":"test -f ../../dispat.json && echo late >> ../../shared-lock && echo late > \"$LOCK_OBSERVER\"",
	    "locks":{"group":["lock","late"]}
	  },
	  "spaces":{"libs":{"path":"pkgs","flow":{"build":"build"},"autoVersion":{"syncLock":"locks"}}}
	}`
	for _, mode := range []string{"standalone", "closing"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			witness := filepath.Join(t.TempDir(), "witness")
			t.Setenv("LOCK_OBSERVER", witness)
			path := filepath.Join(root, "dispat.json")
			require.NoError(t, os.MkdirAll(filepath.Join(root, "pkgs", "first"), 0o755))
			require.NoError(t, os.WriteFile(path, []byte(document), 0o600))
			cfg, err := config.Load(path, nil)
			require.NoError(t, err)
			pkgs, _, _, err := config.DiscoverPackages(cfg, root)
			require.NoError(t, err)
			require.Len(t, pkgs, 1)
			app, pl, _ := discardedSyncLockFixture(t, "unused")
			app.root = root
			pl.Releases["first"].Pkg = pkgs[0]
			if mode == "standalone" {
				err = app.syncLock(t.Context(), pl, pl.Order)
			} else {
				results := map[string]*release.Result{"first": {Status: release.StatusPublished, IsSyncLockRun: true}}
				err = app.rerunSyncLocks(t.Context(), closingRecord{plan: pl, results: results})
			}
			require.ErrorContains(t, err, "exit status 7")
			data, err := os.ReadFile(filepath.Join(root, "shared-lock"))
			require.NoError(t, err)
			require.Equal(t, "first\nlate\n", string(data))
			data, err = os.ReadFile(witness)
			require.NoError(t, err)
			require.Equal(t, "late\n", string(data))
		})
	}
}
