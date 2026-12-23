// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// worktreeRemovalOutputFiles is how many files of build output the removal
// tests leave in a checkout.
const worktreeRemovalOutputFiles = 200

// writeBuildOutput leaves files in a checkout that git does not track.
func writeBuildOutput(t *testing.T, dir string) {
	t.Helper()
	output := filepath.Join(dir, "target")
	require.NoError(t, os.MkdirAll(output, 0o755))
	for index := range worktreeRemovalOutputFiles {
		require.NoError(t, os.WriteFile(filepath.Join(output, strconv.Itoa(index)), []byte("built"), 0o644))
	}
}

// TestAWorktreeIsEmptiedBeforeItsRemovalWaitsForItsTurn: the files of a
// checkout, build output included, are deleted while its removal still waits
// for the repository's turn, here behind an add that does not end, so the
// removal holds the turn only for its record; once it has the turn the
// checkout is gone.
func TestAWorktreeIsEmptiedBeforeItsRemovalWaitsForItsTurn(t *testing.T) {
	root, git := initRepo(t)
	dir := filepath.Join(t.TempDir(), "checkout")
	plumbing := NewPlumbing(git)
	plumbing.WorktreeAdd(t.Context(), dir, revParseHead(t, root))
	require.NoError(t, plumbing.Err())
	writeBuildOutput(t, dir)
	leaveAdd, err := worktreeAdmissions.admit(t.Context(), root, admissionAdd, zerolog.Nop())
	require.NoError(t, err)
	removed := make(chan error, 1)
	go func() {
		plumbing := NewPlumbing(git)
		plumbing.WorktreeRemove(t.Context(), dir)
		removed <- plumbing.Err()
	}()
	require.Eventually(t, func() bool {
		entries, err := os.ReadDir(dir)
		return err == nil && len(entries) == 1 && entries[0].Name() == worktreeAdmissionGitEntry
	}, 10*worktreeAdmissionWait, time.Millisecond, "the checkout is emptied but for its .git file")
	select {
	case err := <-removed:
		require.Failf(t, "the removal ran beside the add", "%v", err)
	case <-time.After(worktreeAdmissionWait):
	}
	leaveAdd()
	require.NoError(t, <-removed)
	require.NoDirExists(t, dir)
	require.NotContains(t, runGit(t, root, "worktree", "list", "--porcelain"), dir)
}

// TestAFolderThatIsNoWorktreeOfTheRepositoryIsNotEmptied: a folder whose .git
// file names another repository's worktree, and a worktree that is locked,
// keep their files: git refuses them as before.
func TestAFolderThatIsNoWorktreeOfTheRepositoryIsNotEmptied(t *testing.T) {
	root, git := initRepo(t)
	otherRoot, other := initRepo(t)
	foreign := filepath.Join(t.TempDir(), "foreign")
	plumbing := NewPlumbing(other)
	plumbing.WorktreeAdd(t.Context(), foreign, revParseHead(t, otherRoot))
	require.NoError(t, plumbing.Err())
	writeBuildOutput(t, foreign)
	plumbing = NewPlumbing(git)
	plumbing.WorktreeRemove(t.Context(), foreign)
	require.Error(t, plumbing.Err(), "git refuses another repository's worktree")
	require.DirExists(t, filepath.Join(foreign, "target"))

	locked := filepath.Join(t.TempDir(), "locked")
	plumbing = NewPlumbing(git)
	plumbing.WorktreeAdd(t.Context(), locked, revParseHead(t, root))
	require.NoError(t, plumbing.Err())
	writeBuildOutput(t, locked)
	runGit(t, root, "worktree", "lock", locked)
	plumbing = NewPlumbing(git)
	plumbing.WorktreeRemove(t.Context(), locked)
	require.Error(t, plumbing.Err(), "git refuses a locked worktree")
	require.DirExists(t, filepath.Join(locked, "target"))
}
