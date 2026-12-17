// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

// localSlotWaitShorterThanAPoll is a wait the poll interval alone cannot end
// with a slot: only the release wake can.
const localSlotWaitShorterThanAPoll = sharedNodeSlotPollIntervalMilliseconds * time.Millisecond / 2

// handoffSlot is a one-slot authority whose holder gives the slot back the
// moment the first reservation is refused, before the waiter waits; like the
// real signal, a release closes the current wake and starts the next one.
type handoffSlot struct {
	mu       sync.Mutex
	attempts int
	released chan struct{}
	isHeld   bool
}

func (h *handoffSlot) TryReserve(context.Context, execution.NodeSlotIntent) (execution.NodeSlotLease, bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.attempts++
	if h.isHeld {
		h.isHeld = false
		close(h.released)
		h.released = make(chan struct{})
		return execution.NodeSlotLease{}, false, nil
	}
	return execution.NodeSlotLease{ID: "lease"}, true, nil
}

func (h *handoffSlot) ReleaseWake() <-chan struct{} {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.released
}

// TestLocalSlotWaitTakesASlotReleasedHere: a slot a task of this process
// gives back between a refused reservation and the wait is taken at once, on
// the second attempt, within a wait shorter than one poll interval.
func TestLocalSlotWaitTakesASlotReleasedHere(t *testing.T) {
	slot := &handoffSlot{released: make(chan struct{}), isHeld: true}

	lease, err := waitLocalSweepSlot(t.Context(), slot, execution.NodeSlotIntent{}, localSlotWaitShorterThanAPoll)

	require.NoError(t, err)
	assert.Equal(t, "lease", lease.ID)
	assert.Equal(t, 2, slot.attempts, "one refusal, then the released slot")
}

// TestLocalSlotWaitRefusesAnAbsentAuthority: a wait with no authority, or
// with a nil one of the concrete type, is refused rather than tried.
func TestLocalSlotWaitRefusesAnAbsentAuthority(t *testing.T) {
	var absent *execution.NodeSlotAuthority

	_, nilErr := waitLocalSweepSlot(t.Context(), nil, execution.NodeSlotIntent{}, localSlotWaitShorterThanAPoll)
	_, typedErr := waitLocalSweepSlot(t.Context(), absent, execution.NodeSlotIntent{}, localSlotWaitShorterThanAPoll)

	require.Error(t, nilErr)
	require.Error(t, typedErr, "a nil authority of the concrete type is no authority")
}
