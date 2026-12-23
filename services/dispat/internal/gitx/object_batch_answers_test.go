// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

const objectBatchAnswersTestRepeatCount = 4

func TestObjectTypeAndCommitTreeAreAnsweredOnTheSharedReader(t *testing.T) {
	_, git := initRepo(t)
	git.RememberImmutableObjects()
	commit := objectBatchTestCommits(t, git, 1)[0]
	// The first read starts the shared reader.
	kind, err := git.ObjectType(t.Context(), commit)
	require.NoError(t, err)
	require.Equal(t, transportCommitObjectTypeName, kind)
	before := GitInvocations()
	for range objectBatchAnswersTestRepeatCount {
		kind, err = git.ObjectType(t.Context(), commit)
		require.NoError(t, err)
		require.Equal(t, transportCommitObjectTypeName, kind)
		tree, err := git.CommitTreeOID(t.Context(), commit)
		require.NoError(t, err)
		require.Equal(t, objectBatchTestEmptyTreeID, tree)
		kind, err = git.ObjectType(t.Context(), objectBatchTestEmptyTreeID)
		require.NoError(t, err)
		require.Equal(t, transportTreeObjectTypeName, kind)
	}
	require.Zero(t, GitInvocations()-before, "every answer comes from the running shared reader")
	require.Equal(t, 1, git.objectBatch().starts)
}

func TestObjectTypeOfAnAbsentObjectIsStillAskedOfGit(t *testing.T) {
	_, git := initRepo(t)
	git.RememberImmutableObjects()
	before := GitInvocations()
	_, err := git.ObjectType(t.Context(), objectBatchTestMissingCommitID)
	require.Error(t, err)
	_, err = git.CommitTreeOID(t.Context(), objectBatchTestMissingCommitID)
	require.Error(t, err)
	// The shared reader starts once, and `cat-file -t` answers each miss.
	require.Equal(t, uint64(3), GitInvocations()-before)
}

func TestCommitTreeOfANonCommitIsRefusedAsBefore(t *testing.T) {
	_, git := initRepo(t)
	git.RememberImmutableObjects()
	_, err := git.CommitTreeOID(t.Context(), objectBatchTestEmptyTreeID)
	require.ErrorContains(t, err, transportTreeObjectTypeName)
}

func TestImportCommitFromTheStoresOwnFolderStartsNoProcess(t *testing.T) {
	root, git := initRepo(t)
	git.RememberImmutableObjects()
	commit := objectBatchTestCommits(t, git, 1)[0]
	_, err := git.ObjectType(t.Context(), commit)
	require.NoError(t, err)
	absolute, err := filepath.Abs(root)
	require.NoError(t, err)
	before := GitInvocations()
	for range objectBatchAnswersTestRepeatCount {
		require.NoError(t, git.ImportCommitFrom(t.Context(), absolute, commit))
	}
	require.Zero(t, GitInvocations()-before, "source and store are one repository with one running reader")
	require.ErrorIs(t, git.ImportCommitFrom(t.Context(), absolute, objectBatchTestMissingCommitID), ErrCommitNotOnRef)
	require.ErrorIs(t, git.ImportCommitFrom(t.Context(), absolute, objectBatchTestEmptyTreeID), ErrCommitNotOnRef)
}

func TestImportCommitFromAnotherRepositoryStillFetches(t *testing.T) {
	sourceRoot, source := initRepo(t)
	commit := objectBatchTestCommits(t, source, 1)[0]
	_, git := initRepo(t)
	git.RememberImmutableObjects()
	absolute, err := filepath.Abs(sourceRoot)
	require.NoError(t, err)
	require.NoError(t, git.ImportCommitFrom(t.Context(), absolute, commit))
	kind, err := git.ObjectType(t.Context(), commit)
	require.NoError(t, err)
	require.Equal(t, transportCommitObjectTypeName, kind)
}
