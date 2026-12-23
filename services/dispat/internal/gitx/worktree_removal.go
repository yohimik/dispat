// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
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
// records, and back, and that is not locked, is emptied: anything else is
// left for git to judge, as it was.
func (c *LocalGitx) removeWorktree(ctx context.Context, dir string) error {
	emptyAddedWorktree(c.Dir, dir)
	_, err := c.run(ctx, "worktree", "remove", "--force", "--", dir)
	return err
}

// emptyAddedWorktree deletes the files of the worktree at dir, all but its
// `.git` file, when it is an unlocked worktree of the repository at root.
func emptyAddedWorktree(root, dir string) {
	folder, err := filepath.Abs(dir)
	if err != nil {
		return
	}
	entry := filepath.Join(folder, worktreeAdmissionGitEntry)
	if info, err := os.Lstat(entry); err != nil || !info.Mode().IsRegular() {
		return
	}
	gitDir, isFound := readGitDir(folder)
	if !isFound {
		return
	}
	common, isResolved := readCommonDir(folder)
	own, isOwn := worktreeAdmissions.resolveCommonDir(root)
	if !isResolved || !isOwn || !isSamePath(common, own) {
		return
	}
	if _, err := os.Lstat(filepath.Join(gitDir, worktreeRemovalLockedFile)); err == nil {
		return
	}
	back, err := os.ReadFile(filepath.Join(gitDir, worktreeRemovalGitDirFile))
	if err != nil || !isSamePath(strings.TrimSpace(string(back)), entry) {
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
