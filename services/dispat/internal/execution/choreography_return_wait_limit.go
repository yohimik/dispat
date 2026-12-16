// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import "sync"

// How many event requests the first node holds at once. A node holds one
// per run it awaits work from, and briefly two while it renews one, so the
// per-node limit is never reached by a node that behaves; the total bounds
// what a misbehaving or very large fleet can make one run's return listener
// keep open. A request over either limit is answered at once with the page
// a plain event request gets, never with an error: a refusal would read as
// a first node out of reach.
const (
	returnEventWaitPerNodeLimit = 2
	returnEventWaitTotalLimit   = 64
)

// returnEventWaitHolds counts the event requests held by one return listener.
type returnEventWaitHolds struct {
	mu     sync.Mutex
	byNode map[string]int
	total  int
}

// tryHold reserves a hold for the node, and reports false when either limit
// is reached.
func (h *returnEventWaitHolds) tryHold(node string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.total >= returnEventWaitTotalLimit || h.byNode[node] >= returnEventWaitPerNodeLimit {
		return false
	}
	if h.byNode == nil {
		h.byNode = map[string]int{}
	}
	h.byNode[node]++
	h.total++
	return true
}

// release gives a hold back.
func (h *returnEventWaitHolds) release(node string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.total--
	h.byNode[node]--
	if h.byNode[node] <= 0 {
		delete(h.byNode, node)
	}
}
