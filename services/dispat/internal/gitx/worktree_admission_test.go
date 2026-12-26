// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// worktreeAdmissionWait is how long a test lets an invocation that must wait
// show that it does.
const worktreeAdmissionWait = 100 * time.Millisecond

// worktreeAdmissionGuard bounds a wait that only a broken order makes
// endless, so that it fails in place; no outcome is decided by it.
const worktreeAdmissionGuard = 10 * time.Second

// worktreeAdmissionFetches is how many fetches the race tests make beside the
// worktrees being added. Without the order about one fetch in twenty-five
// read a new worktree's HEAD while it was the null object id, so this many
// fail at least once with a probability of about 0.998.
const worktreeAdmissionFetches = 150

// The environment of the helper process TestFetchBesideAnotherProcessAdding
// Worktrees starts: the repository it adds worktrees to, the commit, and the
// file whose existence tells it to stop.
const (
	worktreeAdmissionHelperRepositoryEnv = "DISPAT_GITX_ADMISSION_HELPER_REPOSITORY"
	worktreeAdmissionHelperCommitEnv     = "DISPAT_GITX_ADMISSION_HELPER_COMMIT"
	worktreeAdmissionHelperStopEnv       = "DISPAT_GITX_ADMISSION_HELPER_STOP"
	worktreeAdmissionHelperStartedFile   = "started"
)

var (
	admissionFetch  = []string{"fetch", "--no-tags", "--", "origin"}
	admissionAdd    = []string{"worktree", "add", "--detach", "--", "dir", "HEAD"}
	admissionRemove = []string{"worktree", "remove", "--force", "--", "dir"}
)

// TestWorktreeAdmissionOrdersAddsAgainstFetches: within one process a
// worktree add waits for a running fetch of the same repository, a fetch
// waits for a running worktree add, fetches run beside each other, and every
// other invocation never waits.
func TestWorktreeAdmissionOrdersAddsAgainstFetches(t *testing.T) {
	for name, dir := range map[string]string{"a repository": initRepoDir(t), "a folder that is none": t.TempDir()} {
		t.Run(name, func(t *testing.T) {
			admission := newTestWorktreeAdmission()

			leaveFetch := requireEntered(t, enterInBackground(admission, dir, admissionFetch), "a first fetch enters")
			requireEntered(t, enterInBackground(admission, dir, admissionFetch), "fetches run beside each other")()
			for _, other := range [][]string{{"rev-parse", "HEAD"}, {}} {
				requireEntered(t, enterInBackground(admission, dir, other), "%v never waits", other)()
			}
			added := enterInBackground(admission, dir, admissionAdd)
			assertStillWaiting(t, added, "a worktree add waits for the running fetch")
			leaveFetch()
			leaveAdd := requireEntered(t, added, "the worktree add starts once the fetch ended")

			fetched := enterInBackground(admission, dir, admissionFetch)
			assertStillWaiting(t, fetched, "a fetch waits for the running worktree add")
			leaveAdd()
			requireEntered(t, fetched, "the fetch starts once the worktree add ended")()
		})
	}
}

// TestWorktreeAdmissionOrdersGarbageCollectionsAgainstEverything: an idle
// node's garbage collection takes the turn a worktree add takes: it waits for
// a running removal or fetch, and a removal, an add or a fetch waits for it.
func TestWorktreeAdmissionOrdersGarbageCollectionsAgainstEverything(t *testing.T) {
	admission := newTestWorktreeAdmission()
	dir := initRepoDir(t)
	collect := []string{"gc", "--prune=now", "--quiet"}
	for _, running := range [][]string{admissionRemove, admissionFetch} {
		leave := requireEntered(t, enterInBackground(admission, dir, running), "%v enters", running)
		collected := enterInBackground(admission, dir, collect)
		assertStillWaiting(t, collected, "the garbage collection waits for the running "+running[0])
		leave()
		requireEntered(t, collected, "the garbage collection starts once the %v ended", running)()
	}
	for _, waiting := range [][]string{admissionRemove, admissionAdd, admissionFetch} {
		leaveCollect := requireEntered(t, enterInBackground(admission, dir, collect), "a garbage collection enters")
		waited := enterInBackground(admission, dir, waiting)
		assertStillWaiting(t, waited, fmt.Sprintf("%v waits for the running garbage collection", waiting))
		leaveCollect()
		requireEntered(t, waited, "%v starts once the garbage collection ended", waiting)()
	}
}

// TestWorktreeAdmissionOrdersPrunesAgainstAdds: a prune takes the turn a
// worktree add takes, so it never runs beside an add whose record is still
// being written: each waits for the other.
func TestWorktreeAdmissionOrdersPrunesAgainstAdds(t *testing.T) {
	admission := newTestWorktreeAdmission()
	dir := initRepoDir(t)
	prune := []string{"worktree", "prune"}
	leaveAdd := requireEntered(t, enterInBackground(admission, dir, admissionAdd), "an add enters")
	pruned := enterInBackground(admission, dir, prune)
	assertStillWaiting(t, pruned, "a prune waits for the running add")
	leaveAdd()
	leavePrune := requireEntered(t, pruned, "the prune starts once the add ended")
	added := enterInBackground(admission, dir, admissionAdd)
	assertStillWaiting(t, added, "an add waits for the running prune")
	leavePrune()
	requireEntered(t, added, "the add starts once the prune ended")()
}

// TestWorktreeAdmissionOrdersRemovalsAgainstEverything: a worktree removal
// never runs beside an add, another removal or a fetch, each waiting for the
// other, within this process by its turn alone too, in a folder that has no
// lock files; and in its close window, open here from the start, a fetch that
// arrived after a waiting removal waits for it.
func TestWorktreeAdmissionOrdersRemovalsAgainstEverything(t *testing.T) {
	setRemovalWindows(t, worktreeAdmissionRemovalWaitBound, worktreeAdmissionRemovalWaitBound)
	for name, dir := range map[string]string{"a repository": initRepoDir(t), "a folder that is none": t.TempDir()} {
		t.Run(name, func(t *testing.T) {
			admission := newTestWorktreeAdmission()
			leaveAdd := requireEntered(t, enterInBackground(admission, dir, admissionRemove), "a removal enters")
			added := enterInBackground(admission, dir, admissionAdd)
			assertStillWaiting(t, added, "an add waits for the running removal")
			leaveAdd()
			leaveAdd = requireEntered(t, added, "the add starts once the removal ended")
			removed := enterInBackground(admission, dir, admissionRemove)
			assertStillWaiting(t, removed, "a removal waits for the running add")
			leaveAdd()
			leaveRemove := requireEntered(t, removed, "the removal starts once the add ended")
			second := enterInBackground(admission, dir, admissionRemove)
			requireWaiting(t, admission, dir, 1)
			assertStillWaiting(t, second, "a removal waits for the running removal")
			fetched := enterInBackground(admission, dir, admissionFetch)
			requireWaiting(t, admission, dir, 2)
			assertStillWaiting(t, fetched, "a fetch waits for the running removal")
			leaveRemove()
			leaveRemove = requireEntered(t, second, "the second removal starts once the first ended")
			assertStillWaiting(t, fetched, "the fetch waits for the removal that arrived before it")
			leaveRemove()
			leaveFetch := requireEntered(t, fetched, "the fetch starts once the removals ended")
			removed = enterInBackground(admission, dir, admissionRemove)
			assertStillWaiting(t, removed, "a removal waits for the running fetch")
			leaveFetch()
			requireEntered(t, removed, "the removal starts once the fetch ended")()
		})
	}
}

// TestWorktreeAdmissionAdmitsWaitersInTheOrderTheyArrived: in its close
// window, open here from the start, a removal that waits for an add goes
// before an add that arrives after it, so adds that follow each other without
// a break do not keep a removal out until they stop; and a fetch that arrives
// behind a waiting add waits for it.
func TestWorktreeAdmissionAdmitsWaitersInTheOrderTheyArrived(t *testing.T) {
	setRemovalWindows(t, worktreeAdmissionRemovalWaitBound, worktreeAdmissionRemovalWaitBound)
	for name, dir := range map[string]string{"a repository": initRepoDir(t), "a folder that is none": t.TempDir()} {
		t.Run(name, func(t *testing.T) {
			admission := newTestWorktreeAdmission()
			leaveAdd := requireEntered(t, enterInBackground(admission, dir, admissionAdd), "an add enters")
			removed := enterInBackground(admission, dir, admissionRemove)
			requireWaiting(t, admission, dir, 1)
			assertStillWaiting(t, removed, "a removal waits for the running add")
			added := enterInBackground(admission, dir, admissionAdd)
			requireWaiting(t, admission, dir, 2)
			assertStillWaiting(t, added, "a second add waits for the running add")
			leaveAdd()
			leaveRemove := requireEntered(t, removed, "the removal that arrived first goes first")
			assertStillWaiting(t, added, "the second add waits for the removal before it")
			fetched := enterInBackground(admission, dir, admissionFetch)
			requireWaiting(t, admission, dir, 2)
			assertStillWaiting(t, fetched, "a fetch waits for the add that arrived before it")
			leaveRemove()
			leaveAdd = requireEntered(t, added, "the second add starts once the removal ended")
			assertStillWaiting(t, fetched, "the fetch waits for the running add")
			leaveAdd()
			requireEntered(t, fetched, "the fetch starts once the add ended")()
		})
	}
}

// TestWorktreeAdmissionBoundsTheWaitOfARemoval: a removal whose turn does not
// come within its bound, here behind an add that does not end, stops waiting
// and answers why, so it is not run, even on a context nothing cancels.
func TestWorktreeAdmissionBoundsTheWaitOfARemoval(t *testing.T) {
	bound := worktreeAdmissionRemovalWaitBound
	worktreeAdmissionRemovalWaitBound = worktreeAdmissionWait
	t.Cleanup(func() { worktreeAdmissionRemovalWaitBound = bound })
	admission := newTestWorktreeAdmission()
	dir := initRepoDir(t)
	leaveAdd := requireEntered(t, enterInBackground(admission, dir, admissionAdd), "an add enters")
	// Only the removal's own bound may end its wait; the guard keeps a lost
	// bound from hanging the package until its timeout.
	refused := make(chan error, 1)
	go func() {
		leave, err := admission.admit(context.WithoutCancel(t.Context()), dir, admissionRemove, zerolog.Nop())
		leave()
		refused <- err
	}()
	select {
	case err := <-refused:
		require.ErrorIs(t, err, context.DeadlineExceeded)
	case <-time.After(worktreeAdmissionGuard):
		require.FailNow(t, "the removal still waits for its turn after its bound")
	}
	leaveAdd()
	requireEntered(t, enterInBackground(admission, dir, admissionRemove), "the removal that gave up holds nothing")()
}

// TestARemovalThatDidNotGetItsTurnIsNotRun: a worktree removal whose wait for
// its turn reached its bound, here behind another process's removal (or add,
// or prune) holding the lock file, starts
// no git process, leaves the worktree as it was, and says that it waited and
// was not run; once the other removal ended it removes the worktree.
func TestARemovalThatDidNotGetItsTurnIsNotRun(t *testing.T) {
	bound := worktreeAdmissionRemovalWaitBound
	worktreeAdmissionRemovalWaitBound = worktreeAdmissionWait
	t.Cleanup(func() { worktreeAdmissionRemovalWaitBound = bound })
	root, git := initRepo(t)
	dir := filepath.Join(t.TempDir(), "checkout")
	plumbing := NewPlumbing(git)
	plumbing.WorktreeAdd(t.Context(), dir, revParseHead(t, root))
	require.NoError(t, plumbing.Err())
	other, _, err := lockWorktreeAdmissionFile(t.Context(),
		filepath.Join(root, ".git", worktreeAdmissionLockFileName), true)
	require.NoError(t, err)
	invocations := GitInvocations()
	plumbing = NewPlumbing(git)
	// The removal's own bound is what has to end it, so its context is one
	// nothing cancels; the test's guard only keeps a lost bound from
	// hanging the package until its timeout.
	refused := make(chan struct{})
	go func() {
		defer close(refused)
		plumbing.WorktreeRemove(context.WithoutCancel(t.Context()), dir)
	}()
	select {
	case <-refused:
	case <-time.After(worktreeAdmissionGuard):
		require.FailNow(t, "the removal still waits for its turn after its bound")
	}
	require.ErrorIs(t, plumbing.Err(), context.DeadlineExceeded)
	require.ErrorContains(t, plumbing.Err(), "not run: the worktree removal waited")
	require.Equal(t, invocations, GitInvocations(), "no git process was started")
	require.Contains(t, runGit(t, root, "worktree", "list", "--porcelain"), filepath.Base(dir))
	require.NoError(t, unlockWorktreeAdmissionFile(other))
	plumbing = NewPlumbing(git)
	plumbing.WorktreeRemove(t.Context(), dir)
	require.NoError(t, plumbing.Err())
	require.NotContains(t, runGit(t, root, "worktree", "list", "--porcelain"), filepath.Base(dir))
}

// TestWorktreeAdmissionOrdersRemovalsOfOtherProcesses: another process's
// removal, played by an exclusive lock on the lock file through a description
// of its own, keeps this process's removal and fetches waiting, and another
// process's fetch, played by a shared lock, keeps this process's removal
// waiting.
func TestWorktreeAdmissionOrdersRemovalsOfOtherProcesses(t *testing.T) {
	root := initRepoDir(t)
	lockFile := filepath.Join(root, ".git", worktreeAdmissionLockFileName)
	admission := newTestWorktreeAdmission()
	other, _, err := lockWorktreeAdmissionFile(t.Context(), lockFile, true)
	require.NoError(t, err)
	removed := enterInBackground(admission, root, admissionRemove)
	assertStillWaiting(t, removed, "a removal waits for another process's removal")
	require.NoError(t, unlockWorktreeAdmissionFile(other))
	leaveRemove := requireEntered(t, removed, "the removal starts once the other process's ended")
	leaveRemove()

	other, _, err = lockWorktreeAdmissionFile(t.Context(), lockFile, true)
	require.NoError(t, err)
	fetched := enterInBackground(admission, root, admissionFetch)
	assertStillWaiting(t, fetched, "a fetch waits for another process's removal")
	require.NoError(t, unlockWorktreeAdmissionFile(other))
	requireEntered(t, fetched, "the fetch starts once the other process's removal ended")()

	other, _, err = lockWorktreeAdmissionFile(t.Context(), lockFile, false)
	require.NoError(t, err)
	removed = enterInBackground(admission, root, admissionRemove)
	assertStillWaiting(t, removed, "a removal waits for another process's fetch")
	require.NoError(t, unlockWorktreeAdmissionFile(other))
	requireEntered(t, removed, "the removal starts once the other process's fetch ended")()
}

// TestWorktreeAdmissionKeepsTheInProcessOrderWithoutTheLockFile: a removal
// whose lock file cannot be locked (a folder stands at its path) still takes
// the turn within this process, so a fetch of the process waits for it, and
// says once which file failed and what it orders.
func TestWorktreeAdmissionKeepsTheInProcessOrderWithoutTheLockFile(t *testing.T) {
	root := initRepoDir(t)
	require.NoError(t, os.Mkdir(filepath.Join(root, ".git", worktreeAdmissionLockFileName), 0o755))
	admission := newTestWorktreeAdmission()
	var log bytes.Buffer
	for range 2 {
		leave, err := admission.admit(t.Context(), root, admissionRemove, zerolog.New(&log))
		require.NoError(t, err)
		fetched := enterInBackground(admission, root, admissionFetch)
		assertStillWaiting(t, fetched, "a fetch waits for the removal")
		leave()
		requireEntered(t, fetched, "the fetch starts once the removal ended")()
	}
	require.Equal(t, 1, bytes.Count(log.Bytes(), []byte(worktreeAdmissionUnlockedText)), log.String())
	require.Contains(t, log.String(), `"`+worktreeAdmissionFileLogKey+`":"`+worktreeAdmissionLockFileName+`"`)
	require.Contains(t, log.String(), worktreeAdmissionOrdersAll)
	require.Contains(t, log.String(), `"level":"warn"`)
}

// heldFetchScript is a stand-in git that holds every fetch before it runs:
// it lists the repository's worktree records, as git's connectivity check
// does when it starts, and once it is resumed it fails as git does when a
// record it listed is gone by the time it reads it ("Invalid path
// '.git/worktrees'"). Everything else is the real git.
const heldFetchScript = `#!/bin/sh
case "$*" in
*" fetch "*)
	ls "$DISPAT_HELD_FETCH_RECORDS" > "$DISPAT_HELD_FETCH_MARKS/listed" 2>/dev/null
	: > "$DISPAT_HELD_FETCH_MARKS/started"
	while [ ! -e "$DISPAT_HELD_FETCH_MARKS/resume" ]; do sleep 0.01; done
	while IFS= read -r record; do
		if [ ! -d "$DISPAT_HELD_FETCH_RECORDS/$record" ]; then
			echo "fatal: Invalid path '$DISPAT_HELD_FETCH_RECORDS': No such file or directory" >&2
			exit 128
		fi
	done < "$DISPAT_HELD_FETCH_MARKS/listed"
	;;
esac
exec "$DISPAT_HELD_FETCH_REAL_GIT" "$@"
`

// TestAWorktreeRemovalWaitsForAFetchIntoItsRepository: the last linked
// worktree of a repository is removed while a fetch into it runs, and the
// fetch still succeeds, because the removal waits for it. `git worktree
// remove` deletes the worktree's record and then the empty worktrees folder,
// and a fetch that listed the record in its connectivity check died reading
// it: a reply fetched into the first node's repository while the checkout of
// its own task that had just finished was removed was lost, and the sweep
// was interrupted ("Invalid path '.git/worktrees'"). The fetch is held by a
// stand-in git that fails as git does when a record it listed went away, so
// the interleaving is the same on every run.
func TestAWorktreeRemovalWaitsForAFetchIntoItsRepository(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in git is a POSIX shell script")
	}
	root, git := initRepo(t)
	source, _ := initRepo(t)
	runGit(t, source, "checkout", "-q", "-b", "dispat-admission")
	runGit(t, source, "commit", "-q", "--allow-empty", "-m", "to fetch")
	dir := filepath.Join(t.TempDir(), "checkout")
	plumbing := NewPlumbing(git)
	plumbing.WorktreeAdd(t.Context(), dir, revParseHead(t, root))
	require.NoError(t, plumbing.Err())
	realGit, err := exec.LookPath("git")
	require.NoError(t, err)
	shim, marks := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(shim, "git"), []byte(heldFetchScript), 0o755))
	t.Setenv("PATH", shim+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("DISPAT_HELD_FETCH_REAL_GIT", realGit)
	t.Setenv("DISPAT_HELD_FETCH_MARKS", marks)
	t.Setenv("DISPAT_HELD_FETCH_RECORDS", filepath.Join(root, ".git", worktreeRemovalRecordsDir))

	fetched := make(chan error, 1)
	go func() { fetched <- git.FetchRefs(t.Context(), "file://"+source, []string{"dispat-admission"}) }()
	require.Eventually(t, func() bool {
		_, err := os.Stat(filepath.Join(marks, "started"))
		return err == nil
	}, 10*time.Second, time.Millisecond, "the fetch started")
	removed := make(chan error, 1)
	go func() {
		removal := NewPlumbing(git)
		removal.WorktreeRemove(t.Context(), dir)
		removed <- removal.Err()
	}()
	isRemovedBesideFetch, removalErr := awaitRemovalOrItsWait(t, removed, root)
	require.NoError(t, os.WriteFile(filepath.Join(marks, "resume"), nil, 0o600))

	require.NoError(t, <-fetched, "the fetch beside the removal")
	if !isRemovedBesideFetch {
		removalErr = <-removed
	}
	require.NoError(t, removalErr)
	require.False(t, isRemovedBesideFetch, "the worktree was removed while the fetch ran")
	require.NotContains(t, runGit(t, root, "worktree", "list", "--porcelain"), filepath.Base(dir))
}

// awaitRemovalOrItsWait answers once a worktree removal in the repository at
// root either ended, true with its error, or waits for its turn, false.
func awaitRemovalOrItsWait(t *testing.T, removed <-chan error, root string) (bool, error) {
	t.Helper()
	common, _ := worktreeAdmissions.resolveCommonDir(root)
	turn := worktreeAdmissions.repository(common)
	deadline := time.After(10 * time.Second)
	for {
		select {
		case err := <-removed:
			return true, err
		case <-deadline:
			require.FailNow(t, "the removal neither ended nor waited for its turn")
		case <-time.After(time.Millisecond):
		}
		turn.mu.Lock()
		isWaiting := len(turn.waiting) > 0
		turn.mu.Unlock()
		if isWaiting {
			return false, nil
		}
	}
}

// TestWorktreesAddedBesideRemovalsAreAllAdded: worktrees added to a
// repository while others are removed from it are all added. A removal
// deletes the repository's worktrees folder once it is empty, and an add
// that had just made that folder then failed to make its own record in it
// ("could not create directory of 'worktrees/checkout'"): a node's next task
// checkout, made while the last task's was removed, failed its task.
func TestWorktreesAddedBesideRemovalsAreAllAdded(t *testing.T) {
	if testing.Short() {
		t.Skip("races git processes for seconds")
	}
	ctx := t.Context()
	root, git := initRepo(t)
	commit := revParseHead(t, root)
	folder := t.TempDir()
	errs := make(chan error, 2)
	for _, name := range []string{"one", "two"} {
		go func() {
			for range worktreeAdmissionFetches {
				if err := addWorktreesUntil(ctx, git, commit, filepath.Join(folder, name, "checkout"), onlyOnce()); err != nil {
					errs <- err
					return
				}
			}
			errs <- nil
		}()
	}
	assert.NoError(t, <-errs)
	assert.NoError(t, <-errs)
}

// onlyOnce answers false once and true after that.
func onlyOnce() func() bool {
	isDone := false
	return func() bool {
		was := isDone
		isDone = true
		return was
	}
}

// TestWorktreeAdmissionWaitsOnlyInItsOwnRepository: a worktree add into one
// repository does not wait for a fetch into another, however long that fetch
// runs, and neither does a fetch into a third behind that add.
func TestWorktreeAdmissionWaitsOnlyInItsOwnRepository(t *testing.T) {
	admission := newTestWorktreeAdmission()
	fetching, adding, third := initRepoDir(t), initRepoDir(t), initRepoDir(t)

	leaveFetch := requireEntered(t, enterInBackground(admission, fetching, admissionFetch), "the slow fetch enters")
	added := enterInBackground(admission, adding, admissionAdd)
	fetched := enterInBackground(admission, third, admissionFetch)

	requireEntered(t, added, "an add into another repository does not wait")()
	requireEntered(t, fetched, "nor a fetch into a third")()
	leaveFetch()
}

// TestWorktreeAdmissionLeavesAStoppedAdd: a worktree add waiting for a fetch
// of its own repository stops waiting when its context ends, and the fetches
// that arrived after it then run.
func TestWorktreeAdmissionLeavesAStoppedAdd(t *testing.T) {
	admission := newTestWorktreeAdmission()
	dir := t.TempDir()
	leaveFetch := requireEntered(t, enterInBackground(admission, dir, admissionFetch), "the fetch enters")
	ctx, cancel := context.WithCancel(t.Context())
	added := make(chan func(), 1)
	go func() { added <- enterAdmission(admission, ctx, dir, admissionAdd, zerolog.Nop()) }()
	assertStillWaiting(t, added, "the add waits for the fetch")
	fetched := enterInBackground(admission, dir, admissionFetch)
	assertStillWaiting(t, fetched, "a later fetch waits behind the waiting add")

	cancel()

	requireEntered(t, added, "a stopped add leaves")()
	requireEntered(t, fetched, "and the fetch behind it runs")()
	leaveFetch()
}

// TestWorktreeAdmissionSaysWhenItWaited: an invocation that had to wait for
// its turn says so at trace level, with how long, and one that did not says
// nothing.
func TestWorktreeAdmissionSaysWhenItWaited(t *testing.T) {
	admission := newTestWorktreeAdmission()
	dir := t.TempDir()
	var lines bytes.Buffer
	log := zerolog.New(&lines).Level(zerolog.TraceLevel)
	leaveFetch := enterAdmission(admission, t.Context(), dir, admissionFetch, log)
	require.Empty(t, lines.String(), "a fetch that did not wait says nothing")
	added := make(chan func(), 1)
	go func() { added <- enterAdmission(admission, t.Context(), dir, admissionAdd, log) }()
	assertStillWaiting(t, added, "the add waits for the fetch")

	leaveFetch()
	requireEntered(t, added, "the add enters once the fetch ended")()

	assert.Contains(t, lines.String(), worktreeAdmissionWaitedText)
	assert.Contains(t, lines.String(), `"waited":`)
	assert.Contains(t, lines.String(), `"command":"worktree add"`)
}

// TestWorktreeAdmissionOrdersOtherProcesses: the lock file in the
// repository's common git folder orders this process against another one,
// whose holds are played here by locks on the same file through descriptions
// of their own: a fetch waits for another process's worktree add, a worktree
// add waits for another process's fetch, and a fetch does not wait for
// another process's fetch. A linked worktree of the repository takes the
// same file.
func TestWorktreeAdmissionOrdersOtherProcesses(t *testing.T) {
	root := initRepoDir(t)
	linked := filepath.Join(t.TempDir(), "linked")
	runGit(t, root, "worktree", "add", "-q", "--detach", linked, "HEAD")
	lockFile := filepath.Join(root, ".git", worktreeAdmissionLockFileName)

	for _, dir := range []string{root, linked} {
		admission := newTestWorktreeAdmission()
		other, _, err := lockWorktreeAdmissionFile(t.Context(), lockFile, true)
		require.NoError(t, err)
		fetched := enterInBackground(admission, dir, admissionFetch)
		assertStillWaiting(t, fetched, "a fetch waits for another process's worktree add")
		require.NoError(t, unlockWorktreeAdmissionFile(other))
		requireEntered(t, fetched, "the fetch starts once the other process's add ended")()

		other, _, err = lockWorktreeAdmissionFile(t.Context(), lockFile, false)
		require.NoError(t, err)
		requireEntered(t, enterInBackground(admission, dir, admissionFetch),
			"a fetch runs beside another process's fetch")()
		added := enterInBackground(admission, dir, admissionAdd)
		assertStillWaiting(t, added, "a worktree add waits for another process's fetch")
		require.NoError(t, unlockWorktreeAdmissionFile(other))
		requireEntered(t, added, "the worktree add starts once the other process's fetch ended")()
	}
}

// TestWorktreeAdmissionLeavesAStoppedWaiter: a fetch waiting for another
// process's worktree add stops waiting when its context ends.
func TestWorktreeAdmissionLeavesAStoppedWaiter(t *testing.T) {
	root := initRepoDir(t)
	other, _, err := lockWorktreeAdmissionFile(t.Context(), filepath.Join(root, ".git", worktreeAdmissionLockFileName), true)
	require.NoError(t, err)
	defer func() { assert.NoError(t, unlockWorktreeAdmissionFile(other)) }()
	ctx, cancel := context.WithCancel(t.Context())
	fetched := make(chan func(), 1)
	go func() {
		fetched <- enterAdmission(newTestWorktreeAdmission(), ctx, root, admissionFetch, zerolog.Nop())
	}()
	assertStillWaiting(t, fetched, "the fetch waits for the other process")

	cancel()

	requireEntered(t, fetched, "a stopped waiter leaves")()
}

// TestFetchBesideAddedWorktreesReadsNoUnfinishedHead: fetches into a
// repository while worktrees are added to it and removed again all succeed.
// This is what interrupted a run whose reply was fetched while a frame on
// the orchestrator was being checked out: the fetch failed with "bad object
// worktrees/<name>/HEAD".
func TestFetchBesideAddedWorktreesReadsNoUnfinishedHead(t *testing.T) {
	if testing.Short() {
		t.Skip("races git processes for seconds")
	}
	ctx := t.Context()
	root, git := initRepo(t)
	commit := revParseHead(t, root)
	stop := make(chan struct{})
	worktrees := make(chan error, 1)
	go func() {
		worktrees <- addWorktreesUntil(ctx, git, commit, filepath.Join(t.TempDir(), "checkout"), func() bool {
			select {
			case <-stop:
				return true
			default:
				return false
			}
		})
	}()
	failed, lastErr := fetchBeside(t, git)
	close(stop)
	require.NoError(t, <-worktrees)
	assert.Zero(t, failed, "of %d fetches; the last failure: %v", worktreeAdmissionFetches, lastErr)
}

// TestFetchBesideAnotherProcessAddingWorktrees: fetches into a repository
// while another process adds worktrees to it and removes them again all
// succeed, as `dispat preview` does to the checkout a run fetches into.
func TestFetchBesideAnotherProcessAddingWorktrees(t *testing.T) {
	if testing.Short() {
		t.Skip("races git processes for seconds")
	}
	root, git := initRepo(t)
	control := t.TempDir()
	helper := exec.Command(os.Args[0], "-test.run=^TestWorktreeAdmissionHelperProcess$", "-test.count=1")
	helper.Env = append(os.Environ(), worktreeAdmissionHelperRepositoryEnv+"="+root,
		worktreeAdmissionHelperCommitEnv+"="+revParseHead(t, root),
		worktreeAdmissionHelperStopEnv+"="+filepath.Join(control, "stop"))
	helper.Dir = control
	output := &lockedBuffer{}
	helper.Stdout, helper.Stderr = output, output
	require.NoError(t, helper.Start())
	require.Eventually(t, func() bool {
		_, err := os.Stat(filepath.Join(control, worktreeAdmissionHelperStartedFile))
		return err == nil
	}, 10*time.Second, 10*time.Millisecond, "the helper started adding worktrees: %s", output)

	failed, lastErr := fetchBeside(t, git)

	require.NoError(t, os.WriteFile(filepath.Join(control, "stop"), nil, 0o600))
	require.NoError(t, helper.Wait(), "the helper process: %s", output)
	assert.Zero(t, failed, "of %d fetches; the last failure: %v", worktreeAdmissionFetches, lastErr)
}

// TestWorktreeAdmissionHelperProcess is the other process of
// TestFetchBesideAnotherProcessAddingWorktrees: run on its own, it does
// nothing.
func TestWorktreeAdmissionHelperProcess(t *testing.T) {
	root := os.Getenv(worktreeAdmissionHelperRepositoryEnv)
	if root == "" {
		t.Skip("run by TestFetchBesideAnotherProcessAddingWorktrees only")
	}
	stop := os.Getenv(worktreeAdmissionHelperStopEnv)
	require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(stop), worktreeAdmissionHelperStartedFile), nil, 0o600))
	require.NoError(t, addWorktreesUntil(t.Context(), &LocalGitx{Dir: root}, os.Getenv(worktreeAdmissionHelperCommitEnv),
		filepath.Join(t.TempDir(), "checkout"), func() bool {
			_, err := os.Stat(stop)
			return err == nil
		}))
}

// addWorktreesUntil adds a worktree of commit at checkout and removes it
// again until isDone answers true.
func addWorktreesUntil(ctx context.Context, git *LocalGitx, commit, checkout string, isDone func() bool) error {
	for !isDone() {
		plumbing := NewPlumbing(git)
		plumbing.WorktreeAdd(ctx, checkout, commit)
		plumbing.WorktreeRemove(ctx, checkout)
		if err := plumbing.Err(); err != nil {
			return err
		}
	}
	return nil
}

// fetchBeside fetches a branch that gains a commit before every fetch into
// git, so that every fetch checks what it received, and counts the failures.
func fetchBeside(t *testing.T, git *LocalGitx) (int, error) {
	t.Helper()
	source, _ := initRepo(t)
	runGit(t, source, "checkout", "-q", "-b", "dispat-admission")
	failed := 0
	var lastErr error
	for i := range worktreeAdmissionFetches {
		runGit(t, source, "commit", "-q", "--allow-empty", "-m", "beside "+strconv.Itoa(i))
		if err := git.FetchRefs(t.Context(), source, []string{"dispat-admission"}); err != nil {
			failed++
			lastErr = err
		}
	}
	return failed, lastErr
}

func newTestWorktreeAdmission() *worktreeAdmission {
	return &worktreeAdmission{repositories: make(map[string]*admissionTurn)}
}

func initRepoDir(t *testing.T) string {
	t.Helper()
	root, _ := initRepo(t)
	return root
}

func revParseHead(t *testing.T, dir string) string {
	t.Helper()
	out := runGit(t, dir, "rev-parse", "HEAD")
	return out[:len(out)-1]
}

// enterAdmission admits one invocation and answers how to leave again, a
// way that leaves nothing where it was not admitted.
func enterAdmission(admission *worktreeAdmission, ctx context.Context, dir string, args []string,
	log zerolog.Logger) func() {
	leave, _ := admission.admit(ctx, dir, args, log)
	return leave
}

// enterInBackground enters the admission on another goroutine and hands over
// the way out once it got in.
func enterInBackground(admission *worktreeAdmission, dir string, args []string) <-chan func() {
	entered := make(chan func(), 1)
	go func() { entered <- enterAdmission(admission, context.Background(), dir, args, zerolog.Nop()) }()
	return entered
}

// requireWaiting waits until count invocations wait for the turn of the
// repository at dir, so that the order they arrived in is the order the test
// started them in, however late a goroutine is scheduled.
func requireWaiting(t *testing.T, admission *worktreeAdmission, dir string, count int) {
	t.Helper()
	common, _ := admission.resolveCommonDir(dir)
	turn := admission.repository(common)
	require.Eventually(t, func() bool {
		turn.mu.Lock()
		defer turn.mu.Unlock()
		return len(turn.waiting) == count
	}, 10*worktreeAdmissionWait, time.Millisecond, "%d invocations wait for the turn", count)
}

func assertStillWaiting(t *testing.T, entered <-chan func(), msg string) {
	t.Helper()
	select {
	case leave := <-entered:
		leave()
		assert.Fail(t, msg)
	case <-time.After(worktreeAdmissionWait):
	}
}

func requireEntered(t *testing.T, entered <-chan func(), msg string, args ...any) func() {
	t.Helper()
	select {
	case leave := <-entered:
		return leave
	case <-time.After(10 * worktreeAdmissionWait):
		require.FailNow(t, fmt.Sprintf(msg, args...))
		return nil
	}
}

// lockedBuffer is a helper process's output, written by two pipes at once.
type lockedBuffer struct {
	mu   sync.Mutex
	data []byte
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.data = append(b.data, p...)
	return len(p), nil
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.data)
}

// TestWorktreeAdmissionUnlockAnswersItsFailure: giving the lock file back
// answers a failure rather than dropping it, so the caller can say so.
func TestWorktreeAdmissionUnlockAnswersItsFailure(t *testing.T) {
	root := initRepoDir(t)
	file, _, err := lockWorktreeAdmissionFile(t.Context(), filepath.Join(root, ".git", worktreeAdmissionLockFileName), true)
	require.NoError(t, err)
	require.NoError(t, unlockWorktreeAdmissionFile(file))

	assert.Error(t, unlockWorktreeAdmissionFile(file), "a handle already given back")
}

// TestWorktreeAdmissionWakesOnlyTheWaitersThatMayEnter: a change of the turn
// wakes the waiters it lets in and leaves the others asleep: of two adds
// waiting behind a running one, its leave wakes the first only.
func TestWorktreeAdmissionWakesOnlyTheWaitersThatMayEnter(t *testing.T) {
	turn := newAdmissionTurn()
	_, err := turn.enter(t.Context(), worktreeAdmissionExclusive, time.Time{})
	require.NoError(t, err)
	waiters := func() []admissionWaiter {
		turn.mu.Lock()
		defer turn.mu.Unlock()
		var copied []admissionWaiter
		for _, each := range turn.waiting {
			copied = append(copied, admissionWaiter{kind: each.kind, isReady: each.isReady})
		}
		return copied
	}
	entered := make(chan struct{}, 2)
	for count := 1; count <= 2; count++ {
		go func() {
			_, err := turn.enter(t.Context(), worktreeAdmissionExclusive, time.Time{})
			assert.NoError(t, err)
			entered <- struct{}{}
		}()
		require.Eventually(t, func() bool { return len(waiters()) == count },
			10*worktreeAdmissionWait, time.Millisecond)
	}
	for _, each := range waiters() {
		require.False(t, each.isReady, "nothing may enter beside the running add")
	}
	turn.leave(worktreeAdmissionExclusive)
	<-entered
	require.Len(t, waiters(), 1)
	require.False(t, waiters()[0].isReady, "the second add is not woken by the first one's entry")
	turn.leave(worktreeAdmissionExclusive)
	<-entered
	require.Empty(t, waiters())
	turn.leave(worktreeAdmissionExclusive)
}

// setRemovalWindows sets a removal's bound and close window for one test.
func setRemovalWindows(t *testing.T, bound, closing time.Duration) {
	t.Helper()
	previousBound, previousClosing := worktreeAdmissionRemovalWaitBound, worktreeAdmissionRemovalCloseWindow
	worktreeAdmissionRemovalWaitBound, worktreeAdmissionRemovalCloseWindow = bound, closing
	t.Cleanup(func() {
		worktreeAdmissionRemovalWaitBound, worktreeAdmissionRemovalCloseWindow = previousBound, previousClosing
	})
}

// removalAdmission is a removal asking for its turn on another goroutine:
// entered receives its way out once it got in, refused why it did not.
type removalAdmission struct {
	entered chan func()
	refused chan error
}

func admitRemovalInBackground(admission *worktreeAdmission, dir string) removalAdmission {
	removal := removalAdmission{entered: make(chan func(), 1), refused: make(chan error, 1)}
	go func() {
		leave, err := admission.admit(WithRemovalOrder(context.Background(), RemovalAfterSlot), dir, admissionRemove, zerolog.Nop())
		if err != nil {
			removal.refused <- err
			return
		}
		removal.entered <- leave
	}()
	return removal
}

// isEnteredNow answers whether entered has a way out ready, taking it.
func isEnteredNow(entered <-chan func()) (func(), bool) {
	select {
	case leave := <-entered:
		return leave, true
	default:
		return nil, false
	}
}

// TestAFetchPassesAWaitingRemoval: a fetch that arrives while a removal waits
// for an earlier fetch runs at once instead of waiting behind the removal, so
// a slow fetch the removal waits for holds up no other fetch of the process;
// the removal still never runs beside a fetch: it enters once no fetch runs,
// and a fetch that arrives then waits for it. Time is the bubble's, so
// nothing here is decided by how fast the machine is.
func TestAFetchPassesAWaitingRemoval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		admission := newTestWorktreeAdmission()
		dir := t.TempDir()
		leaveSlow, err := admission.admit(t.Context(), dir, admissionFetch, zerolog.Nop())
		require.NoError(t, err)
		removal := admitRemovalInBackground(admission, dir)
		synctest.Wait()
		_, isEntered := isEnteredNow(removal.entered)
		require.False(t, isEntered, "the removal waits for the running fetch")

		passed := enterInBackground(admission, dir, admissionFetch)
		synctest.Wait()
		leavePassed, isEntered := isEnteredNow(passed)
		require.True(t, isEntered, "a fetch passes the waiting removal")
		leaveSlow()
		synctest.Wait()
		_, isEntered = isEnteredNow(removal.entered)
		require.False(t, isEntered, "the removal waits for the fetch that passed it")

		leavePassed()
		synctest.Wait()
		leaveRemoval, isEntered := isEnteredNow(removal.entered)
		require.True(t, isEntered, "the removal enters once no fetch runs")
		fetched := enterInBackground(admission, dir, admissionFetch)
		synctest.Wait()
		_, isEntered = isEnteredNow(fetched)
		require.False(t, isEntered, "a fetch waits for the running removal")
		leaveRemoval()
		synctest.Wait()
		leaveFetch, isEntered := isEnteredNow(fetched)
		require.True(t, isEntered, "the fetch enters once the removal ended")
		leaveFetch()
	})
}

// TestAnAddPassesAWaitingRemoval: the next task's checkout, added while the
// last task's removal waits for a fetch, does not wait for that removal: it
// enters once the fetch ended, and the removal once the add ended.
func TestAnAddPassesAWaitingRemoval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		admission := newTestWorktreeAdmission()
		dir := t.TempDir()
		leaveFetch, err := admission.admit(t.Context(), dir, admissionFetch, zerolog.Nop())
		require.NoError(t, err)
		removal := admitRemovalInBackground(admission, dir)
		synctest.Wait()
		added := enterInBackground(admission, dir, admissionAdd)
		synctest.Wait()
		_, isEntered := isEnteredNow(added)
		require.False(t, isEntered, "the add waits for the running fetch")

		leaveFetch()
		synctest.Wait()
		leaveAdd, isEntered := isEnteredNow(added)
		require.True(t, isEntered, "the add enters before the removal that arrived first")
		_, isEntered = isEnteredNow(removal.entered)
		require.False(t, isEntered, "the removal waits for the running add")
		leaveAdd()
		synctest.Wait()
		leaveRemoval, isEntered := isEnteredNow(removal.entered)
		require.True(t, isEntered, "the removal enters once nothing else runs or waits")
		leaveRemoval()
	})
}

// TestAWaitingRemovalGivesWayToEveryWaiterBehindIt: at a moment nothing runs,
// a removal that may still be passed does not enter while an add or a fetch
// that arrived after it waits, and each of those enters first, whichever of
// them looks first; once its close window opened it enters first. The
// background test above leaves that order to the wake-up order.
func TestAWaitingRemovalGivesWayToEveryWaiterBehindIt(t *testing.T) {
	for _, kind := range []worktreeAdmissionKind{worktreeAdmissionExclusive, worktreeAdmissionShared} {
		turn := newAdmissionTurn()
		removal := &admissionWaiter{kind: worktreeAdmissionRemoval, isPassable: true}
		behind := &admissionWaiter{kind: kind}
		turn.waiting = []*admissionWaiter{removal, behind}
		require.False(t, turn.mayEnterLocked(removal), "a passable removal gives way to a waiter of kind %d", kind)
		require.True(t, turn.mayEnterLocked(behind), "a waiter of kind %d passes the removal", kind)

		removal.isPassable = false
		require.True(t, turn.mayEnterLocked(removal), "a removal whose window closed enters first")
		require.False(t, turn.mayEnterLocked(behind), "a waiter of kind %d waits behind a removal whose window closed", kind)
	}
}

// TestARemovalIsNotStarvedByFetchesThatPassIt: fetches that overlap each
// other without a moment's break pass a waiting removal only until its close
// window opens; a fetch that arrives after that waits behind the removal, and
// the removal enters as soon as the fetches that passed it have ended, long
// before its bound.
func TestARemovalIsNotStarvedByFetchesThatPassIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		admission := newTestWorktreeAdmission()
		dir := t.TempDir()
		started := time.Now()
		running, err := admission.admit(t.Context(), dir, admissionFetch, zerolog.Nop())
		require.NoError(t, err)
		removal := admitRemovalInBackground(admission, dir)
		passWindow := worktreeAdmissionRemovalWaitBound - worktreeAdmissionRemovalCloseWindow
		for time.Since(started) < passWindow {
			// The next fetch starts before the last one ends.
			next := enterInBackground(admission, dir, admissionFetch)
			synctest.Wait()
			leaveNext, isEntered := isEnteredNow(next)
			require.True(t, isEntered, "a fetch passes the removal %s into its wait", time.Since(started))
			running()
			running = leaveNext
			time.Sleep(time.Second)
		}
		synctest.Wait()
		late := enterInBackground(admission, dir, admissionFetch)
		synctest.Wait()
		_, isEntered := isEnteredNow(late)
		require.False(t, isEntered, "a fetch that arrives in the close window waits behind the removal")
		running()
		synctest.Wait()
		leaveRemoval, isEntered := isEnteredNow(removal.entered)
		require.True(t, isEntered, "the removal enters once the fetches that passed it ended")
		require.Less(t, time.Since(started), worktreeAdmissionRemovalWaitBound, "within its bound")
		leaveRemoval()
		synctest.Wait()
		leaveLate, isEntered := isEnteredNow(late)
		require.True(t, isEntered, "the fetch behind the removal enters once it ended")
		leaveLate()
	})
}

// TestAFetchWaitsOnlyForTheCloseWindowOfOneBlockedRemoval: behind a fetch that never
// ends, a waiting removal lets every fetch pass until its close window, a
// fetch that arrives in the window waits behind it for no longer than what
// is left of the window, and the removal is refused at its bound without
// having run.
func TestAFetchWaitsOnlyForTheCloseWindowOfOneBlockedRemoval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		admission := newTestWorktreeAdmission()
		dir := t.TempDir()
		started := time.Now()
		leaveHung, err := admission.admit(t.Context(), dir, admissionFetch, zerolog.Nop())
		require.NoError(t, err)
		removal := admitRemovalInBackground(admission, dir)
		time.Sleep(worktreeAdmissionRemovalWaitBound - worktreeAdmissionRemovalCloseWindow - time.Second)
		synctest.Wait()
		passed := enterInBackground(admission, dir, admissionFetch)
		synctest.Wait()
		leavePassed, isEntered := isEnteredNow(passed)
		require.True(t, isEntered, "a fetch passes the removal until its close window")
		leavePassed()

		time.Sleep(2 * time.Second)
		late := enterInBackground(admission, dir, admissionFetch)
		lateAt := time.Now()
		synctest.Wait()
		_, isEntered = isEnteredNow(late)
		require.False(t, isEntered, "a fetch that arrives in the close window waits behind the removal")
		err = <-removal.refused
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.ErrorContains(t, err, "not run: the worktree removal waited")
		require.Equal(t, worktreeAdmissionRemovalWaitBound, time.Since(started), "refused at its bound")
		synctest.Wait()
		leaveLate, isEntered := isEnteredNow(late)
		require.True(t, isEntered, "the fetch behind the refused removal enters")
		require.LessOrEqual(t, time.Since(lateAt), worktreeAdmissionRemovalCloseWindow)
		leaveLate()
		leaveHung()
	})
}

// TestARemovalWaitingForAnotherProcessHoldsNothing: a removal waiting for
// another process's fetch before its close window holds neither the
// process's turn nor the lock file: a fetch of this process runs beside the
// other's, and a third process takes the file beside both, as its fetch does
// (and as its add would once those fetches end). The removal enters once no
// process fetches. This is what a removal waiting for another process kept
// before it took its turn alone, and what keeps it from stalling a run
// behind a slow fetch of another process.
func TestARemovalWaitingForAnotherProcessHoldsNothing(t *testing.T) {
	root := initRepoDir(t)
	lockFile := filepath.Join(root, ".git", worktreeAdmissionLockFileName)
	admission := newTestWorktreeAdmission()
	other, _, err := lockWorktreeAdmissionFile(t.Context(), lockFile, false)
	require.NoError(t, err)
	removal := admitRemovalInBackground(admission, root)
	assertStillWaiting(t, removal.entered, "a removal waits for another process's fetch")

	leaveFetch := requireEntered(t, enterInBackground(admission, root, admissionFetch),
		"a fetch of this process runs beside the other process's")
	asked, ask := context.WithCancel(t.Context())
	ask()
	third, _, err := lockWorktreeAdmissionFile(asked, lockFile, false)
	require.NoError(t, err, "a third process takes the lock file beside the waiting removal")
	require.NoError(t, unlockWorktreeAdmissionFile(third))
	require.NoError(t, unlockWorktreeAdmissionFile(other))
	assertStillWaiting(t, removal.entered, "the removal waits for this process's fetch")

	leaveFetch()
	requireEntered(t, removal.entered, "the removal enters once no process fetches")()
}
