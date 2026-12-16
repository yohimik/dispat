// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// The held event request. A node that is waiting for its next ready task asks
// the first node to answer when the feed head passes its cursor, instead of
// asking again and again. The answer is the ordinary signed page, so the feed
// stays read-only and cursor-contiguous, and a first node that does not
// serve this path is polled as before.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

const (
	returnEventWaitInvalidMessage = "invalid event wait"
	// returnEventWaitAnswerMargin is how much longer than the wait itself a
	// node gives the first node to answer, for reading the feed and the round
	// trip, before it treats the request as lost.
	returnEventWaitAnswerMargin         = 2 * time.Second
	returnEventWaitNoMilliseconds int64 = 0
)

// ErrChoreographyEventWaitUnsupported is a first node that does not serve
// held event requests; the node polls the feed instead.
var ErrChoreographyEventWaitUnsupported = errors.New("execution: the first node does not hold event requests")

// eventsWait holds a signed event request until the feed head passes its
// cursor, the wait elapses, the listener stops or the request ends, then
// answers the page an event request would get at that moment.
func (h *choreographyReturnHandler) eventsWait(w http.ResponseWriter, r *http.Request) {
	var request ChoreographyEventWaitRequest
	if err := h.readSignedJSON(choreographySignedJSONRead{Request: r, Kind: returnEventsWaitKind, MaxBytes: h.opts.MaxClaimBytes, Out: &request}); err != nil ||
		request.ChoreographyRunBinding != h.opts.Binding || request.Node == returnMissingIdentity ||
		request.MaxEvents < returnMinimumEventPageSize || request.MaxEvents > returnMaximumEventPageSize ||
		request.WaitMilliseconds <= returnEventWaitNoMilliseconds {
		http.Error(w, returnEventWaitInvalidMessage, http.StatusBadRequest)
		return
	}
	wait := min(time.Duration(request.WaitMilliseconds)*time.Millisecond, choreographyEventWaitMaximum)
	if !h.held.tryHold(request.Node) {
		h.opts.Log.Debug().Str("worker", request.Node).
			Msg("a held event request was answered at once: the listener holds as many as it may")
		h.writeEventPage(w, r, request.ChoreographyEventRequest)
		return
	}
	err := h.awaitFeedPast(r.Context(), request.Cursor, wait)
	h.held.release(request.Node)
	if err != nil {
		http.Error(w, returnEventFeedUnavailableMessage, http.StatusServiceUnavailable)
		return
	}
	h.writeEventPage(w, r, request.ChoreographyEventRequest)
}

// awaitFeedPast returns once the feed head is past the cursor or the wait is
// over. It holds no lock while it waits: each look is one ordinary feed read,
// taken after the wake it waits on, so an event appended during the read is
// not missed. A broker or persistence that offers no wake is answered at
// once.
func (h *choreographyReturnHandler) awaitFeedPast(ctx context.Context, cursor ChoreographyEventCursor,
	wait time.Duration) error {
	notifier, ok := h.opts.Broker.(choreographyEventNotifierx)
	if !ok {
		return nil
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		appended := notifier.EventAppended()
		if appended == nil {
			// A persistence without a wake would hold every request for the
			// whole wait and learn of an event only at its end.
			return nil
		}
		page, err := h.opts.Broker.ReadEvents(ctx, cursor, returnMinimumEventPageSize)
		if err != nil {
			return err
		}
		if page.Head.Sequence > cursor.Sequence {
			return nil
		}
		select {
		case <-appended:
		case <-timer.C:
			return nil
		case <-h.opts.Stopping:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// WaitEvents asks the first node for the next page after the cursor and lets
// it hold the request for up to the stated wait. The page is verified exactly
// as a polled one. A first node that does not serve held requests answers
// ErrChoreographyEventWaitUnsupported.
func (c *ChoreographyReturnClient) WaitEvents(ctx context.Context,
	request ChoreographyEventWaitRequest) (ChoreographyEventPage, error) {
	if !c.isEventRequestValid(request.ChoreographyEventRequest) ||
		request.WaitMilliseconds <= returnEventWaitNoMilliseconds ||
		time.Duration(request.WaitMilliseconds)*time.Millisecond > choreographyEventWaitMaximum {
		return ChoreographyEventPage{}, fmt.Errorf(returnEventRequestInvalidError)
	}
	document, err := json.Marshal(request)
	if err != nil {
		return ChoreographyEventPage{}, err
	}
	bounded, cancel := context.WithTimeout(ctx,
		time.Duration(request.WaitMilliseconds)*time.Millisecond+returnEventWaitAnswerMargin)
	defer cancel()
	return c.exchangeEventPage(bounded, choreographyEventExchange{path: returnEventsWaitPath,
		kind: returnEventsWaitKind, document: document, request: request.ChoreographyEventRequest,
		notFound: ErrChoreographyEventWaitUnsupported})
}
