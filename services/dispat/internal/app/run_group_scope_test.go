// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/model"
)

func sparseRunApp(t *testing.T) *App {
	t.Helper()
	a := newTagFixture(t, "{name}/v{version}", nil, []string{"a", "b", "c"}).app
	a.cfg.ScriptGroups = map[string]public.ScriptGroupConfig{"checks": {Members: []string{"left", "right"}}}
	space := a.cfg.Spaces["libs"]
	space.Packages = map[string]config.PackageConfig{
		"a": {Scripts: map[string]config.Script{"LEFT": {"echo left > marker"}}},
		"b": {Scripts: map[string]config.Script{"right": {"echo right > marker"}}},
	}
	a.cfg.Spaces["libs"] = space
	a.forgetDiscovery()
	return a
}

func TestRunScriptGroupUsesSelectedMembers(t *testing.T) {
	a := sparseRunApp(t)
	opts := RunOptions{Window: WindowOptions{Since: SinceAll}}
	opts.Window.Filter.Packages = []string{"a"}
	err := a.RunScript(t.Context(), "Checks", opts)
	require.ErrorContains(t, err, `no script "right" is defined at the top level, in a space or in a package`)
	require.NoFileExists(t, filepath.Join(a.root, "packages", "a", "marker"))
	opts.Window.Filter.Packages = nil
	require.NoError(t, a.RunScript(t.Context(), "Checks", opts))
	for pkg, want := range map[string]string{"a": "left\n", "b": "right\n"} {
		got, err := os.ReadFile(filepath.Join(a.root, "packages", pkg, "marker"))
		require.NoError(t, err)
		require.Equal(t, want, string(got))
	}
	require.NoFileExists(t, filepath.Join(a.root, "packages", "c", "marker"))
}

func TestExecScriptGroupReportsMissingMemberInLookupScope(t *testing.T) {
	a := sparseRunApp(t)
	runner, _, err := runExec(t, a, ExecOptions{Subject: LocationPackage("a"), Script: "checks", Fallback: true})
	require.ErrorContains(t, err, `no script "right" in package "a", nor in its space or the top level`)
	require.Empty(t, runner.ran)
}

func TestScriptGroupReservationsUseSparseMembers(t *testing.T) {
	root := t.TempDir()
	pl := runPlan(root, []string{"a", "b", "c"}, nil)
	for pkg, name := range map[string]string{"a": "left", "b": "right", "c": "unrelated"} {
		pl.Releases[pkg].Pkg.Space = &model.Space{
			ScriptGroups: map[string]public.ScriptGroupConfig{"checks": {Members: []string{"left", "right"}}},
			Scripts:      map[string]config.Script{name: {"run " + name}},
		}
	}
	w := &scriptWork{app: runApp(root), pl: pl, covered: pl.Releases, name: "checks"}
	w.app.cfg.RunArtifacts = map[string][]string{"left": {"out/a"}, "right": {"out/b"}}
	w.runtime = public.RuntimeOS
	for _, rel := range pl.Releases {
		rel.Pkg.BuildWeight = 1
	}
	require.NoError(t, (runtimePins{}).sweep(t.Context(), w, pl.Order))
	tasks := w.sweepReservations(pl.Order)
	var ids []string
	for _, task := range tasks {
		ids = append(ids, task.Task)
	}
	require.Equal(t, []string{execution.SweepMemberID("a", 0), sweepTaskID("a"),
		execution.SweepMemberID("b", 0), sweepTaskID("b")}, ids)
	specs, _, err := sweepChoreographySpecs(sweepChoreographySpecOptions{
		Script: w.name, Plan: pl, Covered: pl.Order, Tasks: tasks, BuildCapacity: 2,
		Roster: []execution.ChoreographyRuntimeNode{{Name: "first", First: true, Capacity: 2}},
	})
	require.NoError(t, err)
	require.Len(t, specs, 5)
	require.True(t, specs[4].Virtual)
	require.Nil(t, pl.Releases["c"].Pkg.Space.Runtimes)
	for index, pkg := range []string{"a", "b"} {
		name := []string{"left", "right"}[index]
		leaf, decision := specs[index*2], specs[index*2+1]
		require.False(t, leaf.ExecutorOwned)
		require.True(t, decision.ExecutorOwned)
		rel, member := resolveSweepMember(pl, w.name, leaf)
		require.Same(t, pl.Releases[pkg], rel)
		require.Equal(t, model.ScriptMember{Name: name, Commands: []string{"run " + name}}, member)
		require.Equal(t, []string{"out/" + pkg}, w.sweepRoots(member.Name))
		require.NotNil(t, rel.Pkg.Space.Runtimes)
		require.Equal(t, map[string]public.Runtime{name: {Type: public.RuntimeOS}}, rel.Pkg.Space.Runtimes.Scripts)
		_, empty := resolveSweepMember(pl, w.name, decision)
		require.Empty(t, empty.Commands)
	}
}

func TestRunScriptGroupChecksChangedWindowBeforeDispatch(t *testing.T) {
	a := sparseRunApp(t)
	fixtureGit(t, a.root, "commit", "-q", "--allow-empty", "-m", "fix(a): change provider")
	opts := RunOptions{Window: WindowOptions{Since: "HEAD~1"}}
	changed, err := a.ChangedSelection(t.Context(), opts.Window)
	require.NoError(t, err)
	require.Equal(t, []string{"a"}, changed)
	require.NoError(t, a.RunScript(t.Context(), "right", opts), "ordinary script outside the window")
	require.ErrorContains(t, a.RunScript(t.Context(), "checks", opts), `no script "right" is defined`)
	opts.Window.Since = "HEAD"
	require.NoError(t, a.RunScript(t.Context(), "checks", opts), "empty window")
	for _, name := range []string{"a", "b", "c"} {
		require.NoFileExists(t, filepath.Join(a.root, "packages", name, "marker"))
	}
}

func TestRunScriptGroupChecksPackageSpecificLists(t *testing.T) {
	a := sparseRunApp(t)
	packages := a.cfg.Spaces["libs"].Packages
	b := packages["b"]
	b.ScriptGroups = map[string]public.ScriptGroupConfig{"CHECKS": {Members: []string{"RIGHT", "left", "extra"}}}
	packages["b"] = b
	a.forgetDiscovery()
	opts := RunOptions{Window: WindowOptions{Since: SinceAll}}
	require.ErrorContains(t, a.RunScript(t.Context(), "checks", opts), `no script "extra" is defined`)
	require.NoFileExists(t, filepath.Join(a.root, "packages", "a", "marker"))
	require.NoFileExists(t, filepath.Join(a.root, "packages", "b", "marker"))
}
