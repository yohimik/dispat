// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

//go:build unix

package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/ccme"
	"github.com/yohimik/kit/pkg/clock"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

// Each writer checks the previous contents before appending. The witness
// outside the repository records the final live bytes after settlement.
func TestScriptGroupOrderedWritersSeeThePreviousLockContents(t *testing.T) {
	for _, consumer := range []string{"exec", "beforeAll", "postAll", "syncLock", "closing", "login"} {
		t.Run(consumer, func(t *testing.T) {
			settings := `"flow":{"build":"build"},"autoVersion":{"syncLock":"checks"}`
			lock := "shared-lock"
			switch consumer {
			case "login":
				settings = `"flow":{"build":"build","login":"checks","publish":"publish"}`
				lock = "../shared-lock"
			case "syncLock", "closing":
				lock = "../../shared-lock"
			}
			const prefix = `{
				"concurrency":1,
				"scripts":{
					"build":"true","publish":"exit 99",
					"first":"printf A > \"$GROUP_LOCK\"",
					"second":"test \"$(cat \"$GROUP_LOCK\")\" = A && printf B >> \"$GROUP_LOCK\" && exit 7",
					"third":"test \"$(cat \"$GROUP_LOCK\")\" = AB && printf C >> \"$GROUP_LOCK\" && exit 3",
					"fourth":"test \"$(cat \"$GROUP_LOCK\")\" = ABC && cat \"$GROUP_LOCK\" >> \"$GROUP_OBSERVER\"",
					"checks":{"group":["first","second","third","fourth"]}
				},
				"run":{"beforeAll":"checks","postAll":"checks"},
				"spaces":{"libs":{"path":"pkgs",`
			root := t.TempDir()
			witness := filepath.Join(t.TempDir(), "witness")
			t.Setenv("GROUP_LOCK", lock)
			t.Setenv("GROUP_OBSERVER", witness)
			path := filepath.Join(root, "dispat.json")
			require.NoError(t, os.MkdirAll(filepath.Join(root, "pkgs", "core"), 0o755))
			require.NoError(t, os.WriteFile(path, []byte(prefix+settings+"}}}"), 0o600))
			cfg, err := config.Load(path, nil)
			require.NoError(t, err)
			pkgs, _, _, err := config.DiscoverPackages(cfg, root)
			require.NoError(t, err)
			require.Len(t, pkgs, 1)
			app := newTestApp(root, cfg, zerolog.Nop())
			pl := runPlan(root, []string{"core"}, nil)
			rel := pl.Releases["core"]
			rel.Pkg = pkgs[0]
			switch consumer {
			case "exec":
				code, runErr := app.Exec(t.Context(), ExecOptions{Dir: root, Script: "checks"})
				require.NoError(t, runErr)
				require.Equal(t, 7, code)
			case "beforeAll", "postAll":
				hooks := runHooks{cfg: cfg, root: root, runner: app.packageRunner(), log: app.log}
				if consumer == "beforeAll" {
					require.ErrorContains(t, hooks.runGating(t.Context(), consumer, cfg.Run.BeforeAll), "exit status 7")
				} else {
					hooks.run(t.Context(), consumer, cfg.Run.PostAll)
				}
			case "syncLock":
				require.ErrorContains(t, app.syncLock(t.Context(), pl, pl.Order), "exit status 7")
			case "closing":
				results := map[string]*release.Result{"core": {Status: release.StatusPublished, IsSyncLockRun: true}}
				require.ErrorContains(t, app.rerunSyncLocks(t.Context(), closingRecord{plan: pl, results: results}), "exit status 7")
			case "login":
				rel.Bump, rel.OwnBump, rel.NewWork = ccme.BumpPatch, ccme.BumpPatch, true
				rel.Next = rel.Current.Bumped(rel.Bump)
				executor := release.NewExecutor(clock.System{}, release.Executor{
					BuildConcurrency: 1, PublishConcurrency: 1, Runner: app.packageRunner(), Log: app.log,
				})
				result := executor.Run(t.Context(), pl)["core"]
				require.NotNil(t, result)
				require.ErrorContains(t, result.Err, "space login")
				require.ErrorContains(t, result.Err, "exit status 7")
			}
			live, err := os.ReadFile(filepath.Join(root, "shared-lock"))
			require.NoError(t, err)
			require.Equal(t, "ABC", string(live))
			observed, err := os.ReadFile(witness)
			require.NoError(t, err)
			require.Equal(t, "ABC", string(observed))
		})
	}
}
