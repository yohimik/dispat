// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"errors"
	"io/fs"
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

// This is sampled admission and cancellation, not a filesystem quota. A fast
// producer may temporarily exceed its allowance between scans. Keep the
// physical slot occupied until both its subprocess and watcher have stopped.
func watchStorage(parent context.Context, dir string, limit int64) (context.Context, func() error, error) {
	return watchStorageEvery(parent, dir, limit, storageInterval)
}

// watchStorageEvery scans dir every interval; watchStorage scans every storageInterval.
func watchStorageEvery(parent context.Context, dir string, limit int64, interval time.Duration) (context.Context, func() error, error) {
	if _, err := remainingStorage(parent, dir, limit); err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithCancelCause(parent)
	done := make(chan error, 1)
	go func() {
		timer := time.NewTimer(interval)
		defer timer.Stop()
		isSuspect := false
		for {
			select {
			case <-ctx.Done():
				done <- nil
				return
			case <-timer.C:
				_, err := remainingStorage(ctx, dir, limit)
				switch {
				case err == nil:
					isSuspect = false
					timer.Reset(interval)
				case !isSuspect && isFleetingStorageFailure(err):
					// Git init probes core.symlinks with a link it removes at once, and Git removes its
					// temporary files: only a path that is still there at the next scan ends the task.
					isSuspect = true
					timer.Reset(storageInterval)
				default:
					cancel(err)
					done <- err
					return
				}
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

// isFleetingStorageFailure tells a scan failure that a running Git leaves for an instant: a linked or vanished path.
func isFleetingStorageFailure(err error) bool {
	return errors.Is(err, errStoragePath) || errors.Is(err, fs.ErrNotExist)
}
