// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// A node whose slot waits for its own task's signed finality holds an event
// request at the first node instead of reading the feed on a timer. The page
// it gets is the ordinary signed page, checked by the same code, so only when
// the node learns of the decision changes, not what it accepts.

import (
	"context"
	"errors"
	"github.com/yohimik/kit/pkg/logger"
	"time"
)

const (
	// workerFinalityHeldWait is the longest one finality read is held at the
	// first node: the protocol maximum, which is below every contact-loss,
	// cancel-reply, admission and task deadline, so no bound can expire
	// unnoticed while the slot waits.
	workerFinalityHeldWait = choreographyEventWaitMaximum
	// workerFinalityReadInterval is the least time between the starts of two
	// finality reads that found nothing new: the poll interval this wait used
	// before it held requests, so a first node that answers a held request at
	// once is asked no more often than it was polled.
	workerFinalityReadInterval = minimumPollInterval
	workerFinalityNoPause      = time.Duration(0)

	workerFinalityLogRunField        = "run"
	workerFinalityLogCursorField     = "cursor"
	workerFinalityHeldReadMessage    = "holding an event request for this task's signed finality"
	workerFinalityUnsupportedMessage = "the first node does not hold event requests; this task's signed finality is polled"
)

// workerFinalityRead is what one read of the run's feed returned.
type workerFinalityRead struct {
	page ChoreographyEventPage
	// startedAt is when the read was asked, which is what the next read is
	// paced from.
	startedAt time.Time
	// isHeld is a read the first node held until an event or its wait ended.
	isHeld bool
}

// readSlotFinalityPage reads the page after the cursor. It holds the request
// at a first node that serves held requests, and polls one that does not or
// that answered 404 once. A probe always polls: it reads what is already
// signed and must not wait.
func (w *Worker) readSlotFinalityPage(ctx context.Context, request workerFinalityWaitRequest,
	cursor ChoreographyEventCursor) (workerFinalityRead, error) {
	channel := request.Channel
	read := workerFinalityRead{startedAt: time.Now()}
	eventRequest := ChoreographyEventRequest{ChoreographyRunBinding: channel.binding, Node: w.Node,
		Cursor: cursor, MaxEvents: workerReturnEventPageSize}
	waiter, canWait := channel.client.(workerEventWaitx)
	if !canWait || request.ProbeOnly || channel.isEventWaitUnsupported.Load() {
		page, err := channel.client.PollEvents(ctx, eventRequest)
		read.page = page
		return read, err
	}
	if outputLog := executionLogger(w.Log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
		outputLog.Trace(workerFinalityHeldReadMessage,
			logger.Str(workerFinalityLogRunField, channel.binding.Run),
			logger.Str(workerReturnLogTaskField, request.Task.assignment.Task),
			logger.Uint64(workerFinalityLogCursorField, cursor.Sequence))
	}
	page, err := waiter.WaitEvents(ctx, ChoreographyEventWaitRequest{ChoreographyEventRequest: eventRequest,
		WaitMilliseconds: workerFinalityHeldWait.Milliseconds()})
	if !errors.Is(err, ErrChoreographyEventWaitUnsupported) {
		read.page, read.isHeld = page, err == nil
		return read, err
	}
	channel.isEventWaitUnsupported.Store(true)
	if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(workerFinalityUnsupportedMessage,
			logger.Str(workerFinalityLogRunField, channel.binding.Run),
			logger.Str(workerReturnLogTaskField, request.Task.assignment.Task))
	}
	read.startedAt = time.Now()
	page, err = channel.client.PollEvents(ctx, eventRequest)
	read.page = page
	return read, err
}

// resolveFinalityPause is how long the wait sleeps before its next read. A
// polled or retained read keeps the poll interval this wait has always used.
// A held read that returned events moved the cursor, so the next one is asked
// at once: the first node answers it at once only if still more events are
// signed. A held read that found nothing waits out the rest of the read
// interval counted from its start, which is nothing after a request the first
// node held for longer than that, and the whole interval after one it
// answered at once.
func resolveFinalityPause(read workerFinalityRead, now time.Time) time.Duration {
	if !read.isHeld {
		return workerFinalityReadInterval
	}
	if len(read.page.Events) > workerReturnNoEntries {
		return workerFinalityNoPause
	}
	return max(workerFinalityReadInterval-now.Sub(read.startedAt), workerFinalityNoPause)
}
