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

func TestNodeSlotReleaseRefusesACounterUnderflowAndRecoversAfterRepair(t *testing.T) {
	root, authority, lease := nodeSlotsErrorsHeld(t)
	ctx := t.Context()
	summary := nodeSlotsErrorsSummary(t, authority)
	bad := summary
	bad.Used = 0
	require.NoError(t, authority.writeSummary(bad))

	err := authority.ReleaseSettled(ctx, lease.ID, nodeSlotsErrorsEvidenceOID)
	require.ErrorContains(t, err, nodeSlotReleaseExceedsUsageErrorText)
	require.Equal(t, bad, nodeSlotsErrorsSummary(t, authority))
	kept, err := authority.readLease(lease.ID)
	require.NoError(t, err)
	require.Equal(t, lease, kept)
	require.NoFileExists(t, filepath.Join(authority.dir, nodeSlotPendingTransactionFileName))

	require.NoError(t, authority.writeSummary(summary))
	cold, err := OpenNodeSlotAuthority(ctx, root, nodeSlotsErrorsNode, nodeSlotsErrorsCapacity)
	require.NoError(t, err)
	require.Equal(t, authority.AuthorityID(), cold.AuthorityID())
	require.NoError(t, cold.ReleaseSettled(ctx, lease.ID, nodeSlotsErrorsEvidenceOID))
	held, err := cold.Held(ctx)
	require.NoError(t, err)
	require.Empty(t, held)
}

func TestNodeSlotReleaseRetainsTheLeaseWhenTheHandoverJournalCannotBeRead(t *testing.T) {
	journal := newHandoverJournal(t, 2)
	predecessor := journal.reserve("pkg:build", 1)
	successor, ok := journal.handOver(predecessor, "pkg:record", 1)
	require.True(t, ok)
	root := journal.a.handoverDir()
	renamed := root + "-offline"
	require.NoError(t, os.Rename(root, renamed))
	nodeSlotsErrorsWrite(t, root, "not a directory", nodeSlotPrivateFileMode)

	summary := journal.summary()
	require.ErrorIs(t, journal.a.ReleaseSettled(t.Context(), predecessor.ID, handoverTestEvidence), syscall.ENOTDIR)
	require.Equal(t, summary, journal.summary())
	require.FileExists(t, journal.a.leasePath(predecessor.ID))
	require.FileExists(t, journal.a.leasePath(successor.ID))
	require.NoFileExists(t, filepath.Join(journal.a.dir, nodeSlotPendingTransactionFileName))

	require.NoError(t, os.Remove(root))
	require.NoError(t, os.Rename(renamed, root))
	journal.reopen()
	journal.requireUsed(1, nodeSlotHandoverVersion, predecessor, successor)
	journal.release(predecessor)
	journal.requireUsed(1, nodeSlotVersion, successor)
}

func TestNodeSlotRecoveryPreservesLocalCompletionWhenTheSummaryCannotDebitIt(t *testing.T) {
	root, authority, lease := nodeSlotsErrorsHeld(t)
	ctx := t.Context()
	terminal := nodeSlotLocalTerminal{Lease: lease, Completion: NodeSlotLocalCompletion{
		Run: lease.Intent.Run, Task: lease.Intent.Task, Attempt: lease.Intent.Attempt, Status: nodeSlotConfirmedStopStatus}}
	require.NoError(t, authority.writeNewDocument(authority.settlementPath(lease.ID), terminal))
	summary := nodeSlotsErrorsSummary(t, authority)
	bad := summary
	bad.Used = 0
	require.NoError(t, authority.writeSummary(bad))

	cold, err := OpenNodeSlotAuthority(ctx, root, nodeSlotsErrorsNode, nodeSlotsErrorsCapacity)
	require.ErrorContains(t, err, nodeSlotReleaseExceedsUsageErrorText)
	require.Nil(t, cold)
	require.FileExists(t, authority.leasePath(lease.ID))
	require.FileExists(t, authority.settlementPath(lease.ID))
	require.NoFileExists(t, filepath.Join(authority.dir, nodeSlotPendingTransactionFileName))

	require.NoError(t, authority.writeSummary(summary))
	cold, err = OpenNodeSlotAuthority(ctx, root, nodeSlotsErrorsNode, nodeSlotsErrorsCapacity)
	require.NoError(t, err)
	held, err := cold.Held(ctx)
	require.NoError(t, err)
	require.Empty(t, held)
	require.NoFileExists(t, authority.leasePath(lease.ID))
	require.NoFileExists(t, authority.settlementPath(lease.ID))
}
