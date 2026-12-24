// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

func worktreeTestGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, out)
	return strings.TrimSpace(string(out))
}

// TestCheckoutsOfOneProcessPruneOnce: the first removal of a process forgets
// the worktree an interrupted earlier process left behind; every later one
// removes its own worktree, which leaves no record, without a prune.
func TestCheckoutsOfOneProcessPruneOnce(t *testing.T) {
	cache := t.TempDir()
	worktreeTestGit(t, cache, "init", "-q")
	worktreeTestGit(t, cache, "-c", "user.name=unit", "-c", "user.email=unit@dispat.test",
		"commit", "-q", "--allow-empty", "-m", "seed")
	commit := worktreeTestGit(t, cache, "rev-parse", "HEAD")
	// What an interrupted process leaves: a record whose folder is gone.
	stale := filepath.Join(t.TempDir(), "stale")
	worktreeTestGit(t, cache, "worktree", "add", "--detach", stale, commit)
	require.NoError(t, os.RemoveAll(stale))
	git := &gitx.LocalGitx{Dir: cache, Log: zerolog.Nop()}
	var prune worktreePrune
	repositories := []AssignmentRepository{{Name: "root", Path: ".", Snapshot: commit}}
	for index, want := range []uint64{3, 2, 2} {
		checkout := NewCheckout(git, filepath.Join(t.TempDir(), "checkout"), zerolog.Nop())
		checkout.prune = &prune
		before := gitx.GitInvocations()
		require.NoError(t, checkout.Materialize(t.Context(), repositories))
		checkout.Remove(t.Context())
		assert.Equal(t, want, gitx.GitInvocations()-before,
			"checkout %d: add and remove, and a prune only the first time", index)
		assert.NotContains(t, worktreeTestGit(t, cache, "worktree", "list", "--porcelain"), "prunable",
			"no record is left behind")
	}
}

// TestACheckoutAfterAFailedRemovalPrunesAgain: a removal that fails leaves its
// record, and once the task folder is deleted around it that record is
// stale; the next removal of the same process prunes it.
func TestACheckoutAfterAFailedRemovalPrunesAgain(t *testing.T) {
	cache := t.TempDir()
	worktreeTestGit(t, cache, "init", "-q")
	worktreeTestGit(t, cache, "-c", "user.name=unit", "-c", "user.email=unit@dispat.test",
		"commit", "-q", "--allow-empty", "-m", "seed")
	commit := worktreeTestGit(t, cache, "rev-parse", "HEAD")
	git := &gitx.LocalGitx{Dir: cache, Log: zerolog.Nop()}
	var prune worktreePrune
	repositories := []AssignmentRepository{{Name: "root", Path: ".", Snapshot: commit}}
	for index, step := range []struct {
		isRemovalFailed bool
		processes       uint64
		isRecordLeft    bool
	}{
		{processes: 3},
		{isRemovalFailed: true, processes: 2, isRecordLeft: true},
		{processes: 3},
		{processes: 2},
	} {
		root := filepath.Join(t.TempDir(), "checkout")
		checkout := NewCheckout(git, root, zerolog.Nop())
		checkout.prune = &prune
		before := gitx.GitInvocations()
		require.NoError(t, checkout.Materialize(t.Context(), repositories))
		if step.isRemovalFailed {
			// A locked worktree is not removed by one --force.
			worktreeTestGit(t, cache, "worktree", "lock", root)
		}
		isRemoved := checkout.Remove(t.Context()) == nil
		assert.Equal(t, !step.isRemovalFailed, isRemoved, "checkout %d", index)
		if step.isRemovalFailed {
			// The task folder is then deleted around the record it left, and
			// only then is the prune expired.
			worktreeTestGit(t, cache, "worktree", "unlock", root)
			require.NoError(t, os.RemoveAll(root))
			prune.expire()
		}
		assert.Equal(t, step.processes, gitx.GitInvocations()-before, "checkout %d", index)
		listed := worktreeTestGit(t, cache, "worktree", "list", "--porcelain")
		assert.Equal(t, step.isRecordLeft, strings.Contains(listed, "prunable"), "checkout %d: %s", index, listed)
	}
}

// TestAPruneBetweenAFailedRemovalAndItsFolderDeletionDoesNotHideTheRecord:
// another task's prune that runs after a removal failed and before that
// task's folder is deleted still sees the folder and keeps its record; the
// prune is expired only after the deletion, so the next removal forgets it.
func TestAPruneBetweenAFailedRemovalAndItsFolderDeletionDoesNotHideTheRecord(t *testing.T) {
	cache := t.TempDir()
	worktreeTestGit(t, cache, "init", "-q")
	worktreeTestGit(t, cache, "-c", "user.name=unit", "-c", "user.email=unit@dispat.test",
		"commit", "-q", "--allow-empty", "-m", "seed")
	commit := worktreeTestGit(t, cache, "rev-parse", "HEAD")
	git := &gitx.LocalGitx{Dir: cache, Log: zerolog.Nop()}
	worker := &Worker{StateDir: t.TempDir()}
	repositories := []AssignmentRepository{{Name: "root", Path: ".", Snapshot: commit}}
	materialize := func(name string) (*Checkout, string) {
		dir := filepath.Join(worker.StateDir, taskWorkDir, name)
		checkout := NewCheckout(git, filepath.Join(dir, taskCheckoutDir), zerolog.Nop())
		checkout.prune, checkout.owned = &worker.worktreePrune, filepath.Join(worker.StateDir, taskWorkDir)
		require.NoError(t, checkout.Materialize(t.Context(), repositories))
		return checkout, dir
	}
	first, firstDir := materialize("first")
	worker.removeTaskCheckout(t.Context(), first, firstDir, zerolog.Nop())

	failing, failingDir := materialize("failing")
	worktreeTestGit(t, cache, "worktree", "lock", failing.root)
	require.Error(t, failing.Remove(t.Context()))
	other, otherDir := materialize("other")
	worker.removeTaskCheckout(t.Context(), other, otherDir, zerolog.Nop())
	// The failing task's folder goes now, as removeTaskCheckout deletes it.
	worktreeTestGit(t, cache, "worktree", "unlock", failing.root)
	worker.clearTaskDir(failingDir, zerolog.Nop())
	worker.worktreePrune.expire()

	last, lastDir := materialize("last")
	worker.removeTaskCheckout(t.Context(), last, lastDir, zerolog.Nop())
	listed := worktreeTestGit(t, cache, "worktree", "list", "--porcelain")
	assert.NotContains(t, listed, "prunable", "the failed removal's record is forgotten")
}

// TestACheckoutIsMadeAgainWhereARemovalLeftOnlyTheGitFile: a removal whose
// turn is refused after the pre-delete leaves the folder holding only its
// .git file, with its record. Once the task folder is deleted around it, by
// the failed removal's cleanup or by the start of a new process, a checkout
// made again at that folder is added, and the record is then current.
func TestACheckoutIsMadeAgainWhereARemovalLeftOnlyTheGitFile(t *testing.T) {
	cache := t.TempDir()
	worktreeTestGit(t, cache, "init", "-q")
	worktreeTestGit(t, cache, "-c", "user.name=unit", "-c", "user.email=unit@dispat.test",
		"commit", "-q", "--allow-empty", "-m", "seed")
	commit := worktreeTestGit(t, cache, "rev-parse", "HEAD")
	git := &gitx.LocalGitx{Dir: cache, Log: zerolog.Nop()}
	stateDir := t.TempDir()
	repositories := []AssignmentRepository{{Name: "root", Path: ".", Snapshot: commit}}
	materialize := func(worker *Worker, name string) (*Checkout, string, error) {
		dir := filepath.Join(stateDir, taskWorkDir, name)
		checkout := worker.newTaskCheckout(dir, zerolog.Nop())
		return checkout, dir, checkout.Materialize(t.Context(), repositories)
	}
	// leaveOnlyTheGitFile leaves what a refused removal leaves, and then
	// deletes the task folder around it.
	leaveOnlyTheGitFile := func(checkout *Checkout, dir string) {
		require.NoError(t, os.WriteFile(filepath.Join(checkout.root, "built"), []byte("built"), 0o644))
		entries, err := os.ReadDir(checkout.root)
		require.NoError(t, err)
		for _, each := range entries {
			if each.Name() != ".git" {
				require.NoError(t, os.RemoveAll(filepath.Join(checkout.root, each.Name())))
			}
		}
		require.NoError(t, os.RemoveAll(dir))
	}
	for name, isNewProcess := range map[string]bool{"the same process": false, "a new process": true} {
		t.Run(name, func(t *testing.T) {
			worker := &Worker{StateDir: stateDir, Cache: git}
			first, firstDir, err := materialize(worker, "first")
			require.NoError(t, err)
			worker.removeTaskCheckout(t.Context(), first, firstDir, zerolog.Nop())
			checkout, dir, err := materialize(worker, "task")
			require.NoError(t, err)
			leaveOnlyTheGitFile(checkout, dir)
			require.Contains(t, worktreeTestGit(t, cache, "worktree", "list", "--porcelain"), "prunable")
			if isNewProcess {
				worker = &Worker{StateDir: stateDir, Cache: git}
			} else {
				worker.worktreePrune.expire()
			}
			again, dir, err := materialize(worker, "task")
			require.NoError(t, err, "the checkout is made again at the same folder")
			require.NoFileExists(t, filepath.Join(again.root, "built"))
			worker.removeTaskCheckout(t.Context(), again, dir, zerolog.Nop())
			assert.NotContains(t, worktreeTestGit(t, cache, "worktree", "list", "--porcelain"), "prunable")
			assert.Equal(t, 1, checkoutAheadTestWorktrees(t, git))
		})
	}
}

// TestAnAddKilledMidwayLeavesNoRecordBehind: a `git worktree add` killed
// while it wrote its record leaves it locked, which `git worktree prune`
// keeps for good. The prune of a task checkout forgets such a record when its
// folder is one of the node's own task folders and is gone; a locked record
// of a folder elsewhere is left alone.
func TestAnAddKilledMidwayLeavesNoRecordBehind(t *testing.T) {
	cache := t.TempDir()
	worktreeTestGit(t, cache, "init", "-q")
	worktreeTestGit(t, cache, "-c", "user.name=unit", "-c", "user.email=unit@dispat.test",
		"commit", "-q", "--allow-empty", "-m", "seed")
	commit := worktreeTestGit(t, cache, "rev-parse", "HEAD")
	git := &gitx.LocalGitx{Dir: cache, Log: zerolog.Nop()}
	worker := &Worker{StateDir: t.TempDir()}
	owned := filepath.Join(worker.StateDir, taskWorkDir)
	// What a killed add leaves: a record locked "initializing" whose folder
	// the next start of the node deleted with the task folders.
	killed := filepath.Join(owned, "killed", taskCheckoutDir)
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	for _, folder := range []string{killed, elsewhere} {
		worktreeTestGit(t, cache, "worktree", "add", "--detach", folder, commit)
		worktreeTestGit(t, cache, "worktree", "lock", "--reason", "initializing", folder)
		require.NoError(t, os.RemoveAll(folder))
	}
	worktreeTestGit(t, cache, "worktree", "prune")
	require.Equal(t, 3, checkoutAheadTestWorktrees(t, git), "git's own prune keeps a locked record")

	dir := filepath.Join(owned, "task")
	checkout := NewCheckout(git, filepath.Join(dir, taskCheckoutDir), zerolog.Nop())
	checkout.prune, checkout.owned = &worker.worktreePrune, owned
	require.NoError(t, checkout.Materialize(t.Context(), []AssignmentRepository{{Name: "root", Path: ".", Snapshot: commit}}))
	worker.removeTaskCheckout(t.Context(), checkout, dir, zerolog.Nop())

	listed := worktreeTestGit(t, cache, "worktree", "list", "--porcelain")
	assert.NotContains(t, listed, killed, "the killed add's record in a task folder is forgotten")
	assert.Contains(t, listed, elsewhere, "a locked record of a folder elsewhere is left alone")
}
