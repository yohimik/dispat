// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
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

// crlfManifest is a manifest as a checkout with `text eol=crlf` holds it.
const crlfManifest = "{\r\n  \"version\": \"1.0.1\"\r\n}\r\n"

// initCRLFRepo is initRepo whose JSON files git checks out with CRLF line
// ends and stores with LF ones, with packages/core/package.json committed.
func initCRLFRepo(t *testing.T) (string, *LocalGitx) {
	t.Helper()
	root, git := initRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(root, ".gitattributes"), []byte("*.json text eol=crlf\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".gitignore"), []byte("*.log\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "packages", "core", "package.json"),
		[]byte("{\r\n  \"version\": \"1.0.0\"\r\n}\r\n"), 0o644))
	runGit(t, root, "add", "-A")
	runGit(t, root, "commit", "-qm", "chore: manifests with CRLF line ends")
	return root, git
}

// TestHashBlobAtStoresWhatACaptureStores: bytes hashed for a path are the
// blob `git add` stores for a file there holding them, the path's end-of-line
// conversion applied, where hashing them as they are is not.
func TestHashBlobAtStoresWhatACaptureStores(t *testing.T) {
	root, git := initCRLFRepo(t)
	path := "packages/core/package.json"
	require.NoError(t, os.WriteFile(filepath.Join(root, filepath.FromSlash(path)), []byte(crlfManifest), 0o644))
	runGit(t, root, "add", "--", path)
	stored := strings.Fields(runGit(t, root, "ls-files", "-s", "--", path))[1]

	hashed, err := git.HashBlobAt(t.Context(), path, []byte(crlfManifest))
	require.NoError(t, err)
	unfiltered, err := git.HashBlob(t.Context(), []byte(crlfManifest))
	require.NoError(t, err)

	assert.Equal(t, stored, hashed)
	assert.NotEqual(t, stored, unfiltered, "the bytes as they are are not what git stores")
}

// TestRevertDirContentsIsWhatRevertDirLeaves: the contents a restoration
// registers are what each path holds once RevertDir has run, as a capture
// reads it: a changed tracked file its index blob, one checked out with CRLF
// line ends included, and an untracked file git does not ignore absent. An
// ignored file, which RevertDir leaves, is not registered.
func TestRevertDirContentsIsWhatRevertDirLeaves(t *testing.T) {
	root, git := initCRLFRepo(t)
	folder := filepath.Join(root, "packages", "core")
	require.NoError(t, os.WriteFile(filepath.Join(folder, "main.txt"), []byte("changed"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "package.json"), []byte(crlfManifest), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "stray.txt"), []byte("stray"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "build.log"), []byte("log"), 0o644))

	contents, err := git.RevertDirContents(t.Context(), folder)
	require.NoError(t, err)
	require.NoError(t, git.RevertDir(t.Context(), folder))

	assert.ElementsMatch(t, []string{"packages/core/main.txt", "packages/core/package.json", "packages/core/stray.txt"},
		slices.Collect(maps.Keys(contents)))
	assert.Equal(t, PathContent{}, contents["packages/core/stray.txt"], "a removed file is registered as absent")
	for path, registered := range contents {
		left, err := git.WorktreePathContent(t.Context(), path)
		require.NoError(t, err)
		assert.Equal(t, registered, left, path)
	}
	_, err = os.Stat(filepath.Join(folder, "build.log"))
	require.NoError(t, err, "an ignored file is left, and not registered")
}
