// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// worktreeAdmissionWait is how long a test lets an invocation that must wait
// show that it does.
const worktreeAdmissionWait = 100 * time.Millisecond

// worktreeAdmissionFetches is how many fetches the race test makes beside the
// worktrees being added. Without the order about one fetch in twenty-five
// read a new worktree's HEAD while it was the null object id, so this many
// fail at least once with a probability of about 0.998.
const worktreeAdmissionFetches = 150

// TestWorktreeAdmissionOrdersAddsAgainstFetches: a worktree add waits for a
// running fetch, a fetch waits for a running worktree add, fetches run beside
// each other, and every other invocation never waits.
func TestWorktreeAdmissionOrdersAddsAgainstFetches(t *testing.T) {
	fetch := []string{"fetch", "--no-tags", "--", "origin"}
	add := []string{"worktree", "add", "--detach", "--", "dir", "HEAD"}
	var admission worktreeAdmission

	leaveFetch := admission.enter(fetch)
	leaveOtherFetch := admission.enter(fetch)
	leaveOtherFetch()
	for _, other := range [][]string{
		{"worktree", "remove", "--force", "--", "dir"}, {"worktree", "prune"}, {"rev-parse", "HEAD"}, {},
	} {
		admission.enter(other)()
	}
	added := enterInBackground(&admission, add)
	assertStillWaiting(t, added, "a worktree add waits for the running fetch")
	leaveFetch()
	leaveAdd := requireEntered(t, added, "the worktree add starts once the fetch ended")

	fetched := enterInBackground(&admission, fetch)
	assertStillWaiting(t, fetched, "a fetch waits for the running worktree add")
	leaveAdd()
	requireEntered(t, fetched, "the fetch starts once the worktree add ended")()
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
	source, _ := initRepo(t)
	runGit(t, source, "checkout", "-q", "-b", "dispat-admission")
	stop := make(chan struct{})
	worktrees := make(chan error, 1)
	go func() {
		checkout := filepath.Join(t.TempDir(), "checkout")
		for {
			select {
			case <-stop:
				worktrees <- nil
				return
			default:
			}
			plumbing := NewPlumbing(git)
			plumbing.WorktreeAdd(ctx, checkout, commit)
			plumbing.WorktreeRemove(ctx, checkout)
			if err := plumbing.Err(); err != nil {
				worktrees <- err
				return
			}
		}
	}()
	failed := 0
	var lastErr error
	for i := range worktreeAdmissionFetches {
		runGit(t, source, "commit", "-q", "--allow-empty", "-m", "beside "+strconv.Itoa(i))
		if err := git.FetchRefs(ctx, source, []string{"dispat-admission"}); err != nil {
			failed++
			lastErr = err
		}
	}
	close(stop)
	require.NoError(t, <-worktrees)
	assert.Zero(t, failed, "of %d fetches; the last failure: %v", worktreeAdmissionFetches, lastErr)
}

func revParseHead(t *testing.T, dir string) string {
	t.Helper()
	out := runGit(t, dir, "rev-parse", "HEAD")
	return out[:len(out)-1]
}

// enterInBackground enters the admission on another goroutine and hands over
// the way out once it got in.
func enterInBackground(admission *worktreeAdmission, args []string) <-chan func() {
	entered := make(chan func(), 1)
	go func() { entered <- admission.enter(args) }()
	return entered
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

func requireEntered(t *testing.T, entered <-chan func(), msg string) func() {
	t.Helper()
	select {
	case leave := <-entered:
		return leave
	case <-time.After(10 * worktreeAdmissionWait):
		require.FailNow(t, msg)
		return nil
	}
}
