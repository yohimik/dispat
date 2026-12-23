// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	treeListingTestReadCount      = 4
	treeListingTestGoroutineCount = 8
)

// newTreeListingFixture commits files with an executable, a link and a nested
// folder, and answers the tree's ID.
func newTreeListingFixture(t *testing.T) (*LocalGitx, string) {
	t.Helper()
	root, git := initRepo(t)
	require.NoError(t, os.MkdirAll(filepath.Join(root, "dist", "nested"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "dist", "nested", "a file\n"), []byte("body"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "dist", "tool"), []byte("#!/bin/sh\n"), 0o755))
	require.NoError(t, os.Symlink("tool", filepath.Join(root, "dist", "latest")))
	objectBatchTestGit(t, root, "", "add", "-A")
	// The hash of a store is asked for once in a process. It is known here, so
	// the tests count listings alone.
	_, err := git.resolveObjectFormat(t.Context())
	require.NoError(t, err)
	return git, objectBatchTestGit(t, root, "", "write-tree")
}

func listTestTree(t *testing.T, git *LocalGitx, tree string) []TreeEntry {
	t.Helper()
	var entries []TreeEntry
	plumbing := NewPlumbing(git)
	plumbing.ListTreeOnce(t.Context(), tree, func(entry TreeEntry) error {
		entries = append(entries, entry)
		return nil
	})
	require.NoError(t, plumbing.Err())
	return entries
}

// TestTreeListingIsReadOncePerExactTree: a store that keeps a memo lists an
// exact tree once and answers the same entries afterwards, sizes included;
// one that keeps none, and a name that can move, are listed each time.
func TestTreeListingIsReadOncePerExactTree(t *testing.T) {
	git, tree := newTreeListingFixture(t)
	reference := listTestTree(t, git, tree)
	require.NotEmpty(t, reference)
	before := GitInvocations()
	listTestTree(t, git, tree)
	assert.Equal(t, before+1, GitInvocations(), "a store without a memo lists again")

	git.RememberImmutableObjects()
	before = GitInvocations()
	for range treeListingTestReadCount {
		assert.Equal(t, reference, listTestTree(t, git, tree))
	}
	assert.Equal(t, before+1, GitInvocations())
	NewPlumbing(git).ListTree(t.Context(), tree, func(TreeEntry) error { return nil })
	assert.Equal(t, before+2, GitInvocations(), "a plain listing asks git")

	before = GitInvocations()
	for range treeListingTestReadCount {
		listTestTree(t, git, "HEAD^{tree}")
	}
	assert.EqualValues(t, treeListingTestReadCount, GitInvocations()-before, "a name that can move is never kept")
}

// TestTreeListingVisitStillDecides: a visit that refuses an entry stops a kept
// listing where it stops git's, and a listing it refused is not kept.
func TestTreeListingVisitStillDecides(t *testing.T) {
	git, tree := newTreeListingFixture(t)
	git.RememberImmutableObjects()
	refusal := errors.New("the entry is refused")
	refuseSecond := func() (int, error) {
		visited := 0
		plumbing := NewPlumbing(git)
		plumbing.ListTreeOnce(t.Context(), tree, func(TreeEntry) error {
			visited++
			if visited == 2 {
				return refusal
			}
			return nil
		})
		return visited, plumbing.Err()
	}
	visited, err := refuseSecond()
	require.ErrorIs(t, err, refusal)
	require.Equal(t, 2, visited)
	_, isKept := git.objectMemo().treeListing(tree)
	require.False(t, isKept, "a refused listing was not kept")
	listTestTree(t, git, tree)
	_, isKept = git.objectMemo().treeListing(tree)
	require.True(t, isKept)

	before := GitInvocations()
	visited, err = refuseSecond()
	require.ErrorIs(t, err, refusal)
	assert.Equal(t, 2, visited)
	assert.Equal(t, before, GitInvocations(), "the kept listing was refused without git")
}

// TestTreeListingFailuresAreNotKept: a tree the store lacks is asked for
// again, and a cancelled caller is not answered from the memo.
func TestTreeListingFailuresAreNotKept(t *testing.T) {
	git, tree := newTreeListingFixture(t)
	git.RememberImmutableObjects()
	listTestTree(t, git, tree)
	for range 2 {
		before := GitInvocations()
		plumbing := NewPlumbing(git)
		plumbing.ListTreeOnce(t.Context(), objectBatchTestMissingCommitID, func(TreeEntry) error { return nil })
		require.Error(t, plumbing.Err())
		assert.Equal(t, before+1, GitInvocations(), "git is asked, and the shared reader is kept")
		_, isKept := git.objectMemo().treeListing(objectBatchTestMissingCommitID)
		assert.False(t, isKept)
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	plumbing := NewPlumbing(git)
	plumbing.ListTreeOnce(cancelled, tree, func(TreeEntry) error { return nil })
	require.ErrorIs(t, plumbing.Err(), context.Canceled)
}

// TestTreeListingMemoIsBounded: a large listing is not kept, and a full memo
// starts again rather than growing.
func TestTreeListingMemoIsBounded(t *testing.T) {
	memo := newObjectMemo()
	oid := func(index int) string { return fmt.Sprintf("%040x", index) }
	fill := func(names int) treeListing {
		listing := treeListing{}
		record := listing.record(func(TreeEntry) error { return nil })
		for range names {
			require.NoError(t, record(TreeEntry{Name: strings.Repeat("n", MaxTreeEntryBytes)}))
		}
		return listing
	}
	large := fill(treeListingMaximumBytes/MaxTreeEntryBytes + 1)
	assert.Empty(t, large.entries, "a listing that will not be kept holds nothing")
	memo.rememberTreeListing(oid(0), large)
	_, isKept := memo.treeListing(oid(0))
	assert.False(t, isKept)

	const listingsCount = 3 * treeListingMemoMaximumBytes / treeListingMaximumBytes
	for index := range listingsCount {
		memo.rememberTreeListing(oid(index), fill(treeListingMaximumBytes/MaxTreeEntryBytes-1))
		weight := 0
		for _, listing := range memo.listings {
			weight += listing.bytes
		}
		require.LessOrEqual(t, weight, treeListingMemoMaximumBytes)
		require.LessOrEqual(t, weight, memo.listingBytes)
		_, isKept = memo.treeListing(oid(index))
		require.True(t, isKept, "the newest listing is kept")
	}
}

// TestTreeListingsAreSharedBetweenReaders: concurrent checks of one tree each
// see the whole listing.
func TestTreeListingsAreSharedBetweenReaders(t *testing.T) {
	git, tree := newTreeListingFixture(t)
	git.RememberImmutableObjects()
	reference := listTestTree(t, git, tree)
	var readers sync.WaitGroup
	for range treeListingTestGoroutineCount {
		readers.Go(func() {
			var entries []TreeEntry
			plumbing := NewPlumbing(git)
			plumbing.ListTreeOnce(context.Background(), tree, func(entry TreeEntry) error {
				entries = append(entries, entry)
				return nil
			})
			assert.NoError(t, plumbing.Err())
			assert.Equal(t, reference, entries)
		})
	}
	readers.Wait()
}

// TestTreeListingsEndWithACollection: a collection deletes objects, so a tree
// listed before it is asked for again, also when the collection failed after
// it may have deleted some.
func TestTreeListingsEndWithACollection(t *testing.T) {
	for name, isRefused := range map[string]bool{"collected": false, "collection failed": true} {
		t.Run(name, func(t *testing.T) {
			git := &LocalGitx{Dir: filepath.Join(t.TempDir(), "cache.git"), Log: zerolog.Nop()}
			require.NoError(t, os.MkdirAll(git.Dir, 0o755))
			require.NoError(t, git.InitBareStore(t.Context()))
			git.RememberImmutableObjects()
			plumbing := NewPlumbing(git)
			blob := plumbing.HashObject(t.Context(), strings.NewReader("body"))
			tree := plumbing.MakeTree(t.Context(), []TreeEntry{{Mode: TreeModeFile, Type: "blob", OID: blob, Name: "a.txt"}})
			require.NoError(t, plumbing.Err())
			require.Len(t, listTestTree(t, git, tree), 1)
			if isRefused {
				require.NoError(t, os.WriteFile(filepath.Join(git.Dir, "refs", "heads", "broken"),
					[]byte(objectBatchTestMissingCommitID+"\n"), 0o644))
			}

			err := git.CollectGarbage(t.Context())

			require.Equal(t, isRefused, err != nil, "%v", err)
			assert.Zero(t, git.objectMemo().listingBytes, "nothing kept weighs nothing")
			before := GitInvocations()
			plumbing = NewPlumbing(git)
			plumbing.ListTreeOnce(t.Context(), tree, func(TreeEntry) error { return nil })
			// The shared reader ended with the collection, so the store is asked
			// by a reader started after it, and by ls-tree for a tree it lacks.
			assert.Greater(t, GitInvocations(), before, "the store is asked what it holds now")
			if !isRefused {
				require.Error(t, plumbing.Err(), "the unreferenced tree is gone")
			}
		})
	}
}

// TestTreeListingUnderABranchNamedLikeAnObjectIsNotKept: a name as long as the
// ids of the other hash is a branch name to git, and a branch moves. The name
// of the other hash's empty tree is one of them.
func TestTreeListingUnderABranchNamedLikeAnObjectIsNotKept(t *testing.T) {
	for format, other := range map[string]string{
		transportObjectFormatSHA1:   transportObjectFormatSHA256,
		transportObjectFormatSHA256: transportObjectFormatSHA1,
	} {
		for _, name := range []string{
			formatObjectID(other, transportTreeKind, []byte("any content")),
			formatObjectID(other, transportTreeKind, nil),
		} {
			t.Run(format+"/"+name[:8], func(t *testing.T) {
				git := &LocalGitx{Dir: t.TempDir(), Log: zerolog.Nop()}
				objectBatchTestGit(t, git.Dir, "", "init", "-q", "--bare", "--object-format="+format)
				git.RememberImmutableObjects()
				plumbing := NewPlumbing(git)
				blob := plumbing.HashObject(t.Context(), strings.NewReader("body"))
				empty := plumbing.MakeTree(t.Context(), nil)
				filled := plumbing.MakeTree(t.Context(), []TreeEntry{{Mode: TreeModeFile, Type: "blob", OID: blob, Name: "a.txt"}})
				require.NoError(t, plumbing.Err())
				for _, tree := range []string{empty, filled, empty} {
					commit := plumbing.CommitTree(t.Context(), tree, nil, "moved")
					require.NoError(t, plumbing.Err())
					objectBatchTestGit(t, git.Dir, "", "update-ref", "refs/heads/"+name, commit)
					assert.Equal(t, tree == filled, len(listTestTree(t, git, name)) == 1, "the branch moved")
				}
				for range 2 {
					listTestTree(t, git, empty)
					listTestTree(t, git, filled)
				}
				_, isEmptyKept := git.objectMemo().treeListing(empty)
				_, isFilledKept := git.objectMemo().treeListing(filled)
				assert.True(t, isEmptyKept && isFilledKept, "the store's own ids are kept")
			})
		}
	}
}

// TestASmallTreeIsListedOnTheSharedReader: a small tree is listed on the
// store's shared reader, with the entries, order and blob sizes ls-tree
// answers, and starts no git process once the reader runs; a tree whose blobs
// weigh more than the bound is listed by ls-tree, with the same answer.
func TestASmallTreeIsListedOnTheSharedReader(t *testing.T) {
	git, tree := newTreeListingFixture(t)
	reference := listTestTree(t, git, tree)
	git.RememberImmutableObjects()
	require.NoError(t, git.UseObjectReader(t.Context(), func(*ObjectReader) error { return nil }))
	before := GitInvocations()
	assert.Equal(t, reference, listTestTree(t, git, tree))
	assert.Equal(t, before, GitInvocations(), "no process beside the shared reader")

	plumbing := NewPlumbing(git)
	large := plumbing.HashObject(t.Context(), strings.NewReader(strings.Repeat("x", treeListingSharedMaximumBlobBytes+1)))
	largeTree := plumbing.MakeTree(t.Context(), []TreeEntry{{Mode: TreeModeFile, Type: "blob", OID: large, Name: "large"}})
	require.NoError(t, plumbing.Err())
	_, isListed := git.listTreeOnSharedReader(t.Context(), largeTree)
	assert.False(t, isListed, "the blobs weigh more than the bound")
	assert.Equal(t, 1, git.objectBatch().starts, "the shared reader is kept: the blob was read past")
	assert.NotNil(t, git.objectBatch().reader)
	before = GitInvocations()
	entries := listTestTree(t, git, largeTree)
	assert.Equal(t, []TreeEntry{{Mode: TreeModeFile, Type: "blob", OID: large, Size: treeListingSharedMaximumBlobBytes + 1,
		Name: "large"}}, entries)
	assert.Positive(t, GitInvocations()-before, "listed by ls-tree")
}
