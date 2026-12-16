// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	// compiledLocalWakeTestFallback is far longer than the test, so a pass
	// the test sees can only come from an event.
	compiledLocalWakeTestFallback = time.Hour
	compiledLocalWakeTestBound    = 200 * time.Millisecond
	compiledLocalWakeTestPoll     = 5 * time.Millisecond
	compiledLocalWakeTestQuiet    = 300 * time.Millisecond
)

// TestFirstNodePickerPassesOnTheEventThatMayReadyATask: the first node's
// picker makes its next selection pass within a few milliseconds of an event
// the broker's persistence appends, without waiting for its fallback tick,
// and makes none while nothing happens.
func TestFirstNodePickerPassesOnTheEventThatMayReadyATask(t *testing.T) {
	persist := &GitChoreographyPersist{}
	wakes := newCompiledLocalWakes(&FirstNodeBroker{persist: persist}, nil)
	wakes.fallback = compiledLocalWakeTestFallback
	var passes atomic.Int64
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan error, 1)
	go func() {
		stopped <- wakes.run(ctx, func(context.Context) error {
			passes.Add(1)
			return nil
		})
	}()
	require.Eventually(t, func() bool { return passes.Load() == 1 }, compiledLocalWakeTestBound,
		compiledLocalWakeTestPoll, "the picker passes once at start")
	time.Sleep(compiledLocalWakeTestQuiet)
	assert.Equal(t, int64(1), passes.Load(), "no pass without an event")

	appended := time.Now()
	persist.mu.Lock()
	persist.events = append(persist.events, ChoreographyEvent{Sequence: 1, Task: "build"})
	persist.indexTaskEventLocked(persist.events[0])
	persist.mu.Unlock()

	require.Eventually(t, func() bool { return passes.Load() == 2 }, compiledLocalWakeTestBound,
		compiledLocalWakeTestPoll, "the appended event wakes the picker")
	t.Logf("pass %s after the event", time.Since(appended))
	cancel()
	require.NoError(t, <-stopped)
}
