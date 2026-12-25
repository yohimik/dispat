// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"context"
	"sync"
	"time"

	"github.com/yohimik/kit/pkg/clock"
)

// firstNodeTurns keeps a first node's publications and records behind its
// own build-budget frames that became ready before them. Both take a slot of
// the node, but from different budgets, so nothing else orders them: a
// provider's publication that became ready while its consumers' version
// frames still waited for the slot took it first and held it through its
// hooks, and the consumers' builds, which those frames release to the other
// nodes, waited for the whole publication. A turn is given once every
// earlier frame has claimed its slot or ended, so the node's capacity is never
// left idle by the wait.
type firstNodeTurns struct {
	mu sync.Mutex
	// waiting are the frames that are ready and have neither claimed nor
	// ended, with the time they became ready.
	waiting map[task]time.Time
	// known are the frames ever seen ready, so that a frame asked about
	// again after its claim is not waited for a second time.
	known map[task]bool
	// readyAt is when each publication or record became ready.
	readyAt map[task]time.Time
	// changed is closed and replaced whenever a frame leaves waiting.
	changed chan struct{}
	// clk reads when a frame became ready.
	clk clock.Schedulerx
}

func newFirstNodeTurns(clk clock.Schedulerx) *firstNodeTurns {
	return &firstNodeTurns{waiting: make(map[task]time.Time), known: make(map[task]bool),
		readyAt: make(map[task]time.Time), changed: make(chan struct{}), clk: clk}
}

// frameReady records that a first node frame became ready, the first time it
// is asked about.
func (q *firstNodeTurns) frameReady(t task) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.known[t] {
		return
	}
	q.known[t] = true
	q.waiting[t] = q.clk.Now()
}

// publicationReady records when a publication or record of the first node
// became ready, the first time it is asked about.
func (q *firstNodeTurns) publicationReady(t task) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if _, isKnown := q.readyAt[t]; !isKnown {
		q.readyAt[t] = q.clk.Now()
	}
}

// frameClaimed records that a frame claimed its slot or ended without one.
// Nil-safe, and a frame told twice is told once.
func (q *firstNodeTurns) frameClaimed(t task) {
	if q == nil {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if _, isWaiting := q.waiting[t]; !isWaiting {
		return
	}
	delete(q.waiting, t)
	close(q.changed)
	q.changed = make(chan struct{})
}

// awaitTurn returns once no frame that became ready before t still waits, or
// once the run's tasks stop: a stopped task goes on to record its stop.
//
// The wait cannot deadlock. Every frame it waits for was pushed to the
// drain's ready queue, and the drain starts every queued task unless the
// run's tasks stop, which ends the wait too. A frame takes a slot of the
// first node's build budget and a publication or record one of the publish
// budget, so a waiting publication holds nothing a frame needs to start. A
// frame leaves the wait when its first-only claim is written or its run
// ends, and nothing it runs before that waits for a publication that became
// ready after it: a frame that reads a publication's outcome is that
// publication's successor in the graph, so it was not ready before it.
func (q *firstNodeTurns) awaitTurn(ctx context.Context, t task) {
	for {
		q.mu.Lock()
		changed, isEarlierWaiting := q.changed, q.isEarlierFrameWaiting(t)
		q.mu.Unlock()
		if !isEarlierWaiting {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-changed:
		}
	}
}

// isEarlierFrameWaiting reports whether a frame that became ready before t
// still waits. The caller holds mu.
func (q *firstNodeTurns) isEarlierFrameWaiting(t task) bool {
	readyAt, isKnown := q.readyAt[t]
	if !isKnown {
		return false
	}
	for _, frameReadyAt := range q.waiting {
		if frameReadyAt.Before(readyAt) {
			return true
		}
	}
	return false
}
