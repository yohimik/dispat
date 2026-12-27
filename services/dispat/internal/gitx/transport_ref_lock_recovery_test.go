// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTransportLockSweepRecoversWhenItsBareStoreIsReachable(t *testing.T) {
	ctx := t.Context()
	store := newLockStore(t)
	handle := filepath.Join(t.TempDir(), "cache")
	git := &LocalGitx{Dir: handle}
	branch := "capture"
	lock := joinRefLockPath(store.git.Dir, TransportRefPrefix+branch)
	leaveLockFile(t, lock, store.earlier)

	for _, branches := range [][]string{nil, {branch}} {
		sweep, err := git.RemoveAbandonedRefLocks(ctx, branches, store.now)
		require.NoError(t, err)
		require.Empty(t, sweep.Removed)
	}
	require.NoError(t, os.Symlink(filepath.Base(handle), handle))
	for _, branches := range [][]string{nil, {branch}} {
		sweep, err := git.RemoveAbandonedRefLocks(ctx, branches, store.now)
		require.ErrorContains(t, err, "resolving the ref folder")
		require.Empty(t, sweep.Removed)
		require.FileExists(t, lock)
	}

	require.NoError(t, os.Remove(handle))
	require.NoError(t, os.Symlink(store.git.Dir, handle))
	sweep, err := git.RemoveAbandonedRefLocks(ctx, []string{branch}, store.now)
	require.NoError(t, err)
	require.Equal(t, []string{TransportRefPrefix + branch}, sweep.Removed)
	require.NoFileExists(t, lock)
}

func TestTransportLockSweepLeavesAWorktreeAndItsTransportLockIntact(t *testing.T) {
	f := newTransportFixture(t)
	ctx := t.Context()
	store := newLockStore(t)
	branch := "capture"
	lock := joinRefLockPath(f.root, TransportRefPrefix+branch)
	leaveLockFile(t, lock, store.earlier)

	sweep, err := f.git.RemoveAbandonedRefLocks(ctx, []string{branch}, store.now)
	require.ErrorContains(t, err, "not a bare object store")
	require.Empty(t, sweep.Removed)
	require.FileExists(t, lock)
	require.Equal(t, f.second+"\n", runGit(t, f.root, "rev-parse", "HEAD"))
	bareLock := joinRefLockPath(store.git.Dir, TransportRefPrefix+branch)
	leaveLockFile(t, bareLock, store.earlier)
	sweep, err = store.git.RemoveAbandonedRefLocks(ctx, []string{branch}, store.now)
	require.NoError(t, err)
	require.Equal(t, []string{TransportRefPrefix + branch}, sweep.Removed)
	require.NoFileExists(t, bareLock)
	require.FileExists(t, lock)
}
