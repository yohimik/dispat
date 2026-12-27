//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/filter"
	"github.com/yohimik/kit/pkg/clock"
)

func TestPeerSweepReopensOnlyExactPinnedConfigAndDirectory(t *testing.T) {
	ctx := t.Context()
	f := newPeerSweepFixture(t)
	parent := t.TempDir()
	base := peerReleasePlanningOptions{Clock: clock.System{}, Inputs: f.inputs, Binding: f.binding,
		SemanticGraphDigest: f.graphDigest, SourceDirs: map[string]string{"": f.root},
		MaxPackBytes: 1 << 20, CheckoutDir: parent, Log: zerolog.Nop()}
	originalHead := recordGit(t, f.root, "rev-parse", "HEAD")
	for _, tc := range []struct {
		name, reason string
		alter        func(*testing.T, *peerReleasePlanningOptions)
	}{
		{"signed captured control file disappeared", "absent-config.json", func(_ *testing.T, o *peerReleasePlanningOptions) {
			o.Inputs.ConfigFiles = []execution.PinnedConfigFile{{Path: "absent-config.json"}}
		}},
		{"signed directory cannot resolve", "missing-selection", func(t *testing.T, o *peerReleasePlanningOptions) {
			var selection pinnedPlanningSelection
			require.NoError(t, json.Unmarshal(o.Inputs.Selection, &selection))
			selection.Dir = "packages/missing-selection"
			var err error
			o.Inputs.Selection, err = json.Marshal(selection)
			require.NoError(t, err)
		}},
		{"signed runtime has no configured Docker image", missingRuntimeImageError, func(t *testing.T, o *peerReleasePlanningOptions) {
			var selection pinnedPlanningSelection
			require.NoError(t, json.Unmarshal(o.Inputs.Selection, &selection))
			selection.Runtime = "docker"
			var err error
			o.Inputs.Selection, err = json.Marshal(selection)
			require.NoError(t, err)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			broken := base
			tc.alter(t, &broken)
			peer, digest, err := derivePeerSweep(ctx, broken)
			require.ErrorContains(t, err, tc.reason)
			require.Nil(t, peer)
			require.Empty(t, digest)
			require.Equal(t, originalHead, recordGit(t, f.root, "rev-parse", "HEAD"))
			requirePlanningCheckoutRemoved(t, parent)
		})
	}
	peer, err := recomputePeerSweep(ctx, base)
	require.NoError(t, err)
	require.Equal(t, []string{"core"}, peer.covered)
	require.Equal(t, originalHead, recordGit(t, peer.inputs.root, "rev-parse", "HEAD"))
	require.NoError(t, peer.close())
	requirePlanningCheckoutRemoved(t, parent)
}

func requirePlanningCheckoutRemoved(t *testing.T, parent string) {
	t.Helper()
	dirs, err := os.ReadDir(parent)
	require.NoError(t, err)
	require.Empty(t, dirs)
}

func TestPinnedPlanningPreservesLastGoodHeadAcrossMissingSourceAndOutputEscape(t *testing.T) {
	ctx := t.Context()
	f := newPeerSweepFixture(t)
	loaded, err := config.Load(filepath.Join(f.root, "dispat.json"), nil)
	require.NoError(t, err)
	a := newTestApp(f.root, loaded, zerolog.Nop())
	originalExecution := a.cfg.Execution
	distributed := &config.ExecutionConfig{Workers: []config.ExecutionWorkerConfig{{Name: "remote"}}}
	a.cfg.Execution = distributed
	got, name, err := a.capturePinnedRunSources(ctx, nil, nil)
	require.EqualError(t, err, pinnedPlanningSingleHistoryHeadAbsentErrorText)
	require.Empty(t, name)
	require.Nil(t, got)
	private, err := a.openPinnedPlanning(ctx, nil, nil)
	require.EqualError(t, err, pinnedPlanningSourcePinAbsentErrorText)
	require.Nil(t, private)
	private, err = materializePlanningInputs(ctx, planningMaterializationOptions{
		repositories: f.inputs.Repositories, sourceDirs: map[string]string{"": f.root}, parentDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, private.close()) })
	a.cfg.Execution = originalExecution
	pl, err := a.planFromMaterialization(ctx, private, nil)
	require.NoError(t, err)
	rel := pl.Releases["core"]
	require.NotNil(t, rel)
	a.cfg.Execution = distributed
	before, pinErr := a.capturePrePlanningSources(ctx)
	require.NoError(t, pinErr)
	t.Cleanup(before.Close)
	head, digest := a.plannedHeads[""], a.planDigest
	space := *rel.Pkg.Space
	space.BuildOutputs = []string{"dist"}
	pkg := *rel.Pkg
	pkg.Dir, pkg.Space = t.TempDir(), &space
	original := rel.Pkg
	rel.Pkg = &pkg
	got, name, err = a.capturePinnedRunSources(ctx, pl, before)
	require.ErrorContains(t, err, "output roots of core lie outside source repository")
	require.Nil(t, got)
	require.Empty(t, name)
	require.Equal(t, head, a.plannedHeads[""])
	require.Equal(t, digest, a.planDigest)
	rel.Pkg = original
	got, _, err = a.capturePinnedRunSources(ctx, pl, before)
	require.NoError(t, err)
	t.Cleanup(got.Close)
	require.True(t, samePinnedPlanningSources(before, got))
	require.False(t, samePinnedPlanningSources(nil, got))
}

func TestPinnedReleaseAndSweepRefuseVanishedRelativeSelection(t *testing.T) {
	f := newPeerSweepFixture(t)
	loaded, err := config.Load(filepath.Join(f.root, "dispat.json"), nil)
	require.NoError(t, err)
	a := newTestApp(f.root, loaded, zerolog.Nop())
	cwd := t.TempDir()
	t.Chdir(cwd)
	require.NoError(t, os.Remove(cwd))
	releaseOpts := ReleaseOptions{Filter: filter.Filter{Dir: "packages/core"}}
	sweepOpts := RunOptions{Window: WindowOptions{Filter: releaseOpts.Filter}}
	selection, policy, err := a.pinnedReleaseDocuments(releaseOpts)
	require.ErrorIs(t, err, os.ErrNotExist)
	require.Empty(t, selection)
	require.Empty(t, policy)
	selection, policy, err = a.pinnedSweepDocuments("test", sweepOpts, []string{"core"})
	require.ErrorIs(t, err, os.ErrNotExist)
	require.Empty(t, selection)
	require.Empty(t, policy)
	_, _, err = a.pinnedRelativeConfigPath("dispat.json")
	require.NoError(t, err, "relative config provenance is resolved against the pinned checkout")

	releaseOpts.Filter.Dir = filepath.Join(f.root, "packages", "core")
	sweepOpts.Window.Filter = releaseOpts.Filter
	selection, policy, err = a.pinnedReleaseDocuments(releaseOpts)
	require.NoError(t, err)
	require.NotEmpty(t, policy)
	decoded, err := decodePinnedReleaseSelection(selection)
	require.NoError(t, err)
	require.Equal(t, "packages/core", decoded.Dir)
	selection, policy, err = a.pinnedSweepDocuments("test", sweepOpts, []string{"core"})
	require.NoError(t, err)
	require.NotEmpty(t, policy)
	decoded, err = decodePinnedSweepSelection(execution.PinnedRunInputs{Selection: selection})
	require.NoError(t, err)
	require.Equal(t, "packages/core", decoded.Dir)
}
