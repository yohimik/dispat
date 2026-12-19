// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func TestCompiledRelevantPathsIncludeSharedLockfile(t *testing.T) {
	root := t.TempDir()
	rel := &plan.Release{Pkg: &model.Package{Name: "app", Dir: filepath.Join(root, "packages", "app")}}
	pl := &plan.Plan{Releases: map[string]*plan.Release{"app": rel}}
	a := &App{cfg: &config.File{Commit: &config.CommitConfig{Include: []string{"shared.lock"}}}}
	inputs := a.newRelevantInputs(pl, nil, &execution.Coordinator{GraphRootOID: "signed-root"})
	pathspecs := inputs.resolveRelevantPaths(root, rel).formatPathspecs(compiledRelevantRecordsLeftOut)
	require.Contains(t, pathspecs, "packages/app")
	require.Contains(t, pathspecs, "shared.lock")
	require.NotContains(t, pathspecs, "unrelated.txt")
}

// TestRelevantChangesLeaveOtherPackagesFoldersOut: a changed path is a
// relevant input where the package with the deepest folder holding it is
// relevant, where no package holds it, and where an include names it, or a
// folder of it, inside the holder's folder; a path that an include holding
// package folders, or a relevant folder holding another package's, reaches
// in an irrelevant package's folder is that package's own (§28.6).
func TestRelevantChangesLeaveOtherPackagesFoldersOut(t *testing.T) {
	folders := []string{"packages/a", "packages/b", "packages/b/nested", "packages/c", "packages/c/inner"}
	holders := holdersOf(folders, "packages/b", "packages/c/inner")
	rooted := holdersOf(append([]string{"."}, folders...), "packages/b", "packages/c/inner")
	for _, tc := range []struct {
		name       string
		holders    []relevantHolder
		includes   []string
		path       string
		isCompared bool
	}{
		{name: "the checked package's own file", holders: holders, path: "packages/b/own.txt", isCompared: true},
		{name: "another package's record under an include of their folder", holders: holders,
			includes: []string{"packages"}, path: "packages/a/CHANGELOG.md"},
		{name: "another package's manifest under the root as an include", holders: holders,
			includes: []string{"."}, path: "packages/c/package.json"},
		{name: "a shared file under an include of the package folders", holders: holders,
			includes: []string{"packages"}, path: "packages/tsconfig.base.json", isCompared: true},
		{name: "a shared file at the root", holders: holders, includes: []string{"."}, path: "pnpm-lock.yaml",
			isCompared: true},
		{name: "an irrelevant package inside a relevant one", holders: holders, path: "packages/b/nested/x.txt"},
		{name: "a relevant package inside an irrelevant one", holders: holders, includes: []string{"packages"},
			path: "packages/c/inner/y.txt", isCompared: true},
		{name: "an include naming a file inside an irrelevant package", holders: holders,
			includes: []string{"packages/a/generated.json"}, path: "packages/a/generated.json", isCompared: true},
		{name: "an include naming an irrelevant package's folder", holders: holders,
			includes: []string{"packages/a/"}, path: "packages/a/package.json"},
		{name: "a lockfile an include names in an irrelevant root package", holders: rooted,
			includes: []string{"pnpm-lock.yaml"}, path: "pnpm-lock.yaml", isCompared: true},
		{name: "an irrelevant root package's record under the root as an include", holders: rooted,
			includes: []string{"./"}, path: "CHANGELOG.md"},
		{name: "an irrelevant root package's file under a pattern include", holders: rooted,
			includes: []string{"*.lock"}, path: "yarn.lock"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			paths := relevantPaths{holders: tc.holders, includes: tc.includes}

			assert.Equal(t, tc.isCompared, paths.isComparedChange(tc.path))
		})
	}
}

// holdersOf is the holders of folders, one package each, relevant where
// relevant names the folder.
func holdersOf(folders []string, relevant ...string) []relevantHolder {
	named := make(map[string]string, len(folders))
	for _, folder := range folders {
		named[folder] = folder
	}
	held := execution.ResolveHeldFolders(named)
	holders := make([]relevantHolder, 0, len(folders))
	for _, folder := range folders {
		holders = append(holders, relevantHolder{held: held[folder], isRelevant: slices.Contains(relevant, folder)})
	}
	return holders
}

// TestRelevantPathsHoldEveryPackageOfTheRepository: the holders of a check
// are the folders of every package of the checked package's repository,
// marked relevant where the package is, and none of another repository.
func TestRelevantPathsHoldEveryPackageOfTheRepository(t *testing.T) {
	root := t.TempDir()
	releaseAt := func(name, repository string) *plan.Release {
		return &plan.Release{Pkg: &model.Package{Name: name, Repository: repository,
			Dir: filepath.Join(root, "packages", name)}}
	}
	pl := &plan.Plan{Releases: map[string]*plan.Release{"app": releaseAt("app", "owner"),
		"docs": releaseAt("docs", "owner"), "other": releaseAt("other", "elsewhere")}}
	inputs := (&App{cfg: &config.File{}}).newRelevantInputs(pl, nil, nil)

	paths := inputs.resolveRelevantPaths(root, pl.Releases["app"])

	assert.ElementsMatch(t, []relevantHolder{{held: execution.HeldFolder{Folder: "packages/app"}, isRelevant: true},
		{held: execution.HeldFolder{Folder: "packages/docs"}}}, paths.holders)
	assert.Equal(t, []string{"packages/app"}, paths.folders)
}

func TestCompiledOutputExceptionKeepsOverlappingSharedIncludesRelevant(t *testing.T) {
	a := &App{cfg: &config.File{Commit: &config.CommitConfig{
		Include: []string{"packages/docs/dist/shared.lock"}}}}
	inputs := &relevantInputs{app: a}
	require.True(t, inputs.sharedIncludeOverlapsOutputRoot("packages/docs/dist"))
	require.False(t, inputs.sharedIncludeOverlapsOutputRoot("packages/ui/dist"))
	a.cfg.Commit.Include = []string{"shared.lock"}
	require.False(t, inputs.sharedIncludeOverlapsOutputRoot("packages/docs/dist"))
	a.cfg.Commit.Include = []string{"."}
	require.True(t, inputs.sharedIncludeOverlapsOutputRoot("packages/docs/dist"),
		"a repository-wide include must keep generated paths under the native source fence")
	a.cfg.Commit.Include = []string{"./"}
	require.True(t, inputs.sharedIncludeOverlapsOutputRoot("packages/docs/dist"))
}

// TestNativeFrameChecksLeavePublishedPackagesOut: the check after a native
// frame compares the accepted builds of the writer's repository in plan
// order, except those of packages whose publication command started or that
// are published, whose builds feed no effect the check could still withhold;
// a package of another repository is never compared.
func TestNativeFrameChecksLeavePublishedPackagesOut(t *testing.T) {
	releaseIn := func(name, repository string) *plan.Release {
		return &plan.Release{Pkg: &model.Package{Name: name, Repository: repository}}
	}
	pl := &plan.Plan{Order: []string{"b", "p", "z", "other"}, Releases: map[string]*plan.Release{
		"b": releaseIn("b", "owner"), "p": releaseIn("p", "owner"), "z": releaseIn("z", "owner"),
		"other": releaseIn("other", "elsewhere")}}
	inputs := (&App{log: zerolog.Nop()}).newRelevantInputs(pl, nil, &execution.Coordinator{GraphRootOID: "signed-root"})
	names := func(checked []*plan.Release) []string {
		var listed []string
		for _, rel := range checked {
			listed = append(listed, rel.Pkg.Name)
		}
		return listed
	}

	published := inputs.resolveNativeFrameChecks(release.NativeFrameCheck{Stage: "version", Writer: "z",
		IsPublicationStarted: func(name string) bool { return name == "b" }})
	unknown := inputs.resolveNativeFrameChecks(release.NativeFrameCheck{Stage: "version", Writer: "z"})

	require.Equal(t, []string{"p", "z"}, names(published))
	require.Equal(t, []string{"b", "p", "z"}, names(unknown), "without an answer every package is compared")
	require.Empty(t, inputs.resolveNativeFrameChecks(release.NativeFrameCheck{Writer: "absent"}))
}

// TestNativeFrameChecksLeaveSettledPackagesOut: the check after a native
// frame leaves out the accepted build of a package whose outcome settled, a
// failed or skipped one included, which has no publication or record left to
// withhold, and still compares every package whose outcome is to come.
func TestNativeFrameChecksLeaveSettledPackagesOut(t *testing.T) {
	releaseIn := func(name string) *plan.Release {
		return &plan.Release{Pkg: &model.Package{Name: name, Repository: "owner"}}
	}
	pl := &plan.Plan{Order: []string{"b", "p", "s", "z"}, Releases: map[string]*plan.Release{
		"b": releaseIn("b"), "p": releaseIn("p"), "s": releaseIn("s"), "z": releaseIn("z")}}
	inputs := (&App{log: zerolog.Nop()}).newRelevantInputs(pl, nil, &execution.Coordinator{GraphRootOID: "signed-root"})
	var compared []string

	for _, rel := range inputs.resolveNativeFrameChecks(release.NativeFrameCheck{Stage: "version", Writer: "z",
		IsPublicationStarted: func(string) bool { return false },
		IsSettled:            func(name string) bool { return name == "b" || name == "s" }}) {
		compared = append(compared, rel.Pkg.Name)
	}

	require.Equal(t, []string{"p", "z"}, compared)
}
