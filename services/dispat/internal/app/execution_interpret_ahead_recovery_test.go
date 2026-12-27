// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"bytes"
	"context"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

const (
	aheadRecoveryBootstrap = "verified bootstrap"
	aheadRecoveryBound     = 5 * time.Second
)

// The plan's normal materialization log gives the test a rendezvous after
// Git has created the private checkout and before planning can use it.
type aheadRecoveryMaterializationGate struct {
	*aheadLog
	entered chan struct{}
	release chan struct{}
}

func (g *aheadRecoveryMaterializationGate) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte(pinnedPlanningMaterializedMessage)) {
		close(g.entered)
		<-g.release
	}
	return g.aheadLog.Write(p)
}

type aheadRecoveryJoinContext struct {
	context.Context
	waiting chan struct{}
}

func (c aheadRecoveryJoinContext) Done() <-chan struct{} {
	close(c.waiting)
	return c.Context.Done()
}

func TestInterpretedAheadCancelsAJoinWaitingForItsPrivatePlan(t *testing.T) {
	f := newAheadFixture(t)
	gate := &aheadRecoveryMaterializationGate{aheadLog: f.log, entered: make(chan struct{}), release: make(chan struct{})}
	f.ahead.app.log = zerolog.New(gate).Level(zerolog.TraceLevel)
	unblock := sync.OnceFunc(func() { close(gate.release) })
	defer unblock()
	ctx, end := context.WithTimeout(t.Context(), aheadRecoveryBound)
	defer end()
	f.ahead.Start(ctx, f.probed(aheadRecoveryBootstrap))
	select {
	case <-gate.entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	require.Equal(t, 1, f.countCheckouts(t))

	join, cancel := context.WithCancel(ctx)
	defer cancel()
	waiting := aheadRecoveryJoinContext{Context: join, waiting: make(chan struct{})}
	type answer struct {
		private *peerSweepPlan
		err     error
	}
	finished := make(chan answer, 1)
	go func() {
		private, err := f.ahead.take(waiting, f.joined(aheadRecoveryBootstrap, f.sweep.graphDigest))
		finished <- answer{private: private, err: err}
	}()
	select {
	case <-waiting.waiting:
		cancel()
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	select {
	case got := <-finished:
		require.ErrorIs(t, got.err, context.Canceled)
		require.Nil(t, got.private)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	unblock()
	f.ahead.Stop()
	require.Zero(t, f.countCheckouts(t))
}

func TestInterpretedAheadRetainsOnlySweepDerivationsAndDiscardsUnusedCheckout(t *testing.T) {
	f := newAheadFixture(t)
	for _, document := range []string{`{"command":"release"}`, `{"command":"run"} {}`} {
		probe := f.probed(aheadRecoveryBootstrap)
		probe.Bootstrap.PinnedInputs.Selection = []byte(document)
		f.ahead.Start(t.Context(), probe)
		private, err := f.ahead.take(t.Context(), f.joined(aheadRecoveryBootstrap, f.sweep.graphDigest))
		require.NoError(t, err)
		require.Nil(t, private)
	}
	require.NotContains(t, f.log.String(), interpretedAheadStartedMessage)
	require.Zero(t, f.countCheckouts(t))

	f.ahead.Start(t.Context(), f.probed(aheadRecoveryBootstrap))
	f.ahead.mu.Lock()
	started := f.ahead.runs[f.sweep.binding.Run]
	f.ahead.mu.Unlock()
	require.NotNil(t, started)
	ctx, cancel := context.WithTimeout(t.Context(), aheadRecoveryBound)
	defer cancel()
	select {
	case <-started.done:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	require.NoError(t, started.err)
	require.Equal(t, 1, f.countCheckouts(t))
	f.ahead.Discard(f.sweep.binding.Run)
	f.ahead.Stop()
	require.Zero(t, f.countCheckouts(t))
	require.Contains(t, f.log.String(), interpretedAheadDiscardedMessage)
}
