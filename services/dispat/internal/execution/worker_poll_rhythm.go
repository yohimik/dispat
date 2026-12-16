// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import "time"

// workerStartupPollWindow keeps the shortest poll for this long after a node
// starts. A node started beside its run is usually polled before the run's
// probe exists, and backing off then delays the whole run; the window bounds
// the extra reads to a few per start.
const workerStartupPollWindow = 3 * time.Second

// workerPollRhythm decides how long a serving node waits before it polls
// again. An idle node backs off to one poll per maximumPollInterval; a node
// that has just started, has just answered something, or holds an admitted
// run with work it could still be offered polls at the shortest interval,
// because the next ready task of that run is what it is waiting for.
type workerPollRhythm struct {
	startedAt time.Time
}

// workerPollObservation is what one tick found, read at one instant.
type workerPollObservation struct {
	now            time.Time
	current        time.Duration
	isProgress     bool
	isAwaitingWork bool
}

func newWorkerPollRhythm(startedAt time.Time) workerPollRhythm {
	return workerPollRhythm{startedAt: startedAt}
}

// resolveInterval is the wait before the next poll.
func (r workerPollRhythm) resolveInterval(observation workerPollObservation) time.Duration {
	if observation.isAwaitingWork || observation.now.Sub(r.startedAt) < workerStartupPollWindow {
		return minimumPollInterval
	}
	return resolvePollInterval(observation.current, observation.isProgress)
}

// isAwaitingWork reports whether this node has a free slot and holds an
// admitted run that may still offer it a task: then the node polls at the
// shortest interval instead of backing off, unless a held event request
// already wakes it on the next event (see isFeedWaitAnswering).
func (w *Worker) isAwaitingWork() bool {
	for _, run := range w.compiledRuns {
		if w.isRunAwaitingWork(run) {
			return true
		}
	}
	return false
}

// isRunAwaitingWork reports whether one run may still offer this node a
// task it has a free slot for. A run whose signed feed the last poll could
// not read does not count, so a first node that has gone away costs the idle
// rhythm and no more.
func (w *Worker) isRunAwaitingWork(run *workerCompiledRun) bool {
	if w.slots == nil || len(w.slots) >= cap(w.slots) || run.joining ||
		run.membershipEpoch == compiledMissingIdentity || !run.isFeedReachable {
		return false
	}
	return run.frontier.IsAwaitingWork()
}
