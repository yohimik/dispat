// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// TestSweepMergeAcrossFilesystemsStagesEachSetTwice: the private Git directory
// of a linked worktree on another filesystem can rename nothing into it. Each
// set staged there is assembled once more, beside the worktree, and not a
// third time in the directory that has just failed.
func TestSweepMergeAcrossFilesystemsStagesEachSetTwice(t *testing.T) {
	f := newSweepMergeFixture(t)
	parent, err := os.MkdirTemp("/dev/shm", "dispat-sweep-merge-")
	if err != nil {
		t.Skipf("a second writable Linux filesystem is unavailable: %v", err)
	}
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(parent)) })
	worktree := filepath.Join(parent, "linked")
	f.run(t, "worktree", "add", "--detach", "-q", worktree, "HEAD")
	if err := os.Rename(filepath.Join(f.dir, ".git", "description"), filepath.Join(worktree, "probe")); err == nil {
		t.Skip("the temporary folder and /dev/shm share a filesystem")
	}
	owner := &gitx.LocalGitx{Dir: worktree, Log: zerolog.Nop()}
	f.admitFiles(t, "a:run", map[string]string{"a.out": "a\n"}).repository = owner
	f.admitFiles(t, "b:run", map[string]string{"b.out": "b\n"}).repository = owner
	before := gitx.GitInvocations()

	require.NoError(t, f.coordinator.MergeSweepOutputs(t.Context()))

	const together, eachBeside, sets = 2, 2, 2
	assert.EqualValues(t, together+eachBeside*sets, gitx.GitInvocations()-before)
	assert.Equal(t, "a\n", readInstalled(t, worktree, "coverage/a.out"))
	assert.Equal(t, "b\n", readInstalled(t, worktree, "coverage/b.out"))
	left, err := filepath.Glob(filepath.Join(f.dir, ".git", "worktrees", "*", "dispat-outputs-*"))
	require.NoError(t, err)
	assert.Empty(t, left)
	beside, err := os.ReadDir(parent)
	require.NoError(t, err)
	assert.Len(t, beside, 1, "only the worktree is left there")
}
