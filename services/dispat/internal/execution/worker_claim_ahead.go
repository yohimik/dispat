// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"fmt"
	"github.com/yohimik/kit/pkg/logger"
	"time"
)

// A claim held ahead (SPEC §28.3). In a compilation run whose bootstrap
// signs it, a node whose slots are all held by running commands proposes one
// claim more, so that the next task starts as soon as one of those commands
// ends, instead of after that command's Result is packed, sent, accepted and
// settled and the continuation is answered. The proposal is an ordinary one.
// Its lease intent takes over the weight of the lease of one running task of
// the run, its predecessor, as a continuation's does (worker_handover.go),
// but while the predecessor's command still runs; the in-process slot passes
// with it. The node verifies the grant and materializes the checkout at
// once, and creates the pending ref and starts the command only once the
// predecessor's command has ended with no process left. A node holds at most
// one claim ahead, proposes at most one ahead of each running task, and
// sends no continuation with that task's Result, whose lease is already in a
// hand-over.
const (
	claimAheadProposedMessage     = "claim proposed ahead of the node's running task"
	claimAheadGrantedMessage      = "claim held ahead granted; its command starts when the running task's command ends"
	claimAheadStartedMessage      = "the running task's command ended; the claim held ahead starts"
	claimAheadReleasedMessage     = "claim held ahead was not admitted; the running task keeps its slot"
	claimAheadPredecessorLog      = "aheadOf"
	claimAheadUnsettledLogField   = "predecessorUnsettled"
	claimAheadMismatchErrorFormat = "execution: claim held ahead names lease %s, not its intent %s"
)

// workerClaimAhead is a pending claim's state as a claim held ahead: the
// running task whose lease weight and slot it took over, and, once granted,
// the verified assignment, the receipt and when the grant was read.
type workerClaimAhead struct {
	predecessor *claimedTask
	assignment  *Assignment
	receipt     ChoreographyReceipt
	grantedAt   time.Time
}

// signalCommandEnd records that the task's command ended with no process
// of it left running, and wakes the poll loop, which starts a claim held
// ahead of the task.
func (w *Worker) signalCommandEnd(task *claimedTask) {
	w.closeCommandEnd(task, false)
}

// settleCommandEnd closes the task's command end as its goroutine returns,
// where runTask did not: the command never started, or it started and its
// process group is not known stopped.
func (w *Worker) settleCommandEnd(task *claimedTask) {
	_, _, isCommandStarted := task.readProgress()
	w.closeCommandEnd(task, isCommandStarted && !task.hasEndedProcessGroup())
}

func (w *Worker) closeCommandEnd(task *claimedTask, isUnsettled bool) {
	if task.commandEnd == nil {
		return
	}
	task.commandEndOnce.Do(func() {
		task.slotMu.Lock()
		task.isCommandEndUnsettled = isUnsettled
		isAwaited := task.isAheadTried && task.isSlotHandedOver
		close(task.commandEnd)
		task.slotMu.Unlock()
		if isAwaited {
			// Only a claim held ahead of the task waits for its end.
			w.notifyFeed()
		}
	})
}

// commandEndState answers whether the task's command has ended, and if so
// whether it left a process group not known stopped.
func (t *claimedTask) commandEndState() (bool, bool) {
	select {
	case <-t.commandEnd:
	default:
		return false, false
	}
	t.slotMu.Lock()
	defer t.slotMu.Unlock()
	return true, t.isCommandEndUnsettled
}

// handOverAheadSlot gives the task's in-process slot to a claim held ahead
// of it, whose reservation then takes the lease weight over: its lease is
// held, no claim was proposed ahead of it yet, and its command still runs.
func (t *claimedTask) handOverAheadSlot() bool {
	t.slotMu.Lock()
	defer t.slotMu.Unlock()
	return t.handOverAheadSlotLocked()
}

func (t *claimedTask) handOverAheadSlotLocked() bool {
	if t.commandEnd == nil || t.slotLease.ID == workerReturnNoIdentity || t.slotSettled ||
		t.isSlotHandedOver || t.isSlotReleasePassed || t.isProcessGroupEnded || t.isAheadTried {
		return false
	}
	select {
	case <-t.commandEnd:
		return false
	default:
	}
	t.isSlotHandedOver = true
	return true
}

// markAheadTried records that a claim was proposed ahead of the task: no
// other is proposed ahead of it.
func (t *claimedTask) markAheadTried() {
	t.slotMu.Lock()
	defer t.slotMu.Unlock()
	t.isAheadTried = true
}

// hasHandedOverAheadSlot reports whether a claim held ahead still owns this
// task's slot. A refusal clears the transfer while the task still runs.
func (t *claimedTask) hasHandedOverAheadSlot() bool {
	t.slotMu.Lock()
	defer t.slotMu.Unlock()
	return t.isAheadTried && t.isSlotHandedOver
}

// giveBackAheadSlot undoes handOverAheadSlot for a claim held ahead that
// will not run: the task keeps its slot, or, where its goroutine already
// passed its release, the slot it left is released here.
func (w *Worker) giveBackAheadSlot(task *claimedTask) {
	task.slotMu.Lock()
	if !task.isSlotReleasePassed {
		task.isSlotHandedOver = false
		task.slotMu.Unlock()
		return
	}
	task.slotMu.Unlock()
	<-w.slots
}

// releaseProposalSlot gives back the in-process slot of a proposal that
// will not run.
func (w *Worker) releaseProposalSlot(pending *workerCompiledClaim) {
	if pending.ahead == nil {
		<-w.slots
		return
	}
	w.discardAheadAside(context.Background(), pending.checkout)
	pending.checkout = nil
	w.giveBackAheadSlot(pending.ahead.predecessor)
	if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(claimAheadReleasedMessage,
			logger.Str(ChoreographyTaskLogField, pending.proposal.Task),
			logger.Str(claimAheadPredecessorLog, pending.ahead.predecessor.assignment.Task))
	}
}

// hasClaimAhead answers whether the node holds a claim ahead in any run.
func (w *Worker) hasClaimAhead() bool {
	for _, run := range w.compiledRuns {
		for _, pending := range run.pending {
			if pending.ahead != nil {
				return true
			}
		}
	}
	return false
}

// lockRunningClaimSlots proves that each charged local token belongs to a
// distinct live lease with a running command. Only the poll takes new tokens;
// task goroutines may end commands, unregister claims, or return tokens.
func (w *Worker) lockRunningClaimSlots() ([]*claimedTask, func()) {
	w.claims.Lock()
	capacity := cap(w.slots)
	var running []*claimedTask
	unlock := func() {
		for _, task := range running {
			task.slotMu.Unlock()
		}
		w.claims.Unlock()
	}
	if capacity == workerRuntimeNoActiveWork || len(w.slots) != capacity {
		unlock()
		return nil, nil
	}
	leases := make(map[string]struct{}, capacity)
	for _, task := range w.claimed {
		_, _, isStarted := task.readProgress()
		if !isStarted || task.commandEnd == nil {
			continue
		}
		select {
		case <-task.commandEnd:
			continue
		default:
		}
		// Slot settlement can hold this mutex while writing the journal.
		// A busy owner cannot certify this snapshot; never wait on it.
		if !task.slotMu.TryLock() {
			unlock()
			return nil, nil
		}
		if !task.ownsRunningClaimSlotLocked() {
			task.slotMu.Unlock()
			continue
		}
		running = append(running, task)
		if _, exists := leases[task.slotLease.ID]; exists {
			unlock()
			return nil, nil
		}
		leases[task.slotLease.ID] = struct{}{}
	}
	if len(running) != capacity || len(w.slots) != capacity {
		unlock()
		return nil, nil
	}
	return running, unlock
}

// ownsRunningClaimSlotLocked checks the ownership and end of a started
// command while its slot mutex is held.
func (t *claimedTask) ownsRunningClaimSlotLocked() bool {
	if t.slotLease.ID == workerReturnNoIdentity || t.slotLease.Intent.Weight <= workerRuntimeNoActiveWork ||
		t.slotSettled || t.isSlotHandedOver || t.isSlotReleasePassed || t.isProcessGroupEnded ||
		t.isBetweenCommandSequences {
		return false
	}
	select {
	case <-t.commandEnd:
		return false
	default:
		return true
	}
}

// aheadPredecessor returns the first eligible running task by name in this
// run, where running commands hold every local slot.
func (w *Worker) aheadPredecessor(run *workerCompiledRun) *claimedTask {
	running, unlock := w.lockRunningClaimSlots()
	if unlock == nil {
		return nil
	}
	defer unlock()
	var predecessor *claimedTask
	for _, task := range running {
		if task.assignment.Run != run.binding.Run || task.assignment.Generation != run.binding.Generation ||
			task.isAheadTried {
			continue
		}
		if predecessor == nil || task.assignment.Task < predecessor.assignment.Task {
			predecessor = task
		}
	}
	return predecessor
}

// handOverRunningClaimSlot checks the whole node again after proposal
// preparation. No slot or claim lock crosses into the journal.
func (w *Worker) handOverRunningClaimSlot(predecessor *claimedTask) bool {
	running, unlock := w.lockRunningClaimSlots()
	if unlock == nil {
		return false
	}
	defer unlock()
	for _, task := range running {
		if task == predecessor {
			return task.handOverAheadSlotLocked()
		}
	}
	return false
}

// notifyClaimAheadOnCommandStart gives the poll a feed-only turn when the
// last reserved slot starts its command, without waiting for the mailbox timer.
func (w *Worker) notifyClaimAheadOnCommandStart() {
	if len(w.slots) != cap(w.slots) {
		return
	}
	w.claims.Lock()
	defer w.claims.Unlock()
	for _, task := range w.claimed {
		if task.claimsAhead {
			w.notifyFeed()
			return
		}
	}
}

// pickClaimAhead proposes a claim held ahead where the run admits one and the
// frontier's rule names a task (ChoreographyFrontier.SelectAhead).
func (w *Worker) pickClaimAhead(ctx context.Context, run *workerCompiledRun) (bool, error) {
	if !run.bootstrap.ClaimsAhead || run.interpreted != nil || w.hasClaimAhead() {
		return compiledNoSelectionProgress, nil
	}
	predecessor := w.aheadPredecessor(run)
	if predecessor == nil {
		return compiledNoSelectionProgress, nil
	}
	selected, found, err := run.frontier.SelectAhead(predecessor.assignment.Task, predecessor.slotLease.Intent.Weight)
	if err != nil || !found {
		return compiledNoSelectionProgress, err
	}
	if run.pending[selected.Spec.Task] != nil || run.parked[selected.Spec.Task].scope != compiledMissingIdentity {
		return compiledNoSelectionProgress, run.frontier.ReturnAhead(selected.Spec.Task)
	}
	pending, err := w.prepareCompiledProposal(ctx, run, selected)
	if err != nil {
		return compiledNoSelectionProgress, w.restoreUnproposedSelection(run, selected.Spec.Task, err)
	}
	reservation, err := w.reserveAheadProposal(ctx, run, selected, pending, predecessor)
	if err != nil {
		return compiledNoSelectionProgress, w.restoreUnproposedSelection(run, selected.Spec.Task, err)
	}
	if reservation != compiledReservationHeld {
		// The predecessor's lease still takes part in a hand-over, or the
		// journal holds no room: the settlement that ends it wakes the poll.
		return compiledNoSelectionProgress, run.frontier.ReturnAhead(selected.Spec.Task)
	}
	run.pending[selected.Spec.Task] = pending
	if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(claimAheadProposedMessage,
			logger.Str(ChoreographyRunLogField, run.binding.Run),
			logger.Str(ChoreographyTaskLogField, selected.Spec.Task),
			logger.Int(ChoreographyAttemptLogField, selected.Attempt),
			logger.Str(ChoreographyPickupLogField, pending.proposal.PickupID),
			logger.Str(claimAheadPredecessorLog, predecessor.assignment.Task))
	}
	settled, err := w.settleCompiledClaim(ctx, run, pending)
	return settled != compiledClaimUnsettled, err
}

// reserveAheadProposal reserves a claim held ahead's lease intent on the
// predecessor's lease weight.
func (w *Worker) reserveAheadProposal(ctx context.Context, run *workerCompiledRun, selected ChoreographyReadyTask,
	claim *workerCompiledClaim, predecessor *claimedTask) (compiledReservation, error) {
	if !w.handOverRunningClaimSlot(predecessor) {
		return compiledReservationSlotsFull, nil
	}
	intent, err := w.formatNodeSlotIntent(compiledPlaceholderAssignment(w.Node, run, selected), run.channel, claim.proposal)
	if err != nil {
		w.giveBackAheadSlot(predecessor)
		return compiledReservationUnavailable, compiledSelectionRetry{err: err}
	}
	lease, available, err := w.NodeSlots.TryReserveHandover(ctx, predecessor.slotLease, intent)
	if err != nil {
		w.giveBackAheadSlot(predecessor)
		return compiledReservationUnavailable, compiledSelectionRetry{err: err}
	}
	if !available {
		w.giveBackAheadSlot(predecessor)
		return compiledReservationUnavailable, nil
	}
	if lease.ID != claim.proposal.LeaseIntentID {
		// As for any reservation: the lease stays charged for recovery at the
		// next start; no proposal was sent.
		w.giveBackAheadSlot(predecessor)
		return compiledReservationUnavailable, fmt.Errorf(claimAheadMismatchErrorFormat, lease.ID, claim.proposal.LeaseIntentID)
	}
	predecessor.markAheadTried()
	claim.lease = lease
	claim.ahead = &workerClaimAhead{predecessor: predecessor}
	return compiledReservationHeld, nil
}

// holdGrantedAhead keeps a granted claim held ahead until its predecessor's
// command ends: its checkout is materialized meanwhile.
func (w *Worker) holdGrantedAhead(ctx context.Context, run *workerCompiledRun, pending *workerCompiledClaim,
	assignment *Assignment, receipt ChoreographyReceipt) (compiledClaimSettlement, error) {
	pending.ahead.assignment, pending.ahead.receipt = assignment, receipt
	log := w.Log.With().Str(ChoreographyRunLogField, assignment.Run).Str(ChoreographyTaskLogField, assignment.Task).
		Int(ChoreographyAttemptLogField, assignment.Attempt).Logger()
	pending.checkout = w.materializeAhead(ctx, *assignment, log)
	if outputLog := executionLogger(log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(claimAheadGrantedMessage,
			logger.Str(claimAheadPredecessorLog, pending.ahead.predecessor.assignment.Task))
	}
	return w.startGrantedAhead(ctx, run, pending)
}

// startGrantedAhead starts a granted claim held ahead once its predecessor's
// command has ended. The start reads the task ref again, creates the pending
// ref and reads the ref once more, as any claim's start does, so a Cancel
// that arrived meanwhile is acknowledged with no command started. Where the
// predecessor left a process group not known stopped, the attempt is only
// reported as failed before its inputs.
func (w *Worker) startGrantedAhead(ctx context.Context, run *workerCompiledRun,
	pending *workerCompiledClaim) (compiledClaimSettlement, error) {
	ahead := pending.ahead
	isEnded, isUnsettled := ahead.predecessor.commandEndState()
	if !isEnded {
		return compiledClaimUnsettled, nil
	}
	proposal := pending.proposal
	if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(claimAheadStartedMessage,
			logger.Str(ChoreographyRunLogField, run.binding.Run),
			logger.Str(ChoreographyTaskLogField, proposal.Task),
			logger.Bool(claimAheadUnsettledLogField, isUnsettled))
	}
	checkout := pending.checkout
	pending.checkout = nil
	started, done, err := w.startReturnedClaim(returnedClaimStart{
		LookupContext: ctx, TaskContext: ctx,
		Tip:        ChainTip{OID: ahead.receipt.AssignmentOID, Branch: proposal.Branch, Kind: MessageAssignment},
		Assignment: *ahead.assignment, ClaimOID: ahead.receipt.OID, Held: []NodeSlotLease{pending.lease},
		Ahead: checkout, DeadlineFrom: ahead.grantedAt, IsCommandRefused: isUnsettled,
		ClaimsAhead: run.bootstrap.ClaimsAhead,
	})
	if done {
		delete(run.pending, proposal.Task)
	}
	if started {
		return compiledClaimSettled, err
	}
	return compiledClaimUnsettled, err
}
