//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
)

func TestMinerStorageMustCoverEveryActiveSlot(t *testing.T) {
	cfg := &models.MinerConfig{Concurrency: 2, Resources: &models.MinerResources{Storage: "1B"}}
	require.ErrorContains(t, ValidateLimits(cfg), "storage")
}

func TestStorageAggregateAndGitMetadata(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	cfg := &models.MinerConfig{Concurrency: 3, Resources: &models.MinerResources{Storage: "1MiB", CPU: "200%"}}
	limits, count, err := capacity(cfg)
	require.NoError(t, err)
	require.Equal(t, 2, count)
	require.Equal(t, int64(1<<20), limits.storage)
	reserve, err := slotStorage(ctx, dir, limits.storage, count)
	require.NoError(t, err)
	require.NoError(t, os.Mkdir(filepath.Join(dir, ".git"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".git", "pack"), make([]byte, 8193), 0600))
	smaller, err := slotStorage(ctx, dir, limits.storage, count)
	require.NoError(t, err)
	require.LessOrEqual(t, smaller, reserve-8192)
	_, err = slotStorage(ctx, dir, storageBlockBytes, 2)
	require.ErrorIs(t, err, errStorageLimit)
	_, err = slotStorage(ctx, dir, limits.storage, 1000)
	require.ErrorIs(t, err, errStorageLimit)
	_, err = remainingStorage(ctx, filepath.Join(dir, "missing"), limits.storage)
	require.Error(t, err)
	cfg.Resources.Storage = "123"
	require.Error(t, ValidateLimits(cfg))
}

func TestStorageRejectsLinksAndBoundsMetadata(t *testing.T) {
	dir := t.TempDir()
	ctx := t.Context()
	for i := range storageBatchEntries + 2 {
		require.NoError(t, os.WriteFile(filepath.Join(dir, fmt.Sprint(i)), nil, 0600))
	}
	_, err := remainingStorage(ctx, dir, storageBatchEntries*storageBlockBytes)
	require.ErrorIs(t, err, errStorageLimit)
	_, err = remainingStorage(ctx, dir, defaultStorageBytes)
	require.NoError(t, err)
	link := filepath.Join(dir, "source")
	require.NoError(t, os.Symlink(t.TempDir(), link))
	for _, path := range []string{dir, link} {
		_, err = remainingStorage(ctx, path, defaultStorageBytes)
		require.ErrorIs(t, err, errStoragePath)
	}
	root, err := os.OpenRoot(dir)
	require.NoError(t, err)
	remaining, err := scanStorage(ctx, root, "removed.lock", defaultStorageBytes, 1)
	require.NoError(t, err)
	require.Equal(t, defaultStorageBytes, remaining)
	_, err = scanStorage(ctx, root, ".", defaultStorageBytes, maxPathDepth+1)
	require.ErrorIs(t, err, errStoragePath)
	require.NoError(t, root.Close())
	_, err = scanStorage(ctx, root, ".", defaultStorageBytes, 0)
	require.Error(t, err)
}

func TestStorageCancelsActiveGitFetchAndCheckoutGrowth(t *testing.T) {
	for _, name := range []string{".git", "source"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			ctx, finish, err := watchStorage(t.Context(), dir, 1<<20)
			require.NoError(t, err)
			require.NoError(t, os.Mkdir(filepath.Join(dir, name), 0700))
			file := filepath.Join(dir, name, "oversized")
			require.NoError(t, os.WriteFile(file, nil, 0600))
			require.NoError(t, os.Truncate(file, 2<<20))
			select {
			case <-ctx.Done():
				require.ErrorIs(t, context.Cause(ctx), errStorageLimit)
			case <-time.After(5 * time.Second):
				t.Fatal("storage monitor failed to interrupt the task")
			}
			require.ErrorIs(t, finish(), errStorageLimit)
		})
	}
}

func TestStoragePreflightPostflightAndStop(t *testing.T) {
	dir := t.TempDir()
	ctx := t.Context()
	_, _, err := watchStorage(ctx, dir, 1)
	require.ErrorIs(t, err, errStorageLimit)
	task, finish, err := watchStorage(ctx, dir, 1<<20)
	require.NoError(t, err)
	require.NoError(t, finish())
	require.ErrorIs(t, task.Err(), context.Canceled)
	_, finish, err = watchStorage(ctx, dir, 1<<20)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "large"), make([]byte, 1<<20), 0600))
	require.ErrorIs(t, finish(), errStorageLimit)
	parent, cancel := context.WithCancel(ctx)
	cancel()
	_, _, err = watchStorage(parent, dir, defaultStorageBytes)
	require.ErrorIs(t, err, context.Canceled)
}
