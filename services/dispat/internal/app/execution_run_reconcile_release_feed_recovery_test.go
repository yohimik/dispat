//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

const (
	retainedReleaseRecoveryFinalityReadError        = "retained release finality cannot be read"
	retainedReleaseRecoveryNoStopError              = "has no signed run-stopping fence"
	retainedReleaseRecoverySealedError              = "already has a signed run seal"
	retainedReleaseRecoveryInvalidCapacityRootError = "opening retained first-node capacity"
	retainedReleaseRecoveryCapacityConfigDirectory  = "capacity"
	retainedReleaseRecoveryHomeEnvName              = "HOME"
	retainedReleaseRecoveryConfigEnvName            = "XDG_CONFIG_HOME"
	retainedReleaseRecoveryLedgerPageCount          = 1
	retainedReleaseRecoveryBranchRefPrefix          = "refs/heads/"
	retainedReleaseRecoveryDeleteTagFlag            = "-d"
)

func TestRetainedReleaseReopenedFeedEnforcesReadOnlyAndProtectedOwnership(t *testing.T) {
	f := newRetainedReleaseReplayFixture(t, nil)
	ctx := t.Context()
	identity := f.armedIdentity(f.options.BootstrapOID, f.options.Ledger.OID)
	require.NoError(t, f.journal.write(identity))
	initial, err := f.persist.LedgerHead(ctx)
	require.NoError(t, err)

	cold := f.cold()
	t.Cleanup(cold.git.CloseLocalRemotes)
	readOnly, err := cold.openRetainedRelease(ctx, f.journal, identity, true)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, readOnly.plan.close()) })
	head, err := readOnly.persist.LedgerHead(ctx)
	require.NoError(t, err)
	require.Equal(t, initial, head)
	cursor, err := readOnly.persist.StopClaims(ctx)
	require.ErrorContains(t, err, retirementFeedWriteRefused)
	require.Empty(t, cursor)

	writable, err := cold.openRetainedRelease(ctx, f.journal, identity, false)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, writable.plan.close()) })
	path := filepath.Join(f.journal.dir, firstRunJournalIdentityFileName)
	require.NoError(t, os.Remove(path))
	cursor, err = writable.persist.StopClaims(ctx)
	require.ErrorIs(t, err, os.ErrNotExist)
	require.ErrorContains(t, err, retainedReleaseOwnershipLostError)
	require.Empty(t, cursor)

	other := identity
	other.Generation = reconcileRecoveryOtherGeneration
	require.NoError(t, f.journal.write(other))
	cursor, err = writable.persist.StopClaims(ctx)
	require.ErrorContains(t, err, retainedReleaseOwnershipLostError)
	require.Empty(t, cursor)
	require.Equal(t, initial.OID, recordGit(t, f.remote, retirementReadRefCommand, f.options.Ledger.Branch))

	require.NoError(t, f.journal.write(identity))
	cursor, err = writable.persist.StopClaims(ctx)
	require.NoError(t, err)
	require.NotEqual(t, initial, cursor)
	page, err := f.persist.ReadEvents(ctx, initial, retainedReleaseRecoveryLedgerPageCount)
	require.NoError(t, err)
	require.Len(t, page.Events, retainedReleaseRecoveryLedgerPageCount)
	require.Equal(t, execution.ChoreographyRunStopping, page.Events[0].Kind)
	require.Equal(t, cursor, page.Head)
	require.Equal(t, cursor.OID, recordGit(t, f.remote, retirementReadRefCommand, f.options.Ledger.Branch))
	require.ErrorContains(t, verifyRetirementHead(ctx, readOnly.persist, initial), retirementHeadChanged)
	require.NoError(t, verifyRetirementHead(ctx, readOnly.persist, cursor))

	ref := retainedReleaseRecoveryBranchRefPrefix + f.options.Ledger.Branch
	fixtureGit(t, f.remote, retirementReturnRecoveryUpdateRefCommand, retirementReturnRecoveryDeleteRefFlag, ref)
	require.ErrorContains(t, verifyRetirementHead(ctx, readOnly.persist, cursor), retainedReleaseRecoveryFinalityReadError)
	fixtureGit(t, f.remote, retirementReturnRecoveryUpdateRefCommand, ref, cursor.OID)
	require.NoError(t, verifyRetirementHead(ctx, readOnly.persist, cursor))
}

func TestCheckoutRetirementPreservesTheLockWithoutStoppedUnsealedFeedAndOriginalAuthority(t *testing.T) {
	f := newRetainedReleaseReplayFixture(t, nil)
	ctx := t.Context()
	identity := f.armedIdentity(f.options.BootstrapOID, f.options.Ledger.OID)
	identity.PreparedLocks = f.preparedLock(t)
	f.save(t, identity)
	cold := f.cold()
	t.Cleanup(cold.git.CloseLocalRemotes)
	proofPath := filepath.Join(f.journal.dir, retirementProofFile)
	held := func(expectedHead execution.ChoreographyEventCursor) {
		t.Helper()
		f.requireRetained(t, identity)
		require.NoFileExists(t, proofPath)
		require.Equal(t, expectedHead.OID, recordGit(t, f.remote, retirementReadRefCommand, f.options.Ledger.Branch))
	}
	initial, err := f.persist.LedgerHead(ctx)
	require.NoError(t, err)
	require.ErrorContains(t, cold.RetireRun(ctx, identity.Run), retainedReleaseRecoveryNoStopError)
	held(initial)

	stopped, err := f.persist.StopClaims(ctx)
	require.NoError(t, err)
	tag := f.selected.Releases[retainedEvidencePackage].TagName()
	fixtureGit(t, f.root, retirementInventoryCreateTagCommand, tag, reconcileRecoveryHead)
	require.ErrorContains(t, cold.RetireRun(ctx, identity.Run), retirementNativeUnexpectedTag)
	held(stopped)
	require.Equal(t, recordGit(t, f.root, retirementReadRefCommand, reconcileRecoveryHead),
		recordGit(t, f.root, retirementReadRefCommand, retirementInventoryTagRefPrefix+tag))
	fixtureGit(t, f.root, retirementInventoryCreateTagCommand, retainedReleaseRecoveryDeleteTagFlag, tag)

	home := t.TempDir()
	t.Setenv(retainedReleaseRecoveryHomeEnvName, home)
	t.Setenv(retainedReleaseRecoveryConfigEnvName, filepath.Join(home, retainedReleaseRecoveryCapacityConfigDirectory))
	root, err := sharedNodeSlotRoot()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(root), firstRunJournalPrivateDirectoryMode))
	require.NoError(t, os.WriteFile(root, nil, firstRunJournalPrivateFileMode))
	require.ErrorContains(t, cold.RetireRun(ctx, identity.Run), retainedReleaseRecoveryInvalidCapacityRootError)
	held(stopped)

	require.NoError(t, os.Remove(root))
	require.ErrorContains(t, cold.RetireRun(ctx, identity.Run), retainedFirstAuthorityMismatchError)
	held(stopped)

	sealed, err := f.persist.SealRun(ctx, true)
	require.NoError(t, err)
	require.ErrorContains(t, cold.RetireRun(ctx, identity.Run), retainedReleaseRecoverySealedError)
	held(sealed)
}
