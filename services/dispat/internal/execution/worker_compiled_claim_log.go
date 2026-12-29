// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	compiledClaimLogRunField         = "run"
	compiledClaimLogTaskField        = "task"
	compiledClaimLogReasonField      = "reason"
	compiledClaimLogScopeField       = "scope"
	compiledClaimLogResourceField    = "resource"
	compiledClaimRefusedMessage      = "claim refused"
	compiledClaimCapacityWaitMessage = "claim waits for capacity: the task is parked until a signed release frees it"
	compiledClaimLogHeldRunField     = "heldRun"
	compiledClaimLogHeldTaskField    = "heldTask"
	compiledClaimLogHeldWeightField  = "heldWeight"
	compiledClaimLogHeldLedgerField  = "heldRunMailbox"
	compiledClaimLogVerifyField      = "verify"
	compiledClaimHeldCapacityMessage = "claim not proposed: recovered node capacity is still held by an unsettled task of an earlier run"
	compiledClaimHeldCapacityVerify  = "the held run's signed finality is unreadable from its mailbox; " +
		"confirm no process or script of that task is still running on this host, then follow the stale node-slot recovery in the distributed execution guide"
	compiledClaimHeldUnreadableMessage = "the node-slot journal could not be read to name the leases holding this node's capacity"
	compiledClaimHeldCapacityWarned    = true
	compiledClaimHeldCapacityNotWarned = false
)

// logCompiledClaimRefusal says why this node did not take a task it
// proposed, so a run whose peers sit idle beside ready work can be read from
// the node's own log. A capacity refusal names the budget or node whose
// signed release will requeue the task.
func (w *Worker) logCompiledClaimRefusal(run *workerCompiledRun, receipt ChoreographyReceipt) {
	if receipt.RefusalReason != ChoreographyRefusalCapacity {
		if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(compiledClaimRefusedMessage,
				logger.Str(compiledClaimLogRunField, run.binding.Run),
				logger.Str(compiledClaimLogTaskField, receipt.Task),
				logger.Str(compiledClaimLogReasonField, receipt.RefusalReason))
		}
		return
	}
	resource := receipt.Budget
	if receipt.CapacityScope == compiledCapacityScopeNode {
		resource = w.Node
	}
	if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(compiledClaimCapacityWaitMessage,
			logger.Str(compiledClaimLogRunField, run.binding.Run),
			logger.Str(compiledClaimLogTaskField, receipt.Task),
			logger.Str(compiledClaimLogScopeField, receipt.CapacityScope),
			logger.Str(compiledClaimLogResourceField, resource))
	}
}

// warnHeldNodeCapacity explains a claim this node could not even propose
// because the durable node-slot authority has no free slot, when the slots
// are held by leases of runs this process does not serve. Those are leases
// recovered at start whose settlement could not be read: they stay charged
// on purpose (an uncertain pickup keeps its charge), so the operator is the
// one who can resolve them. It looks once per selection pass and answers
// whether it did; a lease that stays held is warned about again only after
// workerRepeatedWarningInterval, with the count of the passes left out.
func (w *Worker) warnHeldNodeCapacity(ctx context.Context, warned bool) bool {
	if warned || w.NodeSlots == nil {
		return warned
	}
	held, err := w.NodeSlots.Held(ctx)
	if err != nil {
		if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(compiledClaimHeldUnreadableMessage,
				logger.Err(err))
		}
		return warned
	}
	now := time.Now()
	foreign := make(map[string]bool, len(held))
	defer w.heldCapacityWarnings.retain(func(lease string) bool { return foreign[lease] })
	for _, lease := range held {
		if w.compiledRuns[lease.Intent.Run] != nil {
			continue
		}
		foreign[lease.ID] = true
		warned = compiledClaimHeldCapacityWarned
		isLogged, suppressed := w.heldCapacityWarnings.admit(lease.ID, compiledClaimHeldCapacityMessage, now)
		if !isLogged {
			continue
		}
		if outputLog := executionLogger(w.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
			fields := []logger.Field{logger.Str(compiledClaimLogHeldRunField, lease.Intent.Run),
				logger.Str(compiledClaimLogHeldTaskField, lease.Intent.Task),
				logger.Int(compiledClaimLogHeldWeightField, lease.Intent.Weight)}
			if lease.Intent.Recovery != nil {
				fields = append(fields, logger.Str(compiledClaimLogHeldLedgerField, gitx.RedactURL(lease.Intent.Recovery.CanonicalEndpoint)))
			} else if lease.Intent.NativeRecovery != nil {
				fields = append(fields, logger.Str(compiledClaimLogHeldLedgerField, gitx.RedactURL(lease.Intent.NativeRecovery.CanonicalEndpoint)))
			}
			outputLog.Warn(compiledClaimHeldCapacityMessage, append(fields,
				logger.Str(compiledClaimLogVerifyField, compiledClaimHeldCapacityVerify),
				logger.Int(workerSuppressedRepeatsLogField, suppressed))...)
		}
	}
	return warned
}
