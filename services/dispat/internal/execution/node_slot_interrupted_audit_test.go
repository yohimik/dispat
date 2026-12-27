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

const nodeSlotInterruptedAuditHeldDirectory = "saved-handovers"

func TestNodeSlotReleaseCannotOverlapAnUnreadableHandoverRecord(t *testing.T) {
	j := newHandoverJournal(t, nodeSlotDurableFullWeight)
	finishing := j.reserve(nodeSlotDurableFinishingTask, nodeSlotDurableWeight)
	other := j.reserve(nodeSlotDurableControlTask, nodeSlotDurableWeight)
	successor, acquired := j.handOver(finishing, nodeSlotDurableSuccessorTask, nodeSlotDurableWeight)
	require.True(t, acquired)
	ctx := t.Context()
	records := j.a.handoverDir()
	saved := filepath.Join(t.TempDir(), nodeSlotInterruptedAuditHeldDirectory)
	require.NoError(t, os.Rename(records, saved))
	nodeSlotsErrorsWrite(t, records, nodeSlotsErrorsGarbage, nodeSlotPrivateFileMode)

	err := j.a.ReleaseSettled(ctx, finishing.ID, handoverTestEvidence)
	require.ErrorIs(t, err, syscall.ENOTDIR)
	require.FileExists(t, j.a.leasePath(finishing.ID))
	taken, acquired, err := j.a.TryReserveHandover(ctx, other, handoverTestIntent(nodeSlotsErrorsOtherTask, nodeSlotDurableWeight))
	require.ErrorIs(t, err, syscall.ENOTDIR)
	require.False(t, acquired)
	require.Zero(t, taken)
	require.NoFileExists(t, filepath.Join(j.a.dir, nodeSlotPendingTransactionFileName))
	require.Equal(t, nodeSlotDurableFullWeight, j.summary().Used)

	require.NoError(t, os.Remove(records))
	require.NoError(t, os.Rename(saved, records))
	j.reopen()
	j.requireUsed(nodeSlotDurableFullWeight, nodeSlotHandoverVersion, finishing, other, successor)
	j.release(finishing)
	j.requireUsed(nodeSlotDurableFullWeight, nodeSlotVersion, other, successor)
}

func TestNodeSlotReleaseReplayKeepsAConflictingLeaseAndOriginalJournal(t *testing.T) {
	j := newHandoverJournal(t, nodeSlotDurableFullWeight)
	finishing := j.reserve(nodeSlotDurableFinishingTask, nodeSlotDurableWeight)
	successor, acquired := j.handOver(finishing, nodeSlotDurableSuccessorTask, nodeSlotDurableWeight)
	require.True(t, acquired)
	ctx := t.Context()
	summary := j.summary()
	wal, err := j.a.releaseTransaction(summary, finishing, handoverTestEvidence)
	require.NoError(t, err)
	j.crashAfter(wal, 0)
	conflicting := finishing
	conflicting.Intent.Recovery = nil
	path := j.a.leasePath(finishing.ID)
	require.NoError(t, j.a.writeDocument(path, conflicting))

	blocked, err := OpenNodeSlotAuthority(ctx, j.root, finishing.Intent.Recovery.Node, j.cap)
	require.EqualError(t, err, nodeSlotReleaseConflictErrorText)
	require.Nil(t, blocked)
	lease, err := j.a.readLease(finishing.ID)
	require.NoError(t, err)
	require.Equal(t, conflicting, lease)
	require.FileExists(t, filepath.Join(j.a.dir, nodeSlotPendingTransactionFileName))
	require.FileExists(t, j.a.handoverPath(successor.ID))
	require.Equal(t, summary, j.summary())

	require.NoError(t, j.a.writeDocument(path, finishing))
	j.reopen()
	j.requireUsed(nodeSlotDurableWeight, nodeSlotVersion, successor)
	require.NoFileExists(t, filepath.Join(j.a.dir, nodeSlotPendingTransactionFileName))
}

func TestNodeSlotStartupRetainsUnverifiableLocalSettlementUntilLeaseAuditPasses(t *testing.T) {
	root, authority, finished := nodeSlotsErrorsHeld(t)
	ctx := t.Context()
	intent := nodeSlotsErrorsIntent(nodeSlotDurableControlTask)
	other, acquired, err := authority.TryReserve(ctx, intent)
	require.NoError(t, err)
	require.True(t, acquired)
	completion := NodeSlotLocalCompletion{Run: finished.Intent.Run, Task: finished.Intent.Task,
		Attempt: finished.Intent.Attempt, Status: nodeSlotConfirmedStopStatus}
	terminal := nodeSlotLocalTerminal{Lease: finished, Completion: completion}
	terminalPath := authority.settlementPath(finished.ID)
	require.NoError(t, authority.ReleaseSettled(ctx, finished.ID, nodeSlotsErrorsEvidenceOID))
	require.NoError(t, authority.writeDocument(terminalPath, terminal))
	otherPath := authority.leasePath(other.ID)
	saved, err := os.ReadFile(otherPath)
	require.NoError(t, err)
	nodeSlotsErrorsWrite(t, otherPath, nodeSlotsErrorsGarbage, nodeSlotPrivateFileMode)

	reopened, err := OpenNodeSlotAuthority(ctx, root, nodeSlotsErrorsNode, nodeSlotsErrorsCapacity)
	require.Error(t, err)
	require.Nil(t, reopened)
	require.FileExists(t, terminalPath, "a consumed settlement is retained while the remaining usage cannot be verified")
	require.NoFileExists(t, authority.leasePath(finished.ID))
	require.Equal(t, other.Intent.Weight, nodeSlotsErrorsSummary(t, authority).Used)

	require.NoError(t, os.WriteFile(otherPath, saved, nodeSlotPrivateFileMode))
	reopened, err = OpenNodeSlotAuthority(ctx, root, nodeSlotsErrorsNode, nodeSlotsErrorsCapacity)
	require.NoError(t, err)
	require.NoFileExists(t, terminalPath)
	held, err := reopened.Held(ctx)
	require.NoError(t, err)
	require.Equal(t, []NodeSlotLease{other}, held)
}
