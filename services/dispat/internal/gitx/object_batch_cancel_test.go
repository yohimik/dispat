// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build unix

package gitx

import (
	"context"
	"errors"
	"io"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	objectBatchCancelTestBound  = 200 * time.Millisecond
	objectBatchCancelTestPrompt = 5 * time.Second
	objectBatchCancelTestBlob   = 1 << 20
)

// TestASharedReadEndsWithItsCaller: a shared reader that stops answering does
// not hold its caller, nor anyone after it. The caller's end kills the reader,
// the read answers the caller's error at once, the next read is answered on a
// fresh reader, and the stopped process is gone.
func TestASharedReadEndsWithItsCaller(t *testing.T) {
	root, git := initRepo(t)
	git.RememberImmutableObjects()
	blob := objectBatchTestGit(t, root, "shared\n", "hash-object", "-w", "--stdin")
	readBlob := func(ctx context.Context) error {
		return git.UseObjectReader(ctx, func(reader *ObjectReader) error {
			_, err := reader.ReadBlob(blob, io.Discard, objectBatchCancelTestBlob)
			return err
		})
	}
	require.NoError(t, readBlob(t.Context()))
	batch := git.objectBatch()
	batch.mu.Lock()
	pid := batch.reader.cmd.Process.Pid
	batch.mu.Unlock()
	require.NoError(t, syscall.Kill(pid, syscall.SIGSTOP))
	// A reader left stopped by a failing test is let go again.
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGCONT) })

	bounded, cancel := context.WithTimeout(t.Context(), objectBatchCancelTestBound)
	defer cancel()
	answered := make(chan error, 1)
	started := time.Now()
	go func() { answered <- readBlob(bounded) }()
	select {
	case err := <-answered:
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.Less(t, time.Since(started), objectBatchCancelTestPrompt)
	case <-time.After(objectBatchCancelTestPrompt):
		t.Fatal("a read on a reader that stopped answering outlived its caller")
	}

	require.NoError(t, readBlob(t.Context()), "the next read is answered")
	require.Equal(t, 2, batch.starts, "on a fresh reader")
	err := syscall.Kill(pid, 0)
	require.True(t, errors.Is(err, syscall.ESRCH), "the stopped reader's process is gone: %v", err)
	git.CloseObjectReader()
}

// TestAReadQueuedBehindAStalledReadEndsWithItsOwnCaller: a read that waits
// for the shared reader while another read holds it stalled is let go by
// its own caller's end, not only by the holder's (review E, finding 12).
func TestAReadQueuedBehindAStalledReadEndsWithItsOwnCaller(t *testing.T) {
	root, git := initRepo(t)
	git.RememberImmutableObjects()
	blob := objectBatchTestGit(t, root, "queued\n", "hash-object", "-w", "--stdin")
	readBlob := func(ctx context.Context) error {
		return git.UseObjectReader(ctx, func(reader *ObjectReader) error {
			_, err := reader.ReadBlob(blob, io.Discard, objectBatchCancelTestBlob)
			return err
		})
	}
	require.NoError(t, readBlob(t.Context()))
	batch := git.objectBatch()
	batch.mu.Lock()
	pid := batch.reader.cmd.Process.Pid
	batch.mu.Unlock()
	require.NoError(t, syscall.Kill(pid, syscall.SIGSTOP))
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGCONT) })

	holding, release := context.WithCancel(t.Context())
	held := make(chan error, 1)
	go func() { held <- readBlob(holding) }()
	require.Eventually(t, func() bool { return len(batch.turn) == 1 }, objectBatchCancelTestPrompt, time.Millisecond,
		"the first read holds the reader")
	bounded, cancel := context.WithTimeout(t.Context(), objectBatchCancelTestBound)
	defer cancel()
	queued := make(chan error, 1)
	go func() { queued <- readBlob(bounded) }()
	select {
	case err := <-queued:
		require.ErrorIs(t, err, context.DeadlineExceeded)
	case <-time.After(objectBatchCancelTestPrompt):
		release()
		t.Fatal("a queued read outlived its own caller")
	}
	select {
	case <-held:
		t.Fatal("the stalled read ended without its caller")
	default:
	}
	release()
	require.ErrorIs(t, <-held, context.Canceled)
	require.NoError(t, readBlob(t.Context()), "the next read is answered")
	git.CloseObjectReader()
}
