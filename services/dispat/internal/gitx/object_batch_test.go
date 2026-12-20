// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	objectBatchTestReadCount       = 5
	objectBatchTestGoroutineCount  = 8
	objectBatchTestRepeatCount     = 25
	objectBatchTestShortIdle       = 50 * time.Millisecond
	objectBatchTestIdleWait        = 2 * time.Second
	objectBatchTestIdlePoll        = 10 * time.Millisecond
	objectBatchTestMissingCommitID = "0123456789abcdef0123456789abcdef01234567"
	objectBatchTestEmptyTreeID     = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
)

// objectBatchTestGit runs git in dir and answers its trimmed output.
func objectBatchTestGit(t *testing.T, dir string, stdin string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, out)
	return strings.TrimSpace(string(out))
}

func objectBatchTestCommits(t *testing.T, git *LocalGitx, count int) []string {
	t.Helper()
	p := NewPlumbing(git)
	tree := p.MakeTree(t.Context(), nil)
	commits := []string{}
	var parents []string
	for range count {
		commit := p.CommitTree(t.Context(), tree, parents, "object-batch-test")
		commits = append(commits, commit)
		parents = []string{commit}
	}
	require.NoError(t, p.Err())
	return commits
}

func TestSharedObjectReaderAnswersRepeatedReadsOnOneProcess(t *testing.T) {
	_, git := initRepo(t)
	git.RememberImmutableObjects()
	commits := objectBatchTestCommits(t, git, objectBatchTestReadCount)
	for index, commit := range commits {
		parents, err := git.CommitParents(t.Context(), commit)
		require.NoError(t, err)
		if index > 0 {
			require.Equal(t, []string{commits[index-1]}, parents)
		}
	}
	require.Equal(t, 1, git.objectBatch().starts, "every read is answered by one batch reader")
}

func TestSharedObjectReaderSeesObjectsWrittenAfterItStarted(t *testing.T) {
	root, git := initRepo(t)
	git.RememberImmutableObjects()
	first := objectBatchTestCommits(t, git, 1)[0]
	_, err := git.CommitParents(t.Context(), first)
	require.NoError(t, err)
	// A loose object written by another process after the reader started.
	loose := objectBatchTestGit(t, root, "", "commit-tree", "-p", first, "-m", "loose", objectBatchTestEmptyTreeID)
	parents, err := git.CommitParents(t.Context(), loose)
	require.NoError(t, err)
	require.Equal(t, []string{first}, parents)
	// A pack written by another process after the reader started: git
	// re-scans its packs on a miss.
	sourceRoot, _ := initRepo(t)
	packed := objectBatchTestGit(t, sourceRoot, "", "commit-tree", "-m", "packed elsewhere",
		objectBatchTestEmptyTreeID)
	objectBatchTestGit(t, sourceRoot, "", "update-ref", "refs/heads/packed", packed)
	objectBatchTestGit(t, root, "", "-c", "fetch.unpackLimit=1", "-c", "transfer.unpackLimit=1",
		"fetch", "--no-tags", sourceRoot, "refs/heads/packed:refs/heads/packed")
	require.NoFileExists(t, filepath.Join(root, ".git", "objects", packed[:2], packed[2:]),
		"the fetched commit sits in a pack, not loose")
	parents, err = git.CommitParents(t.Context(), packed)
	require.NoError(t, err)
	require.Empty(t, parents)
	require.Equal(t, 1, git.objectBatch().starts, "the shared reader found both without a restart")
}

func TestSharedObjectReaderEndsAtAFailureAndStartsAgain(t *testing.T) {
	_, git := initRepo(t)
	git.RememberImmutableObjects()
	commit := objectBatchTestCommits(t, git, 1)[0]
	_, err := git.CommitParents(t.Context(), commit)
	require.NoError(t, err)
	_, err = git.CommitParents(t.Context(), objectBatchTestMissingCommitID)
	require.ErrorIs(t, err, ErrObjectMissing, "a miss answers what a reader of its own answers")
	require.NotNil(t, git.objectBatch().reader, "a miss is an answer: the reader stays at an object boundary")
	_, err = git.CommitParents(t.Context(), objectBatchTestEmptyTreeID)
	require.Error(t, err, "a tree is not a commit")
	require.Nil(t, git.objectBatch().reader, "a read that left the pipe mid-object ends the shared reader")
	other := objectBatchTestCommits(t, git, 2)[1]
	_, err = git.CommitParents(t.Context(), other)
	require.NoError(t, err)
	require.Equal(t, 2, git.objectBatch().starts, "the next read starts the reader again")
}

func TestSharedObjectReaderEndsWhenIdle(t *testing.T) {
	_, git := initRepo(t)
	git.RememberImmutableObjects()
	git.objectBatch().idleTimeout = objectBatchTestShortIdle
	commit := objectBatchTestCommits(t, git, 1)[0]
	_, err := git.CommitParents(t.Context(), commit)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		batch := git.objectBatch()
		batch.mu.Lock()
		defer batch.mu.Unlock()
		return batch.reader == nil
	}, objectBatchTestIdleWait, objectBatchTestIdlePoll, "an idle reader is ended")
	git.CloseObjectReader()
}

func TestSharedObjectReaderServesConcurrentReadsOneAtATime(t *testing.T) {
	_, git := initRepo(t)
	git.RememberImmutableObjects()
	commits := objectBatchTestCommits(t, git, objectBatchTestGoroutineCount+1)
	var group sync.WaitGroup
	failures := make(chan error, objectBatchTestGoroutineCount)
	for index := range objectBatchTestGoroutineCount {
		group.Go(func() {
			var err error
			for range objectBatchTestRepeatCount {
				var parents []string
				// A batch reader of its own each time: the shared reader
				// is what the goroutines contend for, not the memo.
				parents, err = git.UseObjectReaderParents(t.Context(), commits[index+1])
				if err == nil && (len(parents) != 1 || parents[0] != commits[index]) {
					err = ErrObjectMissing
				}
				if err != nil {
					break
				}
			}
			failures <- err
		})
	}
	group.Wait()
	close(failures)
	for err := range failures {
		require.NoError(t, err)
	}
	require.Equal(t, 1, git.objectBatch().starts, "no read interleaved with another on the shared pipe")
	git.CloseObjectReader()
}

func TestWalkCommitTreeListsWhatLsTreeLists(t *testing.T) {
	root, git := initRepo(t)
	git.RememberImmutableObjects()
	blob := objectBatchTestGit(t, root, "payload", "hash-object", "-w", "--stdin")
	link := objectBatchTestGit(t, root, "target", "hash-object", "-w", "--stdin")
	gitlink := objectBatchTestCommits(t, git, 1)[0]
	deep := objectBatchTestGit(t, root, "100644 blob "+blob+"\tleaf.json\x00", "mktree", "-z")
	nested := objectBatchTestGit(t, root, "040000 tree "+deep+"\tdeeper\x00100755 blob "+blob+"\trun.sh\x00", "mktree", "-z")
	top := objectBatchTestGit(t, root, "100644 blob "+blob+"\ta.json\x00120000 blob "+link+"\tb-link\x00"+
		"160000 commit "+gitlink+"\tc-module\x00040000 tree "+nested+"\tdispat\x00100644 blob "+blob+"\tz.sig\x00", "mktree", "-z")
	commit := objectBatchTestGit(t, root, "", "commit-tree", "-m", "walk", top)
	var listed, walked []TreeEntry
	p := NewPlumbing(git)
	p.ListTree(t.Context(), commit, func(entry TreeEntry) error {
		entry.Size = 0
		listed = append(listed, entry)
		return nil
	})
	require.NoError(t, p.Err())
	require.NoError(t, git.WalkCommitTree(t.Context(), commit, func(entry TreeEntry) error {
		entry.Size = 0
		walked = append(walked, entry)
		return nil
	}))
	require.Len(t, listed, 6)
	require.Equal(t, listed, walked)
	require.ErrorIs(t, git.WalkCommitTree(t.Context(), top, func(TreeEntry) error { return nil }),
		errObjectBatchNotACommit, "a tree is left to ls-tree")
	require.ErrorIs(t, git.WalkCommitTree(t.Context(), "HEAD", func(TreeEntry) error { return nil }),
		errObjectBatchNotACommit, "a revision expression is left to ls-tree")
	require.Equal(t, 1, git.objectBatch().starts, "answers about other objects keep the reader")
	git.CloseObjectReader()
}

func TestCommitTreeEntryAtPathAnswersWhatTreeEntryAtPathAnswers(t *testing.T) {
	_, git := initRepo(t)
	git.RememberImmutableObjects()
	ctx := t.Context()
	p := NewPlumbing(git)
	emptyTree := p.MakeTree(ctx, nil)
	blob := p.HashObject(ctx, strings.NewReader("payload"))
	root := p.MakeTree(ctx, []TreeEntry{
		{Mode: TreeModeDir, Type: "tree", OID: emptyTree, Name: "outputs"},
		{Mode: TreeModeFile, Type: "blob", OID: blob, Name: "payload"},
	})
	commit := p.CommitTree(ctx, root, nil, "tree-entry-test")
	require.NoError(t, p.Err())
	for _, path := range []string{"missing", "outputs", "payload", "output", "outputs/x"} {
		expected, expectedFound := p.TreeEntryAtPath(ctx, commit, path)
		entry, found := p.CommitTreeEntryAtPath(ctx, commit, path)
		require.NoError(t, p.Err())
		require.Equal(t, expectedFound, found, path)
		require.Equal(t, expected, entry, path)
	}
	require.Equal(t, 1, git.objectBatch().starts)
	git.CloseObjectReader()
}

// UseObjectReaderParents reads one commit's parents on the store's reader,
// bypassing the memo.
func (c *LocalGitx) UseObjectReaderParents(ctx context.Context, oid string) ([]string, error) {
	var parents []string
	err := c.UseObjectReader(ctx, func(reader *ObjectReader) error {
		var err error
		parents, err = reader.CommitParents(oid)
		return err
	})
	return parents, err
}

// BenchmarkCommitParentsOnObjectReader reports the git processes one commit
// read starts, on a reader of its own per read and on the shared reader.
func BenchmarkCommitParentsOnObjectReader(b *testing.B) {
	for _, shared := range []bool{false, true} {
		name := "own-reader"
		if shared {
			name = "shared-reader"
		}
		b.Run(name, func(b *testing.B) {
			root := b.TempDir()
			initialized, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput()
			require.NoError(b, err, "%s", initialized)
			out, err := exec.Command("git", "-C", root, "-c", "user.name=bench", "-c", "user.email=bench@example.invalid",
				"commit-tree", "-m", "bench", objectBatchTestEmptyTreeID).Output()
			require.NoError(b, err)
			commit := strings.TrimSpace(string(out))
			git := &LocalGitx{Dir: root}
			if shared {
				git.RememberImmutableObjects()
				defer git.CloseObjectReader()
			}
			before := GitInvocations()
			b.ResetTimer()
			for range b.N {
				if _, err := git.UseObjectReaderParents(b.Context(), commit); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(GitInvocations()-before)/float64(b.N), "git-processes/op")
		})
	}
}
