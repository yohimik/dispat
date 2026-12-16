// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"fmt"
	"slices"
)

const (
	compiledMismatchQuarantineMessage    = "the run is quarantined on this node: its own plan differs from the signed graph"
	compiledMismatchCodeLogField         = "code"
	compiledMismatchSignedGraphLogField  = "signedGraphDigest"
	compiledMismatchSignedSemanticField  = "signedSemanticGraphDigest"
	compiledMismatchDerivedSemanticField = "derivedSemanticGraphDigest"
	compiledMismatchNoDigest             = ""
	compiledOtherMemberMessage           = "the run admitted this node as another member, so this node takes no task of it"
	compiledOtherMemberVerify            = "the node's state folder, capacity or platform changed since the run admitted it, " +
		"as after its node-state folder was removed; the run waits for another node or ends at its deadline"
	compiledAdmittedAuthorityLogField = "admittedAuthority"
	compiledOwnAuthorityLogField      = "ownAuthority"
	compiledOtherMemberVerifyLogField = "verify"
)

// compiledMismatchedRun is a run this node refused to open because its own
// derivation of the pinned plan differs from the signed graph.
type compiledMismatchedRun struct {
	bootstrapOID string
	rootOID      string
	notice       string
}

// compiledRunOpening is what a node knew when its own plan of a run did not
// reproduce the signed graph.
type compiledRunOpening struct {
	Notice      SlotNotice
	Head        string
	Carrier     ChoreographyGraphCarrier
	Interpreted *InterpretedRun
}

// NewInterpretedMismatch marks an error as a difference between this node's
// independent derivation and the signed run. The pinned inputs are immutable,
// so deriving again cannot change the answer.
func NewInterpretedMismatch(err error) error {
	return interpretedMismatch{err: err}
}

// skipMismatchedRun answers whether a notice belongs to a run this node
// already refused to open, so it is neither materialized nor planned again
// on every poll. A different identity under the same run is an error.
func (w *Worker) skipMismatchedRun(notice SlotNotice) (bool, error) {
	mismatched, found := w.mismatchedRuns[notice.Run]
	if !found {
		return false, nil
	}
	if mismatched.bootstrapOID != notice.BootstrapOID || mismatched.rootOID != notice.GraphRootOID {
		return true, fmt.Errorf(compiledNoticeIdentityError)
	}
	return true, nil
}

// quarantineMismatchedRun reports a run this node's plan does not reproduce
// once, with both digests, and remembers it; any other opening failure is
// returned to be retried on the next poll. The node never joins or claims in
// the run; it holds nothing in it, so nothing of it has to retire here.
func (w *Worker) quarantineMismatchedRun(opening compiledRunOpening, err error) error {
	if !isInterpretedMismatch(err) {
		return err
	}
	if w.mismatchedRuns == nil {
		w.mismatchedRuns = make(map[string]compiledMismatchedRun)
	}
	w.mismatchedRuns[opening.Notice.Run] = compiledMismatchedRun{bootstrapOID: opening.Notice.BootstrapOID,
		rootOID: opening.Notice.GraphRootOID, notice: opening.Head}
	derived := compiledMismatchNoDigest
	if opening.Interpreted != nil {
		derived = opening.Interpreted.SemanticGraphDigest
	}
	w.Log.Error().Err(err).Str(compiledMismatchCodeLogField, CodeConfiguration).
		Str(ChoreographyRunLogField, opening.Notice.Run).
		Str(compiledMismatchSignedGraphLogField, opening.Carrier.LogicalDescriptorDigest).
		Str(compiledMismatchSignedSemanticField, opening.Carrier.SemanticGraphDigest).
		Str(compiledMismatchDerivedSemanticField, derived).Msg(compiledMismatchQuarantineMessage)
	return nil
}

// forgetVanishedMismatchedRuns drops a refused run once its notice is gone
// from the mailbox: nothing can offer it to this node again.
func (w *Worker) forgetVanishedMismatchedRuns(branches []string) {
	for run, mismatched := range w.mismatchedRuns {
		if slices.Contains(branches, mismatched.notice) {
			delete(w.mismatchedRuns, run)
		}
	}
}

// skipRunAdmittedAsAnotherNode sets aside a run whose signed roster admitted
// this node's name with another capacity authority, capacity or platform:
// the node that was admitted no longer exists, as after its node-state
// folder was removed, so this process can never claim in that run. It is
// reported once and remembered like a mismatched run, so its notice is not
// opened again on every poll and the notices of other runs are still served.
func (w *Worker) skipRunAdmittedAsAnotherNode(notice SlotNotice, head string, admitted ChoreographyRuntimeNode) error {
	if w.mismatchedRuns == nil {
		w.mismatchedRuns = make(map[string]compiledMismatchedRun)
	}
	w.mismatchedRuns[notice.Run] = compiledMismatchedRun{bootstrapOID: notice.BootstrapOID,
		rootOID: notice.GraphRootOID, notice: head}
	w.Log.Warn().Str(ChoreographyRunLogField, notice.Run).
		Str(compiledAdmittedAuthorityLogField, admitted.AuthorityID).
		Str(compiledOwnAuthorityLogField, w.Report.AuthorityID).
		Str(compiledOtherMemberVerifyLogField, compiledOtherMemberVerify).Msg(compiledOtherMemberMessage)
	return nil
}
