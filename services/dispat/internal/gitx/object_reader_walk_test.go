// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestObjectReaderWalksAnExactTreeAsItIsListed: the walk names every entry
// `ls-tree -r` names, and refuses a tree or a folder the store lacks and a
// name that is no object ID, which would otherwise be sent to git as written.
func TestObjectReaderWalksAnExactTreeAsItIsListed(t *testing.T) {
	root, git := initRepo(t)
	require.NoError(t, os.MkdirAll(filepath.Join(root, "dist", "nested"), 0o755))
	for _, name := range []string{"dist.txt", "dist/nested/a file\n", "dist/tool"} {
		require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte(name), 0o644))
	}
	objectBatchTestGit(t, root, "", "add", "-A")
	tree := objectBatchTestGit(t, root, "", "write-tree")
	var listed []TreeEntry
	plumbing := NewPlumbing(git)
	plumbing.ListTree(t.Context(), tree, func(entry TreeEntry) error {
		entry.Size = -1
		listed = append(listed, entry)
		return nil
	})
	require.NoError(t, plumbing.Err())
	walk := func(name string) ([]TreeEntry, error) {
		reader, err := OpenObjectReader(t.Context(), git)
		require.NoError(t, err)
		defer func() { _ = reader.Close() }()
		var walked []TreeEntry
		err = reader.WalkTree(name, func(entry TreeEntry) error {
			walked = append(walked, entry)
			return nil
		})
		return walked, err
	}
	walked, err := walk(tree)
	require.NoError(t, err)
	require.NotEmpty(t, walked)
	assert.Equal(t, listed, walked)

	for _, name := range []string{"HEAD^{tree}", tree + "\n" + tree, ""} {
		_, err = walk(name)
		require.ErrorContains(t, err, "not named by an exact object ID", "%q", name)
	}
	folder := objectBatchTestGit(t, root, "", "rev-parse", tree+":dist")
	require.NoError(t, os.Remove(filepath.Join(root, ".git", "objects", folder[:2], folder[2:])))
	_, err = walk(tree)
	require.ErrorIs(t, err, ErrObjectMissing)
}
