// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"fmt"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	compiledRetirementMailboxError    = "execution: sealed compiled run has no signed canonical mailbox"
	compiledRetirementMissingRunError = "execution: sealed compiled run lost its pinned return channel"
	compiledRetirementNoPendingClaims = 0
	compiledRetirementNoParkedClaims  = 0
	compiledRetirementCloseMessage    = "a retired interpretation run's private checkout was not removed"
	compiledRetirementRefreshMessage  = "sealed runs could not be read before the drain; the drain settles them"
	compiledRetirementRunLogField     = "run"
	compiledRetirementDirLogField     = "dir"
)

// retireSealedCompiledRun reads retained signed Git finality after the
// first-node HTTPS listener closes. It only removes a run once the signed
// feed is sealed and this node has no unresolved proposal or physical lease.
// A transient listener failure cannot retire a live run.
func (w *Worker) retireSealedCompiledRun(ctx context.Context, run *workerCompiledRun) (bool, error) {
	if run == nil || run.frontier == nil || run.joining {
		return compiledNoSelectionProgress, nil
	}
	if !run.frontier.sealed {
		if run.retainedFeed == nil {
			mailbox, ok := w.Mailbox.(*GitMailbox)
			if !ok {
				return compiledNoSelectionProgress, fmt.Errorf(compiledRetirementMailboxError)
			}
			feed, err := OpenRetainedChoreographyFeed(ctx, RetainedChoreographyFeedOptions{
				Mailbox: mailbox, Binding: run.binding, BootstrapOID: run.bootstrapOID,
				MaxDocumentBytes: w.Report.Limits.MaxManifestBytes,
				MaxTagBytes:      w.Report.Limits.MaxPackBytes})
			if err != nil {
				return compiledNoSelectionProgress, err
			}
			run.retainedFeed = feed
		}
		for {
			page, err := run.retainedFeed.ReadEvents(ctx, run.frontier.Cursor(), compiledEventPageSize)
			if err != nil {
				return compiledNoSelectionProgress, err
			}
			if _, err := w.applyCompiledEventPage(run, page); err != nil {
				return compiledNoSelectionProgress, err
			}
			if !page.More {
				break
			}
		}
	}
	if err := w.settleContinuationsWithoutFirstNode(ctx, run); err != nil {
		return compiledNoSelectionProgress, err
	}
	if !run.frontier.sealed || len(run.pending) != compiledRetirementNoPendingClaims {
		return compiledNoSelectionProgress, nil
	}
	w.claims.Lock()
	for _, claim := range w.claimed {
		if claim.assignment.Run == run.binding.Run {
			w.claims.Unlock()
			return compiledNoSelectionProgress, nil
		}
	}
	w.claims.Unlock()
	for _, claim := range w.pendingReturn {
		if claim.assignment.Run == run.binding.Run {
			return compiledNoSelectionProgress, nil
		}
	}
	if parked := w.parkedReturn[run.binding.Run]; parked != nil &&
		len(parked.entries) != compiledRetirementNoParkedClaims {
		return compiledNoSelectionProgress, nil
	}
	if w.NodeSlots != nil {
		leases, err := w.NodeSlots.Held(ctx)
		if err != nil {
			return compiledNoSelectionProgress, err
		}
		for _, lease := range leases {
			if lease.Intent.Run == run.binding.Run {
				return compiledNoSelectionProgress, nil
			}
		}
	}
	w.returnMu.Lock()
	if w.returnChannels[run.binding.Run] != run.channel {
		w.returnMu.Unlock()
		return compiledNoSelectionProgress, fmt.Errorf(compiledRetirementMissingRunError)
	}
	delete(w.returnChannels, run.binding.Run)
	w.returnMu.Unlock()
	delete(w.compiledRuns, run.binding.Run)
	if unavailable := w.compiledUnavailable[run.binding.Run]; unavailable != nil && unavailable.channel != nil {
		unavailable.channel.client.Close()
	}
	delete(w.compiledUnavailable, run.binding.Run)
	delete(w.parkedReturn, run.binding.Run)
	run.channel.client.Close()
	w.closeRetiredInterpretedRun(run)
	return compiledSelectionProgress, nil
}

// closeRetiredInterpretedRun removes a retired run's private checkout. The run
// has already left this node, so a failure is reported rather than returned:
// the folder holds no state any run still needs, and the next start of a node
// with a state folder removes it.
func (w *Worker) closeRetiredInterpretedRun(run *workerCompiledRun) {
	if run.interpreted == nil || run.interpreted.Close == nil {
		return
	}
	if err := run.interpreted.Close(); err != nil {
		if outputLog := executionLogger(w.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
			outputLog.Warn(compiledRetirementCloseMessage,
				logger.Err(err),
				logger.Str(compiledRetirementRunLogField, run.binding.Run),
				logger.Str(compiledRetirementDirLogField, run.interpreted.Dir))
		}
		return
	}
	run.interpreted = nil
	w.removeRetiredInterpretationCheckouts(run.binding.Run)
}

func (w *Worker) refreshSealedCompiledRuns(ctx context.Context) error {
	var errs []error
	for _, run := range w.compiledRuns {
		if _, err := w.retireSealedCompiledRun(ctx, run); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// settleContinuationsWithoutFirstNode settles this node's continuations from
// the signed feed while the first node does not answer: a continuation's
// lease intent is otherwise held until the run ends, and its pending
// proposal keeps the run from retiring.
func (w *Worker) settleContinuationsWithoutFirstNode(ctx context.Context, run *workerCompiledRun) error {
	for _, pending := range run.pending {
		if pending.continuation == nil {
			continue
		}
		if _, err := w.settleContinuationClaim(ctx, run, pending); err != nil {
			return err
		}
	}
	return nil
}
