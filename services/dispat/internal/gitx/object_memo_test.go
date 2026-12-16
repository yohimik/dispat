// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func headOf(t *testing.T, root string) string {
	t.Helper()
	commit, err := exec.Command("git", "-C", root, "rev-parse", "HEAD").Output()
	require.NoError(t, err)
	return strings.TrimSpace(string(commit))
}

// A repository that remembers immutable objects answers the same commit's
// parents again without a git process; one that does not starts one per read,
// as before.
func TestImmutableObjectMemoAnswersRepeatedReadsWithoutGit(t *testing.T) {
	for _, isRemembering := range []bool{false, true} {
		root, git := initRepo(t)
		if isRemembering {
			git.RememberImmutableObjects()
		}
		commit := headOf(t, root)
		parents, err := git.CommitParents(t.Context(), commit)
		require.NoError(t, err)
		before := GitInvocations()
		again, err := git.CommitParents(t.Context(), commit)
		require.NoError(t, err)
		require.Equal(t, parents, again)
		history, err := git.FirstParentOIDs(t.Context(), commit, commit)
		require.NoError(t, err)
		require.Empty(t, history)
		processes := GitInvocations() - before
		if isRemembering {
			require.Zero(t, processes, "repeated reads of an exact commit start no git process")
		} else {
			require.Equal(t, uint64(2), processes)
		}
	}
}

// Only exact object IDs are remembered.
func TestImmutableObjectMemoKeepsNoRevisionName(t *testing.T) {
	memo := newObjectMemo()
	memo.rememberCommitParents("HEAD", nil)
	_, ok := memo.commitParents("HEAD")
	require.False(t, ok)
}

// The memo is bounded: past its limit it is emptied and filled again.
func TestImmutableObjectMemoIsBounded(t *testing.T) {
	memo := newObjectMemo()
	oid := func(index int) string { return strings.Repeat("0", 32) + fmtOID(index) }
	for index := range objectMemoMaxParentEntries + 1 {
		memo.rememberCommitParents(oid(index), nil)
	}
	require.LessOrEqual(t, len(memo.parents), objectMemoMaxParentEntries)
}

func fmtOID(index int) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 8)
	for position := 7; position >= 0; position-- {
		out[position] = digits[index%16]
		index /= 16
	}
	return string(out)
}

// A full memo is emptied before the next commit is kept: after 32768
// entries the next one leaves exactly that one, so memory per store never
// exceeds objectMemoMaxParentEntries entries.
func TestImmutableObjectMemoEmptiesWhenFull(t *testing.T) {
	memo := newObjectMemo()
	oid := func(index int) string { return strings.Repeat("0", 32) + fmtOID(index) }
	for index := range objectMemoMaxParentEntries {
		memo.rememberCommitParents(oid(index), []string{oid(index + 1)})
	}
	require.Len(t, memo.parents, objectMemoMaxParentEntries)
	memo.rememberCommitParents(oid(objectMemoMaxParentEntries), nil)
	require.Len(t, memo.parents, 1, "the full memo was emptied, then the new commit kept")
	_, isKept := memo.commitParents(oid(objectMemoMaxParentEntries))
	require.True(t, isKept)
	_, isKept = memo.commitParents(oid(0))
	require.False(t, isKept)
}
