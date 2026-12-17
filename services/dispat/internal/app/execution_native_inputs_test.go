// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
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
	pathspecs := inputs.formatRelevantPathspecs(root, rel)
	require.Contains(t, pathspecs, "packages/app")
	require.Contains(t, pathspecs, "shared.lock")
	require.NotContains(t, pathspecs, "unrelated.txt")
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
