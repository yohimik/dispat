// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import "github.com/yohimik/kit/pkg/logger"

const (
	claimWaitLogRunField            = "run"
	claimWaitLogTaskField           = "task"
	claimWaitLogWaitsForField       = "waitsFor"
	claimWaitLogBudgetField         = "budget"
	claimWaitLogBudgetUsedField     = "budgetUsed"
	claimWaitLogBudgetCapacityField = "budgetCapacity"
	claimWaitLogWeightField         = "weight"
	claimWaitLogFreeNodeSlotsField  = "freeNodeSlots"
	claimWaitLogMessage             = "task waits for a claim"
	claimWaitForRunBudget           = "run-budget"
	claimWaitForNodeCapacity        = "node-capacity"
	claimWaitForPeerClaim           = "peer-claim"
	claimWaitLogged                 = true
)

// ChoreographyClaimCapacity is what an unclaimed ready task waits for: the
// run budget it is charged to and the free slots of the admitted nodes that
// may claim it, as the broker accounts them at one instant.
type ChoreographyClaimCapacity struct {
	Budget         string
	BudgetUsed     int
	BudgetCapacity int
	Weight         int
	FreeNodeSlots  int
}

// WaitsFor names the first capacity that keeps the task unclaimed. When
// both have room, the task waits only for a peer to propose it.
func (c ChoreographyClaimCapacity) WaitsFor() string {
	if c.BudgetUsed+c.Weight > c.BudgetCapacity {
		return claimWaitForRunBudget
	}
	if c.FreeNodeSlots < c.Weight {
		return claimWaitForNodeCapacity
	}
	return claimWaitForPeerClaim
}

// ClaimCapacity reports the capacity an unclaimed task's claim would be
// charged against. It reserves nothing.
func (b *FirstNodeBroker) ClaimCapacity(taskID string) (ChoreographyClaimCapacity, bool) {
	if b == nil {
		return ChoreographyClaimCapacity{}, false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	task := b.tasks[taskID]
	if task == nil || task.spec.Virtual || task.terminal || task.claim != choreographyBrokerAbsentState {
		return ChoreographyClaimCapacity{}, false
	}
	capacity := ChoreographyClaimCapacity{Budget: task.spec.Budget, BudgetUsed: b.used[task.spec.Budget],
		BudgetCapacity: b.budgets[task.spec.Budget], Weight: task.spec.Weight}
	for node := range b.members {
		if b.nodeEligible(task.spec, node) {
			capacity.FreeNodeSlots = max(capacity.FreeNodeSlots, b.nodeCaps[node]-b.nodeUsed[node])
		}
	}
	return capacity, true
}

// compiledClaimWaitLog says once, at debug level, which capacity keeps an
// observed ready task unclaimed, so a slow or stuck run reads as a capacity
// question rather than as silence. A task that only waits for a peer to
// propose it says nothing: that is the ordinary moment before a claim.
type compiledClaimWaitLog struct {
	coordinator *Coordinator
	logged      bool
}

func (c *Coordinator) newCompiledClaimWaitLog() *compiledClaimWaitLog {
	return &compiledClaimWaitLog{coordinator: c}
}

func (l *compiledClaimWaitLog) observe(taskID string, waitingForPredecessor bool) {
	if l.logged || waitingForPredecessor {
		return
	}
	capacity, ok := l.coordinator.choreographyBroker.ClaimCapacity(taskID)
	if !ok || capacity.WaitsFor() == claimWaitForPeerClaim {
		return
	}
	l.logged = claimWaitLogged
	if outputLog := executionLogger(l.coordinator.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(claimWaitLogMessage,
			logger.Str(claimWaitLogRunField, l.coordinator.Run),
			logger.Str(claimWaitLogTaskField, taskID),
			logger.Str(claimWaitLogWaitsForField, capacity.WaitsFor()),
			logger.Str(claimWaitLogBudgetField, capacity.Budget),
			logger.Int(claimWaitLogBudgetUsedField, capacity.BudgetUsed),
			logger.Int(claimWaitLogBudgetCapacityField, capacity.BudgetCapacity),
			logger.Int(claimWaitLogWeightField, capacity.Weight),
			logger.Int(claimWaitLogFreeNodeSlotsField, capacity.FreeNodeSlots))
	}
}
