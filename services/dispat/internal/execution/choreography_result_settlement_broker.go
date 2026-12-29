// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"github.com/yohimik/kit/pkg/logger"
	"os"
)

const choreographyResultSettledMessage = "result accepted and decided in one transaction"
const choreographyResultDecisionLogField = "decision"

// choreographyResultSettlingPersistable writes a Result's acceptance and its
// attempt's decision in one ledger transaction.
type choreographyResultSettlingPersistable interface {
	PersistSettledResult(context.Context, ChoreographySettledResultRequest) (ChoreographyReceipt, string, error)
}

type choreographyResultSettlement struct {
	decision    ChoreographyDecision
	decisionOID string
}

// RegisterResultValidator makes a task's successful Result decidable with
// its acceptance: the coordinator's output check of the task is the one
// part of the decision the broker cannot make alone. The returned function
// removes it again.
func (b *FirstNodeBroker) RegisterResultValidator(taskID string, validate func(Result) error) func() {
	if b == nil || validate == nil {
		return func() {}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.resultValidators == nil {
		b.resultValidators = make(map[string]func(Result) error)
	}
	b.resultValidators[taskID] = validate
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		delete(b.resultValidators, taskID)
	}
}

// persistPickupResult runs under the broker mutex. A Result of the task's
// active claim that succeeded and passes the coordinator's output check is
// final for its attempt: no retry can follow a success. Its terminal is then
// written with its acceptance, so the coordinator's wait finds the attempt
// decided (pickup.settled) and admits the outputs exactly as after its own
// decision. Every other Result is accepted alone and decided later.
func (b *FirstNodeBroker) persistPickupResult(ctx context.Context, task *indexedChoreographyTask,
	pickup *indexedChoreographyPickup, p ChoreographyResultProposal,
	payload *os.File) (ChoreographyReceipt, choreographyResultSettlement, error) {
	settler, canSettle := b.persist.(choreographyResultSettlingPersistable)
	validate := b.resultValidators[p.Task]
	if !canSettle || validate == nil || b.stopping || task.terminal || pickup.settled ||
		task.claim != pickup.claimOID {
		receipt, err := b.persist.PersistResult(ctx, p, payload)
		return receipt, choreographyResultSettlement{}, err
	}
	var settlement choreographyResultSettlement
	decide := func(result Result) (ChoreographyDecision, bool) {
		if result.Status != StatusSucceeded || validate(result) != nil {
			return ChoreographyDecision{}, false
		}
		settlement.decision = ChoreographyDecision{ChoreographyRunBinding: b.binding,
			Task: p.Task, Branch: task.spec.Branch, Attempt: p.Attempt, Node: p.Node,
			Succeeded: choreographyBrokerTaskSucceeded}
		return settlement.decision, true
	}
	receipt, decisionOID, err := settler.PersistSettledResult(ctx, ChoreographySettledResultRequest{
		Proposal: p, Payload: payload, Decide: decide})
	if err != nil {
		return ChoreographyReceipt{}, choreographyResultSettlement{}, err
	}
	settlement.decisionOID = decisionOID
	if decisionOID != choreographyBrokerAbsentState {
		if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(choreographyResultSettledMessage,
				logger.Str(ChoreographyRunLogField, p.Run),
				logger.Str(ChoreographyTaskLogField, p.Task),
				logger.Int(ChoreographyAttemptLogField, p.Attempt),
				logger.Str(ChoreographyWorkerLogField, p.Node),
				logger.Str(choreographyResultDecisionLogField, decisionOID))
		}
	}
	return receipt, settlement, nil
}
