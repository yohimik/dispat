// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	choreographyCloseAdmissionFenceErrorFormat = "execution: choreography admission could not be fenced: %w"
	choreographyClosePendingTaskErrorFormat    = "execution: choreography task %s still awaits task or physical-slot settlement"
	choreographyCloseUnresolvedErrorFormat     = "execution: unresolved choreography work retains coordination refs: %w"
	choreographyCloseProbeErrorFormat          = "%w: %s: execution: preflight probe cleanup: %w"
	choreographyCloseProbeRetainedErrorFormat  = "%w: execution: preflight probe %s remains after choreography seal"
	choreographyCloseProbeCleanupError         = "execution: sealed choreography probe cleanup incomplete"
	choreographyCloseProbeBranchSeparator      = ", "
	choreographyCloseUnsealedRefsError         = "execution: canonical task refs cannot close before signed run seal"
	choreographyCloseUnknownTaskError          = "execution: ledger names unknown task ref"
	choreographyCloseUnknownTransitionError    = "execution: unknown task-ref transition"
	choreographyCloseTipMismatchErrorFormat    = "execution: canonical task ref %s differs from signed ledger tip"
	choreographyClosePendingPickupErrorFormat  = "execution: completed task %s still has an unsettled physical pickup: %w"
	choreographyCloseSideAckErrorFormat        = "execution: settling old acknowledged pickup for task %s: %w"
	choreographyCloseNoTaskIdentity            = ""
	choreographyCloseNoPickupIdentity          = ""
	choreographyCloseNoAckSettled              = false
	choreographyCloseAckSettled                = true
	choreographyCloseFirstPendingPickup        = 0
	choreographyCloseStopPendingScan           = false
	choreographyCloseNormalSeal                = false
	choreographyCloseAbortedSeal               = true
	choreographyCloseNoCanonicalTasks          = 0
	choreographyCloseSealedMessage             = "distributed run sealed"
	choreographyCloseAbortedSealMessage        = "distributed run sealed as aborted: not every task finished"
	choreographyCloseDefectSealMessage         = "distributed run whose tasks all finished could not be sealed " +
		"normally and is sealed as aborted; if this node stops before it retires the run, the next release " +
		"from this checkout refuses until the run is retired"
	choreographyCloseRefusedSealErrorFormat = "execution: normal run seal refused (%w), aborted seal failed: %w"
	choreographyCloseAbortedLogField        = "aborted"
)

// ErrChoreographyProbeCleanup identifies disposable transport cleanup after
// the signed run seal. It cannot describe an unresolved claim or failed seal.
var ErrChoreographyProbeCleanup = errors.New(choreographyCloseProbeCleanupError)

// closeChoreography first persists a stop-admission fence, then seals only a
// quiescent run. The ledger, bootstrap, task refs and peer index stay retained
// for exact receipt/feed reconciliation; probe refs can be removed because
// the retained bootstrap supplies cold-start identity. An active attempt
// makes Close fail closed with its refs intact.
func (c *Coordinator) closeChoreography(ctx context.Context) error {
	// The fence and the seal are one decision step each: the ledger tip
	// read before the write, or the tip the write was seen to land at,
	// stands for the remote tip within it, as in every other step.
	_, stopErr := c.choreographyBroker.StopClaims(withLedgerReadStep(ctx))
	// A claim that passed the fence's check may still be resolving its
	// bindings on a listener that outlives this close. It is given the time
	// a decision takes to be refused before the seal; one that takes longer
	// is refused as sealed. When the fence failed nothing is sealed, and a
	// claim decided after this point is not decided at all (AcceptClaim).
	c.choreographyBroker.stopBindingResolutions(ctx)
	if stopErr != nil {
		return fmt.Errorf(choreographyCloseAdmissionFenceErrorFormat, stopErr)
	}
	var pendingTask string
	c.choreographyPending.Range(func(key, _ any) bool {
		pendingTask = key.(string)
		return choreographyCloseStopPendingScan
	})
	if pendingTask != choreographyCloseNoTaskIdentity {
		return fmt.Errorf(choreographyClosePendingTaskErrorFormat, pendingTask)
	}
	if err := c.awaitTerminalPickupSettlement(ctx); err != nil {
		return err
	}
	if err := c.sealChoreographyRun(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	probes := make(map[string][]gitx.BranchLease)
	for node, leases := range c.owned {
		for _, lease := range leases {
			if strings.HasPrefix(lease.Branch, branchPrefix) {
				probes[node] = append(probes[node], lease)
			}
		}
	}
	c.mu.Unlock()
	for _, node := range sortedNodes(probes) {
		outcomes, err := c.mailboxes[node].Close(ctx, probes[node])
		if err != nil {
			branches := make([]string, choreographyCloseNoCanonicalTasks, len(probes[node]))
			for _, lease := range probes[node] {
				branches = append(branches, lease.Branch)
			}
			return fmt.Errorf(choreographyCloseProbeErrorFormat,
				ErrChoreographyProbeCleanup, strings.Join(branches, choreographyCloseProbeBranchSeparator), err)
		}
		for _, outcome := range outcomes {
			if outcome.Result != gitx.BranchDeleted {
				return fmt.Errorf(choreographyCloseProbeRetainedErrorFormat,
					ErrChoreographyProbeCleanup, outcome.Branch)
			}
		}
	}
	return nil
}

// sealChoreographyRun signs the normal seal and falls back to an aborted one
// when the normal seal is refused. A run whose tasks did not all finish, as a
// failed or interrupted run, is sealed aborted by design and says so at debug
// level. Any other refusal of a run whose tasks all finished, such as a
// terminal that never got its package settlement, is a defect: the run is
// still sealed aborted so that it ends, and the warning names the reason.
func (c *Coordinator) sealChoreographyRun(ctx context.Context) error {
	_, err := c.choreographyPersist.SealRun(withLedgerReadStep(ctx), choreographyCloseNormalSeal)
	if err == nil {
		if outputLog := executionLogger(c.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(choreographyCloseSealedMessage,
				logger.Str(ChoreographyRunLogField, c.Run),
				logger.Bool(choreographyCloseAbortedLogField, choreographyCloseNormalSeal))
		}
		return nil
	}
	if _, abortErr := c.choreographyPersist.SealRun(withLedgerReadStep(ctx), choreographyCloseAbortedSeal); abortErr != nil {
		return fmt.Errorf(choreographyCloseUnresolvedErrorFormat,
			fmt.Errorf(choreographyCloseRefusedSealErrorFormat, err, abortErr))
	}
	if errors.Is(err, errChoreographyUnfinishedTask) {
		if outputLog := executionLogger(c.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(choreographyCloseAbortedSealMessage,
				logger.Err(err),
				logger.Str(ChoreographyRunLogField, c.Run),
				logger.Bool(choreographyCloseAbortedLogField, choreographyCloseAbortedSeal))
		}
		return nil
	}
	if outputLog := executionLogger(c.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
		outputLog.Warn(choreographyCloseDefectSealMessage,
			logger.Err(err),
			logger.Str(ChoreographyRunLogField, c.Run),
			logger.Bool(choreographyCloseAbortedLogField, choreographyCloseAbortedSeal))
	}
	return nil
}

type choreographyClosePendingPickup struct {
	taskID   string
	branch   string
	pickupID string
	attempt  int
	node     string
	receipt  string
	ack      bool
}

// awaitTerminalPickupSettlement keeps the authenticated return listener
// available after one pickup wins logical finality. A prior contact-lost
// pickup still owns its exact physical charge until its signed side Ack is
// settled. An unanswered pickup remains retained when Close's bound ends.
func (c *Coordinator) awaitTerminalPickupSettlement(ctx context.Context) error {
	b := c.choreographyBroker
	for {
		b.mu.Lock()
		wake := b.budgetWake
		var pending []choreographyClosePendingPickup
		for taskID, task := range b.tasks {
			if !task.terminal {
				continue
			}
			for pickupID, pickup := range task.pickups {
				if pickup.settled {
					continue
				}
				pending = append(pending, choreographyClosePendingPickup{
					taskID: taskID, branch: task.spec.Branch, pickupID: pickupID,
					attempt: pickup.attempt, node: pickup.node,
					receipt: pickup.resultReceiptOID,
					ack: pickup.contactLost && pickup.cancelOID != choreographyCloseNoPickupIdentity &&
						pickup.resultReceiptOID != choreographyCloseNoPickupIdentity &&
						pickup.resultOutputOID == choreographyCloseNoPickupIdentity,
				})
			}
		}
		b.mu.Unlock()
		if len(pending) == choreographyCloseNoCanonicalTasks {
			return nil
		}
		sort.Slice(pending, func(i, j int) bool {
			if pending[i].taskID == pending[j].taskID {
				return pending[i].pickupID < pending[j].pickupID
			}
			return pending[i].taskID < pending[j].taskID
		})
		settledAck := choreographyCloseNoAckSettled
		for _, pickup := range pending {
			if !pickup.ack {
				continue
			}
			decision := ChoreographyDecision{ChoreographyRunBinding: b.binding,
				Task: pickup.taskID, Branch: pickup.branch, Attempt: pickup.attempt,
				Node: pickup.node, ResultOID: pickup.receipt}
			if err := b.DecideAttempt(ctx, decision); err != nil {
				return fmt.Errorf(choreographyCloseSideAckErrorFormat, pickup.taskID, err)
			}
			settledAck = choreographyCloseAckSettled
		}
		if settledAck {
			continue
		}
		select {
		case <-wake:
		case <-ctx.Done():
			return fmt.Errorf(choreographyClosePendingPickupErrorFormat,
				pending[choreographyCloseFirstPendingPickup].taskID, ctx.Err())
		}
	}
}

// CanonicalTaskLeases returns exact task-ref tips only after a signed final
// seal. It excludes the ledger ref: the signed feed, receipts and bootstrap
// carrier must remain readable until every consumer reaches the separate
// settlement gate. No bounded v2 maxChainDepth proof is used for v3 cleanup.
func (g *GitChoreographyPersist) CanonicalTaskLeases(ctx context.Context) ([]gitx.BranchLease, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.syncLedgerLocked(ctx); err != nil {
		return nil, err
	}
	if !g.sealed || !g.stopping {
		return nil, fmt.Errorf(choreographyCloseUnsealedRefsError)
	}
	expected := make(map[string]string, len(g.tasks))
	for task, spec := range g.tasks {
		expected[task] = spec.ReservationOID
	}
	for _, event := range g.events {
		if _, exists := expected[event.Task]; !exists {
			if event.Task != choreographyRunTaskID && g.localTasks[event.Task].Task == choreographyCloseNoTaskIdentity {
				return nil, fmt.Errorf(choreographyCloseUnknownTaskError)
			}
			continue
		}
		switch event.Kind {
		case ChoreographyAssignmentOffered, ChoreographyClaimAccepted, ChoreographyResultAccepted,
			ChoreographyCancelIssued, ChoreographyQueueFenced, ChoreographyAckAccepted,
			ChoreographyRetryReady, ChoreographyTerminal, ChoreographyBlocked,
			ChoreographyNoClaimExpired, ChoreographyInertCancelled:
			expected[event.Task] = event.TaskOID
		case ChoreographyClaimRefused, ChoreographyFrameReady,
			ChoreographyNoClaimPackageSettled, ChoreographyInertCancelSettled,
			ChoreographyTaskPackageSettled:
			// These transitions change only the ledger epoch.
		default:
			return nil, fmt.Errorf(choreographyCloseUnknownTransitionError)
		}
	}
	names := make([]string, choreographyCloseNoCanonicalTasks, len(g.tasks))
	for task := range g.tasks {
		names = append(names, task)
	}
	sort.Strings(names)
	leases := make([]gitx.BranchLease, choreographyCloseNoCanonicalTasks, len(names))
	for _, task := range names {
		branch := g.tasks[task].Branch
		actual, err := g.opts.Mailbox.readRemoteTip(ctx, branch)
		if err != nil {
			return nil, err
		}
		if actual == choreographyCloseNoTaskIdentity {
			continue // a prior exact cleanup already removed this ref
		}
		if actual != expected[task] {
			return nil, fmt.Errorf(choreographyCloseTipMismatchErrorFormat, branch)
		}
		leases = append(leases, gitx.BranchLease{Branch: branch, ExpectedOld: actual})
	}
	return leases, nil
}
