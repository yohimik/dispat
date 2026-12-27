//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func TestWorkerShutdownKeepsOnlyInterpretationsWithDurableLeases(t *testing.T) {
	ctx := t.Context()
	const node, busyRun, idleRun, failingRun = "node-a", "busy-run", "idle-run", "failing-run"
	root := t.TempDir()
	require.NoError(t, os.Chmod(root, 0o700))
	authority, err := OpenNodeSlotAuthority(ctx, root, node, 1)
	require.NoError(t, err)
	intent := NodeSlotIntent{Run: busyRun, Task: "pkg:build", Attempt: 1, Weight: 1}
	lease, acquired, err := authority.TryReserve(ctx, intent)
	require.NoError(t, err)
	require.True(t, acquired)
	changed, err := OpenNodeSlotAuthority(ctx, root, node, 2)
	require.ErrorContains(t, err, nodeSlotCapacityChangedWhileOccupiedErrorText)
	require.Nil(t, changed)

	state := t.TempDir()
	makeRun := func(name string, closeErr error) *workerCompiledRun {
		path := filepath.Join(state, name)
		require.NoError(t, os.Mkdir(path, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(path, "checkout"), []byte(name), 0o600))
		return &workerCompiledRun{binding: ChoreographyRunBinding{Run: name}, joining: true,
			interpreted: &InterpretedRun{Dir: path, Close: func() error {
				return errors.Join(os.RemoveAll(path), closeErr)
			}}}
	}
	cleanupError := errors.New("test checkout cleanup failure")
	busy, idle, failed := makeRun(busyRun, nil), makeRun(idleRun, nil), makeRun(failingRun, cleanupError)
	client := &compiledDrainRecoveryClient{}
	worker := &Worker{Node: node, StateDir: state, Mailbox: &fakeMailbox{}, NodeSlots: authority,
		Report: NodeReport{Capacity: 1}, Log: zerolog.Nop(), PrepareStore: func(ctx context.Context) error { return ctx.Err() },
		compiledRuns:   map[string]*workerCompiledRun{busyRun: busy, idleRun: idle, failingRun: failed},
		returnChannels: map[string]*workerReturnChannel{busyRun: {client: client}}}
	stopCtx, stop := context.WithCancel(ctx)
	stop()
	require.Equal(t, StopSignal, worker.Serve(stopCtx))
	require.ErrorIs(t, worker.Err(), cleanupError)
	require.True(t, client.isClosed)
	require.Empty(t, worker.returnChannels)
	require.Nil(t, idle.interpreted)
	require.Nil(t, failed.interpreted)
	require.NoDirExists(t, filepath.Join(state, idleRun))
	require.NoDirExists(t, filepath.Join(state, failingRun))
	require.NotNil(t, busy.interpreted)
	content, err := os.ReadFile(filepath.Join(busy.interpreted.Dir, "checkout"))
	require.NoError(t, err)
	require.Equal(t, busyRun, string(content))
	held, err := authority.Held(ctx)
	require.NoError(t, err)
	require.Equal(t, []NodeSlotLease{lease}, held)

	require.NoError(t, authority.ReleaseLocalSettled(ctx, lease.ID, NodeSlotLocalCompletion{
		Run: intent.Run, Task: intent.Task, Attempt: intent.Attempt, Status: nodeSlotSucceededStatus}))
	changed, err = OpenNodeSlotAuthority(ctx, root, node, 2)
	require.NoError(t, err)
	require.Equal(t, authority.AuthorityID(), changed.AuthorityID())
	_, acquired, err = changed.TryReserve(ctx, NodeSlotIntent{Run: "next-run", Task: "next:build", Attempt: 1, Weight: 2})
	require.NoError(t, err)
	require.True(t, acquired)
}
