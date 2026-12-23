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

import (
	"context"
	"path/filepath"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

const (
	checkoutAheadMaterializingMessage = "task checkout being materialized while the claim is confirmed"
	checkoutAheadStartedMessage       = "task checkout materialized while the claim is confirmed"
	checkoutAheadDiscardedMessage     = "task checkout materialized ahead removed; the claim did not start"
	checkoutAheadDeclinedMessage      = "task checkout is materialized once the claim is confirmed"
	checkoutAheadUsedMessage          = "task starts in the checkout materialized while its claim was confirmed"
	checkoutAheadUnjudgedMessage      = "the programs git could run in a checkout could not be read; the task " +
		"checkout is materialized once the claim is confirmed"
	checkoutAheadReasonField = "reason"
)

// checkoutAhead is one attempt's checkout being materialized ahead of its
// start. done closes when Materialize returned, or when the checkout was
// declined; err is Materialize's answer.
type checkoutAhead struct {
	dir      string
	checkout *Checkout
	done     chan struct{}
	err      error
	// isDeclined says nothing was materialized: the checkout could run
	// configured code, and is left to the start.
	isDeclined bool
	// log names the attempt, whoever ends up removing the checkout.
	log zerolog.Logger
}

// materializeAhead starts materializing an attempt's checkout, or answers nil
// for an assignment runTask would refuse before materializing anything.
func (w *Worker) materializeAhead(ctx context.Context, assignment Assignment, log zerolog.Logger) *checkoutAhead {
	if w.Cache == nil || assignment.Package == nil || assignment.Frame == nil || len(assignment.Repositories) == 0 {
		return nil
	}
	dir := filepath.Join(w.StateDir, taskWorkDir,
		formatTaskFolder(assignment.Run, assignment.Task, assignment.Attempt))
	ahead := &checkoutAhead{dir: dir, checkout: w.newTaskCheckout(dir, log), done: make(chan struct{}), log: log}
	go func() {
		defer close(ahead.done)
		reason, err := w.checkoutCode.Judge(ctx, w.Cache)
		if err != nil {
			// A configuration git could not read is a failure, not a
			// reason: said once as a warning, then at debug while it lasts.
			// A judgement cut short because the attempt ended says nothing
			// of the configuration, so it is a debug line and not recorded.
			ahead.isDeclined = true
			event := log.Debug()
			if ctx.Err() == nil && w.checkoutDeclined.isNew(err.Error()) {
				event = log.Warn()
			}
			event.Err(err).Msg(checkoutAheadUnjudgedMessage)
			return
		}
		if reason != "" {
			ahead.isDeclined = true
			event := log.Debug()
			if w.checkoutDeclined.isNew(reason) {
				event = log.Info()
			}
			event.Str(checkoutAheadReasonField, reason).Msg(checkoutAheadDeclinedMessage)
			return
		}
		// A materialization that hangs is told by this line without the
		// one that follows it.
		log.Trace().Msg(checkoutAheadMaterializingMessage)
		started := time.Now()
		ahead.err = ahead.checkout.Materialize(ctx, assignment.Repositories)
		log.Trace().Err(ahead.err).Dur(ChoreographyTookLogField, time.Since(started)).Msg(checkoutAheadStartedMessage)
	}()
	return ahead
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
	ahead.log.Debug().Msg(checkoutAheadDiscardedMessage)
}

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
