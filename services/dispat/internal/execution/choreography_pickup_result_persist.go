// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	choreographyPickupResultNoIdentity         = ""
	choreographyPickupResultTaskTipError       = "execution: pickup result has no canonical task ref to fence"
	choreographyPickupResultReceiptEncodeError = "execution: pickup result proposal cannot be encoded: %w"
	choreographyPickupResultFallbackMessage    = "result settlement transaction refused; writing the result's acceptance alone"
	choreographyPickupResultUndecidedMessage   = "result decision could not be prepared; writing the result's acceptance alone"
)

// ChoreographySettledResultRequest asks for a Result's acceptance and, when
// Decide answers one, its attempt's decision in the same ledger transaction
// (§28.4). Decide sees the verified Result before anything is written.
type ChoreographySettledResultRequest struct {
	Proposal ChoreographyResultProposal
	Payload  *os.File
	Decide   func(Result) (ChoreographyDecision, bool)
}

type choreographyPickupResultRequest struct {
	Proposal ChoreographyResultProposal
	Digest   string
	Outputs  []gitx.TreeEntry
	Result   Result
	Decide   func(Result) (ChoreographyDecision, bool)
}

// PersistSettledResult answers the Result's receipt and, when the Result's
// decision was written with it, the decision commit; an empty decision means
// the attempt is decided later exactly as for PersistResult.
func (g *GitChoreographyPersist) PersistSettledResult(ctx context.Context,
	request ChoreographySettledResultRequest) (ChoreographyReceipt, string, error) {
	return g.persistResult(ctx, request)
}

// persistPickupResult records one physical pickup without assigning the
// logical task's canonical ref to that pickup. A later older worker can thus
// return after a successor Claim, and a losing Result cannot replace the
// winning finished branch. The ledger carries the exact signed receipt as a
// secondary parent while a no-op task CAS fences the observed task tip.
//
// When the caller decides the attempt from the verified Result, the
// decision follows the acceptance in one transaction: the Result's output
// was imported and verified above, so its durability holds no later than
// the terminal that names it. A transaction the remote refuses falls back
// to the acceptance alone; the decision is then written later, as before.
func (g *GitChoreographyPersist) persistPickupResult(ctx context.Context,
	request choreographyPickupResultRequest) (ChoreographyReceipt, string, error) {
	p, digest := request.Proposal, request.Digest
	m := g.opts.Mailbox
	taskTip, err := m.readRemoteTip(ctx, p.Branch)
	if err != nil {
		return ChoreographyReceipt{}, choreographyPickupResultNoIdentity, err
	}
	if taskTip == choreographyPickupResultNoIdentity {
		return ChoreographyReceipt{}, choreographyPickupResultNoIdentity, fmt.Errorf(choreographyPickupResultTaskTipError)
	}
	g.mu.Lock()
	err = g.syncLedgerLocked(ctx)
	if err != nil {
		g.mu.Unlock()
		return ChoreographyReceipt{}, choreographyPickupResultNoIdentity, err
	}
	for _, index := range g.taskEvents[p.Task] {
		event := g.events[index]
		if event.Kind == ChoreographyCancelIssued && event.PriorTaskOID == p.ClaimOID {
			g.mu.Unlock()
			return ChoreographyReceipt{}, choreographyPickupResultNoIdentity, fmt.Errorf(choreographyBrokerResultDoesNotAnswerTheActiveClaimError)
		}
	}
	g.mu.Unlock()
	document, err := json.Marshal(p)
	if err != nil {
		return ChoreographyReceipt{}, choreographyPickupResultNoIdentity, fmt.Errorf(choreographyPickupResultReceiptEncodeError, err)
	}
	receiptOID := g.pendingResultReceiptOID(digest)
	if receiptOID == choreographyPickupResultNoIdentity {
		receiptOID, err = m.commitMessage(ctx, choreographyResultKind, document,
			[]string{p.ClaimOID, p.ResultDigest}, request.Outputs)
		if err != nil {
			return ChoreographyReceipt{}, choreographyPickupResultNoIdentity, err
		}
	}
	accepted := choreographyLedgerMutation{
		Identity: digest, TaskBranch: p.Branch,
		OldTaskOID: taskTip, NewTaskOID: taskTip,
		Event: ChoreographyEvent{Kind: ChoreographyResultAccepted,
			Task: p.Task, Attempt: p.Attempt, Node: p.Node,
			TaskOID: taskTip, PriorTaskOID: taskTip,
			ResultReceiptOID: receiptOID, ClaimOID: p.ClaimOID,
			PickupID: p.PickupID, ProposalDigest: digest,
			ProposalID: p.ProposalID, OutputOID: p.ResultDigest,
			GraphRootOID: g.opts.GraphRootOID},
	}
	decisionOID, err := g.persistAcceptedPickupResult(ctx, request, accepted)
	if err != nil {
		return ChoreographyReceipt{}, choreographyPickupResultNoIdentity, err
	}
	return ChoreographyReceipt{ChoreographyRunBinding: p.ChoreographyRunBinding,
		Kind: choreographyResultKind, Task: p.Task, Attempt: p.Attempt,
		Node: p.Node, Branch: p.Branch, ProposalID: p.ProposalID,
		ProposalDigest: digest, OID: receiptOID,
		GraphRootOID: g.opts.GraphRootOID, PickupID: p.PickupID,
		Accepted: choreographyGitReceiptAccepted, Cursor: g.acceptedCursor(digest)}, decisionOID, nil
}

// persistAcceptedPickupResult writes the acceptance, with the attempt's
// decision when the caller decided it, and answers the decision commit.
func (g *GitChoreographyPersist) persistAcceptedPickupResult(ctx context.Context,
	request choreographyPickupResultRequest, accepted choreographyLedgerMutation) (string, error) {
	decision, mutation, isDecided, err := g.prepareResultDecision(ctx, request, accepted)
	if err != nil {
		// The decision is optional here: the coordinator decides the attempt
		// from the accepted Result later, with its own read retry.
		if outputLog := executionLogger(g.opts.Mailbox.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(choreographyPickupResultUndecidedMessage,
				logger.Err(err),
				logger.Str(ChoreographyRunLogField, g.opts.Binding.Run),
				logger.Str(ChoreographyTaskLogField, request.Proposal.Task))
		}
		return choreographyPickupResultNoIdentity, g.persistAtomic(ctx, accepted)
	}
	if !isDecided {
		return choreographyPickupResultNoIdentity, g.persistAtomic(ctx, accepted)
	}
	err = g.persistChain(ctx, []choreographyLedgerMutation{accepted, mutation})
	if err == nil {
		return mutation.NewTaskOID, nil
	}
	if !errors.Is(err, errChoreographyAtomicRefused) {
		return choreographyPickupResultNoIdentity, err
	}
	if outputLog := executionLogger(g.opts.Mailbox.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(choreographyPickupResultFallbackMessage,
			logger.Err(err),
			logger.Str(ChoreographyRunLogField, g.opts.Binding.Run),
			logger.Str(ChoreographyTaskLogField, decision.Task))
	}
	return choreographyPickupResultNoIdentity, g.persistAtomic(ctx, accepted)
}

// prepareResultDecision builds the decision event that follows the Result's
// acceptance, when the caller decides the attempt now: a success only, so no
// retry can follow it.
func (g *GitChoreographyPersist) prepareResultDecision(ctx context.Context,
	request choreographyPickupResultRequest, accepted choreographyLedgerMutation) (ChoreographyDecision,
	choreographyLedgerMutation, bool, error) {
	if request.Decide == nil {
		return ChoreographyDecision{}, choreographyLedgerMutation{}, false, nil
	}
	if pending, found := g.pendingTransactionOf(accepted.Identity); found && pending == choreographyLedgerSingleEventCount {
		return ChoreographyDecision{}, choreographyLedgerMutation{}, false, nil
	}
	decision, isDecided := request.Decide(request.Result)
	if !isDecided {
		return ChoreographyDecision{}, choreographyLedgerMutation{}, false, nil
	}
	decision.ResultOID = accepted.Event.ResultReceiptOID
	if !decision.Succeeded || decision.Retry || decision.PackageOutcome != choreographyPickupResultNoIdentity ||
		decision.Task != request.Proposal.Task || decision.Attempt != request.Proposal.Attempt ||
		decision.Node != request.Proposal.Node || decision.Branch != request.Proposal.Branch {
		return ChoreographyDecision{}, choreographyLedgerMutation{}, false, fmt.Errorf(choreographyGitInvalidTaskDecisionError)
	}
	document, err := json.Marshal(decision)
	if err != nil {
		return ChoreographyDecision{}, choreographyLedgerMutation{}, false, err
	}
	sum := sha256.Sum256(document)
	outputOID, outputEntries, err := g.decisionOutputEntries(ctx, decision)
	if err != nil {
		return ChoreographyDecision{}, choreographyLedgerMutation{}, false, err
	}
	mutation, err := g.preparePickupDecisionMutation(ctx, choreographyPickupDecisionOptions{
		Decision: decision, Document: document, Identity: hex.EncodeToString(sum[:]),
		Spec: g.tasks[decision.Task], OutputOID: outputOID, OutputEntries: outputEntries,
		Proposal: request.Proposal, TaskTip: accepted.NewTaskOID})
	if err != nil {
		return ChoreographyDecision{}, choreographyLedgerMutation{}, false, err
	}
	return decision, mutation, true, nil
}
