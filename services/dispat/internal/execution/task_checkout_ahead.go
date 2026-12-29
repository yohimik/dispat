// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// A task's checkout materialized while its claim is being confirmed. Once the
// first node accepted a claim, the node publishes its pending ref and reads
// the task branch again before any command of the task may start (§28.3),
// and the checkout the task runs in is the one thing that start needs that
// neither of them changes: its worktrees are the exact snapshots the verified
// assignment names, in a folder only this attempt owns. Adding them is the
// largest single git process of a hand-off, so it runs beside those two
// steps instead of after them. Nothing of the task runs in the folder before
// the claim is started; a start that does not happen removes the checkout
// again, and the task folder of a process that stopped in between is cleared
// by the next start of the node like any other.
//
// Adding a worktree runs no program of the task's, but it can run programs
// the node's configuration names: hooks, configured hooks, a smudge or
// long-running filter driver, a file-system monitor (gitx.CheckoutCodeJudge
// lists them). The checkout of a task runs them exactly as before, so where
// any could run the checkout is not made ahead: it is made after the pending
// ref is confirmed, as it always was. The node says why once, at info, and
// again only when the reason changes.
//
// A continuation's checkout is started earlier still, when the node reserves
// the continuation, so it is made while the first node decides it. The node
// cannot know the claim's bindings then: it materializes the finished task's
// source snapshots, which a claim of the same run binds as long as both tasks
// read the same sources, and the verified claim's start compares what it
// binds with what was materialized and makes the checkout again on any
// difference. A continuation that is refused, not decided, never sent or
// left unanswered discards its checkout off the poll path, and nothing of the
// task runs in it before the claim is verified and its pending ref is pushed.

import (
	"context"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	checkoutAheadMaterializingMessage = "task checkout being materialized while the claim is confirmed"
	checkoutAheadStartedMessage       = "task checkout materialized while the claim is confirmed"
	checkoutAheadDiscardedMessage     = "task checkout materialized ahead removed; the claim did not start"
	checkoutAheadDeclinedMessage      = "task checkout is materialized once the claim is confirmed"
	checkoutAheadUsedMessage          = "task starts in the checkout materialized while its claim was confirmed"
	checkoutAheadUnjudgedMessage      = "the programs git could run in a checkout could not be read; the task " +
		"checkout is materialized once the claim is confirmed"
	// checkoutAheadReservedMessage is the trace of a continuation's checkout,
	// started at its reservation, before any claim exists.
	checkoutAheadReservedMessage = "task checkout started at the continuation's reservation"

	checkoutAheadRemadeMessage = "task checkout made at the continuation's reservation is made again"
	// checkoutAheadFailedMessage says a checkout made ahead failed and the
	// task's start makes it again.
	checkoutAheadFailedMessage = "task checkout made ahead failed; the start makes it again"

	checkoutAheadOtherFolderReason       = "the claim names another attempt folder"
	checkoutAheadOtherRepositoriesReason = "the claim binds other repositories than the checkout was made at"
	checkoutAheadClaimedField            = "claimed"
	checkoutAheadMadeField               = "made"
	checkoutAheadRepositorySeparator     = "@"
	checkoutAheadNoFrameReason           = "the claim describes no frame to run"
)

// checkoutAhead is one attempt's checkout being materialized ahead of its
// start. done closes when Materialize returned, or when the checkout was
// declined; err is Materialize's answer.
type checkoutAhead struct {
	dir      string
	checkout *Checkout
	// repositories are the snapshots the checkout materializes.
	repositories []AssignmentRepository
	done         chan struct{}
	err          error
	// isDeclined says nothing was materialized: the checkout could run
	// configured code, or its context ended while it waited for a discard
	// of its folder, and is left to the start.
	isDeclined bool
	// log names the attempt, whoever ends up removing the checkout.
	log zerolog.Logger
}

// materializeAhead starts materializing an attempt's checkout, or answers nil
// for an assignment runTask would refuse before materializing anything.
func (w *Worker) materializeAhead(ctx context.Context, assignment Assignment, log zerolog.Logger) *checkoutAhead {
	return w.materializeAheadAs(ctx, assignment, log, checkoutAheadMaterializingMessage)
}

// materializeAheadAs is materializeAhead, whose materialization is traced
// with message before it begins.
func (w *Worker) materializeAheadAs(ctx context.Context, assignment Assignment, log zerolog.Logger,
	message string) *checkoutAhead {
	if w.Cache == nil || assignment.Package == nil || assignment.Frame == nil || len(assignment.Repositories) == 0 {
		return nil
	}
	dir := w.resolveTaskFolder(assignment)
	ahead := &checkoutAhead{dir: dir, checkout: w.newTaskCheckout(dir, log), done: make(chan struct{}), log: log,
		repositories: slices.Clone(assignment.Repositories)}
	// A checkout of an earlier claim of the attempt discarded aside is
	// removed first; one discarded after this is this one's own. One whose
	// context ends first makes nothing, and is left to the start.
	discarded := w.discardedAside(dir)
	go func() {
		defer close(ahead.done)
		// Nothing discarded at the folder lets it go on, even under an
		// ended context, so that its judgement says why it stopped.
		if awaitDiscard(ctx, discarded) != nil {
			ahead.isDeclined = true
			return
		}
		reason, err := w.checkoutCode.Judge(ctx, w.Cache)
		if err != nil {
			// A configuration git could not read is a failure, not a
			// reason: said once as a warning, then at debug while it lasts.
			// A judgement cut short because the attempt ended says nothing
			// of the configuration, so it is a debug line and not recorded.
			ahead.isDeclined = true
			level := logger.LevelDebug
			if ctx.Err() == nil && w.checkoutDeclined.isNew(err.Error()) {
				level = logger.LevelWarn
			}
			if outputLog := executionLogger(log, level); outputLog.IsEnabled(level) {
				outputLog.Log(level, checkoutAheadUnjudgedMessage, logger.Err(err))
			}
			return
		}
		if reason != "" {
			ahead.isDeclined = true
			level := logger.LevelDebug
			if w.checkoutDeclined.isNew(reason) {
				level = logger.LevelInfo
			}
			if outputLog := executionLogger(log, level); outputLog.IsEnabled(level) {
				outputLog.Log(level, checkoutAheadDeclinedMessage, logger.Str(ChoreographyReasonLogField, reason))
			}
			return
		}
		// A materialization that hangs is told by this line without the
		// one that follows it.
		if outputLog := executionLogger(log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
			outputLog.Trace(message)
		}
		started := time.Now()
		ahead.err = ahead.checkout.Materialize(ctx, assignment.Repositories)
		if outputLog := executionLogger(log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
			outputLog.Trace(checkoutAheadStartedMessage,
				logger.Err(ahead.err),
				logger.Duration(ChoreographyTookLogField, time.Since(started)))
		}
	}()
	return ahead
}

// materializeContinuationAhead starts the checkout of a continuation the
// node just reserved, at the finished task's source snapshots, or answers nil
// where the target's template describes no frame to run or the finished task
// named no source.
func (w *Worker) materializeContinuationAhead(ctx context.Context, run *workerCompiledRun,
	target ChoreographyReadyTask, finished *claimedTask) *checkoutAhead {
	template, found := run.templates[target.Spec.Task]
	if !found || template.Package == nil || template.Frame == nil {
		return nil
	}
	guess := Assignment{Header: Header{Run: run.binding.Run, Task: target.Spec.Task, Attempt: target.Attempt},
		Repositories: finished.assignment.Repositories, Package: template.Package, Frame: template.Frame}
	return w.materializeAheadAs(ctx, guess, w.newAttemptLog(guess.Header), checkoutAheadReservedMessage)
}

// adoptAhead answers the checkout made ahead when it is exactly the one the
// verified assignment's start would make, and otherwise discards it aside
// and answers nil, saying why at debug. A checkout that was declined made
// nothing and is answered nil.
func (w *Worker) adoptAhead(ctx context.Context, ahead *checkoutAhead, assignment Assignment,
	log zerolog.Logger) *checkoutAhead {
	if ahead == nil {
		return nil
	}
	select {
	case <-ahead.done:
		if ahead.isDeclined {
			return nil
		}
	default:
	}
	var reason string
	switch {
	case ahead.dir != w.resolveTaskFolder(assignment):
		reason = checkoutAheadOtherFolderReason
	case assignment.Package == nil || assignment.Frame == nil:
		reason = checkoutAheadNoFrameReason
	case !slices.Equal(ahead.repositories, assignment.Repositories):
		reason = checkoutAheadOtherRepositoriesReason
	default:
		return ahead
	}
	if outputLog := executionLogger(log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		fields := []logger.Field{logger.Str(ChoreographyReasonLogField, reason)}
		if reason == checkoutAheadOtherRepositoriesReason {
			fields = append(fields,
				logger.Strs(checkoutAheadClaimedField, formatAheadRepositories(assignment.Repositories)),
				logger.Strs(checkoutAheadMadeField, formatAheadRepositories(ahead.repositories)))
		}
		outputLog.Debug(checkoutAheadRemadeMessage, fields...)
	}
	w.discardAheadAside(ctx, ahead)
	return nil
}

// resolveTaskFolder answers the folder of an assignment's attempt.
func (w *Worker) resolveTaskFolder(assignment Assignment) string {
	return filepath.Join(w.StateDir, taskWorkDir,
		formatTaskFolder(assignment.Run, assignment.Task, assignment.Attempt))
}

// newAttemptLog answers the node's logger with an attempt's run, task and
// attempt.
func (w *Worker) newAttemptLog(header Header) zerolog.Logger {
	return w.Log.With().Str(ChoreographyRunLogField, header.Run).Str(ChoreographyTaskLogField, header.Task).
		Int(ChoreographyAttemptLogField, header.Attempt).Logger()
}

// formatAheadRepositories names each repository with its snapshot.
func formatAheadRepositories(repositories []AssignmentRepository) []string {
	named := make([]string, 0, len(repositories))
	for _, repository := range repositories {
		named = append(named, repository.Name+checkoutAheadRepositorySeparator+repository.Snapshot)
	}
	return named
}

// newTaskCheckout opens the checkout of one attempt's task folder.
func (w *Worker) newTaskCheckout(dir string, log zerolog.Logger) *Checkout {
	checkout := NewCheckout(w.Cache, filepath.Join(dir, taskCheckoutDir), log)
	checkout.prune, checkout.owned = &w.worktreePrune, filepath.Join(w.StateDir, taskWorkDir)
	return checkout
}

// removeTaskCheckout removes a task's checkout and then its folder. A failed
// removal expires the shared prune only once the folder is gone, so the next
// prune sees the folder missing and forgets its records.
func (w *Worker) removeTaskCheckout(ctx context.Context, checkout *Checkout, dir string, log zerolog.Logger) {
	isRemoved := checkout == nil || checkout.Remove(ctx) == nil
	w.clearTaskDir(dir, log)
	if !isRemoved {
		w.worktreePrune.expire()
	}
}

// wait answers the checkout once it is materialized, and whether it is the
// attempt's checkout at dir: a declined one is not.
func (a *checkoutAhead) wait(dir string) (*Checkout, bool, error) {
	if a == nil || a.dir != dir {
		return nil, false, nil
	}
	<-a.done
	if a.isDeclined {
		return nil, false, nil
	}
	return a.checkout, true, a.err
}

// discardAhead removes a checkout whose claim did not start, once its
// materialization ended. Its lines go to the logger the checkout was made
// with, which names the run, task and attempt; a caller's logger may not.
func (w *Worker) discardAhead(ctx context.Context, ahead *checkoutAhead) {
	if ahead == nil {
		return
	}
	checkout, isMade, _ := ahead.wait(ahead.dir)
	if !isMade {
		return
	}
	w.removeTaskCheckout(context.WithoutCancel(ctx), checkout, ahead.dir, ahead.log)
	if outputLog := executionLogger(ahead.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(checkoutAheadDiscardedMessage)
	}
}

// discardAheadAside discards a checkout ahead on a goroutine of its own, so
// that the poll goroutine that gave its claim up does not wait for its
// materialization to end nor for its removal, which waits for the cache's
// worktree turn and can wait behind a queue of adds. The node waits for it
// before it stops, as for a task, and an attempt that materializes into the
// same folder waits for it first.
func (w *Worker) discardAheadAside(ctx context.Context, ahead *checkoutAhead) {
	if ahead == nil {
		return
	}
	done := make(chan struct{})
	w.discarding.Store(ahead.dir, done)
	w.running.Add(1)
	go func() {
		defer w.running.Done()
		defer close(done)
		defer w.discarding.CompareAndDelete(ahead.dir, done)
		w.discardAhead(gitx.WithRemovalOrder(ctx, gitx.RemovalOfDiscard), ahead)
	}()
}

// waitDiscarded waits until a checkout discarded aside at dir is removed, or
// answers why ctx ended first.
func (w *Worker) waitDiscarded(ctx context.Context, dir string) error {
	return awaitDiscard(ctx, w.discardedAside(dir))
}

// awaitDiscard waits until discarded closes, or answers why ctx ended first.
// A channel already closed is answered nil even under an ended context, so a
// caller with nothing discarded goes on and says itself why it stopped.
func awaitDiscard(ctx context.Context, discarded <-chan struct{}) error {
	select {
	case <-discarded:
		return nil
	default:
	}
	select {
	case <-discarded:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// discardedAside answers a channel that closes once the checkout being
// discarded aside at dir now, if any, is removed.
func (w *Worker) discardedAside(dir string) <-chan struct{} {
	if done, isDiscarding := w.discarding.Load(dir); isDiscarding {
		return done.(chan struct{})
	}
	return closedDiscard
}

// closedDiscard is the answer of discardedAside where nothing is discarded.
var closedDiscard = func() chan struct{} {
	done := make(chan struct{})
	close(done)
	return done
}()

// checkoutDeclinedReason is the reason a checkout ahead was last declined for.
type checkoutDeclinedReason struct {
	mu     sync.Mutex
	reason string
}

// isNew records reason and answers whether it differs from the last one.
func (d *checkoutDeclinedReason) isNew(reason string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.reason == reason {
		return false
	}
	d.reason = reason
	return true
}
