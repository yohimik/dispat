// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"time"

	"github.com/yohimik/kit/pkg/clock"
)

const compiledTaskEventResultBuffer = 1

// compiledTaskEventWait keeps one observer's wait for its next signed task
// event alive across eligibility wakes. A wake only asks the observer to
// reread stop, skip and membership state; restarting the wait as well would
// make every observer reread the ledger tip on every capacity release, which
// costs a remote read per observer per release once a sweep observes every
// package of its graph.
type compiledTaskEventWait struct {
	read     func(context.Context, ChoreographyEventCursor) (ChoreographyEvent, ChoreographyEventCursor, error)
	pending  chan compiledTaskEventResult
	ctx      context.Context
	cancel   context.CancelFunc
	parent   context.Context
	deadline time.Time
	cursor   ChoreographyEventCursor
}

type compiledTaskEventResult struct {
	event    ChoreographyEvent
	cursor   ChoreographyEventCursor
	err      error
	timedOut bool
}

// compiledTaskEventAwait names the one wait an observer iteration wants:
// the next event after Cursor under Parent, bounded by Deadline when it is
// set, or the next eligibility Wake, whichever comes first.
type compiledTaskEventAwait struct {
	Parent   context.Context
	Deadline time.Time
	Cursor   ChoreographyEventCursor
	Wake     <-chan struct{}
	Recheck  <-chan time.Time
	Clock    clock.Schedulerx
}

func newCompiledTaskEventWait(read func(context.Context, ChoreographyEventCursor) (ChoreographyEvent,
	ChoreographyEventCursor, error)) *compiledTaskEventWait {
	return &compiledTaskEventWait{read: read}
}

// await returns the next event, or reports a wake and leaves the same wait
// running for the next iteration that asks for it unchanged.
func (w *compiledTaskEventWait) await(request compiledTaskEventAwait) (compiledTaskEventResult, bool) {
	if w.pending == nil || w.parent != request.Parent || !w.deadline.Equal(request.Deadline) ||
		w.cursor != request.Cursor {
		w.stop()
		w.start(request)
	}
	select {
	case got := <-w.pending:
		got.timedOut = w.ctx.Err() == context.DeadlineExceeded
		w.cancel()
		w.pending = nil
		return got, false
	case <-request.Wake:
		return compiledTaskEventResult{}, true
	case <-request.Recheck:
		return compiledTaskEventResult{}, true
	}
}

func (w *compiledTaskEventWait) start(request compiledTaskEventAwait) {
	w.parent, w.deadline, w.cursor = request.Parent, request.Deadline, request.Cursor
	if request.Deadline.IsZero() {
		w.ctx, w.cancel = context.WithCancel(request.Parent)
	} else if request.Clock != nil {
		w.ctx, w.cancel = request.Clock.WithDeadline(request.Parent, request.Deadline)
	} else {
		w.ctx, w.cancel = context.WithDeadline(request.Parent, request.Deadline)
	}
	pending := make(chan compiledTaskEventResult, compiledTaskEventResultBuffer)
	w.pending = pending
	ctx, cursor := w.ctx, request.Cursor
	go func() {
		event, next, err := w.read(ctx, cursor)
		pending <- compiledTaskEventResult{event: event, cursor: next, err: err}
	}()
}

// stop ends a wait nobody will consume and waits for its reader to return,
// so no observer leaves a goroutine behind it.
func (w *compiledTaskEventWait) stop() {
	if w.pending == nil {
		return
	}
	w.cancel()
	<-w.pending
	w.pending = nil
}

// isCompiledTaskWaitExpired answers, for an iteration that does not wait,
// whether the wait it would have started was already past its deadline.
func isCompiledTaskWaitExpired(parent context.Context, deadline time.Time) bool {
	waitCtx, done := context.WithCancel(parent)
	if !deadline.IsZero() {
		done()
		waitCtx, done = context.WithDeadline(parent, deadline)
	}
	defer done()
	return waitCtx.Err() == context.DeadlineExceeded
}
