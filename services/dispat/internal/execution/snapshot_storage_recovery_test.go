// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	snapshotStorageRoot       = "dist"
	snapshotStorageNestedRoot = "nested/dist"
	snapshotStorageAsset      = "dist/asset"
	snapshotStorageNested     = "nested/dist/asset"
	snapshotStoragePinned     = "pinned source\n"
	snapshotStorageWorking    = "later work\n"
	snapshotStorageCorrupt    = "not a Git index"
	snapshotStorageDirMode    = 0o755
	snapshotStorageFileMode   = 0o600
)

func snapshotStorageState(t *testing.T) (*snapshotFixture, baselineCapture, packageRootState) {
	t.Helper()
	fixture := newSnapshotFixture(t)
	for _, path := range []string{snapshotStorageAsset, snapshotStorageNested} {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(fixture.dir, path)), snapshotStorageDirMode))
		fixture.write(t, path, snapshotStoragePinned)
	}
	fixture.run(t, "add", "--", snapshotStorageAsset, snapshotStorageNested)
	fixture.run(t, "commit", "-qm", "pin sources inside declared outputs")
	fixture.head = strings.TrimSpace(fixture.run(t, "rev-parse", "HEAD"))
	roots := []string{snapshotStorageRoot, snapshotStorageNestedRoot}
	capture := baselineCapture{sources: []Source{fixture.source()}, roots: map[string][]string{fixture.dir: roots},
		open: func(string) *gitx.LocalGitx { return fixture.git }, log: zerolog.Nop()}
	request := packageRootState{name: "core", source: fixture.source(), roots: roots, git: fixture.git, log: zerolog.Nop()}
	return fixture, capture, request
}

func TestSnapshotRootCleaningPreservesCheckoutOnFailure(t *testing.T) {
	for _, fault := range []struct {
		name       string
		want       string
		breakRoots func(*testing.T, *snapshotFixture, *packageRootState, string) func()
	}{
		{name: "staging folder cannot be created", want: "staging clean roots", breakRoots: func(t *testing.T, f *snapshotFixture, request *packageRootState, _ string) func() {
			request.git = &gitx.LocalGitx{Dir: filepath.Join(f.dir, snapshotStorageAsset), Log: zerolog.Nop()}
			return func() { request.git = f.git }
		}},
		{name: "invalid root after a valid root", want: "invalid declared output root", breakRoots: func(_ *testing.T, _ *snapshotFixture, request *packageRootState, _ string) func() {
			roots := request.roots
			request.roots = []string{snapshotStorageRoot, ".."}
			return func() { request.roots = roots }
		}},
		{name: "corrupt baseline index", want: "listing pinned files", breakRoots: func(t *testing.T, _ *snapshotFixture, _ *packageRootState, index string) func() {
			original, err := os.ReadFile(index)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(index, []byte(snapshotStorageCorrupt), snapshotStorageFileMode))
			return func() { require.NoError(t, os.WriteFile(index, original, snapshotStorageFileMode)) }
		}},
		{name: "baseline points to a missing tracked blob", want: "restoring pinned roots", breakRoots: func(t *testing.T, f *snapshotFixture, _ *packageRootState, index string) func() {
			original, err := os.ReadFile(index)
			require.NoError(t, err)
			missing := strings.Repeat("d", len(f.head))
			cmd := exec.CommandContext(t.Context(), "git", "-C", f.dir, "update-index", "--cacheinfo", "100644,"+missing+","+snapshotStorageAsset)
			cmd.Env = append(os.Environ(), "GIT_INDEX_FILE="+index)
			output, err := cmd.CombinedOutput()
			require.NoError(t, err, "%s", output)
			return func() { require.NoError(t, os.WriteFile(index, original, snapshotStorageFileMode)) }
		}},
		{name: "second root has a non-folder parent", want: "restoring declared roots", breakRoots: func(t *testing.T, f *snapshotFixture, _ *packageRootState, _ string) func() {
			parent := filepath.Join(f.dir, "nested")
			aside := filepath.Join(t.TempDir(), "nested")
			require.NoError(t, os.Rename(parent, aside))
			require.NoError(t, os.WriteFile(parent, []byte(snapshotStorageWorking), snapshotStorageFileMode))
			return func() {
				require.NoError(t, os.Remove(parent))
				require.NoError(t, os.Rename(aside, parent))
			}
		}},
	} {
		t.Run(fault.name, func(t *testing.T) {
			f, capture, request := snapshotStorageState(t)
			snapshots := newSnapshots()
			t.Cleanup(snapshots.closeBaselines)
			require.NoError(t, snapshots.captureBaselines(t.Context(), capture))
			baseline, found, err := snapshots.lookupBaseline(f.dir)
			require.NoError(t, err)
			require.True(t, found)
			f.write(t, snapshotStorageAsset, snapshotStorageWorking)
			restore := fault.breakRoots(t, f, &request, baseline.path)

			err = snapshots.cleanPackageRoots(t.Context(), request)

			require.ErrorContains(t, err, fault.want)
			require.Equal(t, snapshotStorageWorking, readSnapshotFixtureFile(t, f.dir, snapshotStorageAsset))
			restore()
			require.NoError(t, snapshots.cleanPackageRoots(t.Context(), request))
			require.Equal(t, snapshotStoragePinned, readSnapshotFixtureFile(t, f.dir, snapshotStorageAsset))
			require.Equal(t, snapshotStoragePinned, readSnapshotFixtureFile(t, f.dir, snapshotStorageNested))
		})
	}
}

func TestSnapshotRefreshRecoversAfterAnUnusableBaseline(t *testing.T) {
	f, capture, request := snapshotStorageState(t)
	snapshots := newSnapshots()
	t.Cleanup(snapshots.closeBaselines)
	err := snapshots.refreshPackageRoots(t.Context(), request)
	require.ErrorContains(t, err, "was not captured before stage dispatch")
	commit, tree, err := snapshots.commitBaseline(t.Context(), baselineCommit{source: request.source, git: f.git})
	require.ErrorContains(t, err, "baseline")
	require.Empty(t, commit)
	require.Empty(t, tree)
	require.NoError(t, snapshots.captureBaselines(t.Context(), capture))
	baseline, found, err := snapshots.lookupBaseline(f.dir)
	require.NoError(t, err)
	require.True(t, found)
	index, err := os.ReadFile(baseline.path)
	require.NoError(t, err)
	f.write(t, snapshotStorageAsset, snapshotStorageWorking)
	require.NoError(t, os.WriteFile(baseline.path, []byte(snapshotStorageCorrupt), snapshotStorageFileMode))

	err = snapshots.refreshPackageRoots(t.Context(), request)

	require.Error(t, err)
	after, found, err := snapshots.lookupBaseline(f.dir)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, baseline.tree, after.tree)
	require.NoError(t, os.WriteFile(baseline.path, index, snapshotStorageFileMode))
	require.NoError(t, snapshots.refreshPackageRoots(t.Context(), request))
	f.write(t, snapshotStorageAsset, "after preparation\n")
	commit, err = snapshots.capture(t.Context(), f.git, request.source, zerolog.Nop())
	require.NoError(t, err)
	require.Equal(t, strings.TrimSpace(snapshotStorageWorking), f.listing(t, commit)[snapshotStorageAsset])
}

func TestSnapshotCloseWhileOpeningDiscardsUnpublishedIndex(t *testing.T) {
	_, capture, _ := snapshotStorageState(t)
	private := t.TempDir()
	for _, variable := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(variable, private)
	}
	snapshots := newSnapshots()
	open := capture.open
	capture.open = func(dir string) *gitx.LocalGitx {
		snapshots.closeBaselines()
		return open(dir)
	}

	err := snapshots.captureBaselines(t.Context(), capture)

	require.ErrorContains(t, err, "source baselines are closed")
	copies, err := os.ReadDir(private)
	require.NoError(t, err)
	require.Empty(t, copies, "a capture cannot leave a temporary source index after shutdown")
}
