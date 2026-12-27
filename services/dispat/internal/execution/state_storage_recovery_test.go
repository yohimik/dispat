// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	stateStorageRecordFile = "seen.json"
	stateStorageRun        = "run-1"
	stateStorageTask       = "core:build"
	stateStorageFileMode   = 0o600
)

func TestSeenSetRepairsDamageDespiteUnchangedFileMetadata(t *testing.T) {
	const firstAttempt, nextAttempt = 1, 2
	path := filepath.Join(t.TempDir(), stateStorageRecordFile)
	now := parseTestTime(t, "2026-09-21T12:00:00Z")
	set, err := LoadSeenSet(path, now)
	require.NoError(t, err)
	require.NoError(t, set.Record(stateStorageRun, stateStorageTask, firstAttempt, now))
	before, err := os.Stat(path)
	require.NoError(t, err)
	broken := emptySeenRecordOfSize(int(before.Size()))
	broken[len(broken)-1] = ','
	require.NoError(t, os.WriteFile(path, broken, stateStorageFileMode))
	require.NoError(t, os.Chtimes(path, before.ModTime(), before.ModTime()))
	damaged, err := os.Stat(path)
	require.NoError(t, err)
	require.True(t, os.SameFile(before, damaged))
	require.Equal(t, before.Size(), damaged.Size())
	require.True(t, before.ModTime().Equal(damaged.ModTime()))

	require.NoError(t, set.Record(stateStorageRun, stateStorageTask, nextAttempt, now))

	content, err := os.ReadFile(path)
	require.NoError(t, err)
	var records map[string]time.Time
	require.NoError(t, json.Unmarshal(content, &records))
	require.Len(t, records, nextAttempt)
	require.Contains(t, records, formatTriple(stateStorageRun, stateStorageTask, firstAttempt))
	require.Contains(t, records, formatTriple(stateStorageRun, stateStorageTask, nextAttempt))
}

func TestSeenSetPrunesOutOfOrderRecordingsWhenClockChangesKind(t *testing.T) {
	const (
		firstRetainedAttempt = 4
		latestAttempt        = 6
		newAttempt           = 7
	)
	path := filepath.Join(t.TempDir(), stateStorageRecordFile)
	start := time.Now()
	set, err := LoadSeenSet(path, start)
	require.NoError(t, err)
	for _, attempt := range []int{latestAttempt, 1, 5, 2, firstRetainedAttempt, 3} {
		accepted := start.Add(time.Duration(attempt) * time.Second)
		require.NoError(t, set.Record(stateStorageRun, stateStorageTask, attempt, accepted))
	}
	cutoff := start.Add(firstRetainedAttempt * time.Second).Round(0)
	now := cutoff.Add(seenRetentionWindow)

	require.NoError(t, set.Record(stateStorageRun, stateStorageTask, newAttempt, now))

	content, err := os.ReadFile(path)
	require.NoError(t, err)
	require.True(t, json.Valid(content))
	cold, err := LoadSeenSet(path, now)
	require.NoError(t, err)
	for attempt := 1; attempt <= newAttempt; attempt++ {
		want := attempt >= firstRetainedAttempt
		require.Equal(t, want, set.IsSeen(stateStorageRun, stateStorageTask, attempt), "in memory, attempt %d", attempt)
		require.Equal(t, want, cold.IsSeen(stateStorageRun, stateStorageTask, attempt), "after restart, attempt %d", attempt)
	}
}
