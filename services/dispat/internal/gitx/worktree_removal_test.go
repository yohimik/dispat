// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"io/fs"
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

// TestAFolderWhoseRecordIsOutsideTheWorktreesFolderIsNotEmptied: a folder
// whose .git file names a record made by hand outside the repository's
// worktrees folder, naming the repository as its common folder and the
// folder back, keeps its files: git has no record of it and refuses it.
func TestAFolderWhoseRecordIsOutsideTheWorktreesFolderIsNotEmptied(t *testing.T) {
	root, git := initRepo(t)
	folder := filepath.Join(t.TempDir(), "folder")
	record := filepath.Join(t.TempDir(), "record")
	require.NoError(t, os.MkdirAll(filepath.Join(folder, "data"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "data", "keep"), []byte("kept"), 0o644))
	require.NoError(t, os.MkdirAll(record, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(folder, worktreeAdmissionGitEntry), []byte("gitdir: "+record+"\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(record, "commondir"), []byte(filepath.Join(root, ".git")+"\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(record, worktreeRemovalGitDirFile),
		[]byte(filepath.Join(folder, worktreeAdmissionGitEntry)+"\n"), 0o644))
	plumbing := NewPlumbing(git)
	plumbing.WorktreeRemove(t.Context(), folder)
	require.Error(t, plumbing.Err(), "git refuses a folder it has no record of")
	require.FileExists(t, filepath.Join(folder, "data", "keep"))
}

// TestAWorktreeWhoseLockCannotBeReadIsNotEmptied: only a lock file that is
// not there makes a worktree unlocked; one that cannot be read leaves the
// files to git.
func TestAWorktreeWhoseLockCannotBeReadIsNotEmptied(t *testing.T) {
	root, git := initRepo(t)
	dir := filepath.Join(t.TempDir(), "checkout")
	plumbing := NewPlumbing(git)
	plumbing.WorktreeAdd(t.Context(), dir, revParseHead(t, root))
	require.NoError(t, plumbing.Err())
	writeBuildOutput(t, dir)
	original := lstatWorktreeLock
	t.Cleanup(func() { lstatWorktreeLock = original })
	lstatWorktreeLock = func(string) (os.FileInfo, error) { return nil, fs.ErrPermission }
	emptyAddedWorktree(root, dir)
	require.DirExists(t, filepath.Join(dir, "target"), "a lock that cannot be read is no proof of none")
	lstatWorktreeLock = original
	emptyAddedWorktree(root, dir)
	require.NoDirExists(t, filepath.Join(dir, "target"))
}

// TestAWorktreeWithARelativeRecordIsEmptied: git 2.48 and later can record a
// worktree's .git file relative to its record (worktree.useRelativePaths);
// such a worktree is emptied as one recorded with an absolute path. (The git
// these tests run, 2.47, cannot remove it then, so the test stops there.)
func TestAWorktreeWithARelativeRecordIsEmptied(t *testing.T) {
	root, git := initRepo(t)
	dir := filepath.Join(t.TempDir(), "checkout")
	plumbing := NewPlumbing(git)
	plumbing.WorktreeAdd(t.Context(), dir, revParseHead(t, root))
	require.NoError(t, plumbing.Err())
	writeBuildOutput(t, dir)
	records, err := os.ReadDir(filepath.Join(root, ".git", worktreeRemovalRecordsDir))
	require.NoError(t, err)
	require.Len(t, records, 1)
	record, err := filepath.EvalSymlinks(filepath.Join(root, ".git", worktreeRemovalRecordsDir, records[0].Name()))
	require.NoError(t, err)
	real, err := filepath.EvalSymlinks(dir)
	require.NoError(t, err)
	relative, err := filepath.Rel(record, filepath.Join(real, worktreeAdmissionGitEntry))
	require.NoError(t, err)
	require.False(t, filepath.IsAbs(relative))
	require.NoError(t, os.WriteFile(filepath.Join(record, worktreeRemovalGitDirFile), []byte(relative+"\n"), 0o644))
	emptyAddedWorktree(root, dir)
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1, "only the .git file is left")
	require.Equal(t, worktreeAdmissionGitEntry, entries[0].Name())
}
