// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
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

// lockStore is a node cache laid out as a node keeps it, <state>/cache/<store>,
// with the times its tests date lock files by.
type lockStore struct {
	git   *LocalGitx
	state string
	// now is the madeBefore of a sweep; earlier is an hour before it.
	now     time.Time
	earlier time.Time
}

func newLockStore(t *testing.T) lockStore {
	t.Helper()
	state := t.TempDir()
	git := &LocalGitx{Dir: filepath.Join(state, "cache", "store.git"), Log: zerolog.Nop()}
	require.NoError(t, os.MkdirAll(git.Dir, 0o755))
	require.NoError(t, git.InitBareStore(t.Context()))
	require.NoError(t, os.MkdirAll(filepath.Join(git.Dir, filepath.FromSlash(TransportRefPrefix)), 0o755))
	now := time.Now()
	return lockStore{git: git, state: state, now: now, earlier: now.Add(-time.Hour)}
}

// leaveLockFile writes an empty regular file at path, made at made.
func leaveLockFile(t *testing.T, path string, made time.Time) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, nil, 0o644))
	require.NoError(t, os.Chtimes(path, made, made))
}

// TestRefLockRemovalNeverLeavesTheTransportNamespace: a branch name git
// would refuse as a ref, one climbing out of the namespace, an absolute one
// or one ending in .lock, removes nothing with either rule, not even the
// lock of a good name beside it; every lock outside the namespace stays,
// the node's own claim on its state folder above all.
func TestRefLockRemovalNeverLeavesTheTransportNamespace(t *testing.T) {
	store := newLockStore(t)
	outside := []string{
		filepath.Join(store.state, "worker.lock"),
		filepath.Join(store.state, "cache", "worker.lock"),
		filepath.Join(store.git.Dir, packedRefsLockName),
		joinRefLockPath(store.git.Dir, "refs/heads/main"),
		filepath.Join(store.state, "abs.lock"),
	}
	for _, path := range outside {
		leaveLockFile(t, path, store.earlier)
	}
	good := joinRefLockPath(store.git.Dir, TransportRefPrefix+"good")
	leaveLockFile(t, good, store.earlier)
	// A lock dated after the start is one the ended-fetch rule removes.
	fresh := joinRefLockPath(store.git.Dir, TransportRefPrefix+"fresh")
	leaveLockFile(t, fresh, store.now)

	for _, name := range []string{
		"../../../../worker", "../../../worker", "../../packed-refs", "../heads/main",
		filepath.ToSlash(filepath.Join(store.state, "abs")), "/abs", "good.lock", `..\heads\main`,
	} {
		_, err := store.git.RemoveAbandonedRefLocks(t.Context(), []string{"good", name}, store.now)
		assert.Error(t, err, name)
		store.git.removeEndedFetchLocks(t.Context(), []string{"fresh", name}, store.earlier)
	}

	for _, path := range append(outside, good, fresh) {
		assert.FileExists(t, path, "a refused name removes nothing")
	}
	sweep, err := store.git.RemoveAbandonedRefLocks(t.Context(), nil, store.now)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{packedRefsRefName, TransportRefPrefix + "good"}, sweep.Removed)
	for _, path := range outside {
		if path != filepath.Join(store.git.Dir, packedRefsLockName) {
			assert.FileExists(t, path, "a sweep of the namespace stays in it")
		}
	}
}

// TestAbandonedRefLocksAreTheOnesMadeBeforeTheLimit: a sweep removes the
// locks made before the time it is given, nested ones included, and leaves
// those made after it, a future-dated one too, answering when the youngest
// kept was made. No wall time passes between the dates and the limit.
func TestAbandonedRefLocksAreTheOnesMadeBeforeTheLimit(t *testing.T) {
	store := newLockStore(t)
	limit := store.now.Add(-10 * time.Second)
	old := joinRefLockPath(store.git.Dir, TransportRefPrefix+"old")
	nested := joinRefLockPath(store.git.Dir, TransportRefPrefix+"group/nested")
	young := joinRefLockPath(store.git.Dir, TransportRefPrefix+"young")
	future := joinRefLockPath(store.git.Dir, TransportRefPrefix+"future")
	leaveLockFile(t, old, limit.Add(-time.Second))
	leaveLockFile(t, nested, limit.Add(-time.Second))
	leaveLockFile(t, young, limit.Add(time.Second))
	leaveLockFile(t, future, store.now.Add(time.Hour))

	named, err := store.git.RemoveAbandonedRefLocks(t.Context(), []string{"old", "young", "missing"}, limit)
	require.NoError(t, err)
	assert.Equal(t, []string{TransportRefPrefix + "old"}, named.Removed)
	assert.WithinDuration(t, limit.Add(time.Second), named.LastKept, time.Second)
	assert.NoFileExists(t, old)

	all, err := store.git.RemoveAbandonedRefLocks(t.Context(), nil, limit)
	require.NoError(t, err)
	assert.Equal(t, []string{TransportRefPrefix + "group/nested"}, all.Removed)
	assert.WithinDuration(t, store.now.Add(time.Hour), all.LastKept, time.Second)
	assert.FileExists(t, young)
	assert.FileExists(t, future)

	again, err := store.git.RemoveAbandonedRefLocks(t.Context(), []string{"old"}, limit)
	require.NoError(t, err)
	assert.Empty(t, again.Removed, "a lock already gone is not counted")
}

// TestANewBareStoreKeepsItsRefsAsFiles: a new node cache keeps its refs as
// loose and packed files, the format whose abandoned locks a node can find,
// also where the operator's git configuration asks for reftable.
func TestANewBareStoreKeepsItsRefsAsFiles(t *testing.T) {
	config := filepath.Join(t.TempDir(), "gitconfig")
	require.NoError(t, os.WriteFile(config, []byte("[init]\n\tdefaultRefFormat = reftable\n"), 0o644))
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	git := &LocalGitx{Dir: t.TempDir(), Log: zerolog.Nop()}

	require.NoError(t, git.InitBareStore(t.Context()))

	assert.NoDirExists(t, filepath.Join(git.Dir, "reftable"))
	assert.DirExists(t, filepath.Join(git.Dir, "refs", "heads"))
}

// TestAReftableBareStoreStaysUsable: a node cache made in the reftable
// format before new stores were pinned to files is reopened at every start,
// and stays a reftable repository git still opens, rather than one whose
// repository version a re-init reset under its reftable extension.
func TestAReftableBareStoreStaysUsable(t *testing.T) {
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "--bare", "--quiet", "--ref-format=reftable", dir).CombinedOutput(); err != nil {
		t.Skipf("this git makes no reftable repository: %v: %s", err, out)
	}
	git := &LocalGitx{Dir: dir, Log: zerolog.Nop()}

	require.NoError(t, git.InitBareStore(t.Context()))
	require.NoError(t, git.InitBareStore(t.Context()), "the store is reopened at the next start")

	assert.Equal(t, "reftable", strings.TrimSpace(runGit(t, dir, "rev-parse", "--show-ref-format")))
	_, err := git.ClearTransportRefs(t.Context())
	require.NoError(t, err, "git still opens the store")
}

// TestAKilledPackedRefsRewriteIsRemovedWithItsLock: a git killed while it
// rewrites the packed refs leaves packed-refs.new beside packed-refs.lock,
// and git refuses every later rewrite while it is there. A sweep removes an
// abandoned one with or without its lock, and never while a young lock says
// a live git is writing it.
func TestAKilledPackedRefsRewriteIsRemovedWithItsLock(t *testing.T) {
	limit := time.Now().Add(-10 * time.Second)
	for _, scenario := range []struct {
		name          string
		lock          time.Time
		rewrite       time.Time
		wantRemoved   []string
		isRewriteKept bool
	}{
		{"both abandoned", limit.Add(-time.Minute), limit.Add(-time.Minute),
			[]string{packedRefsRewriteName, packedRefsRefName}, false},
		{"the lock already gone", time.Time{}, limit.Add(-time.Minute), []string{packedRefsRewriteName}, false},
		{"a live rewrite", limit.Add(time.Second), limit.Add(-time.Minute), nil, true},
		{"a young rewrite", time.Time{}, limit.Add(time.Second), nil, true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			store := newLockStore(t)
			lock := filepath.Join(store.git.Dir, packedRefsLockName)
			rewrite := filepath.Join(store.git.Dir, packedRefsRewriteName)
			if !scenario.lock.IsZero() {
				leaveLockFile(t, lock, scenario.lock)
			}
			leaveLockFile(t, rewrite, scenario.rewrite)

			sweep, err := store.git.RemoveAbandonedRefLocks(t.Context(), nil, limit)

			require.NoError(t, err)
			assert.Equal(t, scenario.wantRemoved, sweep.Removed)
			if scenario.isRewriteKept {
				assert.FileExists(t, rewrite)
			} else {
				assert.NoFileExists(t, rewrite)
			}
		})
	}
}
