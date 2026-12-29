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
	"time"

	"github.com/yohimik/kit/pkg/logger"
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
	// worktreeRemovalRetiredLockFileName is the lock file dispat
	// 1.11.0-rc.17 to rc.19 took in a repository's common git folder for a
	// worktree removal, beside the admission's. A removal takes the
	// admission's alone now, and nothing takes this one.
	worktreeRemovalRetiredLockFileName = "dispat-worktree-removal.lock"

	worktreeRemovalEmptiedMessage = "worktree emptied before its removal waits for the turn"
	worktreeRemovalDirField       = "dir"
	worktreeRemovalDeletedField   = "deleted"
	worktreeRemovalTookField      = "took"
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
//
// A removal whose turn is then refused, or a process that ends in between,
// leaves the folder holding only its `.git` file, with its record. Every
// caller deletes the folder after a failed removal, and the start of a node
// deletes its task folders, so the record is then one whose folder is gone:
// the next prune forgets it, and a checkout made again at that folder prunes
// first (execution.Checkout.Materialize).
func (c *LocalGitx) removeWorktree(ctx context.Context, dir string) error {
	started := time.Now()
	deleted, err := emptyAddedWorktree(ctx, c.Dir, dir)
	if deleted > 0 || err != nil {
		if log := gitLogger(c.Log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
			log.Trace(worktreeRemovalEmptiedMessage,
				logger.Err(err),
				logger.Str(worktreeRemovalDirField, dir),
				logger.Int(worktreeRemovalDeletedField, deleted),
				logger.Duration(worktreeRemovalTookField, time.Since(started)),
			)
		}
	}
	_, err = c.run(ctx, "worktree", "remove", "--force", "--", dir)
	return err
}

// emptyAddedWorktree deletes the files of the worktree at dir, all but its
// `.git` file, when it is an unlocked worktree of the repository at root. It
// answers how many entries of the folder it deleted, and the failures of the
// ones it could not delete, which git then deletes or names, as before. It
// stops between entries once ctx ends.
func emptyAddedWorktree(ctx context.Context, root, dir string) (int, error) {
	folder, isAdded := findAddedWorktree(root, dir)
	if !isAdded {
		return 0, nil
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return 0, err
	}
	deleted := 0
	var failures []error
	for _, each := range entries {
		if each.Name() == worktreeAdmissionGitEntry {
			continue
		}
		if err := ctx.Err(); err != nil {
			return deleted, errors.Join(append(failures, err)...)
		}
		if err := os.RemoveAll(filepath.Join(folder, each.Name())); err != nil {
			failures = append(failures, err)
			continue
		}
		deleted++
	}
	return deleted, errors.Join(failures...)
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

// RemoveRetiredLockFiles removes the lock file an earlier version took in
// this repository for a worktree removal and this one no longer takes, and
// answers whether there was one. Only the repository's one user may call it:
// a process of that version may still hold a lock on the file, and removing
// it would let the next one lock a new file beside it. A repository whose git
// folder cannot be found holds none.
func (c *LocalGitx) RemoveRetiredLockFiles() (bool, error) {
	common, isResolved := worktreeAdmissions.resolveCommonDir(c.Dir)
	if !isResolved {
		return false, nil
	}
	err := os.Remove(filepath.Join(common, worktreeRemovalRetiredLockFileName))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}
