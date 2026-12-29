// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"fmt"
	"github.com/yohimik/kit/pkg/logger"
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
	compiledOtherMemberLeftVerify        = "the node's state folder, capacity or platform changed since the run admitted it, " +
		"as after its node-state folder was removed; this node left the run as that member, so a task no other " +
		"node can take fails at the run's admission deadline"
	compiledOtherMemberUnsentVerify = "the node's state folder, capacity or platform changed since the run admitted it, " +
		"as after its node-state folder was removed; this node could not leave the run as that member, so the run " +
		"waits for it until it is interrupted"
	compiledOtherMemberRefusedVerify = "the node's state folder, capacity or platform changed since the run admitted it, " +
		"as after its node-state folder was removed; the run refused to let this node leave as that member, so it " +
		"may wait for it until it is interrupted"
	compiledOtherMemberEndedMessage = "a run that admitted this node as another member has already ended; its notice is set aside"
	compiledLeaveAbandonedMessage   = "this node stopped trying to leave a run that admitted it as another member"
	compiledLeaveAttemptsLogField   = "attempts"
	// compiledLeaveAttemptLimit bounds how many polls try to deliver a drain
	// of an earlier admission: the run's first node may be gone for good.
	compiledLeaveAttemptLimit         = 3
	compiledLeaveFirstAttempt         = 1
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
	if outputLog := executionLogger(w.Log, logger.LevelError); outputLog.IsEnabled(logger.LevelError) {
		outputLog.Error(compiledMismatchQuarantineMessage,
			logger.Err(err),
			logger.Str(compiledMismatchCodeLogField, CodeConfiguration),
			logger.Str(ChoreographyRunLogField, opening.Notice.Run),
			logger.Str(compiledMismatchSignedGraphLogField, opening.Carrier.LogicalDescriptorDigest),
			logger.Str(compiledMismatchSignedSemanticField, opening.Carrier.SemanticGraphDigest),
			logger.Str(compiledMismatchDerivedSemanticField, derived))
	}
	return nil
}

// forgetVanishedMismatchedRuns drops a refused run once its notice is gone
// from the mailbox: nothing can offer it to this node again.
func (w *Worker) forgetVanishedMismatchedRuns(branches []string) {
	for run, mismatched := range w.mismatchedRuns {
		if slices.Contains(branches, mismatched.notice) {
			delete(w.mismatchedRuns, run)
			if leave := w.leavingRuns[run]; leave != nil {
				leave.end()
				delete(w.leavingRuns, run)
			}
		}
	}
}

// compiledOtherMemberRun is a run whose signed roster admitted this node's
// name as another member, as this node read it.
type compiledOtherMemberRun struct {
	Notice    SlotNotice
	Head      string
	Bootstrap RunBootstrap
	Admitted  ChoreographyRuntimeNode
}

// workerCompiledLeave is this node leaving a run as the member the run
// admitted under its name.
type workerCompiledLeave struct {
	drain    *workerCompiledUnavailable
	admitted ChoreographyRuntimeNode
	attempts int
	isEnded  bool
}

// skipRunAdmittedAsAnotherNode sets aside a run whose signed roster admitted
// this node's name with another capacity authority, capacity or platform:
// the node that was admitted no longer exists, as after its node-state
// folder was removed, so this process can never claim in that run. It is
// remembered like a mismatched run, so its notice is not opened again on
// every poll and the notices of other runs are still served.
//
// The node then leaves the run as the member it admitted, with the signed
// drain any leaving node sends (§28.4). Without it the run counted a member
// that can never answer as eligible and waited for it with no end; drained,
// that member no longer counts, so a task no other node may claim reaches
// the signed no-claim failure at the run's admission deadline. A drain
// releases nothing: claims the run accepted from the earlier member settle as
// they would have.
func (w *Worker) skipRunAdmittedAsAnotherNode(ctx context.Context, other compiledOtherMemberRun) error {
	if w.mismatchedRuns == nil {
		w.mismatchedRuns = make(map[string]compiledMismatchedRun)
	}
	w.mismatchedRuns[other.Notice.Run] = compiledMismatchedRun{bootstrapOID: other.Notice.BootstrapOID,
		rootOID: other.Notice.GraphRootOID, notice: other.Head}
	drain := &workerCompiledUnavailable{notice: other.Head, bootstrapOID: other.Notice.BootstrapOID,
		rootOID: other.Notice.GraphRootOID}
	leave := &workerCompiledLeave{drain: drain, admitted: other.Admitted}
	if w.leavingRuns == nil {
		w.leavingRuns = make(map[string]*workerCompiledLeave)
	}
	w.leavingRuns[other.Notice.Run] = leave
	if isStopped, err := w.isRunStopped(ctx, other); err == nil && isStopped {
		leave.end()
		if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(compiledOtherMemberEndedMessage,
				logger.Str(ChoreographyRunLogField, other.Notice.Run),
				logger.Str(compiledAdmittedAuthorityLogField, other.Admitted.AuthorityID))
		}
		return nil
	}
	if err := w.prepareCompiledUnavailableDrain(ctx, compiledUnavailableDrainPreparation{Notice: other.Notice,
		Bootstrap: other.Bootstrap, State: drain, Admitted: other.Admitted}); err != nil {
		leave.end()
		w.logRunAdmittedAsAnotherNode(other.Notice.Run, other.Admitted, compiledOtherMemberUnsentVerify, err)
		return nil
	}
	w.leaveRunAdmittedAsAnotherNode(ctx, other.Notice.Run)
	return nil
}

// leaveRunAdmittedAsAnotherNode sends the pending drain of a run's earlier
// admission, a bounded number of times, and reports the outcome once: a
// warning when the run now ends without that member, or still waits for it,
// and a debug line when the run had already ended.
func (w *Worker) leaveRunAdmittedAsAnotherNode(ctx context.Context, run string) {
	leave := w.leavingRuns[run]
	if leave == nil || leave.isEnded {
		return
	}
	admitted := leave.admitted
	leave.attempts++
	receipt, err := exchangeCompiledDrain(ctx, leave.drain)
	switch {
	case err != nil && leave.attempts < compiledLeaveAttemptLimit:
		if leave.attempts == compiledLeaveFirstAttempt {
			w.logRunAdmittedAsAnotherNode(run, admitted, compiledOtherMemberUnsentVerify, err)
		}
		return
	case err != nil:
		if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(compiledLeaveAbandonedMessage,
				logger.Err(err),
				logger.Str(ChoreographyRunLogField, run),
				logger.Int(compiledLeaveAttemptsLogField, leave.attempts))
		}
	case receipt.Accepted:
		w.logRunAdmittedAsAnotherNode(run, admitted, compiledOtherMemberLeftVerify, nil)
	case receipt.Refused && receipt.Reason == choreographyDrainRefusalStopping:
		if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(compiledOtherMemberEndedMessage,
				logger.Str(ChoreographyRunLogField, run),
				logger.Str(compiledAdmittedAuthorityLogField, admitted.AuthorityID))
		}
	default:
		w.logRunAdmittedAsAnotherNode(run, admitted, compiledOtherMemberRefusedVerify,
			fmt.Errorf(compiledGraphDrainRefusedErrorFormat, receipt.Node, receipt.Reason))
	}
	leave.end()
}

// isRunStopped reads the run's signed ledger from the coordination
// repository and answers whether the run already stopped. A leftover notice
// of such a run needs no drain, and its first node may be gone.
func (w *Worker) isRunStopped(ctx context.Context, other compiledOtherMemberRun) (bool, error) {
	mailbox, ok := w.Mailbox.(*GitMailbox)
	if !ok {
		return false, fmt.Errorf(compiledNoticeMailboxError)
	}
	feed, err := OpenRetainedChoreographyFeed(ctx, RetainedChoreographyFeedOptions{Mailbox: mailbox,
		Binding: other.Bootstrap.ChoreographyRunBinding, BootstrapOID: other.Notice.BootstrapOID,
		MaxDocumentBytes: w.Report.Limits.MaxManifestBytes, MaxTagBytes: w.Report.Limits.MaxPackBytes})
	if err != nil {
		return false, err
	}
	cursor := ChoreographyEventCursor{}
	for {
		page, err := feed.ReadEvents(ctx, cursor, compiledEventPageSize)
		if err != nil {
			return false, err
		}
		for _, event := range page.Events {
			if event.Kind == ChoreographyRunStopping || event.Kind == ChoreographyRunSealed {
				return true, nil
			}
		}
		cursor = page.Cursor
		if !page.More {
			return false, nil
		}
	}
}

// end closes the drain's return channel: nothing more is sent for the run.
func (l *workerCompiledLeave) end() {
	l.isEnded = true
	if l.drain.channel != nil {
		l.drain.channel.client.Close()
		l.drain.channel = nil
	}
}

func (w *Worker) logRunAdmittedAsAnotherNode(run string, admitted ChoreographyRuntimeNode, verify string, cause error) {
	if outputLog := executionLogger(w.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
		outputLog.Warn(compiledOtherMemberMessage,
			logger.Err(cause),
			logger.Str(ChoreographyRunLogField, run),
			logger.Str(compiledAdmittedAuthorityLogField, admitted.AuthorityID),
			logger.Str(compiledOwnAuthorityLogField, w.Report.AuthorityID),
			logger.Str(compiledOtherMemberVerifyLogField, verify))
	}
}
