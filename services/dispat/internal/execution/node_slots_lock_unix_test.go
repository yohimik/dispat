//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Another process holding the node-slot journal lock must not make opening
// the authority uninterruptible: the caller's context ends the wait.
func TestOpenNodeSlotAuthorityStopsWaitingWhenItsContextEnds(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.Chmod(root, 0o700))
	const node = "build-a"
	_, err := OpenNodeSlotAuthority(t.Context(), root, node, 1)
	require.NoError(t, err)
	sum := sha256.Sum256([]byte(node))
	holder, err := os.OpenFile(filepath.Join(root, hex.EncodeToString(sum[:]), nodeSlotLockFileName),
		os.O_RDWR, nodeSlotPrivateFileMode)
	require.NoError(t, err)
	defer holder.Close()
	require.NoError(t, syscall.Flock(int(holder.Fd()), syscall.LOCK_EX))
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err = OpenNodeSlotAuthority(ctx, root, node, 1)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Less(t, time.Since(started), 5*time.Second)
	require.NoError(t, syscall.Flock(int(holder.Fd()), syscall.LOCK_UN))
	_, err = OpenNodeSlotAuthority(t.Context(), root, node, 1)
	require.NoError(t, err, "the authority opens once the holder lets go")
}
