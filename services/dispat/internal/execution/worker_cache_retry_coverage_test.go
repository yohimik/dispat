// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

const (
	cacheRetryOfflineFolder    = "temporarily-offline-cache"
	cacheRetryCompactionFailed = "the idle node's cache was not compacted"
	cacheRetryCompacted        = "the idle node's cache was compacted"
	cacheRetryClockStart       = "2026-09-21T12:00:00Z"
)

func TestIdleCacheCompactionRetriesOnNewIdleStretchAndKeepsShutdownQuiet(t *testing.T) {
	fixture := newCacheFixture(t)
	worker := fixture.worker
	mailbox := worker.Mailbox.(*GitMailbox)
	logs := &lockedBuffer{}
	worker.Log = zerolog.New(logs).Level(zerolog.DebugLevel)
	worker.isStorePrepared = true
	worker.lastActive = parseTestTime(t, cacheRetryClockStart)
	idle := worker.lastActive.Add(cacheMaintenanceIdle)

	offline := filepath.Join(t.TempDir(), cacheRetryOfflineFolder)
	require.NoError(t, os.Rename(fixture.node.store, offline))
	worker.maintainIdleCache(t.Context(), idle)
	warnings := logs.lines(t, cacheRetryCompactionFailed)
	require.Len(t, warnings, 1)
	require.Equal(t, "warn", warnings[0]["level"])
	require.Contains(t, warnings[0]["error"], fixture.node.store)
	require.Equal(t, idle, worker.lastMaintained)
	require.NoError(t, os.Rename(offline, fixture.node.store))

	worker.maintainIdleCache(t.Context(), idle.Add(time.Second))
	require.Empty(t, logs.lines(t, cacheRetryCompacted), "another poll in the same idle stretch does not compact again")

	worker.lastActive = idle.Add(time.Second)
	idle = worker.lastActive.Add(cacheMaintenanceIdle)
	closing, stop := context.WithCancel(t.Context())
	stop()
	require.NoError(t, mailbox.holdRefs(t.Context()))
	worker.maintainIdleCache(closing, idle)
	mailbox.releaseRefs()
	sweeps := logs.lines(t, workerIdleCacheNotSweptMessage)
	require.Len(t, sweeps, 1)
	require.Equal(t, "debug", sweeps[0]["level"])
	require.Contains(t, sweeps[0]["error"], context.Canceled.Error())
	compactions := logs.lines(t, cacheRetryCompactionFailed)
	require.Len(t, compactions, 2)
	require.Equal(t, "debug", compactions[1]["level"])

	worker.lastActive = idle.Add(time.Second)
	worker.maintainIdleCache(t.Context(), worker.lastActive.Add(cacheMaintenanceIdle))
	require.Len(t, logs.lines(t, cacheRetryCompacted), 1)
}
