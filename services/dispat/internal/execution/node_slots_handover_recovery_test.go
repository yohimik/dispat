//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNodeSlotHandoverCannotTakeWeightFromAnAlreadyHeldSuccessor(t *testing.T) {
	journal := newHandoverJournal(t, nodeSlotDurableFullWeight)
	finishing := journal.reserve(nodeSlotDurableFinishingTask, nodeSlotDurableWeight)
	successor := journal.reserve(nodeSlotDurableSuccessorTask, nodeSlotDurableWeight)
	ctx := t.Context()

	uncarried := successor.Intent
	uncarried.Recovery = nil
	taken, acquired, err := journal.a.TryReserveHandover(ctx, finishing, uncarried)
	require.EqualError(t, err, nodeSlotInvalidIntentErrorText)
	require.False(t, acquired)
	require.Zero(t, taken)
	previousPath := journal.a.leasePath(finishing.ID)
	require.NoError(t, os.Chmod(previousPath, nodeSlotsErrorsPublicFile))
	taken, acquired, err = journal.a.TryReserveHandover(ctx, finishing, successor.Intent)
	require.ErrorContains(t, err, nodeSlotUnsafeDocumentErrorText)
	require.False(t, acquired)
	require.Zero(t, taken)

	require.NoError(t, os.Chmod(previousPath, nodeSlotPrivateFileMode))
	taken, acquired, err = journal.a.TryReserveHandover(ctx, finishing, successor.Intent)
	require.EqualError(t, err, nodeSlotAttemptLeaseUnresolvedErrorText)
	require.False(t, acquired)
	require.Zero(t, taken)
	require.NoFileExists(t, filepath.Join(journal.a.dir, nodeSlotPendingTransactionFileName))
	journal.requireUsed(nodeSlotDurableFullWeight, nodeSlotVersion, finishing, successor)

	journal.release(successor)
	taken, acquired, err = journal.a.TryReserveHandover(ctx, finishing, successor.Intent)
	require.NoError(t, err)
	require.True(t, acquired)
	require.Equal(t, successor, taken)
	journal.requireUsed(nodeSlotDurableWeight, nodeSlotHandoverVersion, finishing, taken)
}

func TestNodeSlotHandoverReplayRequiresTheJournaledPredecessor(t *testing.T) {
	journal := newHandoverJournal(t, nodeSlotDurableFullWeight)
	finishing := journal.reserve(nodeSlotDurableFinishingTask, nodeSlotDurableWeight)
	other := journal.reserve(nodeSlotDurableControlTask, nodeSlotDurableWeight)
	intent := handoverTestIntent(nodeSlotDurableSuccessorTask, nodeSlotDurableWeight)
	successor := NodeSlotLease{ID: nodeSlotLeaseID(intent), Intent: intent}
	ctx := t.Context()

	recordPath := journal.a.handoverPath(successor.ID)
	require.NoError(t, os.Mkdir(journal.a.handoverDir(), nodeSlotPrivateDirectoryMode))
	require.NoError(t, journal.a.writeDocument(recordPath, nodeSlotHandover{Predecessor: other, Successor: successor}))
	record, err := os.ReadFile(recordPath)
	require.NoError(t, err)

	taken, acquired, err := journal.a.TryReserveHandover(ctx, finishing, intent)
	require.EqualError(t, err, nodeSlotHandoverConflictErrorText)
	require.False(t, acquired)
	require.Zero(t, taken)
	retained, err := os.ReadFile(recordPath)
	require.NoError(t, err)
	require.Equal(t, record, retained)
	wal := filepath.Join(journal.a.dir, nodeSlotPendingTransactionFileName)
	require.FileExists(t, wal)
	require.Equal(t, nodeSlotVersion, journal.summary().Version)
	_, err = journal.a.CountHandovers(ctx)
	require.EqualError(t, err, nodeSlotHandoverConflictErrorText)
	blocked, err := OpenNodeSlotAuthority(ctx, journal.root, finishing.Intent.Recovery.Node, journal.cap)
	require.EqualError(t, err, nodeSlotHandoverConflictErrorText)
	require.Nil(t, blocked)

	require.NoError(t, os.Remove(recordPath))
	journal.reopen()
	journal.requireUsed(nodeSlotDurableFullWeight, nodeSlotHandoverVersion, finishing, other, successor)
	require.NoFileExists(t, wal)
	journal.release(other)
	journal.requireUsed(nodeSlotDurableWeight, nodeSlotHandoverVersion, finishing, successor)
	journal.release(finishing)
	journal.requireUsed(nodeSlotDurableWeight, nodeSlotVersion, successor)
}
