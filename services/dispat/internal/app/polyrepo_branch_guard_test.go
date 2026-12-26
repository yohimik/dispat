// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFleetBranchGuardJudgesADetachedCheckoutByItsCommitBranch: every fleet
// checkout of a link or a source is detached, so run.allowBranch reads the
// branch the release is pushed to there, and refuses only a detached checkout
// that names none.
func TestFleetBranchGuardJudgesADetachedCheckoutByItsCommitBranch(t *testing.T) {
	for _, row := range []struct {
		name, branch, want string
	}{
		{name: "an allowed commit.branch", branch: "release/2"},
		{name: "a commit.branch the guard does not allow", branch: "feature", want: `branch "feature" is not allowed to release`},
		{name: "no commit.branch", want: "no commit.branch names the branch it releases to"},
	} {
		t.Run(row.name, func(t *testing.T) {
			w, rel := recordFixture(t, true, false)
			source := w.byName["source"]
			source.repo.Config.Run.AllowBranch = []string{"release/*"}
			source.repo.Commit.Branch = row.branch
			recordGit(t, source.repo.Root, "checkout", "-q", "--detach")

			err := source.checkBranchAllowed(t.Context())
			prepareErr := w.prepare(t.Context(), workspaceCommitPlan(t, w, rel))
			if row.want == "" {
				require.NoError(t, err)
				require.NoError(t, prepareErr, "the late guard in prepare agrees with the preflight")
				return
			}
			require.ErrorContains(t, err, row.want)
			require.ErrorContains(t, prepareErr, row.want)
		})
	}
}

// TestFleetBranchGuardJudgesACheckedOutBranchItself: a checkout on a branch is
// judged by that branch, whatever commit.branch says, as a single repository
// is.
func TestFleetBranchGuardJudgesACheckedOutBranchItself(t *testing.T) {
	w, _ := recordFixture(t, true, false)
	source := w.byName["source"]
	source.repo.Config.Run.AllowBranch = []string{"release/*"}
	source.repo.Commit.Branch = "release/2"
	err := source.checkBranchAllowed(t.Context())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "is not allowed to release")
}
