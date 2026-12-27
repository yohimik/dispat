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

func TestSnapshotLockUsesLinkedWorktreeMetadataAndRefusesABrokenPointer(t *testing.T) {
	root, git := initRepo(t)
	ctx := t.Context()
	worktree := filepath.Join(t.TempDir(), "linked")
	runGit(t, root, "worktree", "add", "-q", "-b", "snapshot-protection", worktree)
	metadata := filepath.Join(worktree, ".git")
	original, err := os.ReadFile(metadata)
	require.NoError(t, err)

	main, err := git.AcquireSnapshotWrite(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, main()) })
	mainLock := filepath.Join(root, ".git", snapshotLockName)
	require.DirExists(t, mainLock)
	changelog := filepath.Join(worktree, "CHANGELOG.md")
	require.NoError(t, os.WriteFile(metadata, []byte("gitdir: "+filepath.Join(t.TempDir(), "missing")+"\n"), 0o600))
	linked, err := AcquireSnapshotWriteForFile(ctx, changelog)
	require.ErrorContains(t, err, "resolving snapshot lock Git directory")
	require.Nil(t, linked)
	require.DirExists(t, mainLock)

	require.NoError(t, os.WriteFile(metadata, original, 0o600))
	linked, err = AcquireSnapshotWriteForFile(ctx, changelog)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, linked()) })
	dir, err := (&LocalGitx{Dir: worktree}).snapshotGitDir(ctx)
	require.NoError(t, err)
	worktreeLock := filepath.Join(dir, snapshotLockName)
	require.DirExists(t, worktreeLock)
	require.NoError(t, linked())
	require.NoDirExists(t, worktreeLock)
	require.DirExists(t, mainLock)
}
