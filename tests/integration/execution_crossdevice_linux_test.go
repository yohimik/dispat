// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// This is a Linux mount-boundary regression. A linked worktree's private Git
// index belongs to the original checkout, which need not share a filesystem
// with the linked working tree whose output roots are installed.

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

func TestExecutionLinkedWorktreeInstallsOutputsAcrossFilesystemBoundary(t *testing.T) {
	rig := newExecutionRig(t, func(cfg *models.File) {
		cfg.BuildOutputs = []string{"dist"}
		cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator)
		cfg.Scripts["build"] = models.Script{
			executionRecordingScript + " && mkdir -p dist && printf fresh > dist/from-worker.txt"}
		cfg.Scripts["publish"] = models.Script{
			"test \"$(cat dist/from-worker.txt)\" = fresh && " + executionRecordingScript}
	})
	rig.repo.WriteFile(".gitignore", "dist/\n")
	rig.repo.Commit("chore(core): ignore the transferred build output")
	worktree := addWorktreeOnAnotherFilesystem(t, rig.repo)
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 0)

	res := rig.repo.CommandRootEnv(worktree, rig.env(), "release", "--return-endpoint", rig.returnURL)

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	content, err := os.ReadFile(filepath.Join(worktree, "packages", "core", "dist", "from-worker.txt"))
	require.NoError(t, err)
	assert.Equal(t, "fresh", string(content), "the locally published package reads the worker's output")
	assert.Contains(t, rig.repo.TagList(), "core@0.1.0")
	status := strings.TrimSpace(rig.repo.Git("-C", worktree, "status", "--porcelain"))
	assert.NotContains(t, status, "dispat-outputs-", "staging never enters the working tree or Git index")
	assert.NotContains(t, status, ".dispat-old-", "rollback names never enter Git status")
	files := rig.repo.Git("-C", worktree, "ls-tree", "-r", "--name-only", "core@0.1.0")
	assert.NotContains(t, files, "dispat-outputs-", "staging never reaches a release record")
	requireOnlyLinkedWorktree(t, worktree)
	stopAll(t, []*executionWorker{worker})
}

// TestExecutionRunOutputsMergeAcrossFilesystemBoundary: the sets of a sweep
// are staged together in the checkout's private Git directory. When no file
// can be renamed from there into a linked worktree, each set is staged again
// beside the worktree, and every package's file still arrives.
func TestExecutionRunOutputsMergeAcrossFilesystemBoundary(t *testing.T) {
	rig := newExecutionSweepRig(t, executionCoverageScript, executionSweepOutputs)
	worktree := addWorktreeOnAnotherFilesystem(t, rig.repo)
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)

	res := rig.repo.CommandRootEnv(worktree, rig.env(), "run", "tests", "--since", "all",
		"--return-endpoint", rig.returnURL, "--log-format", "json", "--log-level", "debug")

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	for _, name := range executionSweepPackages {
		content, err := os.ReadFile(filepath.Join(worktree, "coverage", name+".out"))
		require.NoError(t, err)
		assert.Contains(t, string(content), name+" from ")
	}
	_, isStagedBeside := executionLine(res, "output staging moved beside the checkout: the private Git directory cannot rename into it")
	assert.True(t, isStagedBeside, "stdout:\n%s", res.Stdout)
	requireOnlyLinkedWorktree(t, worktree)
	left, err := filepath.Glob(filepath.Join(rig.repo.Root, ".git", "worktrees", "*", "dispat-outputs-*"))
	require.NoError(t, err)
	assert.Empty(t, left, "no staging folder stays in the private Git directory")
	assert.Empty(t, asideLeftoverNames(t, filepath.Join(worktree, "coverage")))
	stopAll(t, workers)
}

// addWorktreeOnAnotherFilesystem links a worktree of the repository on
// /dev/shm, proves that no rename crosses into it, and removes it at the end.
func addWorktreeOnAnotherFilesystem(t *testing.T, repo *harness.Repo) string {
	t.Helper()
	parent, err := os.MkdirTemp("/dev/shm", "dispat-it-worktree-")
	if err != nil {
		t.Skipf("a second writable Linux filesystem is unavailable: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(parent) })
	worktree := filepath.Join(parent, "linked")
	out, err := exec.Command("git", "-C", repo.Root, "worktree", "add", "--detach", worktree, "HEAD").CombinedOutput()
	require.NoError(t, err, "creating a linked worktree on another filesystem: %s", out)
	t.Cleanup(func() {
		out, err := exec.Command("git", "-C", repo.Root, "worktree", "remove", "--force", worktree).CombinedOutput()
		assert.NoError(t, err, "removing linked worktree: %s", out)
	})
	probe := filepath.Join(repo.Root, ".dispat-device-probe")
	require.NoError(t, os.WriteFile(probe, []byte("probe"), 0o600))
	err = os.Rename(probe, filepath.Join(worktree, ".dispat-device-probe"))
	if err == nil {
		t.Fatal("the fixture did not separate the Git index and linked worktree filesystems")
	}
	require.True(t, errors.Is(err, syscall.EXDEV), "the fixture must cross a filesystem: %v", err)
	require.NoError(t, os.Remove(probe))
	return worktree
}

// requireOnlyLinkedWorktree fails when a staging folder was left beside the
// worktree addWorktreeOnAnotherFilesystem made.
func requireOnlyLinkedWorktree(t *testing.T, worktree string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(worktree))
	require.NoError(t, err)
	require.Len(t, entries, 1, "only the linked checkout remains after installation")
	assert.Equal(t, filepath.Base(worktree), entries[0].Name())
}
