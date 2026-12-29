// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"fmt"
	"github.com/yohimik/kit/pkg/logger"
)

// A node whose slots are all busy can still send a continuation: its intent
// takes over the weight of the finished task's lease, which stays held until
// that task's finality (SPEC §28, lease hand-over). The finished task's
// command has ended with no process left and its Result is prepared before
// anything is handed over, and its in-process slot passes to the
// continuation, so no two commands ever run on the same weight.
const (
	handoverTakenMessage     = "continuation takes over the finished task's slot"
	handoverNotTakenMessage  = "the finished task's slot was not handed over"
	handoverReleasedMessage  = "handed-over continuation was not admitted; the finished task keeps its slot until its finality"
	handoverRecoveredMessage = "the node slot journal holds a lease hand-over left by an earlier process; its shared weight is counted once until both leases settle"
	// taskSlotReleasedMessage is a finished task giving its slot back, before
	// its checkout is removed.
	taskSlotReleasedMessage  = "task slot given back before its checkout is removed"
	handoverFinishedLogField = "finished"
	handoverCountLogField    = "handovers"

	handoverLeaseMismatchErrorFormat = "execution: handed-over lease %s is not the continuation's intent %s"
)

// markProcessGroupEnded records that the task's command returned and its
// process group is known stopped.
func (t *claimedTask) markProcessGroupEnded() {
	t.slotMu.Lock()
	defer t.slotMu.Unlock()
	t.isProcessGroupEnded = true
}

// hasEndedProcessGroup says whether markProcessGroupEnded was called.
func (t *claimedTask) hasEndedProcessGroup() bool {
	t.slotMu.Lock()
	defer t.slotMu.Unlock()
	return t.isProcessGroupEnded
}

// markResultPrepared records that the task's Result commit is built and
// signed; its pack may still be being written and published.
func (t *claimedTask) markResultPrepared() {
	t.slotMu.Lock()
	defer t.slotMu.Unlock()
	t.isResultPrepared = true
}

// handOverSlot gives the task's lease weight and in-process slot to its
// continuation where the task may give them: its lease is held and not
// already given, its command has ended and its Result is prepared.
func (t *claimedTask) handOverSlot() bool {
	t.slotMu.Lock()
	defer t.slotMu.Unlock()
	if t.slotLease.ID == workerReturnNoIdentity || t.slotSettled || t.isSlotHandedOver ||
		!t.isProcessGroupEnded || !t.isResultPrepared {
		return false
	}
	t.isSlotHandedOver = true
	return true
}

// takeBackSlot undoes handOverSlot when the journal reserved nothing.
func (t *claimedTask) takeBackSlot() {
	t.slotMu.Lock()
	defer t.slotMu.Unlock()
	t.isSlotHandedOver = false
}

// hasHandedOverSlot reports whether the continuation, or a claim held ahead
// (worker_claim_ahead.go), owns the task's in-process slot.
func (t *claimedTask) hasHandedOverSlot() bool {
	t.slotMu.Lock()
	defer t.slotMu.Unlock()
	return t.isSlotHandedOver
}

// releaseTaskSlot gives back the in-process slot before checkout removal,
// unless a continuation or a claim held ahead owns it. Record that release
// passed under slotMu so a refused claim held ahead knows who returns the
// slot. Wake the poll in either case so cleanup never delays the next claim.
func (w *Worker) releaseTaskSlot(task *claimedTask) {
	task.slotMu.Lock()
	task.isSlotReleasePassed = true
	isHandedOver := task.isSlotHandedOver
	task.slotMu.Unlock()
	if !isHandedOver {
		<-w.slots
		if outputLog := executionLogger(w.Log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
			outputLog.Trace(taskSlotReleasedMessage,
				logger.Str(ChoreographyRunLogField, task.assignment.Run),
				logger.Str(ChoreographyTaskLogField, task.assignment.Task),
				logger.Int(ChoreographyAttemptLogField, task.assignment.Attempt))
		}
	}
	w.notifyPoll()
}

// reserveHandedOverProposal reserves a continuation's lease intent on the
// finished task's lease weight. It runs on the poll goroutine before the
// finished task's goroutine sends the Result, which it does only once it has
// the answer, so nothing else settles or hands over the finished task's slot
// meanwhile.
func (w *Worker) reserveHandedOverProposal(ctx context.Context, run *workerCompiledRun,
	selected ChoreographyReadyTask, claim *workerCompiledClaim, finished *claimedTask) (compiledReservation, error) {
	logNotTaken := func() {
		if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(handoverNotTakenMessage, logger.Str(ChoreographyRunLogField, run.binding.Run),
				logger.Str(handoverFinishedLogField, finished.assignment.Task), logger.Str(continuationTargetLogField, selected.Spec.Task))
		}
	}
	if !finished.handOverSlot() {
		logNotTaken()
		return compiledReservationSlotsFull, nil
	}
	intent, err := w.formatNodeSlotIntent(compiledPlaceholderAssignment(w.Node, run, selected), run.channel, claim.proposal)
	if err != nil {
		finished.takeBackSlot()
		return compiledReservationUnavailable, compiledSelectionRetry{err: err}
	}
	lease, available, err := w.NodeSlots.TryReserveHandover(ctx, finished.slotLease, intent)
	if err != nil {
		finished.takeBackSlot()
		return compiledReservationUnavailable, compiledSelectionRetry{err: err}
	}
	if !available {
		finished.takeBackSlot()
		logNotTaken()
		return compiledReservationUnavailable, nil
	}
	if lease.ID != claim.proposal.LeaseIntentID {
		// As for any reservation: the lease stays charged for recovery at the
		// next start; no proposal was sent.
		finished.takeBackSlot()
		return compiledReservationUnavailable, fmt.Errorf(handoverLeaseMismatchErrorFormat, lease.ID, claim.proposal.LeaseIntentID)
	}
	claim.lease = lease
	claim.isHandedOver = true
	if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(handoverTakenMessage,
			logger.Str(ChoreographyRunLogField, run.binding.Run),
			logger.Str(handoverFinishedLogField, finished.assignment.Task),
			logger.Str(continuationTargetLogField, selected.Spec.Task),
			logger.Str(ChoreographyPickupLogField, claim.proposal.PickupID),
			logger.Int(compiledClaimLogHeldWeightField, lease.Intent.Weight))
	}
	return compiledReservationHeld, nil
}

// warnRecoveredHandovers names a hand-over an earlier process left in the
// journal: its leases settle by the ordinary recovery, one at a time.
func (w *Worker) warnRecoveredHandovers(ctx context.Context) {
	count, err := w.NodeSlots.CountHandovers(ctx)
	if err != nil || count == workerRuntimeNoActiveWork {
		return
	}
	if outputLog := executionLogger(w.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
		outputLog.Warn(handoverRecoveredMessage,
			logger.Int(handoverCountLogField, count))
	}
}
