// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/kit/pkg/logger"
)

// Phase A of a run's start (§28.2, §28.4): once the reservation roots
// written ahead are complete, the first node pushes the inert task refs and
// the participation slot roots while the probe replies are still awaited.
// None of them carries a frame: a task ref names its reservation root and a
// slot root names the bootstrap, and a node acts on neither before its
// participation notice. What decides membership and what carries commands,
// the signed roster, the graph root, the initialization-complete event and
// the notices, is written in phase B, after a passed preflight.
//
// Every ref is recorded as owned before its push, as graph initialization
// does, and the run is not marked initialized: a preflight refused after
// phase A landed closes through leased cleanup at the refs' exact OIDs. A
// stop prevents a later batch from starting and lets an in-flight batch
// finish within its own bound. The close reports refs whose outcome stays
// unknown because they can still land.
//
// Phase B batches the ledger and graph roots separately when phase A has
// already pushed the inert refs. The split adds up to one push, depending on
// how many inert refs fill the final batch. If phase A never starts pushing,
// graph initialization batches all refs together as before.
const (
	choreographyRefsAheadLogField                 = "refs"
	choreographyRefsAheadBranchesLogField         = "branches"
	choreographyRefsAheadPushedMessage            = "inert task refs and slot roots pushed while the probe replies are awaited"
	choreographyRefsAheadSkippedMessage           = "inert task refs are not pushed ahead: graph initialization pushes them"
	choreographyRefsAheadStoppedMessage           = "inert task refs are not pushed ahead: the run stopped before the push"
	choreographyRefsAheadFailedMessage            = "pushing the inert task refs ahead failed: the run is refused once preflight ends"
	choreographyRefsAheadStillPushingMessage      = "the close could not wait for the push of the inert task refs: its refs may remain"
	choreographyRefsAheadUsedMessage              = "graph initialization uses the inert task refs pushed ahead"
	choreographyRefsAheadMismatchErrorFormat      = "execution: the inert ref pushed ahead for %s differs from the one the fixed graph needs, and a pushed ref is never rewritten"
	choreographyRefsAheadMissingErrorFormat       = "execution: no inert ref was pushed ahead for %s, which the fixed graph needs, and the graph's refs are pushed once"
	choreographyRefsAheadCountErrorFormat         = "execution: %d inert task refs were pushed ahead and the fixed graph needs %d"
	choreographyRefsAheadSlotErrorFormat          = "execution: no slot root was pushed ahead for %s"
	choreographyRefsAheadSlotCountErrorFormat     = "execution: %d slot roots were pushed ahead and the join policy names %d nodes"
	choreographyRefsAheadUnsettledErrorFormat     = "execution: the inert task refs pushed while preflight was pending did not settle: %w"
	choreographyRefsAheadSlotCollisionErrorFormat = "execution: slot root %s of node %s collides with another ref pushed ahead"
	choreographyProbeRepliesMessage               = "probe replies awaited after the last probe was offered"
)

// choreographyRefsAhead is what phase A pushed. isAttempted is set before
// the push, so graph initialization knows refs may exist even when err tells
// it they did not settle; unsettled names the refs of a push whose outcome
// stayed unknown. Every field is read only after the writer has stopped.
type choreographyRefsAhead struct {
	isAttempted bool
	err         error
	unsettled   []string
	branches    map[string]string
	slots       map[string]dispatchSlot
}

// refsAheadTarget is what phase A writes against, read under the
// coordinator's lock when the writer starts.
type refsAheadTarget struct {
	mailbox      *GitMailbox
	endpoint     string
	local        string
	bootstrapOID string
	binding      ChoreographyRunBinding
	authorized   []ChoreographyAuthorizedNode
	// pushBound is how long phase A's push may take: the run's close bound.
	// A close that the caller bounds tighter than that (the app bounds its
	// close to two minutes) can end its wait first; it then names every ref
	// of the push still running as one it could not settle.
	pushBound time.Duration
}

// refsAheadContexts are phase A's two contexts: write for the objects in the
// first node's own store, which a stop cancels, and push for the push,
// which no stop reaches; the push takes its own bound from it.
type refsAheadContexts struct {
	write context.Context
	push  context.Context
}

// newRefsAheadTarget reads the run's identity for phase A. The caller holds
// c.mu.
func (c *Coordinator) newRefsAheadTarget() refsAheadTarget {
	return refsAheadTarget{mailbox: c.canonicalMailbox, endpoint: c.CanonicalEndpoint, local: c.Local.Name,
		bootstrapOID: c.BootstrapOID,
		binding: ChoreographyRunBinding{Run: c.Run, Generation: c.Generation,
			PlanDigest: c.PlanDigest, GraphDigest: c.GraphDigest},
		authorized: append([]ChoreographyAuthorizedNode(nil), c.JoinPolicy.Authorized...),
		pushBound:  c.resolveCloseBound()}
}

// pushRefsAhead is phase A. It pushes nothing unless every draft has its
// root, every authorized node gets its slot root and the endpoint is known;
// a failure before the push leaves graph initialization to push every ref,
// as it did before phase A existed.
func (c *Coordinator) pushRefsAhead(contexts refsAheadContexts, ahead *choreographyReservationsAhead,
	target refsAheadTarget) {
	if len(ahead.roots) != len(ahead.drafts) || target.endpoint == choreographyAheadMissingIdentity {
		if outputLog := executionLogger(c.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(choreographyRefsAheadSkippedMessage)
		}
		return
	}
	started := time.Now()
	batch := &endpointBatch{mailbox: target.mailbox, nodes: []string{target.local},
		refs:      make(map[string]string, len(ahead.roots)+len(target.authorized)),
		isStopped: ahead.hasStopped}
	branches := make(map[string]string, len(ahead.roots))
	for _, prepared := range ahead.roots {
		branches[prepared.reservation.Branch] = prepared.oid
		batch.refs[prepared.reservation.Branch] = prepared.oid
	}
	slots, err := c.prepareSlotRootsAhead(contexts.write, target, batch)
	if err != nil {
		if outputLog := executionLogger(c.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(choreographyRefsAheadSkippedMessage,
				logger.Err(err))
		}
		return
	}
	if !ahead.beginPush(slices.Sorted(maps.Keys(batch.refs))) {
		if outputLog := executionLogger(c.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(choreographyRefsAheadStoppedMessage)
		}
		return
	}
	refs := &choreographyRefsAhead{isAttempted: true}
	ahead.refs = refs
	pushCtx, cancel := context.WithTimeout(contexts.push, target.pushBound)
	defer cancel()
	if err := c.createInitialRefs(pushCtx, target.endpoint, batch); err != nil {
		refs.err = err
		if errors.Is(err, errInitialRefsStopped) {
			if outputLog := executionLogger(c.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
				outputLog.Debug(choreographyRefsAheadStoppedMessage)
			}
			return
		}
		refs.unsettled = resolveUnsettledRefs(err)
		if outputLog := executionLogger(c.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
			outputLog.Warn(choreographyRefsAheadFailedMessage,
				logger.Err(err),
				logger.Strs(choreographyRefsAheadBranchesLogField, refs.unsettled))
		}
		return
	}
	refs.branches, refs.slots = branches, slots
	if outputLog := executionLogger(c.Log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
		outputLog.Trace(choreographyRefsAheadPushedMessage,
			logger.Int(choreographyRefsAheadLogField, len(batch.refs)),
			logger.Duration(ChoreographyTookLogField, time.Since(started)))
	}
}

// resolveUnsettledRefs names the refs of the push that failed where its
// outcome stays unknown, and none where the remote refused it: an atomic
// push it refused applied nothing and never will.
func resolveUnsettledRefs(err error) []string {
	var failed *initialRefsError
	if !errors.As(err, &failed) || errors.Is(err, gitx.ErrRemoteRefused) || errors.Is(err, gitx.ErrLeaseRejected) {
		return nil
	}
	unsettled := make([]string, 0, len(failed.refs))
	for _, ref := range failed.refs {
		unsettled = append(unsettled, ref.Branch)
	}
	return unsettled
}

// noteRefsAheadOutcome keeps, for the close, the refs of a push of phase A
// whose outcome stayed unknown. The writer has stopped.
func (c *Coordinator) noteRefsAheadOutcome(ahead *choreographyReservationsAhead) {
	if ahead.refs == nil {
		return
	}
	c.noteUnsettledRefsAhead(ahead.refs.unsettled)
}

// noteUnsettledRefsAhead adds refs the close cannot settle.
func (c *Coordinator) noteUnsettledRefsAhead(branches []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.refsAheadUnsettled = append(c.refsAheadUnsettled, branches...)
}

// prepareSlotRootsAhead writes one inert slot root per authorized node into
// the first node's store and adds it to batch.
func (c *Coordinator) prepareSlotRootsAhead(ctx context.Context, target refsAheadTarget,
	batch *endpointBatch) (map[string]dispatchSlot, error) {
	slots := make(map[string]dispatchSlot, len(target.authorized))
	for _, authorized := range target.authorized {
		slot, err := PrepareChoreographySlotRoot(ctx, ChoreographySlotRootOptions{
			Mailbox: target.mailbox, Binding: target.binding, BootstrapOID: target.bootstrapOID,
			Node: authorized.Name, Index: choreographyParticipationSlotIndex,
		})
		if err != nil {
			return nil, err
		}
		if batch.refs[slot.branch] != choreographyAheadMissingIdentity {
			return nil, fmt.Errorf(choreographyRefsAheadSlotCollisionErrorFormat, slot.branch, authorized.Name)
		}
		batch.refs[slot.branch] = slot.oid
		slots[authorized.Name] = slot
	}
	return slots, nil
}

// refsAheadUse is phase B's check of what phase A pushed: every command
// task's ref must be the one the fixed graph needs, byte for byte apart from
// the root's time of issue, and every authorized node must have its slot
// root. A pushed ref is never rewritten, so any difference refuses the run
// before the roster, the graph root or a notice is written.
type refsAheadUse struct {
	refs    *choreographyRefsAhead
	matched int
}

// isPushed reports whether phase A pushed, and refuses a run whose push did
// not settle.
func (u *refsAheadUse) isPushed() (bool, error) {
	if u.refs == nil || !u.refs.isAttempted {
		return false, nil
	}
	if u.refs.err != nil {
		return true, fmt.Errorf(choreographyRefsAheadUnsettledErrorFormat, u.refs.err)
	}
	return true, nil
}

// match checks one command task's ref against the root the fixed graph
// needs, as ahead found it: oid is empty where no root written ahead is that
// root.
func (u *refsAheadUse) match(task, branch, oid string) error {
	pushed, isPushed := u.refs.branches[branch]
	if !isPushed {
		return fmt.Errorf(choreographyRefsAheadMissingErrorFormat, task)
	}
	if pushed != oid {
		return fmt.Errorf(choreographyRefsAheadMismatchErrorFormat, task)
	}
	u.matched++
	return nil
}

// complete refuses a fixed graph that needs fewer command tasks than phase
// A pushed, and answers the slot roots of the authorized nodes.
func (u *refsAheadUse) complete(authorized []ChoreographyAuthorizedNode) (*reservationState, error) {
	if u.matched != len(u.refs.branches) {
		return nil, fmt.Errorf(choreographyRefsAheadCountErrorFormat, len(u.refs.branches), u.matched)
	}
	if len(u.refs.slots) != len(authorized) {
		return nil, fmt.Errorf(choreographyRefsAheadSlotCountErrorFormat, len(u.refs.slots), len(authorized))
	}
	slots := &reservationState{free: make(map[string][]*dispatchSlot, len(authorized))}
	for _, node := range authorized {
		slot, isPushed := u.refs.slots[node.Name]
		if !isPushed {
			return nil, fmt.Errorf(choreographyRefsAheadSlotErrorFormat, node.Name)
		}
		slots.free[node.Name] = []*dispatchSlot{&slot}
	}
	return slots, nil
}

// traceProbeReplies says how long the replies took after the last probe was
// offered: phase A runs in that window, and must not lengthen it.
func (c *Coordinator) traceProbeReplies(offeredAt time.Time) {
	if outputLog := executionLogger(c.Log, logger.LevelTrace); !offeredAt.IsZero() && outputLog.IsEnabled(logger.LevelTrace) {
		outputLog.Trace(choreographyProbeRepliesMessage, logger.Duration(ChoreographyTookLogField, time.Since(offeredAt)))
	}
}
