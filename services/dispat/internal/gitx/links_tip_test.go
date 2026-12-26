// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestUncommittedPathsNamesTrackedWorkAndIgnoresMovedLinks: a tracked change,
// staged or not, is work a checkout could lose; an untracked file and a moved
// submodule pointer are not.
func TestUncommittedPathsNamesTrackedWorkAndIgnoresMovedLinks(t *testing.T) {
	root, git, _ := linkRepo(t)
	paths, err := git.UncommittedPaths(t.Context())
	require.NoError(t, err)
	assert.Empty(t, paths)

	head := polyrepoGit(t, root, "rev-parse", "HEAD")
	polyrepoGit(t, root, "update-index", "--cacheinfo", "160000", head, linkPath)
	require.NoError(t, os.WriteFile(filepath.Join(root, "untracked.txt"), []byte("x"), 0o644))
	paths, err = git.UncommittedPaths(t.Context())
	require.NoError(t, err)
	assert.Empty(t, paths, "a moved link pin and an untracked file are not uncommitted work")

	require.NoError(t, os.WriteFile(filepath.Join(root, "packages", "core", "main.txt"), []byte("edited"), 0o644))
	paths, err = git.UncommittedPaths(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []string{"packages/core/main.txt"}, paths)
}

// TestIsHeadPublishedAnswersFromTheFetchedRemote: HEAD is published exactly
// when a remote-tracking branch contains it, and a fetch is what brings that
// answer up to date.
func TestIsHeadPublishedAnswersFromTheFetchedRemote(t *testing.T) {
	root, git := initRepo(t)
	remote := filepath.Join(t.TempDir(), "remote.git")
	polyrepoGit(t, root, "init", "-q", "--bare", remote)
	polyrepoGit(t, root, "remote", "add", "origin", remote)

	published, err := git.IsHeadPublished(t.Context(), "origin")
	require.NoError(t, err)
	assert.False(t, published, "nothing was pushed")

	polyrepoGit(t, root, "push", "-q", "origin", "HEAD:refs/heads/main")
	require.NoError(t, git.FetchBranches(t.Context(), "origin"))
	published, err = git.IsHeadPublished(t.Context(), "origin")
	require.NoError(t, err)
	assert.True(t, published)

	polyrepoGit(t, root, "commit", "-q", "--allow-empty", "-m", "chore: local only")
	published, err = git.IsHeadPublished(t.Context(), "origin")
	require.NoError(t, err)
	assert.False(t, published, "a local commit is not on the remote")

	require.Error(t, git.FetchBranches(t.Context(), filepath.Join(t.TempDir(), "missing.git")),
		"an unreachable remote fails rather than answering from stale refs")
}

// TestRemoteBranchCommitAndCheckoutDetached: a remote-tracking branch answers
// its commit and an absent one answers nothing; checking a commit out leaves
// HEAD detached there.
func TestRemoteBranchCommitAndCheckoutDetached(t *testing.T) {
	root, git := initRepo(t)
	remote := filepath.Join(t.TempDir(), "remote.git")
	polyrepoGit(t, root, "init", "-q", "--bare", remote)
	polyrepoGit(t, root, "remote", "add", "origin", remote)
	first := polyrepoGit(t, root, "rev-parse", "HEAD")
	polyrepoGit(t, root, "push", "-q", "origin", "HEAD:refs/heads/release")
	polyrepoGit(t, root, "commit", "-q", "--allow-empty", "-m", "chore: second")
	require.NoError(t, git.FetchBranches(t.Context(), "origin"))

	tip, err := git.RemoteBranchCommit(t.Context(), "origin", "release")
	require.NoError(t, err)
	assert.Equal(t, first, tip)
	missing, err := git.RemoteBranchCommit(t.Context(), "origin", "absent")
	require.NoError(t, err)
	assert.Empty(t, missing)

	require.NoError(t, git.CheckoutDetached(t.Context(), tip))
	assert.Equal(t, first, polyrepoGit(t, root, "rev-parse", "HEAD"))
	branch, err := git.CurrentBranch(t.Context())
	require.NoError(t, err)
	assert.Empty(t, branch, "HEAD is detached")
}
