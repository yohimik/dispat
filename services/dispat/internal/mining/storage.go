// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/script"
)

const (
	defaultStorageBytes int64 = 8 << 30
	storageBlockBytes   int64 = 4096
	storageBatchEntries       = 128
	storageInterval           = 250 * time.Millisecond
)

var (
	errStorageLimit   = errors.New("miner storage budget exceeded")
	errStoragePath    = errors.New("miner storage requires ordinary files and directories without linked paths")
	errStorageCleanup = errors.New("cannot release miner storage after assignment")
)

type minerCapacity struct {
	script.MinerLimits
	storage int64
}

// The discovery mailbox owns Git metadata for the lifetime of Serve. Charge
// it once and partition the rest so concurrent tasks cannot spend each other's
// allowance. Unused fractions stay unallocated.
func slotStorage(ctx context.Context, dir string, total int64, count int) (int64, error) {
	remaining, err := remainingStorage(ctx, dir, total)
	if err != nil {
		return 0, err
	}
	if count < 1 || remaining/int64(count) < storageBlockBytes {
		return 0, errStorageLimit
	}
	return remaining / int64(count), nil
}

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

// This is sampled admission and cancellation, not a filesystem quota. A fast
// producer may temporarily exceed its allowance between scans. Keep the
// physical slot occupied until both its subprocess and watcher have stopped.
func watchStorage(parent context.Context, dir string, limit int64) (context.Context, func() error, error) {
	if _, err := remainingStorage(parent, dir, limit); err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithCancelCause(parent)
	done := make(chan error, 1)
	go func() {
		timer := time.NewTimer(storageInterval)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				done <- nil
				return
			case <-timer.C:
				if _, err := remainingStorage(ctx, dir, limit); err != nil {
					cancel(err)
					done <- err
					return
				}
				timer.Reset(storageInterval)
			}
		}
	}()
	finish := func() error {
		cancel(nil)
		if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
			return err
		}
		_, err := remainingStorage(parent, dir, limit)
		return err
	}
	return ctx, finish, nil
}
