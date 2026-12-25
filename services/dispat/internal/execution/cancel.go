// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// The orchestrator's half of cancellation, and what capacity means once an
// attempt has stopped answering (CCME §28.2, §28.6).
//
// One sentence of the specification decides the shape of everything here: a
// timeout alone cannot free capacity for a possibly overlapping attempt. A
// wait that elapsed says what this run has stopped expecting and says nothing
// at all about the machine at the other end, so a slot comes back on evidence
// and never on a clock. There are exactly three pieces of evidence, and each of
// them is something a party wrote down: a result, an acknowledged withdrawal,
// and a coordination ref this run revoked before anybody had claimed it.
//
// The third is the cheapest and the most useful, and it is why an assignment
// that merely queued costs a run nothing. An attempt nobody claimed performed
// no effect and holds no authorization, so deleting its ref is a fence rather
// than a hope (§28.6): whatever the node does afterwards, its
// expected-previous-object-ID push can no longer succeed. The slot is free, the
// node is healthy, and the task is offered again under an attempt of its own.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// The reasons a node's slot is held and the node taken out of the pool. They
// are an enum because the line that reports one is read by an operator looking
// for which machine to go and look at, and by a CI filter that has to tell a
// killed worker from a run that was interrupted.
const (
	// LeakTaskDeadline is an attempt that did not report within the run's own
	// wait. The work may still be running there, so the slot is not free.
	LeakTaskDeadline = "task-deadline"
	// LeakUnacknowledgedCancel is an attempt this run withdrew and never heard
	// the end of, which is the same statement one step further on.
	LeakUnacknowledgedCancel = "cancel-unacknowledged"
	// LeakTransport is an attempt whose branch could not be written or read at
	// all, so nothing is known about what the node is doing.
	LeakTransport = "transport"
)

// errQueueExpired is the one failure of a dispatched attempt that is not a
// failure of its task: an assignment that waited out the run's own wait
// without anybody claiming it, and was then revoked. It is a sentinel because
// the caller's reaction is to place the task again rather than to report
// anything, and because that reaction must not be triggered by a failure that
// merely reads like this one.
var errQueueExpired = errors.New("execution: the assignment was revoked before any node claimed it")

// cancellation is what the withdrawal established: either the node answered,
// or the assignment was fenced before the node could claim it. It also says
// how far an answered frame got and whether its command sequence had begun.
//
// The last field is the whole reason the type exists. For a build it is
// information; for a publication it is the difference between an outcome this
// run knows and one nobody can establish from here (§28.6), and the only
// party that can state it is the one that started the process.
type cancellation struct {
	isAcknowledged   bool
	phase            string
	isCommandStarted bool
	// result is the node's own terminal result, found where the withdrawal was
	// to be written: the attempt ended by itself, and for a publication what it
	// reported is the answer, a success included.
	result *Result
}

// withdrawAttempt writes the withdrawal on the attempt's tip and waits,
// bounded, to be told that nothing of it is running.
//
// The acknowledgement is what returns the node's capacity, so the wait for it
// is the run's `timeouts.cancel` and is taken on a context detached from the
// caller's: the commonest reason to withdraw an attempt is that the run itself
// was interrupted, and a wait the same signal cancelled would be a wait that
// never happened.
func (c *Coordinator) withdrawAttempt(ctx context.Context, node, task string, attempt int,
	kind string, offer taskOffer, tipOID string) cancellation {
	// Both the withdrawal and the wait for its answer are detached from the
	// caller's context and bounded by the run's own cancel wait. The commonest
	// reason to withdraw an attempt is that the run was interrupted, and a
	// withdrawal written on the context that interrupt cancelled would never
	// be written at all: the node would keep building, its slot would be held
	// for nothing, and a publisher would be left with no answer to the one
	// question §28.6 says has to be answered before a lock goes back.
	settling, done := context.WithTimeout(context.WithoutCancel(ctx), c.Timeouts.Cancel)
	defer done()
	withdrawn, err := c.writeWithdrawal(settling, node, task, attempt, kind, offer, tipOID)
	if err != nil {
		c.Log.Warn().Err(err).Str("run", c.Run).Str("task", task).Str("worker", node).
			Int("attempt", attempt).Str("code", CodeTransport).
			Str("category", CategoryTransportCleanup).Msg("the attempt could not be withdrawn")
		return cancellation{}
	}
	if withdrawn.terminal != nil {
		// The attempt ended by itself while the withdrawal was being written.
		// The node has provably stopped, since it wrote the terminal message
		// itself, and what that message says is the answer.
		c.Log.Debug().Str("run", c.Run).Str("task", task).Str("worker", node).
			Int("attempt", attempt).Str(messageKindLogField, string(withdrawn.terminal.Kind)).
			Msg("the attempt ended before it could be withdrawn")
		return c.readOwnTerminal(settling, node, *withdrawn.terminal)
	}
	c.recordOwnedRef(settling, ownedRefStep{
		node: node, branch: offer.branch, oid: withdrawn.oid, parent: withdrawn.parent,
	})
	c.Log.Info().Str("run", c.Run).Str("task", task).Str("worker", node).Int("attempt", attempt).
		Str("commit", withdrawn.oid).Msg("attempt withdrawn")
	if withdrawn.parent == offer.offered {
		// The worker must claim under a lease over the assignment before any
		// command starts. Our successful Cancel on that exact assignment makes
		// its claim impossible; a worker that never saw the assignment cannot
		// acknowledge it, and waiting for one would only hold the node's slot.
		c.Log.Debug().Str("run", c.Run).Str("task", task).Str("worker", node).
			Int("attempt", attempt).Msg("unclaimed assignment fenced before work started")
		return cancellation{isAcknowledged: true, phase: "queued"}
	}
	return c.awaitAcknowledgement(settling, node, task, attempt, offer, withdrawn.oid)
}

// withdrawalAdvance is what writing a withdrawal came to: the cancellation
// this run wrote and the object it was leased on, or the node's own terminal
// message found in its place.
type withdrawalAdvance struct {
	oid, parent string
	terminal    *ChainTip
}

// readOwnTerminal reads what an attempt's own terminal message says, once it
// has been proven to be this attempt's: the result itself, or the phase and
// the command flag of an acknowledgement. A message that cannot be read a
// second time says only that the node stopped, which for a publication is the
// answer that leaves its outcome unknown.
func (c *Coordinator) readOwnTerminal(ctx context.Context, node string, tip ChainTip) cancellation {
	stopped := cancellation{isAcknowledged: true, isCommandStarted: true}
	document, err := c.mailboxes[node].Read(ctx, tip, c.Limits.MaxManifestBytes)
	if err != nil {
		return stopped
	}
	switch tip.Kind {
	case MessageResult:
		var result Result
		if json.Unmarshal(document, &result) != nil {
			return stopped
		}
		return cancellation{isAcknowledged: true, result: &result}
	case MessageAck:
		var ack Ack
		if json.Unmarshal(document, &ack) != nil {
			return stopped
		}
		return cancellation{isAcknowledged: true, phase: ack.Phase, isCommandStarted: ack.CommandStarted}
	}
	return stopped
}

// writeWithdrawal pushes the withdrawal, re-reading the branch when a lease
// is refused.
//
// The re-read is the whole of the concurrency story here. Both parties advance
// one branch under expected-old checks, so a withdrawal written against the
// object this run last saw loses to a node that moved the branch in the
// meantime, and that happens on the ordinary path: a build's claim reaches the
// poller up to one poll interval after the node wrote it, and an interrupt
// arriving inside that window is leased against the assignment. The worker
// can move again before the retry push, so every failed push gets another
// authenticated re-read, bounded by the protocol's maximum chain depth. A
// terminal message needs no withdrawal at all, and is answered in its place.
func (c *Coordinator) writeWithdrawal(ctx context.Context, node, task string, attempt int,
	kind string, offer taskOffer, tipOID string) (withdrawalAdvance, error) {
	expected := attemptIdentity{
		node: node, want: c.formatOrchestratorHeader(kind, task, attempt, node, offer.branch),
		offered: offer.offered,
	}
	var lastErr error
	for retry := 0; retry < maxChainDepth; retry++ {
		withdrawn, err := c.advance(ctx, node, offer.branch, tipOID, MessageCancel, Withdrawal{
			Header: expected.want, Assignment: offer.offered, Tip: tipOID,
		})
		if err == nil {
			return withdrawalAdvance{oid: withdrawn, parent: tipOID}, nil
		}
		if resolvePushError(err) == pushUnknown {
			// The withdrawal may be on the branch, and a second one leased on
			// whatever the reads found would stack a withdrawal on top of it.
			// The attempt is not acknowledged, which is the answer an
			// unreachable node gets.
			return withdrawalAdvance{}, err
		}
		lastErr = err
		head, rereadErr := c.mailboxes[node].Reread(ctx, offer.branch)
		if rereadErr != nil || head.OID == "" || head.OID == tipOID {
			return withdrawalAdvance{}, err
		}
		tip, inspectErr := c.mailboxes[node].Inspect(ctx, head)
		if inspectErr != nil {
			return withdrawalAdvance{}, err
		}
		if tip.Kind == MessageResult || tip.Kind == MessageAck {
			if !c.isOwnTerminalAttempt(ctx, tip, expected) {
				// A foreign terminal-looking step proves nothing about whether
				// this worker stopped or what this run may clean up.
				return withdrawalAdvance{}, err
			}
			c.recordOwnedRef(ctx, ownedRefStep{node: node, branch: offer.branch,
				oid: tip.OID, parent: tip.PreviousOID})
			return withdrawalAdvance{terminal: &tip}, nil
		}
		if !c.isOwnCancellationPredecessor(ctx, tip, expected) {
			// A foreign or unreadable tip authorizes neither cancellation nor cleanup.
			return withdrawalAdvance{}, err
		}
		if tip.Kind == MessageCancel {
			// A lost push response can leave our cancellation on the remote.
			c.recordOwnedRef(ctx, ownedRefStep{node: node, branch: offer.branch,
				oid: tip.OID, parent: tip.PreviousOID})
			return withdrawalAdvance{oid: tip.OID, parent: tip.PreviousOID}, nil
		}
		tipOID = head.OID
	}
	return withdrawalAdvance{}, lastErr
}

// isOwnCancellationPredecessor refuses a retried cancellation unless the
// reread tip is an authentic step of this exact attempt. Merely finding a
// changed branch proves neither its ownership nor a legal protocol state.
func (c *Coordinator) isOwnCancellationPredecessor(ctx context.Context, tip ChainTip,
	attempt attemptIdentity) bool {
	if tip.Kind != MessageClaim && tip.Kind != MessageReady &&
		tip.Kind != MessageGo && tip.Kind != MessageCancel {
		return false
	}
	if tip.Kind != MessageCancel && !IsTransitionLegal(tip.Kind, MessageCancel, PartyOrchestrator) {
		return false
	}
	if tip.PreviousOID != attempt.offered {
		isLater, err := c.isFirstParentSuccessor(ctx, attempt.node, attempt.offered, tip.OID)
		if err != nil || !isLater {
			return false
		}
	}
	waiting := &attemptState{offered: attempt.offered, assignment: &Assignment{Header: attempt.want}}
	observer := &watcher{coordinator: c, link: Link{Name: attempt.node},
		mailbox: c.mailboxes[attempt.node]}
	switch tip.Kind {
	case MessageClaim:
		return observer.readClaim(ctx, tip, waiting) == ""
	case MessageReady:
		_, reason := observer.readReady(ctx, tip, waiting)
		return reason == ""
	case MessageGo, MessageCancel:
		return c.isOwnOrchestratorStep(ctx, tip, attempt)
	}
	return false
}

// isOwnOrchestratorStep verifies a Go or Cancel written by this run before
// adopting it as a cleanup lease or writing a cancellation after it.
func (c *Coordinator) isOwnOrchestratorStep(ctx context.Context, tip ChainTip,
	attempt attemptIdentity) bool {
	document, err := c.mailboxes[attempt.node].Read(ctx, tip, c.Limits.MaxManifestBytes)
	if err != nil {
		return false
	}
	var header Header
	var assignment, previous string
	switch tip.Kind {
	case MessageGo:
		var goMessage Go
		if json.Unmarshal(document, &goMessage) != nil {
			return false
		}
		header, assignment, previous = goMessage.Header, goMessage.Assignment, goMessage.Ready
	case MessageCancel:
		var withdrawal Withdrawal
		if json.Unmarshal(document, &withdrawal) != nil {
			return false
		}
		header, assignment, previous = withdrawal.Header, withdrawal.Assignment, withdrawal.Tip
	default:
		return false
	}
	if CheckHeader(header, Binding{Node: attempt.node, Branch: tip.Branch}, time.Now()) != "" ||
		!IsTransitionLegal(tip.Previous, tip.Kind, PartyOrchestrator) ||
		previous != tip.PreviousOID || assignment != attempt.offered {
		return false
	}
	want := attempt.want
	return header.Kind == want.Kind && header.Run == want.Run &&
		header.PlanDigest == want.PlanDigest && header.Task == want.Task &&
		header.Attempt == want.Attempt && header.Generation == want.Generation
}

type attemptIdentity struct {
	node    string
	want    Header
	offered string
}

// isOwnTerminalAttempt accepts a terminal step only when the node signed it
// for this exact assignment. A foreign writer may push a terminal-looking
// object onto a mailbox; it must not turn a failed withdrawal into proof the
// worker stopped or make that foreign tip eligible for cleanup.
func (c *Coordinator) isOwnTerminalAttempt(ctx context.Context, tip ChainTip,
	attempt attemptIdentity) bool {
	if tip.Kind != MessageResult && tip.Kind != MessageAck {
		return false
	}
	document, err := c.mailboxes[attempt.node].Read(ctx, tip, c.Limits.MaxManifestBytes)
	if err != nil {
		return false
	}
	var header Header
	var assignment string
	switch tip.Kind {
	case MessageResult:
		var result Result
		if json.Unmarshal(document, &result) != nil {
			return false
		}
		waiting := &attemptState{offered: attempt.offered, assignment: &Assignment{Header: attempt.want}}
		return checkTaskResult(result, attempt.node, tip, waiting) == "" &&
			result.Kind == attempt.want.Kind
	case MessageAck:
		var ack Ack
		if json.Unmarshal(document, &ack) != nil ||
			!IsTransitionLegal(tip.Previous, MessageAck, PartyWorker) ||
			ack.Cancel != tip.PreviousOID {
			return false
		}
		header, assignment = ack.Header, ack.Assignment
	}
	if CheckHeader(header, Binding{Node: attempt.node, Branch: tip.Branch}, time.Now()) != "" {
		return false
	}
	return assignment == attempt.offered && header.Kind == attempt.want.Kind &&
		header.Run == attempt.want.Run && header.PlanDigest == attempt.want.PlanDigest &&
		header.Task == attempt.want.Task && header.Attempt == attempt.want.Attempt &&
		header.Generation == attempt.want.Generation
}

// awaitAcknowledgement polls the attempt's branch until the node has answered
// the withdrawal or the cancel wait runs out.
//
// The branch is re-read rather than watched through the poller: the
// acknowledgement follows an object this party wrote, so the poller's memo
// would not report it as a movement worth anything, and the party that needs
// the answer is this one.
func (c *Coordinator) awaitAcknowledgement(ctx context.Context, node, task string, attempt int,
	offer taskOffer, withdrawn string) cancellation {
	mailbox := c.mailboxes[node]
	interval := minimumPollInterval
	next := time.NewTimer(interval)
	defer next.Stop()
	for {
		select {
		case <-ctx.Done():
			c.Log.Warn().Str("run", c.Run).Str("task", task).Str("worker", node).
				Int("attempt", attempt).Str("code", CodeTransport).
				Str("category", CategoryTransportCleanup).
				Msg("the withdrawal was not acknowledged within the cancel wait")
			return cancellation{}
		case <-next.C:
		}
		interval = min(interval*2, maximumPollInterval)
		next.Reset(interval)
		head, err := mailbox.Reread(ctx, offer.branch)
		if err != nil || head.OID == "" || head.OID == withdrawn {
			continue
		}
		tip, err := mailbox.Inspect(ctx, head)
		if err != nil || tip.Kind != MessageAck {
			continue
		}
		answered, reason := c.readAcknowledgement(ctx, node, task, attempt, offer, tip, withdrawn)
		if reason != "" {
			c.Log.Warn().Str("worker", node).Str("branch", tip.Branch).Str("commit", tip.OID).
				Str("reason", string(reason)).Str("code", CodeAuthority).
				Str("category", CategoryAuthority).Msg("stale or foreign receipt ignored")
			continue
		}
		c.recordOwnedRef(ctx, ownedRefStep{node: node, branch: offer.branch,
			oid: tip.OID, parent: tip.PreviousOID})
		c.Log.Debug().Str("run", c.Run).Str("task", task).Str("worker", node).
			Int("attempt", attempt).Str("phase", answered.phase).
			Bool("commandStarted", answered.isCommandStarted).
			Msg("the withdrawn attempt was acknowledged")
		return answered
	}
}

// readAcknowledgement verifies one acknowledgement and answers what it says,
// or the reason it is not this attempt's.
//
// It is held to everything a result is held to, plus the cancellation it
// answers: an acknowledgement of an earlier withdrawal of the same branch says
// nothing about the one this run is waiting on.
func (c *Coordinator) readAcknowledgement(ctx context.Context, node, task string, attempt int,
	offer taskOffer, tip ChainTip, withdrawn string) (cancellation, RejectReason) {
	document, err := c.mailboxes[node].Read(ctx, tip, c.Limits.MaxManifestBytes)
	if err != nil {
		if reason := RejectionReason(err); reason != "" {
			return cancellation{}, reason
		}
		return cancellation{}, ReasonUnreadable
	}
	var message Ack
	if err := json.Unmarshal(document, &message); err != nil {
		return cancellation{}, ReasonUnreadable
	}
	if reason := CheckHeader(message.Header,
		Binding{Node: node, Branch: offer.branch}, time.Now()); reason != "" {
		return cancellation{}, reason
	}
	if !IsTransitionLegal(tip.Previous, MessageAck, PartyWorker) ||
		tip.PreviousOID != withdrawn || message.Cancel != withdrawn ||
		message.Assignment != offer.offered || message.Kind != offer.kind ||
		message.Run != c.Run || message.Task != task ||
		message.Attempt != attempt || message.Generation != c.Generation ||
		message.PlanDigest != c.PlanDigest {
		return cancellation{}, ReasonReplay
	}
	return cancellation{isAcknowledged: true, phase: message.Phase,
		isCommandStarted: message.CommandStarted}, ""
}

// revokeAttempt deletes one attempt's coordination ref, which is the fence
// §28.6 provides for an attempt that holds no authorization.
//
// It is the one deletion this run makes before the end, and it is safe for
// exactly the reason the specification states: an attempt that was never
// authorized to publish and may not write a native ref can do nothing once its
// expected-previous-object-ID updates stop succeeding. Nothing consumes such an
// attempt's branch either, since no result of it was ever admitted, so no
// consumer can be left without bytes it was promised.
//
// A ref that could not be deleted is left owned, so the run's own close tries
// again and reports it retained if it still cannot: a fence that did not take
// is the one cleanup failure that is an error rather than untidiness.
func (c *Coordinator) revokeAttempt(ctx context.Context, node, task string, attempt int,
	branch, expectedOld string) bool {
	isRevoked, err := c.mailboxes[node].Withdraw(ctx, branch, expectedOld)
	if err != nil || !isRevoked {
		c.Log.Error().Err(err).Str("run", c.Run).Str("task", task).Str("worker", node).
			Int("attempt", attempt).Str("branch", branch).Str("code", CodeTransport).
			Str("category", CategoryTransportCleanup).
			Msg("the attempt could not be fenced by revoking its coordination ref")
		return false
	}
	c.forgetOwnedRef(node, branch)
	c.Log.Debug().Str("run", c.Run).Str("task", task).Str("worker", node).Int("attempt", attempt).
		Str("branch", branch).Msg("the attempt was fenced by revoking its coordination ref")
	return true
}

// settleAbandonedAttempt is what a compute attempt that stopped answering
// costs: its slot, its node, and a fence.
//
// The slot stays where it is and the node leaves the pool because the work may
// still be running there, and §28.2 is explicit that a timeout may not free
// capacity for something that could overlap it. The ref is revoked because
// that is what makes the statement safe rather than merely cautious: the
// attempt holds no publication authorization and may write no native ref, so
// once its ref is gone it can have no effect at all.
func (c *Coordinator) settleAbandonedAttempt(ctx context.Context, lease *Lease, task string,
	attempt int, offer taskOffer, tipOID string) error {
	lease.Leak(LeakTaskDeadline)
	// Detached, because the fence matters most when the run is ending, and
	// bounded by the cancel wait, because a mailbox that stopped answering
	// must not hold the run's own cleanup and its locks for ever.
	fencing, done := context.WithTimeout(context.WithoutCancel(ctx), c.Timeouts.Cancel)
	defer done()
	if !c.revokeAttempt(fencing, lease.Node, task, attempt, offer.branch, tipOID) {
		return c.refuseTask(task, lease.Node, attempt, fmt.Errorf(
			"the node did not report within %s: the coordination ref could not be revoked and is retained for investigation, and the node is not used again by this run",
			c.Timeouts.Task))
	}
	return c.refuseTask(task, lease.Node, attempt, fmt.Errorf(
		"the node did not report within %s: the attempt is fenced by revoking its coordination ref, and the node is not used again by this run",
		c.Timeouts.Task))
}

// settleInterruptedAttempt withdraws one attempt because the run itself is
// ending, and gives its slot back when the node says the work has stopped.
//
// The error is the context's, wrapped, because that is what the executor reads
// to tell an interrupted package from a failed one: a package whose remote task
// was cancelled is `cancelled` exactly as a local one is, with no failure
// hooks and no revert.
func (c *Coordinator) settleInterruptedAttempt(ctx context.Context, lease *Lease, task string,
	attempt int, kind string, offer taskOffer, tipOID string) error {
	settled := c.withdrawAttempt(ctx, lease.Node, task, attempt, kind, offer, tipOID)
	if settled.isAcknowledged {
		lease.Release()
	} else {
		lease.Leak(LeakUnacknowledgedCancel)
	}
	return fmt.Errorf("waiting for %s on %s: %w", task, lease.Node, ctx.Err())
}

// formatOrchestratorHeader is the header of everything this party writes onto
// an attempt's branch after the assignment itself.
func (c *Coordinator) formatOrchestratorHeader(kind, task string, attempt int,
	node, branch string) Header {
	return Header{
		Protocol: ProtocolVersion, Kind: kind, Run: c.Run,
		PlanDigest: c.PlanDigest, Task: task, Attempt: attempt,
		Generation: c.Generation, Node: node, Branch: branch,
		IssuedAt: time.Now().UTC().Format(time.RFC3339),
	}
}

// forgetOwnedRef drops one ref from the set this run closes at the end,
// because it is already gone.
func (c *Coordinator) forgetOwnedRef(node, branch string) {
	node = c.ownerNode(node, branch)
	c.mu.Lock()
	defer c.mu.Unlock()
	kept := make([]gitx.BranchLease, 0, len(c.owned[node]))
	for _, lease := range c.owned[node] {
		if lease.Branch == branch {
			continue
		}
		kept = append(kept, lease)
	}
	c.owned[node] = kept
}
