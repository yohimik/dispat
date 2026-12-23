// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// A record that git wrote with a relative `gitdir` (worktree.useRelativePaths)
// names its folder relative to the record itself; the record of a killed add
// in an owned folder that is gone is unlocked as an absolute one is (review
// E, finding 11).
func TestARelativeWorktreeRecordOfAGoneOwnedFolderIsUnlocked(t *testing.T) {
	root, git := initRepo(t)
	owned := filepath.Join(t.TempDir(), "tasks")
	folder := filepath.Join(owned, "killed", "checkout")
	runGit(t, root, "worktree", "add", "--detach", folder, "HEAD")
	runGit(t, root, "worktree", "lock", "--reason", "initializing", folder)
	records := filepath.Join(root, ".git", "worktrees")
	entries, err := os.ReadDir(records)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	record := filepath.Join(records, entries[0].Name())
	absolute, err := os.ReadFile(filepath.Join(record, "gitdir"))
	require.NoError(t, err)
	relative, err := filepath.Rel(record, strings.TrimSpace(string(absolute)))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(record, "gitdir"), []byte(relative+"\n"), 0o644))
	require.NoError(t, os.RemoveAll(folder))

	git.unlockAbandonedWorktrees(owned)
	require.NoFileExists(t, filepath.Join(record, "locked"), "the record is unlocked for the prune")
}

// A record whose lock cannot be removed stays locked, and the prune keeps it
// for good; that is a debug line with the error, not silence. A lock that is
// a folder with a file in it cannot be removed, by any user.
func TestAWorktreeRecordThatStaysLockedIsLogged(t *testing.T) {
	root, _ := initRepo(t)
	git, log := newLoggedGitx(root)
	owned := filepath.Join(t.TempDir(), "tasks")
	folder := filepath.Join(owned, "killed", "checkout")
	runGit(t, root, "worktree", "add", "--detach", folder, "HEAD")
	records := filepath.Join(root, ".git", "worktrees")
	entries, err := os.ReadDir(records)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	locked := filepath.Join(records, entries[0].Name(), "locked")
	require.NoError(t, os.MkdirAll(locked, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(locked, "held"), nil, 0o644))
	require.NoError(t, os.RemoveAll(folder))

	git.unlockAbandonedWorktrees(owned)
	lines := findLogLines(log.String(), worktreePruneStillLockedMessage)
	require.Len(t, lines, 1, log.String())
	require.Contains(t, lines[0], `"level":"debug"`)
	require.Contains(t, lines[0], `"error":`)
	require.Contains(t, lines[0], `"record":"`+entries[0].Name()+`"`)
}
