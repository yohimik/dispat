// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestRemoteRefStampChangesWithEveryBranchMoveWithoutAProcess: a local
// mailbox's stamp differs after a branch is created, moved, packed and
// deleted, stays equal while nothing moves, and is taken without starting git.
func TestRemoteRefStampChangesWithEveryBranchMoveWithoutAProcess(t *testing.T) {
	f := newLocalRemoteFixture(t)
	git, _ := newLoggedGitx(f.root)
	_, err := git.ListRemoteHeads(t.Context(), f.bare, "refs/heads/dispat-a")
	require.NoError(t, err, "the first listing judges the remote")

	started := GitInvocations()
	stamp, isStamped := git.ResolveRemoteRefStamp(t.Context(), f.bare)
	require.True(t, isStamped, "a bare repository on this machine is stamped")
	again, _ := git.ResolveRemoteRefStamp(t.Context(), f.bare)
	require.Equal(t, stamp, again, "nothing moved")
	require.Equal(t, started, GitInvocations(), "a stamp starts no git process")

	moves := []struct {
		name    string
		command []string
	}{
		{name: "created", command: []string{"update-ref", "refs/heads/dispat-new", f.first}},
		{name: "moved", command: []string{"update-ref", "refs/heads/dispat-new", f.second}},
		{name: "moved below a folder", command: []string{"update-ref", "refs/heads/dispat-b/c", f.second}},
		{name: "packed", command: []string{"pack-refs", "--all"}},
		{name: "deleted", command: []string{"update-ref", "-d", "refs/heads/dispat-new"}},
	}
	for _, move := range moves {
		runGit(t, f.bare, move.command...)
		next, isNextStamped := git.ResolveRemoteRefStamp(t.Context(), f.bare)
		require.True(t, isNextStamped)
		require.NotEqual(t, stamp, next, "a branch %s changes the stamp", move.name)
		stamp = next
	}
}

// TestRemoteRefStampIsNotOfferedForATransportRemote: a remote reached through
// the transport has no stamp, so its reader keeps its own rhythm.
func TestRemoteRefStampIsNotOfferedForATransportRemote(t *testing.T) {
	f := newLocalRemoteFixture(t)
	git, _ := newLoggedGitx(f.root)
	_, isStamped := git.ResolveRemoteRefStamp(t.Context(), "file://"+f.bare)
	require.False(t, isStamped)
}

// TestRefStorageStampGivesUpOnAnOversizedFolder: past the entry bound the
// stamp is refused rather than read at any cost.
func TestRefStorageStampGivesUpOnAnOversizedFolder(t *testing.T) {
	f := newLocalRemoteFixture(t)
	refs := make(map[string]string, refChangeStampMaximumEntries+1)
	for index := 0; index <= refChangeStampMaximumEntries; index++ {
		refs["refs/heads/dispat-bulk-"+strconv.Itoa(index)] = f.first
	}
	f.setRefs(t, refs)
	_, isStamped := stampRefStorage(f.bare)
	require.False(t, isStamped)
}
