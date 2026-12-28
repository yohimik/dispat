//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	snapshotStageMissingOwner        = "linked-package-source"
	snapshotStageSourceName          = "workspace-source"
	snapshotStageMissingTask         = "core:build"
	snapshotStageNoRepositoryMessage = "is absent from its input closure"
	snapshotStageOldContent          = "one"
	snapshotStagePreparedContent     = "prepared source"
	snapshotStageWriteFault          = "local snapshot commit could not be written"
	snapshotStageTrackedPath         = "tracked.txt"
	snapshotStageWorkingTemp         = "unavailable-temp-directory"
)

func TestStageRefusesAnIncompleteInputClosureAndResumesWhenItsSourceReturns(t *testing.T) {
	ctx := t.Context()
	fixture, capture, roots := snapshotStorageState(t)
	source := roots.source
	source.Name = snapshotStageSourceName
	owner := snapshotStageMissingOwner
	coordinator := &Coordinator{Log: zerolog.Nop()}
	dispatch := Dispatch{Concurrency: 1, InitialSources: []Source{source}, OutputRoots: capture.roots,
		PackageRepositories: map[string]string{roots.name: owner}, PackageOutputRoots: map[string][]string{roots.name: roots.roots},
		Sources: func(string) []Source { return []Source{source} }, OpenRepository: capture.open,
		Inputs: func(string) []InputPackage { return nil }}
	require.NoError(t, coordinator.Start(ctx, dispatch))
	t.Cleanup(func() { require.NoError(t, coordinator.Close(context.WithoutCancel(ctx))) })
	pkg := &model.Package{Name: roots.name, Dir: fixture.dir, Repository: owner, Space: &model.Space{}}
	request := release.StageRequest{Stage: StagePublish, Release: &plan.Release{Pkg: pkg}}
	var effectCalls int
	frame := func(context.Context) (string, error) {
		effectCalls++
		return "", nil
	}
	outcome, err := coordinator.Stage(ctx, request, frame, nil)
	require.ErrorContains(t, err, buildCompiledStageMissingTaskReason)
	require.Equal(t, release.PartInputs, outcome.FailedPart)
	unlock, err := coordinator.Guard(ctx, StageBuild, roots.name)
	require.ErrorContains(t, err, snapshotStageNoRepositoryMessage)
	require.Nil(t, unlock)
	require.Empty(t, coordinator.local)
	request.TaskID = roots.name + ":publish"
	outcome, err = coordinator.Stage(ctx, request, frame, nil)
	require.ErrorContains(t, err, snapshotStageNoRepositoryMessage)
	require.Equal(t, release.PartInputs, outcome.FailedPart)
	require.Zero(t, effectCalls)

	// The input closure can be resolved on retry without recreating the
	// pinned content. The repository name still refers to the same checkout.
	source.Name = owner
	unlock, err = coordinator.Guard(ctx, StageBuild, roots.name)
	require.NoError(t, err)
	blocked, cancel := context.WithCancel(ctx)
	cancel()
	blockedUnlock, err := coordinator.Guard(blocked, StageBuild, roots.name)
	unlock()
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, blockedUnlock)
	require.Empty(t, coordinator.local)
	_, err = coordinator.Stage(ctx, request, frame, nil)
	require.NoError(t, err)
	require.Equal(t, 1, effectCalls)
	require.Equal(t, snapshotStoragePinned, readSnapshotFixtureFile(t, fixture.dir, snapshotStorageAsset))

	request.Stage, request.TaskID = StageBuild, snapshotStageMissingTask
	_, err = coordinator.Stage(ctx, request, frame, nil)
	require.ErrorContains(t, err, fmt.Sprintf(buildCompiledStageMissingReservationError, request.TaskID))
	require.Equal(t, 1, effectCalls, "an unreserved build never falls back to the local frame")
}

func TestSnapshotCaptureKeepsItsEarlierTreeWhenTheNextCommitCannotBeWritten(t *testing.T) {
	fixture := newSnapshotFixture(t)
	ctx := t.Context()
	captures := newSnapshots()
	defer captures.closeBaselines()
	source := fixture.source()
	before, err := captures.capture(ctx, fixture.git, source, zerolog.Nop())
	require.NoError(t, err)
	fixture.write(t, snapshotStageTrackedPath, snapshotStagePreparedContent)
	tmp := os.Getenv("TMPDIR")
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), snapshotStageWorkingTemp))
	failed, err := captures.capture(ctx, fixture.git, source, zerolog.Nop())
	require.ErrorContains(t, err, "preparing a temporary index")
	require.Empty(t, failed)
	t.Setenv("TMPDIR", tmp)
	git, err := exec.LookPath("git")
	require.NoError(t, err)
	bin := t.TempDir()
	shim := fmt.Sprintf(`#!/bin/sh
case " $* " in
  *' commit-tree '*) printf '%%s\n' %q >&2; exit 1 ;;
esac
exec %q "$@"
`, snapshotStageWriteFault, git)
	require.NoError(t, os.WriteFile(filepath.Join(bin, "git"), []byte(shim), 0o755))
	path := os.Getenv("PATH")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+path)
	failed, err = captures.capture(ctx, fixture.git, source, zerolog.Nop())
	require.ErrorContains(t, err, snapshotStageWriteFault)
	require.Empty(t, failed)
	require.Equal(t, before, captures.captured[source.Dir].commit)
	require.Equal(t, snapshotStageOldContent, fixture.listing(t, before)[snapshotStageTrackedPath])
	t.Setenv("PATH", path)
	prepared, err := captures.capture(ctx, fixture.git, source, zerolog.Nop())
	require.NoError(t, err)
	require.NotEqual(t, before, prepared)
	require.Equal(t, snapshotStagePreparedContent, fixture.listing(t, prepared)[snapshotStageTrackedPath])
	require.Equal(t, prepared, captures.captured[source.Dir].commit)
}
