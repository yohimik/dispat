// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWorktreePathContentReadsOnePathAsACaptureWould: a file reads as the
// blob and mode a capture records for it, an executable one with its mode, a
// link as its target, and a path that is not there as absent; a folder is
// neither and answers an error.
func TestWorktreePathContentReadsOnePathAsACaptureWould(t *testing.T) {
	root, git := initRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(root, "packages", "core", "run.sh"), []byte("#!/bin/sh\n"), 0o755))
	require.NoError(t, os.Symlink("main.txt", filepath.Join(root, "packages", "core", "link")))
	runGit(t, root, "add", "-A")
	tree := strings.TrimSpace(runGit(t, root, "write-tree"))
	recorded, err := git.PathContents(t.Context(), tree,
		[]string{"packages/core/main.txt", "packages/core/run.sh", "packages/core/link"})
	require.NoError(t, err)

	for _, path := range []string{"packages/core/main.txt", "packages/core/run.sh", "packages/core/link"} {
		live, err := git.WorktreePathContent(t.Context(), path)
		require.NoError(t, err)
		assert.Equal(t, recorded[path], live, path)
	}
	absent, err := git.WorktreePathContent(t.Context(), "packages/core/gone.txt")
	require.NoError(t, err)
	assert.Equal(t, PathContent{}, absent)
	_, err = git.WorktreePathContent(t.Context(), "packages/core")
	require.Error(t, err)
}
