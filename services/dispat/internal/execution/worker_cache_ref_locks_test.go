// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// leaveRefLock writes the lock file of a fetched branch's transport ref in a
// store, as a git ended in the middle of updating it leaves it, made at made.
func leaveRefLock(t *testing.T, store, branch string, made time.Time) string {
	t.Helper()
	lock := filepath.Join(store, filepath.FromSlash(gitx.TransportRefPrefix), branch) + ".lock"
	require.NoError(t, os.MkdirAll(filepath.Dir(lock), 0o755))
	require.NoError(t, os.WriteFile(lock, nil, 0o644))
	require.NoError(t, os.Chtimes(lock, made, made))
	return lock
}

// TestNodeCacheRecoversTheRefLocksAnEndedProcessLeft: a node that starts on
// a cache an ended process left a ref lock in removes the lock, where it
// would otherwise fail every fetch of that ref for as long as the file stays;
// a lock that turns up later is removed by the fetch it stops, which is then
// made once more. A lock young enough that a running git may hold it is left,
// and a store no node claimed, a checkout another process may use, is never
// touched. Both ways a mailbox is reached are covered: the repository path
// and the file:// address that goes through git's transport.
func TestNodeCacheRecoversTheRefLocksAnEndedProcessLeft(t *testing.T) {
	for _, address := range []struct {
		name   string
		format func(string) string
	}{
		{"path", func(endpoint string) string { return endpoint }},
		{"file URL", func(endpoint string) string { return "file://" + endpoint }},
	} {
		t.Run(address.name, func(t *testing.T) {
			f := newCacheFixture(t)
			ctx := t.Context()
			endpoint := address.format(f.node.endpoint)
			var log bytes.Buffer
			mailbox := NewGitMailbox(endpoint, f.node.git, f.node.signer, zerolog.New(&log))
			f.worker.Mailbox = mailbox
			_, snapshot := f.offerTask(t, 1)
			branch := snapshot.Branch
			ref := gitx.TransportRefPrefix + branch
			abandoned := time.Now().Add(-time.Hour)
			lock := leaveRefLock(t, f.node.store, branch, abandoned)

			require.Error(t, mailbox.Fetch(ctx, []string{branch}), "an unclaimed store's lock is left alone")
			assert.FileExists(t, lock)
			// A few seconds old, a lock a running git may still hold.
			young := time.Now().Add(-abandonedRefLockAge / 2)
			youngLock := leaveRefLock(t, f.node.store, "dispat-young", young)

			f.worker.clearLeftoverRefs(ctx)
			assert.NoFileExists(t, lock, "the node removed the lock when it started")
			assert.FileExists(t, youngLock, "and left the one a running git may hold")
			assertRemovalLogged(t, &log, ref)
			require.NoError(t, mailbox.Fetch(ctx, []string{branch}))

			runGitIn(t, f.node.store, "update-ref", "-d", ref)
			lock = leaveRefLock(t, f.node.store, branch, abandoned)
			require.NoError(t, mailbox.Fetch(ctx, []string{branch}), "the fetch removed the lock it met and was made again")
			assert.NoFileExists(t, lock)
			assertRemovalLogged(t, &log, ref)
			assert.Equal(t, snapshot.ExpectedOld, runGitIn(t, f.node.store, "rev-parse", ref)[:len(snapshot.ExpectedOld)])

			runGitIn(t, f.node.store, "update-ref", "-d", ref)
			lock = leaveRefLock(t, f.node.store, branch, time.Now().Add(-abandonedRefLockAge/2))
			require.Error(t, mailbox.Fetch(ctx, []string{branch}), "a lock a running git may hold is not removed")
			assert.FileExists(t, lock)
		})
	}
}

// assertRemovalLogged checks that the last line logged is the info line of a
// removed lock naming ref, and empties the log.
func assertRemovalLogged(t *testing.T, log *bytes.Buffer, ref string) {
	t.Helper()
	var found bool
	for line := range strings.Lines(log.String()) {
		if strings.Contains(line, mailboxAbandonedRefLocksRemovedMessage) {
			found = true
			assert.Contains(t, line, `"level":"info"`)
			assert.Contains(t, line, `"refs":["`+ref+`"]`)
		}
	}
	assert.True(t, found, "the removal of %s was logged", ref)
	log.Reset()
}

// TestANodeRestartedSoonAfterAKillClearsItsCache: a node that starts within
// abandonedRefLockAge of the kill that left a ref lock finds the lock too
// young to remove, and the removal of the refs the earlier process fetched
// fails on it. The node waits for the lock to age, once, removes it, and
// removes the refs, where it would otherwise keep them for as long as it ran.
// The lock is dated so that it turns old moments after the start.
func TestANodeRestartedSoonAfterAKillClearsItsCache(t *testing.T) {
	f := newCacheFixture(t)
	ctx := t.Context()
	_, snapshot := f.offerTask(t, 1)
	require.NoError(t, f.worker.Mailbox.Fetch(ctx, []string{snapshot.Branch}))
	require.Equal(t, 1, measureCache(t, f.node.store).refs)
	lock := leaveRefLock(t, f.node.store, snapshot.Branch, time.Now().Add(-abandonedRefLockAge+refLockAgingSoon))

	f.worker.clearLeftoverRefs(ctx)

	assert.NoFileExists(t, lock, "the lock was removed once it aged")
	assert.Zero(t, measureCache(t, f.node.store).refs, "the refs were removed after it")
}

// refLockAgingSoon is how long before it turns abandoned a test dates a
// young lock it wants the node to wait for.
const refLockAgingSoon = 300 * time.Millisecond

// TestANodeRetriesItsCacheClearWhenTheLockHolderFinishes: the young lock the
// start-up removal failed on is removed by the git that held it while the
// node waits. The sweep after the wait then finds nothing, and the node
// still removes the refs, where it used to give up and warn.
func TestANodeRetriesItsCacheClearWhenTheLockHolderFinishes(t *testing.T) {
	f := newCacheFixture(t)
	ctx := t.Context()
	var log bytes.Buffer
	f.worker.Log = zerolog.New(&log)
	_, snapshot := f.offerTask(t, 1)
	require.NoError(t, f.worker.Mailbox.Fetch(ctx, []string{snapshot.Branch}))
	lock := leaveRefLock(t, f.node.store, snapshot.Branch, time.Now().Add(-abandonedRefLockAge+4*refLockAgingSoon))
	holderDone := make(chan struct{})
	go func() {
		defer close(holderDone)
		time.Sleep(refLockAgingSoon)
		assert.NoError(t, os.Remove(lock), "the holder removes its own lock")
	}()

	f.worker.clearLeftoverRefs(ctx)
	<-holderDone

	assert.Zero(t, measureCache(t, f.node.store).refs, "the refs were removed after the wait")
	assert.NotContains(t, log.String(), "were not removed")
}

// TestANodeCacheRecoversAStalePackedRefsLock: a git killed while it rewrites
// the packed refs leaves packed-refs.lock and packed-refs.new, and either
// fails every ref removal and every compaction of the cache, though fetches
// still work. A node removes abandoned ones when it starts and before it
// compacts its idle cache, so both succeed.
func TestANodeCacheRecoversAStalePackedRefsLock(t *testing.T) {
	f := newCacheFixture(t)
	ctx := t.Context()
	var log bytes.Buffer
	f.worker.Log = zerolog.New(&log)
	_, snapshot := f.offerTask(t, 1)
	require.NoError(t, f.worker.Mailbox.Fetch(ctx, []string{snapshot.Branch}))
	runGitIn(t, f.node.store, "pack-refs", "--all")
	packed := filepath.Join(f.node.store, "packed-refs.lock")
	rewrite := filepath.Join(f.node.store, "packed-refs.new")
	abandoned := time.Now().Add(-time.Hour)
	leaveStaleFile(t, packed, abandoned)
	leaveStaleFile(t, rewrite, abandoned)

	f.worker.clearLeftoverRefs(ctx)

	assert.NoFileExists(t, packed, "the node removed the lock when it started")
	assert.NoFileExists(t, rewrite, "and the unfinished rewrite")
	assert.Zero(t, measureCache(t, f.node.store).refs, "and removed the refs after them")
	assert.NotContains(t, log.String(), "were not removed")

	branch, next := f.offerTask(t, 2)
	require.True(t, f.worker.tick(ctx))
	f.closeTask(t, branch, next)
	f.worker.tick(ctx)
	leaveStaleFile(t, packed, abandoned)
	leaveStaleFile(t, rewrite, abandoned)
	log.Reset()
	compactIdle(t, f.worker)
	assert.NoFileExists(t, packed, "the idle node removed the lock before it compacted the cache")
	assert.NoFileExists(t, rewrite)
	assert.NotContains(t, log.String(), "was not compacted")
}

// leaveStaleFile writes an empty file at path, made at made.
func leaveStaleFile(t *testing.T, path string, made time.Time) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, nil, 0o644))
	require.NoError(t, os.Chtimes(path, made, made))
}
