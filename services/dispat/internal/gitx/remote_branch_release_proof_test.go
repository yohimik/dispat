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

func TestReleaseBranchProofRequiresLocalHeadToContainExactRemoteTip(t *testing.T) {
	root, git := initRepo(t)
	bare := addBareRemote(t, root)
	ctx := t.Context()
	branch, err := git.CurrentBranch(ctx)
	require.NoError(t, err)
	prepared, err := git.HeadSHA(ctx)
	require.NoError(t, err)
	runGit(t, root, "push", "-q", "origin", branch)
	publisher := filepath.Join(t.TempDir(), "publisher")
	runGit(t, root, "clone", "-q", bare, publisher)
	runGit(t, publisher, "checkout", "-q", branch)
	runGit(t, publisher, "-c", "user.name=Publisher", "-c", "user.email=publisher@example.com",
		"commit", "-q", "--allow-empty", "-m", "remote release advanced")
	remoteTip := strings.TrimSpace(runGit(t, publisher, "rev-parse", "HEAD"))
	runGit(t, publisher, "push", "-q", "origin", branch)

	refsBefore := runGit(t, root, "show-ref")
	fetchHead := filepath.Join(root, ".git", "FETCH_HEAD")
	require.NoError(t, os.WriteFile(fetchHead, []byte("prior fetch evidence\n"), 0o600))
	err = git.VerifyRemoteBranchContains(ctx, bare, branch, prepared)
	require.ErrorContains(t, err, "does not contain")
	require.ErrorContains(t, err, remoteTip)
	require.Equal(t, refsBefore, runGit(t, root, "show-ref"))
	retained, err := os.ReadFile(fetchHead)
	require.NoError(t, err)
	require.Equal(t, "prior fetch evidence\n", string(retained))

	// Advancing this local branch to the exact tip makes the same proof valid.
	runGit(t, root, "merge", "--ff-only", remoteTip)
	require.NoError(t, git.VerifyRemoteBranchContains(ctx, bare, branch, prepared))
}

func TestReleaseBranchProofRefusesAnAbsentExactRef(t *testing.T) {
	root, git := initRepo(t)
	addBareRemote(t, root)
	ctx := t.Context()
	prepared, err := git.HeadSHA(ctx)
	require.NoError(t, err)
	runGit(t, root, "push", "-q", "origin", "HEAD:refs/heads/alias/refs/heads/release")
	err = git.VerifyRemoteBranchContains(ctx, "origin", "release", prepared)
	require.ErrorContains(t, err, "has no advertised commit")
	require.ErrorContains(t, err, "release")
}
