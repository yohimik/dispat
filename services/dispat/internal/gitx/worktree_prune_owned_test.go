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
