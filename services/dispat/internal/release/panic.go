// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

// Containment preserves known publications and stops new work without losing
// their durable records. A panic after an external request may have started
// retains release exclusion until that request's outcome is settled (§17).

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"time"

	"github.com/yohimik/kit/pkg/logger"

	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

// errTaskPanicked is the cause the tasks' context carries once a task has
// panicked: every task in flight ends cancelled and no new one starts.
var errTaskPanicked = errors.New("release: a task stopped with an internal error")

// errLoginIncomplete is what a space login that never returned leaves behind
// for the publishes waiting on it.
var errLoginIncomplete = errors.New("release: the space login did not complete")

// panicRevertTimeout bounds the revert of a package whose task panicked. The
// revert runs detached from the tasks' cancellation, which the panic itself
// caused, so it needs a bound of its own.
const panicRevertTimeout = time.Minute

// panicOutcome is what a contained panic made of its package.
type panicOutcome uint8

const (
	// panicSettled is a panic in a package whose outcome was already
	// decided: it keeps that outcome and gains a critical.
	panicSettled panicOutcome = iota
	// panicFailed is a panic before the publish frame returned success: the
	// package failed at the stage the task was running.
	panicFailed
	// panicPublished is a panic after the publish frame returned success and
	// before the package's published status was recorded.
	panicPublished
)

// containPanic turns a panic in the task into the task's outcome before
// finishTask retires it. Stage guards have already unwound.
//
// The panic owes restoration under the ordinary revert rule, but owes no
// operator outcome hooks. The last package task restores after all of the
// package's group writers have ended.
func (tc *taskCtx) containPanic(_ context.Context, res *Result) {
	value := recover()
	if value == nil {
		return
	}
	err := fmt.Errorf("internal error: %v", value)
	tc.log.Error(tc.stage.Name+" stopped by an internal error", logger.Err(err))
	if tc.log.IsEnabled(logger.LevelDebug) {
		tc.log.Debug("internal error stack", logger.Str("stack", string(debug.Stack())))
	}
	tc.stop(errTaskPanicked)
	if tc.isPublicationAttempted && !tc.isPublished {
		unsettled := tc.unsettledPublication(err)
		if tc.unresolvedEffect {
			tc.failLocalLifecycle(unsettled)
			return
		}
	}
	switch tc.settlePanic(res, err) {
	case panicPublished:
		ev := packageEvent(tc.t.pkg, tc.rel, EventPackagePublished)
		ev.Status, ev.Tag, ev.Worker = StatusPublished.String(), tc.rel.TagName(), tc.readPlacement(res)
		tc.notify(ev)
	case panicFailed:
		ev := packageEvent(tc.t.pkg, tc.rel, EventPackageFailed)
		ev.Status, ev.FailedStage, ev.Error = StatusFailed.String(), tc.stage.Name, err.Error()
		ev.Worker = tc.readPlacement(res)
		tc.notify(ev)
		if tc.rel.Pkg.Space.RevertOnFail {
			tc.owe(tc.t.pkg, &pendingOutcome{rel: tc.rel, log: tc.log, isReverted: true})
		}
	}
}

// settlePanic records, under mu, what a panic made of the package.
func (tc *taskCtx) settlePanic(res *Result, err error) panicOutcome {
	tc.mu.Lock()
	defer tc.mu.Unlock()
	if started, ok := tc.started[tc.t.pkg]; ok {
		res.Duration = tc.clk.Since(started)
	}
	if tc.isPublished {
		code := plan.CodeRecordFailed
		if tc.BlockOnRecordFailure {
			code = "E335"
		}
		res.Critical = append(res.Critical, fmt.Errorf("%s: recording stopped by an internal error: %w", code, err))
		res.RecordBlocked = true
		tc.isAnyDead = true
		if res.Status == StatusPublished {
			return panicSettled
		}
		res.Status = StatusPublished
		return panicPublished
	}
	// Track the panic apart from the first outcome. A sibling may have
	// settled a failure or responded to the graph stop without calling owe yet.
	canOweRestore := res.Status == StatusPending || res.Status == StatusFailed || res.Status == StatusCancelled
	if canOweRestore && tc.rel.Pkg.Space.RevertOnFail {
		if tc.panicRestorations == nil {
			tc.panicRestorations = make(map[string]bool)
		}
		tc.panicRestorations[tc.t.pkg] = true
	}
	if res.Status != StatusPending {
		res.Critical = append(res.Critical, fmt.Errorf("%s stopped by an internal error: %w", tc.stage.Name, err))
		return panicSettled
	}
	res.Status = StatusFailed
	res.FailedStage = tc.stage.Name
	res.Err = err
	tc.isAnyDead = true
	return panicFailed
}
