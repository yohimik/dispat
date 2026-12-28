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

func TestRemoteBranchAncestryRefusalPreservesTrackingRefs(t *testing.T) {
	writer, _ := initRepo(t)
	bare := addBareRemote(t, writer)
	const branch = "release"
	const releaseRef = "refs/heads/" + branch
	runGit(t, writer, "push", "-q", "origin", "HEAD:"+releaseRef)

	checkouts := []struct {
		name   string
		remote string
		path   string
	}{
		{name: "configured remote", remote: "origin", path: filepath.Join(t.TempDir(), "alias")},
		{name: "bare path", remote: bare, path: filepath.Join(t.TempDir(), "path")},
	}
	for _, checkout := range checkouts {
		runGit(t, writer, "clone", "-q", "--branch", branch, bare, checkout.path)
		runGit(t, checkout.path, "fetch", "-q", "origin", releaseRef)
		runGit(t, checkout.path, "-c", "user.name=Reviewer", "-c", "user.email=reviewer@example.invalid",
			"commit", "-q", "--allow-empty", "-m", "prepared release")
	}
	runGit(t, writer, "commit", "-q", "--allow-empty", "-m", "unrelated release")
	runGit(t, writer, "push", "-q", "origin", "HEAD:"+releaseRef)
	remoteTip := strings.TrimSpace(runGit(t, writer, "rev-parse", "HEAD"))

	for _, checkout := range checkouts {
		t.Run(checkout.name, func(t *testing.T) {
			git := &LocalGitx{Dir: checkout.path}
			beforeRefs := runGit(t, checkout.path, "show-ref")
			beforeHead, err := git.HeadSHA(t.Context())
			require.NoError(t, err)
			fetchHead := filepath.Join(checkout.path, ".git", "FETCH_HEAD")
			beforeFetchHead, err := os.ReadFile(fetchHead)
			require.NoError(t, err)
			tracking := runGit(t, checkout.path, "rev-parse", "refs/remotes/origin/"+branch)
			require.NotEqual(t, remoteTip, strings.TrimSpace(tracking), "fixture has a stale tracking tip")

			err = git.VerifyRemoteBranchContains(t.Context(), checkout.remote, branch, beforeHead)

			require.ErrorContains(t, err, "does not contain prepared head")
			require.ErrorContains(t, err, remoteTip)
			require.Equal(t, beforeRefs, runGit(t, checkout.path, "show-ref"), "all refs survive ancestry refusal")
			afterHead, err := git.HeadSHA(t.Context())
			require.NoError(t, err)
			require.Equal(t, beforeHead, afterHead)
			afterFetchHead, err := os.ReadFile(fetchHead)
			require.NoError(t, err)
			require.Equal(t, beforeFetchHead, afterFetchHead)
		})
	}
}
