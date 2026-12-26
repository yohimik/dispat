// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/yohimik/kit/pkg/clock"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	undecidedDecisionErrorFormat = "execution: no decision on task %q could be stored for %s after the first failure " +
		"(node %q, store %s): %v"
	decisionWaitOpenedLogMessage = "a decision on a task could not be stored; " +
		"the run stops if none is stored within execution.timeouts.decision"
	decisionWaitRepeatedLogMessage = "a decision on a task still could not be stored"
	decisionWaitClosedLogMessage   = "a decision on the task was stored; its wait ends"
	decisionWaitDisarmedLogMessage = "the run stopped admitting claims; the decision bound no longer applies"
	undecidedDecisionLogMessage    = "no decision on a task could be stored within execution.timeouts.decision; " +
		"the run stops"
	decisionWaitStoreLogField    = "store"
	decisionWaitWaitedLogField   = "waited"
	decisionWaitBoundLogField    = "decisionTimeout"
	decisionWaitFailuresLogField = "failures"
	decisionWaitOpenLogField     = "openWaits"
	// decisionWaitUnbounded is a broker built without the setting or a clock:
	// no wait is kept.
	decisionWaitUnbounded = time.Duration(0)
	// decisionWaitSoonest is the shortest a timer is armed for: a scheduler
	// may run a callback due now before AfterFunc returns, under the waits'
	// own lock, which the callback takes.
	decisionWaitSoonest  = time.Nanosecond
	decisionWaitNoneOpen = 0
	decisionWaitFirst    = 1
)

// undecidedDecisionError is the stop of a run in which the first node could
// not store any decision for one task within execution.timeouts.decision of
// its first failure to. It is the run's fault, as unstoredClaimDecisionError
// is, and wraps the latest failure.
type undecidedDecisionError struct {
	task   string
	node   string
	store  string
	waited time.Duration
	cause  error
}

func (e *undecidedDecisionError) Error() string {
	return fmt.Sprintf(undecidedDecisionErrorFormat, e.task, e.waited, e.node, e.store, e.cause)
}

func (e *undecidedDecisionError) Unwrap() error { return e.cause }

// isUndecidedDecisionStop reports whether err is the stop of a run whose
// decision on a task could not be stored within the bound.
func isUndecidedDecisionStop(err error) bool {
	var stop *undecidedDecisionError
	return errors.As(err, &stop)
}

// isRunEndingDecisionStop reports whether err is either stop of a run that
// could not store a decision: a store that refused one twice, or no decision
// stored within the bound. A proposal answered with it is not one its node
// settles by submitting again.
func isRunEndingDecisionStop(err error) bool {
	return isUnstoredClaimDecisionStop(err) || isUndecidedDecisionStop(err)
}

// decisionFailure is one failed read or write of the first node's store or of
// the coordination repository while it decided a proposal: the context the
// operation ran under, the task and node of the proposal, and the error.
type decisionFailure struct {
	ctx  context.Context
	task string
	node string
	err  error
}

// isDecisionStoreFailure reports whether a failure while deciding a proposal
// is one of the store or of the coordination repository, which opens or
// extends the task's wait. The operation's context is read first: a context
// its requester cancelled (a node that went away, the first node's own
// shutdown) kills the git process it ran, whatever error that leaves, and
// says nothing about the store; a deadline counts only when a store operation
// was running when it passed (a git process the deadline killed), not when it
// passed before the store was touched. Every answer the protocol defines, and
// every failure that already ends or stops the run, is not one.
func isDecisionStoreFailure(ctx context.Context, err error) bool {
	if err == nil || isDecisionAnswerNotStoreFailure(err) {
		return false
	}
	switch ctxErr := ctx.Err(); {
	case errors.Is(ctxErr, context.Canceled):
		return false
	case ctxErr != nil:
		return isStoreOperationFailure(err)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	return gitx.IsObjectStoreRefusal(err) || isStoreOperationFailure(err) || isStoreFileFailure(err) ||
		errors.Is(err, gitx.ErrRemoteRefused)
}

// isDecisionAnswerNotStoreFailure reports whether err is an answer that is not
// a failure of the store: a stop of the run, a fatal input binding, an
// outcome the run already ends on, or a race lost to another ref update.
func isDecisionAnswerNotStoreFailure(err error) bool {
	return isRunEndingDecisionStop(err) || errors.Is(err, ErrChoreographyBindingFatal) ||
		errors.Is(err, gitx.ErrPushUnknown) || errors.Is(err, errChoreographyAtomicUnresolved) ||
		errors.Is(err, errChoreographyAtomicRefused) || errors.Is(err, gitx.ErrLeaseRejected) ||
		errors.Is(err, gitx.ErrRejected)
}

// isStoreOperationFailure reports whether err carries a git process that ran
// and failed or was killed: a listing, a fetch, an object write or a push.
func isStoreOperationFailure(err error) bool {
	var exitErr *exec.ExitError
	return errors.As(err, &exitErr)
}

// isStoreFileFailure reports whether err is a file the first node could not
// read or write.
func isStoreFileFailure(err error) bool {
	var pathErr *fs.PathError
	var syscallErr *os.SyscallError
	var errno syscall.Errno
	return errors.As(err, &pathErr) || errors.As(err, &syscallErr) || errors.As(err, &errno)
}

// decisionWaits are the tasks whose decision the first node failed to store,
// each from its first failure until any decision for the task is stored. One
// timer is armed for the oldest; it ends the run at the bound. The healthy
// path reads only open. mu is never held while the broker's mutex is taken.
type decisionWaits struct {
	open   atomic.Int32
	mu     sync.Mutex
	bound  time.Duration
	clock  clock.Schedulerx
	byTask map[string]*decisionWait
	timer  decisionWaitTimer
	armed  uint64
	ended  bool
	expire func(generation uint64)
}

// decisionWaitTimer is the one timer of the waits, as the scheduler arms it.
type decisionWaitTimer interface {
	Stop() bool
}

// decisionWait is one task's wait: its first failure and its latest.
type decisionWait struct {
	since    time.Time
	node     string
	cause    error
	failures int
}

// decisionWaitExpiry is the oldest wait taken by the timer that ended it.
type decisionWaitExpiry struct {
	task string
	wait decisionWait
}

// init gives the waits their bound, clock and expiry. Without a clock or a
// positive bound no wait is kept: the zero value of decisionWaits, as a
// broker built without the setting has, keeps none either.
func (w *decisionWaits) init(bound time.Duration, scheduler clock.Schedulerx, expire func(uint64)) {
	w.bound, w.clock, w.expire = bound, scheduler, expire
	w.byTask = make(map[string]*decisionWait)
}

// isKeptLocked reports whether the waits are bounded and the run still admits
// claims.
func (w *decisionWaits) isKeptLocked() bool {
	return !w.ended && w.clock != nil && w.bound > decisionWaitUnbounded
}

// settleOpen ends task's wait, when it has one.
func (w *decisionWaits) settleOpen(task string) (decisionWait, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	wait, isOpen := w.byTask[task]
	if !isOpen {
		return decisionWait{}, false
	}
	delete(w.byTask, task)
	w.open.Add(-decisionWaitFirst)
	w.rearmLocked()
	return *wait, true
}

// fail records a failure for task by node, and answers whether it opened the
// task's wait and the wait as it stands.
func (w *decisionWaits) fail(task, node string, cause error) (decisionWait, bool, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.isKeptLocked() {
		return decisionWait{}, false, false
	}
	wait, isOpen := w.byTask[task]
	if isOpen {
		wait.node, wait.cause = node, cause
		wait.failures++
		return *wait, false, true
	}
	wait = &decisionWait{since: w.clock.Now(), node: node, cause: cause, failures: decisionWaitFirst}
	w.byTask[task] = wait
	w.open.Add(decisionWaitFirst)
	if w.timer == nil {
		w.armLocked(w.bound)
	}
	return *wait, true, true
}

// armLocked arms the one timer for the oldest wait, due after remaining.
func (w *decisionWaits) armLocked(remaining time.Duration) {
	w.armed++
	generation := w.armed
	w.timer = w.clock.AfterFunc(max(remaining, decisionWaitSoonest), func() { w.expire(generation) })
}

// rearmLocked arms the timer for the oldest wait left, or stops it when none
// is.
func (w *decisionWaits) rearmLocked() {
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
		w.armed++
	}
	_, oldest, isAny := w.oldestLocked()
	if !isAny {
		return
	}
	w.armLocked(oldest.since.Add(w.bound).Sub(w.clock.Now()))
}

// oldestLocked is the wait with the earliest first failure.
func (w *decisionWaits) oldestLocked() (string, *decisionWait, bool) {
	var task string
	var oldest *decisionWait
	for name, wait := range w.byTask {
		if oldest == nil || wait.since.Before(oldest.since) {
			task, oldest = name, wait
		}
	}
	return task, oldest, oldest != nil
}

// takeExpired ends every wait when the timer of generation is the armed one
// and the oldest wait has reached the bound, and answers that wait. A timer
// that lost a race with a close or a disarm takes nothing.
func (w *decisionWaits) takeExpired(generation uint64) (decisionWaitExpiry, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.isKeptLocked() || generation != w.armed {
		return decisionWaitExpiry{}, false
	}
	task, oldest, isAny := w.oldestLocked()
	if !isAny {
		return decisionWaitExpiry{}, false
	}
	if remaining := oldest.since.Add(w.bound).Sub(w.clock.Now()); remaining > decisionWaitUnbounded {
		w.armLocked(remaining)
		return decisionWaitExpiry{}, false
	}
	expired := decisionWaitExpiry{task: task, wait: *oldest}
	w.endLocked()
	return expired, true
}

// disarm ends every wait and opens none from now on: the run stopped
// admitting claims. It answers how many waits were open.
func (w *decisionWaits) disarm() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	open := len(w.byTask)
	w.endLocked()
	return open
}

func (w *decisionWaits) endLocked() {
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	w.armed++
	w.ended = true
	clear(w.byTask)
	w.open.Store(decisionWaitNoneOpen)
}

// waited is how long wait has lasted.
func (w *decisionWaits) waited(wait decisionWait) time.Duration {
	if w.clock == nil {
		return decisionWaitUnbounded
	}
	return w.clock.Since(wait.since)
}

// noteDecisionFailure opens or extends the wait of the failure's task when
// the failure is one of the store or of the coordination repository
// (isDecisionStoreFailure), for a task of the run's graph. The first failure
// of a wait is warned of, unless the store refused the write, which the
// definitive stop has already warned of; every later one is logged at debug.
func (b *FirstNodeBroker) noteDecisionFailure(failure decisionFailure) {
	if b.tasks[failure.task] == nil || !isDecisionStoreFailure(failure.ctx, failure.err) {
		return
	}
	wait, isOpened, isKept := b.decisionWaits.fail(failure.task, failure.node, failure.err)
	if !isKept {
		return
	}
	event := b.log.Debug()
	message := decisionWaitRepeatedLogMessage
	if isOpened {
		message = decisionWaitOpenedLogMessage
		if !gitx.IsObjectStoreRefusal(failure.err) {
			event = b.log.Warn()
		}
	}
	event.Err(failure.err).Str(ChoreographyTaskLogField, failure.task).Str(ChoreographyWorkerLogField, failure.node).
		Str(decisionWaitStoreLogField, b.describeDecisionStore(failure.err)).
		Dur(decisionWaitWaitedLogField, b.decisionWaits.waited(wait)).Int(decisionWaitFailuresLogField, wait.failures).
		Dur(decisionWaitBoundLogField, b.decisionWaits.bound).Msg(message)
}

// settleDecisionWait ends task's wait: a decision for it was stored. With no
// wait open it is one atomic load and a branch.
func (b *FirstNodeBroker) settleDecisionWait(task string) {
	if b.decisionWaits.open.Load() != decisionWaitNoneOpen {
		b.closeDecisionWait(task)
	}
}

// closeDecisionWait is settleDecisionWait when some wait is open: it ends
// task's wait, if it has one, at debug.
func (b *FirstNodeBroker) closeDecisionWait(task string) {
	wait, isClosed := b.decisionWaits.settleOpen(task)
	if !isClosed {
		return
	}
	b.log.Debug().Str(ChoreographyTaskLogField, task).Str(ChoreographyWorkerLogField, wait.node).
		Dur(decisionWaitWaitedLogField, b.decisionWaits.waited(wait)).Int(decisionWaitFailuresLogField, wait.failures).
		Msg(decisionWaitClosedLogMessage)
}

// disarmDecisionWaits ends the bound once the run stops admitting claims:
// from then on the run ends under execution.timeouts.cancel and the close's
// own bound.
func (b *FirstNodeBroker) disarmDecisionWaits() {
	if open := b.decisionWaits.disarm(); open != decisionWaitNoneOpen {
		b.log.Debug().Int(decisionWaitOpenLogField, open).Msg(decisionWaitDisarmedLogMessage)
	}
}

// expireDecisionWait is the timer of the oldest wait. Once that wait has
// lasted the bound, the run ends as it does when the store refuses a claim's
// decision twice (stopOnUnwrittenClaimDecisionLocked), unless it already has
// a fault or stopped admitting claims: one stop, one error.
func (b *FirstNodeBroker) expireDecisionWait(generation uint64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	expired, isExpired := b.decisionWaits.takeExpired(generation)
	if !isExpired || b.fault != nil || b.stopping {
		return
	}
	store := b.describeDecisionStore(expired.wait.cause)
	waited := b.decisionWaits.waited(expired.wait)
	b.fault = &undecidedDecisionError{task: expired.task, node: expired.wait.node, store: store, waited: waited,
		cause: expired.wait.cause}
	b.wakeBudgetWaiters()
	b.log.Error().Err(expired.wait.cause).Str(ChoreographyTaskLogField, expired.task).
		Str(ChoreographyWorkerLogField, expired.wait.node).Str(decisionWaitStoreLogField, store).
		Dur(decisionWaitWaitedLogField, waited).Int(decisionWaitFailuresLogField, expired.wait.failures).
		Dur(decisionWaitBoundLogField, b.decisionWaits.bound).Msg(undecidedDecisionLogMessage)
}

// describeDecisionStore names the store a failure belongs to: the object
// store that refused a write, or else the coordination repository.
func (b *FirstNodeBroker) describeDecisionStore(err error) string {
	if store, _ := describeObjectStoreRefusal(err); store != "" {
		return store
	}
	if named, ok := b.persist.(coordinationStoreNamer); ok {
		return named.coordinationStoreName()
	}
	return ""
}

// coordinationStoreNamer is a persistence that can name its coordination
// repository for a log line.
type coordinationStoreNamer interface {
	coordinationStoreName() string
}

// coordinationStoreName is the coordination repository's address, with any
// credentials it carries removed.
func (g *GitChoreographyPersist) coordinationStoreName() string {
	if g.opts.Mailbox == nil {
		return ""
	}
	return gitx.RedactURL(g.opts.Mailbox.endpoint)
}
