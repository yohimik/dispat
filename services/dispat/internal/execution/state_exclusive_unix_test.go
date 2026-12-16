//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
)

const (
	contendingNodeStateOpenCount = 4
	nodeStateTestEndpoint        = "file:///srv/mailbox.git"
)

// countNodeStateSettles replaces the settle wait with one that still waits and
// counts, for the length of the test.
func countNodeStateSettles(tb testing.TB) *atomic.Int64 {
	tb.Helper()
	settles := &atomic.Int64{}
	previous := nodeStateSettle
	nodeStateSettle = func(grace time.Duration) {
		settles.Add(1)
		previous(grace)
	}
	tb.Cleanup(func() { nodeStateSettle = previous })
	return settles
}

// TestNodeStateOpenedTogetherHasOneOwnerWithoutTheSettle: processes started
// together on one folder are ordered by the operating-system lock, so exactly
// one serves, the others meet the E225 refusal, and nobody waits the grace.
func TestNodeStateOpenedTogetherHasOneOwnerWithoutTheSettle(t *testing.T) {
	settles := countNodeStateSettles(t)
	root := t.TempDir()
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		releases []func() error
		refusals []error
	)
	started := time.Now()
	for range contendingNodeStateOpenCount {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, release, err := OpenNodeState(root, "build-a", nodeStateTestEndpoint)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				refusals = append(refusals, err)
				return
			}
			releases = append(releases, release)
		}()
	}
	wg.Wait()
	elapsed := time.Since(started)

	require.Len(t, releases, 1, "exactly one open owns the folder")
	require.Len(t, refusals, contendingNodeStateOpenCount-1)
	for _, err := range refusals {
		assert.Equal(t, config.DiagnosticExecution, config.DiagnosticCode(err))
		assert.Equal(t, CategoryConfiguration, DiagnosticCategory(err))
		assert.Contains(t, err.Error(), "is served by")
	}
	assert.Less(t, elapsed, stateLockWriteGrace, "nobody waited for the claim to settle")
	assert.Zero(t, settles.Load())
	require.NoError(t, releases[0]())
}

// TestNodeStateHeldByALiveProcessIsRefused: a folder whose operating-system
// lock another process holds is refused at once with the diagnostic that
// names the process its pid file names, and that process's claim stays.
func TestNodeStateHeldByALiveProcessIsRefused(t *testing.T) {
	root := t.TempDir()
	lock := filepath.Join(root, "build-a", stateLockFile)
	require.NoError(t, os.MkdirAll(filepath.Dir(lock), 0o755))
	// A second open file description of the lock stands in for another
	// process: the kernel orders the two exactly as it orders two processes.
	holder, err := holdNodeStateExclusive(lock)
	require.NoError(t, err)
	defer func() { require.NoError(t, releaseNodeStateExclusive(holder)) }()
	owner := strconv.Itoa(os.Getppid())
	require.NoError(t, os.WriteFile(lock, []byte(owner), 0o644))

	started := time.Now()
	_, _, err = OpenNodeState(root, "build-a", nodeStateTestEndpoint)

	require.Error(t, err)
	assert.Less(t, time.Since(started), stateLockWriteGrace)
	assert.Equal(t, config.DiagnosticExecution, config.DiagnosticCode(err))
	assert.Equal(t, CategoryConfiguration, DiagnosticCategory(err))
	assert.Contains(t, err.Error(), "served by process "+owner)
	held, err := os.ReadFile(lock)
	require.NoError(t, err)
	assert.Equal(t, owner, string(held), "the holder's claim is left in place")
}

// TestNodeStateStalePidFileWithoutHolderIsTakenOver: a pid file left by a
// process that is gone, with nobody holding the operating-system lock, is
// taken over. The takeover still settles once, because an older dispat that
// takes no operating-system lock may be taking the same leftover over.
func TestNodeStateStalePidFileWithoutHolderIsTakenOver(t *testing.T) {
	settles := countNodeStateSettles(t)
	root := t.TempDir()
	lock := filepath.Join(root, "build-a", stateLockFile)
	require.NoError(t, os.MkdirAll(filepath.Dir(lock), 0o755))
	require.NoError(t, os.WriteFile(lock, []byte(unusedProcessID), 0o644))

	state, release, err := OpenNodeState(root, "build-a", nodeStateTestEndpoint)

	require.NoError(t, err)
	require.NoError(t, state.VerifyOwner())
	held, err := os.ReadFile(lock)
	require.NoError(t, err)
	assert.Equal(t, strconv.Itoa(os.Getpid()), string(held))
	assert.Equal(t, int64(1), settles.Load(), "a takeover settles")
	require.NoError(t, release())
	assert.NoFileExists(t, lock)

	_, release, err = OpenNodeState(root, "build-a", nodeStateTestEndpoint)
	require.NoError(t, err, "a folder given back is opened again")
	assert.Equal(t, int64(1), settles.Load(), "a fresh claim does not settle")
	require.NoError(t, release())
}

// BenchmarkOpenNodeState measures opening and giving back a node's state
// folder, the first thing a starting choreographer does, with the number of
// settle waits each open takes.
func BenchmarkOpenNodeState(b *testing.B) {
	settles := countNodeStateSettles(b)
	root := b.TempDir()
	b.ResetTimer()
	for range b.N {
		_, release, err := OpenNodeState(root, "build-a", nodeStateTestEndpoint)
		if err != nil {
			b.Fatal(err)
		}
		if err := release(); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(settles.Load())/float64(b.N), "settle-sleeps/op")
}
