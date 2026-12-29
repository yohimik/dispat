// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/yohimik/kit/pkg/logger"
)

// A `git worktree add` locks the record it is writing ("initializing") and
// unlocks it when it is done. One that was killed (SIGKILL, a lost machine)
// never unlocks, and `git worktree prune` keeps every locked record for good,
// so its record outlives its folder. The record of a folder this process owns
// and that no longer exists is unlocked before the prune, which then forgets
// it as it forgets any other. A record whose `gitdir` was not written yet is
// left: its folder cannot be told, and it may be another process's add.

const (
	worktreePruneRecordsDir         = "worktrees"
	worktreePruneLockedFile         = "locked"
	worktreePruneGitDirFile         = "gitdir"
	worktreePruneUnlockedMessage    = "the locked record of a worktree whose folder is gone was unlocked for the prune"
	worktreePruneStillLockedMessage = "the locked record of a worktree whose folder is gone could not be unlocked; " +
		"the prune keeps it"
	worktreePruneRecordLogField = "record"
	worktreePrunePathLogField   = "path"
	worktreePruneParentDir      = ".."
)

// WorktreePruneOwned is WorktreePrune that also forgets the locked records an
// interrupted `git worktree add` left for a folder under owned that is gone.
func (p *Plumbing) WorktreePruneOwned(ctx context.Context, owned string) {
	if p.err != nil {
		return
	}
	p.git.unlockAbandonedWorktrees(owned)
	p.WorktreePrune(ctx)
}

// unlockAbandonedWorktrees removes the lock of every worktree record whose
// folder lies under owned and does not exist, which is what `git worktree
// unlock` does to the record.
func (c *LocalGitx) unlockAbandonedWorktrees(owned string) {
	common, isResolved := worktreeAdmissions.resolveCommonDir(c.Dir)
	if !isResolved {
		return
	}
	owned = canonicalWorktreePath(owned)
	records := filepath.Join(common, worktreePruneRecordsDir)
	entries, err := os.ReadDir(records)
	if err != nil {
		return
	}
	for _, entry := range entries {
		record := filepath.Join(records, entry.Name())
		locked := filepath.Join(record, worktreePruneLockedFile)
		if _, err := os.Stat(locked); err != nil {
			continue
		}
		pointer, err := os.ReadFile(filepath.Join(record, worktreePruneGitDirFile))
		if err != nil {
			continue
		}
		// worktree.useRelativePaths records the path relative to the record.
		gitDir := strings.TrimSpace(string(pointer))
		if !filepath.IsAbs(gitDir) {
			gitDir = filepath.Join(record, gitDir)
		}
		folder := filepath.Dir(gitDir)
		if !isWorktreePathUnder(canonicalWorktreePath(folder), owned) {
			continue
		}
		if _, err := os.Lstat(folder); !errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err := os.Remove(locked); err != nil {
			if log := gitLogger(c.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
				log.Debug(worktreePruneStillLockedMessage,
					logger.Err(err),
					logger.Str(worktreePruneRecordLogField, entry.Name()),
					logger.Str(worktreePrunePathLogField, folder),
				)
			}
			continue
		}
		if log := gitLogger(c.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(worktreePruneUnlockedMessage,
				logger.Str(worktreePruneRecordLogField, entry.Name()),
				logger.Str(worktreePrunePathLogField, folder),
			)
		}
	}
}

// canonicalWorktreePath resolves the symbolic links of the longest part of
// path that exists, so a folder git recorded by its real path compares with
// the same folder named through a link.
func canonicalWorktreePath(path string) string {
	path = filepath.Clean(path)
	existing, rest := path, ""
	for {
		if resolved, err := filepath.EvalSymlinks(existing); err == nil {
			return filepath.Join(resolved, rest)
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			return path
		}
		rest = filepath.Join(filepath.Base(existing), rest)
		existing = parent
	}
}

// isWorktreePathUnder reports whether path is inside folder.
func isWorktreePathUnder(path, folder string) bool {
	relative, err := filepath.Rel(folder, path)
	return err == nil && relative != "." && relative != worktreePruneParentDir &&
		!strings.HasPrefix(relative, worktreePruneParentDir+string(filepath.Separator)) && !filepath.IsAbs(relative)
}
