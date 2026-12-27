//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func TestCommitTreeLookupRecoversTheExactSnapshotAfterObjectLoss(t *testing.T) {
	root, git := initRepo(t)
	ctx := t.Context()
	commit := revParseHead(t, root)
	wantTree := gitAt(t, root, nil, "rev-parse", "HEAD^{tree}")
	tree, err := git.CommitTreeOID(ctx, "HEAD")
	require.ErrorContains(t, err, invalidSnapshotCommitIDErrorText)
	require.Empty(t, tree)
	tree, err = git.CommitTreeOID(ctx, wantTree)
	require.ErrorContains(t, err, "has type tree, expected commit")
	require.Empty(t, tree)

	const packFolder = "objects"
	object := filepath.Join(root, ".git", packFolder, wantTree[:2], wantTree[2:])
	saved := object + ".unchanged"
	require.NoError(t, os.Rename(object, saved))
	tree, err = git.CommitTreeOID(ctx, commit)
	require.ErrorContains(t, err, "reading snapshot tree")
	require.Empty(t, tree)
	require.NoError(t, os.Rename(saved, object))
	tree, err = git.CommitTreeOID(ctx, commit)
	require.NoError(t, err)
	require.Equal(t, wantTree, tree)
	entries, err := git.PathContents(ctx, commit, []string{"packages/core/main.txt"})
	require.NoError(t, err)
	require.Len(t, entries, 1)
}

func TestSnapshotWriteDoesNotRemoveAnotherWritersReplacementDirectory(t *testing.T) {
	root, git := initRepo(t)
	lock := filepath.Join(root, ".git", snapshotLockName)
	old := lock + ".previous"
	release, err := git.AcquireSnapshotWrite(t.Context())
	require.NoError(t, err)
	require.NoError(t, os.Rename(lock, old))
	require.NoError(t, os.Mkdir(lock, 0o700))
	marker := filepath.Join(lock, "next-writer")
	require.NoError(t, os.WriteFile(marker, []byte("pending changelog"), 0o600))
	err = release()
	require.ErrorContains(t, err, "was replaced before release")
	content, err := os.ReadFile(marker)
	require.NoError(t, err)
	require.Equal(t, "pending changelog", string(content))
	require.DirExists(t, old)
	require.NoError(t, os.Remove(marker))
	require.NoError(t, os.Remove(lock))
	require.NoError(t, os.Remove(old))
	next, err := git.AcquireSnapshotWrite(t.Context())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, next()) })
	require.ErrorContains(t, release(), "was replaced before release")
	require.DirExists(t, lock)
}

func TestPassableWorktreeRemovalRestoresCrossProcessOrderAfterLockRepair(t *testing.T) {
	root := initRepoDir(t)
	lock := filepath.Join(root, ".git", worktreeAdmissionLockFileName)
	require.NoError(t, os.Mkdir(lock, 0o700))
	admission := newTestWorktreeAdmission()
	ctx := WithRemovalOrder(t.Context(), RemovalAfterSlot)
	var logs bytes.Buffer
	log := zerolog.New(&logs)
	for range 2 {
		release, err := admission.admit(ctx, root, admissionRemove, log)
		require.NoError(t, err)
		release()
	}
	require.Equal(t, 1, strings.Count(logs.String(), worktreeAdmissionUnlockedText))
	require.DirExists(t, lock)
	require.NoError(t, os.Remove(lock))

	release, err := admission.admit(ctx, root, admissionRemove, log)
	require.NoError(t, err)
	oppositeHandle, err := os.OpenFile(lock, os.O_RDWR, 0)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, oppositeHandle.Close()) })
	canFetch, err := tryLockWorktreeAdmissionFile(oppositeHandle, false)
	require.NoError(t, err)
	require.False(t, canFetch)
	release()
	canFetch, err = tryLockWorktreeAdmissionFile(oppositeHandle, false)
	require.NoError(t, err)
	require.True(t, canFetch)
}

func TestMultiRepositoryMutationCanRetryWhenARepositoryFolderReturns(t *testing.T) {
	first := initRepoAt(t, filepath.Join(t.TempDir(), "first"))
	parent := t.TempDir()
	secondPath := filepath.Join(parent, "second")
	unavailable := filepath.Join(parent, "offline")
	second := initRepoAt(t, secondPath)
	require.NoError(t, os.Rename(secondPath, unavailable))
	release, err := AcquireMutations(t.Context(), first, nil, second, first)
	require.ErrorContains(t, err, "resolving Git common directory")
	require.Nil(t, release)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	common, err := first.mutationCommonDir(t.Context())
	require.NoError(t, err)
	require.Empty(t, mutationSlot(common), "failure resolving the second repo cannot take the first slot")
	release, err = AcquireMutations(ctx, first, nil)
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, release)

	require.NoError(t, os.Rename(unavailable, secondPath))
	release, err = AcquireMutations(t.Context(), second, first, nil, first)
	require.NoError(t, err)
	release()
	release()
	require.Empty(t, mutationSlot(common))
}

func TestFileTreeWriteCanRetryAfterTheRepositoryBecomesAvailable(t *testing.T) {
	ctx := t.Context()
	folder := filepath.Join(t.TempDir(), "target")
	git := &LocalGitx{Dir: folder}
	const path = "artifacts/result.txt"
	file := TreeFile{Path: path, Content: []byte("result from an independent task")}
	tree, listing, err := git.WriteFileTree(ctx, []TreeFile{file})
	require.Error(t, err)
	require.Empty(t, tree)
	require.Empty(t, listing)
	require.NoDirExists(t, folder)

	require.NoError(t, os.Mkdir(folder, 0o700))
	runGit(t, folder, "init", "-q")
	tree, listing, err = git.WriteFileTree(ctx, []TreeFile{file})
	require.NoError(t, err)
	require.NotEmpty(t, tree)
	require.Len(t, listing, 1)
	require.Equal(t, path, listing[0].Name)
	require.Equal(t, string(file.Content), runGit(t, folder, "cat-file", "blob", tree+":"+path))
}
