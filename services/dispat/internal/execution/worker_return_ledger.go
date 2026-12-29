// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// A node settles what it submitted from the signed ledger when the first node
// does not answer, the way it already settles its attempt's finality: the
// first node answers a Result only once its acceptance and the decision of
// its attempt are durable (SPEC §28.3), so the acceptance and the decision
// that follows it and names it are the answer, whoever reads them. The two
// are usually one transaction; a first node whose transaction was refused
// writes them singly, with other events between.

import (
	"context"
	"errors"
	"fmt"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	workerLedgerResultSettledMessage = "result settled by its signed acceptance in the ledger; the first node did not answer"
	workerLedgerResultUnreadMessage  = "the signed ledger could not be read for this result's acceptance"
	workerLedgerContinuationMessage  = "continuation settled from the signed ledger; the first node did not answer"
	workerLedgerNoMailboxError       = "execution: the signed ledger cannot be read without the run's Git mailbox"
	workerLedgerNoEventCount         = 0
	// workerLedgerContradictedErrorFormat names the decision and the two
	// receipts, and what the operator does about a slot kept for it.
	workerLedgerContradictedErrorFormat = "%w: the %s event names receipt %q, not the accepted Result %q; " +
		"only a faulty first node writes that, so this node keeps the task's slot: check that no process of the " +
		"task is left, then stop the node and remove its node-state folder"
	workerLedgerContradictedError = "execution: the signed ledger decided this attempt by another receipt " +
		"than the Result it accepted"
)

// The report of a Result whose pickup's attempt the ledger decided without it.
const (
	workerReturnDecidedElsewhereError       = "execution: the signed ledger decided the task's attempt without this result"
	workerReturnDecidedElsewhereErrorFormat = "execution: the signed ledger decided the task's attempt by its %s " +
		"event naming receipt %q, not this node's result"
	workerReturnDecidedElsewhereMessage = "the signed ledger decided this task's attempt without this node's result, " +
		"so the node stopped submitting it and released the task's slot; the result's outputs are not used"
	workerReturnDecisionKindLogField    = "decision"
	workerReturnDecisionReceiptLogField = "decisionReceipt"
)

var errResultDecisionContradicted = errors.New(workerLedgerContradictedError)

// workerResultLedger finds one submitted Result's acceptance in the run's
// retained feed. It opens the feed once, at the first unanswered submission,
// and reads it again at each later one.
type workerResultLedger struct {
	worker  *Worker
	task    *claimedTask
	binding ChoreographyRunBinding
	feed    *RetainedChoreographyFeed
}

func (w *Worker) newResultLedger(task *claimedTask, channel *workerReturnChannel) *workerResultLedger {
	return &workerResultLedger{worker: w, task: task, binding: channel.binding}
}

// workerAttemptDecision is what the signed ledger says about the attempt of
// the node's pickup when the first node does not answer its Result.
type workerAttemptDecision int

const (
	// workerAttemptUndecided: no decision yet, or it cannot be read; the
	// Result is submitted again.
	workerAttemptUndecided workerAttemptDecision = iota
	// workerAttemptDecidedByResult: the Result's acceptance and the decision
	// that follows it and names it are its receipt.
	workerAttemptDecidedByResult
	// workerAttemptDecidedElsewhere: the ledger holds no acceptance of the
	// Result, and the pickup's own terminal or retry-ready event decided the
	// attempt by another receipt; no submission can be accepted any more.
	workerAttemptDecidedElsewhere
)

// workerLedgerSettlement is a Result settled from the signed ledger: its
// receipt, or the event that decided its pickup's attempt elsewhere.
type workerLedgerSettlement struct {
	decision workerAttemptDecision
	receipt  ChoreographyReceipt
	event    ChoreographyEvent
}

// settleResult answers the Result's receipt when the ledger holds its
// acceptance and a decision of the attempt that follows it and names it, or
// the decision of the pickup's attempt where the ledger holds no acceptance
// of the Result. Anything else, a read error included, leaves the Result
// unanswered: it is submitted again. A decision that names another receipt
// after the Result's own acceptance is an error: only a faulty first node
// writes it, and the node keeps its slot.
func (l *workerResultLedger) settleResult(ctx context.Context,
	prepared ChoreographyResultProposal) (workerLedgerSettlement, error) {
	log := l.worker.Log.With().Str(ChoreographyRunLogField, prepared.Run).Str(ChoreographyTaskLogField, prepared.Task).
		Int(ChoreographyAttemptLogField, prepared.Attempt).Logger()
	if l.task.assignment.Protocol != ChoreographyProtocolVersion ||
		l.task.assignment.GraphRootOID == workerReturnNoIdentity {
		return workerLedgerSettlement{}, nil
	}
	query, err := FormatResultReceiptQuery(prepared)
	if err != nil {
		if outputLog := executionLogger(log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(workerLedgerResultUnreadMessage,
				logger.Err(err))
		}
		return workerLedgerSettlement{}, nil
	}
	settlement, err := l.findSettledResult(ctx, query)
	if errors.Is(err, errResultDecisionContradicted) {
		return workerLedgerSettlement{}, err
	}
	if err != nil {
		if outputLog := executionLogger(log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(workerLedgerResultUnreadMessage,
				logger.Err(err))
		}
		return workerLedgerSettlement{}, nil
	}
	if settlement.decision == workerAttemptDecidedByResult {
		if outputLog := executionLogger(log, logger.LevelInfo); outputLog.IsEnabled(logger.LevelInfo) {
			outputLog.Info(workerLedgerResultSettledMessage)
		}
	}
	return settlement, nil
}

func (l *workerResultLedger) findSettledResult(ctx context.Context,
	query ChoreographyReceiptQuery) (workerLedgerSettlement, error) {
	if l.feed == nil {
		feed, err := l.worker.openRunLedger(ctx, l.binding, l.task.assignment.BootstrapOID)
		if err != nil {
			return workerLedgerSettlement{}, err
		}
		l.feed = feed
	}
	receipt, found, err := l.feed.LookupReceipt(ctx, query)
	if err != nil {
		return workerLedgerSettlement{}, err
	}
	if !found || !receipt.Accepted || receipt.Kind != choreographyResultKind {
		return l.isAttemptDecided(ctx, ChoreographyEventCursor{}, ChoreographyReceipt{})
	}
	return l.isAttemptDecided(ctx, receipt.Cursor, receipt)
}

// isAttemptDecided reads the ledger from the cursor for the attempt's first
// terminal or retry-ready event: after the Result's acceptance where the
// ledger holds one, otherwise from the root for that of the node's pickup.
// It reads page after page until it finds that decision, the feed's end or
// the run's seal: a busy run writes other events between an acceptance and
// a decision written singly. The run is sealed only once every admitted
// claim is decided, so the pickup's own decision precedes the seal; the seal
// alone decides nothing.
func (l *workerResultLedger) isAttemptDecided(ctx context.Context, cursor ChoreographyEventCursor,
	accepted ChoreographyReceipt) (workerLedgerSettlement, error) {
	pickupID := l.task.slotLease.Intent.PickupID
	if accepted.OID == workerReturnNoIdentity && pickupID == workerReturnNoIdentity {
		return workerLedgerSettlement{}, nil
	}
	for {
		if err := ctx.Err(); err != nil {
			return workerLedgerSettlement{}, err
		}
		page, err := l.feed.ReadEvents(ctx, cursor, workerReturnEventPageSize)
		if err != nil {
			return workerLedgerSettlement{}, err
		}
		for _, event := range page.Events {
			if event.Kind == ChoreographyRunSealed {
				return workerLedgerSettlement{}, nil
			}
			if !l.isAttemptDecision(event, accepted) {
				continue
			}
			return decideFromAttemptEvent(event, accepted)
		}
		if !page.More || len(page.Events) == workerLedgerNoEventCount || page.Cursor == cursor {
			return workerLedgerSettlement{}, nil
		}
		cursor = page.Cursor
	}
}

// isAttemptDecision is whether the event is a terminal or retry-ready event
// of the attempt: of its pickup where the Result has no acceptance.
func (l *workerResultLedger) isAttemptDecision(event ChoreographyEvent, accepted ChoreographyReceipt) bool {
	if event.Kind != ChoreographyTerminal && event.Kind != ChoreographyRetryReady {
		return false
	}
	task, attempt, node := l.task.assignment.Task, l.task.assignment.Attempt, l.worker.Node
	if accepted.OID != workerReturnNoIdentity {
		task, attempt, node = accepted.Task, accepted.Attempt, accepted.Node
	}
	if event.Task != task || event.Attempt != attempt || event.Node != node {
		return false
	}
	return accepted.OID != workerReturnNoIdentity || event.PickupID == l.task.slotLease.Intent.PickupID
}

// decideFromAttemptEvent settles the Result by the attempt's decision.
func decideFromAttemptEvent(event ChoreographyEvent, accepted ChoreographyReceipt) (workerLedgerSettlement, error) {
	if accepted.OID == workerReturnNoIdentity {
		if event.TaskOID == workerReturnNoIdentity {
			return workerLedgerSettlement{}, nil
		}
		return workerLedgerSettlement{decision: workerAttemptDecidedElsewhere, event: event}, nil
	}
	if event.ResultReceiptOID != accepted.OID {
		return workerLedgerSettlement{}, fmt.Errorf(workerLedgerContradictedErrorFormat, errResultDecisionContradicted,
			event.Kind, event.ResultReceiptOID, accepted.OID)
	}
	return workerLedgerSettlement{decision: workerAttemptDecidedByResult, receipt: accepted}, nil
}

// openRunLedger opens the retained feed of a run this node takes part in.
func (w *Worker) openRunLedger(ctx context.Context, binding ChoreographyRunBinding,
	bootstrapOID string) (*RetainedChoreographyFeed, error) {
	mailbox, ok := w.Mailbox.(*GitMailbox)
	if !ok {
		return nil, fmt.Errorf(workerLedgerNoMailboxError)
	}
	return OpenRetainedChoreographyFeed(ctx, RetainedChoreographyFeedOptions{
		Mailbox: mailbox, Binding: binding, BootstrapOID: bootstrapOID,
		MaxDocumentBytes: w.Report.Limits.MaxManifestBytes,
		MaxTagBytes:      w.Report.Limits.MaxPackBytes})
}

// settleContinuationByLedger settles a continuation whose outcome the first
// node did not answer from the signed ledger alone: granted or refused by
// the claim or refusal event that binds it, otherwise released once the
// ledger shows its finished task's package settled without it or the run
// sealed, after which no transaction can carry it.
func (w *Worker) settleContinuationByLedger(ctx context.Context, run *workerCompiledRun,
	pending *workerCompiledClaim, query ChoreographyReceiptQuery) (workerContinuationOutcome, bool, error) {
	// The frontier is read before the ledger: the lookup below reads a head
	// at least as new, so the claim, had that settlement carried it, is there.
	isClosed := run.frontier.sealed || run.frontier.IsTaskPackageSettled(pending.continuation.finished)
	evidenceOID := run.frontier.Cursor().OID
	if run.retainedFeed == nil {
		feed, err := w.openRunLedger(ctx, run.binding, run.bootstrapOID)
		if err != nil {
			return workerContinuationOutcome{}, workerReturnReceiptUnverified, err
		}
		run.retainedFeed = feed
	}
	receipt, found, err := run.retainedFeed.LookupReceipt(ctx, query)
	if err != nil {
		return workerContinuationOutcome{}, workerReturnReceiptUnverified, err
	}
	// The caller says how it was settled, granted or released: the first
	// node did not answer, or answered that it holds no receipt.
	if found {
		if !isContinuationReceiptOf(receipt, pending.proposal, query) {
			return workerContinuationOutcome{}, workerReturnReceiptUnverified,
				fmt.Errorf(returnContinuationReceiptInvalidError)
		}
		return workerContinuationOutcome{reply: ChoreographyContinuationReply{Receipt: receipt, IsAnswered: true}},
			workerReturnReceiptVerified, nil
	}
	if !isClosed || evidenceOID == workerReturnNoIdentity {
		return workerContinuationOutcome{}, workerReturnReceiptUnverified, nil
	}
	return workerContinuationOutcome{evidenceOID: evidenceOID}, workerReturnReceiptVerified, nil
}
