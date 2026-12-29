// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import "github.com/yohimik/kit/pkg/logger"

import "errors"

const (
	choreographySettlementKindLogField       = "settlementKind"
	choreographySettlementStateRepairMessage = "repaired broker state from the signed settlement"
)

// A durable outcome must be reflected in the broker before another write can
// depend on it. Package settlements can repair by exact signed lookup. A
// fault after other state changes requires a fresh replay from the ledger.
type choreographySettlementApplyFence struct {
	kind ChoreographyEventKind
	task string
	err  error
}

func (b *FirstNodeBroker) latchSettlementApplyFailure(kind ChoreographyEventKind, task string, err error) error {
	fault := errors.Join(errChoreographyAtomicUnresolved, err)
	if b.fault == nil || b.fault == b.settlementApplyFence.err {
		b.fault = fault
	}
	b.settlementApplyFence = choreographySettlementApplyFence{kind: kind, task: task, err: fault}
	b.fenceSettlementStore(fault)
	b.wakeBudgetWaiters()
	return err
}

func (b *FirstNodeBroker) packageSettlementWriteError(kind ChoreographyEventKind, task string) error {
	if b.settlementApplyFence.kind == kind && b.settlementApplyFence.task == task {
		return nil
	}
	return b.settlementApplyFence.err
}

func (b *FirstNodeBroker) applyLandedPackageOutcome(kind ChoreographyEventKind,
	task *indexedChoreographyTask, outcome string) error {
	if err := b.applyPackageOutcome(task.spec.Package, outcome); err != nil {
		return b.latchSettlementApplyFailure(kind, task.spec.Task, err)
	}
	return nil
}

func (b *FirstNodeBroker) finishSettlementRepair(kind ChoreographyEventKind, task string) {
	fence := b.settlementApplyFence
	if fence.err == nil || fence.kind != kind || fence.task != task {
		return
	}
	if b.fault == fence.err {
		b.fault = nil
	}
	b.settlementApplyFence = choreographySettlementApplyFence{}
	b.fenceSettlementStore(nil)
	b.wakeBudgetWaiters()
	if outputLog := executionLogger(b.log, logger.LevelInfo); outputLog.IsEnabled(logger.LevelInfo) {
		outputLog.Info(choreographySettlementStateRepairMessage,
			logger.Str(ChoreographyRunLogField, b.binding.Run),
			logger.Str(ChoreographyTaskLogField, task),
			logger.Str(choreographySettlementKindLogField, string(kind)))
	}
}

// The close path can write directly through persistence. It must observe
// the same fence as the broker while a durable settlement is unapplied.
func (b *FirstNodeBroker) fenceSettlementStore(err error) {
	if store, ok := b.persist.(interface{ setSettlementApplyFence(error) }); ok {
		store.setSettlementApplyFence(err)
	}
}

func (g *GitChoreographyPersist) setSettlementApplyFence(err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.settlementApplyFault = err
}
