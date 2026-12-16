// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

const (
	compiledClaimLogRunField         = "run"
	compiledClaimLogTaskField        = "task"
	compiledClaimLogReasonField      = "reason"
	compiledClaimLogScopeField       = "scope"
	compiledClaimLogResourceField    = "resource"
	compiledClaimRefusedMessage      = "claim refused"
	compiledClaimCapacityWaitMessage = "claim waits for capacity: the task is parked until a signed release frees it"
)

// logCompiledClaimRefusal says why this node did not take a task it
// proposed, so a run whose peers sit idle beside ready work can be read from
// the node's own log. A capacity refusal names the budget or node whose
// signed release will requeue the task.
func (w *Worker) logCompiledClaimRefusal(run *workerCompiledRun, receipt ChoreographyReceipt) {
	if receipt.RefusalReason != ChoreographyRefusalCapacity {
		w.Log.Debug().Str(compiledClaimLogRunField, run.binding.Run).
			Str(compiledClaimLogTaskField, receipt.Task).
			Str(compiledClaimLogReasonField, receipt.RefusalReason).Msg(compiledClaimRefusedMessage)
		return
	}
	resource := receipt.Budget
	if receipt.CapacityScope == compiledCapacityScopeNode {
		resource = w.Node
	}
	w.Log.Debug().Str(compiledClaimLogRunField, run.binding.Run).
		Str(compiledClaimLogTaskField, receipt.Task).
		Str(compiledClaimLogScopeField, receipt.CapacityScope).
		Str(compiledClaimLogResourceField, resource).Msg(compiledClaimCapacityWaitMessage)
}
