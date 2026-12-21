//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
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

// probeLink is a link shaped like Git's core.symlinks probe; name and target as a test needs them.
const (
	probeLinkName      = "tq7Xb2Z"
	otherProbeLinkName = "tprobe"
	otherLinkTarget    = "elsewhere"
	probeFileBytes     = 3 * storageBlockBytes
	gitInitRepeats     = 40
)

// slotWithGitFolders makes a slot with the folders a host Git and a task write, and a file in each Git folder.
func slotWithGitFolders(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, folder := range append([]string{"source", filepath.Join(".git", "objects")}, gitInitFolders...) {
		require.NoError(t, os.MkdirAll(filepath.Join(dir, folder), 0o700))
	}
	for _, folder := range gitInitFolders {
		require.NoError(t, os.WriteFile(filepath.Join(dir, folder, "config"), make([]byte, probeFileBytes), 0o600))
	}
	return dir
}

// TestAScanPassesGitsProbeLinkOnlyWhereTheHostsGitMakesIt: the link `git init` makes for an instant to probe
// core.symlinks is passed over directly in .git and rerun/.git, and only with its own target; the rest of the
// slot is still counted. Any other link fails the scan at once, as before.
func TestAScanPassesGitsProbeLinkOnlyWhereTheHostsGitMakesIt(t *testing.T) {
	ctx := t.Context()
	for _, folder := range gitInitFolders {
		dir := slotWithGitFolders(t)
		without, err := remainingStorage(ctx, dir, defaultStorageBytes)
		require.NoError(t, err)
		link := filepath.Join(dir, folder, probeLinkName)
		require.NoError(t, os.Symlink(gitInitProbeTarget, link))
		with, err := remainingStorage(ctx, dir, defaultStorageBytes)
		require.NoError(t, err, "the probe link in %s is Git's own", folder)
		require.Equal(t, without, with, "everything beside the probe link in %s is still counted", folder)
		_, err = remainingStorage(ctx, dir, defaultStorageBytes-without-storageBlockBytes)
		require.ErrorIs(t, err, errStorageLimit, "the size check runs past the probe link in %s", folder)
		require.NoError(t, os.Remove(link))
		require.NoError(t, os.Symlink(otherLinkTarget, link))
		_, err = remainingStorage(ctx, dir, defaultStorageBytes)
		require.ErrorIs(t, err, errStoragePath, "a link with another target in %s", folder)
	}
	for _, link := range []string{
		filepath.Join("source", probeLinkName),
		filepath.Join(".git", "objects", probeLinkName),
		filepath.Join(".git", otherProbeLinkName),
		probeLinkName,
	} {
		dir := slotWithGitFolders(t)
		require.NoError(t, os.Symlink(gitInitProbeTarget, filepath.Join(dir, link)))
		_, err := remainingStorage(ctx, dir, defaultStorageBytes)
		require.ErrorIs(t, err, errStoragePath, "a probe-shaped link at %s is the workload's", link)
	}
}

// TestAFolderRemovedMidScanIsGoneButTheSlotIsNot: a folder that vanishes between its Lstat and its listing is
// gone like a vanished file; a slot folder that is gone fails the scan and ends a watched task at once.
func TestAFolderRemovedMidScanIsGoneButTheSlotIsNot(t *testing.T) {
	dir := slotWithGitFolders(t)
	open := openScannedDirectory
	t.Cleanup(func() { openScannedDirectory = open })
	removed := filepath.Join(".git", "objects")
	openScannedDirectory = func(root *os.Root, name string) (*os.File, error) {
		if filepath.Clean(name) == removed {
			require.NoError(t, root.RemoveAll(removed))
		}
		return open(root, name)
	}
	_, err := remainingStorage(t.Context(), dir, defaultStorageBytes)
	require.NoError(t, err, "a folder removed mid-walk")
	openScannedDirectory = open
	ctx, finish, err := watchStorageEvery(t.Context(), dir, defaultStorageBytes, time.Millisecond)
	require.NoError(t, err)
	require.NoError(t, os.RemoveAll(dir))
	select {
	case <-ctx.Done():
		require.ErrorIs(t, context.Cause(ctx), os.ErrNotExist)
	case <-time.After(5 * time.Second):
		t.Fatal("storage monitor did not end the task whose slot is gone")
	}
	require.ErrorIs(t, finish(), os.ErrNotExist)
}

// TestGitInitUnderAWatchedStorageIsNotEnded runs the host's real `git init` under a watch that scans every
// millisecond: its probe link is passed over, so no scan ends the init.
func TestGitInitUnderAWatchedStorageIsNotEnded(t *testing.T) {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	repo := models.MinerRepository{URL: "https://example.invalid/project.git"}
	for range gitInitRepeats {
		dir := t.TempDir()
		ctx, finish, err := watchStorageEvery(t.Context(), dir, defaultStorageBytes, time.Millisecond)
		require.NoError(t, err)
		_, err = newMailbox(ctx, dir, repo, key)
		require.NoError(t, errors.Join(err, context.Cause(ctx), finish()))
	}
}

func TestALastingLinkedPathStillEndsWatchedStorage(t *testing.T) {
	dir := t.TempDir()
	ctx, finish, err := watchStorageEvery(t.Context(), dir, defaultStorageBytes, time.Millisecond)
	require.NoError(t, err)
	require.NoError(t, os.Symlink(t.TempDir(), filepath.Join(dir, "source")))
	select {
	case <-ctx.Done():
		require.ErrorIs(t, context.Cause(ctx), errStoragePath)
	case <-time.After(5 * time.Second):
		t.Fatal("storage monitor failed to end the task")
	}
	require.ErrorIs(t, finish(), errStoragePath)
}
