// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// taskCheckoutAheadTestGuard bounds a wait that a broken order would make
// endless; no outcome is decided by it running out on a correct one.
const taskCheckoutAheadTestGuard = 30 * time.Second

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

	fixture.worker.discardAhead(t.Context(), ahead)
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
	fixture.worker.running.Wait()
	require.Contains(t, logged.String(), checkoutAheadDiscardedMessage, "a checkout was materialized ahead")
	_, err = os.Stat(filepath.Join(fixture.worker.StateDir, taskWorkDir, formatTaskFolder(
		fixture.assignment.Run, fixture.assignment.Task, fixture.assignment.Attempt)))
	require.ErrorIs(t, err, os.ErrNotExist, "the task folder is removed")
	require.Equal(t, worktrees, checkoutAheadTestWorktrees(t, fixture.worker.Cache), "no worktree is left")
}

// TestAClaimThatDoesNotStartLeavesItsCheckoutsRemovalBehind: a claim that
// starts no command answers at once while its checkout ahead is still being
// removed, here held back by a git that waits, so the poll goroutine never
// waits for a removal that waits for the cache's worktree turn; the checkout
// is removed once git goes on, and the node waits for it before it stops.
func TestAClaimThatDoesNotStartLeavesItsCheckoutsRemovalBehind(t *testing.T) {
	marker := holdWorktreeRemovals(t)
	fixture := newWorkerPickupFixture(t)
	moved, err := fixture.remote.mailbox.commitMessage(t.Context(), MessageCancel,
		[]byte(`{"moved":true}`), []string{fixture.task.claimed}, nil)
	require.NoError(t, err)
	require.NoError(t, fixture.remote.git.PushAdvance(t.Context(), fixture.remote.endpoint, moved,
		fixture.task.tip.Branch, fixture.task.claimed))
	fixture.worker.Seen = nil
	assignment := runnableCheckoutAheadAssignment(t, fixture)
	worktrees := checkoutAheadTestWorktrees(t, fixture.worker.Cache)
	dir := filepath.Join(fixture.worker.StateDir, taskWorkDir,
		formatTaskFolder(assignment.Run, assignment.Task, assignment.Attempt))
	answered := make(chan bool, 1)
	go func() {
		started, _, _ := fixture.worker.startReturnedClaim(returnedClaimStart{
			LookupContext: t.Context(), TaskContext: t.Context(), Tip: fixture.task.tip,
			Assignment: assignment, ClaimOID: fixture.task.claimed,
			Held:         []NodeSlotLease{fixture.task.slotLease},
			VerifiedHead: gitx.RemoteHead{Name: fixture.task.tip.Branch, OID: fixture.task.claimed}})
		answered <- started
	}()
	select {
	case started := <-answered:
		require.False(t, started)
	case <-time.After(checkoutAheadAnswerBound):
		require.FailNow(t, "the claim waited for its checkout's removal")
	}
	awaitHeldRemoval(t, marker)
	require.DirExists(t, dir, "the removal is still held back")
	require.NoError(t, os.WriteFile(marker, nil, 0o600))
	require.NoError(t, fixture.worker.waitDiscarded(t.Context(), dir))
	require.NoDirExists(t, dir, "the task folder is removed")
	require.Equal(t, worktrees, checkoutAheadTestWorktrees(t, fixture.worker.Cache), "no worktree is left")
}

// TestALaterCheckoutOfTheFolderWaitsForItsRemovalAside: a claim that did not
// start leaves its checkout's removal behind, held back here by a git that
// waits; a later checkout of the same attempt folder does not add its
// worktree while that removal runs, and is made once the removal ended.
func TestALaterCheckoutOfTheFolderWaitsForItsRemovalAside(t *testing.T) {
	marker := holdWorktreeRemovals(t)
	fixture := newWorkerPickupFixture(t)
	moved, err := fixture.remote.mailbox.commitMessage(t.Context(), MessageCancel,
		[]byte(`{"moved":true}`), []string{fixture.task.claimed}, nil)
	require.NoError(t, err)
	require.NoError(t, fixture.remote.git.PushAdvance(t.Context(), fixture.remote.endpoint, moved,
		fixture.task.tip.Branch, fixture.task.claimed))
	fixture.worker.Seen = nil
	assignment := runnableCheckoutAheadAssignment(t, fixture)
	worktrees := checkoutAheadTestWorktrees(t, fixture.worker.Cache)
	dir := filepath.Join(fixture.worker.StateDir, taskWorkDir,
		formatTaskFolder(assignment.Run, assignment.Task, assignment.Attempt))
	started, _, _ := fixture.worker.startReturnedClaim(returnedClaimStart{
		LookupContext: t.Context(), TaskContext: t.Context(), Tip: fixture.task.tip,
		Assignment: assignment, ClaimOID: fixture.task.claimed,
		Held:         []NodeSlotLease{fixture.task.slotLease},
		VerifiedHead: gitx.RemoteHead{Name: fixture.task.tip.Branch, OID: fixture.task.claimed}})
	require.False(t, started)
	awaitHeldRemoval(t, marker)
	require.DirExists(t, dir, "the removal aside is held back")
	later := fixture.worker.materializeAhead(t.Context(), assignment, zerolog.Nop())
	require.NotNil(t, later)
	select {
	case <-later.done:
		require.FailNow(t, "the later checkout did not wait for the removal aside", "%v", later.err)
	case <-time.After(500 * time.Millisecond):
	}
	require.NoError(t, os.WriteFile(marker, nil, 0o600))
	checkout, isMade, err := later.wait(dir)
	require.NoError(t, err, "the later checkout is made once the removal ended")
	require.True(t, isMade)
	require.FileExists(t, filepath.Join(checkout.root, "main.txt"))
	fixture.worker.discardAhead(t.Context(), later)
	fixture.worker.running.Wait()
	require.NoDirExists(t, dir)
	require.Equal(t, worktrees, checkoutAheadTestWorktrees(t, fixture.worker.Cache))
}

// TestACheckoutWhoseContextEndsWhileItWaitsForARemovalAsideMakesNothing: a
// later checkout of a folder whose removal aside hangs stops waiting once its
// context ends, makes nothing and leaves the folder to the start, and a start
// stops waiting for that removal on its own context; the removal then ends
// as it would have.
func TestACheckoutWhoseContextEndsWhileItWaitsForARemovalAsideMakesNothing(t *testing.T) {
	marker := holdWorktreeRemovals(t)
	t.Cleanup(func() { _ = os.WriteFile(marker, nil, 0o600) })
	fixture := newWorkerPickupFixture(t)
	moved, err := fixture.remote.mailbox.commitMessage(t.Context(), MessageCancel,
		[]byte(`{"moved":true}`), []string{fixture.task.claimed}, nil)
	require.NoError(t, err)
	require.NoError(t, fixture.remote.git.PushAdvance(t.Context(), fixture.remote.endpoint, moved,
		fixture.task.tip.Branch, fixture.task.claimed))
	fixture.worker.Seen = nil
	assignment := runnableCheckoutAheadAssignment(t, fixture)
	worktrees := checkoutAheadTestWorktrees(t, fixture.worker.Cache)
	dir := filepath.Join(fixture.worker.StateDir, taskWorkDir,
		formatTaskFolder(assignment.Run, assignment.Task, assignment.Attempt))
	started, _, _ := fixture.worker.startReturnedClaim(returnedClaimStart{
		LookupContext: t.Context(), TaskContext: t.Context(), Tip: fixture.task.tip,
		Assignment: assignment, ClaimOID: fixture.task.claimed,
		Held:         []NodeSlotLease{fixture.task.slotLease},
		VerifiedHead: gitx.RemoteHead{Name: fixture.task.tip.Branch, OID: fixture.task.claimed}})
	require.False(t, started)
	awaitHeldRemoval(t, marker)
	require.DirExists(t, dir, "the removal aside is held back")
	ctx, cancel := context.WithCancel(t.Context())
	later := fixture.worker.materializeAhead(ctx, assignment, zerolog.Nop())
	require.NotNil(t, later)
	cancel()
	select {
	case <-later.done:
	case <-time.After(checkoutAheadAnswerBound):
		require.FailNow(t, "the later checkout waited for the removal aside past its context")
	}
	_, isMade, err := later.wait(dir)
	require.NoError(t, err)
	require.False(t, isMade, "nothing was made: the start makes it")
	require.ErrorIs(t, fixture.worker.waitDiscarded(ctx, dir), context.Canceled)
	require.DirExists(t, dir, "the removal aside still runs")
	require.NoError(t, os.WriteFile(marker, nil, 0o600))
	require.NoError(t, fixture.worker.waitDiscarded(t.Context(), dir))
	fixture.worker.running.Wait()
	require.NoDirExists(t, dir)
	require.Equal(t, worktrees, checkoutAheadTestWorktrees(t, fixture.worker.Cache))
}

// TestAWaitWithNothingDiscardedGoesOnUnderAnEndedContext: a folder nothing is
// discarded at lets its checkout go on even when its context already ended,
// every time, so that the checkout says itself why it stopped; a discard still
// running is not waited for past the context.
func TestAWaitWithNothingDiscardedGoesOnUnderAnEndedContext(t *testing.T) {
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	for range awaitDiscardTestRounds {
		require.NoError(t, awaitDiscard(ended, closedDiscard))
	}
	require.ErrorIs(t, awaitDiscard(ended, make(chan struct{})), context.Canceled)
}

// awaitDiscardTestRounds is how many times the closed-channel order is tried:
// a select that picked at random would fail one of them.
const awaitDiscardTestRounds = 200

// checkoutAheadAnswerBound is how long a test waits for an answer that does
// not depend on what it holds back: well within the hold, so that a change
// that makes the answer wait for it fails in seconds.
const checkoutAheadAnswerBound = 3 * time.Second

// checkoutAheadRemovalHold is how long holdWorktreeRemovals holds a
// worktree removal back at most.
const checkoutAheadRemovalHold = 20 * time.Second

// holdWorktreeRemovals puts a git first on PATH whose `worktree remove` waits
// until the file it answers exists, checkoutAheadRemovalHold at most.
func holdWorktreeRemovals(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the git that waits is a POSIX script")
	}
	realGit, err := exec.LookPath("git")
	require.NoError(t, err)
	directory := t.TempDir()
	marker := filepath.Join(directory, "go-on")
	script := fmt.Sprintf(`#!/bin/sh
case " $* " in
*" worktree remove "*)
	: > %q
	tries=0
	while [ ! -e %q ] && [ $tries -lt %d ]; do sleep 0.01; tries=$((tries+1)); done ;;
esac
exec %q "$@"
`, formatHeldRemoval(marker), marker, int(checkoutAheadRemovalHold/(10*time.Millisecond)), realGit)
	require.NoError(t, os.WriteFile(filepath.Join(directory, "git"), []byte(script), 0o755))
	t.Setenv("PATH", directory+string(os.PathListSeparator)+os.Getenv("PATH"))
	return marker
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

// checkoutAheadTestProgram is a shell program that appends its own path to
// marker when anything runs it.
func checkoutAheadTestProgram(marker string) []byte {
	return []byte("#!/bin/sh\necho \"$0\" >>" + marker + "\n")
}

// checkoutAheadTestHook writes an executable hook named name into folder; it
// appends its path to marker when it runs.
func checkoutAheadTestHook(t *testing.T, folder, name, marker string) string {
	t.Helper()
	require.NoError(t, os.MkdirAll(folder, 0o755))
	path := filepath.Join(folder, name)
	require.NoError(t, os.WriteFile(path, checkoutAheadTestProgram(marker), 0o755))
	return path
}

// checkoutAheadTestGitDir is the folder git keeps the cache's own files in.
func checkoutAheadTestGitDir(t *testing.T, git *gitx.LocalGitx) string {
	t.Helper()
	out, err := exec.Command("git", "-C", git.Dir, "rev-parse", "--absolute-git-dir").CombinedOutput()
	require.NoError(t, err, "%s", out)
	return strings.TrimSpace(string(out))
}

// checkoutAheadTestNothingRan fails the test when marker records a run.
func checkoutAheadTestNothingRan(t *testing.T, marker, why string) {
	t.Helper()
	ran, err := os.ReadFile(marker)
	if err != nil {
		require.ErrorIs(t, err, os.ErrNotExist)
	}
	require.Empty(t, string(ran), why)
}

// checkoutAheadTestDeclined asserts that nothing was materialized ahead and
// nothing configured ran, and answers the log of the attempt.
func checkoutAheadTestDeclined(t *testing.T, fixture workerPickupFixture, assignment Assignment, marker string) (*checkoutAhead, string) {
	t.Helper()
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
	checkoutAheadTestNothingRan(t, marker, "configured code ran before the claim was confirmed")
	return ahead, logged.String()
}

// TestACheckoutThatCouldRunConfiguredCodeIsNotMadeAhead: where adding a
// worktree of the node's cache could run a program its configuration names
// (an executable file of any name in the hooks folder or an absolute
// core.hooksPath, a configured hook, a smudge or long-running filter driver,
// a file-system monitor, configuration a new worktree would read and the
// cache does not), nothing is materialized before the claim is confirmed and
// nothing configured runs: the start materializes the checkout as it always
// did, and the task still runs.
func TestACheckoutThatCouldRunConfiguredCodeIsNotMadeAhead(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the hook fixtures are shell scripts")
	}
	for name, configure := range map[string]func(t *testing.T, git *gitx.LocalGitx, marker string){
		"post-checkout hook": func(t *testing.T, git *gitx.LocalGitx, marker string) {
			checkoutAheadTestHook(t, filepath.Join(checkoutAheadTestGitDir(t, git), "hooks"), "post-checkout", marker)
		},
		"reference-transaction hook": func(t *testing.T, git *gitx.LocalGitx, marker string) {
			checkoutAheadTestHook(t, filepath.Join(checkoutAheadTestGitDir(t, git), "hooks"), "reference-transaction", marker)
		},
		"post-index-change hook": func(t *testing.T, git *gitx.LocalGitx, marker string) {
			checkoutAheadTestHook(t, filepath.Join(checkoutAheadTestGitDir(t, git), "hooks"), "post-index-change", marker)
		},
		"executable of any other name in the hooks folder": func(t *testing.T, git *gitx.LocalGitx, marker string) {
			checkoutAheadTestHook(t, filepath.Join(checkoutAheadTestGitDir(t, git), "hooks"), "post-checkout.exe", marker)
		},
		"hook in an absolute core.hooksPath": func(t *testing.T, git *gitx.LocalGitx, marker string) {
			hooks := t.TempDir()
			checkoutAheadTestHook(t, hooks, "post-checkout", marker)
			worktreeTestGit(t, git.Dir, "config", "core.hooksPath", hooks)
		},
		"configured hook": func(t *testing.T, git *gitx.LocalGitx, marker string) {
			program := checkoutAheadTestHook(t, t.TempDir(), "audit", marker)
			worktreeTestGit(t, git.Dir, "config", "hook.audit.command", program)
			worktreeTestGit(t, git.Dir, "config", "hook.audit.event", "post-checkout")
		},
		"long-running filter driver": func(t *testing.T, git *gitx.LocalGitx, marker string) {
			program := checkoutAheadTestHook(t, t.TempDir(), "filter", marker)
			worktreeTestGit(t, git.Dir, "config", "filter.lfs.process", program)
		},
		"smudge filter driver": func(t *testing.T, git *gitx.LocalGitx, marker string) {
			program := checkoutAheadTestHook(t, t.TempDir(), "smudge", marker)
			worktreeTestGit(t, git.Dir, "config", "filter.crypt.smudge", program+"; cat")
		},
		"file-system monitor": func(t *testing.T, git *gitx.LocalGitx, marker string) {
			program := checkoutAheadTestHook(t, t.TempDir(), "fsmonitor", marker)
			worktreeTestGit(t, git.Dir, "config", "core.fsmonitor", program)
		},
		"configuration included for a git directory": func(t *testing.T, git *gitx.LocalGitx, marker string) {
			program := checkoutAheadTestHook(t, t.TempDir(), "post-checkout", marker)
			included := filepath.Join(t.TempDir(), "included")
			require.NoError(t, os.WriteFile(included,
				[]byte("[core]\n\thooksPath = "+filepath.Dir(program)+"\n"), 0o644))
			worktreeTestGit(t, git.Dir, "config", "includeIf.gitdir:**/worktrees/**.path", included)
		},
	} {
		t.Run(name, func(t *testing.T) {
			fixture := newWorkerPickupFixture(t)
			assignment := runnableCheckoutAheadAssignment(t, fixture)
			assignment.Frame = &AssignmentFrame{Commands: []string{"test -f main.txt"}}
			marker := filepath.Join(t.TempDir(), "ran")
			configure(t, fixture.worker.Cache, marker)
			worktrees := checkoutAheadTestWorktrees(t, fixture.worker.Cache)
			ahead, _ := checkoutAheadTestDeclined(t, fixture, assignment, marker)

			task := &claimedTask{assignment: assignment, tip: fixture.task.tip, claimed: fixture.task.claimed,
				stop: func() {}, ahead: ahead}
			outcome := fixture.worker.runTask(t.Context(), task, zerolog.Nop())
			require.Equal(t, StatusSucceeded, outcome.status, "%+v", outcome)
			outcome.releaseCheckout()
			require.Equal(t, worktrees, checkoutAheadTestWorktrees(t, fixture.worker.Cache))
		})
	}
}

// TestARelativeHooksPathHoldsTheCheckoutBack: git resolves a relative
// core.hooksPath against the folder each of its processes runs in, and the
// processes `git worktree add` starts run in the new worktree, so the hooks
// they would run are files of the task's own snapshot. Nothing is made ahead,
// and none of them runs before the claim is confirmed.
func TestARelativeHooksPathHoldsTheCheckoutBack(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the hook fixtures are shell scripts")
	}
	fixture := newWorkerPickupFixture(t)
	assignment := runnableCheckoutAheadAssignment(t, fixture)
	marker := filepath.Join(t.TempDir(), "ran")
	plumbing := gitx.NewPlumbing(fixture.worker.Cache)
	hook := plumbing.HashObject(t.Context(), strings.NewReader(string(checkoutAheadTestProgram(marker))))
	hooks := plumbing.MakeTree(t.Context(), []gitx.TreeEntry{
		{Mode: "100755", Type: "blob", OID: hook, Name: "post-index-change"},
		{Mode: "100755", Type: "blob", OID: hook, Name: "reference-transaction"},
	})
	tree := plumbing.MakeTree(t.Context(), []gitx.TreeEntry{
		{Mode: gitx.TreeModeDir, Type: "tree", OID: hooks, Name: ".githooks"},
	})
	snapshot := plumbing.CommitTree(t.Context(), tree, nil, KindSnapshot)
	require.NoError(t, plumbing.Err())
	assignment.Repositories = []AssignmentRepository{{Name: "root", Path: ".", Snapshot: snapshot}}
	worktreeTestGit(t, fixture.worker.Cache.Dir, "config", "core.hooksPath", ".githooks")
	_, logged := checkoutAheadTestDeclined(t, fixture, assignment, marker)
	require.Contains(t, logged, "core.hooksPath")
}

// TestACheckoutDeclineIsLoggedOnceAtInfo: the reason a checkout is not made
// ahead is said at info the first time, and at debug while it stays the same.
func TestACheckoutDeclineIsLoggedOnceAtInfo(t *testing.T) {
	fixture := newWorkerPickupFixture(t)
	assignment := runnableCheckoutAheadAssignment(t, fixture)
	worktreeTestGit(t, fixture.worker.Cache.Dir, "config", "filter.crypt.smudge", "cat")
	var logged strings.Builder
	log := zerolog.New(zerolog.SyncWriter(&logged)).Level(zerolog.InfoLevel)
	for range 3 {
		ahead := fixture.worker.materializeAhead(t.Context(), assignment, log)
		_, isMade, err := ahead.wait(ahead.dir)
		require.NoError(t, err)
		require.False(t, isMade)
	}
	require.Equal(t, 1, strings.Count(logged.String(), checkoutAheadDeclinedMessage), "%s", logged.String())
	require.Contains(t, logged.String(), "filter.crypt.smudge")
}

// TestAHookGitWouldNotRunDoesNotHoldTheCheckoutBack: a hook file git would
// not execute, and a file-system monitor configured off, are no reason to
// wait.
func TestAHookGitWouldNotRunDoesNotHoldTheCheckoutBack(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no executable bit")
	}
	fixture := newWorkerPickupFixture(t)
	assignment := runnableCheckoutAheadAssignment(t, fixture)
	hooks := filepath.Join(checkoutAheadTestGitDir(t, fixture.worker.Cache), "hooks")
	require.NoError(t, os.MkdirAll(hooks, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(hooks, "post-checkout"), []byte("#!/bin/sh\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(hooks, "post-checkout.sample"), []byte("#!/bin/sh\n"), 0o755))
	worktreeTestGit(t, fixture.worker.Cache.Dir, "config", "core.fsmonitor", "false")
	ahead := fixture.worker.materializeAhead(t.Context(), assignment, zerolog.Nop())
	_, isMade, err := ahead.wait(ahead.dir)
	require.NoError(t, err)
	require.True(t, isMade)
	fixture.worker.discardAhead(t.Context(), ahead)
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
			fixture.worker.running.Wait()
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
// the Result being read from them. The task gives its slot back and wakes the
// poll before the checkout's removal, which here waits as one waits for a
// fetch into the cache, so the next claim does not wait for it; and the
// checkout is gone before the task counts as ended, which the node's stop
// waits for.
func TestATaskCheckoutIsRemovedAfterItsResultIsSent(t *testing.T) {
	fixture := newWorkerPickupFixture(t)
	worker := fixture.worker
	assignment := runnableCheckoutAheadAssignment(t, fixture)
	worktrees := checkoutAheadTestWorktrees(t, worker.Cache)
	dir := filepath.Join(worker.StateDir, taskWorkDir,
		formatTaskFolder(assignment.Run, assignment.Task, assignment.Attempt))
	binding := fixture.claim.ChoreographyRunBinding
	removalHeld := make(chan struct{})
	submitted := 0
	fake := &fakeWorkerReturn{result: func(p ChoreographyResultProposal, _ io.ReadSeeker) (ChoreographyReceipt, error) {
		submitted++
		_, err := os.Stat(dir)
		require.NoError(t, err, "the task folder is still there while the Result is sent")
		require.NotEqual(t, worktrees, checkoutAheadTestWorktrees(t, worker.Cache))
		// The removal that follows waits until the test lets it go.
		worker.discarding.Store(dir, removalHeld)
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
	worker.Log = zerolog.Nop()
	worker.Report.Limits.MaxPackBytes = workerPickupTestDocumentLimit
	assignment.Limits.MaxPackBytes = workerPickupTestDocumentLimit
	worker.returnChannels = map[string]*workerReturnChannel{binding.Run: {binding: binding,
		bootstrapOID: assignment.BootstrapOID, bootstrap: &bootstrap, client: fake}}
	worker.Seen = newSeenSetForTest(t)
	worker.slots = make(chan struct{}, 1)
	worker.slots <- struct{}{}
	_, err = worker.ensurePickupPending(t.Context(), &claimedTask{assignment: assignment,
		tip: fixture.task.tip, claimed: fixture.task.claimed, slotLease: fixture.task.slotLease})
	require.NoError(t, err)
	woken := worker.pollNotifications()

	started, err := worker.startClaimedTaskWith(claimedTaskStart{Context: t.Context(), Tip: fixture.task.tip,
		Assignment: assignment, Claimed: fixture.task.claimed, Held: []NodeSlotLease{fixture.task.slotLease}})
	require.NoError(t, err)
	require.True(t, started)
	ended := make(chan struct{})
	go func() {
		worker.running.Wait()
		close(ended)
	}()
	select {
	case <-woken:
	case <-ended:
		require.FailNow(t, "the task ended before it gave its slot back")
	case <-time.After(taskCheckoutAheadTestGuard):
		require.FailNow(t, "the slot was not given back while the checkout's removal waited")
	}
	require.Equal(t, 1, submitted, "the Result was sent")
	require.Empty(t, worker.slots, "the slot is free while the removal waits")
	worker.claims.Lock()
	_, stillClaimed := worker.claimed[workerClaimIdentity{Branch: fixture.task.tip.Branch, ClaimOID: fixture.task.claimed}]
	worker.claims.Unlock()
	require.False(t, stillClaimed, "the picker must not see the finished claim while removal waits")
	_, err = os.Stat(dir)
	require.NoError(t, err, "the checkout is not removed yet")
	select {
	case <-ended:
		require.FailNow(t, "the task counted as ended before its checkout was removed")
	default:
	}

	close(removalHeld)
	select {
	case <-ended:
	case <-time.After(taskCheckoutAheadTestGuard):
		require.FailNow(t, "the checkout's removal did not end")
	}
	_, err = os.Stat(dir)
	require.ErrorIs(t, err, os.ErrNotExist, "the task folder is removed after the Result")
	require.Equal(t, worktrees, checkoutAheadTestWorktrees(t, worker.Cache))
}

// panickingCarrierMailbox is the fixture's mailbox whose carried assignment
// read panics, the way a bug in the task's input installation would.
type panickingCarrierMailbox struct {
	*GitMailbox
}

func (panickingCarrierMailbox) OpenCarriedAssignment(context.Context, string, int64) (*VerifiedCarriers, error) {
	panic("a bug while installing the task's inputs")
}

// TestATaskThatPanicsRemovesItsCheckout: a panic after the checkout was made
// and before the command started is contained to the task, reported, and
// still removes the checkout, its worktree records and its folder, and
// returns the node's slot.
func TestATaskThatPanicsRemovesItsCheckout(t *testing.T) {
	fixture := newWorkerPickupFixture(t)
	worker := fixture.worker
	assignment := runnableCheckoutAheadAssignment(t, fixture)
	assignment.Inputs = []AssignmentInput{{Task: "upstream", Branch: "upstream", Commit: fixture.task.claimed}}
	worker.Mailbox = panickingCarrierMailbox{GitMailbox: fixture.remote.mailbox}
	worker.Seen = newSeenSetForTest(t)
	worker.slots = make(chan struct{}, 1)
	worker.slots <- struct{}{}
	var logged strings.Builder
	worker.Log = zerolog.New(zerolog.SyncWriter(&logged)).Level(zerolog.InfoLevel)
	worktrees := checkoutAheadTestWorktrees(t, worker.Cache)

	started, err := worker.startClaimedTaskWith(claimedTaskStart{Context: t.Context(), Tip: fixture.task.tip,
		Assignment: assignment, Claimed: fixture.task.claimed})
	require.NoError(t, err)
	require.True(t, started)
	worker.running.Wait()

	require.Contains(t, logged.String(), "the task failed unexpectedly", "the panic is reported")
	_, err = os.Stat(filepath.Join(worker.StateDir, taskWorkDir,
		formatTaskFolder(assignment.Run, assignment.Task, assignment.Attempt)))
	require.ErrorIs(t, err, os.ErrNotExist, "the task folder is removed")
	require.Equal(t, worktrees, checkoutAheadTestWorktrees(t, worker.Cache), "no worktree record is left")
	require.Empty(t, worker.slots, "the slot is returned")
}

// TestATaskWhoseCommandEndedIsKnownStoppedBeforeItsCapture: the task is
// marked stopped as soon as its frame returned, before its outputs are
// captured, so a panic in the capture or the checks after it still removes
// the checkout (review E, finding 4).
func TestATaskWhoseCommandEndedIsKnownStoppedBeforeItsCapture(t *testing.T) {
	fixture := newWorkerPickupFixture(t)
	assignment := runnableCheckoutAheadAssignment(t, fixture)
	task := &claimedTask{assignment: assignment, tip: fixture.task.tip, claimed: fixture.task.claimed, stop: func() {}}
	outcome := fixture.worker.runTask(t.Context(), task, zerolog.Nop())
	defer outcome.releaseCheckout()
	require.Equal(t, StatusSucceeded, outcome.status, "%+v", outcome)
	require.True(t, task.hasEndedProcessGroup(), "the runner stopped the command's process group")
}

// formatHeldRemoval is the file the git of holdWorktreeRemovals creates once
// a `worktree remove` is waiting on marker.
func formatHeldRemoval(marker string) string {
	return marker + ".held"
}

// awaitHeldRemoval waits until a removal is held back on marker. A claim
// that did not start discards its checkout on a goroutine of its own, after
// that checkout's materialization ends, so its folder exists and its removal
// waits only from then on.
func awaitHeldRemoval(t *testing.T, marker string) {
	t.Helper()
	require.Eventually(t, func() bool {
		_, err := os.Stat(formatHeldRemoval(marker))
		return err == nil
	}, checkoutAheadAnswerBound, 10*time.Millisecond, "a worktree removal is held back")
}
