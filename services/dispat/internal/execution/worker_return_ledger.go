// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// A node settles what it submitted from the signed ledger when the first node
// does not answer, the way it already settles its attempt's finality: the
// first node answers a Result only once the transaction that accepts it and
// decides the attempt is durable (SPEC §28.3), so that transaction in the
// ledger is the answer, whoever reads it.

import (
	"context"
	"fmt"
)

const (
	workerLedgerResultSettledMessage = "result settled by its signed acceptance in the ledger; the first node did not answer"
	workerLedgerResultUnreadMessage  = "the signed ledger could not be read for this result's acceptance"
	workerLedgerContinuationMessage  = "continuation settled from the signed ledger; the first node did not answer"
	workerLedgerNoMailboxError       = "execution: the signed ledger cannot be read without the run's Git mailbox"
)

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

// settleResult answers the Result's receipt when the ledger holds its
// acceptance and the attempt's decision naming it, the transaction the first
// node answers after. Anything else, a read error included, leaves the
// Result unanswered: it is submitted again.
func (l *workerResultLedger) settleResult(ctx context.Context, prepared ChoreographyResultProposal) (ChoreographyReceipt, bool) {
	log := l.worker.Log.With().Str(ChoreographyRunLogField, prepared.Run).Str(ChoreographyTaskLogField, prepared.Task).
		Int(ChoreographyAttemptLogField, prepared.Attempt).Logger()
	if l.task.assignment.Protocol != ChoreographyProtocolVersion ||
		l.task.assignment.GraphRootOID == workerReturnNoIdentity {
		return ChoreographyReceipt{}, workerReturnReceiptUnverified
	}
	query, err := FormatResultReceiptQuery(prepared)
	if err != nil {
		log.Debug().Err(err).Msg(workerLedgerResultUnreadMessage)
		return ChoreographyReceipt{}, workerReturnReceiptUnverified
	}
	receipt, isSettled, err := l.findSettledResult(ctx, query)
	if err != nil {
		log.Debug().Err(err).Msg(workerLedgerResultUnreadMessage)
		return ChoreographyReceipt{}, workerReturnReceiptUnverified
	}
	if isSettled {
		log.Info().Msg(workerLedgerResultSettledMessage)
	}
	return receipt, isSettled
}

func (l *workerResultLedger) findSettledResult(ctx context.Context,
	query ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error) {
	if l.feed == nil {
		feed, err := l.worker.openRunLedger(ctx, l.binding, l.task.assignment.BootstrapOID)
		if err != nil {
			return ChoreographyReceipt{}, workerReturnReceiptUnverified, err
		}
		l.feed = feed
	}
	receipt, found, err := l.feed.LookupReceipt(ctx, query)
	if err != nil || !found || !receipt.Accepted || receipt.Kind != choreographyResultKind {
		return ChoreographyReceipt{}, workerReturnReceiptUnverified, err
	}
	isDecided, err := l.isAttemptDecided(ctx, receipt)
	if err != nil || !isDecided {
		return ChoreographyReceipt{}, workerReturnReceiptUnverified, err
	}
	return receipt, workerReturnReceiptVerified, nil
}

// isAttemptDecided answers whether the attempt's terminal or retry follows
// the acceptance in the same transaction, naming that receipt.
func (l *workerResultLedger) isAttemptDecided(ctx context.Context, receipt ChoreographyReceipt) (bool, error) {
	page, err := l.feed.ReadEvents(ctx, receipt.Cursor, workerReturnEventPageSize)
	if err != nil {
		return workerReturnReceiptUnverified, err
	}
	for _, event := range page.Events {
		if event.Task != receipt.Task || event.Attempt != receipt.Attempt || event.Node != receipt.Node ||
			(event.Kind != ChoreographyTerminal && event.Kind != ChoreographyRetryReady) {
			continue
		}
		return event.ResultReceiptOID == receipt.OID, nil
	}
	return workerReturnReceiptUnverified, nil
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
	log := w.Log.With().Str(ChoreographyRunLogField, run.binding.Run).
		Str(ChoreographyTaskLogField, pending.proposal.Task).Logger()
	if found {
		if !isContinuationReceiptOf(receipt, pending.proposal, query) {
			return workerContinuationOutcome{}, workerReturnReceiptUnverified,
				fmt.Errorf(returnContinuationReceiptInvalidError)
		}
		log.Info().Msg(workerLedgerContinuationMessage)
		return workerContinuationOutcome{reply: ChoreographyContinuationReply{Receipt: receipt, IsAnswered: true}},
			workerReturnReceiptVerified, nil
	}
	if !isClosed || evidenceOID == workerReturnNoIdentity {
		return workerContinuationOutcome{}, workerReturnReceiptUnverified, nil
	}
	log.Info().Msg(workerLedgerContinuationMessage)
	return workerContinuationOutcome{evidenceOID: evidenceOID}, workerReturnReceiptVerified, nil
}
