//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
)

func remainingStorage(ctx context.Context, dir string, limit int64) (int64, error) {
	entry, err := os.Lstat(dir)
	if err != nil {
		return 0, err
	}
	if !entry.IsDir() {
		return 0, errStoragePath
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	return scanStorage(ctx, root, ".", limit, 0)
}

// Stream directory entries in bounded batches. Charge at least one block per
// entry to bound empty files, and charge sparse files by their logical length.
func scanStorage(ctx context.Context, root *os.Root, path string, remaining int64, depth int) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if depth > maxPathDepth {
		return 0, errStoragePath
	}
	info, err := root.Lstat(path)
	// Git lock files may vanish between listing and inspecting their names.
	if errors.Is(err, os.ErrNotExist) && depth > 0 {
		return remaining, nil
	}
	if err != nil {
		return 0, err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return 0, errStoragePath
	}
	blocks := max(int64(1), 1+(info.Size()-1)/storageBlockBytes)
	if remaining/storageBlockBytes < blocks {
		return 0, errStorageLimit
	}
	remaining -= blocks * storageBlockBytes
	if !info.IsDir() {
		return remaining, nil
	}
	// Require directory traversal even if the entry changes after Lstat.
	// Opening a replacement FIFO as an ordinary file could block shutdown.
	dir, err := root.Open(path + string(filepath.Separator) + ".")
	if err != nil {
		return 0, err
	}
	defer dir.Close()
	for {
		entries, err := dir.ReadDir(storageBatchEntries)
		if errors.Is(err, io.EOF) {
			return remaining, nil
		}
		if err != nil {
			return 0, err
		}
		for _, entry := range entries {
			remaining, err = scanStorage(ctx, root, filepath.Join(path, entry.Name()), remaining, depth+1)
			if err != nil {
				return 0, err
			}
		}
	}
}
