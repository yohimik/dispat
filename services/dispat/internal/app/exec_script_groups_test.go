// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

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

func newScriptGroupExecApp(t *testing.T) *App {
	t.Helper()
	var cfg config.File
	require.NoError(t, json.Unmarshal([]byte(`{
		"scripts":{"checks":"root fallback","top":{"group":["unit","lint"]},"unit":"root unit","lint":"root lint"},
		"spaces":{"libs":{"path":"packages","flow":{},
			"scripts":{"Checks":{"group":["Unit","Lint"]},"lint":"space lint"},
			"packages":{"core":{"scripts":{"UNIT":["prepare","core unit"],"own":{"group":["lint","Unit"]}}}}
		}}
	}`), &cfg))
	return execRepo(t, &cfg)
}

func TestScriptGroupExecChoosesBindingAndResolvesMembersInSubject(t *testing.T) {
	app := newScriptGroupExecApp(t)
	for _, test := range []struct {
		name, script string
		subject      Location
		fallback     bool
		want         []string
	}{
		{"root", "top", LocationRoot(), false, []string{"root unit", "root lint"}},
		{"space", "Checks", LocationSpace("libs"), false, []string{"root unit", "space lint"}},
		{"space inherits root group", "top", LocationSpace("libs"), true, []string{"root unit", "space lint"}},
		{"package", "OWN", LocationPackage("core"), false, []string{"space lint", "prepare", "core unit"}},
		{"package inherits space group", "checks", LocationPackage("core"), true, []string{"prepare", "core unit", "space lint"}},
		{"package inherits root group", "top", LocationPackage("core"), true, []string{"prepare", "core unit", "space lint"}},
		{"sibling", "checks", LocationPackage("api"), true, []string{"root unit", "space lint"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			runner, code, err := runExec(t, app, ExecOptions{Subject: test.subject, Script: test.script, Fallback: test.fallback})
			require.NoError(t, err)
			require.Zero(t, code)
			require.Equal(t, test.want, runner.ran)
		})
	}
	runner, _, err := runExec(t, app, ExecOptions{Subject: LocationPackage("core"), Script: "checks"})
	require.ErrorContains(t, err, `no script "checks" in package "core"`)
	require.Empty(t, runner.ran)
}

func TestScriptGroupExecStopsFailedLeafButFinishesTheGroup(t *testing.T) {
	app := newScriptGroupExecApp(t)
	for _, onFailure := range []string{"", "notify"} {
		runner := &fakeRunner{outcomes: map[string]error{
			"prepare": exitErr(t, 7), "space lint": exitErr(t, 8), "notify": exitErr(t, 9),
		}}
		code, err := app.Exec(t.Context(), ExecOptions{
			Script: "checks", Subject: LocationPackage("core"), Fallback: true, Runner: runner, OnFailure: onFailure,
		})
		require.NoError(t, err)
		if onFailure == "" {
			require.Equal(t, 7, code)
			require.Equal(t, []string{"prepare", "space lint"}, runner.ran)
			continue
		}
		require.Equal(t, 9, code)
		require.Len(t, runner.ran, 3)
		require.Equal(t, "prepare", runner.ran[0])
		require.ElementsMatch(t, []string{"space lint", "notify"}, runner.ran[1:])
	}
}

func TestScriptGroupExecArgumentsReachEachMemberOnce(t *testing.T) {
	app := newScriptGroupExecApp(t)
	from := LocationPackage("core")
	runner, code, err := runExec(t, app, ExecOptions{
		Subject: LocationRoot(), ScriptFrom: &from, Fallback: true, Script: "checks", Args: []string{"--watch"},
	})
	require.NoError(t, err)
	require.Zero(t, code)
	require.Equal(t, []string{"prepare", "core unit --watch", "space lint --watch"}, runner.ran)
}

func TestScriptGroupExecDoesNotLookPastAnUnresolvedGroup(t *testing.T) {
	var cfg config.File
	require.NoError(t, json.Unmarshal([]byte(`{
		"scripts":{"checks":"root fallback","lint":"root lint"},
		"spaces":{"libs":{"path":"packages","flow":{},"scripts":{"Checks":{"group":["lint","missing"]}}}}
	}`), &cfg))
	app := execRepo(t, &cfg)
	runner, _, err := runExec(t, app, ExecOptions{Subject: LocationSpace("libs"), Script: "checks", Fallback: true})
	require.ErrorContains(t, err, `references unknown script "missing"`)
	require.Empty(t, runner.ran)
}

func TestScriptGroupExecReturnsFirstFailureWhenTheNextMemberPasses(t *testing.T) {
	app := newScriptGroupExecApp(t)
	// Settlement fixes the first failure. The later success still has to run.
	runner := &fakeRunner{outcomes: map[string]error{"prepare": exitErr(t, 7)}}
	code, err := app.Exec(t.Context(), ExecOptions{
		Script: "checks", Subject: LocationPackage("core"), Fallback: true, Runner: runner,
	})
	require.NoError(t, err)
	require.Equal(t, 7, code)
	require.Equal(t, []string{"prepare", "space lint"}, runner.ran)
}

func TestScriptGroupSyncLockStopsOnlyTheFailedMemberThenGates(t *testing.T) {
	const document = `{
		"scripts":{"start":"echo begin >> order","finish":"echo unreachable >> order",
			"first":["echo one >> order && exit 7","echo unreachable >> order"],
			"second":"echo two >> order && echo ran >> \"$GROUP_WITNESS\" && exit 3","locks":{"group":["first","second"]}},
		"spaces":{"libs":{"path":"pkgs","flow":{"build":"start"},
			"autoVersion":{"syncLock":["start","locks","finish"]}}}
	}`
	for _, mode := range []string{"standalone", "closing"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			witness := filepath.Join(t.TempDir(), "witness")
			t.Setenv("GROUP_WITNESS", witness)
			path := filepath.Join(root, "dispat.json")
			require.NoError(t, os.MkdirAll(filepath.Join(root, "pkgs", "first"), 0o755))
			require.NoError(t, os.WriteFile(path, []byte(document), 0o644))
			cfg, err := config.Load(path, nil)
			require.NoError(t, err)
			pkgs, _, _, err := config.DiscoverPackages(cfg, root)
			require.NoError(t, err)
			require.Len(t, pkgs, 1)
			app, pl, _ := discardedSyncLockFixture(t, "unused")
			pl.Releases["first"].Pkg = pkgs[0]
			if mode == "standalone" {
				err = app.syncLock(t.Context(), pl, pl.Order)
			} else {
				results := map[string]*release.Result{
					"first":  {Status: release.StatusPublished, IsSyncLockRun: true},
					"second": {Status: release.StatusPublished, IsSyncLockRun: true},
				}
				err = app.rerunSyncLocks(t.Context(), closingRecord{plan: pl, results: results})
			}
			require.ErrorContains(t, err, "exit status 7")
			require.NotContains(t, err.Error(), "exit status 3")
			order, readErr := os.ReadFile(filepath.Join(pkgs[0].Dir, "order"))
			require.NoError(t, readErr)
			require.Equal(t, "begin\none\ntwo\n", string(order))
			observed, readErr := os.ReadFile(witness)
			require.NoError(t, readErr)
			require.Equal(t, "ran\n", string(observed))
			require.NoFileExists(t, filepath.Join(pl.Releases["second"].Pkg.Dir, "second-ran"))
		})
	}
}
