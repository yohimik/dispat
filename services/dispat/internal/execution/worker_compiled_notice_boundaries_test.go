//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func TestCompiledWorkerNoticeRefusesMissingLocalAuthorities(t *testing.T) {
	worker, head, notice := newWorkerCompiledChannelTestNotice(t, bootstrapCompilationModeName)
	worker.Log = zerolog.Nop()
	t.Cleanup(worker.closeReturnChannels)

	mailbox := worker.Mailbox
	signer := worker.ReturnSigner
	ctx := t.Context()
	check := func(want string) {
		t.Helper()
		progress, err := worker.handleCompiledNotice(ctx, head, notice)
		require.ErrorContains(t, err, want)
		require.False(t, progress)
		require.Empty(t, worker.compiledRuns)
		require.Empty(t, worker.returnChannels)
	}
	worker.Mailbox = &fakeMailbox{}
	check(compiledNoticeMailboxError)
	worker.Mailbox, worker.ReturnSigner = mailbox, nil
	check(returnEndpointInvalidError)
	worker.ReturnSigner = signer

	// A second notice for a separately recorded drain cannot revive that
	// run, and a changed root cannot be substituted for the drained one.
	state := &workerCompiledUnavailable{bootstrapOID: notice.BootstrapOID, rootOID: "other-root", drained: true}
	worker.compiledUnavailable = map[string]*workerCompiledUnavailable{notice.Run: state}
	check(compiledGraphDrainIdentityError)
	state.rootOID = notice.GraphRootOID
	progress, err := worker.handleCompiledNotice(ctx, head, notice)
	require.NoError(t, err)
	require.False(t, progress)
	require.Same(t, state, worker.compiledUnavailable[notice.Run])
	require.Empty(t, worker.compiledRuns)
	require.Empty(t, worker.returnChannels)
	require.Empty(t, worker.mismatchedRuns, "the drained notice was not reconsidered as a roster mismatch")
	held, err := worker.NodeSlots.Held(ctx)
	require.NoError(t, err)
	require.Empty(t, held)
}

func TestInterpretedWorkerCannotStartBeforeItsPrivateCheckoutIsAvailable(t *testing.T) {
	worker, head, notice := newWorkerCompiledChannelTestNotice(t, bootstrapInterpretationModeName)
	worker.Log = zerolog.Nop()
	t.Cleanup(worker.closeReturnChannels)
	ctx := t.Context()
	progress, err := worker.handleCompiledNotice(ctx, head, notice)
	require.ErrorContains(t, err, interpretedRunMissingCallbackError)
	require.False(t, progress)
	require.Empty(t, worker.compiledRuns)

	calls := 0
	worker.PrepareInterpretedRun = func(context.Context, InterpretedRunOptions) (*InterpretedRun, error) {
		calls++
		return nil, nil
	}
	blocked := filepath.Join(t.TempDir(), "state")
	require.NoError(t, os.WriteFile(blocked, []byte("keep"), 0o600))
	worker.StateDir = blocked
	progress, err = worker.handleCompiledNotice(ctx, head, notice)
	var fsErr *os.PathError
	require.ErrorAs(t, err, &fsErr)
	require.False(t, progress)
	require.Zero(t, calls)
	require.Empty(t, worker.compiledRuns)
	require.Empty(t, worker.returnChannels)
	require.Empty(t, worker.mismatchedRuns)
	got, err := os.ReadFile(blocked)
	require.NoError(t, err)
	require.Equal(t, []byte("keep"), got)
}
