//go:build !tinygo && !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVanishedGitInitProbeIsToleratedOnlyAtTheHostPath(t *testing.T) {
	const (
		probe = ".git/tABC123"
		task  = "source/.git/tABC123"
		mode  = 0o700
	)
	root, err := os.OpenRoot(t.TempDir())
	require.NoError(t, err)
	defer root.Close()
	for _, path := range []string{probe, task} {
		require.NoError(t, root.MkdirAll(filepath.Dir(path), mode))
		require.NoError(t, root.Symlink(gitInitProbeTarget, path))
		info, err := root.Lstat(path)
		require.NoError(t, err)
		require.NoError(t, root.Remove(path))
		require.Equal(t, path == probe, isGitInitProbe(root, path, info))
	}
}

func TestManifestCacheDoesNotEvictRunningLookupsAtCapacity(t *testing.T) {
	const extra = "one-more"
	var cache manifestCache
	active := make(map[string]*manifestLookup)
	for i := range manifestCacheSize {
		key := strconv.Itoa(i)
		lookup, owner := cache.acquire(key)
		require.True(t, owner)
		active[key] = lookup
	}
	latest, owner := cache.acquire(extra)
	require.True(t, owner)
	require.NotNil(t, latest)
	for key, first := range active {
		again, owner := cache.acquire(key)
		require.False(t, owner)
		require.Same(t, first, again)
	}
}
