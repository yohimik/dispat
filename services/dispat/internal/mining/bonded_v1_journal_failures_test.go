//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"
)

func TestBondedV1JournalPreservesOriginalWindowAcrossTwoRestarts(t *testing.T) {
	t.Run("store-after-two-paid-restarts", testV1TwoDeliveryRestarts)
	t.Run("invalid-window-and-cancelled-store-keep-key", testV1InvalidDeliveryWindow)
	t.Run("private-directory-creation-follows-effective-permission", testV1PrivateDirectoryPermission)
}

func testV1TwoDeliveryRestarts(t *testing.T) {
	fixture := newV1ExchangeFixture(t, true)
	fixture.approve(t)
	spec := fixture.spec
	run := func(context.Context, Work) (outcome, error) { return v1TestOutput(), nil }
	require.NoError(t, fixture.miner.activateAndRun(t.Context(), spec, fixture.inputs, run))
	fixture.pay(t)

	initial := newV1TestClock()
	first := fixture.coordinator
	first.journal.scheduler = initial
	cancelled, stop := context.WithCancel(t.Context())
	stop()
	_, err := first.receive(cancelled, spec)
	require.ErrorIs(t, err, context.Canceled)
	window := graced(deliveryTimeout)
	deadline := initial.Now().Add(window)
	keyPath := v1CoveragePath(t, first.journal, spec.Offer.Key, ".key")
	resultPath := v1TestStoredResultPath(first.journal.root, spec.Offer.Key)
	require.FileExists(t, keyPath)
	require.NoFileExists(t, resultPath)

	// Fresh exchange values and clocks recover only from the same private journal and signed refs. No key or
	// deadline is passed to the restarted processes. The first restart reaches a missing result and is stopped.
	firstRestart := fixture.coordinator
	firstRestart.journal.scheduler = clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: initial.Now().Add(window / 4)}})
	wait, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	firstRestart.wire = v1FaultWire{v1Wire: firstRestart.wire, stage: v1GitResult, readFault: func(_, _ []byte, err error) ([]byte, []byte, error) {
		require.ErrorIs(t, err, errV1GitMissing)
		cancel()
		return nil, nil, err
	}}
	_, err = firstRestart.receive(wait, spec)
	require.ErrorIs(t, err, context.Canceled)
	persisted, err := firstRestart.journal.resultWindow(t.Context(), spec.Offer, false)
	require.NoError(t, err)
	require.Equal(t, deadline, persisted)
	require.FileExists(t, keyPath)

	secondRestart := fixture.coordinator
	secondRestart.journal.scheduler = clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: initial.Now().Add(3 * window / 4)}})
	persisted, err = secondRestart.journal.resultWindow(t.Context(), spec.Offer, true)
	require.NoError(t, err)
	require.Equal(t, deadline, persisted)
	require.NoError(t, fixture.miner.deliver(t.Context(), spec))
	result, err := secondRestart.receive(t.Context(), spec)
	require.NoError(t, err)
	var stored outcome
	found, err := v1Read(resultPath, &stored)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, result, stored)
	require.Equal(t, v1TestOutput().Artifacts, stored.Artifacts)
	require.NoFileExists(t, keyPath)
}

func testV1InvalidDeliveryWindow(t *testing.T) {
	journal, job, work, base := v1JournalFixture(t)
	now := newV1TestClock()
	journal.scheduler = now
	ctx := t.Context()
	offer, err := journal.prepareOffer(ctx, job, work)
	require.NoError(t, err)
	deadline, err := journal.resultWindow(ctx, offer, true)
	require.NoError(t, err)
	foreign := offer.Key
	foreign.Job.Marketplace[0] ^= 1
	for _, broken := range []v1DeliveryWindow{{Offer: foreign, Deadline: deadline}, {Offer: offer.Key, Deadline: time.Time{}}} {
		require.NoError(t, v1Write(base+".delivery", broken))
		_, err = journal.resultWindow(ctx, offer, true)
		require.ErrorIs(t, err, errV1Journal)
		require.ErrorIs(t, journal.retireOffer(ctx, offer.Key), errV1Journal)
		require.FileExists(t, base+".key")
	}
	require.NoError(t, v1Write(base+".delivery", v1DeliveryWindow{Offer: offer.Key, Deadline: deadline}))
	cancelled, stop := context.WithCancel(ctx)
	stop()
	store := func() error { t.Fatal("stored after cancellation"); return nil }
	require.ErrorIs(t, journal.finishDelivery(cancelled, offer, store), context.Canceled)
	require.FileExists(t, base+".key")
	now.Set(deadline)
	_, err = journal.resultWindow(ctx, offer, false)
	require.ErrorIs(t, err, errV1DeliveryExpired)
	require.NoFileExists(t, base+".key")
}

func testV1PrivateDirectoryPermission(t *testing.T) {
	journal, job, work, _ := v1JournalFixture(t)
	root := v1PrivateTestRoot(t)
	journal.root = root
	require.NoError(t, os.Chmod(root, 0500))
	t.Cleanup(func() { require.NoError(t, os.Chmod(root, 0700)) })
	probe := &v1SignerProbe{}
	e := v1Exchange{journal: journal, wire: probe}
	probePath := filepath.Join(root, "permission-probe")
	permission := os.Mkdir(probePath, 0700)
	if permission == nil {
		// A privileged process may still create a private directory. Verify it preserves both private modes.
		require.NoError(t, os.Remove(probePath))
		offer, err := e.openOffer(t.Context(), job, work)
		require.NoError(t, err)
		key := v1CoveragePath(t, journal, offer.Key, ".key")
		for path, mode := range map[string]os.FileMode{key: 0600, filepath.Dir(key): 0700} {
			info, err := os.Stat(path)
			require.NoError(t, err)
			require.Equal(t, mode, info.Mode().Perm())
		}
		require.Equal(t, 1, probe.prepared)
		return
	}

	require.ErrorIs(t, permission, os.ErrPermission)
	_, err := e.openOffer(t.Context(), job, work)
	require.ErrorIs(t, err, errV1Journal)
	require.Zero(t, probe.prepared)
	require.NoDirExists(t, filepath.Join(root, "v1-exchange"))
	require.NoError(t, os.Chmod(root, 0700))
	_, err = e.openOffer(t.Context(), job, work)
	require.NoError(t, err)
	require.Equal(t, 1, probe.prepared)
}
