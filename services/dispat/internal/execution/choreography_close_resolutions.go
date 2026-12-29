// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"github.com/yohimik/kit/pkg/logger"
	"time"
)

// A claim resolves its bindings outside the broker mutex, and the resolution
// captures the first node's checkout against the run's snapshot baselines.
// The run's return listener outlives the coordinator's close on purpose,
// because the close itself still settles Results and Acks through it, so the
// close cannot wait for the listener. It waits for the resolutions instead,
// for a bound of their own: it starts no new one and gives the ones under way
// the time a claim's decision takes, then goes on whatever they do. One that
// is still running is safe: the baselines refuse it once they are closed, a
// claim of a stopped run is refused whatever its resolution answered, and
// one whose close could not write the fence is not decided at all.

const (
	choreographyResolutionsStoppedMessage           = "binding resolutions stopped for the close"
	choreographyResolutionsEndedMessage             = "the binding resolutions under way ended before the seal"
	choreographyResolutionsAbandonedMessage         = "the close stopped waiting for binding resolutions still under way"
	choreographyResolutionsPendingLogField          = "resolving"
	choreographyBrokerClaimArrivedWhileClosingError = "execution: claim reached a closing first node before its stop fence was written"
	choreographyNoResolutions                       = 0
	// choreographyResolutionWaitShareDivisor keeps the wait to a quarter of
	// what the close has left, so the fence's settlement, the seal and the
	// probe clean-up keep most of the close's bound.
	choreographyResolutionWaitShareDivisor = 4
)

// choreographyResolutionWaitBound is the longest the close waits for the
// binding resolutions under way: a claim's own control timeout, the bound
// its request runs under, so a resolution that heeds its context has ended
// by then.
const choreographyResolutionWaitBound = taskReportTimeout

// resolveResolutionWaitBound is the wait's bound for a close with ctx's
// deadline: choreographyResolutionWaitBound, but never more than a quarter
// of the time the close has left.
func resolveResolutionWaitBound(ctx context.Context) time.Duration {
	deadline, hasDeadline := ctx.Deadline()
	if !hasDeadline {
		return choreographyResolutionWaitBound
	}
	return min(choreographyResolutionWaitBound, time.Until(deadline)/choreographyResolutionWaitShareDivisor)
}

// startBindingResolutionLocked counts one claim's binding resolution, or
// answers false once the run is stopping or closing: a claim refused for
// that reason needs no bindings, and its resolution would read state the
// close is about to remove.
func (b *FirstNodeBroker) startBindingResolutionLocked() bool {
	if b.stopping || b.resolutionsStopped {
		return false
	}
	b.bindingResolutions++
	return true
}

// endBindingResolutionLocked is called with b.mu held once the claim whose
// resolution was counted has been decided. Only a close waits for the count,
// and only after it stopped resolutions, so only then is anyone woken.
func (b *FirstNodeBroker) endBindingResolutionLocked() {
	b.bindingResolutions--
	if b.resolutionsStopped {
		b.wakeBudgetWaiters()
	}
}

// endBindingResolution is endBindingResolutionLocked for a resolution that
// ended without its decision, as when the resolver panicked.
func (b *FirstNodeBroker) endBindingResolution() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.endBindingResolutionLocked()
}

// stopBindingResolutions starts no further binding resolution and waits,
// for the wait's own bound inside ctx, until every claim already resolving
// has been decided.
func (b *FirstNodeBroker) stopBindingResolutions(ctx context.Context) {
	started := time.Now()
	ctx, cancel := context.WithTimeout(ctx, resolveResolutionWaitBound(ctx))
	defer cancel()
	b.mu.Lock()
	b.resolutionsStopped = true
	pending := b.bindingResolutions
	notifyStopped := b.onResolutionsStopped
	b.mu.Unlock()
	if notifyStopped != nil {
		notifyStopped()
	}
	if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(choreographyResolutionsStoppedMessage,
			logger.Str(ChoreographyRunLogField, b.binding.Run),
			logger.Int(choreographyResolutionsPendingLogField, pending))
	}
	for {
		b.mu.Lock()
		remaining := b.bindingResolutions
		wake := b.budgetWake
		b.mu.Unlock()
		if remaining == choreographyNoResolutions {
			if pending != choreographyNoResolutions {
				if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
					outputLog.Debug(choreographyResolutionsEndedMessage,
						logger.Str(ChoreographyRunLogField, b.binding.Run),
						logger.Int(choreographyResolutionsPendingLogField, pending),
						logger.Duration(ChoreographyTookLogField, time.Since(started)))
				}
			}
			return
		}
		select {
		case <-wake:
		case <-ctx.Done():
			if outputLog := executionLogger(b.log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
				outputLog.Warn(choreographyResolutionsAbandonedMessage,
					logger.Err(ctx.Err()),
					logger.Str(ChoreographyRunLogField, b.binding.Run),
					logger.Int(choreographyResolutionsPendingLogField, remaining),
					logger.Duration(ChoreographyTookLogField, time.Since(started)))
			}
			return
		}
	}
}
