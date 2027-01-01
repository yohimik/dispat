// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

// Deriving an interpreted sweep's plan while the node waits for its notice.
//
// A peer of an interpreted run derives the plan and graph from the pinned
// envelope itself (§28.3). The envelope is the run bootstrap, which the node
// read and verified when it answered the run's probe, and the derivation reads
// nothing else: not the graph carrier and not the ledger. So the node starts
// it as soon as the probe is answered. The join takes the result only for the
// same bootstrap, after it has verified the graph carrier, and compares it
// with the carrier exactly as a derivation started there is compared. A
// derivation that differs from the signed run is the join's refusal, since
// the same pinned inputs give the same answer; one that failed otherwise is
// done again at the join, as if none had been started.
//
// The bootstrap is verified before anything is materialized, as the spec asks:
// "A receiving node verifies signature, run, generation, exact source and
// history objects, receipts, tag object/peeled pairs, and carrier membership
// before private materialization." (SPEC 10954-10955; the carrier there is
// the preflight object, which the probe's verification reads.) The planning
// checkout is a git checkout in a store this node configures, so code the
// node's own Git configuration names, such as a core.hooksPath post-checkout
// hook or a smudge filter like git-lfs, can run in it: at the join before, at
// the probe now, also for a run this node then never joins. No claim is made
// and no task command starts there, so the judge of configured code that
// guards a claim's checkout (SPEC 11323-11324) is not needed.

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	interpretedAheadStartedMessage   = "interpreted plan derivation started while the node waits for its notice"
	interpretedAheadDerivedMessage   = "interpreted plan derived while the node waited for its notice"
	interpretedAheadEndedMessage     = "the interpreted plan derivation started ahead ended without a plan"
	interpretedAheadTakenMessage     = "the join uses the plan derived while the node waited"
	interpretedAheadRedoneMessage    = "the plan derived while the node waited is not used: the join derives it again"
	interpretedAheadDiscardedMessage = "a plan derived while the node waited was not joined and is removed"
	interpretedAheadRetainedMessage  = "a plan derived while the node waited was not joined and its checkout could not be removed"
	interpretedAheadFullMessage      = "the interpreted plan is not derived ahead: as many derivations as a node keeps are held"
	interpretedAheadMismatchMessage  = "the plan derived while the node waited differs from the signed run"
	interpretedAheadReasonLogField   = "reason"
	interpretedAheadRunLogField      = "run"
	interpretedAheadTookLogField     = "took"
	interpretedAheadOtherBootstrap   = "the notice names another bootstrap"
	interpretedAheadOtherStore       = "the join reads another object store"
	interpretedAheadOtherCheckout    = "the join checks out into another folder"
	interpretedAheadHeldLogField     = "held"
	interpretedAheadFailed           = "the derivation started ahead failed"
)

// interpretedPlansAheadMaximum is how many derivations a node holds at once,
// running or done. A derivation is one private checkout and one planning pass
// beside the tasks the node runs; a node usually waits for one run's notice at
// a time, and a second lets the next run's probe overlap the end of the last
// one. More would take cores and disk from running tasks for runs the node may
// never join; a probe beyond the limit starts nothing and its join derives the
// plan as before.
const interpretedPlansAheadMaximum = 2

// interpretedPlansAhead holds the derivations a node started when it
// answered a probe, by run, until the join takes them or the node forgets
// the probe.
type interpretedPlansAhead struct {
	app     *App
	mu      sync.Mutex
	runs    map[string]*interpretedPlanAhead
	running sync.WaitGroup
}

// interpretedPlanAhead is one derivation: what it was started from, and,
// once done is closed, what it answered.
type interpretedPlanAhead struct {
	options execution.InterpretedRunOptions
	// ctx is the derivation's own context, ended once the derivation is.
	ctx         context.Context
	cancel      context.CancelFunc
	done        chan struct{}
	plan        *peerSweepPlan
	graphDigest string
	err         error
}

func (a *App) newInterpretedPlansAhead() *interpretedPlansAhead {
	return &interpretedPlansAhead{app: a, runs: make(map[string]*interpretedPlanAhead)}
}

// Start derives the plan of the run the options' bootstrap names, on a
// goroutine of its own. A run that is not an interpreted sweep, or whose
// derivation is already started, starts nothing.
func (p *interpretedPlansAhead) Start(ctx context.Context, options execution.InterpretedRunOptions) {
	selection, err := decodePinnedSelection(options.Bootstrap.PinnedInputs.Selection)
	if err != nil || selection.Command != pinnedPlanningRunCommandName {
		return
	}
	run := options.Bootstrap.Run
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, started := p.runs[run]; started {
		return
	}
	if len(p.runs) >= interpretedPlansAheadMaximum {
		if log := appLogAt(p.app.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(interpretedAheadFullMessage,
				logger.Str(interpretedAheadRunLogField, run),
				logger.Int(interpretedAheadHeldLogField, len(p.runs)),
			)
		}
		return
	}
	derivationCtx, cancel := context.WithCancel(ctx)
	ahead := &interpretedPlanAhead{options: options, ctx: derivationCtx, cancel: cancel, done: make(chan struct{})}
	p.runs[run] = ahead
	if log := appLogAt(p.app.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
		log.Debug(interpretedAheadStartedMessage,
			logger.Str(interpretedAheadRunLogField, run),
		)
	}
	p.running.Go(func() {
		// The derivation's own context ends with it, whether a join takes
		// the plan or the derivation is discarded, and before done is
		// closed: whoever waited for done finds the context ended.
		defer close(ahead.done)
		defer cancel()
		started := time.Now()
		planning := interpretedPlanningOptions(options)
		planning.Log, planning.Clock, planning.MaxPackBytes = p.app.log, p.app.clk, formatTransferLimits(p.app.cfg.Execution).MaxPackBytes
		ahead.plan, ahead.graphDigest, ahead.err = derivePeerSweep(derivationCtx, planning)
		if ahead.err != nil {
			if log := appLogAt(p.app.log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
				log.Trace(interpretedAheadEndedMessage,
					logger.Err(ahead.err),
					logger.Str(interpretedAheadRunLogField, run),
					logger.Duration(interpretedAheadTookLogField, time.Since(started)),
				)
			}
			return
		}
		if log := appLogAt(p.app.log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
			log.Trace(interpretedAheadDerivedMessage,
				logger.Str(interpretedAheadRunLogField, run),
				logger.Duration(interpretedAheadTookLogField, time.Since(started)),
			)
		}
	})
}

// take answers the plan derived ahead for the join's options, checked
// against the signed carrier, or nil when the join must derive it itself.
// The derivation leaves the map either way: a join takes it once.
func (p *interpretedPlansAhead) take(ctx context.Context, options execution.InterpretedRunOptions) (*peerSweepPlan, error) {
	run := options.Bootstrap.Run
	p.mu.Lock()
	ahead := p.runs[run]
	delete(p.runs, run)
	p.mu.Unlock()
	if ahead == nil {
		return nil, nil
	}
	if differs := ahead.findDifference(options); differs != interpretedAheadSame {
		p.discard(run, ahead)
		if log := appLogAt(p.app.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(interpretedAheadRedoneMessage,
				logger.Str(interpretedAheadRunLogField, run),
				logger.Str(interpretedAheadReasonLogField, differs),
			)
		}
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		p.discard(run, ahead)
		return nil, err
	}
	select {
	case <-ahead.done:
	case <-ctx.Done():
		p.discard(run, ahead)
		return nil, ctx.Err()
	}
	if execution.IsInterpretedMismatch(ahead.err) {
		// The same verified bootstrap gives the same pinned inputs, so the
		// join's own derivation would differ from the signed run the same way.
		if log := appLogAt(p.app.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(interpretedAheadMismatchMessage,
				logger.Err(ahead.err),
				logger.Str(interpretedAheadRunLogField, run),
			)
		}
		return nil, ahead.err
	}
	if ahead.err != nil {
		if log := appLogAt(p.app.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(interpretedAheadRedoneMessage,
				logger.Err(ahead.err),
				logger.Str(interpretedAheadRunLogField, run),
				logger.Str(interpretedAheadReasonLogField, interpretedAheadFailed),
			)
		}
		return nil, nil
	}
	if err := ahead.plan.checkSweepLayout(options.Bootstrap.PlanDigest, ahead.graphDigest, options.Carrier.SemanticGraphDigest); err != nil {
		return nil, errors.Join(err, ahead.plan.close())
	}
	if log := appLogAt(p.app.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
		log.Debug(interpretedAheadTakenMessage,
			logger.Str(interpretedAheadRunLogField, run),
		)
	}
	return ahead.plan, nil
}

// interpretedAheadSame is a derivation started from what the join verified.
const interpretedAheadSame = ""

// findDifference answers what differs between what the derivation was
// started from and the join's options: the bootstrap the join verified, the
// store it reads and the folder it checks out into. It answers
// interpretedAheadSame when nothing does.
func (a *interpretedPlanAhead) findDifference(options execution.InterpretedRunOptions) string {
	switch {
	case a.options.BootstrapOID != options.BootstrapOID || !reflect.DeepEqual(a.options.Bootstrap, options.Bootstrap):
		return interpretedAheadOtherBootstrap
	case a.options.ObjectStoreDir != options.ObjectStoreDir:
		return interpretedAheadOtherStore
	case a.options.CheckoutDir != options.CheckoutDir:
		return interpretedAheadOtherCheckout
	}
	return interpretedAheadSame
}

// Discard removes the derivation of a run no join took.
func (p *interpretedPlansAhead) Discard(run string) {
	p.mu.Lock()
	ahead := p.runs[run]
	delete(p.runs, run)
	p.mu.Unlock()
	if ahead != nil {
		p.discard(run, ahead)
	}
}

// Stop removes every derivation no join took, once each has ended.
func (p *interpretedPlansAhead) Stop() {
	p.mu.Lock()
	runs := p.runs
	p.runs = make(map[string]*interpretedPlanAhead)
	p.mu.Unlock()
	for run, ahead := range runs {
		p.discard(run, ahead)
	}
	p.running.Wait()
}

// discard stops a derivation and removes its checkout once it has ended.
func (p *interpretedPlansAhead) discard(run string, ahead *interpretedPlanAhead) {
	ahead.cancel()
	p.running.Go(func() {
		<-ahead.done
		if ahead.plan == nil {
			return
		}
		if err := ahead.plan.close(); err != nil {
			logbridge.FromZerolog(p.app.log).Warn(interpretedAheadRetainedMessage,
				logger.Err(err),
				logger.Str(interpretedAheadRunLogField, run),
			)
			return
		}
		if log := appLogAt(p.app.log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
			log.Trace(interpretedAheadDiscardedMessage,
				logger.Str(interpretedAheadRunLogField, run),
			)
		}
	})
}
