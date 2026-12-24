// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	// worktreeRemovalGitDirFile is the file in a worktree's private git folder
	// that names the worktree's `.git` file, and worktreeRemovalLockedFile the
	// one that says the worktree is locked.
	worktreeRemovalGitDirFile = "gitdir"
	worktreeRemovalLockedFile = "locked"
	// worktreeRemovalRecordsDir is the folder of the common git folder that
	// holds the records of the worktrees the repository added.
	worktreeRemovalRecordsDir = "worktrees"
)

// removeWorktree removes the worktree at dir that this repository added.
//
// `git worktree remove` deletes the worktree's files itself, and it runs in
// the repository's turn, where it keeps the next worktree add out and,
// through that add, the fetches behind it: a checkout full of build output
// held them for as long as its files took to delete (about 60 ms for ten
// thousand files, 400 ms for fifty thousand). So the files are deleted
// first, outside the turn, all but the `.git` file that names the worktree,
// and git then has its record and an almost empty folder left to remove.
// Only a worktree whose `.git` file points into this repository's own
// worktree records, and back, and that is not locked, is emptied: anything
// else is left for git to judge, as it was.
func (c *LocalGitx) removeWorktree(ctx context.Context, dir string) error {
	emptyAddedWorktree(c.Dir, dir)
	_, err := c.run(ctx, "worktree", "remove", "--force", "--", dir)
	return err
}

// emptyAddedWorktree deletes the files of the worktree at dir, all but its
// `.git` file, when it is an unlocked worktree of the repository at root.
func emptyAddedWorktree(root, dir string) {
	folder, isAdded := findAddedWorktree(root, dir)
	if !isAdded {
		return
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return
	}
	for _, each := range entries {
		if each.Name() == worktreeAdmissionGitEntry {
			continue
		}
		// A file that cannot be deleted here is deleted by git, or named by
		// it, as before.
		_ = os.RemoveAll(filepath.Join(folder, each.Name()))
	}
}

// findAddedWorktree answers the absolute folder of dir when it is an unlocked
// worktree of the repository at root: its `.git` is a file naming a record in
// the repository's own worktrees folder, that record names the repository as
// its common folder and names the `.git` file back, and holds no lock.
func findAddedWorktree(root, dir string) (string, bool) {
	folder, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	entry := filepath.Join(folder, worktreeAdmissionGitEntry)
	if info, err := os.Lstat(entry); err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	gitDir, isFound := readGitDir(folder)
	if !isFound {
		return "", false
	}
	common, isResolved := readCommonDir(folder)
	own, isOwn := worktreeAdmissions.resolveCommonDir(root)
	if !isResolved || !isOwn || !isSamePath(common, own) ||
		!isSamePath(filepath.Dir(gitDir), filepath.Join(own, worktreeRemovalRecordsDir)) {
		return "", false
	}
	if _, err := lstatWorktreeLock(filepath.Join(gitDir, worktreeRemovalLockedFile)); !errors.Is(err, fs.ErrNotExist) {
		return "", false
	}
	back, err := os.ReadFile(filepath.Join(gitDir, worktreeRemovalGitDirFile))
	if err != nil {
		return "", false
	}
	// worktree.useRelativePaths records the path relative to the record.
	named := strings.TrimSpace(string(back))
	if !filepath.IsAbs(named) {
		named = filepath.Join(gitDir, named)
	}
	return folder, isSamePath(named, entry)
}

// lstatWorktreeLock reads a worktree record's lock file; tests replace it.
var lstatWorktreeLock = os.Lstat

// isSamePath reports whether two paths name the same file once their links
// are followed.
func isSamePath(one, other string) bool {
	if resolved, err := filepath.EvalSymlinks(one); err == nil {
		one = resolved
	}
	if resolved, err := filepath.EvalSymlinks(other); err == nil {
		other = resolved
	}
	return filepath.Clean(one) == filepath.Clean(other)
}
