// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	choreographySettlementReadiedEdgeCount            = 1
	choreographySettlementPreparedMessage             = "settlement transaction prepares a task it makes ready"
	choreographySettlementPreparationSkippedMessage   = "settlement transaction leaves a task's preparation to the preparer"
	choreographySettlementFallbackMessage             = "settlement transaction refused; settlement written alone"
	choreographySettlementNativeWriteMessage          = "settlement transaction carries no preparation while a native input write runs"
	choreographySettlementContinuationReusedMessage   = "continuation binds the preparation its settlement transaction resolved"
	choreographySettlementTransactionEventCountLogKey = "preparations"
	choreographyContinuationRefusedMessage            = "continuation claim refused"
)

// ChoreographySettlementTransaction is a task's package settlement together
// with the preparation events of the tasks the settlement makes ready, in the
// fixed task order. They are written as one ledger transaction (§28.4).
type ChoreographySettlementTransaction struct {
	Settlement   ChoreographyTaskPackageSettlement
	Preparations []ChoreographyFrameReadyRequest
	// Continuation is the claim a Result submission carried, already
	// admitted by the broker at the transaction's tip; nil for none.
	Continuation *ChoreographyClaimProposal
}

// PersistTaskPackageSettlementTransaction writes the settlement, the
// preparations and the continuation claim, if any, in one push. A refused
// transaction falls back to the settlement alone, and the preparer then
// prepares those tasks as it would have without the transaction; the
// continuation is then refused. An unresolved transaction stays pending: a
// retry pushes the same events again. The receipt answers the continuation:
// accepted once its claim is durable, refused otherwise, and empty without
// one.
func (g *GitChoreographyPersist) PersistTaskPackageSettlementTransaction(ctx context.Context,
	transaction ChoreographySettlementTransaction) (ChoreographyReceipt, error) {
	if err := g.opts.VerifyFirst(ctx); err != nil {
		return ChoreographyReceipt{}, err
	}
	settlement := transaction.Settlement
	pending, isPending := g.pendingTransactionMutations(formatTaskPackageSettlementIdentity(settlement))
	if isPending && len(pending) > choreographyLedgerSingleEventCount {
		return g.persistPendingSettlementTransaction(ctx, pending, transaction.Continuation)
	}
	mutation, isSettled, err := g.prepareTaskPackageSettlementMutation(ctx, settlement)
	if err != nil || isSettled {
		return refuseChoreographyContinuation(transaction.Continuation, ChoreographyRefusalNotReady), err
	}
	mutations := []choreographyLedgerMutation{mutation}
	for _, request := range transaction.Preparations {
		if isPending {
			break
		}
		prepared, isWritten, prepareErr := g.prepareFrameReadyMutation(ctx, request)
		if prepareErr != nil || isWritten {
			if outputLog := executionLogger(g.opts.Mailbox.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
				outputLog.Debug(choreographySettlementPreparationSkippedMessage,
					logger.Err(prepareErr),
					logger.Str(ChoreographyRunLogField, g.opts.Binding.Run),
					logger.Str(ChoreographyTaskLogField, request.TaskID))
			}
			continue
		}
		mutations = append(mutations, prepared)
	}
	continuation, receipt, isContinued := g.prepareContinuationMutation(ctx, choreographyContinuationCheck{
		Proposal: transaction.Continuation, Transaction: mutations, IsPending: isPending})
	if isContinued {
		err = g.persistChain(ctx, append(slices.Clone(mutations), continuation))
		if err == nil {
			receipt.Cursor = g.acceptedCursor(receipt.ProposalDigest)
			return receipt, nil
		}
		if !errors.Is(err, errChoreographyClaimBindingMoved) {
			return g.fallBackFromSettlementTransaction(ctx, settlement, mutation, transaction.Continuation, err)
		}
		receipt = refuseChoreographyContinuation(transaction.Continuation, ChoreographyRefusalStale)
	}
	if len(mutations) == choreographyLedgerSingleEventCount {
		return receipt, g.persistSingleTaskPackageSettlement(ctx, settlement, mutation)
	}
	if err := g.persistChain(ctx, mutations); err != nil {
		return g.fallBackFromSettlementTransaction(ctx, settlement, mutation, transaction.Continuation, err)
	}
	return receipt, nil
}

// choreographyContinuationCheck is a continuation and the events of the
// transaction it would end.
type choreographyContinuationCheck struct {
	Proposal    *ChoreographyClaimProposal
	Transaction []choreographyLedgerMutation
	IsPending   bool
}

// prepareContinuationMutation answers the claim that ends the transaction,
// or the refusal of a continuation that cannot be written: one outside a
// run whose claims are judged by their dependencies (§28.3), or of a task
// whose preparation is neither in the transaction nor earlier, or that binds
// a prepared input other than that preparation's.
func (g *GitChoreographyPersist) prepareContinuationMutation(ctx context.Context,
	check choreographyContinuationCheck) (choreographyLedgerMutation, ChoreographyReceipt, bool) {
	proposal := check.Proposal
	if proposal == nil {
		return choreographyLedgerMutation{}, ChoreographyReceipt{}, false
	}
	if check.IsPending || !IsDependencyScopedClaimProtocol(g.opts.BootstrapProtocol) || !proposal.Continuation ||
		proposal.boundInputsDigest == choreographyLedgerMissingIdentity ||
		!g.isContinuationPrepared(*proposal, check.Transaction) || g.isProposalRefused(*proposal) {
		return choreographyLedgerMutation{}, refuseChoreographyContinuation(proposal, ChoreographyRefusalNotReady), false
	}
	mutation, receipt, err := g.prepareClaimMutation(ctx, *proposal)
	if err != nil {
		if outputLog := executionLogger(g.opts.Mailbox.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(choreographyContinuationRefusedMessage,
				logger.Err(err),
				logger.Str(ChoreographyRunLogField, g.opts.Binding.Run),
				logger.Str(ChoreographyTaskLogField, proposal.Task))
		}
		return choreographyLedgerMutation{}, refuseChoreographyContinuation(proposal, ChoreographyRefusalNotReady), false
	}
	mutation.IsContinuation = true
	return mutation, receipt, true
}

// isProposalRefused answers whether a ledger refusal event already binds the
// proposal: a continuation refused when its hold ended is never carried by a
// later transaction.
func (g *GitChoreographyPersist) isProposalRefused(proposal ChoreographyClaimProposal) bool {
	digest, err := ChoreographyProposalDigest(proposal)
	if err != nil {
		return true
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	_, refused := g.refused[digest]
	return refused
}

// isContinuationPrepared answers whether the claimed task's preparation for
// the claim's attempt is in the transaction or on the ledger, and binds the
// prepared input the claim binds.
func (g *GitChoreographyPersist) isContinuationPrepared(proposal ChoreographyClaimProposal,
	transaction []choreographyLedgerMutation) bool {
	if !g.tasks[proposal.Task].NeedsPreparedInput {
		return true
	}
	preparedInputOID, found := g.FindFrameReady(proposal.Task, proposal.Attempt, proposal.ExpectedOID)
	for _, mutation := range transaction {
		event := mutation.Event
		if event.Kind == ChoreographyFrameReady && event.Task == proposal.Task &&
			event.Attempt == proposal.Attempt && event.TaskOID == proposal.ExpectedOID {
			preparedInputOID, found = event.PreparedInputOID, true
		}
	}
	return found && proposal.resolvedBindings != nil &&
		preparedInputOID == proposal.resolvedBindings.PreparedInputOID
}

// persistPendingSettlementTransaction pushes an unresolved transaction again,
// exactly as it was first pushed.
func (g *GitChoreographyPersist) persistPendingSettlementTransaction(ctx context.Context,
	pending []choreographyLedgerMutation, proposal *ChoreographyClaimProposal) (ChoreographyReceipt, error) {
	last := pending[len(pending)-choreographyLedgerSingleEventCount]
	if !last.IsContinuation || proposal == nil {
		return refuseChoreographyContinuation(proposal, ChoreographyRefusalNotReady), g.persistChain(ctx, pending)
	}
	_, receipt, err := g.prepareClaimMutation(ctx, *proposal)
	if err != nil {
		return ChoreographyReceipt{}, err
	}
	if err := g.persistChain(ctx, pending); err != nil {
		return ChoreographyReceipt{}, err
	}
	receipt.Cursor = g.acceptedCursor(receipt.ProposalDigest)
	return receipt, nil
}

// fallBackFromSettlementTransaction writes the settlement alone after a
// refused transaction; the continuation is refused, never admitted outside
// its transaction. Any other failure leaves the transaction pending.
func (g *GitChoreographyPersist) fallBackFromSettlementTransaction(ctx context.Context,
	settlement ChoreographyTaskPackageSettlement, mutation choreographyLedgerMutation,
	proposal *ChoreographyClaimProposal, err error) (ChoreographyReceipt, error) {
	if !errors.Is(err, errChoreographyAtomicRefused) {
		return ChoreographyReceipt{}, err
	}
	if outputLog := executionLogger(g.opts.Mailbox.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(choreographySettlementFallbackMessage,
			logger.Err(err),
			logger.Str(ChoreographyRunLogField, g.opts.Binding.Run),
			logger.Str(ChoreographyTaskLogField, settlement.TaskID))
	}
	return refuseChoreographyContinuation(proposal, ChoreographyRefusalNotReady),
		g.persistSingleTaskPackageSettlement(ctx, settlement, mutation)
}

// refuseChoreographyContinuation is the in-memory refusal of a continuation
// the transaction does not carry; the broker makes it durable through
// PersistRefusal before it answers, and never admits the proposal later.
func refuseChoreographyContinuation(proposal *ChoreographyClaimProposal, reason string) ChoreographyReceipt {
	if proposal == nil {
		return ChoreographyReceipt{}
	}
	digest, _ := ChoreographyProposalDigest(*proposal)
	return ChoreographyReceipt{ChoreographyRunBinding: proposal.ChoreographyRunBinding,
		Kind: choreographyClaimKind, Task: proposal.Task, Attempt: proposal.Attempt,
		Node: proposal.Node, Branch: proposal.Branch, ProposalID: proposal.ProposalID,
		ProposalDigest: digest, GraphRootOID: proposal.GraphRootOID, RefusalReason: reason}
}

// pendingTransactionMutations answers the unresolved transaction whose first
// event has the identity, exactly as it was first pushed.
func (g *GitChoreographyPersist) pendingTransactionMutations(identity string) ([]choreographyLedgerMutation, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.pending == nil || len(g.pending.mutations) == choreographyLedgerNoItems ||
		g.pending.mutations[choreographyLedgerFirstItemIndex].Identity != identity {
		return nil, false
	}
	return slices.Clone(g.pending.mutations), true
}

// FindFrameReady answers the prepared input a signed preparation event binds
// for the task's attempt at its tip.
func (g *GitChoreographyPersist) FindFrameReady(taskID string, attempt int, taskOID string) (string, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, position := range g.taskEventPositionsLocked(taskID) {
		event := g.events[position]
		if event.Kind == ChoreographyFrameReady && event.Attempt == attempt && event.TaskOID == taskOID {
			return event.PreparedInputOID, true
		}
	}
	return choreographyLedgerMissingIdentity, false
}

// choreographySettlementPreparations is what a settlement transaction
// prepares, captured before the broker mutex is taken. release ends the
// native input lane the captures were taken under; it must run after the
// transaction is written, so no native write changes a captured source
// between its capture and its signed preparation.
type choreographySettlementPreparations struct {
	requests []ChoreographyFrameReadyRequest
	release  func()
	// continuation is the continuation waiting for this settlement, with
	// its bindings resolved as the preparations' are; nil for none.
	continuation *choreographyContinuationCapture
}

// prepareSettlementPreparations captures, as a ready-task preparation does,
// the inputs of each task this settlement makes ready and the preparer would
// prepare ahead at once. The settlement is not signed yet, so the captures
// read the ledger as if it were (see withChoreographyPendingSettlement). A
// task that cannot be captured now is left to the preparer.
func (b *FirstNodeBroker) prepareSettlementPreparations(ctx context.Context,
	settlement ChoreographyTaskPackageSettlement) choreographySettlementPreparations {
	none := choreographySettlementPreparations{release: func() {}}
	if b.resolveBindings == nil {
		return none
	}
	b.mu.Lock()
	if b.settlementApplyFence.err != nil {
		b.mu.Unlock()
		return none
	}
	requests, pending := b.collectSettlementReadiesLocked(ctx, settlement)
	entry := b.captureContinuationLocked(settlement.TaskID)
	b.mu.Unlock()
	if pending.Kind == choreographyLedgerMissingIdentity {
		// The settlement carries no preparation, so no continuation either.
		return none
	}
	if len(requests) == choreographyLedgerNoItems && entry == nil {
		return none
	}
	if !b.nativeInputLane.TryRLock() {
		if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(choreographySettlementNativeWriteMessage,
				logger.Str(choreographyPreparationLogTaskField, settlement.TaskID))
		}
		return none
	}
	captureCtx := withChoreographyPendingSettlement(ctx, pending)
	prepared := make([]ChoreographyFrameReadyRequest, choreographyLedgerNoItems, len(requests))
	resolutions := make(map[string]ChoreographyTaskBindings, len(requests))
	for _, request := range requests {
		resolved, err := b.resolveBindings(captureCtx, request.TaskID, b.firstNode)
		if err != nil || resolved.PreparedInputOID == choreographyBrokerAbsentState {
			if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
				outputLog.Debug(choreographySettlementPreparationSkippedMessage,
					logger.Err(err),
					logger.Str(choreographyPreparationLogTaskField, request.TaskID))
			}
			continue
		}
		request.PreparedInputOID = resolved.PreparedInputOID
		prepared = append(prepared, request)
		resolutions[request.TaskID] = resolved
		if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(choreographySettlementPreparedMessage,
				logger.Str(choreographyPreparationLogTaskField, request.TaskID))
		}
	}
	result := choreographySettlementPreparations{requests: prepared, release: b.nativeInputLane.RUnlock}
	if entry != nil {
		result.continuation = b.captureSettlementContinuation(captureCtx, entry, resolutions)
	}
	return result
}

// captureSettlementContinuation resolves the continuation's bindings. Where
// the transaction prepares the continuation's task, the continuation binds
// that preparation (§28.3), so it takes the bindings the preparation was
// resolved with instead of capturing the checkout a second time: a second
// capture costs as much as the first, and one that read a changed checkout,
// or wrote its prepared carrier in another second, would name another
// prepared input and the continuation would be refused. Only a task the
// preparer may prepare ahead is in resolutions, and such a task is never one
// the first node runs itself, whose bindings depend on the node.
func (b *FirstNodeBroker) captureSettlementContinuation(ctx context.Context,
	entry *choreographyPendingContinuation,
	resolutions map[string]ChoreographyTaskBindings) *choreographyContinuationCapture {
	if resolved, isPrepared := resolutions[entry.proposal.Task]; isPrepared {
		if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(choreographySettlementContinuationReusedMessage,
				logger.Str(choreographyPreparationLogTaskField, entry.proposal.Task))
		}
		return &choreographyContinuationCapture{entry: entry, resolved: resolved}
	}
	resolved, err := b.resolveBindings(ctx, entry.proposal.Task, entry.proposal.Node)
	return &choreographyContinuationCapture{entry: entry, resolved: resolved, err: err}
}

// collectSettlementReadiesLocked names, in the fixed task order, the tasks
// whose last held edge this settlement releases and that the preparer would
// take as candidates once it does, with the event that settles the package.
//
// Only a settlement that releases its edges unchanged carries preparations:
// a succeeded task, an admitted output and a package outcome that kills no
// package. Then the settlement changes nothing a candidate depends on except
// the edge itself, so the decision taken here is the preparer's, with one
// exception: where the settlement makes exactly one claimable task ready, it
// prepares that task even beyond the preparation limit. That is the task a
// continuation names (§28.3), and the continuation is refused unless the
// task's preparation is in this transaction or earlier; one more preparation
// in a transaction that is written anyway costs far less than a refused
// continuation and the proposal that follows it.
func (b *FirstNodeBroker) collectSettlementReadiesLocked(ctx context.Context,
	settlement ChoreographyTaskPackageSettlement) ([]ChoreographyFrameReadyRequest, ChoreographyEvent) {
	task := b.tasks[settlement.TaskID]
	if task == nil || b.preparation == nil || !task.terminal || !task.succeeded ||
		!task.pendingPackageSettlement || settlement.OutputAdmissionRejected ||
		task.preparedBlockedBy != choreographyBrokerAbsentState ||
		isChoreographyDeadOutcome(settlement.PackageOutcome) ||
		!b.executionStarted || b.stopping || b.sealed || b.invalidated || b.fault != nil {
		return nil, ChoreographyEvent{}
	}
	children := slices.Clone(task.children)
	slices.SortFunc(children, func(left, right string) int {
		return b.preparation.position[left] - b.preparation.position[right]
	})
	limit := b.preparationLimitLocked(task.spec.Budget)
	continued := b.continuationReadiedTaskLocked(task)
	requests := make([]ChoreographyFrameReadyRequest, choreographyLedgerNoItems, len(children))
	for _, name := range children {
		child := b.tasks[name]
		if child == nil || !b.isSettlementReadiedCandidateLocked(child) {
			continue
		}
		if name != continued &&
			len(b.preparation.prepared)+len(requests) >= min(limit, b.preparationLimitLocked(child.spec.Budget)) {
			continue
		}
		digest, err := b.readyInputsDigest(child)
		if err != nil {
			continue
		}
		requests = append(requests, ChoreographyFrameReadyRequest{TaskID: name, Attempt: child.attempt,
			TaskOID: child.tip, InputsDigest: digest})
	}
	return requests, ChoreographyEvent{Kind: ChoreographyTaskPackageSettled, Task: task.spec.Task,
		Attempt: task.attempt, TaskOID: task.tip, PriorTaskOID: task.tip, Package: task.spec.Package,
		PackageOutcome: settlement.PackageOutcome}
}

// continuationReadiedTaskLocked names the one claimable task the finished
// task's settlement makes ready, the task a continuation may name by that
// alone, or nothing where it makes none or several ready.
func (b *FirstNodeBroker) continuationReadiedTaskLocked(finished *indexedChoreographyTask) string {
	readied := b.settlementReadiedLocked(finished)
	if len(readied) != choreographyContinuationSingleTask {
		return choreographyBrokerAbsentState
	}
	return readied[choreographyLedgerFirstItemIndex]
}

// isSettlementReadiedCandidateLocked is isPreparableLocked for a task whose
// last held edge the settlement being written releases.
func (b *FirstNodeBroker) isSettlementReadiedCandidateLocked(child *indexedChoreographyTask) bool {
	if child.spec.Virtual || child.remaining != choreographySettlementReadiedEdgeCount || child.terminal ||
		child.claim != choreographyBrokerAbsentState || child.frameReady || !b.isPreparationCandidateLocked(child) {
		return false
	}
	if b.outcomePolicy == nil || child.spec.Kind == string(KindPrepare) ||
		child.spec.Package == choreographyBrokerAbsentState {
		return true
	}
	skip, _, err := b.outcomePolicy.ShouldSkip(child.spec.Package)
	return err == nil && !skip
}

// filterSettlementPreparationsLocked keeps the captured preparations whose
// task is still exactly as it was when its capture began.
func (b *FirstNodeBroker) filterSettlementPreparationsLocked(
	requests []ChoreographyFrameReadyRequest) []ChoreographyFrameReadyRequest {
	if b.stopping || b.sealed || b.invalidated || b.fault != nil {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(requests), func(request ChoreographyFrameReadyRequest) bool {
		child := b.tasks[request.TaskID]
		return child == nil || child.attempt != request.Attempt || child.tip != request.TaskOID ||
			!b.isSettlementReadiedCandidateLocked(child)
	})
}

func isChoreographyDeadOutcome(outcome string) bool {
	switch outcome {
	case choreographyBrokerOutcomeFailed, choreographyBrokerOutcomeSkipped,
		choreographyBrokerOutcomeCancelled, choreographyBrokerOutcomeRecordBlocked:
		return choreographyBrokerPackageDead
	default:
		return choreographyBrokerPackageLive
	}
}

// adoptSettlementPreparationsLocked marks the tasks the settlement made ready
// whose preparation its transaction signed, so the preparer skips them.
func (b *FirstNodeBroker) adoptSettlementPreparationsLocked(task *indexedChoreographyTask) {
	finder, ok := b.persist.(interface {
		FindFrameReady(string, int, string) (string, bool)
	})
	if !ok {
		return
	}
	for _, name := range task.children {
		child := b.tasks[name]
		if child == nil || child.spec.Virtual || child.remaining != choreographyBrokerNoClaimableEdges ||
			child.terminal || child.frameReady || child.claim != choreographyBrokerAbsentState {
			continue
		}
		if preparedInputOID, found := finder.FindFrameReady(name, child.attempt, child.tip); found {
			child.frameReady, child.preparedInputOID = choreographyBrokerTaskFrameReady, preparedInputOID
		}
	}
}

type choreographyPendingSettlementKey struct{}

// withChoreographyPendingSettlement lets a binding capture read the ledger as
// if the settlement event were already signed: the event is written in the
// same transaction as the preparation the capture is for.
func withChoreographyPendingSettlement(ctx context.Context, event ChoreographyEvent) context.Context {
	return context.WithValue(ctx, choreographyPendingSettlementKey{}, event)
}

func findChoreographyPendingSettlement(ctx context.Context) (ChoreographyEvent, bool) {
	event, ok := ctx.Value(choreographyPendingSettlementKey{}).(ChoreographyEvent)
	return event, ok
}

// applyPendingSettlement applies an unsigned settlement event to copies of
// the state it changes and answers the function that restores the signed
// state. The signed event, once read, applies to the restored state as usual.
func (c *ChoreographyBindingCache) applyPendingSettlement(ctx context.Context,
	event ChoreographyEvent) (func(), error) {
	pendingTask, rejectedOutputs := c.pendingTask, c.rejectedOutputs
	outcomes, providers, stages, outputMemo := c.outcomes, c.providers, c.stages, c.outputMemo
	restore := func() {
		c.pendingTask, c.rejectedOutputs = pendingTask, rejectedOutputs
		c.outcomes, c.providers, c.stages, c.outputMemo = outcomes, providers, stages, outputMemo
	}
	c.pendingTask, c.rejectedOutputs = maps.Clone(pendingTask), maps.Clone(rejectedOutputs)
	c.outcomes, c.providers, c.stages = maps.Clone(outcomes), maps.Clone(providers), maps.Clone(stages)
	c.outputMemo = make(map[string][]plan.Output)
	if err := c.apply(ctx, event); err != nil {
		restore()
		return nil, err
	}
	return restore, nil
}
