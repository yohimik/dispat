// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"sync/atomic"
)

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
		wait.cancel()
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
		wait := &workerFeedWait{cursor: run.frontier.Cursor(), cancel: cancel}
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

// stopFeedWaits ends every held event request, when the poll loop ends.
func (w *Worker) stopFeedWaits() {
	for runID, wait := range w.feedWaits {
		wait.cancel()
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
	defer wait.isDone.Store(true)
	w.Log.Debug().Str("run", start.request.Run).Uint64("cursor", start.request.Cursor.Sequence).
		Msg("waiting for the run's next signed event to offer this node a task")
	for ctx.Err() == nil {
		page, err := start.client.WaitEvents(ctx, start.request)
		if errors.Is(err, ErrChoreographyEventWaitUnsupported) {
			start.channel.isEventWaitUnsupported.Store(true)
			wait.isAnswering.Store(false)
			w.Log.Debug().Str("run", start.request.Run).
				Msg("the first node does not hold event requests; the feed is polled")
			w.notifyPoll()
			return
		}
		if err != nil {
			wait.isAnswering.Store(false)
			if ctx.Err() == nil {
				w.Log.Debug().Err(err).Str("run", start.request.Run).Msg("a held event request failed; the feed is polled")
			}
			return
		}
		wait.isAnswering.Store(true)
		if page.Head.Sequence > start.request.Cursor.Sequence {
			w.notifyPoll()
			return
		}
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
