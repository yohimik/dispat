//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	buildRecoveryOtherRepo    = "secondary-source"
	buildRecoveryOfflineIndex = "saved-index"
	buildRecoveryProvider     = "unreleased-library"
	buildRecoveryPkg          = "core"
	buildRecoveryBadExport    = "SDK_PATH"
)

func TestDispatchStartDiscardsEarlierBaselineWhenNextRepositoryCannotBeCaptured(t *testing.T) {
	f := newSnapshotFixture(t)
	second := newSnapshotFixture(t)
	private := t.TempDir()
	t.Setenv("TMPDIR", private)
	broken := filepath.Join(second.dir, ".git")
	offline := broken + ".offline"
	require.NoError(t, os.Rename(broken, offline))
	source := second.source()
	source.Name = buildRecoveryOtherRepo
	dispatch := Dispatch{InitialSources: []Source{f.source(), source},
		OpenRepository: func(path string) *gitx.LocalGitx { return &gitx.LocalGitx{Dir: path} }}
	c := &Coordinator{Log: zerolog.Nop()}
	ctx := t.Context()

	err := c.Start(ctx, dispatch)
	require.ErrorContains(t, err, "execution input baseline could not be captured")
	require.ErrorContains(t, err, second.dir)
	require.Empty(t, c.snapshots.baselines)
	require.Nil(t, c.local)
	require.Nil(t, c.outputs)
	copies, err := os.ReadDir(private)
	require.NoError(t, err)
	require.Empty(t, copies, "the baseline copied from the first source is also discarded")

	require.NoError(t, os.Rename(offline, broken))
	require.NoError(t, c.Start(ctx, dispatch))
	require.Len(t, c.snapshots.baselines, 2)
	commits, err := c.captureInputs(ctx, dispatch.InitialSources)
	require.NoError(t, err)
	require.Len(t, commits, 2)
	require.Equal(t, "one", f.listing(t, commits[0])["tracked.txt"])
	require.Equal(t, "one", second.listing(t, commits[1])["tracked.txt"])
	require.NoError(t, c.Close(context.WithoutCancel(ctx)))
	copies, err = os.ReadDir(private)
	require.NoError(t, err)
	require.Empty(t, copies)
}

func TestPreparationGuardAndPublishStageRecoverAfterPinnedInputsReturn(t *testing.T) {
	f, capture, roots := snapshotStorageState(t)
	ctx := t.Context()
	c := &Coordinator{Log: zerolog.Nop()}
	hasProvider := true
	dispatch := Dispatch{Concurrency: 1, InitialSources: capture.sources, OutputRoots: capture.roots,
		PackageOutputRoots: map[string][]string{roots.name: roots.roots},
		Sources:            func(string) []Source { return capture.sources }, OpenRepository: capture.open,
		Inputs: func(string) []InputPackage {
			if hasProvider {
				return []InputPackage{{Package: buildRecoveryProvider, IsPrepared: true}}
			}
			return nil
		}}
	require.NoError(t, c.Start(ctx, dispatch))
	t.Cleanup(func() { require.NoError(t, c.Close(context.WithoutCancel(ctx))) })
	baseline, found, err := c.snapshots.lookupBaseline(f.dir)
	require.NoError(t, err)
	require.True(t, found)
	saved := filepath.Join(t.TempDir(), buildRecoveryOfflineIndex)
	require.NoError(t, os.Rename(baseline.path, saved))
	f.write(t, snapshotStorageAsset, snapshotStorageWorking)
	finish, err := c.Guard(ctx, StageBuild, roots.name)
	require.ErrorContains(t, err, "baseline index")
	require.Nil(t, finish)
	require.Empty(t, c.local)
	lane, exists := c.nativeWriterLanes.Load(f.dir)
	require.True(t, exists)
	mutex := lane.(*sync.Mutex)
	require.True(t, mutex.TryLock(), "a failure must give the repository lane back")
	mutex.Unlock()

	pkg := &model.Package{Name: roots.name, Dir: f.dir, Space: &model.Space{BuildOutputs: roots.roots}}
	request := release.StageRequest{TaskID: pkg.Name + ":publish", Stage: StagePublish, Dir: f.dir,
		Release: &plan.Release{Pkg: pkg}, Descriptor: release.Stage{Inputs: release.InputsProviderOutputs}}
	called := 0
	publish := func(context.Context) (string, error) {
		called++
		return "", nil
	}
	outcome, err := c.Stage(ctx, request, publish, nil)
	require.ErrorContains(t, err, "baseline index")
	require.Equal(t, release.PartInputs, outcome.FailedPart)
	require.Zero(t, called)
	require.Equal(t, snapshotStorageWorking, readSnapshotFixtureFile(t, f.dir, snapshotStorageAsset))

	require.NoError(t, os.Rename(saved, baseline.path))
	finish, err = c.Guard(ctx, StageBuild, roots.name)
	require.NoError(t, err)
	finish()
	require.Equal(t, snapshotStoragePinned, readSnapshotFixtureFile(t, f.dir, snapshotStorageAsset))
	outcome, err = c.Stage(ctx, request, publish, nil)
	require.ErrorContains(t, err, buildRecoveryProvider)
	require.Equal(t, release.PartInputs, outcome.FailedPart)
	require.Zero(t, called)

	hasProvider = false
	_, err = c.Stage(ctx, request, publish, nil)
	require.NoError(t, err)
	require.Equal(t, 1, called)
	require.Empty(t, c.local)
}

func TestClosedSnapshotBaselinesRefuseAllLaterReadsAndRootWrites(t *testing.T) {
	f, capture, roots := snapshotStorageState(t)
	ctx := t.Context()
	s := newSnapshots()
	require.NoError(t, s.captureBaselines(ctx, capture))
	f.write(t, snapshotStorageAsset, snapshotStorageWorking)
	s.closeBaselines()

	require.ErrorContains(t, s.captureBaselines(ctx, capture), "source baselines are closed")
	require.ErrorContains(t, s.cleanPackageRoots(ctx, roots), "source baselines are closed")
	require.ErrorContains(t, s.refreshPackageRoots(ctx, roots), "source baselines are closed")
	commit, err := s.capture(ctx, f.git, roots.source, zerolog.Nop())
	require.ErrorContains(t, err, "source baselines are closed")
	require.Empty(t, commit)
	commit, tree, err := s.commitBaseline(ctx, baselineCommit{source: roots.source, git: f.git})
	require.ErrorContains(t, err, "source baselines are closed")
	require.Empty(t, commit)
	require.Empty(t, tree)
	require.Equal(t, snapshotStorageWorking, readSnapshotFixtureFile(t, f.dir, snapshotStorageAsset))
	require.Equal(t, snapshotStoragePinned, readSnapshotFixtureFile(t, f.dir, snapshotStorageNested))
	require.Equal(t, f.head, strings.TrimSpace(f.run(t, "rev-parse", "HEAD")))
}

func TestTaskOutcomeWithForeignTypedExportFailsOutputAdmission(t *testing.T) {
	c := &Coordinator{Log: zerolog.Nop()}
	pkg := &model.Package{Name: buildRecoveryPkg, Dir: t.TempDir(),
		Space: &model.Space{BuildOutputs: []string{snapshotStorageRoot}}}
	request := release.StageRequest{Release: &plan.Release{Pkg: pkg}}
	result := Result{Header: Header{Protocol: ChoreographyProtocolVersion}, Status: StatusSucceeded,
		Exports: []ExportedValue{{Name: buildRecoveryBadExport, DeclaredPath: &ExportedDeclaredPath{
			Repository: buildRecoveryOtherRepo, Package: pkg.Name, Root: snapshotStorageRoot,
		}}}}
	outcome, err := c.readTaskOutcome(t.Context(), "", 1, release.StageOutcome{}, result, "", "", request)
	require.ErrorContains(t, err, buildRecoveryBadExport)
	require.Equal(t, release.PartOutputs, outcome.FailedPart)
	require.True(t, outcome.OutputAdmissionRejected)
}
