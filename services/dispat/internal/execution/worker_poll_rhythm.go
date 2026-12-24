// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"time"
)

// workerStartupPollWindow keeps the shortest poll for this long after a node
// starts. A node started beside its run is usually polled before the run's
// probe exists, and backing off then delays the whole run; the window bounds
// the extra reads to a few per start.
const workerStartupPollWindow = 3 * time.Second

// A node that has no run yet, or that has answered a run's probe and not yet
// seen the run's notice, polls at workerEagerPollInterval for at most
// workerEagerPollWindow. The run's next step is that node noticing what the
// first node just wrote, so a 250 ms poll costs the whole run up to a quarter
// of a second twice per start; the window bounds the extra reads to about
// forty per probe.
const (
	workerEagerPollInterval = 50 * time.Millisecond
	workerEagerPollWindow   = 2 * time.Second
)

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
	// hasRuns is whether the node holds any run's notice.
	hasRuns bool
	// probedAt is when the node last answered a probe of a run whose notice
	// it has not seen yet; zero when there is none.
	probedAt time.Time
}

func newWorkerPollRhythm(startedAt time.Time) workerPollRhythm {
	return workerPollRhythm{startedAt: startedAt}
}

// resolveInterval is the wait before the next poll.
func (r workerPollRhythm) resolveInterval(observation workerPollObservation) time.Duration {
	if r.isAwaitingRun(observation) {
		return workerEagerPollInterval
	}
	if observation.isAwaitingWork || observation.now.Sub(r.startedAt) < workerStartupPollWindow {
		return minimumPollInterval
	}
	return resolvePollInterval(observation.current, observation.isProgress)
}

// isAwaitingRun reports whether the node waits for a run it is about to be
// told of: just after it started with no run, or just after it answered a
// run's probe whose notice it has not read yet.
func (r workerPollRhythm) isAwaitingRun(observation workerPollObservation) bool {
	if !observation.hasRuns && observation.now.Sub(r.startedAt) < workerEagerPollWindow {
		return true
	}
	return !observation.probedAt.IsZero() && observation.now.Sub(observation.probedAt) < workerEagerPollWindow
}

// resolveProbedAt is when this node last answered a probe whose run's notice
// it has not read yet, or zero. Probes older than the eager window are
// forgotten here, so the map holds at most the probes of the last window. A
// plan derived ahead for the run is kept by its own lifetime, not this window
// (see expireInterpretedRunsAhead).
func (w *Worker) resolveProbedAt(now time.Time) time.Time {
	var latest time.Time
	for run, at := range w.probedRuns {
		if now.Sub(at) >= workerEagerPollWindow {
			delete(w.probedRuns, run)
			continue
		}
		if at.After(latest) {
			latest = at
		}
	}
	return latest
}

// recordAnsweredProbe is what a node does once the first node accepted its
// answer to a probe: it waits for the run's notice, and, for a pinned probe,
// starts deriving the run's plan from the bootstrap it verified.
func (w *Worker) recordAnsweredProbe(ctx context.Context, assignment Assignment, bootstrap *RunBootstrap, at time.Time) {
	w.rememberProbedRun(assignment.Run, at)
	if bootstrap != nil {
		w.planInterpretedRunAhead(ctx, assignment.BootstrapOID, *bootstrap)
	}
}

// rememberProbedRun marks a run whose probe this node answered and whose
// notice it is now waiting for.
func (w *Worker) rememberProbedRun(run string, at time.Time) {
	if w.probedRuns == nil {
		w.probedRuns = make(map[string]time.Time)
	}
	w.probedRuns[run] = at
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
