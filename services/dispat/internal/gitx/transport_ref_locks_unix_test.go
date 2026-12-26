// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build unix

package gitx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// killingRefHook is a reference-transaction hook that kills the git that runs
// it once, at the prepared step of the update of one ref: git holds that
// ref's lock then, and a killed git removes nothing.
const killingRefHook = `#!/bin/sh
[ "$1" = prepared ] || exit 0
grep -q "$DISPAT_TEST_KILLED_REF" || exit 0
rm -f "$0"
kill -KILL "$PPID"
`

// TestAnEndedFetchLeavesNoRefLockBehind: a fetch ended while it updates its
// refs, here killed while it holds the lock of its second ref, leaves no lock
// of its own behind, so the next fetch of the same refs succeeds, also in a
// node's own cache. A lock that was there before the fetch started is not
// the fetch's, and stays.
func TestAnEndedFetchLeavesNoRefLockBehind(t *testing.T) {
	for _, isNodeCache := range []bool{false, true} {
		t.Run(fmt.Sprintf("node cache %v", isNodeCache), func(t *testing.T) {
			requireEndedFetchLeavesNoRefLock(t, isNodeCache)
		})
	}
}

// requireEndedFetchLeavesNoRefLock is TestAnEndedFetchLeavesNoRefLockBehind
// for a repository marked as a node's cache or not.
func requireEndedFetchLeavesNoRefLock(t *testing.T, isNodeCache bool) {
	f := newTransportFixture(t)
	ctx := t.Context()
	branches := []string{"dispat-task-run-a", "dispat-task-run-b", "dispat-task-run-c"}
	cache := &LocalGitx{Dir: filepath.Join(t.TempDir(), "cache.git"), Log: zerolog.Nop()}
	if isNodeCache {
		cache.MarkDispensableCache()
	}
	require.NoError(t, os.MkdirAll(cache.Dir, 0o755))
	require.NoError(t, cache.InitBareStore(ctx))
	remote := "file://" + f.bare
	for _, branch := range branches {
		require.NoError(t, f.git.PushCreate(ctx, f.bare, f.first, branch))
	}
	require.NoError(t, cache.FetchRefs(ctx, remote, branches))
	for _, branch := range branches {
		require.NoError(t, f.git.PushAdvance(ctx, f.bare, f.second, branch, f.first))
	}
	hook := filepath.Join(cache.Dir, "hooks", "reference-transaction")
	require.NoError(t, os.WriteFile(hook, []byte(killingRefHook), 0o755))
	t.Setenv("DISPAT_TEST_KILLED_REF", TransportRefPrefix+branches[1])
	namespace := filepath.Join(cache.Dir, filepath.FromSlash(TransportRefPrefix))
	olderLock := filepath.Join(namespace, branches[2]) + refLockSuffix
	require.NoError(t, os.WriteFile(olderLock, nil, 0o644))
	earlier := time.Now().Add(-time.Hour)
	require.NoError(t, os.Chtimes(olderLock, earlier, earlier))

	err := cache.FetchRefs(ctx, remote, branches)

	require.Error(t, err, "the fetch was killed")
	assert.NoFileExists(t, hook, "the hook ran")
	assert.NoFileExists(t, filepath.Join(namespace, branches[1])+refLockSuffix,
		"the killed fetch's own lock was removed")
	assert.FileExists(t, olderLock, "a lock made before the fetch started is not the fetch's")
	require.NoError(t, os.Remove(olderLock))
	require.NoError(t, cache.FetchRefs(ctx, remote, branches), "the next fetch of the same refs succeeds")
	for _, branch := range branches {
		assert.Equal(t, f.second,
			strings.TrimSpace(runGit(t, cache.Dir, "rev-parse", TransportRefPrefix+branch)), branch)
	}
}

// leavingRefHook is a reference-transaction hook that, at the prepared step
// of the update of one ref, says so and outlives the git that runs it: it
// ignores the SIGTERM that stops the fetch, waits for git to be gone, and
// then leaves the lock of that ref behind, as a git ended at the wrong
// instant of its own cleanup does.
const leavingRefHook = `#!/bin/sh
[ "$1" = prepared ] || exit 0
grep -q "$DISPAT_TEST_ENDED_REF" || exit 0
rm -f "$0"
trap '' TERM
: > "$DISPAT_TEST_HOOK_READY"
while kill -0 "$PPID" 2>/dev/null; do sleep 0.01; done
: > "$DISPAT_TEST_LEFT_LOCK"
`

// refLockHookPoll is how often a test looks for the hook's signal.
const refLockHookPoll = 10 * time.Millisecond

// TestACancelledFetchLeavesNoRefLockBehind: a fetch whose caller's context
// ends while it updates its refs, the way a stopping node ends the poll's
// fetch, is stopped by SIGTERM; a lock left behind then is removed, so the
// next fetch of the same refs succeeds.
func TestACancelledFetchLeavesNoRefLockBehind(t *testing.T) {
	f := newTransportFixture(t)
	branches := []string{"dispat-task-run-a", "dispat-task-run-b"}
	cache := &LocalGitx{Dir: filepath.Join(t.TempDir(), "cache.git"), Log: zerolog.Nop()}
	require.NoError(t, os.MkdirAll(cache.Dir, 0o755))
	require.NoError(t, cache.InitBareStore(t.Context()))
	remote := "file://" + f.bare
	for _, branch := range branches {
		require.NoError(t, f.git.PushCreate(t.Context(), f.bare, f.first, branch))
	}
	hook := filepath.Join(cache.Dir, "hooks", "reference-transaction")
	require.NoError(t, os.WriteFile(hook, []byte(leavingRefHook), 0o755))
	ready := filepath.Join(t.TempDir(), "ready")
	left := joinRefLockPath(cache.Dir, TransportRefPrefix+branches[1])
	t.Setenv("DISPAT_TEST_ENDED_REF", TransportRefPrefix+branches[1])
	t.Setenv("DISPAT_TEST_HOOK_READY", ready)
	t.Setenv("DISPAT_TEST_LEFT_LOCK", left)
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		defer cancel()
		for {
			if _, err := os.Stat(ready); err == nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(refLockHookPoll):
			}
		}
	}()

	err := cache.FetchRefs(ctx, remote, branches)

	require.Error(t, err, "the fetch was stopped")
	require.FileExists(t, ready, "the hook ran and the fetch was stopped there")
	assert.NoFileExists(t, left, "the lock the stopped fetch left was removed")
	require.NoError(t, cache.FetchRefs(t.Context(), remote, branches), "the next fetch of the same refs succeeds")
}

// TestOnlyASignalledFetchIsEnded: a git ended by a signal is an ended fetch
// whose locks may be left; one that exited by itself removed its own, also
// when the caller's context ended meanwhile, and so is never one; neither is
// a fetch that never started.
func TestOnlyASignalledFetchIsEnded(t *testing.T) {
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	exited := exec.Command("sh", "-c", "exit 1").Run()
	killed := exec.Command("sh", "-c", "kill -KILL $$").Run()

	assert.True(t, isEndedFetch(t.Context(), killed), "killed")
	assert.True(t, isEndedFetch(ended, killed), "killed, context ended")
	assert.False(t, isEndedFetch(ended, exited), "exited by itself, context ended")
	assert.False(t, isEndedFetch(t.Context(), exited), "exited by itself")
	assert.False(t, isEndedFetch(ended, errors.New("refused")), "never started")
}

// TestRefLockRemovalLeavesWhatIsNotARegularLockFile: neither rule removes a
// symbolic link or a folder named like a lock, nor what a link points to.
func TestRefLockRemovalLeavesWhatIsNotARegularLockFile(t *testing.T) {
	store := newLockStore(t)
	outside := filepath.Join(t.TempDir(), "target.lock")
	leaveLockFile(t, outside, store.earlier)
	link := joinRefLockPath(store.git.Dir, TransportRefPrefix+"link")
	require.NoError(t, os.Symlink(outside, link))
	folder := joinRefLockPath(store.git.Dir, TransportRefPrefix+"folder")
	require.NoError(t, os.MkdirAll(folder, 0o755))
	require.NoError(t, os.Chtimes(folder, store.earlier, store.earlier))

	store.git.removeEndedFetchLocks(t.Context(), []string{"link", "folder"}, store.earlier)
	named, err := store.git.RemoveAbandonedRefLocks(t.Context(), []string{"link", "folder"}, store.now)
	require.NoError(t, err)
	all, err := store.git.RemoveAbandonedRefLocks(t.Context(), nil, store.now)
	require.NoError(t, err)

	assert.Empty(t, named.Removed)
	assert.Empty(t, all.Removed)
	for _, path := range []string{link, folder, outside} {
		_, err := os.Lstat(path)
		assert.NoError(t, err, path)
	}
}

// TestRefLockRemovalFollowsNoLinkOutOfTheNamespace: a folder below the
// transport namespace, the namespace itself, or the refs folder above it
// that is a symbolic link to somewhere else makes neither rule remove the
// lock-named file at the link's target; a named call refuses the whole list.
// A store reached through a link of its own is still swept.
func TestRefLockRemovalFollowsNoLinkOutOfTheNamespace(t *testing.T) {
	for _, shape := range []struct {
		name   string
		link   func(store lockStore, target string) string
		branch string
	}{
		{"a linked folder in the namespace", func(store lockStore, target string) string {
			return filepath.Join(store.git.Dir, filepath.FromSlash(TransportRefPrefix), "link")
		}, "link/victim"},
		{"a linked namespace", func(store lockStore, target string) string {
			namespace := filepath.Join(store.git.Dir, filepath.FromSlash(TransportRefPrefix))
			require.NoError(t, os.Remove(namespace))
			return namespace
		}, "victim"},
		{"a linked refs folder", func(store lockStore, target string) string {
			refs := filepath.Join(store.git.Dir, "refs")
			require.NoError(t, os.RemoveAll(refs))
			require.NoError(t, os.MkdirAll(filepath.Join(target, "dispat-transport"), 0o755))
			leaveLockFile(t, filepath.Join(target, "dispat-transport", "victim.lock"), store.earlier)
			return refs
		}, "victim"},
	} {
		t.Run(shape.name, func(t *testing.T) {
			store := newLockStore(t)
			target := t.TempDir()
			victim := filepath.Join(target, "victim.lock")
			leaveLockFile(t, victim, store.earlier)
			require.NoError(t, os.Symlink(target, shape.link(store, target)))
			victims := []string{victim}
			if shape.name == "a linked refs folder" {
				victims = append(victims, filepath.Join(target, "dispat-transport", "victim.lock"))
			}

			named, err := store.git.RemoveAbandonedRefLocks(t.Context(), []string{shape.branch}, store.now)
			// Started before the victim was made, so the ended-fetch rule
			// would take it as the fetch's own.
			store.git.removeEndedFetchLocks(t.Context(), []string{shape.branch}, store.earlier.Add(-time.Hour))
			all, sweepErr := store.git.RemoveAbandonedRefLocks(t.Context(), nil, store.now)

			assert.Error(t, err, "a named call through a link is refused")
			assert.Empty(t, named.Removed)
			require.NoError(t, sweepErr)
			assert.Empty(t, all.Removed)
			for _, path := range victims {
				assert.FileExists(t, path, "nothing at the link's target is removed")
			}
		})
	}
	t.Run("a store reached through a link", func(t *testing.T) {
		store := newLockStore(t)
		link := filepath.Join(t.TempDir(), "store.git")
		require.NoError(t, os.Symlink(store.git.Dir, link))
		lock := joinRefLockPath(store.git.Dir, TransportRefPrefix+"group/old")
		leaveLockFile(t, lock, store.earlier)
		linked := &LocalGitx{Dir: link, Log: zerolog.Nop()}

		sweep, err := linked.RemoveAbandonedRefLocks(t.Context(), []string{"group/old"}, store.now)

		require.NoError(t, err)
		assert.Equal(t, []string{TransportRefPrefix + "group/old"}, sweep.Removed)
		assert.NoFileExists(t, lock)
	})
}

// TestAnEndedCacheFetchKeepsWhatItRemoved: a node's cache fetch that
// removed a cut file and was then ended while it ran again keeps the removed
// object, so the next fetch refetches it and its tip is readable.
func TestAnEndedCacheFetchKeepsWhatItRemoved(t *testing.T) {
	f := newFetchFixture(t)
	objects := filepath.Join(f.checkout, ".git", "objects")
	tree := revParse(t, f.root, f.third+"^{tree}")
	truncateLooseObject(t, f, objects, tree)
	hook := filepath.Join(f.checkout, ".git", "hooks", "reference-transaction")
	require.NoError(t, os.MkdirAll(filepath.Dir(hook), 0o755))
	require.NoError(t, os.WriteFile(hook, []byte(killingRefHook), 0o755))
	t.Setenv("DISPAT_TEST_KILLED_REF", TransportRefPrefix+"dispat-a")
	git, log := newFetchingGitx(f.checkout)
	git.MarkDispensableCache()
	defer git.CloseObjectReader()
	defer git.CloseLocalRemotes()
	if !isRefetchVersion(git.GitVersion(t.Context())) {
		t.Skip("a git without --refetch keeps failing over the removed tree")
	}

	require.Error(t, git.FetchRefs(t.Context(), "file://"+f.bare, []string{"dispat-a"}), log.String())
	assert.NoFileExists(t, hook, "the run again was ended")
	require.Len(t, git.cacheRepair.list(), 1, log.String())
	assert.Equal(t, tree, git.cacheRepair.list()[0].oid)
	require.NoError(t, git.FetchRefs(t.Context(), "file://"+f.bare, []string{"dispat-a"}), log.String())
	requireReadableGraph(t, f.checkout, f.third)
	assert.Empty(t, git.cacheRepair.list())
}
