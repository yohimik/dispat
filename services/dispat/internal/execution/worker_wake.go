// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

func (w *Worker) pollNotifications() <-chan struct{} {
	w.pollWakeOnce.Do(w.makeWakeChannels)
	return w.pollWake
}

// feedNotifications are the wakes that need only a run's signed feed read.
func (w *Worker) feedNotifications() <-chan struct{} {
	w.pollWakeOnce.Do(w.makeWakeChannels)
	return w.feedWake
}

func (w *Worker) makeWakeChannels() {
	w.pollWake = make(chan struct{}, 1)
	w.feedWake = make(chan struct{}, 1)
	w.continuationRequests = make(chan *workerContinuationRequest)
}

// notifyPoll wakes the poll goroutine for a full tick, mailbox listing
// included.
func (w *Worker) notifyPoll() {
	w.pollNotifications()
	select {
	case w.pollWake <- struct{}{}:
	default:
	}
}

// notifyFeed wakes the poll goroutine to read the signed feeds of its runs
// and act on them, without listing the mailbox. A listing costs a round trip
// to the mailbox's remote for every wake, while everything a signed event can
// offer this node, a ready task, a refusal or a cancel, arrives in the feed.
func (w *Worker) notifyFeed() {
	w.feedNotifications()
	select {
	case w.feedWake <- struct{}{}:
	default:
	}
}

// requestListing makes the poll goroutine list the mailbox before it waits
// again: a signed event named a branch of this node that only a listing
// shows. It is called on the poll goroutine, while a feed is applied.
func (w *Worker) requestListing() {
	w.isListingDue.Store(true)
}
