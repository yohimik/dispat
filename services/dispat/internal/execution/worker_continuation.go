// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/kit/pkg/logger"
)

// A node that finishes a task sends one claim proposal for its next task
// with the Result, its continuation (SPEC §28.3). The compiled run, its
// frontier and its pending proposals belong to the poll goroutine, so the
// task goroutine that returns the Result asks that goroutine for the
// continuation (continuationRequests) and hands the answer back through the
// pending proposal's own outcome channel; the poll goroutine settles it as it
// settles any pending proposal. A continuation that is refused, answered as
// not decided or never answered is released and never sent again: the node
// proposes as usual, so a share the first node reads differently costs one
// refusal per finished task at most.
const (
	// continuationRequestWait bounds how long a finished task waits for the
	// poll goroutine to take its continuation request before it returns the
	// Result alone.
	continuationRequestWait = 50 * time.Millisecond

	continuationReasonReadied = "settlement makes exactly this task ready"
	continuationReasonShare   = "this node's share of the ready tasks"

	continuationAttachedMessage   = "continuation attached to the result"
	continuationJoinedMessage     = "result joined its continuation request"
	continuationUnsentMessage     = "result was not sent; its reserved continuation is released"
	continuationReserveLogField   = "reserve"
	continuationWaitedLogField    = "waited"
	continuationNotAttachedReason = "continuation not attached"
	continuationAnsweredMessage   = "continuation answered"
	continuationUnsettledMessage  = "continuation outcome unknown; resubmitting the same result and continuation"
	continuationReleasedMessage   = "continuation released; the node proposes as usual"
	continuationUnansweredMessage = "continuation left unanswered: the first node holds no receipt and the signed ledger shows its result's settlement did not carry it"
	// continuationClaimedByLedgerMessage is a continuation the first node
	// answered it holds no receipt for, granted by its claim in the ledger.
	continuationClaimedByLedgerMessage = "continuation granted by its claim in the signed ledger; the first node holds no receipt"
	continuationVerifiedMessage        = "continuation claim verified against the signed feed"
	continuationMismatchMessage        = "continuation claim does not bind the input identity this node derives; the task is not run"
	continuationReportFailedMsg        = "the continuation that was not run could not be reported"
	continuationOutcomeLogField        = "outcome"
	continuationTargetLogField         = "continuation"
	continuationGrantedOutcome         = "granted"
	continuationRefusedOutcome         = "refused"
	continuationNotDecidedOutcome      = "not decided"
	continuationNotSentOutcome         = "not sent"

	continuationClaimWaitErrorFormat = "execution: continuation claim of task %s is not in the signed feed at its receipt's position"
)

// workerContinuationReturnx is a first-node return path that carries a
// continuation with a Result.
type workerContinuationReturnx interface {
	SubmitResultWithContinuation(context.Context, ChoreographyResultProposal, io.ReadSeeker,
		ChoreographyClaimProposal) (ChoreographyReceipt, ChoreographyContinuationReply, error)
}

// workerContinuationRequest asks the poll goroutine for the continuation of
// a finished task; reply is buffered and always answered once taken.
type workerContinuationRequest struct {
	task  *claimedTask
	reply chan *workerContinuationOffer
}

// workerContinuationOffer is a continuation the poll goroutine prepared and
// reserved; the task goroutine sends it and reports its outcome.
type workerContinuationOffer struct {
	proposal ChoreographyClaimProposal
	outcome  chan<- workerContinuationOutcome
}

// workerContinuationOutcome is what became of a sent continuation.
type workerContinuationOutcome struct {
	reply ChoreographyContinuationReply
	// isUnknown marks a submission that ended without any answer: the
	// continuation may still have been admitted, so only its receipt, or
	// the finished task's settlement without it, settles it.
	isUnknown bool
	// isUnsent marks a continuation whose proposal was never handed to the
	// return client: its Result was not sent, so nothing was admitted and it
	// is released at once. evidenceOID is then the signed ledger head the
	// proposal was built against, which the slot journal records.
	isUnsent bool
	// evidenceOID is the signed object that shows the continuation was not
	// admitted when the first node did not decide it: the Result receipt,
	// or the Cancel that withdrew the Result.
	evidenceOID string
}

// workerContinuationState is a pending proposal's continuation part.
type workerContinuationState struct {
	outcome  chan workerContinuationOutcome
	answered *workerContinuationOutcome
	// isAnswerLogged says the answer was logged. An answer is settled again
	// at each poll until it is settled, as a grant whose claim the feed has
	// not applied yet is, or a continuation not sent whose release failed,
	// and is logged at the first.
	isAnswerLogged bool
	// finished is the task whose Result the continuation accompanies.
	finished string
}

// requestContinuation asks the poll goroutine for a continuation of a task
// that finished successfully, or answers nil.
func (w *Worker) requestContinuation(ctx context.Context, task *claimedTask, status string,
	channel *workerReturnChannel) *workerContinuationOffer {
	if status != StatusSucceeded || task.assignment.GraphRootOID == workerReturnNoIdentity ||
		w.continuationRequests == nil {
		return nil
	}
	if _, ok := channel.client.(workerContinuationReturnx); !ok {
		return nil
	}
	request := &workerContinuationRequest{task: task, reply: make(chan *workerContinuationOffer, 1)}
	wait := time.NewTimer(continuationRequestWait)
	defer wait.Stop()
	select {
	case w.continuationRequests <- request:
	case <-wait.C:
		return nil
	case <-ctx.Done():
		return nil
	}
	return <-request.reply
}

// workerContinuationAhead is a continuation request made while the Result's
// pack is still being written and published.
type workerContinuationAhead struct {
	reply   chan *workerContinuationOffer
	offer   *workerContinuationOffer
	isTaken bool
}

// requestContinuationAhead asks for the continuation of a task whose Result
// commit is signed, on its own goroutine, so the lease intent is reserved
// while the Result's pack is written and published. Its Result is prepared
// at that point (SPEC §28.3: a hand-over needs only that the command has
// ended and "its Result is prepared"), and the proposal is sent only with
// the Result, after the reservation is durable.
func (w *Worker) requestContinuationAhead(ctx context.Context, task *claimedTask, status string,
	channel *workerReturnChannel) *workerContinuationAhead {
	task.markResultPrepared()
	ahead := &workerContinuationAhead{reply: make(chan *workerContinuationOffer, 1)}
	go func() { ahead.reply <- w.requestContinuation(ctx, task, status, channel) }()
	return ahead
}

// take waits for the continuation request; the offer it answers must be
// handed to the return client (handOver) or settled by abandon.
func (a *workerContinuationAhead) take(w *Worker, task *claimedTask) *workerContinuationOffer {
	if !a.isTaken {
		started := time.Now()
		a.offer, a.isTaken = <-a.reply, true
		if a.offer != nil {
			if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
				outputLog.Debug(continuationJoinedMessage,
					logger.Str(ChoreographyRunLogField, task.assignment.Run),
					logger.Str(ChoreographyTaskLogField, task.assignment.Task),
					logger.Str(continuationTargetLogField, a.offer.proposal.Task),
					logger.Duration(continuationWaitedLogField, time.Since(started)))
			}
		}
	}
	return a.offer
}

// handOver answers the offer to send with the Result, or nil, and leaves
// nothing for abandon to settle: from here the submission settles it.
func (a *workerContinuationAhead) handOver(w *Worker, task *claimedTask) *workerContinuationOffer {
	offer := a.take(w, task)
	a.offer = nil
	return offer
}

// abandon settles a reserved continuation whose Result was never sent, and
// so whose proposal never left this node, as not sent: the poll goroutine
// releases its lease intent, its in-process slot and its pending entry at
// once. A continuation handed to the return client is settled by its
// submission instead.
func (a *workerContinuationAhead) abandon(w *Worker, task *claimedTask) {
	offer := a.take(w, task)
	if offer == nil {
		return
	}
	a.offer = nil
	if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(continuationUnsentMessage,
			logger.Str(ChoreographyRunLogField, task.assignment.Run),
			logger.Str(ChoreographyTaskLogField, task.assignment.Task),
			logger.Str(continuationTargetLogField, offer.proposal.Task))
	}
	offer.outcome <- workerContinuationOutcome{isUnsent: true, evidenceOID: offer.proposal.ExpectedLedgerOID}
	w.notifyFeed()
}

// serveContinuationRequest runs on the poll goroutine.
func (w *Worker) serveContinuationRequest(ctx context.Context, request *workerContinuationRequest) {
	offer, err := w.offerContinuation(ctx, request.task)
	if err != nil {
		if outputLog := executionLogger(w.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
			outputLog.Warn(continuationNotAttachedReason,
				logger.Err(err),
				logger.Str(ChoreographyRunLogField, request.task.assignment.Run),
				logger.Str(ChoreographyTaskLogField, request.task.assignment.Task))
		}
	}
	request.reply <- offer
}

// offerContinuation picks the finished task's continuation target, builds
// its proposal and reserves its lease intent exactly as an ordinary
// proposal's, and registers it as this node's pending proposal for the task.
func (w *Worker) offerContinuation(ctx context.Context, finished *claimedTask) (*workerContinuationOffer, error) {
	run := w.compiledRuns[finished.assignment.Run]
	if ctx.Err() != nil || run == nil || run.joining || run.frontier == nil || run.isQuarantined ||
		run.interpreted != nil || run.claimRefresh != nil || run.membershipEpoch == compiledMissingIdentity ||
		run.channel == nil || !w.isStateOwned() || finished.hasHandedOverAheadSlot() {
		return nil, nil
	}
	if _, ok := run.channel.client.(workerContinuationReturnx); !ok {
		return nil, nil
	}
	target, isReadiedAlone, found := run.frontier.ContinuationTarget(finished.assignment.Task, func(name string) bool {
		return run.pending[name] == nil && run.parked[name].scope == compiledMissingIdentity
	})
	if !found {
		return nil, nil
	}
	why := continuationReasonShare
	if isReadiedAlone {
		why = continuationReasonReadied
	}
	selected, err := run.frontier.SelectContinuation(target)
	if err != nil {
		return nil, err
	}
	claim, err := w.prepareContinuationProposal(run, selected)
	if err != nil {
		run.frontier.ReturnContinuation(target)
		return nil, err
	}
	reserveStarted := time.Now()
	reservation, err := w.reserveContinuationLease(ctx, run, selected, claim, finished)
	if err != nil || reservation != compiledReservationHeld {
		run.frontier.ReturnContinuation(target)
		return nil, err
	}
	outcome := make(chan workerContinuationOutcome, 1)
	claim.continuation = &workerContinuationState{outcome: outcome, finished: finished.assignment.Task}
	// The checkout is made while the first node decides the continuation.
	claim.checkout = w.materializeContinuationAhead(ctx, run, selected, finished)
	run.pending[target] = claim
	if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(continuationAttachedMessage,
			logger.Str(ChoreographyRunLogField, run.binding.Run),
			logger.Str(ChoreographyTaskLogField, finished.assignment.Task),
			logger.Str(continuationTargetLogField, target),
			logger.Str(ChoreographyReasonLogField, why),
			logger.Str(ChoreographyPickupLogField, claim.proposal.PickupID),
			logger.Duration(continuationReserveLogField, time.Since(reserveStarted)))
	}
	return &workerContinuationOffer{proposal: claim.proposal, outcome: outcome}, nil
}

// reserveContinuationLease reserves a continuation's lease intent on a free
// slot as for an ordinary proposal, or else on the finished task's lease
// weight by the lease hand-over.
func (w *Worker) reserveContinuationLease(ctx context.Context, run *workerCompiledRun,
	selected ChoreographyReadyTask, claim *workerCompiledClaim, finished *claimedTask) (compiledReservation, error) {
	reservation, err := w.reserveCompiledProposal(ctx, run, selected, claim)
	if err != nil || reservation == compiledReservationHeld {
		return reservation, err
	}
	return w.reserveHandedOverProposal(ctx, run, selected, claim, finished)
}

// prepareContinuationProposal builds the signed continuation: an ordinary
// proposal whose input identity is left for the claim to bind.
func (w *Worker) prepareContinuationProposal(run *workerCompiledRun,
	selected ChoreographyReadyTask) (*workerCompiledClaim, error) {
	tipOID := run.frontier.ContinuationTipOID(selected.Spec.Task)
	intent := NodeSlotIntent{Run: run.binding.Run, Task: selected.Spec.Task,
		Attempt: selected.Attempt, Weight: selected.Spec.Weight,
		PickupID: newChoreographyPickupIDForMode(run.bootstrap.Mode)}
	leaseID := nodeSlotLeaseID(intent)
	proposal := ChoreographyClaimProposal{ChoreographyRunBinding: run.binding,
		Task: selected.Spec.Task, Attempt: selected.Attempt, Node: w.Node,
		PickupID: intent.PickupID, Branch: selected.Spec.Branch, ExpectedOID: tipOID,
		ExpectedLedgerOID: run.frontier.Cursor().OID,
		GraphRootOID:      run.rootOID, MembershipEpochOID: run.membershipEpoch,
		CapacityAuthorityID: w.Report.AuthorityID,
		LeaseIntentID:       leaseID, LeaseWeight: selected.Spec.Weight,
		TemplateDigest: selected.Spec.TemplateDigest, Continuation: true,
		ProposalID: returnProposalID(returnProposalIdentity{Kind: choreographyClaimKind,
			Run: run.binding.Run, Task: selected.Spec.Task, Attempt: selected.Attempt,
			OID: tipOID + run.frontier.Cursor().OID + leaseID})}
	if len(w.JoinIdentityKey) != compiledNoJoinKeyBytes {
		if err := SignChoreographyClaimProposal(&proposal, w.JoinIdentityKey); err != nil {
			return nil, err
		}
	}
	return &workerCompiledClaim{proposal: proposal}, nil
}

// submitResultWithContinuation submits the Result with its continuation
// until both are answered. An unknown outcome of either resubmits the same
// pair: the first node looks the continuation's receipt up before it judges
// anything, so the answer is the claim or its durable refusal.
func (w *Worker) submitResultWithContinuation(ctx context.Context, task *claimedTask,
	channel *workerReturnChannel, prepared ChoreographyResultProposal, payload io.ReadSeeker,
	offer *workerContinuationOffer) (ChoreographyReceipt, error) {
	client := channel.client.(workerContinuationReturnx)
	ledger := w.newResultLedger(task, channel)
	outcome := workerContinuationOutcome{isUnknown: true}
	defer func() {
		offer.outcome <- outcome
		w.notifyFeed()
	}()
	for {
		receipt, reply, err := client.SubmitResultWithContinuation(ctx, prepared, payload, offer.proposal)
		if err == nil && !reply.IsUnsettled {
			outcome = workerContinuationOutcome{reply: reply, evidenceOID: receipt.OID}
			return receipt, nil
		}
		if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(continuationUnsettledMessage,
				logger.Err(err),
				logger.Str(ChoreographyRunLogField, prepared.Run),
				logger.Str(ChoreographyTaskLogField, prepared.Task),
				logger.Str(continuationTargetLogField, offer.proposal.Task))
		}
		if err != nil && ctx.Err() == nil && w.acknowledgeResultWithdrawal(ctx, task, task.claimed, w.Log) {
			// The Result lost its task ref to a Cancel, so it was never
			// accepted and no settlement can carry the continuation.
			withdrawn, _, _ := task.readProgress()
			if withdrawn == workerReturnNoIdentity {
				withdrawn = task.claimed
			}
			outcome = workerContinuationOutcome{evidenceOID: withdrawn}
			return ChoreographyReceipt{}, errResultWithdrawn
		}
		// The Result settled in the ledger is answered; its continuation's
		// outcome stays unknown and is settled by its own receipt. An
		// attempt decided without the Result carries no continuation, as a
		// withdrawn one does.
		settlement, settleErr := ledger.settleResult(ctx, prepared)
		if settleErr != nil {
			return ChoreographyReceipt{}, settleErr
		}
		switch settlement.decision {
		case workerAttemptDecidedByResult:
			return settlement.receipt, nil
		case workerAttemptDecidedElsewhere:
			outcome = workerContinuationOutcome{evidenceOID: settlement.event.TaskOID}
			return ChoreographyReceipt{}, &resultDecidedElsewhereError{decision: settlement.event}
		}
		select {
		case <-ctx.Done():
			return ChoreographyReceipt{}, fmt.Errorf(workerReturnResultUnsettledErrorFormat, ctx.Err())
		case <-time.After(minimumPollInterval):
		}
	}
}

// settleContinuationClaim is settleCompiledClaim for a continuation: it
// reads the outcome the task goroutine reported and acts on it.
func (w *Worker) settleContinuationClaim(ctx context.Context, run *workerCompiledRun,
	pending *workerCompiledClaim) (compiledClaimSettlement, error) {
	state := pending.continuation
	if state.answered == nil {
		select {
		case outcome := <-state.outcome:
			state.answered = &outcome
		default:
			return compiledClaimUnsettled, nil
		}
	}
	outcome := *state.answered
	logAnswer := func(outcome, reason string) {
		if state.isAnswerLogged {
			return
		}
		state.isAnswerLogged = true
		if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			fields := []logger.Field{logger.Str(ChoreographyRunLogField, run.binding.Run),
				logger.Str(ChoreographyTaskLogField, pending.proposal.Task), logger.Str(continuationOutcomeLogField, outcome)}
			if outcome == continuationRefusedOutcome {
				fields = append(fields, logger.Str(choreographyContinuationReasonLogField, reason))
			}
			outputLog.Debug(continuationAnsweredMessage, fields...)
		}
	}
	if outcome.isUnsent {
		logAnswer(continuationNotSentOutcome, "")
		evidenceOID := outcome.evidenceOID
		if evidenceOID == workerReturnNoIdentity {
			evidenceOID = run.frontier.Cursor().OID
		}
		return w.releaseContinuation(ctx, run, pending, evidenceOID)
	}
	if outcome.isUnknown {
		query, err := FormatClaimReceiptQuery(pending.proposal)
		if err != nil {
			return compiledClaimUnsettled, err
		}
		resolved, isResolved, err := w.resolveUnknownContinuation(ctx, run, pending, query)
		if !isResolved {
			return compiledClaimUnsettled, err
		}
		outcome = resolved
		state.answered = &outcome
	}
	receipt := outcome.reply.Receipt
	switch {
	case !outcome.reply.IsAnswered:
		logAnswer(continuationNotDecidedOutcome, "")
		return w.releaseContinuation(ctx, run, pending, outcome.evidenceOID)
	case receipt.Refused:
		logAnswer(continuationRefusedOutcome, receipt.RefusalReason)
		if refresh, err := run.prepareClaimRefresh(pending.proposal, receipt); err == nil {
			run.claimRefresh = refresh
		}
		return w.releaseContinuation(ctx, run, pending, receipt.FenceOID)
	}
	logAnswer(continuationGrantedOutcome, "")
	return w.settleGrantedContinuation(ctx, run, pending, receipt)
}

// resolveUnknownContinuation asks the first node for the receipt of a
// continuation whose submission ended without an answer, and reads the
// signed ledger when the first node cannot answer.
//
// A first node that answers it holds no receipt settles nothing by itself:
// that answer is unsigned, and anything answering on the return address can
// give it. Once the finished task's package settlement, or the run's seal,
// is in the feed, the node reads the claim from the signed ledger at a head
// at least as new (SPEC §28: a continuation that is "left unanswered"
// releases its own intent): a continuation is admitted only as the last
// event of its own Result's package settlement transaction, so one that
// settlement did not carry is never admitted and is released, and one it
// carried is granted by its claim.
func (w *Worker) resolveUnknownContinuation(ctx context.Context, run *workerCompiledRun,
	pending *workerCompiledClaim, query ChoreographyReceiptQuery) (workerContinuationOutcome, bool, error) {
	isClosed := run.frontier.sealed || run.frontier.IsTaskPackageSettled(pending.continuation.finished)
	receipt, found, err := run.channel.client.LookupReceipt(ctx, query)
	if err == nil {
		if !found {
			if !isClosed {
				return workerContinuationOutcome{}, workerReturnReceiptUnverified, nil
			}
			outcome, isResolved, ledgerErr := w.settleContinuationByLedger(ctx, run, pending, query)
			if isResolved {
				message := continuationUnansweredMessage
				if outcome.reply.IsAnswered {
					message = continuationClaimedByLedgerMessage
				}
				if outputLog := executionLogger(w.Log, logger.LevelInfo); outputLog.IsEnabled(logger.LevelInfo) {
					outputLog.Info(message,
						logger.Str(ChoreographyRunLogField, run.binding.Run),
						logger.Str(ChoreographyTaskLogField, pending.proposal.Task))
				}
			}
			return outcome, isResolved, ledgerErr
		}
		if !isContinuationReceiptOf(receipt, pending.proposal, query) {
			return workerContinuationOutcome{}, workerReturnReceiptUnverified,
				fmt.Errorf(returnContinuationReceiptInvalidError)
		}
		return workerContinuationOutcome{reply: ChoreographyContinuationReply{Receipt: receipt, IsAnswered: true}},
			workerReturnReceiptVerified, nil
	}
	outcome, isResolved, ledgerErr := w.settleContinuationByLedger(ctx, run, pending, query)
	if isResolved {
		if outputLog := executionLogger(w.Log, logger.LevelInfo); outputLog.IsEnabled(logger.LevelInfo) {
			outputLog.Info(workerLedgerContinuationMessage,
				logger.Str(ChoreographyRunLogField, run.binding.Run),
				logger.Str(ChoreographyTaskLogField, pending.proposal.Task))
		}
		return outcome, isResolved, nil
	}
	return workerContinuationOutcome{}, workerReturnReceiptUnverified, errors.Join(err, ledgerErr)
}

// releaseContinuation gives back a continuation that was not admitted: its
// lease intent, its in-process slot and its local selection.
func (w *Worker) releaseContinuation(ctx context.Context, run *workerCompiledRun,
	pending *workerCompiledClaim, evidenceOID string) (compiledClaimSettlement, error) {
	w.discardContinuationCheckout(ctx, pending)
	if err := w.releaseNodeSlot(ctx, pending.lease, evidenceOID); err != nil {
		return compiledClaimUnsettled, err
	}
	<-w.slots
	delete(run.pending, pending.proposal.Task)
	run.frontier.ReturnContinuation(pending.proposal.Task)
	if pending.isHandedOver {
		if outputLog := executionLogger(w.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
			outputLog.Warn(handoverReleasedMessage,
				logger.Str(ChoreographyRunLogField, run.binding.Run),
				logger.Str(ChoreographyTaskLogField, pending.proposal.Task),
				logger.Str(ChoreographyPickupLogField, pending.proposal.PickupID))
		}
	}
	if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(continuationReleasedMessage,
			logger.Str(ChoreographyRunLogField, run.binding.Run),
			logger.Str(ChoreographyTaskLogField, pending.proposal.Task),
			logger.Str(ChoreographyPickupLogField, pending.proposal.PickupID))
	}
	return compiledClaimSettled, nil
}

// settleGrantedContinuation verifies a granted continuation against the input
// identity this node derives from the signed feed, never against the
// proposal's own (it binds none), and only then starts it the way every claim
// starts: pending ref confirmed first.
func (w *Worker) settleGrantedContinuation(ctx context.Context, run *workerCompiledRun,
	pending *workerCompiledClaim, receipt ChoreographyReceipt) (compiledClaimSettlement, error) {
	proposal := pending.proposal
	if receipt.AssignmentOID == compiledMissingIdentity || receipt.GraphRootOID != run.rootOID {
		return compiledClaimUnsettled, fmt.Errorf(compiledNoticeIdentityError)
	}
	_, isApplied, deriveErr := deriveContinuationIdentity(run, pending, receipt.OID)
	if deriveErr == nil && !isApplied && (receipt.Cursor.Sequence == compiledRefreshNoSequence ||
		run.frontier.Cursor().Sequence < receipt.Cursor.Sequence) {
		return compiledClaimUnsettled, nil
	}
	assignment, head, err := w.fetchGrantedAssignment(ctx, run, proposal, receipt)
	if err != nil {
		return compiledClaimUnsettled, err
	}
	return w.startGrantedAssignment(ctx, run, pending, receipt, grantedAssignment{
		assignment: *assignment, head: head})
}

// grantedAssignment is a granted claim's verified assignment and its task
// branch as the verification fetched it.
type grantedAssignment struct {
	assignment Assignment
	head       gitx.RemoteHead
	// ahead is the checkout started at the continuation's reservation.
	ahead *checkoutAhead
}

// discardContinuationCheckout removes, off the poll path, the checkout a
// continuation that does not start made at its reservation.
func (w *Worker) discardContinuationCheckout(ctx context.Context, pending *workerCompiledClaim) {
	w.discardAheadAside(ctx, pending.checkout)
	pending.checkout = nil
}

// discardPendingCheckouts removes the checkouts of the continuations still
// pending when the poll loop returned: the attempt has no accepted claim yet
// and may be claimed again after a restart, whose start-up cleanup keeps
// every task folder while a lease is held. It runs once the poll goroutine
// has ended, and the removals end before Serve does.
func (w *Worker) discardPendingCheckouts(ctx context.Context) {
	for _, run := range w.compiledRuns {
		for _, pending := range run.pending {
			if pending.checkout != nil {
				w.discardContinuationCheckout(context.WithoutCancel(ctx), pending)
			}
		}
	}
}

// startGrantedAssignment starts a granted continuation's fetched assignment
// once it binds the identity this node derives, and reports it unstarted
// otherwise.
func (w *Worker) startGrantedAssignment(ctx context.Context, run *workerCompiledRun,
	pending *workerCompiledClaim, receipt ChoreographyReceipt, granted grantedAssignment) (compiledClaimSettlement, error) {
	proposal, assignment := pending.proposal, granted.assignment
	if err := verifyContinuationAssignment(run, pending, receipt.OID, assignment); err != nil {
		w.discardContinuationCheckout(ctx, pending)
		w.reportUnstartedContinuation(ctx, run, pending, receipt, assignment, err)
		return compiledClaimSettled, nil
	}
	if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(continuationVerifiedMessage,
			logger.Str(ChoreographyRunLogField, run.binding.Run),
			logger.Str(ChoreographyTaskLogField, proposal.Task))
	}
	// The start takes the checkout: one it does not start from is removed by
	// it, and a later start makes its own.
	granted.ahead, pending.checkout = pending.checkout, nil
	started, done, err := w.startContinuation(ctx, pending.lease, receipt, granted, run.bootstrap.ClaimsAhead)
	if done {
		delete(run.pending, proposal.Task)
	}
	if started {
		return compiledClaimSettled, err
	}
	return compiledClaimUnsettled, err
}

// deriveContinuationIdentity is the identity a granted continuation's claim
// must bind, derived from the feed once it applied that claim.
func deriveContinuationIdentity(run *workerCompiledRun, pending *workerCompiledClaim,
	claimOID string) (grantedClaimIdentity, bool, error) {
	digest, identity, isApplied, err := run.frontier.ContinuationClaimInputs(ChoreographyContinuationClaim{
		Task: pending.proposal.Task, PickupID: pending.proposal.PickupID, ClaimOID: claimOID,
		FinishedTask: pending.continuation.finished})
	return grantedClaimIdentity{inputsDigest: digest, identity: identity}, isApplied, err
}

// verifyContinuationAssignment checks a granted continuation's assignment
// against the identity derived from the feed at its claim.
func verifyContinuationAssignment(run *workerCompiledRun, pending *workerCompiledClaim,
	claimOID string, assignment Assignment) error {
	expected, isApplied, err := deriveContinuationIdentity(run, pending, claimOID)
	if err != nil {
		return err
	}
	if !isApplied {
		return fmt.Errorf(continuationClaimWaitErrorFormat, pending.proposal.Task)
	}
	return checkGrantedAssignmentBindings(assignment, expected)
}

// startContinuation starts a verified continuation exactly as any returned
// claim: startReturnedClaim confirms the pending ref before any command.
func (w *Worker) startContinuation(ctx context.Context, lease NodeSlotLease, receipt ChoreographyReceipt,
	granted grantedAssignment, claimsAhead bool) (bool, bool, error) {
	assignment := granted.assignment
	return w.startReturnedClaim(returnedClaimStart{
		LookupContext: ctx, TaskContext: ctx,
		Tip:        ChainTip{OID: receipt.AssignmentOID, Branch: assignment.Branch, Kind: MessageAssignment},
		Assignment: assignment, ClaimOID: receipt.OID, Held: []NodeSlotLease{lease},
		VerifiedHead: granted.head, Ahead: granted.ahead, ClaimsAhead: claimsAhead,
	})
}

// reportUnstartedContinuation answers a granted continuation whose claim binds
// another input identity than the one this node derives: nothing of it runs,
// and the attempt is reported failed before its inputs, as a task whose
// command never started is. Its pickup's pending ref is confirmed only now,
// after the verification failed, because an attempt's outcome is reported
// only on a confirmed pickup, as for a cancelled one. Its lease is released
// at that Result's finality, and the task is then proposed as usual by the
// retry rule.
func (w *Worker) reportUnstartedContinuation(ctx context.Context, run *workerCompiledRun,
	pending *workerCompiledClaim, receipt ChoreographyReceipt, assignment Assignment, cause error) {
	delete(run.pending, pending.proposal.Task)
	log := w.Log.With().Str(ChoreographyRunLogField, run.binding.Run).Str(ChoreographyTaskLogField, assignment.Task).
		Int(ChoreographyAttemptLogField, assignment.Attempt).Logger()
	if outputLog := executionLogger(log, logger.LevelError); outputLog.IsEnabled(logger.LevelError) {
		outputLog.Error(continuationMismatchMessage,
			logger.Err(cause),
			logger.Str("code", CodeIntegrity),
			logger.Str("category", CategoryIntegrity))
	}
	task := &claimedTask{assignment: assignment, claimed: receipt.OID, slotLease: pending.lease, finalityCtx: ctx,
		tip: ChainTip{OID: receipt.AssignmentOID, Branch: assignment.Branch, Kind: MessageAssignment}}
	w.running.Add(1)
	w.beginTask()
	go func() {
		defer w.running.Done()
		defer w.endTask()
		defer w.releaseTaskSlot(task)
		reportCtx, done := context.WithTimeout(context.WithoutCancel(ctx), taskReportTimeout)
		defer done()
		_, err := w.ensurePickupPending(reportCtx, task)
		if err == nil {
			_, err = w.returnTaskResult(reportCtx, task, Result{
				Header: w.formatReplyHeader(assignment.Header), Assignment: receipt.OID,
				Status: StatusFailed, FailedPart: release.PartInputs,
				Platform: Platform{OS: w.Report.OS, Arch: w.Report.Arch, Dispat: w.Report.Dispat},
			}, nil)
		}
		if err != nil && !errors.Is(err, errResultWithdrawn) && !errors.Is(err, errResultDecidedElsewhere) {
			w.rememberTaskReturnFailure(err)
			if outputLog := executionLogger(log, logger.LevelError); outputLog.IsEnabled(logger.LevelError) {
				outputLog.Error(continuationReportFailedMsg,
					logger.Err(err),
					logger.Str("code", CodeTransport),
					logger.Str("category", CategoryTransportCleanup))
			}
		}
	}()
}
