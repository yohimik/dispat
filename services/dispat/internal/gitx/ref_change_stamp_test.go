// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"os"
	"path/filepath"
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
	stamp, reason, isStamped := git.ResolveRemoteRefStamp(t.Context(), f.bare)
	require.True(t, isStamped, "a bare repository on this machine is stamped")
	require.Zero(t, reason)
	again, _, _ := git.ResolveRemoteRefStamp(t.Context(), f.bare)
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
		next, _, isNextStamped := git.ResolveRemoteRefStamp(t.Context(), f.bare)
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
	_, reason, isStamped := git.ResolveRemoteRefStamp(t.Context(), "file://"+f.bare)
	require.False(t, isStamped)
	require.Equal(t, RefChangeStampTransportReason, reason)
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
	_, reason, isStamped := stampRefStorage(f.bare)
	require.False(t, isStamped)
	require.Equal(t, RefChangeStampReason{Text: "refs/heads holds 1024 entries or more; git pack-refs --all in the " +
		"mailbox moves its branches out of it", IsInPlace: true}, reason)
	runGit(t, f.bare, "pack-refs", "--all")
	_, _, isStamped = stampRefStorage(f.bare)
	require.True(t, isStamped, "packed branches are stamped again")
}

// A walk does not follow a symbolic link, so branches behind one never move
// the stamp: a repository whose refs/heads, or a folder below it, is a link
// is not stamped, and its watch is not offered.
func TestRefStorageStampRefusesLinkedBranchFolders(t *testing.T) {
	for _, linked := range []string{"refs/heads", "refs/heads/dispat-linked"} {
		t.Run(linked, func(t *testing.T) {
			f := newLocalRemoteFixture(t)
			target := t.TempDir()
			path := filepath.Join(f.bare, filepath.FromSlash(linked))
			if linked == "refs/heads" {
				require.NoError(t, os.Rename(path, filepath.Join(target, "heads")))
				target = filepath.Join(target, "heads")
			}
			require.NoError(t, os.Symlink(target, path))
			_, reason, isStamped := stampRefStorage(f.bare)
			require.False(t, isStamped)
			require.Equal(t, refChangeStampLinkReason, reason)
		})
	}
}
