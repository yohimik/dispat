//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

const (
	slotHandoffTaskCount    = 4
	slotHandoffHoldDuration = 2 * time.Millisecond
	slotHandoffWait         = time.Minute
)

// countingSlots is a real node slot authority that counts the reservations
// tried, with the release wake on (the waiters of this process wake at a
// release) or off (they find a released slot by their poll alone).
type countingSlots struct {
	slots      *execution.NodeSlotAuthority
	isWakeOn   bool
	attempts   atomic.Int64
	neverWakes chan struct{}
}

func (c *countingSlots) TryReserve(ctx context.Context, intent execution.NodeSlotIntent) (execution.NodeSlotLease, bool, error) {
	c.attempts.Add(1)
	return c.slots.TryReserve(ctx, intent)
}

func (c *countingSlots) ReleaseWake() <-chan struct{} {
	if !c.isWakeOn {
		return c.neverWakes
	}
	return c.slots.ReleaseWake()
}

// BenchmarkLocalSlotHandoff hands one node slot between slotHandoffTaskCount
// tasks of this process that want it at once, each holding it
// slotHandoffHoldDuration. reservation-retries/task counts the refused
// reservations a task tried before it got the slot; wait-ms/task is how long
// a task waited for it.
func BenchmarkLocalSlotHandoff(b *testing.B) {
	for _, mode := range []struct {
		name     string
		isWakeOn bool
	}{{name: "poll", isWakeOn: false}, {name: "wake", isWakeOn: true}} {
		b.Run(mode.name, func(b *testing.B) {
			root := b.TempDir()
			require.NoError(b, os.Chmod(root, 0o700))
			authority, err := execution.OpenNodeSlotAuthority(context.Background(), root, "handoff-node", 1)
			require.NoError(b, err)
			slots := &countingSlots{slots: authority, isWakeOn: mode.isWakeOn, neverWakes: make(chan struct{})}
			var waited atomic.Int64
			tasks := 0
			for round := 0; b.Loop(); round++ {
				var group sync.WaitGroup
				for index := range slotHandoffTaskCount {
					group.Add(1)
					go func() {
						defer group.Done()
						intent := execution.NodeSlotIntent{Run: fmt.Sprintf("run-%d", round),
							Task: fmt.Sprintf("task-%d", index), Attempt: 1, Weight: 1}
						started := time.Now()
						lease, err := waitLocalSweepSlot(context.Background(), slots, intent, slotHandoffWait)
						if err != nil {
							b.Error(err)
							return
						}
						waited.Add(time.Since(started).Microseconds())
						time.Sleep(slotHandoffHoldDuration)
						if err := authority.ReleaseLocalSettled(context.Background(), lease.ID,
							execution.NodeSlotLocalCompletion{Run: intent.Run, Task: intent.Task, Attempt: 1,
								Status: "succeeded"}); err != nil {
							b.Error(err)
						}
					}()
				}
				group.Wait()
				tasks += slotHandoffTaskCount
			}
			b.ReportMetric(float64(slots.attempts.Load()-int64(tasks))/float64(tasks), "reservation-retries/task")
			b.ReportMetric(float64(waited.Load())/float64(time.Millisecond/time.Microsecond)/float64(tasks), "wait-ms/task")
		})
	}
}
