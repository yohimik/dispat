// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"fmt"
	"sync"

	"github.com/yohimik/dispat/services/dispat/internal/release"
)

type choreographyTaskSummary struct{ Package, Stage string }

type choreographyPendingDecision struct {
	mu                       sync.Mutex
	decision                 ChoreographyDecision
	packageName              string
	resultAccepted           bool
	ackAccepted              bool
	decided                  bool
	packageSettlementPending bool
	outputAdmissionRejected  bool
	watchSettled             func()
}

// SettleChoreographyTask signs package finality after the release executor
// completes sibling and hook settlement. A compiled task's earlier signed
// terminal released capacity; this callback now discharges its held edges.
func (c *Coordinator) SettleChoreographyTask(ctx context.Context, taskID string,
	status release.PackageOutcome) error {
	if c != nil && c.choreographyBroker != nil && c.choreographyBroker.IsInertCancelled(taskID) {
		return c.choreographyBroker.SettleInertCancellation(ctx, taskID, string(status))
	}
	if c != nil && c.choreographyBroker != nil && c.choreographyBroker.IsNoClaimExpired(taskID) {
		return c.choreographyBroker.SettleNoClaimFailure(ctx, taskID, string(status))
	}
	value, ok := c.choreographyPending.Load(taskID)
	if !ok {
		return fmt.Errorf(choreographyStageMissingSettlementErrorFormat, taskID)
	}
	pending := value.(*choreographyPendingDecision)
	pending.mu.Lock()
	defer pending.mu.Unlock()
	decision := pending.decision
	decision.PackageOutcome = string(status)
	if pending.packageSettlementPending {
		if err := c.choreographyBroker.SettleTaskPackage(ctx, ChoreographyTaskPackageSettlement{
			TaskID: taskID, PackageOutcome: string(status),
			OutputAdmissionRejected: pending.outputAdmissionRejected}); err != nil {
			return err
		}
		pending.packageSettlementPending = choreographyStagePackageSettlementComplete
	} else if !pending.decided {
		if err := c.choreographyBroker.DecideAttempt(ctx, decision); err != nil {
			return err
		}
		pending.decided = choreographyStageDecisionSigned
	}
	c.choreographyPending.CompareAndDelete(taskID, pending)
	if pending.watchSettled != nil {
		pending.watchSettled()
		pending.watchSettled = nil
	}
	return nil
}
