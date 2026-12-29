// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"fmt"
	"github.com/yohimik/kit/pkg/logger"
	"maps"
	"os"
	"slices"
	"sync"
	"time"
)

// Continuation claims (SPEC §28.3). A node's successful, final Result may be
// accompanied by one claim proposal of the same node for another task, its
// continuation. The Result is accepted and decided in the first settlement
// transaction (T1); the continuation is judged when the package settlement
// transaction (T2) of that task is built, at T2's tip, and if admitted it is
// T2's last event. The Result's answer is held for at most
// choreographyContinuationHold so it can carry the claim receipt.
//
// Every valid continuation that is not admitted is refused through
// PersistRefusal, as any proposal (one the first node cannot validate as the
// node's continuation of its Result binds nothing and is answered as
// undecided): where it could still be admitted that writes a ledger
// refusal event that binds it, durable before the answer, so no later T2
// carries the claim. That is also what makes the answer crash-safe: a node
// whose answer was lost submits the same Result and continuation again, and
// the first node looks the continuation's receipt up first (the claim that
// names T2, or the refusal), before it registers or judges anything. A
// refusal decided only in memory before a crash was never answered, and the
// resubmission is judged again: after T2 is signed there is no package
// settlement to come, and it is refused.
const (
	// choreographyContinuationHold bounds how long the first node holds a
	// Result's answer for T2: the existing held-read bound.
	choreographyContinuationHold = returnEventWaitPreparationHold

	choreographyBrokerContinuationOutsideItsResultError = "execution: a continuation proposal is decided only with the Result it accompanies"
	choreographyContinuationNodeDiffersError            = "execution: a continuation is unmarked, names another node or names the finished task itself"
	choreographyContinuationUnknownTaskErrorFormat      = "execution: a continuation names task %q, which the run does not have"

	choreographyContinuationAttachedMessage  = "continuation registered with its Result"
	choreographyContinuationAdmittedMessage  = "continuation admitted at the package settlement transaction's tip"
	choreographyContinuationDeclinedMessage  = "continuation refused"
	choreographyContinuationUndecidedMessage = "continuation is not one of its Result's node for another task; the Result is accepted without it"
	choreographyContinuationHoldMessage      = "continuation hold expired before the package settlement transaction"
	choreographyContinuationReasonLogField   = "reason"
	choreographyResultWaitedMessage          = "result waited for the package settlement transactions of earlier Results"
	choreographyResultWaitedLogField         = "waited"
	choreographyResultSettlementsLogField    = "settlements"
	// choreographyResultBoundedLogField says the wait ended at its bound
	// with an earlier settlement still to come.
	choreographyResultBoundedLogField    = "bounded"
	choreographyContinuationTaskLogField = "continuation"

	choreographyContinuationNoReason   = ""
	choreographyContinuationOwnPath    = 1
	choreographyContinuationNoPath     = 0
	choreographyContinuationSingleTask = 1

	choreographyBrokerShareTakerUnknown = true
)

// choreographyContinuationResult names the Result a continuation came with.
// The continuation is captured and judged only with that Result, once it is
// the accepted one; a Result that is refused never holds up or lends its
// continuation to another Result of the task.
type choreographyContinuationResult struct {
	task, node string
	attempt    int
}

func continuationResultOf(p ChoreographyResultProposal) choreographyContinuationResult {
	return choreographyContinuationResult{task: p.Task, node: p.Node, attempt: p.Attempt}
}

// choreographyPendingContinuation is one continuation from its arrival with
// its Result until it is answered.
type choreographyPendingContinuation struct {
	result           choreographyContinuationResult
	proposal         ChoreographyClaimProposal
	digest           string
	lookupGeneration uint64
	arrival          uint64
	// admitted is the continuation as T2 carries it once it was admitted,
	// so a retry of an unresolved T2 pushes the same claim again.
	admitted *ChoreographyClaimProposal
	decided  bool
	// isResultAccepted says the Result is accepted and the continuation
	// waits for its T2, which a later Result lets go first.
	isResultAccepted bool
	done             chan struct{}
	// abandoned is closed when the Result was not accepted and the entry is
	// forgotten undecided: a later Result waiting for it goes on.
	abandoned chan struct{}
	receipt   ChoreographyReceipt
	err       error
}

// choreographyContinuationCapture is a continuation's bindings resolved with
// the settlement's preparations, before the broker mutex.
type choreographyContinuationCapture struct {
	entry    *choreographyPendingContinuation
	resolved ChoreographyTaskBindings
	err      error
}

// ChoreographyContinuationAnswer is the answer to a continuation: its claim
// receipt, or IsUnsettled where its outcome is not yet known and the node
// submits the same Result and continuation again.
// IsUndecided answers a continuation that is not a valid continuation of
// the Result it accompanies and binds nothing the ledger could refuse: the
// first node answers it as one that does not decide continuations does.
type ChoreographyContinuationAnswer struct {
	Receipt     ChoreographyReceipt
	IsUnsettled bool
	IsUndecided bool
}

// AcceptResultWithContinuation accepts a Result as AcceptResult does and
// decides the continuation that accompanies it.
func (b *FirstNodeBroker) AcceptResultWithContinuation(ctx context.Context, p ChoreographyResultProposal,
	payload *os.File, continuation ChoreographyClaimProposal) (ChoreographyReceipt, ChoreographyContinuationAnswer, error) {
	ctx = withLedgerReadStep(ctx)
	ctx, endReadAhead := b.startResultReadAhead(ctx, p, payload)
	defer endReadAhead()
	if err := b.validateContinuation(p, continuation); err != nil {
		return b.acceptResultDecliningContinuation(ctx, p, payload, continuation, err)
	}
	query, err := FormatClaimReceiptQuery(continuation)
	if err != nil {
		return ChoreographyReceipt{}, ChoreographyContinuationAnswer{}, err
	}
	// The continuation's claim and the Result are looked up on two task
	// branches; one listing and one fetch read both.
	ctx = withReceiptReadStep(ctx, query.Branch, p.Branch)
	miss := continuationReceiptMiss{digest: query.ProposalDigest, generation: b.decisionWaits.generation.Load()}
	if old, found, err := b.persist.LookupReceipt(ctx, query); err != nil || found {
		if err != nil {
			b.noteDecisionFailure(decisionFailure{ctx: ctx, key: decisionWaitKey{task: continuation.Task, kind: decisionWaitKindContinuation},
				node: continuation.Node, err: err, claimQuery: query})
		} else {
			b.recoverDecisionWait(query, old)
		}
		receipt, resultErr := b.AcceptResult(ctx, p, payload)
		if resultErr != nil || err != nil {
			return receipt, ChoreographyContinuationAnswer{IsUnsettled: true}, resultErr
		}
		return receipt, ChoreographyContinuationAnswer{Receipt: old}, nil
	}
	entry := b.registerContinuationAfterMiss(ctx, continuationResultOf(p), continuation, miss)
	receipt, err := b.AcceptResult(ctx, p, payload)
	if err != nil {
		b.abandonContinuation(entry)
		return receipt, ChoreographyContinuationAnswer{}, err
	}
	b.mu.Lock()
	if task := b.tasks[p.Task]; task == nil || !task.terminal || !task.pendingPackageSettlement ||
		!b.isAcceptedContinuationResultLocked(entry.result) {
		// The terminal does not wait for a package settlement of its own,
		// or the Result is an earlier attempt's: no T2 will carry the
		// claim (§28.4).
		b.refuseContinuationLocked(ctx, entry, ChoreographyRefusalNotReady)
	} else {
		entry.isResultAccepted = true
	}
	b.mu.Unlock()
	answer := b.awaitContinuation(ctx, entry)
	return receipt, answer, nil
}

// acceptResultDecliningContinuation accepts the Result as if no continuation
// came with it: a continuation that is not valid for its Result never costs
// the Result, or the node would submit the same pair again and again. A
// continuation of the node's own finished task is well formed and is refused
// durably like any proposal; any other one binds nothing and is answered as
// undecided.
func (b *FirstNodeBroker) acceptResultDecliningContinuation(ctx context.Context, p ChoreographyResultProposal,
	payload *os.File, continuation ChoreographyClaimProposal, invalid error) (ChoreographyReceipt,
	ChoreographyContinuationAnswer, error) {
	receipt, err := b.AcceptResult(ctx, p, payload)
	if err != nil {
		return receipt, ChoreographyContinuationAnswer{}, err
	}
	isFinished := b.isFinishedTaskContinuation(p, continuation)
	if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		message := choreographyContinuationDeclinedMessage
		if !isFinished {
			message = choreographyContinuationUndecidedMessage
		}
		outputLog.Debug(message, logger.Err(invalid), logger.Str(ChoreographyRunLogField, p.Run),
			logger.Str(ChoreographyTaskLogField, p.Task), logger.Str(choreographyContinuationTaskLogField, continuation.Task))
	}
	if !isFinished {
		return receipt, ChoreographyContinuationAnswer{IsUndecided: true}, nil
	}
	query, err := FormatClaimReceiptQuery(continuation)
	if err != nil {
		return receipt, ChoreographyContinuationAnswer{IsUndecided: true}, nil
	}
	key := decisionWaitKey{task: continuation.Task, kind: decisionWaitKindContinuation}
	lookupGeneration := b.decisionWaits.generation.Load()
	old, found, lookupErr := b.persist.LookupReceipt(ctx, query)
	if lookupErr == nil && found {
		b.recoverDecisionWait(query, old)
		return receipt, ChoreographyContinuationAnswer{Receipt: old}, nil
	}
	if lookupErr != nil {
		b.noteDecisionFailure(decisionFailure{ctx: ctx, key: key, node: continuation.Node, err: lookupErr, claimQuery: query})
	}
	refusalCtx, done := context.WithTimeout(context.WithoutCancel(ctx), taskReportTimeout)
	defer done()
	refusal, err := b.persistClaimRefusal(refusalCtx, continuation, ChoreographyRefusalTerminal)
	if err != nil {
		failure := decisionFailure{ctx: refusalCtx, key: key, node: continuation.Node, err: err, claimQuery: query}
		if lookupErr == nil {
			failure.absentProposalDigest = query.ProposalDigest
			failure.lookupGeneration = lookupGeneration
		}
		b.noteDecisionFailure(failure)
		return receipt, ChoreographyContinuationAnswer{IsUnsettled: true}, nil
	}
	return receipt, ChoreographyContinuationAnswer{Receipt: refusal}, nil
}

// isFinishedTaskContinuation answers whether a continuation that failed
// validation is otherwise this node's valid continuation, naming the task
// whose Result it accompanies: the one such proposal a refusal can bind.
func (b *FirstNodeBroker) isFinishedTaskContinuation(p ChoreographyResultProposal, c ChoreographyClaimProposal) bool {
	return c.Continuation && c.Node == p.Node && c.Task == p.Task && b.validateContinuationIdentity(c) == nil
}

// validateContinuation checks the continuation's identity as AcceptClaim
// checks an ordinary proposal's, before the Result is accepted.
func (b *FirstNodeBroker) validateContinuation(p ChoreographyResultProposal, c ChoreographyClaimProposal) error {
	if !c.Continuation || c.Node != p.Node || c.Task == p.Task {
		return fmt.Errorf(choreographyContinuationNodeDiffersError)
	}
	return b.validateContinuationIdentity(c)
}

// validateContinuationIdentity checks what a continuation binds on its own:
// its form, its run and task, its signed identity and its lease. A task the
// run does not have has no ledger ref a refusal could bind.
func (b *FirstNodeBroker) validateContinuationIdentity(c ChoreographyClaimProposal) error {
	if err := c.validate(); err != nil {
		return err
	}
	if b.tasks[c.Task] == nil {
		return fmt.Errorf(choreographyContinuationUnknownTaskErrorFormat, c.Task)
	}
	if err := validateChoreographySignedPickupID(b.joinPolicy, b.taskSpec(c.Task), c.PickupID); err != nil {
		return err
	}
	if c.ChoreographyRunBinding != b.binding || c.GraphRootOID != b.graphRootOID {
		return fmt.Errorf(choreographyBrokerClaimDiffersFromPinnedRunOrCompleteGraphRootError)
	}
	if err := VerifyChoreographyClaimIdentity(b.joinPolicy, c); err != nil {
		return err
	}
	if c.LeaseIntentID != nodeSlotLeaseID(NodeSlotIntent{Run: c.Run, Task: c.Task, Attempt: c.Attempt, PickupID: c.PickupID}) {
		return fmt.Errorf(choreographyBrokerClaimLeaseIdentityDiffersFromTheExactTaskAttemptError)
	}
	return nil
}

type continuationReceiptMiss struct {
	digest     string
	generation uint64
}

// registerContinuationAfterMiss takes the Result's place in the broker's arrival
// order, before the Result is judged. A resubmission of the same
// continuation joins the pending one.
func (b *FirstNodeBroker) registerContinuationAfterMiss(ctx context.Context, result choreographyContinuationResult,
	c ChoreographyClaimProposal, miss continuationReceiptMiss) *choreographyPendingContinuation {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.continuations == nil {
		b.continuations = make(map[choreographyContinuationResult]*choreographyPendingContinuation)
	}
	if entry := b.continuations[result]; entry != nil && entry.digest == miss.digest {
		return entry
	}
	b.forgetDecidedContinuationsLocked()
	b.arrivalCounter++
	entry := &choreographyPendingContinuation{result: result, proposal: c, digest: miss.digest,
		lookupGeneration: miss.generation, arrival: b.arrivalCounter, done: make(chan struct{}), abandoned: make(chan struct{})}
	if b.continuations[result] == nil {
		b.continuations[result] = entry
		// A Result that arrives from now on, while this one is accepted and
		// until its T2, lets this one's transactions go first.
		b.settling.add(entry)
	} else {
		// Another continuation already waits with the same Result: this
		// one is never carried by its settlement.
		entry.decided = true
		entry.receipt, entry.err = b.persistClaimRefusal(ctx, c, ChoreographyRefusalBusy)
		key := decisionWaitKey{task: c.Task, kind: decisionWaitKindContinuation}
		if entry.err != nil {
			b.noteDecisionFailure(decisionFailure{ctx: ctx, key: key, node: c.Node, err: entry.err,
				absentProposalDigest: miss.digest, lookupGeneration: entry.lookupGeneration,
				claimQuery: claimReceiptQuery(c, miss.digest)})
		}
		close(entry.done)
	}
	if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(choreographyContinuationAttachedMessage,
			logger.Str(ChoreographyRunLogField, c.Run),
			logger.Str(ChoreographyTaskLogField, result.task),
			logger.Str(choreographyContinuationTaskLogField, c.Task))
	}
	return entry
}

// abandonContinuation forgets a continuation whose Result was not accepted:
// nothing was answered, and the node submits both again.
func (b *FirstNodeBroker) abandonContinuation(entry *choreographyPendingContinuation) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.continuations[entry.result] == entry && !entry.decided {
		delete(b.continuations, entry.result)
		close(entry.abandoned)
	}
}

// awaitContinuation holds the Result's answer until T2 decides the
// continuation, at most choreographyContinuationHold; then the continuation
// is refused, durably, before the answer.
func (b *FirstNodeBroker) awaitContinuation(ctx context.Context,
	entry *choreographyPendingContinuation) ChoreographyContinuationAnswer {
	timer := time.NewTimer(choreographyContinuationHold)
	defer timer.Stop()
	select {
	case <-entry.done:
		// Decided, and its receipt set, before done was closed: the answer
		// does not wait for the broker, which a later Result's transaction
		// may hold by now. The entry is forgotten here when the broker is
		// free, and otherwise by the next continuation registered.
		if b.mu.TryLock() {
			b.forgetDecidedContinuationLocked(entry)
			b.mu.Unlock()
		}
		return ChoreographyContinuationAnswer{Receipt: entry.receipt}
	case <-timer.C:
	case <-ctx.Done():
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if !entry.decided {
		if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(choreographyContinuationHoldMessage,
				logger.Str(ChoreographyRunLogField, entry.proposal.Run),
				logger.Str(ChoreographyTaskLogField, entry.result.task),
				logger.Str(choreographyContinuationTaskLogField, entry.proposal.Task))
		}
		b.refuseContinuationLocked(ctx, entry, ChoreographyRefusalNotReady)
	}
	if entry.decided && b.continuations[entry.result] == entry {
		delete(b.continuations, entry.result)
	}
	if !entry.decided {
		return ChoreographyContinuationAnswer{IsUnsettled: true}
	}
	return ChoreographyContinuationAnswer{Receipt: entry.receipt}
}

// forgetDecidedContinuationLocked removes a decided continuation from the
// pending ones.
func (b *FirstNodeBroker) forgetDecidedContinuationLocked(entry *choreographyPendingContinuation) {
	if b.continuations[entry.result] == entry {
		delete(b.continuations, entry.result)
	}
}

// forgetDecidedContinuationsLocked removes every decided continuation that
// its answer could not forget at once.
func (b *FirstNodeBroker) forgetDecidedContinuationsLocked() {
	maps.DeleteFunc(b.continuations, func(_ choreographyContinuationResult, entry *choreographyPendingContinuation) bool {
		return entry.decided
	})
}

// refuseContinuationLocked decides a continuation as refused: a durable
// ledger refusal where it could still be admitted, as for any proposal.
func (b *FirstNodeBroker) refuseContinuationLocked(ctx context.Context, entry *choreographyPendingContinuation,
	reason string) {
	if entry.decided || entry.admitted != nil {
		return
	}
	// The refusal is the finalization of a decision already taken: a node
	// that disconnected during the hold must still find it durable, so that
	// no later package settlement transaction carries the claim.
	refusalCtx, done := context.WithTimeout(context.WithoutCancel(ctx), taskReportTimeout)
	defer done()
	entry.receipt, entry.err = b.persistClaimRefusal(refusalCtx, entry.proposal, reason)
	key := decisionWaitKey{task: entry.proposal.Task, kind: decisionWaitKindContinuation}
	if entry.err != nil {
		// Not durable, so not answered: the continuation stays undecided
		// and the node settles it by resubmission.
		b.noteDecisionFailure(decisionFailure{ctx: refusalCtx, key: key, node: entry.proposal.Node,
			err: entry.err, absentProposalDigest: entry.digest, lookupGeneration: entry.lookupGeneration,
			claimQuery: claimReceiptQuery(entry.proposal, entry.digest)})
		return
	}
	entry.decided = true
	if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(choreographyContinuationDeclinedMessage,
			logger.Err(entry.err),
			logger.Str(ChoreographyRunLogField, entry.proposal.Run),
			logger.Str(ChoreographyTaskLogField, entry.proposal.Task),
			logger.Str(ChoreographyWorkerLogField, entry.proposal.Node),
			logger.Str(choreographyContinuationReasonLogField, reason))
	}
	close(entry.done)
}

// choreographyClaimArrival is an ordinary proposal while it is decided: what
// it would charge if admitted.
type choreographyClaimArrival struct {
	task, node, budget string
	weight             int
}

// choreographyEarlierArrivals sums the undecided ordinary proposals that
// reached the broker before a continuation and compete with it.
type choreographyEarlierArrivals struct {
	isSameTask            bool
	nodeWeight, runWeight int
}

// noteClaimArrivalLocked records an ordinary proposal's place in the arrival
// order while it is decided.
func (b *FirstNodeBroker) noteClaimArrivalLocked(p ChoreographyClaimProposal) uint64 {
	b.arrivalCounter++
	if b.claimArrivals == nil {
		b.claimArrivals = make(map[uint64]choreographyClaimArrival)
	}
	arrival := choreographyClaimArrival{task: p.Task, node: p.Node}
	if task := b.tasks[p.Task]; task != nil {
		arrival.budget, arrival.weight = task.spec.Budget, task.spec.Weight
	}
	b.claimArrivals[b.arrivalCounter] = arrival
	return b.arrivalCounter
}

func (b *FirstNodeBroker) forgetClaimArrival(arrival uint64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.claimArrivals, arrival)
}

// earlierClaimArrivalsLocked names what the ordinary proposals that reached
// the broker before the continuation and are still undecided would take:
// its own task, or weight of the node's capacity or of the run budget the
// continuation needs. They are decided first (§28.3), so the continuation
// never takes what one of them would have been admitted with.
func (b *FirstNodeBroker) earlierClaimArrivalsLocked(c ChoreographyClaimProposal, budget string,
	arrival uint64) choreographyEarlierArrivals {
	var earlier choreographyEarlierArrivals
	for order, competing := range b.claimArrivals {
		if order >= arrival {
			continue
		}
		earlier.isSameTask = earlier.isSameTask || competing.task == c.Task
		if competing.node == c.Node {
			earlier.nodeWeight += competing.weight
		}
		if competing.budget == budget {
			earlier.runWeight += competing.weight
		}
	}
	return earlier
}

// captureContinuationLocked names the undecided continuation that came with
// the task's accepted Result and waits for its settlement.
func (b *FirstNodeBroker) captureContinuationLocked(task string) *choreographyPendingContinuation {
	for result, entry := range b.continuations {
		if result.task == task && !entry.decided && b.isAcceptedContinuationResultLocked(result) {
			return entry
		}
	}
	return nil
}

// isAcceptedContinuationResultLocked answers whether the Result names the
// task's accepted Result: its current attempt, from the node that holds the
// claim or, once its pickup is decided, the node of the pickup whose Result
// was accepted.
func (b *FirstNodeBroker) isAcceptedContinuationResultLocked(result choreographyContinuationResult) bool {
	finished := b.tasks[result.task]
	if finished == nil || finished.attempt != result.attempt {
		return false
	}
	if finished.owner != choreographyBrokerAbsentState && finished.result != choreographyBrokerAbsentState {
		return finished.owner == result.node
	}
	for _, pickup := range finished.pickups {
		if pickup.attempt == result.attempt && pickup.node == result.node &&
			pickup.resultReceiptOID != choreographyBrokerAbsentState {
			return true
		}
	}
	return false
}

// admitContinuationLocked judges the continuation waiting for the finished
// task at T2's tip by the ordinary claim rule. It answers the proposal with
// its input identity bound, or nil with the refusal reason.
func (b *FirstNodeBroker) admitContinuationLocked(ctx context.Context, finished *indexedChoreographyTask,
	capture *choreographyContinuationCapture,
	preparations []ChoreographyFrameReadyRequest) (*ChoreographyClaimProposal, string) {
	entry := capture.entry
	c := entry.proposal
	if reason := b.judgeContinuationLocked(ctx, finished, capture, preparations); reason != choreographyContinuationNoReason {
		return nil, reason
	}
	target := b.tasks[c.Task]
	digest, err := b.readyInputsDigest(target)
	if err != nil {
		return nil, ChoreographyRefusalNotReady
	}
	resolved := capture.resolved
	c.boundInputsDigest, c.resolvedBindings = digest, &resolved
	if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(choreographyContinuationAdmittedMessage,
			logger.Str(ChoreographyRunLogField, c.Run),
			logger.Str(ChoreographyTaskLogField, c.Task),
			logger.Str(ChoreographyWorkerLogField, c.Node))
	}
	return &c, choreographyContinuationNoReason
}

// judgeContinuationLocked is the claim rule for a continuation at T2's tip;
// it answers the refusal reason, empty when it is admitted.
func (b *FirstNodeBroker) judgeContinuationLocked(ctx context.Context, finished *indexedChoreographyTask,
	capture *choreographyContinuationCapture, preparations []ChoreographyFrameReadyRequest) string {
	c := capture.entry.proposal
	target := b.tasks[c.Task]
	if target == nil || capture.err != nil || target.spec.Virtual || c.Branch != target.spec.Branch ||
		c.Attempt != target.attempt || !b.nodeEligible(target.spec, c.Node) ||
		c.MembershipEpochOID != b.memberEpoch[c.Node] || c.CapacityAuthorityID != b.members[c.Node].AuthorityID ||
		c.LeaseWeight != target.spec.Weight || c.TemplateDigest != target.spec.TemplateDigest ||
		(target.offeredNode != choreographyBrokerAbsentState && c.Node != target.offeredNode) ||
		target.spec.IsInputIdentityPinned() || !b.executionStarted {
		return ChoreographyRefusalNotReady
	}
	if b.stopping {
		return ChoreographyRefusalStopping
	}
	if b.sealed || b.packageDead(target.spec.Package) || target.preparedBlockedBy != choreographyBrokerAbsentState ||
		target.terminal {
		return ChoreographyRefusalTerminal
	}
	earlier := b.earlierClaimArrivalsLocked(c, target.spec.Budget, capture.entry.arrival)
	if earlier.isSameTask ||
		target.claim != choreographyBrokerAbsentState || c.ExpectedOID != target.tip ||
		(c.PickupID != choreographyBrokerAbsentState && target.pickups[c.PickupID] != nil) {
		return ChoreographyRefusalBusy
	}
	readied := b.settlementReadiedLocked(finished)
	if !b.isContinuationTaskSharedLocked(choreographyContinuationShareQuery{proposal: c, readied: readied,
		preparations: preparations, since: finished.sharePreviousClaim}) {
		return ChoreographyRefusalNotReady
	}
	if reason := b.judgeContinuationInputsLocked(c, capture.resolved, preparations); reason != choreographyContinuationNoReason {
		return reason
	}
	if b.used[target.spec.Budget]+target.spec.Weight > b.budgets[target.spec.Budget] {
		return ChoreographyRefusalBudgetCapacity
	}
	if b.nodeUsed[c.Node]+target.spec.Weight > b.nodeCaps[c.Node] {
		return ChoreographyRefusalNodeCapacity
	}
	if b.used[target.spec.Budget]+target.spec.Weight+earlier.runWeight > b.budgets[target.spec.Budget] ||
		b.nodeUsed[c.Node]+target.spec.Weight+earlier.nodeWeight > b.nodeCaps[c.Node] {
		return ChoreographyRefusalBusy
	}
	// T2 is not written yet, so judging at the current head exempts exactly
	// T2's own events; T1's events name the finished task and are no
	// dependency of the continuation's task.
	verdict, judged, err := b.judgeClaimBinding(ctx, c)
	if err != nil || !judged || !verdict.IsAdmissible() {
		return ChoreographyRefusalStale
	}
	return choreographyContinuationNoReason
}

// judgeContinuationInputsLocked checks the input identity the first node
// binds: every predecessor final and not virtual, the preparation in T2 or
// earlier, and the resolved bindings naming exactly those.
func (b *FirstNodeBroker) judgeContinuationInputsLocked(c ChoreographyClaimProposal,
	resolved ChoreographyTaskBindings, preparations []ChoreographyFrameReadyRequest) string {
	target := b.tasks[c.Task]
	for index, name := range target.spec.Predecessors {
		parent := b.tasks[name]
		if parent == nil || parent.spec.Virtual || !parent.terminal {
			return ChoreographyRefusalNotReady
		}
		if target.spec.TemplateDigest != choreographyBrokerAbsentState &&
			(len(resolved.PredecessorResultOIDs) != len(target.spec.Predecessors) ||
				resolved.PredecessorResultOIDs[index] != choreographyPredecessorIdentity(parent.resultOutputOID, parent.tip)) {
			return ChoreographyRefusalNotReady
		}
	}
	if !target.spec.NeedsPreparedInput {
		return choreographyContinuationNoReason
	}
	prepared := choreographyBrokerAbsentState
	if target.frameReady {
		prepared = target.preparedInputOID
	}
	for _, request := range preparations {
		if request.TaskID == c.Task {
			prepared = request.PreparedInputOID
		}
	}
	if prepared == choreographyBrokerAbsentState || resolved.PreparedInputOID != prepared {
		return ChoreographyRefusalNotReady
	}
	return choreographyContinuationNoReason
}

// settlementReadiedLocked names the tasks a node can claim that the finished
// task's settlement makes ready: the children whose last held edge it
// releases, less executor-owned and virtual tasks.
func (b *FirstNodeBroker) settlementReadiedLocked(finished *indexedChoreographyTask) []string {
	var readied []string
	for _, name := range finished.children {
		if child := b.tasks[name]; child != nil && !child.terminal &&
			child.remaining == choreographySettlementReadiedEdgeCount &&
			!child.spec.Virtual && !child.spec.ExecutorOwned {
			readied = append(readied, name)
		}
	}
	slices.Sort(readied)
	return readied
}

// isContinuationTaskSharedLocked is the share rule of §28.3: the
// continuation may name the task a node can claim that the settlement makes
// ready, where it makes exactly one, or the task the first node's share of
// the ready tasks assigns to the node. Executor-owned and virtual tasks are
// not counted, so a release build's settlement, which readies its package's
// next stage on the first node, still lets the build's node carry on. The
// share is accepted in either case: a node whose feed does not show yet
// that the readied task's other predecessors ended names its share, which
// is its own as for any ordinary pick and never an idle node's. That share
// is chooseFrontierShare over the ready tasks the node may run, taken among
// the executors less every node held up at the tip (hasShareRoomLocked), the
// tasks already prepared (in T2 or before) first as a node's own pick takes them,
// with no put-backs counted: the first node cannot know a node's local
// put-backs, so its share may differ from the node's own pick, and the
// continuation is then refused and the node proposes as usual.
func (b *FirstNodeBroker) isContinuationTaskSharedLocked(query choreographyContinuationShareQuery) bool {
	c, readied, preparations := query.proposal, query.readied, query.preparations
	if len(readied) == choreographyContinuationSingleTask && c.Task == readied[0] {
		return true
	}
	isPrepared := func(name string) bool {
		return b.tasks[name].frameReady || slices.ContainsFunc(preparations, func(request ChoreographyFrameReadyRequest) bool {
			return request.TaskID == name
		})
	}
	var ready, prepared []frontierShareCandidate
	for name, task := range b.tasks {
		isReady := task.remaining == choreographyBrokerNoClaimableEdges || slices.Contains(readied, name)
		if !isReady || task.terminal || task.spec.Virtual || task.claim != choreographyBrokerAbsentState ||
			!b.nodeEligible(task.spec, c.Node) {
			continue
		}
		candidate := frontierShareCandidate{task: name, pathLength: b.pathLengthLocked(name),
			weight: task.spec.Weight, eligibleNodes: task.spec.EligibleNodes}
		ready = append(ready, candidate)
		if isPrepared(name) {
			prepared = append(prepared, candidate)
		}
	}
	pool := ready
	if len(prepared) != choreographyBrokerNoQueueEntries {
		pool = prepared
	}
	slices.SortFunc(pool, compareFrontierShareCandidates)
	pick := chooseFrontierShare(pool, c.Node, b.shareTakerSinceLocked(query.since))
	return pick != frontierShareNoEntry && pool[pick].task == c.Task
}

// choreographyContinuationShareQuery is a continuation's share check: the
// proposal, the claimable tasks its settlement makes ready, the preparations
// of the settlement transaction, and since, the number of the claim its node
// held before the finished task's.
type choreographyContinuationShareQuery struct {
	proposal     ChoreographyClaimProposal
	readied      []string
	preparations []ChoreographyFrameReadyRequest
	since        uint64
}

// shareTakerSinceLocked is whether another node counts for a share at the
// tip, as a node's frontier reads it from the feed: the node is not
// draining, and the claims still charged on its capacity leave the head's
// weight of its signed capacity or one of them was admitted after the claim
// numbered since. A node with no signed membership counts.
func (b *FirstNodeBroker) shareTakerSinceLocked(since uint64) frontierShareTaker {
	return func(node string, headWeight int) bool {
		if b.members[node].Name == choreographyBrokerAbsentState {
			return choreographyBrokerShareTakerUnknown
		}
		return !b.draining[node] && (b.nodeUsed[node]+headWeight <= b.nodeCaps[node] ||
			b.shareLastClaim[node] > since)
	}
}

// noteShareClaimLocked numbers an admitted claim in ledger order for the
// share and makes it its node's latest.
func (b *FirstNodeBroker) noteShareClaimLocked(task *indexedChoreographyTask, node string) {
	if b.shareLastClaim == nil {
		b.shareLastClaim = make(map[string]uint64)
	}
	b.shareClaimCount++
	task.sharePreviousClaim = b.shareLastClaim[node]
	b.shareLastClaim[node] = b.shareClaimCount
}

// pathLengthLocked is the number of tasks on the longest path from the task
// to the graph's end, itself included, as the node's frontier counts it.
func (b *FirstNodeBroker) pathLengthLocked(name string) int {
	if length, ok := b.pathLengths[name]; ok {
		return length
	}
	if b.pathLengths == nil {
		b.pathLengths = make(map[string]int)
	}
	longest := choreographyContinuationNoPath
	for _, child := range b.tasks[name].children {
		longest = max(longest, b.pathLengthLocked(child))
	}
	b.pathLengths[name] = longest + choreographyContinuationOwnPath
	return b.pathLengths[name]
}

// settleContinuationLocked answers the continuation after T2: the claim
// receipt when T2 carried it, recorded in the broker's state as AcceptClaim
// records a claim, or a durable refusal.
func (b *FirstNodeBroker) settleContinuationLocked(ctx context.Context, entry *choreographyPendingContinuation,
	admitted *ChoreographyClaimProposal, receipt ChoreographyReceipt, reason string) {
	if entry == nil || entry.decided {
		return
	}
	if admitted == nil || !receipt.Accepted {
		if reason == choreographyContinuationNoReason {
			reason = receipt.RefusalReason
		}
		if reason == choreographyContinuationNoReason {
			reason = ChoreographyRefusalNotReady
		}
		entry.admitted = nil
		b.refuseContinuationLocked(ctx, entry, reason)
		return
	}
	b.applyAcceptedContinuationLocked(entry, admitted, receipt)
	b.settleDecisionWait(decisionWaitKey{task: admitted.Task, kind: decisionWaitKindContinuation}, receipt)
}

func (b *FirstNodeBroker) applyAcceptedContinuationLocked(entry *choreographyPendingContinuation,
	admitted *ChoreographyClaimProposal, receipt ChoreographyReceipt) {
	task := b.tasks[admitted.Task]
	task.claim, task.tip, task.owner = receipt.OID, receipt.OID, admitted.Node
	b.noteShareClaimLocked(task, admitted.Node)
	// The claim binds the inputs digest the proposal left open, so the
	// Result that answers it is checked against that digest, as a replay of
	// the claim event sets it.
	task.inputsDigest = admitted.boundInputsDigest
	if admitted.PickupID != choreographyBrokerAbsentState {
		if task.pickups == nil {
			task.pickups = make(map[string]*indexedChoreographyPickup)
		}
		task.pickups[admitted.PickupID] = &indexedChoreographyPickup{
			id: admitted.PickupID, attempt: admitted.Attempt, node: admitted.Node,
			claimOID: receipt.OID, assignmentOID: receipt.AssignmentOID,
			leaseIntentID: admitted.LeaseIntentID, deadlineUTC: receipt.PickupDeadlineUTC}
	}
	b.used[task.spec.Budget] += task.spec.Weight
	b.chargeNodeClaimLocked(admitted.Node, task, receipt.OID)
	if admitted.resolvedBindings != nil && b.onClaimAccepted != nil {
		b.onClaimAccepted(task.spec, *admitted.resolvedBindings)
	}
	entry.decided, entry.receipt = true, receipt
	close(entry.done)
}

// answerFoundContinuationLocked settles a continuation whose T2 was already
// signed when the settlement was asked again, from the durable receipt.
func (b *FirstNodeBroker) answerFoundContinuationLocked(ctx context.Context, entry *choreographyPendingContinuation) {
	if answered, err := b.adoptSignedContinuationLocked(ctx, entry); !answered {
		if err != nil {
			b.noteDecisionFailure(decisionFailure{ctx: ctx, key: decisionWaitKey{task: entry.proposal.Task, kind: decisionWaitKindContinuation},
				node: entry.proposal.Node, err: err, claimQuery: claimReceiptQuery(entry.proposal, entry.digest)})
		}
		b.refuseContinuationLocked(ctx, entry, ChoreographyRefusalNotReady)
	}
}

func (b *FirstNodeBroker) adoptSignedContinuationLocked(ctx context.Context, entry *choreographyPendingContinuation) (bool, error) {
	if entry == nil || entry.decided {
		return true, nil
	}
	query, err := FormatClaimReceiptQuery(entry.proposal)
	if err != nil {
		return false, err
	}
	old, found, err := b.persist.LookupReceipt(ctx, query)
	if err != nil || !found {
		return false, err
	}
	b.recoverDecisionWait(query, old)
	if old.Accepted && entry.admitted != nil {
		b.applyAcceptedContinuationLocked(entry, entry.admitted, old)
		return true, nil
	}
	entry.decided, entry.receipt = true, old
	close(entry.done)
	return true, nil
}

// choreographySettlementPriorityWait bounds how long a Result waits for the
// package settlement transactions of Results accepted before it. A variable
// so tests can widen it.
var choreographySettlementPriorityWait = 25 * time.Millisecond

// choreographySettlementSlowFactor sets how long a continuation may have
// waited for its T2 and still be waited for, in units of the wait: twice
// the wait covers the first and the second transaction of a hand-off.
const choreographySettlementSlowFactor = 2

// awaitEarlierSettlements holds a Result, before it is judged, while a
// continuation that came with an earlier accepted Result waits for its
// package settlement transaction (T2), for at most
// choreographySettlementPriorityWait. The first node decides proposals and
// Result submissions in the order it receives them (§28.4): such a
// continuation reached it before this Result, so its T2 goes first, and its
// node is answered without waiting for this Result's transaction as well.
// The bound keeps a settlement that does not come from holding the Result
// up for longer.
//
// A continuation registered while its Result is still being accepted counts
// from then on, so a Result that arrives during the earlier one's first
// transaction waits too; one abandoned with its refused Result releases its
// waiters. A continuation whose T2 is slow is not waited for: one pending
// for longer than choreographySettlementSlowFactor waits (a T2 whose push is
// unresolved, a slow output admission), and one a Result already waited
// for in vain.
func (b *FirstNodeBroker) awaitEarlierSettlements(ctx context.Context, p ChoreographyResultProposal) {
	waiting := b.settling.waiting(continuationResultOf(p), time.Now())
	if len(waiting) == 0 {
		return
	}
	started := time.Now()
	timer := time.NewTimer(choreographySettlementPriorityWait)
	defer timer.Stop()
	for index, waited := range waiting {
		select {
		case <-waited.entry.done:
		case <-waited.entry.abandoned:
		case <-timer.C:
			b.settling.markWaitedInVain(waiting[index:])
			b.logEarlierSettlementsWait(p, earlierSettlementsWait{settlements: len(waiting), started: started,
				isBounded: true})
			return
		case <-ctx.Done():
			return
		}
	}
	b.logEarlierSettlementsWait(p, earlierSettlementsWait{settlements: len(waiting), started: started})
}

// earlierSettlementsWait is one wait of a Result for earlier settlements:
// how many, since when, and whether it ended at its bound rather than when
// every one of them came.
type earlierSettlementsWait struct {
	settlements int
	started     time.Time
	isBounded   bool
}

func (b *FirstNodeBroker) logEarlierSettlementsWait(p ChoreographyResultProposal, wait earlierSettlementsWait) {
	if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(choreographyResultWaitedMessage,
			logger.Str(ChoreographyRunLogField, p.Run),
			logger.Str(ChoreographyTaskLogField, p.Task),
			logger.Int(choreographyResultSettlementsLogField, wait.settlements),
			logger.Duration(choreographyResultWaitedLogField, time.Since(wait.started)),
			logger.Bool(choreographyResultBoundedLogField, wait.isBounded))
	}
}

// choreographySettlingContinuations are the continuations registered with
// a Result, from its acceptance until their T2. An entry leaves once it is
// decided or abandoned.
type choreographySettlingContinuations struct {
	mu      sync.Mutex
	entries []*choreographySettlingEntry
}

// choreographySettlingEntry is one continuation waiting for its T2: since
// when, and whether a Result already waited for it in vain.
type choreographySettlingEntry struct {
	entry          *choreographyPendingContinuation
	since          time.Time
	isWaitedInVain bool
}

func (s *choreographySettlingContinuations) add(entry *choreographyPendingContinuation) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries = append(s.entries, &choreographySettlingEntry{entry: entry, since: time.Now()})
}

// waiting answers the entries of Results other than own that a Result
// arriving now waits for, and forgets the decided and abandoned ones. A
// resubmission of a Result never waits for its own T2.
func (s *choreographySettlingContinuations) waiting(own choreographyContinuationResult,
	now time.Time) []*choreographySettlingEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	var waiting []*choreographySettlingEntry
	s.entries = slices.DeleteFunc(s.entries, func(settling *choreographySettlingEntry) bool {
		select {
		case <-settling.entry.done:
			return true
		case <-settling.entry.abandoned:
			return true
		default:
		}
		if settling.entry.result != own && !settling.isWaitedInVain &&
			now.Sub(settling.since) <= choreographySettlementSlowFactor*choreographySettlementPriorityWait {
			waiting = append(waiting, settling)
		}
		return false
	})
	return waiting
}

// markWaitedInVain records that a Result waited for these entries until the
// bound: no later Result waits for them again.
func (s *choreographySettlingContinuations) markWaitedInVain(entries []*choreographySettlingEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, settling := range entries {
		settling.isWaitedInVain = true
	}
}
