// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// sharedParentsFixture is a store that keeps a shared object reader and holds
// a commit with one parent, read through a stand-in for git that can corrupt
// the answers of the first reader it starts or of every reader.
type sharedParentsFixture struct {
	git    *LocalGitx
	parent string
	child  string
	// started counts the `cat-file --batch` processes the stand-in started.
	started string
}

const sharedParentsReaderLine = "reader\n"

func newSharedParentsFixture(t *testing.T, reply string, isEveryReader bool) *sharedParentsFixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the corrupting Git fixture uses a POSIX shell")
	}
	root := t.TempDir()
	commit := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", root, "-c", "user.name=t",
			"-c", "user.email=t@example.invalid", "commit-tree", "-m", "t", objectBatchTestEmptyTreeID}, args...)...).Output()
		require.NoError(t, err)
		return strings.TrimSpace(string(out))
	}
	out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput()
	require.NoError(t, err, "%s", out)
	parent := commit()
	child := commit("-p", parent)
	target := child
	if reply == "" {
		// Nothing to corrupt: every request reaches git.
		target, reply = "", "exit 1"
	}

	realGit, err := exec.LookPath("git")
	require.NoError(t, err)
	shim := t.TempDir()
	started := filepath.Join(shim, "started")
	every := "0"
	if isEveryReader {
		every = "1"
	}
	script := `#!/bin/sh
case "$*" in
*cat-file\ --batch)
  printf 'reader\n' >> "$T_STARTED"
  if [ "$T_EVERY" = 1 ] || mkdir "$T_FIRST" 2>/dev/null; then
    while IFS= read -r oid; do
      if [ "$oid" = "$T_TARGET" ]; then
        ` + reply + `
        exit 0
      fi
      printf '%s\n' "$oid" | "$T_GIT" "$@" || exit "$?"
    done
    exit 0
  fi;;
esac
exec "$T_GIT" "$@"
`
	require.NoError(t, os.WriteFile(filepath.Join(shim, "git"), []byte(script), 0o755))
	t.Setenv("PATH", shim+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("T_GIT", realGit)
	t.Setenv("T_STARTED", started)
	t.Setenv("T_FIRST", filepath.Join(shim, "first"))
	t.Setenv("T_EVERY", every)
	t.Setenv("T_TARGET", target)

	git := &LocalGitx{Dir: root}
	git.RememberImmutableObjects()
	t.Cleanup(git.CloseObjectReader)
	return &sharedParentsFixture{git: git, parent: parent, child: child, started: started}
}

func (f *sharedParentsFixture) readersStarted(t *testing.T) int {
	t.Helper()
	out, err := os.ReadFile(f.started)
	if os.IsNotExist(err) {
		return 0
	}
	require.NoError(t, err)
	return strings.Count(string(out), sharedParentsReaderLine)
}

func (f *sharedParentsFixture) parents(t *testing.T) ([]string, error) {
	t.Helper()
	return f.git.newCommitParentReader(t.Context()).CommitParents(f.child)
}

// TestCommitParentsOnTheSharedReaderStartNoProcess: once the store's reader
// runs, the parents of a commit not read before cost no git process.
func TestCommitParentsOnTheSharedReaderStartNoProcess(t *testing.T) {
	f := newSharedParentsFixture(t, "", false)
	_, err := f.git.newCommitParentReader(t.Context()).CommitParents(f.parent)
	require.NoError(t, err)
	require.Equal(t, 1, f.readersStarted(t), "the first read starts the shared reader")

	before := GitInvocations()
	parents, err := f.parents(t)
	require.NoError(t, err)
	require.Equal(t, []string{f.parent}, parents)
	require.Zero(t, GitInvocations()-before, "the read is answered by the running reader")
	require.Equal(t, 1, f.readersStarted(t))
}

// sharedParentsCorruptReplies are answers the shared reader may give about
// the commit asked for; each is refused by the checks of the read itself.
var sharedParentsCorruptReplies = map[string]string{
	"wrong id":       `printf '%040d commit 0\n\n' 0`,
	"short contents": `printf '%s commit 100\ntree' "$oid"`,
	"no terminator":  `printf '%s commit 0\n' "$oid"`,
	"wrong type":     `printf '%s blob 0\n\n' "$oid"`,
	"invalid size":   `printf '%s commit many\n' "$oid"`,
	"malformed body": `printf '%s commit 6\nhello\n\n' "$oid"`,
	"missing answer": `printf '%s missing\n' "$oid"`,
}

// TestCommitParentsRepeatACorruptSharedAnswerOnAReaderOfTheirOwn: a corrupt
// answer of the shared reader is never accepted. The read is repeated on a
// reader of its own, whose answer is the one returned; when that reader
// gives the same corrupt answer, the read fails.
func TestCommitParentsRepeatACorruptSharedAnswerOnAReaderOfTheirOwn(t *testing.T) {
	for name, reply := range sharedParentsCorruptReplies {
		t.Run(name, func(t *testing.T) {
			f := newSharedParentsFixture(t, reply, false)
			parents, err := f.parents(t)
			require.NoError(t, err)
			require.Equal(t, []string{f.parent}, parents, "the private reader's answer rules")
			require.Equal(t, 2, f.readersStarted(t), "the shared reader, then one of the read's own")
		})
		t.Run(name+" on every reader", func(t *testing.T) {
			f := newSharedParentsFixture(t, reply, true)
			parents, err := f.parents(t)
			require.Error(t, err)
			require.Nil(t, parents)
		})
	}
}

// TestCommitParentsRefuseAnOversizedSharedAnswer: a commit header past the
// read's bound is a transport limit, refused without a repeat, and it ends
// the shared reader.
func TestCommitParentsRefuseAnOversizedSharedAnswer(t *testing.T) {
	f := newSharedParentsFixture(t,
		`size=300000; printf '%s commit %s\n' "$oid" "$size"; head -c "$size" /dev/zero | tr '\000' x; printf '\n'`, false)
	parents, err := f.parents(t)
	require.ErrorIs(t, err, ErrTransportLimit)
	require.Nil(t, parents)
	require.Equal(t, 1, f.readersStarted(t), "a read past its bound is not repeated")
	batch := f.git.objectBatch()
	batch.mu.Lock()
	defer batch.mu.Unlock()
	require.Nil(t, batch.reader, "the shared reader was ended")
}

// TestAFailedSharedTypeAnswerIsLeftToTheOneShotCommand: whether a store holds
// a commit is asked of its shared reader, and a corrupt answer there is left
// to `rev-parse` directly, with no reader of the question's own in between.
func TestAFailedSharedTypeAnswerIsLeftToTheOneShotCommand(t *testing.T) {
	f := newSharedParentsFixture(t, `printf '%040d commit 0\n\n' 0`, false)
	before := GitInvocations()
	require.NoError(t, f.git.ImportCommitFrom(t.Context(), f.git.Dir, f.child))
	// The source check: the shared reader's corrupt answer ends it, and
	// `rev-parse` answers. The store check: a new shared reader answers.
	require.Equal(t, 2, f.readersStarted(t), "no reader of the question's own was started")
	require.Equal(t, uint64(3), GitInvocations()-before, "two shared readers and one rev-parse")
}
