// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReleaseBranchProofRejectsUnusablePreparedIdentities(t *testing.T) {
	fixture := newTransportFixture(t)
	const branch = "release"
	runGit(t, fixture.root, "push", "-q", fixture.bare, "HEAD:refs/heads/"+branch)
	blob := strings.TrimSpace(runGit(t, fixture.root, "rev-parse", "HEAD:packages/core/main.txt"))
	absent := strings.Repeat("0", len(fixture.second))

	for _, tc := range []struct {
		name     string
		branch   string
		prepared string
		message  string
	}{
		{name: "invalid branch", branch: "bad..branch", prepared: fixture.second, message: "invalid release branch"},
		{name: "abbreviated commit", branch: branch, prepared: fixture.second[:12], message: "not a full object ID"},
		{name: "absent commit", branch: branch, prepared: absent, message: "object " + absent + " is unavailable"},
		{name: "blob instead of commit", branch: branch, prepared: blob, message: "object " + blob + " has type blob, expected commit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := runGit(t, fixture.root, "show-ref")
			err := fixture.git.VerifyRemoteBranchContains(t.Context(), fixture.bare, tc.branch, tc.prepared)
			require.ErrorContains(t, err, tc.message)
			require.Equal(t, before, runGit(t, fixture.root, "show-ref"))
		})
	}
	require.NoError(t, fixture.git.VerifyRemoteBranchContains(t.Context(), fixture.bare, branch, fixture.second))
}

func TestReleaseBranchProofRequiresAReadableRemoteAndLocalHead(t *testing.T) {
	fixture := newTransportFixture(t)
	const branch = "release"
	const ref = "refs/heads/" + branch
	runGit(t, fixture.root, "push", "-q", fixture.bare, "HEAD:"+ref)
	unreachable := filepath.Join(t.TempDir(), "purged.git")
	err := fixture.git.VerifyRemoteBranchContains(t.Context(), unreachable, branch, fixture.second)
	require.ErrorContains(t, err, "reading "+ref)
	require.ErrorContains(t, err, unreachable)

	unborn := t.TempDir()
	runGit(t, unborn, "init", "-q")
	git := &LocalGitx{Dir: unborn}
	err = git.VerifyRemoteBranchContains(t.Context(), fixture.bare, branch, fixture.second)
	require.ErrorContains(t, err, "local release head is unavailable")
	require.Empty(t, runGit(t, unborn, "for-each-ref"))
	require.NoFileExists(t, filepath.Join(unborn, ".git", "FETCH_HEAD"))
	require.Equal(t, "commit", mustObjectType(t, git, fixture.second), "the exact source commit arrived before the refusal")
}
