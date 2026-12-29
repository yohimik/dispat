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
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/yohimik/kit/pkg/clock"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	undecidedDecisionErrorFormat = "execution: no decision on task %q could be stored for %s after the first failure " +
		"(node %q, store %s): %v"
	decisionWaitOpenedLogMessage = "a decision on a task could not be stored; " +
		"the run stops if none is stored within execution.timeouts.decision"
	decisionWaitRepeatedLogMessage = "a decision on a task still could not be stored"
	decisionWaitClosedLogMessage   = "a decision on the task was stored; its wait ends"
	decisionWaitPartialLogMessage  = "a stored decision resolved part of the wait"
	decisionWaitDisarmedLogMessage = "the run stopped admitting claims; the decision bound no longer applies"
	undecidedDecisionLogMessage    = "no decision on a task could be stored within execution.timeouts.decision; " +
		"the run stops"
	decisionWaitStoreLogField    = "store"
	decisionWaitKindLogField     = "decisionKind"
	decisionWaitWaitedLogField   = "waited"
	decisionWaitBoundLogField    = "decisionTimeout"
	decisionWaitFailuresLogField = "failures"
	decisionWaitOpenLogField     = "openWaits"

	decisionWaitDependencyClosedMessage  = "a signed task dependency made the proposal stale and ended its wait"
	decisionWaitDependencyPartialMessage = "a signed task dependency made a waiting proposal stale"

	decisionWaitStopRefusalMessage = "admission stop was refused; the decision wait remains open"
	decisionWaitCauseLogField      = "decisionError"

	// decisionWaitUnbounded is a broker built without the setting or a clock:
	// no wait is kept.
	decisionWaitUnbounded = time.Duration(0)
	// decisionWaitSoonest is the shortest a timer is armed for: a scheduler
	// may run a callback due now before AfterFunc returns, under the waits'
	// own lock, which the callback takes.
	decisionWaitSoonest      = time.Nanosecond
	decisionWaitNoneOpen     = 0
	decisionWaitFirst        = 1
	decisionWaitHeadIndex    = 0
	decisionWaitMissingIndex = -1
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
// could not store a decision: refusals of one Claim through the 30-second
// span, or no decision stored within the bound. The node stops resubmitting
// a proposal answered with either stop.
func isRunEndingDecisionStop(err error) bool {
	return isUnstoredClaimDecisionStop(err) || isUndecidedDecisionStop(err)
}

type decisionWaitKind string

const (
	decisionWaitKindClaim        decisionWaitKind = "claim"
	decisionWaitKindContinuation decisionWaitKind = "continuation claim"
	decisionWaitKindResult       decisionWaitKind = "result"
)

type decisionWaitKey struct {
	task string
	kind decisionWaitKind
}

type decisionFailure struct {
	ctx  context.Context
	key  decisionWaitKey
	node string
	err  error
	// A later receipt can prove a fresh store only for a proposal that
	// was absent when the broker began deciding it.
	absentProposalDigest string
	claimQuery           ChoreographyReceiptQuery
	lookupGeneration     uint64
	ledgerSequence       uint64
	uncertainPush        *decisionDependencyPush
	retiredPushes        *retiredDecisionPushes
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

// One timer covers the oldest failed task and decision kind. The healthy
// path reads only open. mu is never held while the broker's mutex is taken.
type decisionWaits struct {
	open         atomic.Int32
	generation   atomic.Uint64
	mu           sync.Mutex
	bound        time.Duration
	clock        clock.Schedulerx
	byDecision   map[decisionWaitKey][]decisionWait
	failureIndex uint64
	timer        decisionWaitTimer
	armed        uint64
	ended        bool
	expire       func(generation uint64)
}

// decisionWaitTimer is the one timer of the waits, as the scheduler arms it.
type decisionWaitTimer interface {
	Stop() bool
}

// Failures at one ledger position can share a wait. An operation with
// its own known receipt miss keeps separate evidence at that position.
type decisionWait struct {
	since              time.Time
	generation         uint64
	ledgerSequence     uint64
	proposalDigest     string
	claimQuery         ChoreographyReceiptQuery
	uncertainPush      *decisionDependencyPush
	retiredPushes      *retiredDecisionPushes
	missLedgerSequence uint64
	isMissInWait       bool
	lastFailure        uint64
	node               string
	cause              error
	failures           int
}

// decisionWaitExpiry is the oldest wait taken by the timer that ended it.
type decisionWaitExpiry struct {
	decisionWaitKey
	wait decisionWait
}

// init gives the waits their bound, clock and expiry. Without a clock or a
// positive bound no wait is kept: the zero value of decisionWaits, as a
// broker built without the setting has, keeps none either.
func (w *decisionWaits) init(bound time.Duration, scheduler clock.Schedulerx, expire func(uint64)) {
	w.bound, w.clock, w.expire = bound, scheduler, expire
	w.byDecision = make(map[decisionWaitKey][]decisionWait)
}

// isKeptLocked reports whether the waits are bounded and the run still admits
// claims.
func (w *decisionWaits) isKeptLocked() bool {
	return !w.ended && w.clock != nil && w.bound > decisionWaitUnbounded
}

type decisionLedgerView interface {
	withDecisionLedgerSnapshot(func(decisionLedgerSnapshot))
	decisionReceiptSequence(ChoreographyReceipt) uint64
}

type decisionWaitResolution struct {
	proposalDigest string
	ledgerSequence uint64
	hasLedger      bool
}

type settledDecisionWait struct {
	decisionWait
	partial      bool
	byDependency bool
}

// A receipt retires the failures it resolved. Later failures keep their
// own first timestamp even if they arrived before that receipt's reply.
func (w *decisionWaits) settleOpen(key decisionWaitKey, resolution decisionWaitResolution) (settledDecisionWait, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	waits := w.byDecision[key]
	if len(waits) == decisionWaitNoneOpen {
		return settledDecisionWait{}, false
	}
	digest := resolution.proposalDigest
	if digest != choreographyBrokerAbsentState && !slices.ContainsFunc(waits, resolution.provesReceipt) {
		return settledDecisionWait{}, false
	}
	settled, isSettled := w.retireLocked(key, func(wait decisionWait) bool {
		return !resolution.hasLedger || resolution.ledgerSequence > wait.ledgerSequence ||
			(digest != choreographyBrokerAbsentState && resolution.provesReceipt(wait))
	})
	if isSettled {
		w.rearmLocked()
	}
	return settled, isSettled
}

func (w *decisionWaits) retireLocked(key decisionWaitKey, resolves func(decisionWait) bool) (settledDecisionWait, bool) {
	var retired []decisionWait
	remaining := slices.DeleteFunc(w.byDecision[key], func(wait decisionWait) bool {
		if resolves(wait) {
			retired = append(retired, wait)
			return true
		}
		return false
	})
	if len(retired) == decisionWaitNoneOpen {
		return settledDecisionWait{}, false
	}
	if len(remaining) == decisionWaitNoneOpen {
		delete(w.byDecision, key)
		w.open.Add(-decisionWaitFirst)
	} else {
		w.byDecision[key] = remaining
	}
	return settledDecisionWait{decisionWait: summarizeDecisionWait(retired), partial: len(remaining) != decisionWaitNoneOpen}, true
}

func (r decisionWaitResolution) provesReceipt(wait decisionWait) bool {
	return wait.proposalDigest == r.proposalDigest &&
		(wait.isMissInWait || r.ledgerSequence > wait.missLedgerSequence)
}

func (w *decisionWaits) fail(failure decisionFailure) (decisionWait, bool, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.isKeptLocked() {
		return decisionWait{}, false, false
	}
	waits := w.byDecision[failure.key]
	isOpened := len(waits) == decisionWaitNoneOpen
	missLedgerSequence := failure.ledgerSequence
	isMissInWait := isOpened
	if !isOpened {
		missLedgerSequence = waits[decisionWaitHeadIndex].ledgerSequence
		isMissInWait = failure.lookupGeneration >= waits[decisionWaitHeadIndex].generation
	}
	waitIndex := slices.IndexFunc(waits, func(wait decisionWait) bool {
		return wait.ledgerSequence == failure.ledgerSequence && wait.proposalDigest == failure.absentProposalDigest &&
			wait.claimQuery == failure.claimQuery
	})
	if waitIndex == decisionWaitMissingIndex {
		waitIndex = len(waits)
		waits = append(waits, decisionWait{
			since: w.clock.Now(), generation: w.generation.Add(decisionWaitFirst),
			ledgerSequence: failure.ledgerSequence, proposalDigest: failure.absentProposalDigest, claimQuery: failure.claimQuery,
			uncertainPush: failure.uncertainPush, retiredPushes: failure.retiredPushes, missLedgerSequence: missLedgerSequence,
		})
		w.byDecision[failure.key] = waits
	}
	if isOpened {
		w.open.Add(decisionWaitFirst)
		if w.timer == nil {
			w.armLocked(w.bound)
		}
	}
	wait := &waits[waitIndex]
	w.failureIndex++
	wait.lastFailure = w.failureIndex
	wait.node, wait.cause = failure.node, failure.err
	wait.failures++
	wait.isMissInWait = wait.isMissInWait || isMissInWait
	return summarizeDecisionWait(waits), isOpened, true
}

func summarizeDecisionWait(waits []decisionWait) decisionWait {
	summary := decisionWait{since: waits[decisionWaitHeadIndex].since}
	for _, wait := range waits {
		summary.failures += wait.failures
		if wait.lastFailure > summary.lastFailure {
			summary.node, summary.cause, summary.lastFailure = wait.node, wait.cause, wait.lastFailure
		}
	}
	return summary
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
	_, oldest := w.oldestLocked()
	if len(oldest) == decisionWaitNoneOpen {
		return
	}
	w.armLocked(oldest[decisionWaitHeadIndex].since.Add(w.bound).Sub(w.clock.Now()))
}

// oldestLocked is the wait with the earliest first failure.
func (w *decisionWaits) oldestLocked() (decisionWaitKey, []decisionWait) {
	var oldestKey decisionWaitKey
	var oldest []decisionWait
	for key, waits := range w.byDecision {
		if oldest == nil || waits[decisionWaitHeadIndex].since.Before(oldest[decisionWaitHeadIndex].since) {
			oldestKey, oldest = key, waits
		}
	}
	return oldestKey, oldest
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
	key, oldest := w.oldestLocked()
	if len(oldest) == decisionWaitNoneOpen {
		return decisionWaitExpiry{}, false
	}
	if remaining := oldest[decisionWaitHeadIndex].since.Add(w.bound).Sub(w.clock.Now()); remaining > decisionWaitUnbounded {
		w.armLocked(remaining)
		return decisionWaitExpiry{}, false
	}
	expired := decisionWaitExpiry{decisionWaitKey: key, wait: summarizeDecisionWait(oldest)}
	w.endLocked()
	return expired, true
}

// disarm ends every wait and opens none from now on: the run stopped
// admitting claims. It answers how many waits were open.
func (w *decisionWaits) disarm() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	open := len(w.byDecision)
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
	clear(w.byDecision)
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
// of a wait is logged at warning and every later one at debug.
func (b *FirstNodeBroker) noteDecisionFailure(failure decisionFailure) {
	if b.tasks[failure.key.task] == nil || !isDecisionStoreFailure(failure.ctx, failure.err) {
		return
	}
	var wait decisionWait
	var isOpened, isKept bool
	if ledger, ok := b.persist.(decisionLedgerView); ok {
		ledger.withDecisionLedgerSnapshot(func(frontier decisionLedgerSnapshot) {
			failure.ledgerSequence = frontier.sequence
			failure.uncertainPush, failure.retiredPushes = frontier.uncertainPush, frontier.retiredPushes
			wait, isOpened, isKept = b.decisionWaits.fail(failure)
		})
	} else {
		wait, isOpened, isKept = b.decisionWaits.fail(failure)
	}
	if !isKept {
		return
	}
	level, message := logger.LevelDebug, decisionWaitRepeatedLogMessage
	if isOpened {
		level, message = logger.LevelWarn, decisionWaitOpenedLogMessage
	}
	if outputLog := executionLogger(b.log, level); outputLog.IsEnabled(level) {
		outputLog.Log(level, message,
			logger.Err(failure.err), logger.Str(ChoreographyTaskLogField, failure.key.task), logger.Str(ChoreographyWorkerLogField, failure.node),
			logger.Str(decisionWaitKindLogField, string(failure.key.kind)), logger.Str(decisionWaitStoreLogField, b.describeDecisionStore(failure.err)),
			logger.Duration(decisionWaitWaitedLogField, b.decisionWaits.waited(wait)), logger.Int(decisionWaitFailuresLogField, wait.failures),
			logger.Duration(decisionWaitBoundLogField, b.decisionWaits.bound))
	}
}

// A healthy broker pays just the open check. With a wait open, the
// exact recorded cursor determines whether this write can settle it.
func (b *FirstNodeBroker) settleDecisionWait(key decisionWaitKey, receipt ChoreographyReceipt) {
	if b.decisionWaits.open.Load() != decisionWaitNoneOpen {
		b.closeDecisionWait(key, b.decisionWaitResolution(receipt))
	}
}

func (b *FirstNodeBroker) decisionWaitResolution(receipt ChoreographyReceipt) decisionWaitResolution {
	if ledger, ok := b.persist.(decisionLedgerView); ok {
		return decisionWaitResolution{ledgerSequence: ledger.decisionReceiptSequence(receipt), hasLedger: true}
	}
	return decisionWaitResolution{}
}

// recoverDecisionWait checks the exact receipt of a possible fresh store.
// Claim and continuation share a wire kind.
func (b *FirstNodeBroker) recoverDecisionWait(query ChoreographyReceiptQuery, receipt ChoreographyReceipt) {
	if b.decisionWaits.open.Load() == decisionWaitNoneOpen ||
		receipt.OID == choreographyBrokerAbsentState || receipt.Kind != query.Kind ||
		receipt.ChoreographyRunBinding != query.ChoreographyRunBinding ||
		receipt.Task != query.Task || receipt.Node != query.Node || receipt.Branch != query.Branch ||
		receipt.Attempt != query.Attempt || receipt.ProposalID != query.ProposalID ||
		query.ProposalDigest == choreographyBrokerAbsentState || receipt.ProposalDigest != query.ProposalDigest ||
		(!receipt.Accepted && !receipt.Refused) {
		return
	}
	resolution := b.decisionWaitResolution(receipt)
	if resolution.hasLedger && resolution.ledgerSequence == choreographyLedgerRootSequence {
		return
	}
	resolution.proposalDigest = query.ProposalDigest
	switch query.Kind {
	case choreographyClaimKind:
		b.closeDecisionWait(decisionWaitKey{task: query.Task, kind: decisionWaitKindClaim}, resolution)
		b.closeDecisionWait(decisionWaitKey{task: query.Task, kind: decisionWaitKindContinuation}, resolution)
	case choreographyResultKind:
		b.closeDecisionWait(decisionWaitKey{task: query.Task, kind: decisionWaitKindResult}, resolution)
	}
}

func (b *FirstNodeBroker) closeDecisionWait(key decisionWaitKey, resolution decisionWaitResolution) {
	settled, isSettled := b.decisionWaits.settleOpen(key, resolution)
	if !isSettled {
		return
	}
	b.logDecisionWaitSettlement(key, settled)
}

func (b *FirstNodeBroker) logDecisionWaitSettlement(key decisionWaitKey, settled settledDecisionWait) {
	complete, partial := decisionWaitClosedLogMessage, decisionWaitPartialLogMessage
	if settled.byDependency {
		complete, partial = decisionWaitDependencyClosedMessage, decisionWaitDependencyPartialMessage
	}
	level, message := logger.LevelInfo, complete
	if settled.partial {
		level, message = logger.LevelDebug, partial
	}
	if outputLog := executionLogger(b.log, level); outputLog.IsEnabled(level) {
		outputLog.Log(level, message,
			logger.Str(ChoreographyTaskLogField, key.task), logger.Str(ChoreographyWorkerLogField, settled.node),
			logger.Str(decisionWaitKindLogField, string(key.kind)), logger.Duration(decisionWaitWaitedLogField, b.decisionWaits.waited(settled.decisionWait)),
			logger.Int(decisionWaitFailuresLogField, settled.failures))
	}
}

// noteDecisionWaitStopRefusal explains which wait remains bound after the
// broker could not write the admission fence.
func (b *FirstNodeBroker) noteDecisionWaitStopRefusal(stopErr error) {
	waits := &b.decisionWaits
	if waits.open.Load() == decisionWaitNoneOpen {
		return
	}
	waits.mu.Lock()
	key, records := waits.oldestLocked()
	if len(records) == decisionWaitNoneOpen {
		waits.mu.Unlock()
		return
	}
	wait := summarizeDecisionWait(records)
	waits.mu.Unlock()
	if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(decisionWaitStopRefusalMessage,
			logger.Err(stopErr),
			logger.NamedErr(decisionWaitCauseLogField, wait.cause),
			logger.Str(ChoreographyTaskLogField, key.task),
			logger.Str(ChoreographyWorkerLogField, wait.node),
			logger.Str(decisionWaitKindLogField, string(key.kind)))
	}
}

// disarmDecisionWaits ends the bound once the run stops admitting claims:
// from then on the run ends under execution.timeouts.cancel and the close's
// own bound.
func (b *FirstNodeBroker) disarmDecisionWaits() {
	if open := b.decisionWaits.disarm(); open != decisionWaitNoneOpen {
		if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(decisionWaitDisarmedLogMessage,
				logger.Int(decisionWaitOpenLogField, open))
		}
	}
}

// expireDecisionWait is the timer of the oldest wait. Once that wait has
// lasted the bound, the run ends as it does when the store refuses a Claim
// through the 30-second span. A run with a fault or closed admission keeps
// its existing stop.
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
	if outputLog := executionLogger(b.log, logger.LevelError); outputLog.IsEnabled(logger.LevelError) {
		outputLog.Error(undecidedDecisionLogMessage,
			logger.Err(expired.wait.cause),
			logger.Str(ChoreographyTaskLogField, expired.task),
			logger.Str(ChoreographyWorkerLogField, expired.wait.node),
			logger.Str(decisionWaitKindLogField, string(expired.kind)),
			logger.Str(decisionWaitStoreLogField, store),
			logger.Duration(decisionWaitWaitedLogField, waited),
			logger.Int(decisionWaitFailuresLogField, expired.wait.failures),
			logger.Duration(decisionWaitBoundLogField, b.decisionWaits.bound))
	}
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
