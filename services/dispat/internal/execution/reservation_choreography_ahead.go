// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"github.com/yohimik/kit/pkg/logger"
)

// A command task's reservation root names the run, its plan and generation,
// the task, its kind, its attempt bound and the retained bootstrap. None of
// these depends on which nodes answer the probe, so the first node can write
// the roots while it waits for the replies, instead of after them.
//
// The roots are objects in the first node's own store. Once every root is
// written, phase A pushes the inert task refs that name them and the slot
// roots (reservation_choreography_refs_ahead.go). Graph initialization still
// builds every root it needs, and uses a root written ahead only when it is
// byte for byte that root apart from its time of issue. Where phase A did not
// push, a task the fixed graph does not have, or has with another kind or
// bound, gets its root written there as before; where it pushed, any such
// difference refuses the run, since a pushed ref is never rewritten.
const (
	choreographyAheadLogField          = "roots"
	choreographyAheadWrittenMessage    = "reservation roots written while the probe replies are awaited"
	choreographyAheadStoppedMessage    = "writing reservation roots ahead stopped: graph initialization writes them"
	choreographyAheadUsedMessage       = "graph initialization uses the reservation roots written ahead"
	choreographyAheadMissedMessage     = "a reservation root written ahead differs from the fixed graph's: it is written again"
	choreographyAheadRefusedMessage    = "a reservation root written ahead differs from the fixed graph's, and its ref was pushed ahead: the run is refused"
	choreographyAheadDiscardedMessage  = "reservation roots written ahead are discarded: they were never referenced"
	choreographyAheadWaitingMessage    = "waiting for the push of the inert task refs that has started to end before the run stops"
	choreographyAheadRefsLogField      = "refs"
	choreographyAheadNoRootsCount      = 0
	choreographyAheadMissingIdentity   = ""
	choreographyAheadInitialRootsCount = 0
)

// ChoreographyReservationDraft is one command task whose reservation root can
// be written before the roster is known.
type ChoreographyReservationDraft struct {
	Task        string
	Kind        string
	MaxAttempts int
}

// choreographyReservationsAhead is one writer of reservation roots ahead of
// graph initialization. done closes when it has stopped; roots and refs are
// read only after that.
//
// cancel stops the roots and the slot roots written into the first node's
// own store. It never reaches a push of phase A: a push that has started
// runs to its end on a bound of its own, because a remote that received it
// can apply it after a client that gave up, and only a push that ended has
// an outcome the close can settle.
type choreographyReservationsAhead struct {
	drafts []ChoreographyReservationDraft
	cancel context.CancelFunc
	done   chan struct{}
	roots  map[string]preparedChoreographyReservation
	// refs is what phase A pushed, nil where it did not start.
	refs *choreographyRefsAhead
	// mu guards isStopped and pending, which the writer and the party that
	// stops it share.
	mu        sync.Mutex
	isStopped bool
	// pending names every ref of a push that has started, for a close whose
	// bound runs out before that push ends.
	pending []string
}

// stop keeps a push that has not started from starting, and stops the
// writing into the first node's own store.
func (a *choreographyReservationsAhead) stop() {
	a.mu.Lock()
	a.isStopped = true
	a.mu.Unlock()
	a.cancel()
}

// beginPush answers whether phase A may push the refs named, and names them
// as pending: once it answers true, the push is never stopped.
func (a *choreographyReservationsAhead) beginPush(branches []string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.isStopped {
		return false
	}
	a.pending = branches
	return true
}

// hasStopped reports whether the writer was told to stop: phase A asks it
// between its atomic pushes.
func (a *choreographyReservationsAhead) hasStopped() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.isStopped
}

// noteWaiting says once, at info, that a refusal, an interrupt or a close
// waits for a push of phase A that has started, which can take up to the
// push's bound on a mailbox that hangs.
func (c *Coordinator) noteWaiting(ahead *choreographyReservationsAhead) {
	select {
	case <-ahead.done:
		return
	default:
	}
	if pending := ahead.pendingBranches(); len(pending) > choreographyAheadNoRootsCount {
		if outputLog := executionLogger(c.Log, logger.LevelInfo); outputLog.IsEnabled(logger.LevelInfo) {
			outputLog.Info(choreographyAheadWaitingMessage,
				logger.Int(choreographyAheadRefsLogField, len(pending)))
		}
	}
}

// pendingBranches names the refs of a push that started.
func (a *choreographyReservationsAhead) pendingBranches() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.pending...)
}

// takenReservationsAhead is what graph initialization takes from the writer.
type takenReservationsAhead struct {
	roots map[string]preparedChoreographyReservation
	refs  *choreographyRefsAhead
}

type preparedChoreographyReservation struct {
	reservation Reservation
	oid         string
}

// ReserveChoreographyTasksAhead names the command tasks whose reservation
// roots Preflight writes after every probe offer succeeds or fails. Call it
// before Preflight so root preparation can overlap the reply wait.
func (c *Coordinator) ReserveChoreographyTasksAhead(drafts []ChoreographyReservationDraft) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(drafts) == choreographyAheadNoRootsCount || c.reservationsAhead != nil {
		return
	}
	c.reservationsAhead = &choreographyReservationsAhead{drafts: append([]ChoreographyReservationDraft(nil), drafts...)}
}

// startReservationsAhead starts the writer after each probe offer finishes
// or fails, so local root preparation can overlap the remaining reply wait.
func (c *Coordinator) startReservationsAhead(ctx context.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ahead := c.reservationsAhead
	if ahead == nil || ahead.done != nil || c.canonicalMailbox == nil ||
		c.BootstrapOID == choreographyAheadMissingIdentity {
		return
	}
	writeCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	ahead.cancel, ahead.done = cancel, make(chan struct{})
	ahead.roots = make(map[string]preparedChoreographyReservation, len(ahead.drafts))
	mailbox, bootstrapOID := c.canonicalMailbox, c.BootstrapOID
	target := c.newRefsAheadTarget()
	pushCtx := context.WithoutCancel(ctx)
	go func() {
		defer close(ahead.done)
		started := time.Now()
		for _, draft := range ahead.drafts {
			reservation := c.newChoreographyReservation(draft, bootstrapOID)
			oid, err := mailbox.PrepareChoreographyReservation(writeCtx, reservation)
			if err != nil {
				if outputLog := executionLogger(c.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
					outputLog.Debug(choreographyAheadStoppedMessage,
						logger.Err(err),
						logger.Str(ChoreographyTaskLogField, draft.Task))
				}
				return
			}
			ahead.roots[draft.Task] = preparedChoreographyReservation{reservation: *reservation, oid: oid}
		}
		if outputLog := executionLogger(c.Log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
			outputLog.Trace(choreographyAheadWrittenMessage,
				logger.Int(choreographyAheadLogField, len(ahead.roots)),
				logger.Duration(ChoreographyTookLogField, time.Since(started)))
		}
		c.pushRefsAhead(refsAheadContexts{write: writeCtx, push: pushCtx}, ahead, target)
	}()
}

// takeReservationsAhead waits for the writer and answers its roots by task
// and what phase A pushed. Graph initialization takes them once; a later
// call answers none. An interrupt while it waits stops the writer and waits
// for it to end, a push already started included, and answers the
// interrupt: nothing is left running, and what phase A pushed stays owned
// for the close.
func (c *Coordinator) takeReservationsAhead(ctx context.Context) (takenReservationsAhead, error) {
	c.mu.Lock()
	ahead := c.reservationsAhead
	c.reservationsAhead = nil
	c.mu.Unlock()
	if ahead == nil || ahead.done == nil {
		return takenReservationsAhead{}, nil
	}
	select {
	case <-ahead.done:
		ahead.cancel()
		c.noteRefsAheadOutcome(ahead)
		return takenReservationsAhead{roots: ahead.roots, refs: ahead.refs}, nil
	case <-ctx.Done():
		ahead.stop()
		c.noteWaiting(ahead)
		<-ahead.done
		c.noteRefsAheadOutcome(ahead)
		return takenReservationsAhead{}, ctx.Err()
	}
}

// discardReservationsAhead stops the writer and waits for it, a push already
// started included, so nothing is written after a refused preflight or a
// closed run and every push has its outcome. The roots stay unreferenced in
// the first node's own store; the refs phase A pushed stay owned, and the
// close deletes them at their exact OIDs. A wait that ctx ends first names
// every ref of the push still running as one the close cannot settle.
func (c *Coordinator) discardReservationsAhead(ctx context.Context) {
	c.mu.Lock()
	ahead := c.reservationsAhead
	c.reservationsAhead = nil
	c.mu.Unlock()
	if ahead == nil || ahead.done == nil {
		return
	}
	ahead.stop()
	c.noteWaiting(ahead)
	select {
	case <-ahead.done:
	case <-ctx.Done():
		c.noteUnsettledRefsAhead(ahead.pendingBranches())
		if outputLog := executionLogger(c.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
			outputLog.Warn(choreographyRefsAheadStillPushingMessage,
				logger.Err(ctx.Err()),
				logger.Strs(choreographyRefsAheadBranchesLogField, ahead.pendingBranches()))
		}
		return
	}
	c.noteRefsAheadOutcome(ahead)
	if outputLog := executionLogger(c.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(choreographyAheadDiscardedMessage,
			logger.Int(choreographyAheadLogField, len(ahead.roots)))
	}
}

// newChoreographyReservation is the reservation root of one command task,
// the same whether it is written ahead or in graph initialization.
func (c *Coordinator) newChoreographyReservation(draft ChoreographyReservationDraft, bootstrapOID string) *Reservation {
	branch := FormatChoreographyTaskBranch(c.Run, draft.Task)
	return &Reservation{Header: Header{
		Protocol: ChoreographyProtocolVersion, Kind: draft.Kind, Run: c.Run,
		PlanDigest: c.PlanDigest, Task: draft.Task, Attempt: choreographyInitFirstAttempt,
		Generation: c.Generation, Branch: branch,
		IssuedAt: time.Now().UTC().Format(time.RFC3339),
	}, BootstrapOID: bootstrapOID, MaxAttempts: draft.MaxAttempts}
}

// reservationsAheadUse is graph initialization's use of the roots written
// ahead, and how many it took. isPushedAhead says phase A pushed refs naming
// them, so a root that differs refuses the run instead of being written
// again.
type reservationsAheadUse struct {
	roots         map[string]preparedChoreographyReservation
	log           zerolog.Logger
	used          int
	isPushedAhead bool
}

// find answers the root written ahead for this exact reservation. Only the
// time of issue may differ: it is the writer's clock, and it bounds replay
// and nothing else.
func (u *reservationsAheadUse) find(reservation *Reservation) (string, bool) {
	prepared, isPrepared := u.roots[reservation.Task]
	if !isPrepared {
		return choreographyAheadMissingIdentity, false
	}
	candidate := *reservation
	candidate.IssuedAt = prepared.reservation.IssuedAt
	if candidate != prepared.reservation {
		message := choreographyAheadMissedMessage
		if u.isPushedAhead {
			message = choreographyAheadRefusedMessage
		}
		if outputLog := executionLogger(u.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(message,
				logger.Str(ChoreographyTaskLogField, reservation.Task))
		}
		return choreographyAheadMissingIdentity, false
	}
	u.used++
	return prepared.oid, true
}

// report says how many roots written ahead graph initialization used.
func (u *reservationsAheadUse) report() {
	if u.used == choreographyAheadInitialRootsCount {
		return
	}
	if outputLog := executionLogger(u.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(choreographyAheadUsedMessage,
			logger.Int(choreographyAheadLogField, u.used))
	}
}
