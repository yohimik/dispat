// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// A serving node's half of cancellation (CCME §28.6).
//
// The rule the whole file exists for is one sentence of §28.2: a timeout alone
// cannot free capacity for a possibly overlapping attempt. So a node does not
// simply stop when it is told to. It ends the work, waits for the processes it
// started to be gone, and only then writes the acknowledgement that says what
// the attempt had got to. The first node keeps the attempt's capacity fenced
// until it has persisted a retry or terminal decision after that evidence;
// elapsed time alone never frees it.
//
// The acknowledgement distinguishes a frame stopped before its commands
// from one stopped after they began. The first node uses that fact when it
// decides whether an attempt may be retried. It does not infer that an
// arbitrary command's external effects were absent after the command began.

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/rs/zerolog"

	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/kit/pkg/logger"
)

const withdrawalNoRejectionReason = ""

// claimedTask is one task this node has taken on, as the poll goroutine can
// reach it.
//
// It exists because cancellation crosses the one boundary this node otherwise
// keeps: the poll goroutine owns the mailbox and the task goroutine owns the
// work, and a withdrawal arrives on the first and has to stop the second. What
// crosses is deliberately small, one cancellation and three facts about
// progress, and every one of them is behind the mutex below.
type claimedTask struct {
	// assignment stays immutable after registration: poll-side retirement and
	// cancellation share it with the task. Rehomed exports belong to its frame.
	assignment Assignment
	// slotLease survives a lost return reply. Only a verified first-node
	// Result or Ack receipt releases the shared physical-node capacity.
	slotLease        NodeSlotLease
	slotMu           sync.Mutex
	slotSettled      bool
	finalityWakeOnce sync.Once
	finalityWake     chan struct{}
	// tip is the assignment's own commit, which every reply of the attempt
	// names, and claimed is the commit this node wrote to take the work.
	tip     ChainTip
	claimed string
	// finalityCtx belongs to the serving run, not the bounded Result/Ack
	// submission. A signed receipt can precede package cleanup by longer than
	// the report timeout; the physical lease stays owned until the later
	// signed RetryReady or Terminal (or this process stops and cold recovery
	// takes over).
	finalityCtx context.Context
	// servingCtx is the node's Worker.servingCtx when the task was claimed,
	// and nil for a task claimed outside Serve.
	servingCtx context.Context
	// stop ends the task's context, which kills the process group the runner
	// started exactly as an interrupt does.
	stop context.CancelFunc
	// ahead is the task's checkout when it was materialized while the claim
	// was confirmed, and nil when runTask materializes it.
	ahead *checkoutAhead

	// mu guards everything below it: the poll goroutine reads the progress
	// when a withdrawal arrives, and the task goroutine writes it as it goes.
	mu sync.Mutex
	// phase is the part of the frame the work is in, and expectedTip is the
	// object the attempt's next message is written on top of: the claim for a
	// task that moved its branch no further, the authorization for a
	// publication that was let through.
	phase            string
	expectedTip      string
	isCommandStarted bool
	// withdrawn is the cancel commit the run wrote, empty while none has
	// arrived. It is what the acknowledgement answers and what it is leased
	// against.
	withdrawn string

	// The lease hand-over (worker_handover.go) needs the command's process
	// group ended and the Result prepared, and moves the in-process slot to
	// the continuation; slotMu guards the three.
	isProcessGroupEnded bool
	isResultPrepared    bool
	isSlotHandedOver    bool
	// A claim held ahead (worker_claim_ahead.go) takes the lease weight and
	// in-process slot while the command still runs, and starts once
	// commandEnd is closed: the command ended with no process left, never
	// started, or, with isCommandEndUnsettled, left a process group not known
	// stopped. isSlotReleasePassed records that the task goroutine skipped
	// or made its slot release, and isAheadTried that a claim was proposed
	// ahead of the task once; slotMu guards the three flags.
	// isBetweenCommandSequences keeps the sticky command-start bit from
	// certifying a slot while the frame prepares, reports or unwinds. It is
	// set before runFrame publishes that bit and cleared only in a runner
	// call. slotMu guards it alongside the hand-over flags.
	isBetweenCommandSequences bool
	commandEnd                chan struct{}
	commandEndOnce            sync.Once
	isCommandEndUnsettled     bool
	isSlotReleasePassed       bool
	isAheadTried              bool
	// isCommandRefused, fixed before the task goroutine starts, makes runTask
	// report the attempt as failed before its inputs without a command: the
	// claim held ahead of a task whose process group is not known stopped.
	isCommandRefused bool
	// isHeldAhead marks a claim held ahead, whose deadline counts from its
	// grant: one that passed while it waited ends the attempt before a
	// command starts.
	isHeldAhead bool
	// claimsAhead is whether the task's run admits claims held ahead: the
	// settlement of its lease, where a hand-over held it, wakes the poll,
	// which may then claim ahead of the task that took the weight over.
	claimsAhead bool

	// release is the task outcome's release, kept on the task as well so a
	// panic that unwinds past answerTask still removes the checkout. It is
	// set and read on the task's own goroutine.
	release func()
}

// releaseCheckout removes what the task left on disk, once; nothing when the
// task made no checkout or its process group was not proved stopped.
func (t *claimedTask) releaseCheckout() {
	if t != nil && t.release != nil {
		t.release()
	}
}

type workerClaimIdentity struct {
	Branch   string
	ClaimOID string
}

func (w *Worker) registerClaim(task *claimedTask) func() {
	w.claims.Lock()
	defer w.claims.Unlock()
	if w.claimed == nil {
		w.claimed = map[workerClaimIdentity]*claimedTask{}
	}
	identity := workerClaimIdentity{Branch: task.tip.Branch, ClaimOID: task.claimed}
	w.claimed[identity] = task
	return func() {
		w.claims.Lock()
		defer w.claims.Unlock()
		if w.claimed[identity] == task {
			delete(w.claimed, identity)
		}
	}
}

func (w *Worker) findWithdrawalClaim(tip ChainTip) *claimedTask {
	w.claims.Lock()
	defer w.claims.Unlock()
	for identity, task := range w.claimed {
		if identity.Branch == tip.Branch && task.readExpectedTip() == tip.PreviousOID {
			return task
		}
	}
	return nil
}

// reportPhase records the part of the frame the work has reached, and whether
// the stage's own command sequence has begun.
//
// The command flag is sticky: once a publish command has started, the outcome
// of the publication is unknown whatever the node does afterwards, and a later
// phase must not be able to say otherwise.
func (t *claimedTask) reportPhase(phase string, isCommandStarted bool) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.phase = phase
	t.isCommandStarted = t.isCommandStarted || isCommandStarted
}

// advanceTip records the object the attempt's next message is written on top
// of, which the publication handshake moves twice before any command runs.
func (t *claimedTask) advanceTip(oid string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.expectedTip = oid
}

// withdraw records the cancellation and answers whether this is the first one:
// a second withdrawal of the same attempt is the run asking again, and the
// work is already ending.
func (t *claimedTask) withdraw(cancel string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.withdrawn != "" {
		return false
	}
	t.withdrawn = cancel
	return true
}

// readProgress answers what the acknowledgement has to state: the
// cancellation it answers, the phase the work was in, and whether the stage's
// own command had begun.
func (t *claimedTask) readProgress() (cancel, phase string, isCommandStarted bool) {
	if t == nil {
		return "", "", false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.withdrawn, t.phase, t.isCommandStarted
}

// readPhase answers the part of the frame the work has reached.
func (t *claimedTask) readPhase() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.phase
}

// readExpectedTip answers the object the attempt's next message follows.
func (t *claimedTask) readExpectedTip() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.expectedTip
}

// observeWithdrawal is what the poll does with a cancellation it finds.
//
// The work is ended and nothing is acknowledged here: the acknowledgement is
// owed only once the processes are gone, so it is written by the goroutine
// that was running them. A withdrawal of an assignment this node never claimed
// needs no answer at all, since the attempt is closed and this node has
// nothing running under it.
func (w *Worker) observeWithdrawal(ctx context.Context, tip ChainTip) bool {
	task := w.findWithdrawalClaim(tip)
	if task == nil {
		if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug("withdrawn work this node is not running",
				logger.Str("branch", tip.Branch),
				logger.Str("commit", tip.OID))
		}
		return false
	}
	if reason := w.checkWithdrawal(ctx, tip, task.tip, task.readExpectedTip(), task.assignment); reason != "" {
		w.reportRejection(tip, reason)
		return false
	}
	if !task.withdraw(tip.OID) {
		return false
	}
	if outputLog := executionLogger(w.Log, logger.LevelInfo); outputLog.IsEnabled(logger.LevelInfo) {
		outputLog.Info("task withdrawn",
			logger.Str("branch", tip.Branch),
			logger.Str("commit", tip.OID),
			logger.Str("run", task.assignment.Run),
			logger.Str("task", task.assignment.Task),
			logger.Int("attempt", task.assignment.Attempt))
	}
	// The runner kills the process group on cancellation and waits for it,
	// which is what makes the acknowledgement that follows a statement about a
	// machine with nothing of this attempt running on it.
	task.stop()
	return true
}

// acknowledgeCancellation writes the attempt's terminal acknowledgement, on a
// context of its own.
//
// It is detached and bounded for the reason every closing write of this engine
// is: the cancellation that ended the work may have been an interrupt, and the
// one thing the node still owes is the sentence saying what the work had got
// to. A node that let the same signal cancel that write would leave the run
// with no durable evidence of where the stopped attempt had reached.
func (w *Worker) acknowledgeCancellation(ctx context.Context, task *claimedTask,
	log zerolog.Logger) {
	acked, done := context.WithTimeout(context.WithoutCancel(ctx), taskReportTimeout)
	defer done()
	w.writeCancellationAcknowledgement(acked, task, log)
}

// writeCancellationAcknowledgement uses the caller's already bounded report
// context. A Result that lost to Cancel must settle inside its original report
// deadline rather than starting a second one.
func (w *Worker) writeCancellationAcknowledgement(ctx context.Context, task *claimedTask,
	log zerolog.Logger) {
	cancel, reached, isCommandStarted := task.readProgress()
	phase := resolveCancelledPhase(reached)
	written, err := w.returnTaskAck(ctx, taskAckReturnRequest{
		Task: task, CancelOID: cancel, Phase: phase, CommandStarted: isCommandStarted,
	})
	if err != nil {
		w.rememberTaskReturnFailure(err)
		if outputLog := executionLogger(log, logger.LevelError); outputLog.IsEnabled(logger.LevelError) {
			outputLog.Error("the cancelled task could not be acknowledged",
				logger.Err(err),
				logger.Str("code", CodeTransport),
				logger.Str("category", CategoryTransportCleanup))
		}
		return
	}
	if outputLog := executionLogger(log, logger.LevelInfo); outputLog.IsEnabled(logger.LevelInfo) {
		outputLog.Info("cancellation acknowledged",
			logger.Str("commit", written),
			logger.Str("phase", phase),
			logger.Bool("commandStarted", isCommandStarted))
	}
}

// resolveCancelledPhase is the phase a withdrawn task reports when it never
// reached one: a node cancelled while it was still assembling the checkout
// has run nothing of the frame at all.
func resolveCancelledPhase(phase string) string {
	if phase == "" {
		return release.PartInputs
	}
	return phase
}

// checkWithdrawal verifies a signed cancellation against this exact attempt.
func (w *Worker) checkWithdrawal(ctx context.Context, answer ChainTip, tip ChainTip,
	withdrawn string, assignment Assignment) RejectReason {
	document, err := w.Mailbox.Read(ctx, answer, assignment.Limits.MaxManifestBytes)
	if err != nil {
		if reason := RejectionReason(err); reason != "" {
			return reason
		}
		return ReasonUnreadable
	}
	var message Withdrawal
	if err := json.Unmarshal(document, &message); err != nil {
		return ReasonUnreadable
	}
	if reason := CheckHeaderVersion(HeaderVersionCheck{Header: message.Header,
		Binding: Binding{Node: w.Node, Branch: tip.Branch}, Now: time.Now(), Version: assignment.Protocol,
		CausallyBound: assignment.Protocol == ChoreographyProtocolVersion}); reason != withdrawalNoRejectionReason {
		return reason
	}
	if !IsTransitionLegal(answer.Previous, MessageCancel, PartyOrchestrator) ||
		answer.PreviousOID != withdrawn || message.Tip != withdrawn || message.Assignment != tip.OID ||
		message.Kind != assignment.Kind ||
		message.Run != assignment.Run || message.Task != assignment.Task ||
		message.Attempt != assignment.Attempt || message.Generation != assignment.Generation ||
		message.PlanDigest != assignment.PlanDigest {
		return ReasonReplay
	}
	return ""
}
