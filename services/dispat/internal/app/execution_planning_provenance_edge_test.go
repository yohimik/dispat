// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/filter"
	"github.com/yohimik/dispat/services/dispat/internal/model"
)

const (
	planningProvenanceDocument  = `{"spaces":{"libs":{"path":["packages"]}},"scripts":{"test":"echo checked"}}`
	planningProvenanceReference = "policy.json"
	planningProvenanceEntry     = "packages/core"
)

func TestPinnedPlanningRefusesEquivalentPolicyOutsideTheCapturedRoster(t *testing.T) {
	f := newPeerSweepFixture(t)
	ctx := t.Context()
	liveConfig := filepath.Join(f.root, planningValidationConfigFile)
	ambient := filepath.Join(t.TempDir(), planningProvenanceReference)
	writePlanningClosureFile(t, ambient, planningProvenanceDocument)
	writePlanningClosureRef(t, liveConfig, ambient)
	loaded, err := config.Load(liveConfig, nil)
	require.NoError(t, err)
	first := newTestApp(f.root, loaded, zerolog.Nop())
	parent := t.TempDir()
	private, err := materializePlanningInputs(ctx, planningMaterializationOptions{
		repositories: f.inputs.Repositories, sourceDirs: map[string]string{"": f.root},
		parentDir: parent, log: zerolog.Nop(),
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, private.close()) })
	capturedReference := filepath.Join(private.root, planningProvenanceReference)
	writePlanningClosureFile(t, capturedReference, planningProvenanceDocument)
	writePlanningClosureRef(t, filepath.Join(private.root, planningValidationConfigFile), planningProvenanceReference)

	planned, err := first.planFromMaterialization(ctx, private, nil)
	require.ErrorContains(t, err, "lies outside captured repositories")
	require.ErrorContains(t, err, ambient)
	require.Nil(t, planned)
	require.Empty(t, first.plannedHeads)

	first.SetPlanningConfigInvocation(PlanningConfigInvocation{ImportedConfigs: []string{ambient}})
	doc, err := first.pinnedReleaseInvocation()
	require.ErrorContains(t, err, "lies outside captured repositories")
	require.Nil(t, doc)

	writePlanningClosureFile(t, filepath.Join(f.root, planningProvenanceReference), planningProvenanceDocument)
	writePlanningClosureRef(t, liveConfig, planningProvenanceReference)
	local, err := config.Load(liveConfig, nil)
	require.NoError(t, err)
	first = newTestApp(f.root, local, zerolog.Nop())
	planned, err = first.planFromMaterialization(ctx, private, nil)
	require.NoError(t, err)
	require.Equal(t, filepath.Join(f.root, planningProvenanceEntry), planned.Releases["core"].Pkg.Dir)
	require.Equal(t, f.inputs.Repositories[0].PlannedHead, first.plannedHeads[""])
}

func TestPinnedPlanningRefusesLostControlProvenance(t *testing.T) {
	f := newPeerSweepFixture(t)
	ctx := t.Context()
	liveConfig := filepath.Join(f.root, planningValidationConfigFile)
	loaded, err := config.Load(liveConfig, nil)
	require.NoError(t, err)
	a := newTestApp(f.root, loaded, zerolog.Nop())
	private, err := materializePlanningInputs(ctx, planningMaterializationOptions{
		repositories: f.inputs.Repositories, sourceDirs: map[string]string{"": f.root}, parentDir: t.TempDir(),
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, private.close()) })
	original := loaded.SourceFiles
	loaded.SourceFiles = nil
	files, err := a.pinnedConfigFiles()
	require.EqualError(t, err, pinnedPlanningControlConfigProvenanceAbsentErrorText)
	require.Nil(t, files)
	planned, err := a.planFromMaterialization(ctx, private, nil)
	require.EqualError(t, err, pinnedPlanningEffectiveConfigProvenanceAbsentErrorText)
	require.Nil(t, planned)

	loaded.SourceFiles = []string{""}
	planned, err = a.planFromMaterialization(ctx, private, nil)
	require.EqualError(t, err, pinnedPlanningConfigPathEmptyErrorText)
	require.Nil(t, planned)
	loaded.SourceFiles = original

	moved := liveConfig + ".backup"
	require.NoError(t, os.Rename(liveConfig, moved))
	files, err = a.pinnedConfigFiles()
	require.ErrorIs(t, err, fs.ErrNotExist)
	require.Nil(t, files)
	require.NoError(t, os.Rename(moved, liveConfig))

	files, err = a.pinnedConfigFiles()
	require.NoError(t, err)
	require.Equal(t, []execution.PinnedConfigFile{{Path: planningValidationConfigFile}}, files)
	planned, err = a.planFromMaterialization(ctx, private, nil)
	require.NoError(t, err)
	require.Equal(t, f.inputs.Repositories[0].PlannedHead, a.plannedHeads[""])
}

func TestPinnedPlanningStopsWhenRelativeWorkingDirectoryVanishes(t *testing.T) {
	fixture := newPeerSweepFixture(t)
	live := fixture.root
	head := fixture.inputs.Repositories[0].PlannedHead
	recordGit(t, live, "tag", planningGitRecoveryTag, head)
	cwd := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(cwd, "current"), 0o700))
	current := filepath.Join(cwd, "current")
	a := newTestApp(".", &config.File{SourceFiles: []string{planningValidationConfigFile}}, zerolog.Nop())
	a.pinnedNativeRefs = []execution.PinnedNativeRef{{Name: planningGitRecoveryTag, Object: head}}
	t.Chdir(current)
	require.NoError(t, os.Remove(current))

	selection, policy, err := a.pinnedReleaseDocuments(ReleaseOptions{Filter: filter.Filter{Dir: planningProvenanceEntry}})
	require.ErrorIs(t, err, fs.ErrNotExist)
	require.ErrorContains(t, err, "selection directory")
	require.Nil(t, selection)
	require.Nil(t, policy)
	selection, policy, err = a.pinnedReleaseDocuments(ReleaseOptions{Filter: filter.Filter{Dir: live}})
	require.ErrorIs(t, err, fs.ErrNotExist)
	require.ErrorContains(t, err, "pinned workspace root")
	require.Nil(t, selection)
	require.Nil(t, policy)
	files, err := a.pinnedConfigFiles()
	require.ErrorIs(t, err, fs.ErrNotExist)
	require.Nil(t, files)

	tags, err := a.pinnedTagSources()
	require.ErrorIs(t, err, fs.ErrNotExist)
	require.ErrorContains(t, err, planningGitRecoveryTag)
	require.Nil(t, tags)
	private, err := materializePlanningInputs(t.Context(), planningMaterializationOptions{
		repositories: fixture.inputs.Repositories, sourceDirs: map[string]string{"": "."}, parentDir: cwd,
	})
	require.ErrorIs(t, err, fs.ErrNotExist)
	require.ErrorContains(t, err, "resolving pinned planning source")
	require.Nil(t, private)
	requirePlanningValidationEmptyCheckout(t, cwd)

	_, err = a.pinnedConfigPath(&planningMaterialization{}, planningValidationConfigFile)
	require.ErrorIs(t, err, fs.ErrNotExist)
	_, err = rebasePlanningPath(planningProvenanceEntry, live, cwd)
	require.ErrorIs(t, err, fs.ErrNotExist)
	_, err = rebasePlanningPath(live, ".", cwd)
	require.ErrorIs(t, err, fs.ErrNotExist)
}

func TestPlanningPackageRehomeRequiresBothPackageAndSpaceProvenance(t *testing.T) {
	f := newPeerSweepFixture(t)
	options := planningValidationPeerOptions(f, t.TempDir())
	private, err := openPeerPlanningEnvironment(t.Context(), options)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, private.inputs.close()) })
	computed, err := private.app.computePlan(t.Context())
	require.NoError(t, err)
	pkg := computed.Releases[planningPeerEdgeCore].Pkg
	require.NotNil(t, pkg.Space)
	privateRoots := private.inputs.repositories
	realRoots := map[string]string{"": f.root}

	for _, tc := range []struct {
		name, diagnostic string
		alter            func(*model.Package, map[string]string)
	}{
		{name: "private owner missing", diagnostic: "has no pinned repository",
			alter: func(_ *model.Package, roots map[string]string) { delete(roots, "") }},
		{name: "package path disappeared", diagnostic: "package \"core\"",
			alter: func(candidate *model.Package, _ map[string]string) {
				candidate.Dir = filepath.Join(candidate.Dir, "removed")
			}},
		{name: "space path disappeared", diagnostic: "package \"core\" space",
			alter: func(candidate *model.Package, _ map[string]string) {
				candidate.Space.Dir = filepath.Join(candidate.Space.Dir, "removed")
			}},
		{name: "space owner missing", diagnostic: pinnedPlanningPathRepositoryRootAbsentErrorText,
			alter: func(candidate *model.Package, _ map[string]string) { candidate.Space.Repository = "unmapped" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate, space := *pkg, *pkg.Space
			candidate.Space = &space
			roots := maps.Clone(privateRoots)
			tc.alter(&candidate, roots)
			require.ErrorContains(t, rehomePlanningPackages([]*model.Package{&candidate}, roots, realRoots), tc.diagnostic)
		})
	}
	candidate, space := *pkg, *pkg.Space
	candidate.Space = &space
	require.NoError(t, rehomePlanningPackages([]*model.Package{nil, &candidate}, privateRoots, realRoots))
	require.Equal(t, filepath.Join(f.root, planningProvenanceEntry), candidate.Dir)
	require.Equal(t, filepath.Join(f.root, "packages"), candidate.Space.Dir)
	require.Equal(t, filepath.Join(private.inputs.root, planningProvenanceEntry), pkg.Dir)
}
