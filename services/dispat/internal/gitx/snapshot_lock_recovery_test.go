//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	snapshotRecoveryOriginalState = "uncommitted changelog edit"
	snapshotRecoveryTempFile      = "pending-changelog"
	snapshotRecoveryChangelog     = "CHANGELOG.md"
)

func TestSnapshotLockFailedCleanupKeepsThePendingChangelogAndLaterOwner(t *testing.T) {
	root := t.TempDir()
	runGit(t, root, "init", "-q")
	git := &LocalGitx{Dir: root}
	lock := filepath.Join(root, ".git", snapshotLockName)
	release, err := git.AcquireSnapshotWrite(t.Context())
	require.NoError(t, err)
	pending := filepath.Join(lock, snapshotRecoveryTempFile)
	require.NoError(t, os.WriteFile(pending, []byte(snapshotRecoveryOriginalState), 0o600))
	err = release()
	require.ErrorContains(t, err, "releasing snapshot write lock")
	content, err := os.ReadFile(pending)
	require.NoError(t, err)
	require.Equal(t, snapshotRecoveryOriginalState, string(content))
	require.NoError(t, os.Remove(pending))
	require.NoError(t, os.Remove(lock))

	next, err := AcquireSnapshotWriteForFile(t.Context(), filepath.Join(root, snapshotRecoveryChangelog))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, next()) })
	require.ErrorContains(t, release(), "releasing snapshot write lock")
	require.DirExists(t, lock)
	require.NoError(t, next())
	require.NoDirExists(t, lock)
}

func TestSnapshotLockReportsMissingOwnershipWithoutAffectingRetry(t *testing.T) {
	root := t.TempDir()
	runGit(t, root, "init", "-q")
	git := &LocalGitx{Dir: root}
	lock := filepath.Join(root, ".git", snapshotLockName)
	release, err := git.AcquireSnapshotWrite(t.Context())
	require.NoError(t, err)
	require.NoError(t, os.Remove(lock))

	err = release()
	require.ErrorIs(t, err, os.ErrNotExist)
	require.ErrorContains(t, err, "before release")
	next, err := git.AcquireSnapshotWrite(t.Context())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, next()) })
	require.ErrorIs(t, release(), os.ErrNotExist)
	require.DirExists(t, lock)
}

func TestSnapshotLockDiscoveryRefusesFileInPlaceOfAnAncestor(t *testing.T) {
	root := t.TempDir()
	runGit(t, root, "init", "-q")
	ancestor := filepath.Join(root, snapshotRecoveryTempFile)
	require.NoError(t, os.WriteFile(ancestor, []byte(snapshotRecoveryOriginalState), 0o600))
	changelog := filepath.Join(ancestor, snapshotRecoveryChangelog)
	release, err := AcquireSnapshotWriteForFile(t.Context(), changelog)
	require.ErrorContains(t, err, "checking Git metadata")
	require.Nil(t, release)
	lock := filepath.Join(root, ".git", snapshotLockName)
	require.NoDirExists(t, lock)

	require.NoError(t, os.Remove(ancestor))
	require.NoError(t, os.Mkdir(ancestor, 0o700))
	release, err = AcquireSnapshotWriteForFile(t.Context(), changelog)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, release()) })
	require.DirExists(t, lock)
}
