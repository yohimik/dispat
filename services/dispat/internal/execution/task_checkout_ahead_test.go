// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

func checkoutAheadTestWorktrees(t *testing.T, git *gitx.LocalGitx) int {
	t.Helper()
	out, err := exec.Command("git", "-C", git.Dir, "worktree", "list", "--porcelain").CombinedOutput()
	require.NoError(t, err, "%s", out)
	return strings.Count(string(out), "worktree ")
}

// runnableCheckoutAheadAssignment gives the fixture's assignment a frame and
// one repository at a snapshot the node's store holds.
func runnableCheckoutAheadAssignment(t *testing.T, fixture workerPickupFixture) Assignment {
	t.Helper()
	plumbing := gitx.NewPlumbing(fixture.worker.Cache)
	blob := plumbing.HashObject(t.Context(), strings.NewReader("source\n"))
	tree := plumbing.MakeTree(t.Context(), []gitx.TreeEntry{{Mode: gitx.TreeModeFile, Type: "blob", OID: blob, Name: "main.txt"}})
	snapshot := plumbing.CommitTree(t.Context(), tree, nil, KindSnapshot)
	require.NoError(t, plumbing.Err())
	assignment := fixture.assignment
	assignment.Repositories = []AssignmentRepository{{Name: "root", Path: ".", Snapshot: snapshot}}
	assignment.Package = &AssignmentPackage{Name: "core", Repository: "root"}
	assignment.Frame = &AssignmentFrame{Commands: []string{"true"}}
	return assignment
}

// TestCheckoutAheadIsTheAttemptsCheckoutAtItsSnapshots: a checkout
// materialized ahead sits in the attempt's own task folder with every
// repository detached at the snapshot the assignment names, and discarding
// it leaves no folder and no worktree record.
func TestCheckoutAheadIsTheAttemptsCheckoutAtItsSnapshots(t *testing.T) {
	fixture := newWorkerPickupFixture(t)
	assignment := runnableCheckoutAheadAssignment(t, fixture)
	worktrees := checkoutAheadTestWorktrees(t, fixture.worker.Cache)
	ahead := fixture.worker.materializeAhead(t.Context(), assignment, zerolog.Nop())
	require.NotNil(t, ahead)
	checkout, isMade, err := ahead.wait(ahead.dir)
	require.NoError(t, err)
	require.True(t, isMade)
	require.Equal(t, filepath.Join(fixture.worker.StateDir, taskWorkDir,
		formatTaskFolder(assignment.Run, assignment.Task, assignment.Attempt), taskCheckoutDir), checkout.root)
	for _, repository := range assignment.Repositories {
		out, err := exec.Command("git", "-C", checkout.Dir(repository.Path), "rev-parse", "HEAD").CombinedOutput()
		require.NoError(t, err, "%s", out)
		require.Equal(t, repository.Snapshot, strings.TrimSpace(string(out)))
	}
	require.Equal(t, worktrees+len(assignment.Repositories), checkoutAheadTestWorktrees(t, fixture.worker.Cache))
	body, err := os.ReadFile(filepath.Join(checkout.root, "main.txt"))
	require.NoError(t, err)
	require.Equal(t, "source\n", string(body))

	fixture.worker.discardAhead(t.Context(), ahead, zerolog.Nop())
	_, err = os.Stat(ahead.dir)
	require.ErrorIs(t, err, os.ErrNotExist)
	require.Equal(t, worktrees, checkoutAheadTestWorktrees(t, fixture.worker.Cache))
}

// TestAClaimThatDoesNotStartRemovesItsCheckoutAhead: a claim whose branch
// moved past it while its pending ref was published starts no command, and
// the checkout materialized beside that publication is removed again.
func TestAClaimThatDoesNotStartRemovesItsCheckoutAhead(t *testing.T) {
	fixture := newWorkerPickupFixture(t)
	moved, err := fixture.remote.mailbox.commitMessage(t.Context(), MessageCancel,
		[]byte(`{"moved":true}`), []string{fixture.task.claimed}, nil)
	require.NoError(t, err)
	require.NoError(t, fixture.remote.git.PushAdvance(t.Context(), fixture.remote.endpoint, moved,
		fixture.task.tip.Branch, fixture.task.claimed))
	fixture.worker.Seen = nil
	assignment := runnableCheckoutAheadAssignment(t, fixture)
	worktrees := checkoutAheadTestWorktrees(t, fixture.worker.Cache)
	var logged strings.Builder
	fixture.worker.Log = zerolog.New(zerolog.SyncWriter(&logged)).Level(zerolog.DebugLevel)
	started, _, _ := fixture.worker.startReturnedClaim(returnedClaimStart{
		LookupContext: t.Context(), TaskContext: t.Context(), Tip: fixture.task.tip,
		Assignment: assignment, ClaimOID: fixture.task.claimed,
		Held:         []NodeSlotLease{fixture.task.slotLease},
		VerifiedHead: gitx.RemoteHead{Name: fixture.task.tip.Branch, OID: fixture.task.claimed}})
	require.False(t, started)
	require.Contains(t, logged.String(), checkoutAheadDiscardedMessage, "a checkout was materialized ahead")
	_, err = os.Stat(filepath.Join(fixture.worker.StateDir, taskWorkDir, formatTaskFolder(
		fixture.assignment.Run, fixture.assignment.Task, fixture.assignment.Attempt)))
	require.ErrorIs(t, err, os.ErrNotExist, "the task folder is removed")
	require.Equal(t, worktrees, checkoutAheadTestWorktrees(t, fixture.worker.Cache), "no worktree is left")
}

// TestATaskRunsInItsCheckoutAhead: a started task waits for the checkout
// materialized ahead and runs in it; a second materialization at the same
// folder would fail the task.
func TestATaskRunsInItsCheckoutAhead(t *testing.T) {
	fixture := newWorkerPickupFixture(t)
	assignment := runnableCheckoutAheadAssignment(t, fixture)
	assignment.Frame = &AssignmentFrame{Commands: []string{"test -f main.txt"}}
	worktrees := checkoutAheadTestWorktrees(t, fixture.worker.Cache)
	task := &claimedTask{assignment: assignment, tip: fixture.task.tip, claimed: fixture.task.claimed,
		stop: func() {}, ahead: fixture.worker.materializeAhead(t.Context(), assignment, zerolog.Nop())}
	outcome := fixture.worker.runTask(t.Context(), task, zerolog.Nop())
	require.Equal(t, StatusSucceeded, outcome.status, "%+v", outcome)
	require.NotEqual(t, worktrees, checkoutAheadTestWorktrees(t, fixture.worker.Cache), "the checkout outlives the frame")
	outcome.releaseCheckout()
	require.Equal(t, worktrees, checkoutAheadTestWorktrees(t, fixture.worker.Cache), "the checkout is removed when released")
}

// checkoutAheadTestHook writes an executable hook named name into folder.
func checkoutAheadTestHook(t *testing.T, folder, name string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(folder, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(folder, name), []byte("#!/bin/sh\nexit 0\n"), 0o755))
}

// checkoutAheadTestGitDir is the folder git keeps the cache's own files in.
func checkoutAheadTestGitDir(t *testing.T, git *gitx.LocalGitx) string {
	t.Helper()
	out, err := exec.Command("git", "-C", git.Dir, "rev-parse", "--absolute-git-dir").CombinedOutput()
	require.NoError(t, err, "%s", out)
	return strings.TrimSpace(string(out))
}

// TestACheckoutThatCouldRunConfiguredCodeIsNotMadeAhead: where adding a
// worktree of the node's cache could run a program its configuration names
// (a post-checkout or reference-transaction hook, in the hooks folder or
// core.hooksPath, a smudge or long-running filter driver, a file-system
// monitor), nothing is materialized before the claim is confirmed: the start
// materializes the checkout as it always did, and the task still runs.
func TestACheckoutThatCouldRunConfiguredCodeIsNotMadeAhead(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the hook fixtures are shell scripts")
	}
	for name, configure := range map[string]func(t *testing.T, git *gitx.LocalGitx){
		"post-checkout hook": func(t *testing.T, git *gitx.LocalGitx) {
			checkoutAheadTestHook(t, filepath.Join(checkoutAheadTestGitDir(t, git), "hooks"), "post-checkout")
		},
		"reference-transaction hook": func(t *testing.T, git *gitx.LocalGitx) {
			checkoutAheadTestHook(t, filepath.Join(checkoutAheadTestGitDir(t, git), "hooks"), "reference-transaction")
		},
		"hook in core.hooksPath": func(t *testing.T, git *gitx.LocalGitx) {
			hooks := t.TempDir()
			checkoutAheadTestHook(t, hooks, "post-checkout")
			worktreeTestGit(t, git.Dir, "config", "core.hooksPath", hooks)
		},
		"long-running filter driver": func(t *testing.T, git *gitx.LocalGitx) {
			worktreeTestGit(t, git.Dir, "config", "filter.lfs.process", "git-lfs filter-process")
		},
		"smudge filter driver": func(t *testing.T, git *gitx.LocalGitx) {
			worktreeTestGit(t, git.Dir, "config", "filter.crypt.smudge", "cat")
		},
		"file-system monitor": func(t *testing.T, git *gitx.LocalGitx) {
			worktreeTestGit(t, git.Dir, "config", "core.fsmonitor", "true")
		},
	} {
		t.Run(name, func(t *testing.T) {
			fixture := newWorkerPickupFixture(t)
			assignment := runnableCheckoutAheadAssignment(t, fixture)
			assignment.Frame = &AssignmentFrame{Commands: []string{"test -f main.txt"}}
			configure(t, fixture.worker.Cache)
			worktrees := checkoutAheadTestWorktrees(t, fixture.worker.Cache)
			var logged strings.Builder
			log := zerolog.New(zerolog.SyncWriter(&logged)).Level(zerolog.DebugLevel)
			ahead := fixture.worker.materializeAhead(t.Context(), assignment, log)
			require.NotNil(t, ahead)
			checkout, isMade, err := ahead.wait(ahead.dir)
			require.NoError(t, err)
			require.False(t, isMade)
			require.Nil(t, checkout)
			require.Contains(t, logged.String(), checkoutAheadDeclinedMessage)
			require.Equal(t, worktrees, checkoutAheadTestWorktrees(t, fixture.worker.Cache), "nothing was added ahead")
			_, err = os.Stat(ahead.dir)
			require.ErrorIs(t, err, os.ErrNotExist, "no task folder was made ahead")

			task := &claimedTask{assignment: assignment, tip: fixture.task.tip, claimed: fixture.task.claimed,
				stop: func() {}, ahead: ahead}
			outcome := fixture.worker.runTask(t.Context(), task, zerolog.Nop())
			require.Equal(t, StatusSucceeded, outcome.status, "%+v", outcome)
			outcome.releaseCheckout()
			require.Equal(t, worktrees, checkoutAheadTestWorktrees(t, fixture.worker.Cache))
		})
	}
}

// TestAHookGitWouldNotRunDoesNotHoldTheCheckoutBack: a hook file git would
// not execute is no reason to wait.
func TestAHookGitWouldNotRunDoesNotHoldTheCheckoutBack(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no executable bit")
	}
	fixture := newWorkerPickupFixture(t)
	assignment := runnableCheckoutAheadAssignment(t, fixture)
	hooks := filepath.Join(checkoutAheadTestGitDir(t, fixture.worker.Cache), "hooks")
	require.NoError(t, os.MkdirAll(hooks, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(hooks, "post-checkout"), []byte("#!/bin/sh\n"), 0o644))
	ahead := fixture.worker.materializeAhead(t.Context(), assignment, zerolog.Nop())
	_, isMade, err := ahead.wait(ahead.dir)
	require.NoError(t, err)
	require.True(t, isMade)
	fixture.worker.discardAhead(t.Context(), ahead, zerolog.Nop())
}

// TestAClaimThatIsLostOrCancelledRemovesItsCheckoutAhead: a claim whose
// pending ref cannot be published, or whose lookup is cancelled, starts no
// command, and the checkout materialized beside it is removed with its
// worktree record.
func TestAClaimThatIsLostOrCancelledRemovesItsCheckoutAhead(t *testing.T) {
	for name, prepare := range map[string]func(t *testing.T, fixture workerPickupFixture) context.Context{
		"mailbox lost": func(t *testing.T, fixture workerPickupFixture) context.Context {
			require.NoError(t, os.Rename(fixture.remote.endpoint, fixture.remote.endpoint+".gone"))
			return t.Context()
		},
		"lookup cancelled": func(t *testing.T, _ workerPickupFixture) context.Context {
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			return ctx
		},
	} {
		t.Run(name, func(t *testing.T) {
			fixture := newWorkerPickupFixture(t)
			fixture.worker.Seen = nil
			assignment := runnableCheckoutAheadAssignment(t, fixture)
			worktrees := checkoutAheadTestWorktrees(t, fixture.worker.Cache)
			var logged strings.Builder
			fixture.worker.Log = zerolog.New(zerolog.SyncWriter(&logged)).Level(zerolog.DebugLevel)
			lookup := prepare(t, fixture)
			started, _, err := fixture.worker.startReturnedClaim(returnedClaimStart{
				LookupContext: lookup, TaskContext: t.Context(), Tip: fixture.task.tip,
				Assignment: assignment, ClaimOID: fixture.task.claimed,
				Held:         []NodeSlotLease{fixture.task.slotLease},
				VerifiedHead: gitx.RemoteHead{Name: fixture.task.tip.Branch, OID: fixture.task.claimed}})
			require.Error(t, err)
			require.False(t, started)
			require.Contains(t, logged.String(), checkoutAheadDiscardedMessage, "a checkout was materialized ahead")
			_, err = os.Stat(filepath.Join(fixture.worker.StateDir, taskWorkDir, formatTaskFolder(
				assignment.Run, assignment.Task, assignment.Attempt)))
			require.ErrorIs(t, err, os.ErrNotExist, "the task folder is removed")
			require.Equal(t, worktrees, checkoutAheadTestWorktrees(t, fixture.worker.Cache), "no worktree is left")
			out, err := exec.Command("git", "-C", fixture.worker.Cache.Dir, "worktree", "list", "--porcelain").CombinedOutput()
			require.NoError(t, err, "%s", out)
			require.NotContains(t, string(out), "prunable", "no record is left")
		})
	}
}

// TestATaskCheckoutIsRemovedAfterItsResultIsSent: the checkout and folder of a
// finished task are still on disk while its Result is submitted, nothing of
// the Result being read from them, and are gone once the task is answered.
func TestATaskCheckoutIsRemovedAfterItsResultIsSent(t *testing.T) {
	fixture := newWorkerPickupFixture(t)
	assignment := runnableCheckoutAheadAssignment(t, fixture)
	worktrees := checkoutAheadTestWorktrees(t, fixture.worker.Cache)
	dir := filepath.Join(fixture.worker.StateDir, taskWorkDir,
		formatTaskFolder(assignment.Run, assignment.Task, assignment.Attempt))
	binding := fixture.claim.ChoreographyRunBinding
	submitted := 0
	fake := &fakeWorkerReturn{result: func(p ChoreographyResultProposal, _ io.ReadSeeker) (ChoreographyReceipt, error) {
		submitted++
		_, err := os.Stat(dir)
		require.NoError(t, err, "the task folder is still there while the Result is sent")
		require.NotEqual(t, worktrees, checkoutAheadTestWorktrees(t, fixture.worker.Cache))
		query, err := FormatResultReceiptQuery(p)
		require.NoError(t, err)
		return testReturnReceipt(choreographyResultKind, binding, p.Task, p.Attempt,
			p.Node, p.Branch, p.ProposalID, query.ProposalDigest, "result-oid"), nil
	}}
	bootstrap, err := fixture.remote.mailbox.ReadChoreographyBootstrap(t.Context(), assignment.BootstrapOID,
		workerPickupTestDocumentLimit, workerPickupTestDocumentLimit)
	require.NoError(t, err)
	// The receipt below settles nothing, so the report ends in an error after
	// the Result was sent; the checkout goes whatever the reply was.
	fixture.worker.Log = zerolog.Nop()
	fixture.worker.Report.Limits.MaxPackBytes = workerPickupTestDocumentLimit
	assignment.Limits.MaxPackBytes = workerPickupTestDocumentLimit
	fixture.worker.returnChannels = map[string]*workerReturnChannel{binding.Run: {binding: binding,
		bootstrapOID: assignment.BootstrapOID, bootstrap: &bootstrap, client: fake}}
	task := &claimedTask{assignment: assignment, tip: fixture.task.tip, claimed: fixture.task.claimed,
		slotLease: fixture.task.slotLease, stop: func() {}}
	_, err = fixture.worker.ensurePickupPending(t.Context(), task)
	require.NoError(t, err)

	fixture.worker.answerTask(t.Context(), t.Context(), task)

	require.Equal(t, 1, submitted, "the Result was sent")
	_, err = os.Stat(dir)
	require.ErrorIs(t, err, os.ErrNotExist, "the task folder is removed after the Result")
	require.Equal(t, worktrees, checkoutAheadTestWorktrees(t, fixture.worker.Cache))
}
