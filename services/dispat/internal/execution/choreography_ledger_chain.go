// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/kit/pkg/logger"
)

const choreographyLedgerTransactionEmptyError = "execution: ledger transaction names no event"
const choreographyContinuationOutsideSettlementError = "execution: continuation claim does not end a settlement transaction"
const choreographyLedgerTransactionRefGapErrorFormat = "execution: ledger transaction moves %s from %s although its earlier event left it at %s"
const choreographyLedgerTransactionBranchSeparator = ","
const choreographyLedgerTransactionWrittenMessage = "ledger transaction written"
const choreographyLedgerTransactionEventMessage = "ledger transaction event"
const choreographyLedgerTransactionEventsLogField = "events"
const choreographyLedgerTransactionSequenceLogField = "sequence"
const choreographyLedgerTransactionKindLogField = "kind"
const choreographyLedgerTransactionLedgerLogField = "ledger"
const choreographyLedgerSingleEventCount = 1

// choreographyLedgerTransactionOutcome is what one exact listing of a
// transaction's refs says about its push.
type choreographyLedgerTransactionOutcome int

const (
	choreographyLedgerTransactionUnresolved choreographyLedgerTransactionOutcome = iota
	choreographyLedgerTransactionLanded
	choreographyLedgerTransactionNotLanded
)

// choreographyAtomicPush is the ledger transaction whose push this process
// started and has not confirmed yet: one signed event, or several consecutive
// ones (§28.4), each commit with the previous one as its ledger parent. It
// stays pending until one listing proves all of its refs at their new OIDs,
// or a refusal proves all of them at their prior OIDs.
type choreographyAtomicPush struct {
	mutations             []choreographyLedgerMutation
	oldLedger             string
	newLedgers            []string
	reconciled            bool
	uncertainDecisionPush *decisionDependencyPush
}

func (p *choreographyAtomicPush) newLedger() string {
	return p.newLedgers[len(p.newLedgers)-choreographyLedgerLastTaskEventOffset]
}

func (p *choreographyAtomicPush) isSettlement() bool {
	if p == nil || len(p.mutations) == choreographyLedgerNoItems {
		return false
	}
	_, isSettlement := choreographySettlementIdentity(p.mutations[choreographyLedgerFirstItemIndex].Event)
	return isSettlement
}

func (p *choreographyAtomicPush) findMutation(identity string) (choreographyLedgerMutation, bool) {
	if p == nil {
		return choreographyLedgerMutation{}, false
	}
	for _, mutation := range p.mutations {
		if mutation.Identity == identity {
			return mutation, true
		}
	}
	return choreographyLedgerMutation{}, false
}

// singleMutation answers the event of a one-event transaction. A caller that
// reconciles one exact pending event never takes it from inside a chain.
func (p *choreographyAtomicPush) singleMutation() (choreographyLedgerMutation, bool) {
	if p == nil || len(p.mutations) != choreographyLedgerSingleEventCount {
		return choreographyLedgerMutation{}, false
	}
	return p.mutations[choreographyLedgerFirstItemIndex], true
}

// refAdvances merges the refs of every event into one leased set: a ref
// named by several events is leased on the OID it had before the first of
// them and advanced to the OID the last of them leaves. Task and slot refs
// keep the order the events name them in; the ledger comes last.
func (p *choreographyAtomicPush) refAdvances(ledgerBranch string) ([]gitx.BranchAdvance, error) {
	refs := make([]gitx.BranchAdvance, choreographyLedgerNoItems, choreographyLedgerAtomicRefCapacity)
	positions := make(map[string]int)
	add := func(branch, oldOID, newOID string) error {
		if branch == choreographyLedgerMissingIdentity {
			return nil
		}
		position, seen := positions[branch]
		if !seen {
			positions[branch] = len(refs)
			refs = append(refs, gitx.BranchAdvance{Branch: branch, ExpectedOld: oldOID, OID: newOID})
			return nil
		}
		if refs[position].OID != oldOID {
			return fmt.Errorf(choreographyLedgerTransactionRefGapErrorFormat, branch, oldOID, refs[position].OID)
		}
		refs[position].OID = newOID
		return nil
	}
	for _, mutation := range p.mutations {
		if err := add(mutation.TaskBranch, mutation.OldTaskOID, mutation.NewTaskOID); err != nil {
			return nil, err
		}
		if err := add(mutation.SlotBranch, mutation.OldSlotOID, mutation.NewSlotOID); err != nil {
			return nil, err
		}
	}
	refs = append(refs, gitx.BranchAdvance{Branch: ledgerBranch,
		ExpectedOld: p.oldLedger, OID: p.newLedger()})
	return refs, nil
}

func (p *choreographyAtomicPush) branchesOfKind(isSlot bool) string {
	branches := make([]string, choreographyLedgerNoItems, len(p.mutations))
	for _, mutation := range p.mutations {
		branch := mutation.TaskBranch
		if isSlot {
			branch = mutation.SlotBranch
		}
		if branch != choreographyLedgerMissingIdentity && !slices.Contains(branches, branch) {
			branches = append(branches, branch)
		}
	}
	return strings.Join(branches, choreographyLedgerTransactionBranchSeparator)
}

// classifyLedgerTransactionTips reads one exact listing of every ref of a
// transaction. The push moves them together, so they are all at their new
// OIDs or all at their prior ones; anything else has no verified outcome.
func classifyLedgerTransactionTips(refs []gitx.BranchAdvance, tips map[string]string,
	readErr error) choreographyLedgerTransactionOutcome {
	if readErr != nil {
		return choreographyLedgerTransactionUnresolved
	}
	areAllNew, areAllPrior := true, true
	for _, ref := range refs {
		tip := tips[ref.Branch]
		areAllNew = areAllNew && tip == ref.OID
		areAllPrior = areAllPrior && tip == ref.ExpectedOld
	}
	if areAllNew {
		return choreographyLedgerTransactionLanded
	}
	if areAllPrior {
		return choreographyLedgerTransactionNotLanded
	}
	return choreographyLedgerTransactionUnresolved
}

func (g *GitChoreographyPersist) pendingTaskOID(identity string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if mutation, found := g.pending.findMutation(identity); found {
		return mutation.NewTaskOID
	}
	return choreographyLedgerMissingIdentity
}

func (g *GitChoreographyPersist) pendingResultReceiptOID(identity string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if mutation, found := g.pending.findMutation(identity); found &&
		(mutation.Event.Kind == ChoreographyResultAccepted || mutation.Event.Kind == ChoreographyAckAccepted) {
		return mutation.Event.ResultReceiptOID
	}
	return choreographyLedgerMissingIdentity
}

func (g *GitChoreographyPersist) pendingClaimAssignmentOID(identity string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if mutation, found := g.pending.findMutation(identity); found &&
		mutation.Event.Kind == ChoreographyClaimAccepted {
		return mutation.Event.AssignmentOID
	}
	return choreographyLedgerMissingIdentity
}

// fenceLedgerOnlyTaskEvent gives a task event that only advances the ledger
// a no-op compare-and-swap of its canonical ref. Without it a foreign tip
// could coexist with a signed refusal, ready-frame or package settlement and
// poison later admission.
func (g *GitChoreographyPersist) fenceLedgerOnlyTaskEvent(mutation choreographyLedgerMutation) choreographyLedgerMutation {
	if mutation.TaskBranch != choreographyLedgerMissingIdentity {
		return mutation
	}
	switch mutation.Event.Kind {
	case ChoreographyClaimRefused, ChoreographyFrameReady,
		ChoreographyNoClaimPackageSettled, ChoreographyTaskPackageSettled,
		ChoreographyInertCancelSettled:
		if spec := g.tasks[mutation.Event.Task]; spec.Task != choreographyLedgerMissingIdentity {
			mutation.TaskBranch = spec.Branch
			mutation.OldTaskOID = mutation.Event.TaskOID
		}
	}
	return mutation
}

func (g *GitChoreographyPersist) persistAtomic(ctx context.Context, mutation choreographyLedgerMutation) error {
	return g.persistChain(ctx, []choreographyLedgerMutation{mutation})
}

// persistChain writes consecutive signed ledger events as one transaction:
// each event is its own commit whose ledger parent is the previous one, and
// one atomic push leases every ref the events move on its exact prior OID.
// Readers replay the events exactly as if they had been written one by one;
// no ledger head ever names an inner commit, so no reader sees part of it.
// A retry after an unresolved push must name the same events. It reuses the
// same commits if the settlement still needs to be pushed.
func (g *GitChoreographyPersist) persistChain(ctx context.Context, mutations []choreographyLedgerMutation) error {
	if len(mutations) == choreographyLedgerNoItems {
		return fmt.Errorf(choreographyLedgerTransactionEmptyError)
	}
	mutations = slices.Clone(mutations)
	for i := range mutations {
		mutations[i] = g.fenceLedgerOnlyTaskEvent(mutations[i])
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.settlementReplayFault != nil {
		return g.settlementReplayFault
	}
	if g.settlementApplyFault != nil {
		return g.settlementApplyFault
	}
	if g.pending != nil {
		if len(g.pending.mutations) != len(mutations) {
			return fmt.Errorf(choreographyLedgerPendingCASErr)
		}
		for i := range mutations {
			mutations[i].Event.Sequence = g.pending.mutations[i].Event.Sequence
		}
		if !reflect.DeepEqual(g.pending.mutations, mutations) {
			return fmt.Errorf(choreographyLedgerPendingCASErr)
		}
		if g.pending.isSettlement() {
			if err := g.syncLedgerLocked(ctx); err != nil {
				return err
			}
			if g.pending == nil {
				return nil
			}
		}
	}
	if g.pending == nil {
		pending, err := g.prepareLedgerTransactionLocked(ctx, mutations)
		if err != nil {
			return err
		}
		g.pending = pending
	}
	pending := g.pending
	refs, err := pending.refAdvances(g.opts.Ledger.Branch)
	if err != nil {
		return err
	}
	if err := g.pushLedgerTransactionLocked(ctx, pending, refs); err != nil {
		return err
	}
	indexed, indexErr := g.isPendingIndexedLocked(pending)
	if indexErr != nil {
		return indexErr
	}
	g.finishLedgerTransactionLocked(ctx, refs)
	if pending.reconciled {
		g.logSettlementReadback(pending, choreographySettlementImmediateReadback)
	}
	if indexed {
		return nil
	}
	for i, mutation := range pending.mutations {
		g.indexSettledEventLocked(mutation.Event, pending.newLedgers[i])
	}
	findLedgerReadStep(ctx).remember(g.ledgerTip)
	g.pruneRetiredDecisionPushesLocked()
	g.resolveDecisionDependenciesLocked()
	g.logLedgerTransaction(pending)
	return nil
}

func (g *GitChoreographyPersist) logLedgerTransaction(pending *choreographyAtomicPush) {
	if len(pending.mutations) == choreographyLedgerSingleEventCount {
		return
	}
	log := g.opts.Mailbox.log
	for i, mutation := range pending.mutations {
		if outputLog := executionLogger(log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
			outputLog.Trace(choreographyLedgerTransactionEventMessage,
				logger.Str(ChoreographyRunLogField, g.opts.Binding.Run),
				logger.Str(ChoreographyTaskLogField, mutation.Event.Task),
				logger.Str(choreographyLedgerTransactionKindLogField, string(mutation.Event.Kind)),
				logger.Uint64(choreographyLedgerTransactionSequenceLogField, mutation.Event.Sequence),
				logger.Str(choreographyLedgerTransactionLedgerLogField, pending.newLedgers[i]))
		}
	}
	if outputLog := executionLogger(log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(choreographyLedgerTransactionWrittenMessage,
			logger.Str(ChoreographyRunLogField, g.opts.Binding.Run),
			logger.Int(choreographyLedgerTransactionEventsLogField, len(pending.mutations)),
			logger.Str(choreographyLedgerTransactionLedgerLogField, pending.newLedger()))
	}
}

// choreographyLedgerTransactionState is the ledger state an event of a
// transaction is judged against: the indexed state, advanced by the
// transaction's earlier events.
type choreographyLedgerTransactionState struct {
	sealed           bool
	stopping         bool
	executionStarted bool
	taskTips         map[string]string
}

func (s *choreographyLedgerTransactionState) apply(event ChoreographyEvent) {
	s.taskTips[event.Task] = event.TaskOID
	switch event.Kind {
	case ChoreographyRunSealed:
		s.sealed = choreographyLedgerSealed
	case ChoreographyRunStopping, ChoreographyInputInvalidation:
		s.stopping = choreographyLedgerStopping
	case ChoreographyExecutionStarted:
		s.executionStarted = choreographyLedgerExecutionStarted
	}
}

func (g *GitChoreographyPersist) signedTaskTipLocked(state *choreographyLedgerTransactionState,
	spec ChoreographyTaskSpec) string {
	if tip, found := state.taskTips[spec.Task]; found {
		return tip
	}
	if events := g.taskEvents[spec.Task]; len(events) != choreographyLedgerNoItems {
		return g.events[events[len(events)-choreographyLedgerLastTaskEventOffset]].TaskOID
	}
	return spec.ReservationOID
}

// prepareLedgerTransactionLocked judges every event at the state the earlier
// events of the same transaction leave and writes its signed commit. Nothing
// is pushed and nothing is indexed here.
func (g *GitChoreographyPersist) prepareLedgerTransactionLocked(ctx context.Context,
	mutations []choreographyLedgerMutation) (*choreographyAtomicPush, error) {
	prior := g.ledgerTip
	if err := g.syncLedgerLocked(ctx); err != nil {
		return nil, err
	}
	if !g.initialized {
		return nil, fmt.Errorf(choreographyLedgerInitPendingErr)
	}
	base := g.ledgerTip
	state := &choreographyLedgerTransactionState{sealed: g.sealed, stopping: g.stopping,
		executionStarted: g.executionStarted, taskTips: make(map[string]string)}
	pending := &choreographyAtomicPush{mutations: mutations, oldLedger: base,
		newLedgers: make([]string, choreographyLedgerNoItems, len(mutations))}
	previous := base
	for i := range mutations {
		mutation := &mutations[i]
		if state.sealed {
			return nil, fmt.Errorf(choreographyLedgerRunSealedErr)
		}
		if state.stopping && (mutation.Event.Kind == ChoreographyClaimAccepted || mutation.Event.Kind == ChoreographyMemberJoined || mutation.Event.Kind == ChoreographyExecutionStarted) {
			return nil, fmt.Errorf(choreographyLedgerAdmissionStoppedErr)
		}
		if !state.executionStarted && mutation.Event.Kind == ChoreographyClaimAccepted {
			return nil, fmt.Errorf(choreographyExecutionNotStartedError)
		}
		if base != prior {
			return nil, fmt.Errorf(choreographyLedgerAdvancedErr)
		}
		if mutation.ExpectedLedgerOID != choreographyLedgerMissingIdentity && mutation.ExpectedLedgerOID != base {
			return nil, fmt.Errorf(choreographyLedgerStaleEpochErr)
		}
		// A claim inside a transaction is judged at the head the transaction
		// was decided at: the transaction's own earlier events are exempt
		// from its stale rule, and every event before them is not.
		if binding := mutation.ClaimBinding; binding != nil &&
			!g.judgeClaimBindingLocked(binding.Task, binding.Node, binding.LedgerOID).IsAdmissible() {
			return nil, errChoreographyClaimBindingMoved
		}
		if err := g.checkTransactionTaskTipLocked(state, *mutation); err != nil {
			return nil, err
		}
		if mutation.IsContinuation {
			if !isChoreographySettlementTransactionPrefix(mutations[:i]) {
				return nil, fmt.Errorf(choreographyContinuationOutsideSettlementError)
			}
			mutation.Event.SettlementLedgerOID = pending.newLedgers[choreographyLedgerFirstItemIndex]
		}
		mutation.Event.Sequence = g.sequence + choreographyLedgerFirstSequence + uint64(i)
		newLedger, err := g.commitLedgerEvent(ctx, *mutation, previous)
		if err != nil {
			return nil, err
		}
		pending.newLedgers = append(pending.newLedgers, newLedger)
		state.apply(mutation.Event)
		previous = newLedger
	}
	if _, err := pending.refAdvances(g.opts.Ledger.Branch); err != nil {
		return nil, err
	}
	return pending, nil
}

func (g *GitChoreographyPersist) checkTransactionTaskTipLocked(state *choreographyLedgerTransactionState,
	mutation choreographyLedgerMutation) error {
	spec, known := g.tasks[mutation.Event.Task]
	if !known {
		if mutation.TaskBranch != choreographyLedgerMissingIdentity {
			return fmt.Errorf(choreographyLedgerTaskTipDiffersFromSignedHistoryErr)
		}
		return nil
	}
	signedTip := g.signedTaskTipLocked(state, spec)
	if signedTip == choreographyLedgerMissingIdentity ||
		mutation.TaskBranch != choreographyLedgerMissingIdentity &&
			(spec.Branch != mutation.TaskBranch || mutation.OldTaskOID != signedTip) {
		return fmt.Errorf(choreographyLedgerTaskTipDiffersFromSignedHistoryErr)
	}
	if _, err := choreographySignedTaskTipTransition(signedTip, mutation.Event); err != nil ||
		mutation.NewTaskOID != mutation.Event.TaskOID {
		return fmt.Errorf(choreographyLedgerTaskTipDiffersFromSignedHistoryErr)
	}
	return nil
}

// commitLedgerEvent writes one signed ledger record whose ledger parent is
// previous: the head the transaction was decided at, or the transaction's
// previous event.
func (g *GitChoreographyPersist) commitLedgerEvent(ctx context.Context,
	mutation choreographyLedgerMutation, previous string) (string, error) {
	record := choreographyLedgerRecord{ChoreographyRunBinding: g.opts.Binding,
		Sequence: mutation.Event.Sequence, Event: &mutation.Event,
		Budget: mutation.Budget, Node: mutation.Node, CapacityDelta: mutation.Delta}
	document, err := json.Marshal(record)
	if err != nil {
		return choreographyLedgerMissingIdentity, err
	}
	if len(document) > returnReplyLimit {
		return choreographyLedgerMissingIdentity, fmt.Errorf(choreographyLedgerEventSizeErr)
	}
	parents := []string{previous, mutation.NewTaskOID}
	if mutation.NewSlotOID != choreographyLedgerMissingIdentity {
		parents = append(parents, mutation.NewSlotOID)
	} else if mutation.Event.Kind == ChoreographyFrameReady && mutation.Event.PreparedInputOID != choreographyLedgerMissingIdentity {
		parents = append(parents, mutation.Event.PreparedInputOID)
	} else if (mutation.Event.Kind == ChoreographyResultAccepted ||
		mutation.Event.Kind == ChoreographyAckAccepted ||
		mutation.Event.Kind == ChoreographyPickupSettled) &&
		mutation.Event.ResultReceiptOID != choreographyLedgerMissingIdentity &&
		mutation.Event.ResultReceiptOID != mutation.Event.TaskOID {
		parents = append(parents, mutation.Event.ResultReceiptOID)
	}
	return g.opts.Mailbox.commitMessage(ctx, choreographyLedgerKind, document, parents, nil)
}

func ledgerTransactionBranches(refs []gitx.BranchAdvance) []string {
	branches := make([]string, choreographyLedgerNoItems, len(refs))
	for _, ref := range refs {
		branches = append(branches, ref.Branch)
	}
	return branches
}

// pushLedgerTransactionLocked pushes every ref of the transaction in one
// leased atomic push. A push that reports every ref applied landed: git
// reports a ref applied only once the remote holds this exact object there,
// so a read after it would report the same. Any other outcome is decided by
// one exact listing of all the refs (§28.4). Only a refusal that left every
// ref at its prior OID proves nothing landed; a lost reply keeps the
// transaction pending even then, because the push may still land, and its
// retry reuses the same commits.
func (g *GitChoreographyPersist) pushLedgerTransactionLocked(ctx context.Context,
	pending *choreographyAtomicPush, refs []gitx.BranchAdvance) error {
	mailbox := g.opts.Mailbox
	branches := ledgerTransactionBranches(refs)
	for refusal := choreographyLedgerRefusalStartAttempt; ; refusal++ {
		pushErr := mailbox.remote.PushAtomicAdvances(ctx, mailbox.endpoint, refs)
		if pushErr == nil {
			return nil
		}
		tips, readErr := mailbox.readRemoteTips(ctx, branches)
		outcome := classifyLedgerTransactionTips(refs, tips, readErr)
		if outcome == choreographyLedgerTransactionLanded {
			pending.reconciled = true
			return nil
		}
		if outcome == choreographyLedgerTransactionNotLanded {
			g.observeDecisionHeadLocked(pending.oldLedger)
		}
		if errors.Is(pushErr, gitx.ErrRemoteRefused) && outcome == choreographyLedgerTransactionNotLanded {
			if refusal < choreographyAtomicRefusalRetryCount && ctx.Err() == nil {
				continue
			}
			g.rememberRetiredDecisionPushLocked(pending.uncertainDecisionPush)
			g.pending = nil
			return fmt.Errorf(choreographyAtomicRefusedErrorFormat,
				pending.branchesOfKind(false), pending.branchesOfKind(true), g.opts.Ledger.Branch,
				errors.Join(errChoreographyAtomicRefused, pushErr))
		}
		if pending.uncertainDecisionPush == nil {
			pending.uncertainDecisionPush = &decisionDependencyPush{
				oldLedger:     pending.oldLedger,
				firstSequence: pending.mutations[choreographyLedgerFirstItemIndex].Event.Sequence,
				ledgerOIDs:    pending.newLedgers,
			}
		}
		return fmt.Errorf(choreographyLedgerCASUnresolvedFormat,
			pending.branchesOfKind(false), g.opts.Ledger.Branch,
			errors.Join(errChoreographyAtomicUnresolved,
				joinAtomicPushErrors(pushErr, readErr)))
	}
}

// confirmIndexedPendingSettlementLocked runs after reading the signed ledger.
// Only its complete matching transaction and one exact listing of all its refs
// prove the pending write landed.
func (g *GitChoreographyPersist) confirmIndexedPendingSettlementLocked(ctx context.Context) error {
	pending := g.pending
	indexed, err := g.isPendingIndexedLocked(pending)
	if err != nil {
		return g.unresolvedSettlementReadback(err)
	}
	if !indexed {
		return nil
	}
	refs, err := pending.refAdvances(g.opts.Ledger.Branch)
	if err != nil {
		return g.unresolvedSettlementReadback(err)
	}
	// Replay can read the ledger and task refs separately. Confirmation needs
	// one fresh listing that sees every ref together.
	tips, err := g.opts.Mailbox.readRemoteTips(withJoinReadStep(ctx), ledgerTransactionBranches(refs))
	if classifyLedgerTransactionTips(refs, tips, err) != choreographyLedgerTransactionLanded {
		return g.unresolvedSettlementReadback(err)
	}
	g.finishLedgerTransactionLocked(ctx, refs)
	g.logSettlementReadback(pending, choreographySettlementIndexedReadback)
	return nil
}

const (
	choreographySettlementReadbackMessage   = "confirmed the signed settlement after a failed push response"
	choreographySettlementReadbackLogField  = "readback"
	choreographySettlementImmediateReadback = "immediate"
	choreographySettlementIndexedReadback   = "indexed"
)

func (g *GitChoreographyPersist) logSettlementReadback(pending *choreographyAtomicPush, readback string) {
	if !pending.isSettlement() {
		return
	}
	event := pending.mutations[choreographyLedgerFirstItemIndex].Event
	if outputLog := executionLogger(g.opts.Mailbox.log, logger.LevelInfo); outputLog.IsEnabled(logger.LevelInfo) {
		outputLog.Info(choreographySettlementReadbackMessage,
			logger.Str(ChoreographyRunLogField, g.opts.Binding.Run),
			logger.Str(ChoreographyTaskLogField, event.Task),
			logger.Str(choreographySettlementKindLogField, string(event.Kind)),
			logger.Str(choreographySettlementReadbackLogField, readback))
	}
}

func (g *GitChoreographyPersist) unresolvedSettlementReadback(err error) error {
	return fmt.Errorf(choreographyLedgerCASUnresolvedFormat,
		g.pending.branchesOfKind(false), g.opts.Ledger.Branch,
		errors.Join(errChoreographyAtomicUnresolved, err))
}

func (g *GitChoreographyPersist) finishLedgerTransactionLocked(ctx context.Context, refs []gitx.BranchAdvance) {
	if g.opts.OnRefAdvance != nil {
		for _, ref := range refs {
			g.opts.OnRefAdvance(ctx, ChoreographyRefAdvance{Branch: ref.Branch,
				OldOID: ref.ExpectedOld, NewOID: ref.OID})
		}
	}
	g.pending = nil
}

// indexSettledEventLocked appends one event this process read back from the
// remote to the index, exactly as a replay of the ledger would.
func (g *GitChoreographyPersist) indexSettledEventLocked(event ChoreographyEvent, oid string) {
	g.indexPhysicalLedgerEventLocked(event, oid)
	g.settlements.record(event)
	g.indexTaskEventLocked(event)
	if event.Package != choreographyLedgerMissingIdentity && event.PackageOutcome != choreographyLedgerMissingIdentity &&
		(event.Kind == ChoreographyTerminal || event.Kind == ChoreographyBlocked || event.Kind == ChoreographyNoClaimPackageSettled || event.Kind == ChoreographyInertCancelSettled || event.Kind == ChoreographyTaskPackageSettled) {
		g.packageState[event.Package] = event.PackageOutcome
	}
	if event.Kind == ChoreographyRunSealed {
		g.sealed = choreographyLedgerSealed
	}
	if event.Kind == ChoreographyRunStopping || event.Kind == ChoreographyInputInvalidation {
		g.stopping = choreographyLedgerStopping
	}
	if event.Kind == ChoreographyExecutionStarted {
		g.executionStarted = choreographyLedgerExecutionStarted
		g.admissionDeadlineUTC = event.AdmissionDeadlineUTC
	}
	cursor := ChoreographyEventCursor{OID: oid, Sequence: g.sequence}
	switch event.Kind {
	case ChoreographyClaimAccepted, ChoreographyResultAccepted, ChoreographyAckAccepted:
		g.accepted[event.ProposalDigest] = cursor
	case ChoreographyClaimRefused:
		g.refused[event.ProposalDigest] = cursor
	case ChoreographyMemberJoined:
		if g.joined == nil {
			g.joined = make(map[string]ChoreographyEventCursor)
		}
		g.joined[event.ProposalDigest] = cursor
	case ChoreographyMemberDraining:
		if g.drained == nil {
			g.drained = make(map[string]ChoreographyEventCursor)
		}
		g.drained[event.ProposalDigest] = cursor
	case ChoreographyMemberJoinRefused:
		if g.joinRefused == nil {
			g.joinRefused = make(map[string]ChoreographyEventCursor)
		}
		g.joinRefused[event.ProposalDigest] = cursor
	}
}

// isPendingIndexedLocked answers whether a reader already indexed the
// pending transaction while its push outcome was unknown. Remote confirmation
// above stays mandatory. The transaction counts as indexed exactly when its
// last commit is: the remote never named an inner commit, so an index that
// holds one without the last does not describe this transaction.
func (g *GitChoreographyPersist) isPendingIndexedLocked(pending *choreographyAtomicPush) (bool, error) {
	first := pending.mutations[choreographyLedgerFirstItemIndex].Event.Sequence
	last := first + uint64(len(pending.mutations)-choreographyLedgerLastTaskEventOffset)
	prior, knownPrior := g.eventIndex[pending.oldLedger]
	if !knownPrior || prior+choreographyLedgerFirstSequence != first {
		return choreographyPendingEventNotIndexed, fmt.Errorf(choreographyLedgerPendingCASErr)
	}
	for _, mutation := range pending.mutations {
		if mutation.ExpectedLedgerOID != choreographyLedgerMissingIdentity &&
			mutation.ExpectedLedgerOID != pending.oldLedger {
			return choreographyPendingEventNotIndexed, fmt.Errorf(choreographyLedgerPendingCASErr)
		}
	}
	if _, found := g.eventIndex[pending.newLedger()]; !found {
		for _, oid := range pending.newLedgers {
			if _, inner := g.eventIndex[oid]; inner {
				return choreographyPendingEventNotIndexed, fmt.Errorf(choreographyLedgerPendingCASErr)
			}
		}
		if g.ledgerTip != pending.oldLedger || g.sequence != prior {
			return choreographyPendingEventNotIndexed, fmt.Errorf(choreographyLedgerPendingCASErr)
		}
		return choreographyPendingEventNotIndexed, nil
	}
	if g.ledgerTip != pending.newLedger() || g.sequence != last ||
		last > uint64(len(g.events)) || last > uint64(len(g.eventOIDs)) {
		return choreographyPendingEventNotIndexed, fmt.Errorf(choreographyLedgerPendingCASErr)
	}
	for i, mutation := range pending.mutations {
		sequence := first + uint64(i)
		oid := pending.newLedgers[i]
		expected := mutation.Event
		expected.LedgerOID = oid
		if indexed := g.eventIndex[oid]; indexed != sequence ||
			g.eventOIDs[sequence-choreographyLedgerFirstSequence] != oid ||
			!reflect.DeepEqual(g.events[sequence-choreographyLedgerFirstSequence], expected) {
			return choreographyPendingEventNotIndexed, fmt.Errorf(choreographyLedgerPendingCASErr)
		}
	}
	return choreographyPendingEventIndexed, nil
}

// pendingTransactionOf answers how many events the pending transaction that
// holds identity has, so a retry rebuilds the transaction it retries.
func (g *GitChoreographyPersist) pendingTransactionOf(identity string) (int, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, found := g.pending.findMutation(identity); !found {
		return choreographyLedgerNoItems, false
	}
	return len(g.pending.mutations), true
}

// A retained repeat has a physical ledger position without a new task event.
func (g *GitChoreographyPersist) indexPhysicalLedgerEventLocked(event ChoreographyEvent, oid string) {
	g.ledgerTip = oid
	g.sequence++
	event.LedgerOID = oid
	g.events = append(g.events, event)
	g.eventOIDs = append(g.eventOIDs, oid)
	g.eventIndex[oid] = g.sequence
}
