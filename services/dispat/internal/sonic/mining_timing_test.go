// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !tinygo && !windows

package sonic

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

func TestMiningTimingUsesTheVerifiedSonicProfile(t *testing.T) {
	fixture := newProfileCoverageFixture(t)
	settings := &fixture.entry.Network.Timing
	settings.PollInterval = 11 * time.Millisecond
	settings.DutyInterval = 22 * time.Millisecond
	settings.BondedPollInterval = 33 * time.Millisecond
	settings.ReceiptPollInterval = 44 * time.Millisecond
	settings.ScanConfirmations = 2
	settings.DutyLookbackBlocks = 8192
	settings.DiscoveryLookbackBlocks = 3

	factory := fixture.factory(t)
	local, err := factory.MiningTimingFor(fixture.connect)
	require.NoError(t, err)
	require.Empty(t, fixture.seen, "offer preparation reads no chain evidence")
	require.Equal(t, settings.PollInterval, local.PollInterval)
	require.Equal(t, settings.DutyInterval, local.DutyInterval)
	require.Equal(t, settings.BondedPollInterval, local.BondedPollInterval)
	require.Equal(t, settings.ReceiptPollInterval, local.ReceiptPollInterval)
	require.Equal(t, settings.DutyLookbackBlocks, local.DutyLookbackBlocks)
	require.Equal(t, uint64(256), local.SeedLookupBlocks)
	require.Equal(t, 24*time.Hour, local.AppealWindow)
	require.Equal(t, legacyMiningTiming.Job, local.Job)

	connected, err := factory.Connect(t.Context(), fixture.connect, zerolog.Nop())
	require.NoError(t, err)
	t.Cleanup(connected.Close)
	client := connected.(*runtimeClient)
	require.Equal(t, local, client.MiningTiming())
	require.Equal(t, uint64(8), client.confirmedBlock(10))
	require.Zero(t, client.confirmedBlock(1))
	require.Equal(t, "vault.depth-2.pool", client.scanCursorName("vault", ".pool"))
	require.Equal(t, "jury.depth-2.turnout", client.scanCursorName("jury", ".turnout"))
	require.Equal(t, "vault.pool", (&Client{}).scanCursorName("vault", ".pool"))
	require.NotEqual(t, client.scanCursorName("vault", ".pool"), (&Client{}).scanCursorName("vault", ".pool"))

	cursor := filepath.Join(t.TempDir(), "empty-cursor")
	_, start, err := client.loadCursor(t.Context(), cursor, 10)
	require.NoError(t, err)
	require.Equal(t, uint64(8), start)
	_, start, err = (&Client{}).loadCursor(t.Context(), cursor, 10)
	require.NoError(t, err)
	require.Zero(t, start)

	discovery, err := client.Discovery()
	require.NoError(t, err)
	profiled := discovery.(*marketplaceDiscovery)
	require.Equal(t, uint64(3), profiled.lookback)
	// Exercise the real page planner against deterministic block evidence.
	chain := newDiscoveryFixture(t, 10)
	profiled.rpc = chain
	page, err := profiled.openPage(t.Context(), marketplace.PageRequest{Deployment: connected.Deployment(), Limit: 1}, discoveryJobCursor)
	require.NoError(t, err)
	require.Equal(t, uint64(8), page.firstBlock)
	require.Empty(t, fixture.node.Sent())
}

func TestMiningTimingSupportsOlderExplicitAddressBooks(t *testing.T) {
	fixture := newProfileCoverageFixture(t)
	fixture.entry.Network.Timing.ReceiptPollInterval = 0
	fixture.entry.Network.Timing.DutyLookbackBlocks = 0
	fixture.entry.Network.Timing.DiscoveryLookbackBlocks = 0
	factory := fixture.factory(t)
	selected, err := factory.MiningTimingFor(fixture.connect)
	require.NoError(t, err)
	require.Equal(t, legacyMiningTiming, selected)
	runtime, err := factory.Connect(t.Context(), fixture.connect, zerolog.Nop())
	require.NoError(t, err)
	t.Cleanup(runtime.Close)
	require.Equal(t, selected, runtime.(*runtimeClient).MiningTiming())
}

func TestMiningTimingRefusesAProfileWithDifferentLegacyContractRules(t *testing.T) {
	for _, test := range []struct {
		name, diagnostic string
		change           func(*profileCoverageFixture)
	}{
		{"seed horizon", "legacy jury's timing", func(f *profileCoverageFixture) { f.entry.Network.Seed.LookupBlocks++ }},
		{"appeal", "legacy jury's timing", func(f *profileCoverageFixture) { f.entry.Network.Seed.AppealWindow += time.Second }},
		{"short proof history", "shortens the legacy jury evidence lookback", func(f *profileCoverageFixture) {
			f.entry.Network.Timing.DutyLookbackBlocks = 4095
		}},
		{"wrong deployment", "absent from the explicit address book", func(f *profileCoverageFixture) { f.connect.ChainID++ }},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newProfileCoverageFixture(t)
			test.change(fixture)
			factory := fixture.factory(t)
			_, err := factory.MiningTimingFor(fixture.connect)
			require.ErrorContains(t, err, test.diagnostic)
			runtime, err := factory.Connect(t.Context(), fixture.connect, zerolog.Nop())
			require.ErrorContains(t, err, test.diagnostic)
			require.Nil(t, runtime)
			require.Empty(t, fixture.seen)
			require.Empty(t, fixture.node.Sent())
		})
	}
}

func TestMiningTimingDrivesReceiptRetries(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 750*time.Millisecond)
	defer cancel()
	var reads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			ID     json.RawMessage
			Method string
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Method != "eth_getTransactionReceipt" {
			http.Error(w, "unexpected pending receipt query", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": nil})
		if reads.Add(1) == 2 {
			cancel()
		}
	}))
	t.Cleanup(server.Close)
	rpc, err := ethclient.DialContext(ctx, server.URL)
	require.NoError(t, err)
	t.Cleanup(rpc.Close)
	timing := legacyMiningTiming
	timing.ReceiptPollInterval = 10 * time.Millisecond
	client := &Client{rpc: rpc, timing: timing}
	tx := types.NewTx(&types.LegacyTx{Nonce: 7})
	outcome := client.awaitPending(ctx, &pendingRecord{current: journaledTransaction{tx: tx}}, payment{}, nil)
	require.True(t, outcome.isFinal)
	require.ErrorContains(t, outcome.err, "unresolved")
	require.GreaterOrEqual(t, reads.Load(), int32(2), "the profile permits another receipt read well before the legacy interval")
}
