// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// What the orchestrator believes about a reply, and where it tells a node to
// run a package's commands.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

// TestPackageDirIsResolvedAgainstItsOwnRepository: what travels is where the
// commands run inside the checkout, which is the package folder relative to
// the repository that owns it and never an orchestrator's path.
func TestPackageDirIsResolvedAgainstItsOwnRepository(t *testing.T) {
	sources := []Source{
		{Name: "sdk", Path: "sdk", Dir: filepath.FromSlash("/work/app/sdk")},
		{Name: "app", Path: ".", Dir: filepath.FromSlash("/work/app")},
	}
	request := release.StageRequest{
		Release: &plan.Release{Pkg: &model.Package{Name: "core", Repository: "sdk"}},
		Dir:     filepath.FromSlash("/work/app/sdk/packages/core"),
	}

	dir, err := resolvePackageDir(sources, request)

	require.NoError(t, err)
	assert.Equal(t, "packages/core", dir)
}

// TestPackageDirWithoutItsRepositoryIsRefused: a closure that does not name
// the repository the package lives in is a dispatch nothing could execute, so
// it is refused here rather than as a folder that does not exist on a node.
func TestPackageDirWithoutItsRepositoryIsRefused(t *testing.T) {
	request := release.StageRequest{
		Release: &plan.Release{Pkg: &model.Package{Name: "core", Repository: "sdk"}},
		Dir:     filepath.FromSlash("/work/app/sdk/packages/core"),
	}

	_, err := resolvePackageDir([]Source{{Name: "app", Path: "."}}, request)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "sdk")
}

// TestSingleHistoryPackageDir: a repository that is not composed has one
// unnamed source, and the package folder is relative to it.
func TestSingleHistoryPackageDir(t *testing.T) {
	request := release.StageRequest{
		Release: &plan.Release{Pkg: &model.Package{Name: "core"}},
		Dir:     filepath.FromSlash("/work/app/packages/core"),
	}

	dir, err := resolvePackageDir([]Source{{Path: ".", Dir: filepath.FromSlash("/work/app")}}, request)

	require.NoError(t, err)
	assert.Equal(t, "packages/core", dir)
}

func TestPackageDirResolvesRelativeSweepFolderAgainstAbsoluteSource(t *testing.T) {
	root := t.TempDir()
	current, err := os.Getwd()
	require.NoError(t, err)
	relativeRoot, err := filepath.Rel(current, root)
	require.NoError(t, err)
	request := release.StageRequest{Release: &plan.Release{Pkg: &model.Package{Name: "alpha"}},
		Dir: filepath.Join(relativeRoot, "packages", "alpha")}
	dir, err := resolvePackageDir([]Source{{Path: ".", Dir: root}}, request)
	require.NoError(t, err)
	require.Equal(t, "packages/alpha", dir)
	request.Dir = filepath.Join(relativeRoot, "..", "outside")
	_, err = resolvePackageDir([]Source{{Path: ".", Dir: root}}, request)
	require.ErrorContains(t, err, packageDirEscapesSourceError)
}

// TestOutputsOfAPlacedAgainTaskAreAdmittedUnderItsOwnAttempt: a task whose
// first assignment queued unclaimed is placed again as its second attempt, and
// the node binds the outputs it captures to that attempt. The orchestrator
// used to hold every admitted set to attempt 1, so the build that finally ran
// was refused for carrying its own attempt, and its package failed although
// nothing about it was wrong.
func TestOutputsOfAPlacedAgainTaskAreAdmittedUnderItsOwnAttempt(t *testing.T) {
	fixture := newOutputFixture(t, "packages/core")
	fixture.write(t, "dist/app.js", "built\n", 0o644)
	manifest, err := CaptureOutputs(t.Context(), CaptureRequest{
		Git: fixture.git, Dir: fixture.pkgDir, PackagePath: fixture.pkgPath, Roots: []string{"dist"},
		Limits: testLimits,
		Manifest: OutputManifest{Run: "run-1", PlanDigest: "digest", Task: "core:build", Attempt: 2,
			Generation: "generation", Node: "build-a", Package: "core",
			Platform: Platform{OS: "linux", Arch: "amd64", Dispat: "test"}},
	})
	require.NoError(t, err)
	coordinator := &Coordinator{Run: "run-1", PlanDigest: "digest", Generation: "generation",
		Limits: testLimits, outputs: newOutputRegistry(), dispatch: Dispatch{
			Sources:        func(string) []Source { return []Source{{Name: "app", Path: ".", Dir: fixture.dir}} },
			OpenRepository: func(string) *gitx.LocalGitx { return fixture.git },
		}}
	request := release.StageRequest{Dir: t.TempDir(), Release: &plan.Release{
		Pkg: &model.Package{Name: "core", Repository: "app", Dir: fixture.pkgDir,
			Space: &model.Space{BuildOutputs: []string{"dist"}}},
	}}

	err = coordinator.admitOutputs(t.Context(), "core:build", producedOutputs{
		node: "build-a", store: fixture.git, manifest: manifest, attempt: 2,
	}, request)

	require.NoError(t, err, "the set of attempt 2 is admitted as attempt 2's")
	require.NotNil(t, coordinator.outputs.find("core"))
	err = coordinator.admitOutputs(t.Context(), "core:build", producedOutputs{
		node: "build-a", store: fixture.git, manifest: manifest, attempt: 1,
	}, request)
	assert.Equal(t, ReasonOutputIdentity, OutputFaultReason(err),
		"and a set bound to another attempt than the one that answered is still refused")
}
