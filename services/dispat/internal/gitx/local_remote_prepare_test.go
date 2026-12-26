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

// preparedWriteVerbs are the git processes the first write into a local
// remote starts only to describe the stores and the remote, never to write.
var preparedWriteVerbs = []string{"--version", "config", "rev-parse"}

// countDescriptions is how many of the describing git processes a log shows.
func (l *localRemoteLog) countDescriptions() int {
	count := 0
	for _, verb := range preparedWriteVerbs {
		count += l.countVerb(verb)
	}
	return count
}

// listObjectFiles is every file under a repository's object folder.
func listObjectFiles(t *testing.T, gitDir string) []string {
	t.Helper()
	var files []string
	require.NoError(t, filepath.WalkDir(filepath.Join(gitDir, "objects"), func(path string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			files = append(files, path)
		}
		return err
	}))
	return files
}

// TestPrepareRemoteWritesLeavesTheWriteNothingToDescribe: once a handle read
// ahead what its first write into a local repository reads, the write starts
// none of the processes that describe the stores and the remote, and writes
// the same refs as a write that was not prepared. Preparing writes nothing.
func TestPrepareRemoteWritesLeavesTheWriteNothingToDescribe(t *testing.T) {
	counts := map[bool]int{}
	for _, isPrepared := range []bool{false, true} {
		f := newWriteFixture(t)
		git, log := newLoggedGitx(f.root)
		if isPrepared {
			objects := listObjectFiles(t, f.bare)
			git.PrepareRemoteWrites(t.Context(), f.bare)
			assert.Empty(t, f.refs(t), "preparing moves no ref")
			assert.Equal(t, objects, listObjectFiles(t, f.bare), "preparing writes no object")
			log.Reset()
		}
		// The handle shares its reader only once its mailbox is opened, after
		// the preparation, as a first node's does.
		git.RememberImmutableObjects()
		require.NoError(t, git.PushCreate(t.Context(), f.bare, f.third, "dispat-a"))
		assert.Equal(t, map[string]string{"refs/heads/dispat-a": f.third}, f.refs(t))
		log.requireNoTransport(t)
		counts[isPrepared] = log.countDescriptions()
		git.CloseLocalRemotes()
		git.CloseObjectReader()
	}
	t.Logf("describing git processes of the first write: %d unprepared, %d prepared", counts[false], counts[true])
	assert.Positive(t, counts[false], "the fixture no longer proves anything: an unprepared write describes nothing")
	assert.Zero(t, counts[true])
}

// TestPrepareRemoteWritesJudgesNoURL: a remote named by a URL is reached
// through the transport, so preparing it starts no process for it and
// reaches nothing.
func TestPrepareRemoteWritesJudgesNoURL(t *testing.T) {
	f := newWriteFixture(t)
	git, log := newLoggedGitx(f.root)
	git.PrepareRemoteWrites(t.Context(), "file://"+f.bare)
	for _, verb := range transportVerbs {
		assert.Zero(t, log.countVerb(verb), verb)
	}
	assert.False(t, strings.Contains(log.String(), localRemoteJudgedLocalMessage))
}

// TestPrepareRemoteWritesWarnsAboutNoPath: a mailbox path that cannot be
// read in place is no warning when it is prepared, only a debug line, and
// is judged again by the write that reaches it, which warns as it did when
// nothing was prepared. A run that stops before it writes says nothing
// about a mailbox it never used.
func TestPrepareRemoteWritesWarnsAboutNoPath(t *testing.T) {
	f := newLocalRemoteFixture(t)
	git, log := newLoggedGitx(f.root)
	defer git.CloseLocalRemotes()
	git.PrepareRemoteWrites(t.Context(), f.root)
	assert.Equal(t, map[string]int{"debug": 1},
		countLogLevels(log.String(), localRemoteJudgedTransportMessage), log.String())
	_, _ = git.ListRemoteHeads(t.Context(), f.root, "refs/heads/dispat-*")
	assert.Equal(t, map[string]int{"debug": 1, "warn": 1},
		countLogLevels(log.String(), localRemoteJudgedTransportMessage), log.String())
}
