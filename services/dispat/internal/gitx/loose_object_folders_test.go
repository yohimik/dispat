// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// countFanOutFolders is how many of a store's 256 loose object folders exist.
func countFanOutFolders(t *testing.T, objects string) int {
	t.Helper()
	count := 0
	for index := range looseObjectFanOutFolders {
		if info, err := os.Stat(filepath.Join(objects, formatFanOutFolder(index))); err == nil && info.IsDir() {
			count++
		}
	}
	return count
}

func formatFanOutFolder(index int) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[index/16], digits[index%16]})
}

// The first node's store and the canonical mailbox's store get every loose
// object folder before a transaction needs one, so no object write of the
// run creates a folder; a second call makes nothing.
func TestObjectFoldersAreMadeInTheStoreAndItsLocalRemote(t *testing.T) {
	f := newTransportFixture(t)
	f.git.RememberImmutableObjects()
	t.Cleanup(f.git.CloseObjectReader)
	t.Cleanup(f.git.CloseLocalRemotes)
	own := filepath.Join(f.root, ".git", "objects")
	remote := filepath.Join(f.bare, "objects")
	before := countFanOutFolders(t, own) + countFanOutFolders(t, remote)
	made, err := f.git.MakeObjectFolders(t.Context(), f.bare)
	require.NoError(t, err)
	require.Equal(t, 2*looseObjectFanOutFolders-before, made)
	require.Equal(t, looseObjectFanOutFolders, countFanOutFolders(t, own))
	require.Equal(t, looseObjectFanOutFolders, countFanOutFolders(t, remote))
	made, err = f.git.MakeObjectFolders(t.Context(), f.bare)
	require.NoError(t, err)
	require.Zero(t, made)
	// The objects written after it land in the folders made ahead.
	plumbing := NewPlumbing(f.git)
	plumbing.CommitTree(t.Context(), plumbing.MakeTree(t.Context(), nil), nil, "after")
	require.NoError(t, plumbing.Err())
}

// A store only git may write is left alone, and so is a store that is gone:
// its objects directory is never made again.
func TestObjectFoldersAreNotMadeWhereOnlyGitWritesOrTheStoreIsGone(t *testing.T) {
	f := newTransportFixture(t)
	own := filepath.Join(f.root, ".git", "objects")
	before := countFanOutFolders(t, own)
	made, err := f.git.MakeObjectFolders(t.Context())
	require.NoError(t, err, "a handle without a shared reader is git's to write")
	require.Zero(t, made)
	require.Equal(t, before, countFanOutFolders(t, own))
	gone := filepath.Join(t.TempDir(), "objects")
	made, err = makeLooseObjectFolders(t.Context(), gone)
	require.Error(t, err)
	require.Zero(t, made)
	require.NoDirExists(t, gone)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	made, err = makeLooseObjectFolders(ctx, own)
	require.ErrorIs(t, err, context.Canceled)
	require.Zero(t, made)
}

// A local remote the object copy would not write into is left alone: where
// the checkout rewrites the remote's address, git pushes to the repository
// it is rewritten to, and the repository at the literal path, which the run
// never writes, gets no folder.
func TestObjectFoldersAreNotMadeInARemoteTheCopyWouldNotWrite(t *testing.T) {
	f := newTransportFixture(t)
	f.git.RememberImmutableObjects()
	t.Cleanup(f.git.CloseObjectReader)
	t.Cleanup(f.git.CloseLocalRemotes)
	elsewhere := filepath.Join(t.TempDir(), "elsewhere.git")
	runGit(t, t.TempDir(), "init", "-q", "--bare", elsewhere)
	runGit(t, f.root, "config", "url."+elsewhere+".insteadOf", f.bare)
	remote := filepath.Join(f.bare, "objects")
	before := countFanOutFolders(t, remote)
	_, err := f.git.MakeObjectFolders(t.Context(), f.bare)
	require.NoError(t, err)
	require.Equal(t, before, countFanOutFolders(t, remote))
	require.Equal(t, looseObjectFanOutFolders, countFanOutFolders(t, filepath.Join(f.root, ".git", "objects")),
		"the handle's own store still gets its folders")
}
