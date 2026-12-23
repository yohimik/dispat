// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"time"

	"github.com/rs/zerolog"
)

// A command task's reservation root names the run, its plan and generation,
// the task, its kind, its attempt bound and the retained bootstrap. None of
// these depends on which nodes answer the probe, so the first node can write
// the roots while it waits for the replies, instead of after them.
//
// What is written ahead is objects in the first node's own store and nothing
// else: no ref is created and nothing is copied to the canonical mailbox, so
// no reader can see them. Graph initialization still builds every root it
// needs, and uses a root written ahead only when it is byte for byte that
// root apart from its time of issue. A task the fixed graph does not have,
// or has with another kind or bound, gets its root written there as before.
const (
	choreographyAheadLogField          = "roots"
	choreographyAheadTookLogField      = "took"
	choreographyAheadTaskLogField      = "task"
	choreographyAheadWrittenMessage    = "reservation roots written while the probe replies are awaited"
	choreographyAheadStoppedMessage    = "writing reservation roots ahead stopped: graph initialization writes them"
	choreographyAheadUsedMessage       = "graph initialization uses the reservation roots written ahead"
	choreographyAheadMissedMessage     = "a reservation root written ahead differs from the fixed graph's: it is written again"
	choreographyAheadDiscardedMessage  = "reservation roots written ahead are discarded: they were never referenced"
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
// graph initialization. done closes when it has stopped; roots is read only
// after that.
type choreographyReservationsAhead struct {
	drafts []ChoreographyReservationDraft
	cancel context.CancelFunc
	done   chan struct{}
	roots  map[string]preparedChoreographyReservation
}

type preparedChoreographyReservation struct {
	reservation Reservation
	oid         string
}

// ReserveChoreographyTasksAhead names the command tasks whose reservation
// roots Preflight writes once its last probe is offered. It must be called
// before Preflight; a run that never calls it writes every root in graph
// initialization.
func (c *Coordinator) ReserveChoreographyTasksAhead(drafts []ChoreographyReservationDraft) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(drafts) == choreographyAheadNoRootsCount || c.reservationsAhead != nil {
		return
	}
	c.reservationsAhead = &choreographyReservationsAhead{drafts: append([]ChoreographyReservationDraft(nil), drafts...)}
}

// startReservationsAhead starts the writer once every probe has been offered,
// so the roots never compete with the probes the nodes wait for.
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
	go func() {
		defer close(ahead.done)
		started := time.Now()
		for _, draft := range ahead.drafts {
			reservation := c.newChoreographyReservation(draft, bootstrapOID)
			oid, err := mailbox.PrepareChoreographyReservation(writeCtx, reservation)
			if err != nil {
				c.Log.Debug().Err(err).Str(choreographyAheadTaskLogField, draft.Task).Msg(choreographyAheadStoppedMessage)
				return
			}
			ahead.roots[draft.Task] = preparedChoreographyReservation{reservation: *reservation, oid: oid}
		}
		c.Log.Trace().Int(choreographyAheadLogField, len(ahead.roots)).
			Dur(choreographyAheadTookLogField, time.Since(started)).Msg(choreographyAheadWrittenMessage)
	}()
}

// takeReservationsAhead waits for the writer and answers its roots by task.
// Graph initialization takes them once; a later call answers none. An
// interrupt while it waits stops the writer, waits for it to end, and
// answers the interrupt: nothing is left running.
func (c *Coordinator) takeReservationsAhead(ctx context.Context) (map[string]preparedChoreographyReservation, error) {
	c.mu.Lock()
	ahead := c.reservationsAhead
	c.reservationsAhead = nil
	c.mu.Unlock()
	if ahead == nil || ahead.done == nil {
		return nil, nil
	}
	select {
	case <-ahead.done:
		ahead.cancel()
		return ahead.roots, nil
	case <-ctx.Done():
		ahead.cancel()
		<-ahead.done
		return nil, ctx.Err()
	}
}

// discardReservationsAhead stops the writer and waits for it, so nothing is
// written after a refused preflight or a closed run. What it wrote stays
// unreferenced in the first node's own store.
func (c *Coordinator) discardReservationsAhead() {
	c.mu.Lock()
	ahead := c.reservationsAhead
	c.reservationsAhead = nil
	c.mu.Unlock()
	if ahead == nil || ahead.done == nil {
		return
	}
	ahead.cancel()
	<-ahead.done
	c.Log.Debug().Int(choreographyAheadLogField, len(ahead.roots)).Msg(choreographyAheadDiscardedMessage)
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
// ahead, and how many it took.
type reservationsAheadUse struct {
	roots map[string]preparedChoreographyReservation
	log   zerolog.Logger
	used  int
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
		u.log.Debug().Str(choreographyAheadTaskLogField, reservation.Task).Msg(choreographyAheadMissedMessage)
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
	u.log.Debug().Int(choreographyAheadLogField, u.used).Msg(choreographyAheadUsedMessage)
}
