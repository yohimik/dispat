// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func TestRemovalReusesItsUnlockedHandleAndTransfersItOnlyOnSuccess(t *testing.T) {
	root := t.TempDir()
	turn := worktreeAdmissionFileTurn{common: root, kind: worktreeAdmissionRemoval}
	path := filepath.Join(root, worktreeAdmissionLockFileName)
	holder, _, err := lockWorktreeAdmissionFile(t.Context(), path, false)
	require.NoError(t, err)
	admission := newTestWorktreeAdmission()
	var retry removalLockRetry
	defer retry.close()
	_, taken := admission.tryLockFile(&retry, turn, zerolog.Nop())
	require.False(t, taken)
	handle := retry.file
	require.NotNil(t, handle)
	_, taken = admission.tryLockFile(&retry, turn, zerolog.Nop())
	require.False(t, taken)
	require.Same(t, handle, retry.file)
	require.NoError(t, unlockWorktreeAdmissionFile(holder))
	leave, taken := admission.tryLockFile(&retry, turn, zerolog.Nop())
	require.True(t, taken)
	require.Nil(t, retry.file)
	retry.close()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, _, err = lockWorktreeAdmissionFile(ctx, path, false)
	require.ErrorIs(t, err, context.Canceled)
	leave()
	_, err = handle.Stat()
	require.Error(t, err)
	next, _, err := lockWorktreeAdmissionFile(ctx, path, false)
	require.NoError(t, err)
	require.NoError(t, unlockWorktreeAdmissionFile(next))
}
