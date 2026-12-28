// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

const (
	retirementRecoveryBranch   = "dispat-retiring-claim"
	retirementRecoveryOffline  = "offline-slot-authority"
	retirementRecoveryOtherRun = "other-active-run"
	retirementRecoveryHeldTask = "api:build"
	retirementRecoveryAttempt  = 1
	retirementRecoveryWeight   = 1
)

type retirementRecoveryReturnClient struct {
	workerReturnx
	closes int
}

func (client *retirementRecoveryReturnClient) Close() { client.closes++ }

func TestSealedCompiledRetirementPreservesUnresolvedReturnAndPhysicalCapacity(t *testing.T) {
	fixture := newCompiledRefreshFixture(t)
	installCompiledRefreshRun(fixture)
	worker, run := fixture.worker, fixture.run
	run.frontier.sealed = true
	runID := run.binding.Run
	worker.returnChannels = map[string]*workerReturnChannel{runID: run.channel}
	channel := &retirementRecoveryReturnClient{workerReturnx: run.channel.client}
	run.channel.client = channel
	unavailableChannel := &retirementRecoveryReturnClient{workerReturnx: fixture.client}
	worker.compiledUnavailable = map[string]*workerCompiledUnavailable{
		runID: {channel: &workerReturnChannel{client: unavailableChannel}},
	}
	assertRetained := func() {
		t.Helper()
		require.Same(t, run, worker.compiledRuns[runID])
		require.Same(t, run.channel, worker.returnChannels[runID])
		require.Zero(t, channel.closes)
		require.Zero(t, unavailableChannel.closes)
	}

	assignment := Assignment{Header: Header{Run: runID, Branch: retirementRecoveryBranch}}
	worker.pendingReturn = map[string]*pendingReturnClaim{
		retirementRecoveryBranch: {assignment: assignment},
	}
	retired, err := worker.retireSealedCompiledRun(t.Context(), run)
	require.NoError(t, err)
	require.False(t, retired)
	assertRetained()
	delete(worker.pendingReturn, retirementRecoveryBranch)

	worker.parkedReturn = map[string]*parkedReturnRun{
		runID: {entries: map[string]*parkedReturnClaim{retirementRecoveryBranch: {assignment: assignment}}},
	}
	retired, err = worker.retireSealedCompiledRun(t.Context(), run)
	require.NoError(t, err)
	require.False(t, retired)
	assertRetained()
	delete(worker.parkedReturn[runID].entries, retirementRecoveryBranch)

	lease, acquired, err := worker.NodeSlots.TryReserve(t.Context(), NodeSlotIntent{Run: runID, Task: retirementRecoveryHeldTask,
		Attempt: retirementRecoveryAttempt, Weight: retirementRecoveryWeight})
	require.NoError(t, err)
	require.True(t, acquired)
	offline := filepath.Join(t.TempDir(), retirementRecoveryOffline)
	journal := worker.NodeSlots.dir
	require.NoError(t, os.Rename(journal, offline))
	retired, err = worker.retireSealedCompiledRun(t.Context(), run)
	require.ErrorIs(t, err, os.ErrNotExist)
	require.False(t, retired)
	assertRetained()

	require.NoError(t, os.Rename(offline, journal))
	retired, err = worker.retireSealedCompiledRun(t.Context(), run)
	require.NoError(t, err)
	require.False(t, retired)
	assertRetained()
	require.NoError(t, worker.NodeSlots.ReleaseSettled(t.Context(), lease.ID, continuationTestSettleOID))

	other, acquired, err := worker.NodeSlots.TryReserve(t.Context(), NodeSlotIntent{Run: retirementRecoveryOtherRun, Task: retirementRecoveryHeldTask,
		Attempt: retirementRecoveryAttempt, Weight: retirementRecoveryWeight})
	require.NoError(t, err)
	require.True(t, acquired)
	retired, err = worker.retireSealedCompiledRun(t.Context(), run)
	require.NoError(t, err)
	require.True(t, retired)
	require.Equal(t, 1, channel.closes)
	require.Equal(t, 1, unavailableChannel.closes)
	require.Empty(t, worker.compiledRuns)
	require.Empty(t, worker.returnChannels)
	require.Empty(t, worker.compiledUnavailable)
	require.Empty(t, worker.parkedReturn)
	held, err := worker.NodeSlots.Held(t.Context())
	require.NoError(t, err)
	require.Equal(t, []NodeSlotLease{other}, held)
}

func TestInterpretationCheckoutCleanupReportsAFileBlockingThePrivateRoot(t *testing.T) {
	store := t.TempDir()
	root := filepath.Join(store, interpretationWorkDir)
	content := []byte("operator state")
	require.NoError(t, os.WriteFile(root, content, interpretationCheckoutDirMode))
	logs := &lockedBuffer{}
	worker := &Worker{StateDir: store, Log: zerolog.New(logs)}

	dir, err := worker.resolveInterpretationCheckoutDir()
	require.ErrorContains(t, err, root)
	require.Empty(t, dir)
	worker.removeOrphanInterpretationCheckouts(nil)
	warnings := logs.lines(t, interpretationOrphanRetainedMessage)
	require.Len(t, warnings, 1)
	require.Equal(t, "warn", warnings[0]["level"])
	require.Equal(t, root, warnings[0][interpretationCheckoutDirLogField])
	remaining, err := os.ReadFile(root)
	require.NoError(t, err)
	require.Equal(t, content, remaining)

	require.NoError(t, os.Remove(root))
	dir, err = worker.resolveInterpretationCheckoutDir()
	require.NoError(t, err)
	require.Equal(t, root, dir)
	require.DirExists(t, root)
}
