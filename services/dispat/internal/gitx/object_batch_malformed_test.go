// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"bufio"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	malformedTreeTestBlobID     = "e69de29bb2d1d6434b8b29ae5a3e6c3f6bb0fbea"
	malformedTreeTestName       = "file"
	malformedTreeTestCommitBody = "tree " + objectBatchTestEmptyTreeID + "\n\nmessage\n"
	malformedTreeTestOversize   = transportTreeReadMaximumBytes + 1
)

// malformedTreeTestID is the 20 raw bytes of a SHA-1 id, as a tree object
// stores it after an entry's name.
func malformedTreeTestID(t *testing.T, oid string) string {
	t.Helper()
	raw, err := hex.DecodeString(oid)
	require.NoError(t, err)
	return string(raw)
}

type acceptingRequestPipe struct{}

func (acceptingRequestPipe) Write(data []byte) (int, error) { return len(data), nil }
func (acceptingRequestPipe) Close() error                   { return nil }

// malformedTreeTestReader is an object reader whose git answers reply.
func malformedTreeTestReader(reply string) *ObjectReader {
	return &ObjectReader{stdin: acceptingRequestPipe{}, stdout: bufio.NewReader(strings.NewReader(reply))}
}

// TestTreeObjectReadRefusesEveryMalformedTree: the shared reader walks the
// trees `ls-tree -r -l -z` used to list, so its parser must refuse at least
// what the listing parser refused (a record without a path, without its
// fields, cut short, or longer than MaxTreeEntryBytes), and must never read
// a tree with a meaning `ls-tree` would not give it. Every refusal ends the
// shared reader, and nothing of the tree is visited.
func TestTreeObjectReadRefusesEveryMalformedTree(t *testing.T) {
	root, git := initRepo(t)
	git.RememberImmutableObjects()
	blob := malformedTreeTestID(t, malformedTreeTestBlobID)
	directory := malformedTreeTestID(t, objectBatchTestEmptyTreeID)
	valid := "100644 " + malformedTreeTestName + "\x00" + blob
	for _, tc := range []struct{ name, body string }{
		{"missing path terminator", "100644 " + malformedTreeTestName},
		{"missing mode field", malformedTreeTestName + "\x00" + blob},
		{"empty mode", " " + malformedTreeTestName + "\x00" + blob},
		{"empty name", "100644 \x00" + blob},
		{"truncated id", "100644 " + malformedTreeTestName + "\x00" + blob[:10]},
		{"trailing bytes", valid + "x"},
		{"oversized entry", "100644 " + strings.Repeat("x", TreeEntryPathMaximumBytes+1) + "\x00" + blob},
		{"non-canonical file mode", "100664 " + malformedTreeTestName + "\x00" + blob},
		{"zero-padded directory mode", "040000 dir\x00" + directory},
		{"non-octal mode", "10064x " + malformedTreeTestName + "\x00" + blob},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree := objectBatchTestGit(t, root, tc.body, "hash-object", "-t", "tree", "-w", "--literally", "--stdin")
			commit := objectBatchTestGit(t, root, "", "commit-tree", "-m", "malformed", tree)
			valid := objectBatchTestCommits(t, git, 1)[0]
			require.NoError(t, git.WalkCommitTree(t.Context(), valid, func(TreeEntry) error { return nil }))

			visited := 0
			err := git.WalkCommitTree(t.Context(), commit, func(TreeEntry) error { visited++; return nil })
			require.Error(t, err)
			assert.False(t, isObjectBatchAnswer(err), "a malformed tree is no answer about an object")
			assert.Zero(t, visited, "nothing of a malformed tree is visited")
			assert.Nil(t, git.objectBatch().reader, "the refusal ends the shared reader")
			_, _, err = git.topTreeEntry(t.Context(), commit, malformedTreeTestName)
			require.Error(t, err, "the top-level entry read refuses the same tree")
			assert.Nil(t, git.objectBatch().reader, "that refusal ends the shared reader too")
			starts := git.objectBatch().starts

			require.NoError(t, git.WalkCommitTree(t.Context(), valid, func(TreeEntry) error { return nil }))
			assert.Equal(t, starts+1, git.objectBatch().starts, "the next read starts a reader of its own")

			// What a caller falls back to is the listing, read by its own
			// parser: it fails, or it answers git's canonical reading.
			p := NewPlumbing(git)
			p.ListTree(t.Context(), commit, func(entry TreeEntry) error {
				assert.True(t, isCanonicalTreeMode(entry.Mode) || entry.Mode == "040000", entry.Mode)
				return nil
			})
		})
	}
}

// TestTreeObjectReadAcceptsAPathAtTheListingBound: the bound refuses only
// what the listing parser could refuse.
func TestTreeObjectReadAcceptsAPathAtTheListingBound(t *testing.T) {
	root, git := initRepo(t)
	git.RememberImmutableObjects()
	name := strings.Repeat("x", TreeEntryPathMaximumBytes)
	body := "100644 " + name + "\x00" + malformedTreeTestID(t, malformedTreeTestBlobID)
	tree := objectBatchTestGit(t, root, body, "hash-object", "-t", "tree", "-w", "--literally", "--stdin")
	commit := objectBatchTestGit(t, root, "", "commit-tree", "-m", "long name", tree)
	var names []string
	require.NoError(t, git.WalkCommitTree(t.Context(), commit, func(entry TreeEntry) error {
		names = append(names, entry.Name)
		return nil
	}))
	assert.Equal(t, []string{name}, names)

	// The bound applies to the full path a nested entry is visited by.
	nested := objectBatchTestGit(t, root, "40000 d\x00"+malformedTreeTestID(t, tree), "hash-object", "-t", "tree",
		"-w", "--literally", "--stdin")
	commit = objectBatchTestGit(t, root, "", "commit-tree", "-m", "nested long name", nested)
	err := git.WalkCommitTree(t.Context(), commit, func(TreeEntry) error { return nil })
	require.ErrorIs(t, err, ErrTransportLimit, "d/<name> is longer than the bound")
}

// TestTreeObjectReadRefusesAMalformedAnswer: the answers a broken or hostile
// object reader can give about a tree or a commit are refused, and every one
// that leaves the pipe mid-object marks the reader broken.
func TestTreeObjectReadRefusesAMalformedAnswer(t *testing.T) {
	treeID := objectBatchTestEmptyTreeID
	commitID := objectBatchTestMissingCommitID
	for _, tc := range []struct {
		name, reply string
		read        func(*ObjectReader) error
		isBroken    bool
	}{
		{"malformed tree header", "x\n", readTestTree(treeID), true},
		{"tree header naming another object", commitID + " tree 0\n\n", readTestTree(treeID), true},
		{"tree header naming another type", treeID + " blob 0\n\n", readTestTree(treeID), true},
		{"tree header with an invalid size", treeID + " tree x\n", readTestTree(treeID), true},
		{"tree header with a negative size", treeID + " tree -1\n", readTestTree(treeID), true},
		{"oversized tree", treeID + " tree " + strconv.Itoa(malformedTreeTestOversize) + "\n", readTestTree(treeID), true},
		{"long tree header", treeID + " tree " + strings.Repeat("1", MaxObjectHeaderBytes) + "\n", readTestTree(treeID), true},
		{"reader exits mid-tree", treeID + " tree 30\n100644 f", readTestTree(treeID), true},
		{"tree without terminator", treeID + " tree 0\nx", readTestTree(treeID), true},
		{"malformed tree body", treeID + " tree 6\n100644\n", readTestTree(treeID), false},
		{"malformed commit header", "x\n", walkTestCommit(commitID), true},
		{"oversized commit", commitID + " commit " + strconv.Itoa(malformedTreeTestOversize) + "\n", walkTestCommit(commitID), true},
		{"reader exits mid-commit", commitID + " commit 40\ntree ", walkTestCommit(commitID), true},
		{"commit without a tree line", commitID + " commit 8\nparent x\n", walkTestCommit(commitID), false},
		{"commit without terminator", commitID + " commit " + strconv.Itoa(len(malformedTreeTestCommitBody)) + "\n" +
			malformedTreeTestCommitBody + "x", walkTestCommit(commitID), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader := malformedTreeTestReader(tc.reply)
			err := tc.read(reader)
			require.Error(t, err)
			assert.False(t, isObjectBatchAnswer(err), "no malformed answer is taken for an answer about the object")
			assert.Equal(t, tc.isBroken, reader.isBroken)
		})
	}
}

func readTestTree(oid string) func(*ObjectReader) error {
	return func(reader *ObjectReader) error {
		_, err := reader.ReadTreeEntries(oid)
		return err
	}
}

// walkTestCommit is the walk's first step. Another object named by a sound
// answer is an answer about the object, and is not among these cases.
func walkTestCommit(oid string) func(*ObjectReader) error {
	return func(reader *ObjectReader) error {
		_, isCommit, err := reader.commitTreeIfCommit(oid)
		if err == nil && !isCommit {
			return errors.New("not a commit")
		}
		return err
	}
}

// TestSharedCommitParentReadRefusesEveryMalformedCommit: commit parents and
// the mailbox's chain inspection read raw commit headers on the shared
// reader with the parser a reader of their own used. A malformed header is
// refused there too, is not remembered, and ends the shared reader.
func TestSharedCommitParentReadRefusesEveryMalformedCommit(t *testing.T) {
	root, git := initRepo(t)
	git.RememberImmutableObjects()
	tree := objectBatchTestEmptyTreeID
	parent := objectBatchTestCommits(t, git, 1)[0]
	for name, content := range map[string]string{
		"no tree":             "parent " + parent + "\n\n",
		"invalid tree":        "tree HEAD\n\n",
		"duplicate tree":      "tree " + tree + "\ntree " + tree + "\n\n",
		"invalid parent":      "tree " + tree + "\nparent HEAD\n\n",
		"duplicate parent":    "tree " + tree + "\nparent " + parent + "\nparent " + parent + "\n\n",
		"parent after author": "tree " + tree + "\n" + rawTransportTestIdentity + "parent " + parent + "\n\n",
		"unterminated header": "tree " + tree + "\nparent " + parent,
		"oversized header line": "tree " + tree + "\nparent " + parent + "\nx " +
			strings.Repeat("x", MaxTreeEntryBytes) + "\n\n",
	} {
		t.Run(name, func(t *testing.T) {
			commit := writeRawTransportCommit(t, root, content)
			for range 2 {
				_, err := git.CommitParents(t.Context(), commit)
				require.Error(t, err, "refused every time: a refusal is never remembered")
				assert.Nil(t, git.objectBatch().reader, "the refusal ends the shared reader")
			}
			err := git.UseObjectReader(t.Context(), func(reader *ObjectReader) error {
				_, err := reader.CommitParents(commit)
				return err
			})
			require.Error(t, err, "the chain inspection's read refuses it too")
			_, err = git.CommitParents(t.Context(), parent)
			require.NoError(t, err, "a sound commit is read again afterwards")
		})
	}
}
