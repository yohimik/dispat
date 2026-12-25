// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

// How a publish or record task holds its owner's publication lane (§28.6).
// See ownerlane.go for the lane itself.

import (
	"context"
	"errors"
	"fmt"

	"github.com/yohimik/kit/pkg/logger"
)

const (
	executorLaneWaitFailure                = "waiting for the owner publication lane failed"
	executorPublicationInputChangedMessage = "a relevant input changed while the publication command ran"
	// publicationInputChangedDiagnosticCode is the io-integrity code of a
	// publication whose relevant input another overlapping command of its
	// owner changed. It is execution.CodePublicationInputChanged, repeated
	// here because this package cannot import that one.
	publicationInputChangedDiagnosticCode = "E234"
	executorOverlappedLogKey              = "overlappedWith"
	executorInputChangedLogKey            = "inputChanged"
	executorLaneHoldFailureMessage        = "the owner lane could not be held again after the publication command"
	executorLaneRecheckLogMessage         = "relevant inputs revalidated after an overlapped publication command"
	executorLaneNoOverlap                 = 0
	executorKeptCriticalFormat            = "%s: %s: %w"
	executorLaneEntryReasonLogKey         = "reason"
	executorLaneEntryLogMessage           = "publication enters the owner lane"
	executorLaneReasonReconcile           = "reconciles its manifests to the providers that published"
	executorLaneReasonHook                = "runs a beforePublish hook"
	executorLaneReasonNative              = "runs a native step"
	executorLaneReasonOutputs             = "installs its admitted build outputs"
	executorLaneReasonLogin               = "may run its space's login"
	executorLaneReasonNoWrite             = "writes nothing before its revalidation, so it shares the lane"
)

// enterLane takes this task's owner lane in mode to prepare and run its
// publication, where the run has lanes and the package belongs to a group. A
// wait that ends with the task's context is an ordinary cancellation.
func (tc *taskCtx) enterLane(ctx context.Context, entry laneEntry) error {
	if !tc.openLane() {
		return nil
	}
	if tc.log.IsEnabled(logger.LevelDebug) {
		tc.log.Debug(executorLaneEntryLogMessage,
			logger.Str(ownerLaneModeLogKey, entry.mode.String()), logger.Str(executorLaneEntryReasonLogKey, entry.reason))
	}
	if entry.mode == laneShared {
		return tc.lane.shared(ctx)
	}
	return tc.lane.exclusive(ctx)
}

// enterLaneForRecord takes this task's owner lane exclusively to record, ahead
// of any publication that waits to prepare.
func (tc *taskCtx) enterLaneForRecord(ctx context.Context) error {
	if !tc.openLane() {
		return nil
	}
	return tc.lane.exclusiveForRecord(ctx)
}

// openLane opens this task's hold on its owner's lane and reports whether
// there is one: the run has lanes and the package belongs to a group.
func (tc *taskCtx) openLane() bool {
	if tc.PublishLanes == nil || tc.PublishGroup == nil {
		return false
	}
	owner := tc.PublishGroup(tc.rel)
	if owner == "" {
		return false
	}
	tc.lane = tc.PublishLanes.open(owner, tc.t.pkg, tc.log)
	return true
}

// laneEntry is how a publish task enters its lane, and why.
type laneEntry struct {
	mode   laneMode
	reason string
}

// resolvePreparingMode is how a publish task enters its lane: exclusively
// when anything before its revalidation writes the shared checkout (a
// reconciliation to the providers that published, the space login, the
// beforePublish hook, a native step, the installation of its admitted output
// sets), and shared otherwise. The revalidation itself only reads, so a
// package that writes nothing first loses nothing by sharing. The reason
// names the first preparing write found, for the debug line that says why
// two publications did not overlap.
func (tc *taskCtx) resolvePreparingMode(frame stage) laneEntry {
	space := tc.rel.Pkg.Space
	switch {
	case len(tc.deadPickups) > 0:
		return laneEntry{mode: laneExclusive, reason: executorLaneReasonReconcile}
	case len(frame.before) > 0:
		return laneEntry{mode: laneExclusive, reason: executorLaneReasonHook}
	case frame.native != nil:
		return laneEntry{mode: laneExclusive, reason: executorLaneReasonNative}
	case len(space.BuildOutputs) > 0:
		return laneEntry{mode: laneExclusive, reason: executorLaneReasonOutputs}
	case tc.isLoginPending():
		return laneEntry{mode: laneExclusive, reason: executorLaneReasonLogin}
	}
	return laneEntry{mode: laneShared, reason: executorLaneReasonNoWrite}
}

// isLoginPending reports whether this package's publish may still run its
// space's login script.
func (tc *taskCtx) isLoginPending() bool {
	space := tc.rel.Pkg.Space
	sl := tc.logins[spaceLoginKey{space.Repository, space.Name}]
	return sl != nil && !sl.isDone.Load()
}

// holdLaneForWrites holds the lane exclusively again before anything after
// the command writes the checkout: the record, a failure's revert and hooks.
// The wait is detached from cancellation, because the record of a command
// that ran must still be written, and every holder it waits for is a command
// that ends, interrupted or not.
func (tc *taskCtx) holdLaneForWrites(ctx context.Context) {
	if err := tc.lane.exclusiveForRecord(context.WithoutCancel(ctx)); err != nil {
		tc.log.Error(executorLaneHoldFailureMessage, logger.Err(err))
	}
}

// retakeLaneAfterCommand holds the lane exclusively once the command ended,
// and then asks whether a command that overlapped this one changed what this
// package was built from. The revalidation is handed the lane before any
// record or hook of the owner, so it finds the checkout as the overlapping
// commands left it and reports no write made after they ended. It then lets
// any other waiting revalidation read before this task records.
func (tc *taskCtx) retakeLaneAfterCommand(ctx context.Context, isSucceeded bool) {
	if tc.lane == nil {
		return
	}
	// Detached from cancellation, as holdLaneForWrites: the record of a
	// command that ran must still be written.
	detached := context.WithoutCancel(ctx)
	isRechecking := isSucceeded && tc.AfterPublicationCommand != nil
	overlapped, err := tc.lane.retakeAfterCommand(detached, isRechecking)
	if err != nil {
		tc.log.Error(executorLaneHoldFailureMessage, logger.Err(err))
		return
	}
	if !isRechecking || len(overlapped) == executorLaneNoOverlap {
		return
	}
	recheckCtx, cancel := context.WithTimeout(detached, RecordTimeout)
	defer cancel()
	err = tc.AfterPublicationCommand(recheckCtx, tc.rel, overlapped)
	if tc.log.IsEnabled(logger.LevelDebug) {
		tc.log.Debug(executorLaneRecheckLogMessage,
			logger.Strs(executorOverlappedLogKey, overlapped), logger.Bool(executorInputChangedLogKey, err != nil))
	}
	tc.publicationInputChanged = err
	if err := tc.lane.yieldToRechecks(detached); err != nil {
		tc.log.Error(executorLaneHoldFailureMessage, logger.Err(err))
	}
}

// keepInputChangedCritical adds the revalidation's finding to the published
// package's criticals. It is not logged again: the check that decided it
// logged it with its code and class.
func (tc *taskCtx) keepInputChangedCritical(res *Result) {
	if tc.publicationInputChanged == nil {
		return
	}
	code := publicationInputChangedDiagnosticCode
	var diagnostic interface{ DiagnosticCode() string }
	if errors.As(tc.publicationInputChanged, &diagnostic) {
		code = diagnostic.DiagnosticCode()
	}
	tc.mu.Lock()
	defer tc.mu.Unlock()
	res.Critical = append(res.Critical, fmt.Errorf(executorKeptCriticalFormat, code,
		executorPublicationInputChangedMessage, tc.publicationInputChanged))
}
