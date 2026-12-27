// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	seenTimeEncodingFileName         = "seen.json"
	seenTimeEncodingRun              = "run"
	seenTimeEncodingSavedTask        = "saved-task"
	seenTimeEncodingUnwritableTask   = "unwritable-task"
	seenTimeEncodingEpochSeconds     = 0
	seenTimeEncodingEpochNanoseconds = 0
	seenTimeEncodingSameMonthOffset  = 0
	seenTimeEncodingSameDayOffset    = 0
	seenTimeEncodingFirstAttempt     = 1
	seenTimeEncodingInvalidYear      = 10000
	seenTimeEncodingError            = "Time.MarshalJSON: year outside of range [0,9999]"
)

func TestSeenSetUnencodableTimePreservesDurableRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), seenTimeEncodingFileName)
	valid := time.Unix(seenTimeEncodingEpochSeconds, seenTimeEncodingEpochNanoseconds).UTC()
	seen, err := LoadSeenSet(path, valid)
	require.NoError(t, err)
	require.NoError(t, seen.Record(seenTimeEncodingRun, seenTimeEncodingSavedTask, seenTimeEncodingFirstAttempt, valid))
	saved, err := os.ReadFile(path)
	require.NoError(t, err)

	outOfRange := valid.AddDate(seenTimeEncodingInvalidYear-valid.Year(),
		seenTimeEncodingSameMonthOffset, seenTimeEncodingSameDayOffset)
	require.ErrorContains(t, seen.Record(seenTimeEncodingRun, seenTimeEncodingUnwritableTask, seenTimeEncodingFirstAttempt, outOfRange),
		seenTimeEncodingError)
	retained, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, saved, retained)
	reloaded, err := LoadSeenSet(path, valid)
	require.NoError(t, err)
	require.True(t, reloaded.IsSeen(seenTimeEncodingRun, seenTimeEncodingSavedTask, seenTimeEncodingFirstAttempt))
	require.False(t, reloaded.IsSeen(seenTimeEncodingRun, seenTimeEncodingUnwritableTask, seenTimeEncodingFirstAttempt))
}
