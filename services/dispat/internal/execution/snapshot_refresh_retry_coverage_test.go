//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

const (
	snapshotRefreshBlockedIndexMode = 0o400
	snapshotRefreshUnsupportedFile  = "dist/preparation.pipe"
	snapshotRefreshPreparationBytes = "locally prepared input\n"
	snapshotRefreshLaterBytes       = "a later build output\n"
)

func TestSnapshotRefreshRetriesAfterUnscannableRootOrUnwritableBaseline(t *testing.T) {
	for _, fault := range []struct {
		name    string
		want    string
		breakAt func(*testing.T, *snapshotFixture, baselineIndex) func()
	}{
		{name: "preparation leaves a named pipe", want: "unsupported output-root entry",
			breakAt: func(t *testing.T, fixture *snapshotFixture, _ baselineIndex) func() {
				path := filepath.Join(fixture.dir, snapshotRefreshUnsupportedFile)
				require.NoError(t, syscall.Mkfifo(path, snapshotStorageFileMode))
				return func() { require.NoError(t, os.Remove(path)) }
			}},
		{name: "baseline index is readable but cannot be updated", want: "updating source baseline index",
			breakAt: func(t *testing.T, _ *snapshotFixture, baseline baselineIndex) func() {
				require.NoError(t, os.Chmod(baseline.path, snapshotRefreshBlockedIndexMode))
				return func() { require.NoError(t, os.Chmod(baseline.path, snapshotStorageFileMode)) }
			}},
	} {
		t.Run(fault.name, func(t *testing.T) {
			fixture, capture, request := snapshotStorageState(t)
			snapshots := newSnapshots()
			t.Cleanup(snapshots.closeBaselines)
			require.NoError(t, snapshots.captureBaselines(t.Context(), capture))
			baseline, found, err := snapshots.lookupBaseline(fixture.dir)
			require.NoError(t, err)
			require.True(t, found)
			before, err := os.ReadFile(baseline.path)
			require.NoError(t, err)
			fixture.write(t, snapshotStorageAsset, snapshotRefreshPreparationBytes)
			restore := fault.breakAt(t, fixture, baseline)

			err = snapshots.refreshPackageRoots(t.Context(), request)
			require.ErrorContains(t, err, fault.want)
			require.False(t, snapshots.preparedRoots[request.name])
			after, found, err := snapshots.lookupBaseline(fixture.dir)
			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, baseline.tree, after.tree)
			content, err := os.ReadFile(baseline.path)
			require.NoError(t, err)
			require.Equal(t, before, content)
			require.Equal(t, snapshotRefreshPreparationBytes, readSnapshotFixtureFile(t, fixture.dir, snapshotStorageAsset))

			restore()
			require.NoError(t, snapshots.refreshPackageRoots(t.Context(), request))
			fixture.write(t, snapshotStorageAsset, snapshotRefreshLaterBytes)
			commit, err := snapshots.capture(t.Context(), fixture.git, request.source, zerolog.Nop())
			require.NoError(t, err)
			require.Equal(t, strings.TrimSpace(snapshotRefreshPreparationBytes), fixture.listing(t, commit)[snapshotStorageAsset])
			require.Equal(t, snapshotRefreshLaterBytes, readSnapshotFixtureFile(t, fixture.dir, snapshotStorageAsset))
		})
	}
}
