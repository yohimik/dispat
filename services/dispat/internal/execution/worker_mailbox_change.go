// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"time"

	"github.com/rs/zerolog"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/kit/pkg/logger"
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
	// A wake that found nothing for this node doubles the check period,
	// so a node on a mailbox that other runs keep moving converges to its
	// poll rhythm after a handful of futile polls. The first few futile
	// wakes are free: the first node publishes a run in a burst of four
	// ref transactions before the one that names the node's work, and
	// backing off inside that burst would delay the run. The count is
	// bounded well past the point where the period reaches any poll
	// interval.
	workerChangeBackoffFactor       = 2
	workerFreeFutileChangeWakes     = 4
	workerMaximumChangeBackoffSteps = workerFreeFutileChangeWakes + 16
	workerNoChangeBackoffSteps      = 0

	workerChangeCheckEnabledMessage  = "the mailbox is local: idle polls check for a change without a process"
	workerChangeCheckDisabledMessage = "the mailbox is not stamped: polls keep their own rhythm"
	workerChangeSeenMessage          = "the mailbox changed: polling it now"
	workerChangeWaitMessage          = "waiting for the mailbox to change or the next poll"
	workerChangeBackoffMessage       = "a mailbox change brought nothing for this node: past the free wakes the check period doubles"
	workerChangeResetMessage         = "the node had something to do or a shorter poll period began: the check period resets"
	workerChangeRhythmMessage        = "the check period reached the poll period: the poll rhythm alone decides"
	workerChangeBackoffLogField      = "backoffSteps"
	workerChangeIntervalLogField     = "checkInterval"
	workerPollIntervalLogField       = "interval"
	workerChangeReasonLogField       = "reason"
	// workerChangeStampedForgetAfter is how long a mailbox has to stay
	// stamped before the states reported earlier are forgotten, so a reason
	// that comes back after it is said at its level again.
	workerChangeStampedForgetAfter = 10 * time.Minute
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
// without starting a process, and answers false with why when it cannot.
type mailboxChangeStampx interface {
	ResolveChangeStamp(ctx context.Context) (gitx.RefChangeStamp, gitx.RefChangeStampReason, bool)
}

// ResolveChangeStamp stamps the mailbox's branches when the mailbox is a
// repository this process reads in place.
func (m *GitMailbox) ResolveChangeStamp(ctx context.Context) (gitx.RefChangeStamp, gitx.RefChangeStampReason, bool) {
	if m.plumbing == nil {
		return 0, gitx.RefChangeStampTransportReason, false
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
	// be stamped is checked again only after the next poll. reason is why it
	// could not, and isCaptured whether a stamp was asked for yet.
	isStamped  bool
	reason     gitx.RefChangeStampReason
	isCaptured bool
	// reportedStates are the states, a reason or the empty one of a stamped
	// mailbox, already logged at their level; a state entered again is
	// logged at trace. The states are few and fixed, so the set needs no
	// bound. They are forgotten once the mailbox stayed stamped from
	// stampedSince for workerChangeStampedForgetAfter.
	reportedStates map[string]bool
	stampedSince   time.Time
	now            func() time.Time
	// isWokenByChange is whether the poll under way was started by a change
	// check, which settle then judges.
	isWokenByChange bool
	// backoffSteps is how many futile wakes this node had since it last had
	// something to do; past the free ones each doubles the check period.
	// lastPollInterval tells a new, shorter poll period, which also resets
	// it.
	backoffSteps     int
	lastPollInterval time.Duration
	// isAtRhythm is whether the check period reached the poll period and
	// the watch says so, once, until the period resets.
	isAtRhythm bool
	log        zerolog.Logger
}

func newWorkerChangeWatch(mailbox mailboxx, log zerolog.Logger) *workerChangeWatch {
	source, isStampable := mailbox.(mailboxChangeStampx)
	if !isStampable {
		return &workerChangeWatch{log: log, now: time.Now}
	}
	timer := time.NewTimer(workerMaximumChangeCheckInterval)
	timer.Stop()
	return &workerChangeWatch{source: source, timer: timer, log: log, now: time.Now}
}

// capture takes the baseline a poll is about to read. It is taken before the
// poll, so a change that lands while the poll runs differs from it and wakes
// the next check rather than waiting for the next poll.
func (w *workerChangeWatch) capture(ctx context.Context) {
	if w.source == nil {
		return
	}
	stamp, reason, isStamped := w.source.ResolveChangeStamp(ctx)
	if !w.isCaptured || isStamped != w.isStamped || reason != w.reason {
		w.forgetLongStamped(isStamped)
		w.reportState(reason, isStamped)
	}
	w.baseline, w.reason, w.isStamped, w.isCaptured = stamp, reason, isStamped, true
}

// forgetLongStamped notes when the mailbox becomes stamped, and forgets the
// states reported once it leaves a stamp it kept for
// workerChangeStampedForgetAfter: a reason that comes back after so long is
// news again, not the same flapping state.
func (w *workerChangeWatch) forgetLongStamped(isStamped bool) {
	now := w.now()
	if isStamped {
		w.stampedSince = now
		return
	}
	if !w.stampedSince.IsZero() && now.Sub(w.stampedSince) >= workerChangeStampedForgetAfter {
		w.reportedStates = nil
	}
	w.stampedSince = time.Time{}
}

// reportState logs a new state of the watch. A stamped mailbox and a remote
// one are debug lines; a mailbox read in place that cannot be stamped, for
// a reason its operator can remove, is a warning. Each state is logged at
// its level the first time and at trace when the watch enters it again.
func (w *workerChangeWatch) reportState(reason gitx.RefChangeStampReason, isStamped bool) {
	level := logger.LevelDebug
	if !isStamped && reason.IsInPlace {
		level = logger.LevelWarn
	}
	if w.reportedStates[reason.Text] {
		level = logger.LevelTrace
	}
	if w.reportedStates == nil {
		w.reportedStates = make(map[string]bool)
	}
	w.reportedStates[reason.Text] = true
	if isStamped {
		if outputLog := executionLogger(w.log, level); outputLog.IsEnabled(level) {
			outputLog.Log(level, workerChangeCheckEnabledMessage)
		}
		return
	}
	if outputLog := executionLogger(w.log, level); outputLog.IsEnabled(level) {
		outputLog.Log(level, workerChangeCheckDisabledMessage, logger.Str(ChoreographyReasonLogField, reason.Text))
	}
}

// settle judges the poll that just ran: progress resets the backoff, and a
// poll a change check started that brought this node nothing doubles the
// check period.
func (w *workerChangeWatch) settle(isProgress bool) {
	isWokenByChange := w.isWokenByChange
	w.isWokenByChange = false
	switch {
	case isProgress:
		w.resetBackoff()
	case isWokenByChange && w.backoffSteps < workerMaximumChangeBackoffSteps:
		w.backoffSteps++
		if outputLog := executionLogger(w.log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
			outputLog.Trace(workerChangeBackoffMessage,
				logger.Int(workerChangeBackoffLogField, w.backoffSteps))
		}
	}
}

// resetBackoff resets the check period: a debug line when the watch leaves
// the poll rhythm, which is why the node had noticed changes late, and a
// trace line otherwise.
func (w *workerChangeWatch) resetBackoff() {
	if w.backoffSteps == workerNoChangeBackoffSteps {
		return
	}
	w.backoffSteps = workerNoChangeBackoffSteps
	level := logger.LevelTrace
	if w.isAtRhythm {
		level = logger.LevelDebug
	}
	w.isAtRhythm = false
	if outputLog := executionLogger(w.log, level); outputLog.IsEnabled(level) {
		outputLog.Log(level, workerChangeResetMessage)
	}
}

// arm starts the checks of one poll period and answers their channel, or nil
// when the mailbox is not stamped or the backed-off check period has reached
// the poll period; a select never receives from nil.
func (w *workerChangeWatch) arm(pollInterval time.Duration) <-chan time.Time {
	if pollInterval < w.lastPollInterval {
		w.resetBackoff()
	}
	w.lastPollInterval = pollInterval
	if w.source == nil || !w.isStamped {
		return nil
	}
	w.interval = resolveChangeCheckInterval(pollInterval)
	for step := workerFreeFutileChangeWakes; step < w.backoffSteps && w.interval < pollInterval; step++ {
		w.interval *= workerChangeBackoffFactor
	}
	if w.interval >= pollInterval {
		// Reaching the rhythm is a decision, said once; every poll period
		// spent there after it is a trace line.
		level := logger.LevelTrace
		if !w.isAtRhythm {
			level = logger.LevelDebug
		}
		w.isAtRhythm = true
		if outputLog := executionLogger(w.log, level); outputLog.IsEnabled(level) {
			outputLog.Log(level, workerChangeRhythmMessage, logger.Duration(workerPollIntervalLogField, pollInterval), logger.Int(workerChangeBackoffLogField, w.backoffSteps))
		}
		return nil
	}
	if outputLog := executionLogger(w.log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
		outputLog.Trace(workerChangeWaitMessage,
			logger.Duration(workerChangeIntervalLogField, w.interval),
			logger.Duration(workerPollIntervalLogField, pollInterval))
	}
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
	stamp, _, isStamped := w.source.ResolveChangeStamp(ctx)
	if isStamped && stamp == w.baseline {
		return false
	}
	if outputLog := executionLogger(w.log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
		outputLog.Trace(workerChangeSeenMessage)
	}
	w.isWokenByChange = true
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
