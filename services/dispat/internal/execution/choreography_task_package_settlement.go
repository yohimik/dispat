// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"fmt"
)

const (
	choreographyTaskPackageSettlementStateError        = "execution: task package settlement lacks exact pending signed finality"
	choreographyTaskPackageSettlementPersistError      = "execution: task package settlement has no canonical ledger persistence"
	choreographyTaskPackageSettlementIdentityPrefix    = "task-package-settle:"
	choreographyTaskPackageSettlementIdentitySeparator = ":"
	choreographyTaskPackageSettlementNoIdentity        = ""
	choreographyTaskPackageSettlementComplete          = false
	choreographyTaskPackageSettlementFound             = true
	choreographyTaskPackageSettlementMissing           = false
	choreographyTaskPackageSettlementNoWeight          = 0
	choreographyTaskPackageSettlementOutcomeMismatch   = "execution: settled task package outcome differs from exact signed record"
	choreographyTaskPackageSettlementCausalOrderError  = "execution: noncausal failed task package settlement precedes signed package failure"
	choreographyTaskPackageSettlementAdmissionError    = "execution: rejected output admission does not match signed task and package finality"
)

// ChoreographyTaskPackageSettlement is the first node's signed conclusion
// after output admission and the package's sibling and hook barrier. The
// disposition is independent of the worker's immutable Result status.
type ChoreographyTaskPackageSettlement struct {
	TaskID                  string
	TerminalOID             string
	PackageOutcome          string
	OutputAdmissionRejected bool
}

type choreographyTaskPackageSettlementCheck struct {
	Task         ChoreographyTaskSpec
	Outcome      string
	Succeeded    bool
	PriorOutcome string
}

func validateChoreographyTaskPackageSettlementOutcome(spec ChoreographyTaskSpec,
	succeeded bool, settlement ChoreographyTaskPackageSettlement) error {
	outcome := settlement.PackageOutcome
	dead := outcome == choreographyGitOutcomeFailed || outcome == choreographyGitOutcomeSkipped ||
		outcome == choreographyGitOutcomeCancelled
	if spec.Kind == string(KindPrepare) && settlement.OutputAdmissionRejected &&
		outcome == choreographyTaskPackageSettlementNoIdentity &&
		!spec.ExecutorOwned && !spec.LocalAuthority && !spec.Recording {
		return nil
	}
	if settlement.OutputAdmissionRejected &&
		(!dead || spec.LocalAuthority || spec.Recording || spec.ExecutorOwned) {
		return fmt.Errorf(choreographyTaskPackageSettlementAdmissionError)
	}
	if succeeded && dead && !spec.LocalAuthority && !spec.Recording && !spec.ExecutorOwned {
		return nil
	}
	return validateChoreographyPackageOutcome(ChoreographyPackageOutcomeCheck{
		Task: spec, Outcome: outcome, Succeeded: succeeded})
}

func validateTaskPackageSettlementOrder(check choreographyTaskPackageSettlementCheck) error {
	if check.Outcome != choreographyTaskPackageSettlementNoIdentity || check.Succeeded ||
		check.Task.Kind == string(KindPrepare) {
		return nil
	}
	switch check.PriorOutcome {
	case choreographyBrokerOutcomeFailed, choreographyBrokerOutcomeCancelled,
		choreographyBrokerOutcomeSkipped, choreographyBrokerOutcomeRecordBlocked:
		return nil
	default:
		return fmt.Errorf(choreographyTaskPackageSettlementCausalOrderError)
	}
}

func (g *GitChoreographyPersist) taskEventPositionsLocked(taskID string) []int {
	if g.taskEvents == nil {
		g.taskEvents = make(map[string][]int)
		for position, event := range g.events {
			if !event.repeatedSettlement {
				g.taskEvents[event.Task] = append(g.taskEvents[event.Task], position)
			}
		}
	}
	return g.taskEvents[taskID]
}

// SettleTaskPackage releases a terminal task's graph edges only after the
// executor has settled same-package siblings and any failure hooks. Its
// earlier signed terminal already released weighted run and node capacity.
func (b *FirstNodeBroker) SettleTaskPackage(ctx context.Context, settlement ChoreographyTaskPackageSettlement) error {
	ctx = withLedgerReadStep(ctx)
	preparations := b.prepareSettlementPreparations(ctx, settlement)
	defer preparations.release()
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.packageSettlementWriteError(ChoreographyTaskPackageSettled, settlement.TaskID); err != nil {
		return err
	}
	taskID, packageOutcome := settlement.TaskID, settlement.PackageOutcome
	task := b.tasks[taskID]
	if task == nil || !task.terminal ||
		task.spec.Package == choreographyTaskPackageSettlementNoIdentity ||
		task.tip == choreographyTaskPackageSettlementNoIdentity {
		return fmt.Errorf(choreographyTaskPackageSettlementStateError)
	}
	lookup, ok := b.persist.(interface {
		LookupTaskPackageSettlement(context.Context, string, string) (ChoreographyTaskPackageSettlement, bool, error)
	})
	if !ok {
		return fmt.Errorf(choreographyTaskPackageSettlementPersistError)
	}
	settled, found, err := lookup.LookupTaskPackageSettlement(ctx, taskID, task.tip)
	if err != nil {
		return err
	}
	if found {
		if settled.PackageOutcome != packageOutcome ||
			settled.OutputAdmissionRejected != settlement.OutputAdmissionRejected {
			return fmt.Errorf(choreographyTaskPackageSettlementOutcomeMismatch)
		}
		if task.pendingPackageSettlement {
			if err := b.completeTaskPackageSettlement(task, settled); err != nil {
				return err
			}
		}
		entry := b.captureContinuationLocked(taskID)
		if b.settlementApplyFence.err != nil {
			if _, err := b.adoptSignedContinuationLocked(ctx, entry); err != nil {
				return err
			}
			b.finishSettlementRepair(ChoreographyTaskPackageSettled, taskID)
			return nil
		}
		b.answerFoundContinuationLocked(ctx, entry)
		return nil
	}
	if !task.pendingPackageSettlement {
		return fmt.Errorf(choreographyTaskPackageSettlementStateError)
	}
	if err := b.validatePackageOutcome(task.spec.Package, packageOutcome); err != nil {
		return err
	}
	if err := validateChoreographyTaskPackageSettlementOutcome(task.spec, task.succeeded, settlement); err != nil {
		return err
	}
	if err := validateTaskPackageSettlementOrder(choreographyTaskPackageSettlementCheck{
		Task: task.spec, Outcome: packageOutcome, Succeeded: task.succeeded,
		PriorOutcome: b.packageState[task.spec.Package]}); err != nil {
		return err
	}
	settlement.TerminalOID = task.tip
	requests := b.filterSettlementPreparationsLocked(preparations.requests)
	entry := b.captureContinuationLocked(taskID)
	var admitted *ChoreographyClaimProposal
	reason := ChoreographyRefusalNotReady
	if entry != nil && entry.admitted != nil {
		admitted = entry.admitted
	} else if capture := preparations.continuation; entry != nil && capture != nil && capture.entry == entry {
		admitted, reason = b.admitContinuationLocked(ctx, task, capture, requests)
		entry.admitted = admitted
	}
	receipt, err := b.persistTaskPackageSettlement(ctx, settlement, requests, admitted)
	if err != nil {
		// An unresolved transaction may still land with the claim: the
		// continuation stays undecided, and its hold answers it unsettled.
		return err
	}
	if err := b.completeTaskPackageSettlement(task, settlement); err != nil {
		return err
	}
	if admitted != nil && receipt.Accepted {
		b.noteMemberActivityLocked(admitted.Node)
	}
	b.settleContinuationLocked(ctx, entry, admitted, receipt, reason)
	return nil
}

// persistTaskPackageSettlement writes the settlement, in one transaction with
// the preparations when there are any.
func (b *FirstNodeBroker) persistTaskPackageSettlement(ctx context.Context,
	settlement ChoreographyTaskPackageSettlement, preparations []ChoreographyFrameReadyRequest,
	continuation *ChoreographyClaimProposal) (ChoreographyReceipt, error) {
	if transactional, ok := b.persist.(interface {
		PersistTaskPackageSettlementTransaction(context.Context, ChoreographySettlementTransaction) (ChoreographyReceipt, error)
	}); ok && (len(preparations) != choreographyBrokerNoQueueEntries || continuation != nil) {
		return transactional.PersistTaskPackageSettlementTransaction(ctx, ChoreographySettlementTransaction{
			Settlement: settlement, Preparations: preparations, Continuation: continuation})
	}
	persist, ok := b.persist.(interface {
		PersistTaskPackageSettlement(context.Context, ChoreographyTaskPackageSettlement) error
	})
	if !ok {
		return ChoreographyReceipt{}, fmt.Errorf(choreographyTaskPackageSettlementPersistError)
	}
	return ChoreographyReceipt{}, persist.PersistTaskPackageSettlement(ctx, settlement)
}

func (b *FirstNodeBroker) completeTaskPackageSettlement(task *indexedChoreographyTask,
	settlement ChoreographyTaskPackageSettlement) error {
	packageOutcome := settlement.PackageOutcome
	if err := b.applyLandedPackageOutcome(ChoreographyTaskPackageSettled, task, packageOutcome); err != nil {
		return err
	}
	if settlement.OutputAdmissionRejected && task.spec.Kind == string(KindPrepare) {
		task.preparedBlockedBy = task.spec.Package
	}
	task.pendingPackageSettlement = choreographyTaskPackageSettlementComplete
	if err := b.discharge(task); err != nil {
		return err
	}
	b.adoptSettlementPreparationsLocked(task)
	b.wakeBudgetWaiters()
	return nil
}

// LookupTaskPackageSettlement reads the exact durable settlement record. It is
// used after a lost CAS response as well as by a cold broker replay.
func (g *GitChoreographyPersist) LookupTaskPackageSettlement(ctx context.Context,
	taskID, terminalOID string) (ChoreographyTaskPackageSettlement, bool, error) {
	if _, err := g.LedgerHead(ctx); err != nil {
		return ChoreographyTaskPackageSettlement{}, choreographyTaskPackageSettlementMissing, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, position := range g.taskEventPositionsLocked(taskID) {
		event := g.events[position]
		if event.Kind == ChoreographyTaskPackageSettled &&
			event.Task == taskID && event.TaskOID == terminalOID {
			return ChoreographyTaskPackageSettlement{TaskID: taskID, TerminalOID: terminalOID,
				PackageOutcome:          event.PackageOutcome,
				OutputAdmissionRejected: event.OutputAdmissionRejected}, choreographyTaskPackageSettlementFound, nil
		}
	}
	return ChoreographyTaskPackageSettlement{}, choreographyTaskPackageSettlementMissing, nil
}

func (g *GitChoreographyPersist) PersistTaskPackageSettlement(ctx context.Context,
	settlement ChoreographyTaskPackageSettlement) error {
	if err := g.opts.VerifyFirst(ctx); err != nil {
		return err
	}
	mutation, isSettled, err := g.prepareTaskPackageSettlementMutation(ctx, settlement)
	if err != nil || isSettled {
		return err
	}
	return g.persistSingleTaskPackageSettlement(ctx, settlement, mutation)
}

// prepareTaskPackageSettlementMutation answers the settlement event of a
// task's exact pending terminal, or that the same settlement is already
// signed.
func (g *GitChoreographyPersist) prepareTaskPackageSettlementMutation(ctx context.Context,
	settlement ChoreographyTaskPackageSettlement) (choreographyLedgerMutation, bool, error) {
	taskID, terminalOID, packageOutcome := settlement.TaskID, settlement.TerminalOID, settlement.PackageOutcome
	spec := g.tasks[taskID]
	if spec.Task == choreographyTaskPackageSettlementNoIdentity ||
		spec.Package == choreographyTaskPackageSettlementNoIdentity ||
		terminalOID == choreographyTaskPackageSettlementNoIdentity {
		return choreographyLedgerMutation{}, false, fmt.Errorf(choreographyTaskPackageSettlementStateError)
	}
	head, err := g.LedgerHead(ctx)
	if err != nil {
		return choreographyLedgerMutation{}, false, err
	}
	g.mu.Lock()
	found, settled := choreographyTaskPackageSettlementMissing, choreographyTaskPackageSettlementMissing
	var attempt int
	var succeeded bool
	for _, position := range g.taskEventPositionsLocked(taskID) {
		event := g.events[position]
		if event.Kind == ChoreographyTerminal && event.TaskOID == terminalOID &&
			event.ResultReceiptOID != choreographyTaskPackageSettlementNoIdentity &&
			event.PackageOutcome == choreographyTaskPackageSettlementNoIdentity {
			found, attempt, succeeded = choreographyTaskPackageSettlementFound, event.Attempt, event.Succeeded
		}
		if event.Kind == ChoreographyTaskPackageSettled {
			settled = choreographyTaskPackageSettlementFound
		}
	}
	g.mu.Unlock()
	if settled {
		outcome, known, lookupErr := g.LookupTaskPackageSettlement(ctx, taskID, terminalOID)
		if lookupErr != nil {
			return choreographyLedgerMutation{}, false, lookupErr
		}
		if known && outcome.PackageOutcome == packageOutcome &&
			outcome.OutputAdmissionRejected == settlement.OutputAdmissionRejected {
			return choreographyLedgerMutation{}, choreographyTaskPackageSettlementFound, nil
		}
		return choreographyLedgerMutation{}, false, fmt.Errorf(choreographyTaskPackageSettlementOutcomeMismatch)
	}
	if !found {
		return choreographyLedgerMutation{}, false, fmt.Errorf(choreographyTaskPackageSettlementStateError)
	}
	if err := validateChoreographyTaskPackageSettlementOutcome(spec, succeeded, settlement); err != nil {
		return choreographyLedgerMutation{}, false, err
	}
	g.mu.Lock()
	priorOutcome := g.packageState[spec.Package]
	g.mu.Unlock()
	if err := validateTaskPackageSettlementOrder(choreographyTaskPackageSettlementCheck{
		Task: spec, Outcome: packageOutcome, Succeeded: succeeded,
		PriorOutcome: priorOutcome}); err != nil {
		return choreographyLedgerMutation{}, false, err
	}
	return choreographyLedgerMutation{
		Identity:          formatTaskPackageSettlementIdentity(settlement),
		ExpectedLedgerOID: head.OID, NewTaskOID: terminalOID,
		Event: ChoreographyEvent{Kind: ChoreographyTaskPackageSettled, Task: taskID,
			Attempt: attempt, TaskOID: terminalOID, PriorTaskOID: terminalOID,
			GraphRootOID: g.opts.GraphRootOID, Package: spec.Package,
			PackageOutcome:          packageOutcome,
			OutputAdmissionRejected: settlement.OutputAdmissionRejected},
	}, false, nil
}

func formatTaskPackageSettlementIdentity(settlement ChoreographyTaskPackageSettlement) string {
	return choreographyTaskPackageSettlementIdentityPrefix + settlement.TerminalOID +
		choreographyTaskPackageSettlementIdentitySeparator + settlement.PackageOutcome +
		choreographyTaskPackageSettlementIdentitySeparator + fmt.Sprint(settlement.OutputAdmissionRejected)
}

// persistSingleTaskPackageSettlement writes the settlement alone. A failed
// write whose settlement is nevertheless signed, as after a lost reply that
// a later read resolved, is a success.
func (g *GitChoreographyPersist) persistSingleTaskPackageSettlement(ctx context.Context,
	settlement ChoreographyTaskPackageSettlement, mutation choreographyLedgerMutation) error {
	err := g.persistAtomic(ctx, mutation)
	if err == nil {
		return nil
	}
	outcome, known, lookupErr := g.LookupTaskPackageSettlement(ctx, settlement.TaskID, settlement.TerminalOID)
	if lookupErr == nil && known && outcome.PackageOutcome == settlement.PackageOutcome &&
		outcome.OutputAdmissionRejected == settlement.OutputAdmissionRejected {
		return nil
	}
	return err
}

func (g *GitChoreographyPersist) verifyTaskPackageSettlementEvent(ctx context.Context,
	event ChoreographyEvent) error {
	spec := g.tasks[event.Task]
	if spec.Task == choreographyTaskPackageSettlementNoIdentity ||
		spec.Package == choreographyTaskPackageSettlementNoIdentity ||
		event.Package != spec.Package || event.GraphRootOID != g.opts.GraphRootOID ||
		event.TaskOID == choreographyTaskPackageSettlementNoIdentity ||
		event.PriorTaskOID != event.TaskOID ||
		event.Node != choreographyTaskPackageSettlementNoIdentity ||
		event.Budget != choreographyTaskPackageSettlementNoIdentity ||
		event.Weight != choreographyTaskPackageSettlementNoWeight ||
		event.ResultReceiptOID != choreographyTaskPackageSettlementNoIdentity ||
		event.OutputOID != choreographyTaskPackageSettlementNoIdentity {
		return fmt.Errorf(choreographyTaskPackageSettlementStateError)
	}
	found, settled := choreographyTaskPackageSettlementMissing, choreographyTaskPackageSettlementMissing
	var succeeded bool
	for _, position := range g.taskEventPositionsLocked(event.Task) {
		prior := g.events[position]
		if prior.Kind == ChoreographyTerminal && prior.TaskOID == event.TaskOID &&
			prior.Attempt == event.Attempt && prior.ResultReceiptOID != choreographyTaskPackageSettlementNoIdentity &&
			prior.PackageOutcome == choreographyTaskPackageSettlementNoIdentity {
			found, succeeded = choreographyTaskPackageSettlementFound, prior.Succeeded
		}
		if prior.Kind == ChoreographyTaskPackageSettled {
			settled = choreographyTaskPackageSettlementFound
		}
	}
	if !found || settled {
		return fmt.Errorf(choreographyTaskPackageSettlementStateError)
	}
	if err := validateChoreographyTaskPackageSettlementOutcome(spec, succeeded,
		ChoreographyTaskPackageSettlement{TaskID: event.Task, TerminalOID: event.TaskOID,
			PackageOutcome:          event.PackageOutcome,
			OutputAdmissionRejected: event.OutputAdmissionRejected}); err != nil {
		return err
	}
	if err := validateTaskPackageSettlementOrder(choreographyTaskPackageSettlementCheck{
		Task: spec, Outcome: event.PackageOutcome, Succeeded: succeeded,
		PriorOutcome: g.packageState[spec.Package]}); err != nil {
		return err
	}
	tip, err := g.opts.Mailbox.readRemoteTip(ctx, spec.Branch)
	if err != nil {
		return err
	}
	if tip != event.TaskOID {
		return fmt.Errorf(choreographyTaskPackageSettlementStateError)
	}
	return nil
}
