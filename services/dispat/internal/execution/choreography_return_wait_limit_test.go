// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	heldLimitTestAtOnce        = 150 * time.Millisecond
	heldLimitTestStackBytes    = 1 << 20
	heldLimitTestGoroutineName = "holdFeedWait"
	heldLimitTestExitDeadline  = 250 * time.Millisecond
)

// TestHeldEventRequestsOverTheLimitAreAnsweredAtOnce: the first node holds at
// most returnEventWaitPerNodeLimit requests of one node; one more is answered
// at once with the ordinary page, not refused.
func TestHeldEventRequestsOverTheLimitAreAnsweredAtOnce(t *testing.T) {
	rig := newHeldEventRig(t, true)
	rig.feed.append("assets")
	cursor := ChoreographyEventCursor{OID: "ledger-1", Sequence: 1}
	var held sync.WaitGroup
	for range returnEventWaitPerNodeLimit {
		held.Add(1)
		go func() {
			defer held.Done()
			_, err := rig.client.WaitEvents(context.Background(), rig.waitRequest(cursor, choreographyEventWaitMaximum))
			assert.NoError(t, err)
		}()
	}
	require.Eventually(t, func() bool {
		handlerHolds := rig.feed.readCount()
		return handlerHolds >= returnEventWaitPerNodeLimit
	}, heldEventTestAnswerDeadline, heldEventTestAppendDelay, "the first requests are held")

	started := time.Now()
	page, err := rig.client.WaitEvents(t.Context(), rig.waitRequest(cursor, choreographyEventWaitMaximum))

	require.NoError(t, err, "a request over the limit is answered, not refused")
	assert.Less(t, time.Since(started), heldLimitTestAtOnce, "a request over the limit is not held")
	assert.Equal(t, cursor, page.Cursor)
	held.Wait()
}

// TestReturnEventWaitHoldsBoundEveryNodeAndTheTotal: the hold count refuses
// a node's next hold at its limit, every hold at the total, and gives holds
// back.
func TestReturnEventWaitHoldsBoundEveryNodeAndTheTotal(t *testing.T) {
	var holds returnEventWaitHolds
	for range returnEventWaitPerNodeLimit {
		require.True(t, holds.tryHold("build-a"))
	}
	assert.False(t, holds.tryHold("build-a"), "a node's own limit")
	holds.release("build-a")
	assert.True(t, holds.tryHold("build-a"), "a released hold is available again")
	for index := returnEventWaitPerNodeLimit; index < returnEventWaitTotalLimit; index++ {
		require.True(t, holds.tryHold("node-"+strings.Repeat("x", index)))
	}
	assert.False(t, holds.tryHold("another-node"), "the listener's total")
}

// notifierWithoutWake is a broker whose persistence offers no wake.
type notifierWithoutWake struct{ *heldEventFeed }

func (notifierWithoutWake) EventAppended() <-chan struct{} { return nil }

// TestHeldEventRequestWithoutAWakeIsAnsweredAtOnce: a first node whose
// persistence cannot wake held requests answers them at once instead of
// holding each one for the whole wait.
func TestHeldEventRequestWithoutAWakeIsAnsweredAtOnce(t *testing.T) {
	feed := newHeldEventFeed()
	feed.append("assets")
	handler := &choreographyReturnHandler{opts: ReturnHandlerOptions{Broker: notifierWithoutWake{feed}}}

	started := time.Now()
	err := handler.awaitFeedPast(t.Context(), ChoreographyEventCursor{OID: "ledger-1", Sequence: 1},
		choreographyEventWaitMaximum)

	require.NoError(t, err)
	assert.Less(t, time.Since(started), heldLimitTestAtOnce)
}

// TestANodeAnsweredAtOnceStopsHoldingAndPolls: a node whose held request is
// answered at once with nothing new does not ask again in a loop: its holding
// goroutine ends, it counts as not answered, and it polls instead.
func TestANodeAnsweredAtOnceStopsHoldingAndPolls(t *testing.T) {
	rig := newHeldEventRig(t, true)
	rig.feed.append("assets")
	worker, run := newHeldEventWorker(t, rig)
	for range returnEventWaitPerNodeLimit {
		require.True(t, rig.handler.held.tryHold(heldEventTestNode))
	}

	worker.reconcileFeedWaits(t.Context())
	wait := worker.feedWaits[run.binding.Run]
	require.NotNil(t, wait)
	select {
	case <-wait.ended:
	case <-time.After(heldEventTestAnswerDeadline):
		t.Fatal("the node kept asking a first node that answers at once")
	}
	assert.False(t, worker.isFeedWaitAnswering(), "the node polls at its shortest interval")
	assert.LessOrEqual(t, rig.feed.readCount(), returnEventWaitPerNodeLimit, "one request, one read")
}

// TestHeldEventGoroutinesEndWithTheirRunAndTheNode: the goroutine holding a
// run's event request is gone once the run is retired, and none is left once
// the node stops serving.
func TestHeldEventGoroutinesEndWithTheirRunAndTheNode(t *testing.T) {
	rig := newHeldEventRig(t, true)
	rig.feed.append("assets")
	worker, run := newHeldEventWorker(t, rig)

	worker.reconcileFeedWaits(t.Context())
	retiredWait := worker.feedWaits[run.binding.Run]
	require.NotNil(t, retiredWait)
	require.Eventually(t, func() bool { return countHoldingGoroutines() == 1 },
		heldEventTestAnswerDeadline, heldEventTestAppendDelay, "one request is held for the run")
	delete(worker.compiledRuns, run.binding.Run)
	worker.reconcileFeedWaits(t.Context())
	requireHeldEventWaitEnded(t, retiredWait)
	// The completion signal can arrive while the goroutine is still returning.
	require.Eventually(t, func() bool { return countHoldingGoroutines() == 0 },
		heldLimitTestExitDeadline, heldEventTestAppendDelay, "the retired run's holdFeedWait frame disappears")

	worker.compiledRuns[run.binding.Run] = run
	worker.reconcileFeedWaits(t.Context())
	stoppedWait := worker.feedWaits[run.binding.Run]
	require.NotNil(t, stoppedWait)
	require.Eventually(t, func() bool { return countHoldingGoroutines() == 1 },
		heldEventTestAnswerDeadline, heldEventTestAppendDelay, "the run's request is held again")
	worker.stopFeedWaits()
	requireHeldEventWaitEnded(t, stoppedWait)
	require.Eventually(t, func() bool { return countHoldingGoroutines() == 0 },
		heldLimitTestExitDeadline, heldEventTestAppendDelay, "no holdFeedWait frame outlives the poll loop")
}

func requireHeldEventWaitEnded(t *testing.T, wait *workerFeedWait) {
	t.Helper()
	require.True(t, wait.isDone.Load(), "the request is complete when the stop returns")
	select {
	case <-wait.ended:
	default:
		t.Fatal("the completion channel is still open after the stop")
	}
}

// countHoldingGoroutines counts the goroutines holding an event request.
func countHoldingGoroutines() int {
	stacks := make([]byte, heldLimitTestStackBytes)
	stacks = stacks[:runtime.Stack(stacks, true)]
	count := 0
	for _, stack := range strings.Split(string(stacks), "\n\n") {
		if strings.Contains(stack, heldLimitTestGoroutineName) {
			count++
		}
	}
	return count
}
