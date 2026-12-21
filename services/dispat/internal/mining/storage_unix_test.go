//go:build !tinygo && unix

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestAFifoInAGitFolderFailsTheFirstScan: only Git's probe link is passed over; a FIFO, even where the host's
// Git works, fails the scan at once.
func TestAFifoInAGitFolderFailsTheFirstScan(t *testing.T) {
	dir := slotWithGitFolders(t)
	require.NoError(t, syscall.Mkfifo(filepath.Join(dir, ".git", probeLinkName), 0o600))
	_, err := remainingStorage(t.Context(), dir, defaultStorageBytes)
	require.ErrorIs(t, err, errStoragePath)
	require.NoError(t, os.Remove(filepath.Join(dir, ".git", probeLinkName)))
	_, err = remainingStorage(t.Context(), dir, defaultStorageBytes)
	require.NoError(t, err)
}
