// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"fmt"
	"github.com/yohimik/kit/pkg/logger"
	"time"
)

const (
	compiledSelectionRetryMessage          = "a selected task could not be proposed yet; it stays ready and is selected again on the next poll"
	compiledSelectionQuarantineErrorFormat = "execution: run %s is quarantined on this node because task %s differs from the signed graph: %w"
	compiledSelectionRunLogField           = "run"
	compiledSelectionTaskLogField          = "task"
)

// compiledReservation is what a selected task's local capacity check found.
type compiledReservation uint8

const (
	compiledReservationHeld compiledReservation = iota
	compiledReservationSlotsFull
	compiledReservationUnavailable
)

// compiledSelectionRetry marks a failure that happened after a ready task was
// selected but before any proposal existed, and that a later poll can clear:
// a pinned-object read or the node-slot journal. The task returns to the
// frontier instead of staying locally pending with no proposal.
type compiledSelectionRetry struct {
	err error
}

func (r compiledSelectionRetry) Error() string { return r.err.Error() }
func (r compiledSelectionRetry) Unwrap() error { return r.err }

// interpretedMismatch marks a difference between this node's independent
// derivation and the signed run. The pinned inputs are immutable, so selecting
// the same task again cannot change the answer.
type interpretedMismatch struct {
	err error
}

func (m interpretedMismatch) Error() string { return m.err.Error() }
func (m interpretedMismatch) Unwrap() error { return m.err }

// IsInterpretedMismatch answers whether err is a difference between this
// node's own derivation of a run and the signed run, which deriving the same
// pinned inputs again cannot change.
func IsInterpretedMismatch(err error) bool {
	return isInterpretedMismatch(err)
}

func isInterpretedMismatch(err error) bool {
	var mismatch interpretedMismatch
	return errors.As(err, &mismatch)
}

func isCompiledSelectionRetryable(err error) bool {
	var retry compiledSelectionRetry
	return errors.As(err, &retry)
}

// prepareCompiledProposal builds the exact signed proposal for a selected
// task. It reserves nothing, so a failure leaves only the frontier selection
// to undo.
func (w *Worker) prepareCompiledProposal(ctx context.Context, run *workerCompiledRun,
	selected ChoreographyReadyTask) (*workerCompiledClaim, error) {
	inputsDigest, predecessors, tipOID, err := run.frontier.ReadyClaimInputs(selected.Spec.Task)
	if err != nil {
		return nil, err
	}
	identity := ChoreographyTaskBindings{PredecessorResultOIDs: predecessors,
		PreparedInputOID: run.frontier.PreparedInputOID(selected.Spec.Task)}
	frame, err := prepareInterpretedReadyFrame(ctx, interpretedReadyFrameOptions{
		run: run, selected: selected, inputsDigest: inputsDigest, identity: identity,
		trace: NewReadyFrameStepTrace(w.Log, run.binding.Run, selected.Spec.Task)})
	if err != nil {
		if isInterpretedMismatch(err) {
			return nil, err
		}
		return nil, compiledSelectionRetry{err: err}
	}
	bindingsDigest, err := DigestChoreographyTaskBindings(identity)
	if err != nil {
		return nil, err
	}
	frameDigest, err := formatPinnedFrameBindingsDigest(selected.Spec, frame)
	if err != nil {
		return nil, err
	}
	intent := NodeSlotIntent{Run: run.binding.Run, Task: selected.Spec.Task,
		Attempt: selected.Attempt, Weight: selected.Spec.Weight,
		PickupID: newChoreographyPickupIDForMode(run.bootstrap.Mode)}
	leaseID := nodeSlotLeaseID(intent)
	proposal := ChoreographyClaimProposal{ChoreographyRunBinding: run.binding,
		Task: selected.Spec.Task, Attempt: selected.Attempt, Node: w.Node,
		PickupID: intent.PickupID,
		Branch:   selected.Spec.Branch, ExpectedOID: tipOID,
		ExpectedLedgerOID: run.frontier.Cursor().OID,
		GraphRootOID:      run.rootOID, MembershipEpochOID: run.membershipEpoch,
		CapacityAuthorityID: w.Report.AuthorityID,
		LeaseIntentID:       leaseID, LeaseWeight: selected.Spec.Weight,
		InputsDigest: inputsDigest, TemplateDigest: selected.Spec.TemplateDigest,
		Bindings: identity, BindingsDigest: bindingsDigest, FrameBindingsDigest: frameDigest,
		ProposalID: returnProposalID(returnProposalIdentity{Kind: choreographyClaimKind,
			Run: run.binding.Run, Task: selected.Spec.Task, Attempt: selected.Attempt,
			OID: tipOID + run.frontier.Cursor().OID + leaseID})}
	if len(w.JoinIdentityKey) != compiledNoJoinKeyBytes {
		if err := SignChoreographyClaimProposal(&proposal, w.JoinIdentityKey); err != nil {
			return nil, err
		}
	}
	return &workerCompiledClaim{proposal: proposal, frame: frame}, nil
}

// reserveCompiledProposal takes one in-process slot and the durable physical
// lease named by the proposal. Every path that does not hold both gives the
// in-process slot back.
func (w *Worker) reserveCompiledProposal(ctx context.Context, run *workerCompiledRun,
	selected ChoreographyReadyTask, claim *workerCompiledClaim) (compiledReservation, error) {
	select {
	case w.slots <- struct{}{}:
	default:
		return compiledReservationSlotsFull, nil
	}
	lease, available, err := w.reserveNodeSlot(ctx, compiledPlaceholderAssignment(w.Node, run, selected),
		run.channel, claim.proposal)
	if err != nil {
		<-w.slots
		return compiledReservationUnavailable, compiledSelectionRetry{err: err}
	}
	if !available {
		<-w.slots
		return compiledReservationUnavailable, nil
	}
	if lease.ID != claim.proposal.LeaseIntentID {
		// The journal holds a lease this proposal does not name. It stays
		// charged for recovery at the next start; no proposal was sent.
		<-w.slots
		return compiledReservationUnavailable, fmt.Errorf(compiledNoticeIdentityError)
	}
	claim.lease = lease
	return compiledReservationHeld, nil
}

// compiledPlaceholderAssignment is the assignment a selected task's lease
// intent is reserved for before the first node writes the real one.
func compiledPlaceholderAssignment(node string, run *workerCompiledRun, selected ChoreographyReadyTask) Assignment {
	return Assignment{Header: Header{Protocol: ChoreographyProtocolVersion,
		Kind: selected.Spec.Kind, Run: run.binding.Run,
		Generation: run.binding.Generation, PlanDigest: run.binding.PlanDigest,
		Task: selected.Spec.Task, Attempt: selected.Attempt,
		Node: node, Branch: selected.Spec.Branch},
		Weight: selected.Spec.Weight, BootstrapOID: run.bootstrapOID,
		GraphDigest: run.binding.GraphDigest, GraphRootOID: run.rootOID,
		TemplateDigest: selected.Spec.TemplateDigest}
}

// restoreUnproposedSelection undoes a selection that produced no proposal.
// A retryable cause is reported here and ends this poll's selection; a
// mismatch quarantines the run on this node; anything else is returned.
func (w *Worker) restoreUnproposedSelection(run *workerCompiledRun, task string, cause error) error {
	if err := run.frontier.ReturnUnproposed(task); err != nil {
		return errors.Join(cause, err)
	}
	if isInterpretedMismatch(cause) {
		run.isQuarantined = true
		return fmt.Errorf(compiledSelectionQuarantineErrorFormat, run.binding.Run, task, cause)
	}
	if isCompiledSelectionRetryable(cause) {
		if isLogged, suppressed := run.selectionWarnings.admit(task, cause.Error(), time.Now()); isLogged {
			if outputLog := executionLogger(w.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
				outputLog.Warn(compiledSelectionRetryMessage,
					logger.Err(cause),
					logger.Str(compiledSelectionRunLogField, run.binding.Run),
					logger.Str(compiledSelectionTaskLogField, task),
					logger.Int(workerSuppressedRepeatsLogField, suppressed))
			}
		}
		return nil
	}
	return cause
}
