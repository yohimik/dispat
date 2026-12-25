// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// refsAheadManyDrafts is more command tasks than one atomic push carries, so
// phase A pushes in two batches.
const refsAheadManyDrafts = gitx.MaxTransportBatch + 8

// unsettledRefsAhead is what the coordinator holds for the close as refs of
// phase A that may still land.
func (f aheadFixture) unsettledRefsAhead() []string {
	f.coordinator.mu.Lock()
	defer f.coordinator.mu.Unlock()
	return slices.Clone(f.coordinator.refsAheadUnsettled)
}

// Graph initialization that takes a phase A push whose outcome stayed
// unknown refuses the run and keeps that push's refs for the close, which
// reports them with W244: none is there, and each may still land.
func TestTakenPhaseAPushWhoseOutcomeIsUnknownIsReportedByTheClose(t *testing.T) {
	f := newAheadFixture(t)
	f.mailbox.mailbox.remote = &phaseAPushFault{transportx: f.mailbox.mailbox.remote,
		err: fmt.Errorf("push: %w", gitx.ErrPushUnknown)}
	f.writeAhead(t, ChoreographyReservationDraft{Task: "core:build", Kind: KindBuild,
		MaxAttempts: maxPlacementAttempts})

	require.ErrorContains(t, f.tryInitialize(t), "did not settle")

	require.ElementsMatch(t, f.inertRefs(), f.unsettledRefsAhead(), "graph initialization keeps them for the close")
	err := f.coordinator.Close(t.Context())
	require.Equal(t, CodeTransportRetained, config.DiagnosticCode(err))
	for _, ref := range f.inertRefs() {
		require.ErrorContains(t, err, ref)
	}
}

// watchPhaseAWait observes the waiting message before the test lets the push finish.
func (f aheadFixture) watchPhaseAWait() <-chan struct{} {
	waiting := make(chan struct{})
	var observed sync.Once
	f.coordinator.Log = f.coordinator.Log.Hook(zerolog.HookFunc(func(_ *zerolog.Event, level zerolog.Level, message string) {
		if level == zerolog.InfoLevel && message == choreographyAheadWaitingMessage {
			observed.Do(func() { close(waiting) })
		}
	}))
	return waiting
}

func awaitPhaseASignal(t *testing.T, signal <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(refsAheadTestWait):
		t.Fatalf("%s did not happen", what)
	}
}

// phaseATakeContext lets the test cancel after the take reaches its wait.
type phaseATakeContext struct {
	context.Context
	waiting chan struct{}
	reached sync.Once
}

func (c *phaseATakeContext) Done() <-chan struct{} {
	done := c.Context.Done()
	c.reached.Do(func() { close(c.waiting) })
	return done
}

// An interrupt while graph initialization waits for a phase A push that then
// ends with its outcome unknown keeps that push's refs for the close, which
// reports them with W244.
func TestInterruptedTakeKeepsTheUnknownPhaseAPushForTheClose(t *testing.T) {
	f := newAheadFixture(t)
	waiting := f.watchPhaseAWait()
	gate := newGatedPhaseAPush(t, f.mailbox.mailbox.remote)
	gate.failWith = fmt.Errorf("push: %w", gitx.ErrPushUnknown)
	f.startGatedPhaseA(t, gate)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	take := &phaseATakeContext{Context: ctx, waiting: make(chan struct{})}
	failed := make(chan error, 1)
	go func() {
		_, err := f.coordinator.takeReservationsAhead(take)
		failed <- err
	}()

	awaitPhaseASignal(t, take.waiting, "waiting for the in-flight push in the take")
	cancel()
	awaitPhaseASignal(t, waiting, "logging the wait for the in-flight push")
	gate.open()

	require.ErrorIs(t, awaitError(t, failed, "the take"), context.Canceled)
	require.ElementsMatch(t, f.inertRefs(), f.unsettledRefsAhead(), "the interrupted take keeps them for the close")
	require.Contains(t, f.log.String(), choreographyAheadWaitingMessage)
	err := f.coordinator.Close(t.Context())
	require.Equal(t, CodeTransportRetained, config.DiagnosticCode(err))
	for _, ref := range f.inertRefs() {
		require.ErrorContains(t, err, ref)
	}
}

// A phase A push whose outcome stayed unknown and whose refs then landed is
// settled by a close that deletes each at its exact OID: a push applies
// once, so nothing of it can come back, and the close reports nothing.
func TestCloseThatDeletesTheLateRefsOfAnUnknownPushReportsNothing(t *testing.T) {
	f := newAheadFixture(t)
	fault := &phaseAPushFault{transportx: f.mailbox.mailbox.remote, err: fmt.Errorf("push: %w", gitx.ErrPushUnknown)}
	f.mailbox.mailbox.remote = fault
	f.writeAhead(t, ChoreographyReservationDraft{Task: "core:build", Kind: KindBuild,
		MaxAttempts: maxPlacementAttempts})
	require.ElementsMatch(t, f.inertRefs(), f.coordinator.reservationsAhead.refs.unsettled)
	require.NoError(t, fault.transportx.PushCreateAtomic(t.Context(), fault.endpoint, fault.refs),
		"the push lands late")

	require.NoError(t, f.coordinator.Close(t.Context()))
	require.Empty(t, f.mailbox.remoteBranches(t))
}

// countedAtomicCreates counts the atomic creates that reach the remote.
type countedAtomicCreates struct {
	transportx
	calls atomic.Int32
}

func (c *countedAtomicCreates) PushCreateAtomic(ctx context.Context, endpoint string, refs []gitx.CreateRef) error {
	c.calls.Add(1)
	return c.transportx.PushCreateAtomic(ctx, endpoint, refs)
}

// A close while phase A's first push is in flight says once that it waits
// for it, and stops phase A before its next push: only the push in flight
// reaches the remote, and the close deletes what it created.
func TestCloseStopsPhaseABetweenItsPushes(t *testing.T) {
	f := newAheadFixture(t)
	waiting := f.watchPhaseAWait()
	counted := &countedAtomicCreates{transportx: f.mailbox.mailbox.remote}
	gate := newGatedPhaseAPush(t, counted)
	f.mailbox.mailbox.remote = gate
	drafts := make([]ChoreographyReservationDraft, 0, refsAheadManyDrafts)
	for index := range refsAheadManyDrafts {
		drafts = append(drafts, ChoreographyReservationDraft{Task: fmt.Sprintf("core:t%02d", index),
			Kind: KindBuild, MaxAttempts: maxPlacementAttempts})
	}
	f.coordinator.ReserveChoreographyTasksAhead(drafts)
	f.coordinator.startReservationsAhead(t.Context())
	select {
	case <-gate.entered:
	case <-time.After(refsAheadTestWait):
		t.Fatal("phase A never pushed")
	}
	closed := make(chan error, 1)

	go func() { closed <- f.coordinator.Close(t.Context()) }()

	awaitPhaseASignal(t, waiting, "logging the wait for the in-flight push")
	gate.open()
	require.NoError(t, awaitError(t, closed, "the close"))
	require.NoError(t, awaitError(t, gate.landed, "phase A's first push"))
	require.Equal(t, int32(1), counted.calls.Load(), "no push of phase A starts after the stop")
	require.Empty(t, f.mailbox.remoteBranches(t))
	require.Equal(t, 1, strings.Count(f.log.String(), choreographyAheadWaitingMessage))
}
