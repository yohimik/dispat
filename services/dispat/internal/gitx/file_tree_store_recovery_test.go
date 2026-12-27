// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFileTreeWaitsForAnIdentifiableObjectStore(t *testing.T) {
	root := t.TempDir()
	git := &LocalGitx{Dir: root}
	git.RememberImmutableObjects()
	t.Cleanup(git.CloseObjectReader)
	file := TreeFile{Path: "dist/manifest", Content: []byte("complete")}
	ctx := t.Context()
	tree, entries, err := git.WriteFileTree(ctx, []TreeFile{file})
	require.ErrorContains(t, err, "reading the object format")
	require.Empty(t, tree)
	require.Empty(t, entries)
	paths, err := os.ReadDir(root)
	require.NoError(t, err)
	require.Empty(t, paths)

	runGit(t, root, "init", "-q")
	tree, entries, err = git.WriteFileTree(ctx, []TreeFile{file})
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, file.Path, entries[0].Name)
	require.Equal(t, string(file.Content), runGit(t, root, "cat-file", "blob", tree+":"+file.Path))
	failedVisit := NewPlumbing(git)
	failedVisit.ListTreeOnce(ctx, tree, func(TreeEntry) error { return fs.ErrClosed })
	require.ErrorIs(t, failedVisit.Err(), fs.ErrClosed)
	failedVisit.ListTreeOnce(ctx, tree, func(TreeEntry) error {
		t.Error("listing visited a file again after the visitor failed")
		return nil
	})
	require.ErrorIs(t, failedVisit.Err(), fs.ErrClosed)
	fresh := NewPlumbing(git)
	var exact []TreeEntry
	fresh.ListTreeOnce(ctx, tree, func(entry TreeEntry) error {
		exact = append(exact, entry)
		return nil
	})
	require.NoError(t, fresh.Err())
	require.Equal(t, entries, exact)
}

func TestLooseStoreContainmentRefusesMissingStorageAndMissingOwner(t *testing.T) {
	f := newLooseObjectFixture(t, transportObjectFormatSHA1)
	gitDir := filepath.Join(f.root, ".git")
	objects := filepath.Join(gitDir, "objects")
	require.NoError(t, checkPathInside(objects, gitDir))
	require.ErrorIs(t, checkPathInside(filepath.Join(gitDir, "objects-absent"), gitDir), fs.ErrNotExist)
	require.ErrorIs(t, checkPathInside(objects, filepath.Join(f.root, "checkout-absent")), fs.ErrNotExist)
	require.NoError(t, checkPathInside(objects, gitDir), "failed checks do not change the checkout")
}
