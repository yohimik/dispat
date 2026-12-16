// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

// One owner's publication lane, as a reader-writer lane (CCME §28.6).
//
// Every write a publication makes to the owner's shared checkout (the engine's
// installation of admitted output sets, the publication hooks, the records)
// takes the lane exclusively, and the span from a package's revalidation to
// the end of its publication command takes it shared. So an exclusive span
// overlaps nothing of the owner, shared spans overlap only each other, and no
// writer can come between a revalidation and the command it authorized:
// either the package entered shared and stayed, or it wrote first and then
// downgraded without letting go.
//
// Waiting writers are preferred: once a record or a hook waits, no new
// command starts. Among writers a waiting record goes first: a preparation
// that took the lane before it would downgrade and start a command, so the
// record would wait for a command that started after it asked. Every wait listens to its context and a cancelled wait leaves the
// lane exactly as it found it; nothing here starts a goroutine.

import (
	"context"
	"slices"
	"sync"

	"github.com/rs/zerolog"
)

const (
	ownerLaneNoReaders          = 0
	ownerLaneNoWaitingWriters   = 0
	ownerLaneNoWaitingRecords   = 0
	ownerLaneNoHolder           = ""
	ownerLaneModeLogKey         = "mode"
	ownerLaneHolderLogKey       = "holder"
	ownerLaneReadersLogKey      = "sharedHolders"
	ownerLaneAcquiredLogMessage = "owner lane acquired"
	ownerLaneReleasedLogMessage = "owner lane released"
	ownerLaneWaitLogMessage     = "publication waits for the owner lane"
	ownerLaneDowngradeMessage   = "owner lane downgraded to shared after the revalidation"
)

// laneMode is how a task holds its owner's lane.
type laneMode uint8

const (
	laneFree laneMode = iota
	laneShared
	laneExclusive
)

// laneWriter is why a task takes the lane exclusively: to prepare a
// publication, or to record one (and revert or run the hooks after its
// command).
type laneWriter uint8

const (
	lanePreparing laneWriter = iota
	laneRecording
)

func (m laneMode) String() string {
	switch m {
	case laneShared:
		return "shared"
	case laneExclusive:
		return "exclusive"
	default:
		return "free"
	}
}

// ownerLane is the lane of one owner. wake is closed and replaced on every
// change a waiter could be waiting for, which is what lets a wait also listen
// to its context; a sync.Cond could not.
type ownerLane struct {
	mu             sync.Mutex
	wake           chan struct{}
	readers        map[*laneHold]bool
	writer         *laneHold
	waitingWriters int
	// waitingRecords counts the waiting writers that record: a preparation
	// waits until none is left.
	waitingRecords int
}

func newOwnerLane() *ownerLane {
	return &ownerLane{wake: make(chan struct{}), readers: make(map[*laneHold]bool)}
}

// notifyLocked wakes every waiter to look again. Call with mu held.
func (l *ownerLane) notifyLocked() {
	close(l.wake)
	l.wake = make(chan struct{})
}

// isExclusiveFreeLocked reports whether a writer of kind writer may enter
// now: nobody holds the lane, and a preparation also finds no record waiting.
func (l *ownerLane) isExclusiveFreeLocked(writer laneWriter) bool {
	return l.writer == nil && len(l.readers) == ownerLaneNoReaders &&
		(writer == laneRecording || l.waitingRecords == ownerLaneNoWaitingRecords)
}

// countWaitingLocked adds delta to the waiting writers of kind writer. Call
// with mu held.
func (l *ownerLane) countWaitingLocked(writer laneWriter, delta int) {
	l.waitingWriters += delta
	if writer == laneRecording {
		l.waitingRecords += delta
	}
}

// isSharedFreeLocked reports whether a reader may enter now: no writer holds
// the lane and none waits for it.
func (l *ownerLane) isSharedFreeLocked() bool {
	return l.writer == nil && l.waitingWriters == ownerLaneNoWaitingWriters
}

// describeLocked names who holds the lane, for the line a waiter logs.
func (l *ownerLane) describeLocked() (string, int) {
	if l.writer != nil {
		return l.writer.pkg, len(l.readers)
	}
	return ownerLaneNoHolder, len(l.readers)
}

// lock takes the lane exclusively for h, a writer of kind writer.
func (l *ownerLane) lock(ctx context.Context, h *laneHold, writer laneWriter) error {
	l.mu.Lock()
	if l.isExclusiveFreeLocked(writer) {
		l.writer = h
		l.mu.Unlock()
		return nil
	}
	l.countWaitingLocked(writer, 1)
	holder, readers := l.describeLocked()
	h.log.Debug().Str(ownerLaneModeLogKey, laneExclusive.String()).Str(ownerLaneHolderLogKey, holder).
		Int(ownerLaneReadersLogKey, readers).Msg(ownerLaneWaitLogMessage)
	for !l.isExclusiveFreeLocked(writer) {
		wake := l.wake
		l.mu.Unlock()
		select {
		case <-ctx.Done():
			l.mu.Lock()
			l.countWaitingLocked(writer, -1)
			// Readers held back by this writer's preference, and preparations
			// held back by this record, may now enter.
			l.notifyLocked()
			l.mu.Unlock()
			return ctx.Err()
		case <-wake:
		}
		l.mu.Lock()
	}
	l.countWaitingLocked(writer, -1)
	l.writer = h
	l.mu.Unlock()
	return nil
}

// rlock takes the lane shared for h, behind any waiting writer.
func (l *ownerLane) rlock(ctx context.Context, h *laneHold) error {
	l.mu.Lock()
	if !l.isSharedFreeLocked() {
		holder, readers := l.describeLocked()
		h.log.Debug().Str(ownerLaneModeLogKey, laneShared.String()).Str(ownerLaneHolderLogKey, holder).
			Int(ownerLaneReadersLogKey, readers).Msg(ownerLaneWaitLogMessage)
	}
	for !l.isSharedFreeLocked() {
		wake := l.wake
		l.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-wake:
		}
		l.mu.Lock()
	}
	l.joinReadersLocked(h)
	l.mu.Unlock()
	return nil
}

// joinReadersLocked adds h to the shared holders and records, on both sides,
// that their shared spans overlapped. Call with mu held.
func (l *ownerLane) joinReadersLocked(h *laneHold) {
	for other := range l.readers {
		other.overlapped[h.pkg] = true
		h.overlapped[other.pkg] = true
	}
	l.readers[h] = true
}

// downgrade turns h's exclusive hold into a shared one without letting go,
// so no writer can enter between them.
func (l *ownerLane) downgrade(h *laneHold) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.writer = nil
	l.joinReadersLocked(h)
	l.notifyLocked()
}

// unlock ends h's exclusive hold.
func (l *ownerLane) unlock() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.writer = nil
	l.notifyLocked()
}

// runlock ends h's shared hold.
func (l *ownerLane) runlock(h *laneHold) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.readers, h)
	l.notifyLocked()
}

// OwnerLanes is one run's publication lanes, one per owner. A nil OwnerLanes
// is a run with no lanes, whose publications are ordered by graph edges.
type OwnerLanes struct {
	mu    sync.Mutex
	lanes map[string]*ownerLane
}

// NewOwnerLanes opens the lanes of one run.
func NewOwnerLanes() *OwnerLanes {
	return &OwnerLanes{lanes: make(map[string]*ownerLane)}
}

// open returns a free hold on the lane of owner for one package's task.
func (o *OwnerLanes) open(owner, pkg string, log zerolog.Logger) *laneHold {
	o.mu.Lock()
	defer o.mu.Unlock()
	lane := o.lanes[owner]
	if lane == nil {
		lane = newOwnerLane()
		o.lanes[owner] = lane
	}
	return &laneHold{lane: lane, pkg: pkg, log: log, overlapped: make(map[string]bool)}
}

// laneHold is one task's hold on its owner's lane. It is owned by the task's
// goroutine. Every method is nil-safe: a task with no lane holds nil.
type laneHold struct {
	lane *ownerLane
	pkg  string
	log  zerolog.Logger
	mode laneMode
	// overlapped names the packages whose shared spans overlapped one of
	// this hold's shared spans.
	overlapped map[string]bool
}

// exclusive holds the lane exclusively to prepare a publication.
func (h *laneHold) exclusive(ctx context.Context) error {
	return h.hold(ctx, lanePreparing)
}

// exclusiveForRecord holds the lane exclusively to record a publication, or
// to write after its command, ahead of any preparation that waits.
func (h *laneHold) exclusiveForRecord(ctx context.Context) error {
	return h.hold(ctx, laneRecording)
}

// hold holds the lane exclusively as a writer of kind writer. From shared it
// lets go first: an upgrade in place would deadlock two readers that both
// want it.
func (h *laneHold) hold(ctx context.Context, writer laneWriter) error {
	if h == nil || h.mode == laneExclusive {
		return nil
	}
	if h.mode == laneShared {
		h.lane.runlock(h)
		h.mode = laneFree
	}
	if err := h.lane.lock(ctx, h, writer); err != nil {
		return err
	}
	h.mode = laneExclusive
	h.log.Trace().Str(ownerLaneModeLogKey, h.mode.String()).Msg(ownerLaneAcquiredLogMessage)
	return nil
}

// shared holds the lane shared: from exclusive by a downgrade, from free
// behind any waiting writer.
func (h *laneHold) shared(ctx context.Context) error {
	if h == nil || h.mode == laneShared {
		return nil
	}
	if h.mode == laneExclusive {
		h.lane.downgrade(h)
		h.mode = laneShared
		h.log.Trace().Msg(ownerLaneDowngradeMessage)
		return nil
	}
	if err := h.lane.rlock(ctx, h); err != nil {
		return err
	}
	h.mode = laneShared
	h.log.Trace().Str(ownerLaneModeLogKey, h.mode.String()).Msg(ownerLaneAcquiredLogMessage)
	return nil
}

// release lets go of whatever the hold has. Safe to call more than once.
func (h *laneHold) release() {
	if h == nil || h.mode == laneFree {
		return
	}
	switch h.mode {
	case laneExclusive:
		h.lane.unlock()
	case laneShared:
		h.lane.runlock(h)
	}
	h.log.Trace().Str(ownerLaneModeLogKey, h.mode.String()).Msg(ownerLaneReleasedLogMessage)
	h.mode = laneFree
}

// overlappedPackages names, sorted, the packages whose publication commands
// overlapped this one's.
func (h *laneHold) overlappedPackages() []string {
	if h == nil {
		return nil
	}
	h.lane.mu.Lock()
	defer h.lane.mu.Unlock()
	names := make([]string, ownerLaneNoReaders, len(h.overlapped))
	for name := range h.overlapped {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
