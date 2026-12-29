// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStateLockClaimsReportUncreatablePathWithoutTakingOwnership(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing", "node.lock")
	claimer := newNodeStateClaimer()
	release, err := claimer.claimSettled(path, true)
	require.ErrorContains(t, err, "opening the worker state lock")
	require.ErrorIs(t, err, os.ErrNotExist)
	require.Nil(t, release)
	owner, err := claimNodeLock(path)
	require.ErrorContains(t, err, "opening the worker state lock")
	require.ErrorIs(t, err, os.ErrNotExist)
	require.Zero(t, owner)
	owner, err = claimNodeLockAfterTakeover(path)
	require.ErrorContains(t, err, "claiming the worker state lock")
	require.ErrorIs(t, err, os.ErrNotExist)
	require.Zero(t, owner)

	require.NoError(t, os.Mkdir(filepath.Dir(path), 0o700))
	release, err = claimer.claimSettled(path, true)
	require.NoError(t, err)
	require.Equal(t, os.Getpid(), readHeldNodeLockOwner(path))
	require.NoError(t, release())
	require.NoFileExists(t, path)
}

func TestStateLockTakeoverPreservesClaimsWhenItsScratchPathIsOccupied(t *testing.T) {
	path := filepath.Join(t.TempDir(), "node.lock")
	stale := []byte("0")
	require.NoError(t, os.WriteFile(path, stale, 0o600))
	aside := path + ".taken." + strconv.Itoa(os.Getpid())
	require.NoError(t, os.Mkdir(aside, 0o700))
	occupied := filepath.Join(aside, "other")
	require.NoError(t, os.WriteFile(occupied, []byte("keep"), 0o600))

	owner, err := takeOverNodeLock(path, 0)
	require.ErrorContains(t, err, "taking over the worker state lock")
	require.Zero(t, owner)
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, stale, got)
	keep, err := os.ReadFile(occupied)
	require.NoError(t, err)
	require.Equal(t, []byte("keep"), keep)

	require.NoError(t, os.Remove(occupied))
	require.NoError(t, os.Remove(aside))
	owner, err = takeOverNodeLock(path, 0)
	require.NoError(t, err)
	require.Zero(t, owner)
	require.Equal(t, os.Getpid(), readHeldNodeLockOwner(path))
	require.NoError(t, releaseNodeLock(path))
}

func TestStateLockRestorePreservesCurrentWinnerOnCleanupFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "node.lock")
	winner := []byte("current claim")
	require.NoError(t, os.WriteFile(path, winner, 0o600))
	aside := path + ".taken"
	require.NoError(t, os.Mkdir(aside, 0o700))
	remaining := filepath.Join(aside, "other")
	require.NoError(t, os.WriteFile(remaining, []byte("keep"), 0o600))

	owner, err := restoreNodeLock(path, aside, os.Getpid())
	require.ErrorContains(t, err, "removing the worker state lock copy")
	require.Zero(t, owner)
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, winner, got)
	require.FileExists(t, remaining)

	owner, err = restoreNodeLock(filepath.Join(path, "invalid"), aside, os.Getpid())
	require.ErrorContains(t, err, "restoring the worker state lock")
	require.Zero(t, owner)
	require.FileExists(t, remaining)
}

func TestReadOnlySeenRecordAppendPreservesColdReplay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "seen.json")
	now := parseTestTime(t, "2026-09-21T12:00:00Z")
	seen, err := LoadSeenSet(path, now)
	require.NoError(t, err)
	require.NoError(t, seen.Record("run", "build", 1, now))
	before, err := os.ReadFile(path)
	require.NoError(t, err)

	file, err := os.Open(path)
	require.NoError(t, err)
	data, err := formatSeenRecords([]seenExpiry{{triple: formatTriple("run", "build", 2), at: now}}, true)
	require.NoError(t, err)
	require.Error(t, seen.writeRecords(file, data))
	require.NoError(t, file.Close())

	after, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, before, after)
	cold, err := LoadSeenSet(path, now)
	require.NoError(t, err)
	require.True(t, cold.IsSeen("run", "build", 1))
	require.False(t, cold.IsSeen("run", "build", 2))

	require.NoError(t, seen.Record("run", "build", 2, now))
	cold, err = LoadSeenSet(path, now)
	require.NoError(t, err)
	require.True(t, cold.IsSeen("run", "build", 1))
	require.True(t, cold.IsSeen("run", "build", 2))
}
