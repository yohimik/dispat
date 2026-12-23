// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// pinnedCaptureProcesses is what one capture of an unchanged checkout costs
// after the capture planning read: the copy of its index is staged and
// written as a tree once, under the snapshot guard, and nothing else runs.
const pinnedCaptureProcesses = 3

// captureAfterPlanning captures the checkout of newPinnedBindingCheckout again,
// with its output root, the way a run does after planning, and answers the
// capture and the git processes it ran.
func captureAfterPlanning(t *testing.T, checkout pinnedBindingCheckout, prior *PinnedRunSources) (*PinnedRunSources, uint64) {
	t.Helper()
	git := &gitx.LocalGitx{Dir: checkout.dir, Log: zerolog.Nop()}
	before := gitx.GitInvocations()
	pinned, err := CapturePinnedRunSources(t.Context(), PinnedSourceCaptureOptions{Sources: checkout.sources,
		OutputRoots:    map[string][]string{checkout.dir: {pinnedBindingTestOutputRoot}},
		OpenRepository: func(string) *gitx.LocalGitx { return git }, Store: git, Log: zerolog.Nop(), Prior: prior})
	require.NoError(t, err)
	t.Cleanup(pinned.Close)
	return pinned, gitx.GitInvocations() - before
}

func TestCaptureAfterPlanningKeepsThePlannedCommitOfAnUnchangedCheckout(t *testing.T) {
	checkout := newPinnedBindingCheckout(t)
	prior := checkout.coordinator.PinnedSources

	pinned, processes := captureAfterPlanning(t, checkout, prior)

	require.Equal(t, prior.Repositories, pinned.Repositories, "the commit planning read is the run's commit")
	require.Equal(t, prior.Trees, pinned.Trees)
	require.Equal(t, uint64(pinnedCaptureProcesses), processes,
		"no second hash of the working state, no second commit, no import into the repository itself")
}

func TestCaptureAfterPlanningGivesAChangedCheckoutACommitOfItsOwn(t *testing.T) {
	checkout := newPinnedBindingCheckout(t)
	prior := checkout.coordinator.PinnedSources
	require.NoError(t, os.WriteFile(filepath.Join(checkout.dir, "input"), []byte("edited while planning\n"), 0o644))

	pinned, _ := captureAfterPlanning(t, checkout, prior)

	require.NotEqual(t, prior.Trees, pinned.Trees, "the change is in the tree a run compares")
	require.NotEqual(t, prior.Repositories[0].Snapshot, pinned.Repositories[0].Snapshot)
	snapshot := pinned.Repositories[0].Snapshot
	require.Equal(t, pinned.Trees[""], runPinnedBindingGit(t, checkout.dir, "rev-parse", snapshot+"^{tree}"))
	require.Equal(t, checkout.sources[0].Head, runPinnedBindingGit(t, checkout.dir, "rev-parse", snapshot+"^"))
	require.Equal(t, "edited while planning", runPinnedBindingGit(t, checkout.dir, "show", snapshot+":input"))
}

// A capture's commit holds exactly the baseline it froze: the edit is in it,
// and the output root's ignored files are not.
func TestPinnedCaptureCommitsItsBaselineTree(t *testing.T) {
	checkout := newPinnedBindingCheckout(t)
	pinned := checkout.coordinator.PinnedSources
	snapshot := pinned.Repositories[0].Snapshot

	require.Equal(t, pinned.snapshots.baselines[checkout.dir].tree, pinned.Trees[""])
	require.Equal(t, pinned.Trees[""], runPinnedBindingGit(t, checkout.dir, "rev-parse", snapshot+"^{tree}"))
	require.Equal(t, "uncommitted edit", runPinnedBindingGit(t, checkout.dir, "show", snapshot+":input"))
}
