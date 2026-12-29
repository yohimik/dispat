// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"github.com/yohimik/kit/pkg/logger"
	"sync/atomic"
	"time"
)

// workerFeedWaitHeldMinimum tells a held request from one answered at once:
// an answer with nothing new sooner than this was not held.
const workerFeedWaitHeldMinimum = choreographyEventWaitMaximum / 2

// workerEventWaitx is a return client that can hold an event request at the
// first node.
type workerEventWaitx interface {
	WaitEvents(context.Context, ChoreographyEventWaitRequest) (ChoreographyEventPage, error)
}

// workerFeedWait is one held event request loop for one run. It owns nothing
// a task needs: no slot, no lease and no frontier state. It only wakes the
// poll goroutine, which reads and applies the feed itself.
type workerFeedWait struct {
	cursor ChoreographyEventCursor
	cancel context.CancelFunc
	// isAnswering is true while the first node answers held requests in
	// time, which is what lets the poll rhythm back off.
	isAnswering atomic.Bool
	isDone      atomic.Bool
	// ended is closed when the goroutine holding the request has returned.
	ended chan struct{}
}

// stop cancels the held request and waits for its goroutine, so that no
// request of a retired run, or of a node that stops serving, outlives it.
// The request's context is cancelled, so the wait is one return of the HTTP
// client, not the hold.
func (wait *workerFeedWait) stop() {
	wait.cancel()
	<-wait.ended
}

// reconcileFeedWaits keeps one held event request in flight for every run
// this node awaits work from, from that run's current cursor, and ends the
// others. It runs on the poll goroutine after each tick.
func (w *Worker) reconcileFeedWaits(ctx context.Context) {
	for runID, wait := range w.feedWaits {
		run := w.compiledRuns[runID]
		if run != nil && !wait.isDone.Load() && wait.cursor == run.frontier.Cursor() && w.isRunAwaitingWork(run) {
			continue
		}
		wait.stop()
		delete(w.feedWaits, runID)
	}
	for runID, run := range w.compiledRuns {
		if w.feedWaits[runID] != nil || !w.isRunAwaitingWork(run) || run.channel.isEventWaitUnsupported.Load() {
			continue
		}
		client, ok := run.channel.client.(workerEventWaitx)
		if !ok {
			continue
		}
		waitCtx, cancel := context.WithCancel(ctx)
		wait := &workerFeedWait{cursor: run.frontier.Cursor(), cancel: cancel, ended: make(chan struct{})}
		if w.feedWaits == nil {
			w.feedWaits = map[string]*workerFeedWait{}
		}
		w.feedWaits[runID] = wait
		request := ChoreographyEventWaitRequest{ChoreographyEventRequest: ChoreographyEventRequest{
			ChoreographyRunBinding: run.binding, Node: w.Node, Cursor: wait.cursor,
			MaxEvents: compiledEventPageSize}, WaitMilliseconds: choreographyEventWaitMaximum.Milliseconds()}
		go w.holdFeedWait(waitCtx, feedWaitStart{wait: wait, client: client, channel: run.channel, request: request})
	}
}

// stopFeedWaits ends every held event request and waits for their
// goroutines, when the poll loop ends.
func (w *Worker) stopFeedWaits() {
	for runID, wait := range w.feedWaits {
		wait.stop()
		delete(w.feedWaits, runID)
	}
}

type feedWaitStart struct {
	wait    *workerFeedWait
	client  workerEventWaitx
	channel *workerReturnChannel
	request ChoreographyEventWaitRequest
}

// holdFeedWait asks again each time a held request ends with nothing new,
// and wakes the poll goroutine once the feed has moved past the cursor. A
// failed request ends the loop without a wake: the poll rhythm then polls at
// the shortest interval and the next tick starts a new loop, so a first node
// that keeps failing is asked no more often than it is polled.
func (w *Worker) holdFeedWait(ctx context.Context, start feedWaitStart) {
	wait := start.wait
	defer close(wait.ended)
	defer wait.isDone.Store(true)
	if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug("waiting for the run's next signed event to offer this node a task",
			logger.Str("run", start.request.Run),
			logger.Uint64("cursor", start.request.Cursor.Sequence))
	}
	for ctx.Err() == nil {
		asked := time.Now()
		page, err := start.client.WaitEvents(ctx, start.request)
		if errors.Is(err, ErrChoreographyEventWaitUnsupported) {
			start.channel.isEventWaitUnsupported.Store(true)
			wait.isAnswering.Store(false)
			if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
				outputLog.Debug("the first node does not hold event requests; the feed is polled",
					logger.Str("run", start.request.Run))
			}
			w.notifyPoll()
			return
		}
		if err != nil {
			wait.isAnswering.Store(false)
			if ctx.Err() == nil {
				if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
					outputLog.Debug("a held event request failed; the feed is polled",
						logger.Err(err),
						logger.Str("run", start.request.Run))
				}
			}
			return
		}
		if page.Head.Sequence > start.request.Cursor.Sequence {
			wait.isAnswering.Store(true)
			w.notifyFeed()
			return
		}
		if time.Since(asked) < workerFeedWaitHeldMinimum {
			// Answered at once with nothing new: this first node is not
			// holding requests now (it holds as many as it may, or cannot
			// wake on events). Asking again at once would spin, so the node
			// polls at its shortest interval, and the next poll asks again.
			wait.isAnswering.Store(false)
			if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
				outputLog.Debug("the first node answered a held event request at once; the feed is polled",
					logger.Str("run", start.request.Run))
			}
			return
		}
		wait.isAnswering.Store(true)
	}
}

// isFeedWaitAnswering reports whether every run this node awaits work from
// has a held event request that the first node answers, so a new event
// wakes the node without a poll.
func (w *Worker) isFeedWaitAnswering() bool {
	for runID, run := range w.compiledRuns {
		if !w.isRunAwaitingWork(run) {
			continue
		}
		wait := w.feedWaits[runID]
		if wait == nil || wait.isDone.Load() || !wait.isAnswering.Load() {
			return false
		}
	}
	return true
}
