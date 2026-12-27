//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	nodeSlotDurableFinishingTask = "pkg:publish"
	nodeSlotDurableSuccessorTask = "pkg:record"
	nodeSlotDurableControlTask   = "other:build"
	nodeSlotDurableWeight        = 1
	nodeSlotDurableFullWeight    = 2
)

func TestNodeSlotHandoverReplaysAfterRecordDirectoryReturns(t *testing.T) {
	journal := newHandoverJournal(t, nodeSlotDurableFullWeight)
	finishing := journal.reserve(nodeSlotDurableFinishingTask, nodeSlotDurableWeight)
	control := journal.reserve(nodeSlotDurableControlTask, nodeSlotDurableWeight)
	intent := handoverTestIntent(nodeSlotDurableSuccessorTask, nodeSlotDurableWeight)
	wantSuccessor := NodeSlotLease{ID: nodeSlotLeaseID(intent), Intent: intent}
	recordDir := journal.a.handoverDir()
	nodeSlotsErrorsWrite(t, recordDir, nodeSlotsErrorsGarbage, nodeSlotPrivateFileMode)

	successor, acquired, err := journal.a.TryReserveHandover(t.Context(), finishing, intent)

	require.ErrorIs(t, err, syscall.ENOTDIR)
	require.False(t, acquired)
	require.Zero(t, successor)
	require.FileExists(t, filepath.Join(journal.a.dir, nodeSlotPendingTransactionFileName))
	written, err := journal.a.readLease(wantSuccessor.ID)
	require.NoError(t, err)
	require.Equal(t, wantSuccessor, written)
	require.Equal(t, nodeSlotVersion, journal.summary().Version)
	require.Equal(t, nodeSlotDurableFullWeight, journal.summary().Used)

	require.NoError(t, os.Remove(recordDir))
	journal.reopen()
	journal.requireUsed(nodeSlotDurableFullWeight, nodeSlotHandoverVersion, finishing, wantSuccessor, control)
	require.NoFileExists(t, filepath.Join(journal.a.dir, nodeSlotPendingTransactionFileName))
	journal.release(finishing)
	journal.requireUsed(nodeSlotDurableFullWeight, nodeSlotVersion, wantSuccessor, control)
}

func TestNodeSlotHandoverReleaseReplaysAfterRecordRemovalFails(t *testing.T) {
	journal := newHandoverJournal(t, nodeSlotDurableFullWeight)
	finishing := journal.reserve(nodeSlotDurableFinishingTask, nodeSlotDurableWeight)
	control := journal.reserve(nodeSlotDurableControlTask, nodeSlotDurableWeight)
	successor, acquired := journal.handOver(finishing, nodeSlotDurableSuccessorTask, nodeSlotDurableWeight)
	require.True(t, acquired)
	recordDir := journal.a.handoverDir()
	makeNodeSlotDirReadOnly(t, recordDir)

	err := journal.a.ReleaseSettled(t.Context(), finishing.ID, handoverTestEvidence)

	require.ErrorIs(t, err, os.ErrPermission)
	require.NoFileExists(t, journal.a.leasePath(finishing.ID))
	require.FileExists(t, journal.a.handoverPath(successor.ID))
	require.FileExists(t, filepath.Join(journal.a.dir, nodeSlotPendingTransactionFileName))
	require.Equal(t, nodeSlotHandoverVersion, journal.summary().Version)
	require.Equal(t, nodeSlotDurableFullWeight, journal.summary().Used)

	require.NoError(t, os.Chmod(recordDir, nodeSlotPrivateDirectoryMode))
	journal.reopen()
	journal.requireUsed(nodeSlotDurableFullWeight, nodeSlotVersion, successor, control)
	require.NoFileExists(t, journal.a.handoverPath(successor.ID))
	require.NoFileExists(t, filepath.Join(journal.a.dir, nodeSlotPendingTransactionFileName))
	journal.release(successor)
	journal.requireUsed(nodeSlotDurableWeight, nodeSlotVersion, control)
}

func TestNodeSlotLocalSettlementReplaysAfterLeaseRemovalFails(t *testing.T) {
	root, authority, lease := nodeSlotsErrorsHeld(t)
	control, acquired, err := authority.TryReserve(t.Context(), nodeSlotsErrorsIntent(nodeSlotDurableControlTask))
	require.NoError(t, err)
	require.True(t, acquired)
	completion := NodeSlotLocalCompletion{Run: lease.Intent.Run, Task: lease.Intent.Task,
		Attempt: lease.Intent.Attempt, Status: nodeSlotConfirmedStopStatus}
	leaseDir := authority.leaseDir()
	makeNodeSlotDirReadOnly(t, leaseDir)

	err = authority.ReleaseLocalSettled(t.Context(), lease.ID, completion)

	require.ErrorIs(t, err, os.ErrPermission)
	require.FileExists(t, authority.leasePath(lease.ID))
	require.FileExists(t, authority.settlementPath(lease.ID))
	require.FileExists(t, filepath.Join(authority.dir, nodeSlotPendingTransactionFileName))
	require.Equal(t, nodeSlotsErrorsCapacity, nodeSlotsErrorsSummary(t, authority).Used)
	blocked, err := OpenNodeSlotAuthority(t.Context(), root, nodeSlotsErrorsNode, nodeSlotsErrorsCapacity)
	require.ErrorIs(t, err, os.ErrPermission)
	require.Nil(t, blocked)

	require.NoError(t, os.Chmod(leaseDir, nodeSlotPrivateDirectoryMode))
	reopened, err := OpenNodeSlotAuthority(t.Context(), root, nodeSlotsErrorsNode, nodeSlotsErrorsCapacity)
	require.NoError(t, err)
	held, err := reopened.Held(t.Context())
	require.NoError(t, err)
	require.Equal(t, []NodeSlotLease{control}, held)
	require.Equal(t, control.Intent.Weight, nodeSlotsErrorsSummary(t, reopened).Used)
	require.NoFileExists(t, reopened.settlementPath(lease.ID))
	require.NoFileExists(t, filepath.Join(reopened.dir, nodeSlotPendingTransactionFileName))
}

func makeNodeSlotDirReadOnly(t *testing.T, path string) {
	t.Helper()
	require.NoError(t, os.Chmod(path, nodeSlotsErrorsReadOnlyMode))
	t.Cleanup(func() { require.NoError(t, os.Chmod(path, nodeSlotPrivateDirectoryMode)) })
}
