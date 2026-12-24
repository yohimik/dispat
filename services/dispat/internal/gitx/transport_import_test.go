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

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func TestImportCommitFromAnotherRepositoryWithoutCreatingRefs(t *testing.T) {
	sourceDir, _ := initRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(sourceDir, "source.txt"), []byte("snapshot bytes\n"), 0o644))
	runGit(t, sourceDir, "add", "source.txt")
	runGit(t, sourceDir, "commit", "-q", "-m", "source snapshot")
	oid := strings.TrimSpace(runGit(t, sourceDir, "rev-parse", "HEAD"))
	runGit(t, sourceDir, "tag", "-a", "source-record", "-m", "source-record", oid)

	storeDir := filepath.Join(t.TempDir(), "coordinator.git")
	out, err := exec.Command("git", "init", "-q", "--bare", storeDir).CombinedOutput()
	require.NoError(t, err, "git init --bare: %s", out)
	store := &LocalGitx{Dir: storeDir, Log: zerolog.Nop()}
	require.NoError(t, store.ImportCommitFrom(t.Context(), sourceDir, oid))
	got, err := store.ResolveCommit(t.Context(), oid)
	require.NoError(t, err)
	require.Equal(t, oid, got)
	require.Equal(t, "snapshot bytes", strings.TrimSpace(runGit(t, storeDir, "show", oid+":source.txt")))
	require.Empty(t, strings.TrimSpace(runGit(t, storeDir, "for-each-ref", "--format=%(refname)")),
		"the source import leaves no snapshot, relay, remote-tracking or tag ref")
	// A source snapshot is a detached commit made for this task, not a commit
	// advertised by a source ref. The local import must carry that exact object.
	command := exec.Command("git", "-C", sourceDir, "commit-tree", oid+"^{tree}", "-p", oid)
	command.Stdin = strings.NewReader("detached task snapshot\n")
	detached, err := command.CombinedOutput()
	require.NoError(t, err, "git commit-tree: %s", detached)
	detachedOID := strings.TrimSpace(string(detached))
	require.NoError(t, store.ImportCommitFrom(t.Context(), sourceDir, detachedOID))
	got, err = store.ResolveCommit(t.Context(), detachedOID)
	require.NoError(t, err)
	require.Equal(t, detachedOID, got)
	require.Empty(t, strings.TrimSpace(runGit(t, storeDir, "for-each-ref", "--format=%(refname)")))
	require.NoError(t, store.ImportCommitFrom(t.Context(), sourceDir, oid), "retry is idempotent")
	require.ErrorIs(t, store.ImportCommitFrom(t.Context(), sourceDir, strings.Repeat("a", 40)), ErrCommitNotOnRef)
	require.Error(t, store.ImportCommitFrom(t.Context(), sourceDir, "HEAD"), "a ref name cannot replace an exact commit id")
}

// A private store's import keeps the one pack the source sent: no object of
// the commit's closure becomes a loose file, the commit and its history read
// back by id, and no ref is created.
func TestImportCommitAsPackFromKeepsOnePackAndNoLooseObject(t *testing.T) {
	sourceDir, _ := initRepo(t)
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		require.NoError(t, os.WriteFile(filepath.Join(sourceDir, name), []byte(name+"\n"), 0o644))
	}
	runGit(t, sourceDir, "add", "-A")
	runGit(t, sourceDir, "commit", "-q", "-m", "history")
	head := strings.TrimSpace(runGit(t, sourceDir, "rev-parse", "HEAD"))
	command := exec.Command("git", "-C", sourceDir, "commit-tree", head+"^{tree}", "-p", head)
	command.Stdin = strings.NewReader("detached planning snapshot\n")
	detached, err := command.CombinedOutput()
	require.NoError(t, err, "git commit-tree: %s", detached)
	snapshot := strings.TrimSpace(string(detached))

	storeDir := filepath.Join(t.TempDir(), "private")
	out, err := exec.Command("git", "init", "-q", storeDir).CombinedOutput()
	require.NoError(t, err, "git init: %s", out)
	store := &LocalGitx{Dir: storeDir, Log: zerolog.Nop()}
	require.NoError(t, store.ImportCommitAsPackFrom(t.Context(), sourceDir, snapshot))

	counts := runGit(t, storeDir, "count-objects", "-v")
	require.Contains(t, counts, "count: 0\n", "no object of the closure is a loose file")
	require.Contains(t, counts, "packs: 1\n")
	require.Equal(t, head, strings.TrimSpace(runGit(t, storeDir, "rev-parse", snapshot+"^")))
	require.Equal(t, "b.txt", strings.TrimSpace(runGit(t, storeDir, "show", snapshot+":b.txt")))
	require.Empty(t, strings.TrimSpace(runGit(t, storeDir, "for-each-ref", "--format=%(refname)")))
	require.NoError(t, store.ImportCommitAsPackFrom(t.Context(), sourceDir, snapshot), "retry is idempotent")
	require.Contains(t, runGit(t, storeDir, "count-objects", "-v"), "packs: 1\n", "a held commit is not fetched again")
}

// TestImportCommitAsPackFromFlushesNothing: git flushes a fetched pack and
// its index to the disk unless told otherwise. A private store is removed
// when its one read ends, so its import tells git not to.
func TestImportCommitAsPackFromFlushesNothing(t *testing.T) {
	sourceDir, _ := initRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(sourceDir, "a.txt"), []byte("a\n"), 0o644))
	runGit(t, sourceDir, "add", "-A")
	runGit(t, sourceDir, "commit", "-q", "-m", "history")
	head := strings.TrimSpace(runGit(t, sourceDir, "rev-parse", "HEAD"))
	storeDir := filepath.Join(t.TempDir(), "private")
	out, err := exec.Command("git", "init", "-q", storeDir).CombinedOutput()
	require.NoError(t, err, "git init: %s", out)
	var log bytes.Buffer
	store := &LocalGitx{Dir: storeDir, Log: zerolog.New(&log).Level(zerolog.TraceLevel)}

	require.NoError(t, store.ImportCommitAsPackFrom(t.Context(), sourceDir, head))

	var fetches int
	for line := range strings.Lines(log.String()) {
		if !strings.Contains(line, `"fetch"`) {
			continue
		}
		fetches++
		require.Contains(t, line, `"core.fsync=none"`, "the private store's fetch flushes nothing")
	}
	require.Equal(t, 1, fetches)
}
