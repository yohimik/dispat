// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestEventAppendedWakesInProcessReadersOnce: the first node's picker waits
// on the persistence instead of a tick, so every durable event must close the
// channel a reader took before it, and a reader that takes the channel after
// the event waits for the next one.
func TestEventAppendedWakesInProcessReadersOnce(t *testing.T) {
	persist := &GitChoreographyPersist{}
	broker := &FirstNodeBroker{persist: persist}
	before := broker.EventAppended()
	assert.Equal(t, before, broker.EventAppended(), "readers before one event share one wake")

	persist.mu.Lock()
	persist.events = append(persist.events, ChoreographyEvent{Sequence: 1, Task: "build"})
	persist.indexTaskEventLocked(persist.events[0])
	persist.mu.Unlock()

	assert.True(t, isClosedChannel(before), "the event wakes the reader that waited for it")
	after := broker.EventAppended()
	assert.False(t, isClosedChannel(after), "a reader after the event waits for the next one")
	assert.Nil(t, (*FirstNodeBroker)(nil).EventAppended(), "no broker never wakes")
}

func isClosedChannel(channel <-chan struct{}) bool {
	select {
	case <-channel:
		return true
	default:
		return false
	}
}
