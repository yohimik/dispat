// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build unix

package gitx

import (
	"bufio"
	"context"
	"encoding/json"
	"strings"
	"syscall"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const objectBatchLogTestBound = objectBatchCancelTestBound

// objectBatchLogFixture is a store with a shared reader whose lines are
// kept, and a commit and a tree it holds.
type objectBatchLogFixture struct {
	root   string
	git    *LocalGitx
	log    *lockedBuffer
	commit string
}

func newObjectBatchLogFixture(t *testing.T) objectBatchLogFixture {
	t.Helper()
	root, git := initRepo(t)
	fixture := objectBatchLogFixture{root: root, git: git, log: &lockedBuffer{}}
	git.Log = zerolog.New(fixture.log)
	git.RememberImmutableObjects()
	t.Cleanup(git.CloseObjectReader)
	fixture.commit = objectBatchTestCommits(t, git, 1)[0]
	return fixture
}

// read reads the commit's tree on the shared reader, or on a reader of
// its own when the shared one fails. No memo answers it.
func (f objectBatchLogFixture) read(ctx context.Context) error {
	return f.git.UseObjectReader(ctx, func(reader *ObjectReader) error {
		_, err := reader.ReadCommitTree(f.commit)
		return err
	})
}

// readerPid is the process of the running shared reader.
func (f objectBatchLogFixture) readerPid(t *testing.T) int {
	t.Helper()
	batch := f.git.objectBatch()
	batch.mu.Lock()
	defer batch.mu.Unlock()
	require.NotNil(t, batch.reader)
	return batch.reader.cmd.Process.Pid
}

// lines are the logged lines with the message.
func (f objectBatchLogFixture) lines(t *testing.T, message string) []map[string]any {
	t.Helper()
	var lines []map[string]any
	scanner := bufio.NewScanner(strings.NewReader(f.log.String()))
	for scanner.Scan() {
		line := map[string]any{}
		require.NoError(t, json.Unmarshal(scanner.Bytes(), &line))
		if line[zerolog.MessageFieldName] == message {
			lines = append(lines, line)
		}
	}
	return lines
}

// requireOneEnd checks that the reader's end was logged once, with its
// cause and level, and answers the line.
func (f objectBatchLogFixture) requireOneEnd(t *testing.T, cause string, level zerolog.Level) map[string]any {
	t.Helper()
	lines := f.lines(t, objectBatchEndedMessage)
	require.Len(t, lines, 1, "one end, one line: %s", f.log.String())
	assert.Equal(t, cause, lines[0][objectBatchEndedCauseLogField])
	assert.Equal(t, level.String(), lines[0][zerolog.LevelFieldName])
	return lines[0]
}

// TestEveryEndOfTheSharedReaderIsLoggedOnceWithItsCause: the idle timer, a
// failure, the end of a read's caller and CloseObjectReader each end the
// reader with one line that says why.
func TestEveryEndOfTheSharedReaderIsLoggedOnceWithItsCause(t *testing.T) {
	t.Run("idle", func(t *testing.T) {
		fixture := newObjectBatchLogFixture(t)
		fixture.git.objectBatch().idleTimeout = objectBatchTestShortIdle
		require.NoError(t, fixture.read(t.Context()))
		require.Eventually(t, func() bool {
			return len(fixture.lines(t, objectBatchEndedMessage)) > 0
		}, objectBatchTestIdleWait, objectBatchTestIdlePoll)
		fixture.git.CloseObjectReader()
		fixture.requireOneEnd(t, objectBatchIdleCause, zerolog.TraceLevel)
	})
	t.Run("failed", func(t *testing.T) {
		fixture := newObjectBatchLogFixture(t)
		require.NoError(t, fixture.read(t.Context()))
		_, err := fixture.git.CommitParents(t.Context(), objectBatchTestEmptyTreeID)
		require.Error(t, err, "a tree is not a commit")
		line := fixture.requireOneEnd(t, objectBatchFailedCause, zerolog.TraceLevel)
		assert.NotEmpty(t, line[zerolog.ErrorFieldName], "the read's failure is named")
	})
	t.Run("caller ended", func(t *testing.T) {
		fixture := newObjectBatchLogFixture(t)
		require.NoError(t, fixture.read(t.Context()))
		pid := fixture.readerPid(t)
		require.NoError(t, syscall.Kill(pid, syscall.SIGSTOP))
		t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGCONT) })
		bounded, cancel := context.WithTimeout(t.Context(), objectBatchLogTestBound)
		defer cancel()
		require.ErrorIs(t, fixture.read(bounded), context.DeadlineExceeded)
		fixture.requireOneEnd(t, objectBatchCallerEndedCause, zerolog.TraceLevel)
	})
	t.Run("closed", func(t *testing.T) {
		fixture := newObjectBatchLogFixture(t)
		require.NoError(t, fixture.read(t.Context()))
		fixture.git.CloseObjectReader()
		fixture.git.CloseObjectReader()
		fixture.requireOneEnd(t, objectBatchClosedCause, zerolog.TraceLevel)
	})
}

// TestAReadLeftByTheSharedReaderIsLoggedWithItsError: a read the shared
// reader failed and git then answered says so with the failure, which the
// answer would otherwise drop, on every path that repeats it.
func TestAReadLeftByTheSharedReaderIsLoggedWithItsError(t *testing.T) {
	killReader := func(t *testing.T, fixture objectBatchLogFixture) {
		t.Helper()
		require.NoError(t, fixture.read(t.Context()))
		require.NoError(t, syscall.Kill(fixture.readerPid(t), syscall.SIGKILL))
	}
	requireOneLeft := func(t *testing.T, fixture objectBatchLogFixture, message string) {
		t.Helper()
		lines := fixture.lines(t, message)
		require.Len(t, lines, 1, fixture.log.String())
		assert.Equal(t, zerolog.DebugLevel.String(), lines[0][zerolog.LevelFieldName])
		assert.NotEmpty(t, lines[0][zerolog.ErrorFieldName], "the shared reader's failure is kept")
		fixture.requireOneEnd(t, objectBatchFailedCause, zerolog.TraceLevel)
	}
	t.Run("a read of its own", func(t *testing.T) {
		fixture := newObjectBatchLogFixture(t)
		killReader(t, fixture)
		require.NoError(t, fixture.read(t.Context()), "a reader of its own answers")
		requireOneLeft(t, fixture, objectBatchLeftMessage)
	})
	t.Run("an object type", func(t *testing.T) {
		fixture := newObjectBatchLogFixture(t)
		killReader(t, fixture)
		kind, err := fixture.git.ObjectType(t.Context(), fixture.commit)
		require.NoError(t, err)
		assert.Equal(t, transportCommitKind, kind)
		requireOneLeft(t, fixture, objectBatchLeftMessage)
	})
	t.Run("a commit tree", func(t *testing.T) {
		fixture := newObjectBatchLogFixture(t)
		killReader(t, fixture)
		_, isAnswered := fixture.git.sharedCommitTree(t.Context(), fixture.commit)
		assert.False(t, isAnswered)
		requireOneLeft(t, fixture, objectBatchLeftMessage)
	})
	t.Run("a tree listing", func(t *testing.T) {
		fixture := newObjectBatchLogFixture(t)
		killReader(t, fixture)
		_, isListed := fixture.git.listTreeOnSharedReader(t.Context(), objectBatchTestEmptyTreeID)
		assert.False(t, isListed)
		requireOneLeft(t, fixture, treeListingSharedFallbackMessage)
	})
	t.Run("an answer about the object", func(t *testing.T) {
		fixture := newObjectBatchLogFixture(t)
		require.NoError(t, fixture.read(t.Context()))
		_, isAnswered := fixture.git.sharedCommitTree(t.Context(), objectBatchTestEmptyTreeID)
		assert.False(t, isAnswered)
		_, isAnswered = fixture.git.sharedObjectType(t.Context(), objectBatchTestMissingCommitID)
		assert.False(t, isAnswered)
		assert.Empty(t, fixture.lines(t, objectBatchLeftMessage), "a miss is no failure of the reader")
		assert.Empty(t, fixture.lines(t, objectBatchEndedMessage))
	})
}
