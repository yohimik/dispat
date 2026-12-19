// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// preparationHoldBroker is a first node whose preparer is due until the test
// signs the preparation, which it announces as an appended event.
type preparationHoldBroker struct {
	ChoreographyReturnBrokerx
	mu       sync.Mutex
	due      bool
	appended chan struct{}
	asked    []uint64
}

func (b *preparationHoldBroker) IsPreparationDueAfter(_ context.Context, sequence uint64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.asked = append(b.asked, sequence)
	return b.due
}

func (b *preparationHoldBroker) EventAppended() <-chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.appended
}

func (b *preparationHoldBroker) signPreparation() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.due = false
	close(b.appended)
	b.appended = make(chan struct{})
}

// TestFeedReadWaitsForThePreparationAnEventMadeDue: a feed read whose cursor
// precedes the event that made a task ready is answered once the first node
// has signed that task's preparation, so the node's first proposal binds a
// position after it and is not refused as stale. The hold is bounded, and a
// read with nothing to prepare is answered at once.
func TestFeedReadWaitsForThePreparationAnEventMadeDue(t *testing.T) {
	const preparationDelay = 40 * time.Millisecond
	cursor := ChoreographyEventCursor{OID: "ledger-7", Sequence: 7}

	t.Run("answered once the preparation is signed", func(t *testing.T) {
		broker := &preparationHoldBroker{due: true, appended: make(chan struct{})}
		handler := &choreographyReturnHandler{opts: ReturnHandlerOptions{Broker: broker}}
		time.AfterFunc(preparationDelay, broker.signPreparation)
		started := time.Now()
		handler.awaitPreparation(t.Context(), cursor)
		waited := time.Since(started)
		assert.GreaterOrEqual(t, waited, preparationDelay)
		assert.Less(t, waited, returnEventWaitPreparationHold)
		require.NotEmpty(t, broker.asked)
		assert.Equal(t, cursor.Sequence, broker.asked[0], "the due check names the read's cursor")
	})
	t.Run("bounded when the preparation does not come", func(t *testing.T) {
		broker := &preparationHoldBroker{due: true, appended: make(chan struct{})}
		handler := &choreographyReturnHandler{opts: ReturnHandlerOptions{Broker: broker}}
		started := time.Now()
		handler.awaitPreparation(t.Context(), cursor)
		assert.GreaterOrEqual(t, time.Since(started), returnEventWaitPreparationHold)
	})
	t.Run("at once when nothing is due", func(t *testing.T) {
		broker := &preparationHoldBroker{appended: make(chan struct{})}
		handler := &choreographyReturnHandler{opts: ReturnHandlerOptions{Broker: broker}}
		started := time.Now()
		handler.awaitPreparation(t.Context(), cursor)
		assert.Less(t, time.Since(started), preparationDelay)
	})
}

// TestReadyPreparationIsDueOnlyAfterTheEventThatReadiedTheTask: the first
// node reports a preparation due to a reader whose cursor precedes the event
// that made the task a candidate, not to a reader that has already read that
// event, and no longer once the task is prepared.
func TestReadyPreparationIsDueOnlyAfterTheEventThatReadiedTheTask(t *testing.T) {
	const readiedAt uint64 = 9
	fixture := newFrameReadyCASTestFixture(t)
	broker, task := fixture.broker, fixture.graph.spec.Task
	broker.mu.Lock()
	broker.tasks[task].remaining = 1
	broker.preparation = newChoreographyReadyPreparation(broker.tasks, nil)
	broker.refreshPreparationLocked(t.Context())
	broker.tasks[task].remaining = 0
	broker.preparation.applyingSequence = readiedAt
	broker.touchPreparationEventLocked(ChoreographyEvent{Kind: ChoreographyTerminal, Task: task, Sequence: readiedAt})
	broker.preparation.applyingSequence = choreographyPreparationBeforeEvents
	broker.mu.Unlock()

	assert.True(t, broker.IsPreparationDueAfter(t.Context(), readiedAt-1), "a reader before the event")
	assert.False(t, broker.IsPreparationDueAfter(t.Context(), readiedAt), "a reader that read the event")

	broker.mu.Lock()
	broker.tasks[task].frameReady = true
	broker.touchPreparationEventLocked(ChoreographyEvent{Kind: ChoreographyFrameReady, Task: task})
	broker.mu.Unlock()
	assert.False(t, broker.IsPreparationDueAfter(t.Context(), readiedAt-1), "a prepared task is not due")
	assert.False(t, (*FirstNodeBroker)(nil).IsPreparationDueAfter(t.Context(), 0))
}
