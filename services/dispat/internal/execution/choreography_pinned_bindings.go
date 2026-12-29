// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"fmt"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	pinnedBindingSourceAbsentErrorFormat    = "execution: input repository %q of the task has no pinned snapshot in the signed bootstrap"
	pinnedBindingSourceDiffersErrorFormat   = "execution: input repository %q of the task differs from the pinned snapshot in path or planned head"
	pinnedBindingPreparedIdentityErrorText  = "execution: a pinned-input task names a prepared input carrier"
	pinnedBindingFrameDigestMissingErrorFmt = "execution: claim for pinned-input task %s carries no digest of its derived bindings"
	pinnedBindingFrameDigestUnexpectedError = "execution: claim carries a derived bindings digest for a task with a prepared input identity"
	pinnedBindingMismatchMessage            = "claim refused: derived task bindings differ"
	pinnedBindingExpectedLogField           = "expected"
	pinnedBindingProposedLogField           = "proposed"
	pinnedBindingCodeLogField               = "code"
)

// PinnedChoreographyRepositories is a pinned-input task's source identity:
// for every repository of its input closure, in the closure's order, the
// snapshot the signed bootstrap pins. The first node and every interpreting
// node call it with the same signed snapshots and their own derived closure,
// so equal closures give equal bytes, and a closure the bootstrap does not
// pin is an error rather than a fresh capture (§28.3).
func PinnedChoreographyRepositories(pinned []AssignmentRepository, sources []Source) ([]AssignmentRepository, error) {
	byName := make(map[string]AssignmentRepository, len(pinned))
	for _, repository := range pinned {
		byName[repository.Name] = repository
	}
	repositories := make([]AssignmentRepository, 0, len(sources))
	for _, source := range sources {
		repository, found := byName[source.Name]
		if !found || repository.Snapshot == choreographyBindingMissingOID {
			return nil, fmt.Errorf(pinnedBindingSourceAbsentErrorFormat, source.Name)
		}
		if repository.Path != source.Path || repository.PlannedHead != source.Head {
			return nil, fmt.Errorf(pinnedBindingSourceDiffersErrorFormat, source.Name)
		}
		repositories = append(repositories, AssignmentRepository{Name: source.Name, Path: source.Path,
			Snapshot: repository.Snapshot, PlannedHead: source.Head})
	}
	return repositories, nil
}

// verifyPinnedClaimBindings compares the complete bindings a node derived for
// a pinned-input task with the ones this first node derived from the same
// signed inputs. A difference is refused with an exact signed refusal before
// any claim is persisted, and reported once here at error (E227).
func (b *FirstNodeBroker) verifyPinnedClaimBindings(ctx context.Context, p ChoreographyClaimProposal,
	resolved ChoreographyTaskBindings) (bool, ChoreographyReceipt, error) {
	if resolved.PreparedInputOID != choreographyBrokerAbsentState ||
		p.Bindings.PreparedInputOID != choreographyBrokerAbsentState {
		return true, ChoreographyReceipt{}, fmt.Errorf(pinnedBindingPreparedIdentityErrorText)
	}
	if p.FrameBindingsDigest == choreographyBrokerAbsentState {
		return true, ChoreographyReceipt{}, fmt.Errorf(pinnedBindingFrameDigestMissingErrorFmt, p.Task)
	}
	expected, err := DigestChoreographyTaskBindings(resolved)
	if err != nil {
		return true, ChoreographyReceipt{}, err
	}
	if expected == p.FrameBindingsDigest {
		return false, ChoreographyReceipt{}, nil
	}
	if outputLog := executionLogger(b.log, logger.LevelError); outputLog.IsEnabled(logger.LevelError) {
		outputLog.Error(pinnedBindingMismatchMessage,
			logger.Str(pinnedBindingCodeLogField, CodeIntegrity),
			logger.Str(ChoreographyRunLogField, p.Run),
			logger.Str(ChoreographyTaskLogField, p.Task),
			logger.Str(ChoreographyWorkerLogField, p.Node),
			logger.Str(pinnedBindingExpectedLogField, expected),
			logger.Str(pinnedBindingProposedLogField, p.FrameBindingsDigest))
	}
	receipt, err := b.refuseClaimLocked(ctx, p, ChoreographyRefusalBindingsMismatch)
	if err == nil {
		// A refusal that became stale before it could be written is not the
		// final one a replay of the ledger finds.
		b.noteFinalClaimRefusalLocked(p.Node, receipt.RefusalReason)
	}
	return true, receipt, err
}

// quarantineMismatchedBindings stops this node selecting from a run after the
// first node refused one of its claims because the complete bindings this node
// derived differ from the first node's. The pinned inputs are immutable, so
// proposing again cannot change the answer; signed events still apply, so the
// run retires normally on this node.
func (w *Worker) quarantineMismatchedBindings(run *workerCompiledRun, proposal ChoreographyClaimProposal) {
	run.isQuarantined = true
	if outputLog := executionLogger(w.Log, logger.LevelError); outputLog.IsEnabled(logger.LevelError) {
		outputLog.Error(pinnedBindingMismatchMessage,
			logger.Str(pinnedBindingCodeLogField, CodeIntegrity),
			logger.Str(ChoreographyRunLogField, run.binding.Run),
			logger.Str(ChoreographyTaskLogField, proposal.Task),
			logger.Str(pinnedBindingProposedLogField, proposal.FrameBindingsDigest))
	}
}

// formatPinnedFrameBindingsDigest is the digest a pinned-input claim carries
// of the complete bindings this node derived for it, and empty for any other
// task. A pinned task is only offered in interpretation, where every claim has
// an independently derived frame.
func formatPinnedFrameBindingsDigest(spec ChoreographyTaskSpec, frame *InterpretedReadyFrame) (string, error) {
	if !spec.IsInputIdentityPinned() {
		return choreographyBindingMissingOID, nil
	}
	if frame == nil {
		return choreographyBindingMissingOID, fmt.Errorf(interpretedReadyFrameMissingError)
	}
	return DigestChoreographyTaskBindings(frame.Bindings)
}
