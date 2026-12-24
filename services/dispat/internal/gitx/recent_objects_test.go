// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeRecentMessage writes one message through a handle that keeps a
// shared reader, as a mailbox's does, and answers its commit and objects.
func writeRecentMessage(t *testing.T, f *writeFixture) (*LocalGitx, string, []string) {
	t.Helper()
	git, _ := newLoggedGitx(f.root)
	git.RememberImmutableObjects()
	t.Cleanup(git.CloseObjectReader)
	t.Cleanup(git.CloseLocalRemotes)
	// The handle keeps what it writes once it has a local remote to copy to.
	_, isLocal := git.resolveRemote(t.Context(), f.bare).(*localRepositoryRemote)
	require.True(t, isLocal)
	oid, err := git.WriteTransportMessage(t.Context(), TransportMessage{Kind: "choreography-claim", Folder: "dispat",
		Document: []byte(`{"recent":true}`), Signature: "signature", Parents: []string{f.third}})
	require.NoError(t, err)
	git.recentObjects.mu.Lock()
	written := append([]string(nil), git.recentObjects.order...)
	git.recentObjects.mu.Unlock()
	require.Len(t, written, 5, "the message's two blobs, two trees and commit are kept")
	return git, oid, written
}

// A message this process just wrote is copied into a local remote from
// memory: the copy asks the store for none of its objects, so it succeeds
// even when the store's files of them, still of the size they were written
// with, could not be read (the one difference from git push that remains),
// and the remote then holds every one of them.
func TestACopyReadsTheObjectsOfAMessageItJustWroteFromMemory(t *testing.T) {
	f := newWriteFixture(t)
	f.seed(t, map[string]string{"refs/heads/dispat-base": f.third})
	git, oid, written := writeRecentMessage(t, f)
	for _, object := range written {
		path := filepath.Join(f.root, ".git", "objects", object[:2], object[2:])
		info, err := os.Stat(path)
		require.NoError(t, err)
		require.NoError(t, os.Chmod(path, 0o600))
		require.NoError(t, os.WriteFile(path, bytes.Repeat([]byte{'x'}, int(info.Size())), 0o600))
	}
	require.NoError(t, git.PushCreate(t.Context(), f.bare, oid, "dispat-a"))
	assert.Equal(t, oid, f.refs(t)["refs/heads/dispat-a"])
	for _, object := range written {
		assert.NoError(t, exec.Command("git", "-C", f.bare, "cat-file", "-e", object).Run())
	}
}

// An object the store lost after this process wrote it (a prune) is not
// copied from memory: the copy reads the store as git push would, finds it
// missing, and the remote's ref is not created.
func TestACopyDoesNotCopyFromMemoryAnObjectTheStoreLost(t *testing.T) {
	f := newWriteFixture(t)
	f.seed(t, map[string]string{"refs/heads/dispat-base": f.third})
	git, oid, written := writeRecentMessage(t, f)
	for _, object := range written {
		require.NoError(t, os.Remove(filepath.Join(f.root, ".git", "objects", object[:2], object[2:])))
	}
	require.Error(t, git.PushCreate(t.Context(), f.bare, oid, "dispat-a"))
	assert.NotContains(t, f.refs(t), "refs/heads/dispat-a")
	for _, object := range written {
		assert.Error(t, exec.Command("git", "-C", f.bare, "cat-file", "-e", object).Run())
	}
}

// What memory answers is hashed like what the store answers: content that
// does not hash to its name is corrupt and nothing is copied.
func TestACopyRefusesRememberedContentThatDoesNotHashToItsName(t *testing.T) {
	f := newWriteFixture(t)
	f.seed(t, map[string]string{"refs/heads/dispat-base": f.third})
	git, oid, written := writeRecentMessage(t, f)
	git.recentObjects.mu.Lock()
	object := git.recentObjects.objects[written[0]]
	object.content = []byte("something else")
	git.recentObjects.objects[written[0]] = object
	git.recentObjects.mu.Unlock()
	err := git.PushCreate(t.Context(), f.bare, oid, "dispat-a")
	require.ErrorIs(t, err, ErrRemoteRefused)
	assert.Contains(t, err.Error(), "does not hash to its name")
	assert.NotContains(t, f.refs(t), "refs/heads/dispat-a")
}

// An object whose loose file the store still has but cut short is not
// copied from memory: the copy reads the store, as git push would, finds the
// file corrupt and copies nothing.
func TestACopyDoesNotCopyFromMemoryAnObjectWhoseFileWasCutShort(t *testing.T) {
	f := newWriteFixture(t)
	f.seed(t, map[string]string{"refs/heads/dispat-base": f.third})
	git, oid, written := writeRecentMessage(t, f)
	for _, object := range written {
		path := filepath.Join(f.root, ".git", "objects", object[:2], object[2:])
		require.NoError(t, os.Chmod(path, 0o600))
		require.NoError(t, os.Truncate(path, 0))
	}
	require.Error(t, git.PushCreate(t.Context(), f.bare, oid, "dispat-a"))
	assert.NotContains(t, f.refs(t), "refs/heads/dispat-a")
}

// An object whose loose file was replaced by something other than a regular
// file is not answered from memory, even when its size is the one written: a
// symbolic link whose target is as long as the object was.
func TestAnObjectWhoseFileIsNoLongerARegularFileIsNotAnsweredFromMemory(t *testing.T) {
	f := newWriteFixture(t)
	f.seed(t, map[string]string{"refs/heads/dispat-base": f.third})
	git, _, written := writeRecentMessage(t, f)
	_, _, isKept := git.recentObjects.load(written[0])
	require.True(t, isKept)
	path := filepath.Join(f.root, ".git", "objects", written[0][:2], written[0][2:])
	info, err := os.Lstat(path)
	require.NoError(t, err)
	require.NoError(t, os.Chmod(path, 0o600))
	require.NoError(t, os.Remove(path))
	require.NoError(t, os.Symlink(strings.Repeat("x", int(info.Size())), path))
	linked, err := os.Lstat(path)
	require.NoError(t, err)
	require.Equal(t, info.Size(), linked.Size())
	_, _, isKept = git.recentObjects.load(written[0])
	assert.False(t, isKept)
}

// What a handle keeps of a message is its own copy: a caller that reuses
// its document's buffer once the message is written changes nothing a later
// copy reads.
func TestARememberedMessageIsACopyOfWhatTheCallerWrote(t *testing.T) {
	f := newWriteFixture(t)
	f.seed(t, map[string]string{"refs/heads/dispat-base": f.third})
	git, _ := newLoggedGitx(f.root)
	git.RememberImmutableObjects()
	t.Cleanup(git.CloseObjectReader)
	t.Cleanup(git.CloseLocalRemotes)
	_, isLocal := git.resolveRemote(t.Context(), f.bare).(*localRepositoryRemote)
	require.True(t, isLocal)
	document := []byte(`{"recent":true}`)
	oid, err := git.WriteTransportMessage(t.Context(), TransportMessage{Kind: "choreography-claim", Folder: "dispat",
		Document: document, Signature: "signature", Parents: []string{f.third}})
	require.NoError(t, err)
	document[2] = 'X'
	require.NoError(t, git.PushCreate(t.Context(), f.bare, oid, "dispat-a"))
	assert.Equal(t, oid, f.refs(t)["refs/heads/dispat-a"])
}

// A handle with no remote that is a repository on this machine keeps
// nothing of what it writes: no copy would read it.
func TestAHandleWithoutALocalRemoteKeepsNothingItWrites(t *testing.T) {
	f := newWriteFixture(t)
	f.seed(t, map[string]string{"refs/heads/dispat-base": f.third})
	git, _ := newLoggedGitx(f.root)
	git.RememberImmutableObjects()
	t.Cleanup(git.CloseObjectReader)
	_, err := git.WriteTransportMessage(t.Context(), TransportMessage{Kind: "choreography-claim", Folder: "dispat",
		Document: []byte(`{"recent":true}`), Signature: "signature", Parents: []string{f.third}})
	require.NoError(t, err)
	git.recentObjects.mu.Lock()
	defer git.recentObjects.mu.Unlock()
	assert.Empty(t, git.recentObjects.objects)
}

// The kept objects are bounded by count and by bytes, oldest dropped first.
func TestRecentObjectsAreBounded(t *testing.T) {
	var recent recentObjects
	recent.enable()
	path := filepath.Join(t.TempDir(), "kept")
	require.NoError(t, os.WriteFile(path, nil, 0o600))
	formatPath := func(string) string { return path }
	for index := range recentObjectsMaximumCount + 3 {
		recent.remember(formatPath, transportObject{kind: "blob", oid: strings.Repeat("0", 8) + string(rune('a'+index%26)) +
			strings.Repeat("1", index/26+1), content: []byte{1}})
	}
	assert.Len(t, recent.objects, recentObjectsMaximumCount)
	assert.Len(t, recent.order, recentObjectsMaximumCount)
	recent.remember(formatPath, transportObject{kind: "blob", oid: "large", content: make([]byte, recentObjectsMaximumBytes-1)})
	_, _, isKept := recent.load("large")
	assert.True(t, isKept)
	assert.LessOrEqual(t, recent.bytes, recentObjectsMaximumBytes)
	recent.remember(formatPath, transportObject{kind: "blob", oid: "too-large", content: make([]byte, recentObjectsMaximumBytes+1)})
	_, _, isKept = recent.load("too-large")
	assert.False(t, isKept)
}
