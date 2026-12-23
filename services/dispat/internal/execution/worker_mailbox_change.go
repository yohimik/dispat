// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"time"

	"github.com/rs/zerolog"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// A mailbox that is a repository on this machine can tell whether its
// branches may have moved from the file system alone, with no process. A
// serving node then looks for a change several times per poll period and
// polls as soon as it sees one, which is how a probe or a run reaches it
// within a few milliseconds instead of within a poll period. The full poll
// keeps its own rhythm: a change the stamp misses waits for it, as every
// change waits for it on a remote mailbox.
const (
	// workerChangeChecksPerPoll is how many change checks fit in one poll
	// period of the current rhythm.
	workerChangeChecksPerPoll = 10
	// The check period is bounded below so that the eager 50 ms rhythm
	// checks every 5 ms, and above so that an idle node backed off to one
	// poll per 5 s still notices a probe within a quarter of a second at a
	// cost of four stat passes per second and no process.
	workerMinimumChangeCheckInterval = 5 * time.Millisecond
	workerMaximumChangeCheckInterval = 250 * time.Millisecond

	workerChangeCheckEnabledMessage  = "the mailbox is local: idle polls check for a change without a process"
	workerChangeCheckDisabledMessage = "the mailbox is not stamped: polls keep their own rhythm"
	workerChangeSeenMessage          = "the mailbox changed: polling it now"
	workerChangeWaitMessage          = "waiting for the mailbox to change or the next poll"
	workerChangeIntervalLogField     = "checkInterval"
	workerPollIntervalLogField       = "pollInterval"
)

// isAwaitingDiscovery reports whether this node waits to learn of a probe or
// of a run: it holds no run, or it answered a probe whose run's notice it has
// not read. Only then does a change of a local mailbox wake its poll; a node
// inside a run hears of its work from the run's signed feed, and the branches
// of a busy run move far more often than such a node needs to list them.
func (w *Worker) isAwaitingDiscovery(now time.Time) bool {
	return len(w.compiledRuns) == workerRuntimeNoActiveWork || !w.resolveProbedAt(now).IsZero()
}

// mailboxChangeStampx is a mailbox that can stamp the state of its branches
// without starting a process, and answers false when it cannot.
type mailboxChangeStampx interface {
	ResolveChangeStamp(ctx context.Context) (gitx.RefChangeStamp, bool)
}

// ResolveChangeStamp stamps the mailbox's branches when the mailbox is a
// repository this process reads in place.
func (m *GitMailbox) ResolveChangeStamp(ctx context.Context) (gitx.RefChangeStamp, bool) {
	if m.plumbing == nil {
		return 0, false
	}
	return m.plumbing.ResolveRemoteRefStamp(ctx, m.endpoint)
}

// workerChangeWatch compares the mailbox's stamp with the one taken before
// the last poll. Only the poll goroutine uses it.
type workerChangeWatch struct {
	source   mailboxChangeStampx
	timer    *time.Timer
	interval time.Duration
	baseline gitx.RefChangeStamp
	// isStamped is whether the baseline was taken; a mailbox that could not
	// be stamped is checked again only after the next poll.
	isStamped bool
	// isReported keeps the enabled or disabled line to one per change of
	// state.
	isReported bool
	log        zerolog.Logger
}

func newWorkerChangeWatch(mailbox mailboxx, log zerolog.Logger) *workerChangeWatch {
	source, isStampable := mailbox.(mailboxChangeStampx)
	if !isStampable {
		return &workerChangeWatch{log: log}
	}
	timer := time.NewTimer(workerMaximumChangeCheckInterval)
	timer.Stop()
	return &workerChangeWatch{source: source, timer: timer, log: log}
}

// capture takes the baseline a poll is about to read. It is taken before the
// poll, so a change that lands while the poll runs differs from it and wakes
// the next check rather than waiting for the next poll.
func (w *workerChangeWatch) capture(ctx context.Context) {
	if w.source == nil {
		return
	}
	stamp, isStamped := w.source.ResolveChangeStamp(ctx)
	if isStamped != w.isStamped || !w.isReported {
		message := workerChangeCheckDisabledMessage
		if isStamped {
			message = workerChangeCheckEnabledMessage
		}
		w.log.Debug().Msg(message)
		w.isReported = true
	}
	w.baseline, w.isStamped = stamp, isStamped
}

// arm starts the checks of one poll period and answers their channel, or nil
// when the mailbox is not stamped, which a select never receives from.
func (w *workerChangeWatch) arm(pollInterval time.Duration) <-chan time.Time {
	if w.source == nil || !w.isStamped {
		return nil
	}
	w.interval = resolveChangeCheckInterval(pollInterval)
	w.log.Trace().Dur(workerChangeIntervalLogField, w.interval).Dur(workerPollIntervalLogField, pollInterval).
		Msg(workerChangeWaitMessage)
	return w.rearm()
}

// rearm waits for the next check of the same poll period.
func (w *workerChangeWatch) rearm() <-chan time.Time {
	w.timer.Reset(w.interval)
	return w.timer.C
}

// isChanged reports whether the mailbox's stamp differs from the baseline. A
// mailbox that can no longer be stamped counts as changed, so the poll that
// follows decides.
func (w *workerChangeWatch) isChanged(ctx context.Context) bool {
	stamp, isStamped := w.source.ResolveChangeStamp(ctx)
	if isStamped && stamp == w.baseline {
		return false
	}
	w.log.Trace().Msg(workerChangeSeenMessage)
	return true
}

func (w *workerChangeWatch) stop() {
	if w.timer != nil {
		w.timer.Stop()
	}
}

// resolveChangeCheckInterval is the period of change checks for a poll
// period: a tenth of it, within the bounds above.
func resolveChangeCheckInterval(pollInterval time.Duration) time.Duration {
	return min(max(pollInterval/workerChangeChecksPerPoll, workerMinimumChangeCheckInterval),
		workerMaximumChangeCheckInterval)
}
