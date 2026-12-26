// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package selfupdate

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParkedBackupNeverOverwritesAnUnexpectedDestination(t *testing.T) {
	const (
		name    = "prior"
		data    = "backup"
		newer   = "new"
		failure = "install failed"
		mode    = 0o600
	)
	path := filepath.Join(t.TempDir(), name)
	cause := errors.New(failure)
	require.NoError(t, os.WriteFile(path, []byte(data), mode))
	backup, err := parkPreviousBackup(path)
	require.NoError(t, err)
	require.Contains(t, backup.retained(), backup.parked)
	require.Empty(t, previousBackup{}.retained())
	require.NoError(t, os.WriteFile(path, []byte(newer), mode))
	err = backup.restore(cause)
	require.ErrorIs(t, err, cause)
	require.ErrorContains(t, err, backup.parked)
	for file, expected := range map[string]string{path: newer, backup.parked: data} {
		got, err := os.ReadFile(file)
		require.NoError(t, err)
		require.Equal(t, expected, string(got))
	}
	require.NoError(t, os.Remove(path))
	require.NoError(t, os.WriteFile(filepath.Join(backup.dir, newer), nil, mode))
	err = backup.restore(cause)
	require.ErrorIs(t, err, cause)
	require.ErrorContains(t, err, backup.dir)
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, data, string(got))
	require.ErrorIs(t, backup.discard(), ErrPreviousBackupCleanup)
}

func TestParkedBackupReportsMissingSourceAndNonemptyStaging(t *testing.T) {
	const (
		name  = "backup"
		extra = "other"
		mode  = 0o600
	)
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, nil, mode))
	b, err := parkPreviousBackup(path)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(b.dir, extra), nil, mode))
	require.ErrorIs(t, b.discard(), ErrPreviousBackupCleanup)
	require.NoFileExists(t, b.parked)
	cause := errors.New(name)
	err = b.restore(cause)
	require.ErrorIs(t, err, cause)
	require.ErrorContains(t, err, b.parked)
	require.NoFileExists(t, path)
}
