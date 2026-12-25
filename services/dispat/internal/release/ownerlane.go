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
// command starts. A freed lane is handed to the next writer in a fixed order
// (see laneWriter), so a revalidation after a command reads the checkout
// before any record or hook of the owner writes it, and a waiting record goes
// before a preparation. No command starts while a shared holder revalidates,
// so each revalidation knows which commands run beside it. Every wait listens to its
// context and a cancelled wait leaves the lane exactly as it found it;
// nothing here starts a goroutine.

import (
	"context"
	"slices"
	"sync"

	"github.com/yohimik/kit/pkg/logger"
)

const (
	ownerLaneNoReaders          = 0
	ownerLaneNoWaitingWriters   = 0
	ownerLaneFirstWaiter        = 0
	ownerLaneNoChecks           = 0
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

// laneWriter is why a task takes the lane exclusively. The order is the
// order in which waiting writers are granted the lane: a revalidation after a
// command first, so it reads the checkout as the commands that overlapped it
// left it, before any record or hook writes; then a record, since a
// preparation that took the lane before it would downgrade and start a
// command the record would have to wait for; then a preparation.
type laneWriter uint8

const (
	laneRechecking laneWriter = iota
	laneRecording
	lanePreparing
)

// precedes reports whether a waiting writer of kind w is granted the lane
// before one of kind other.
func (w laneWriter) precedes(other laneWriter) bool {
	return w < other
}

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

// laneWaiter is one writer waiting for the lane.
type laneWaiter struct {
	hold   *laneHold
	writer laneWriter
}

// ownerLane is the lane of one owner. wake is closed and replaced on every
// change a waiter could be waiting for, which is what lets a wait also listen
// to its context; a sync.Cond could not. The lane is handed to the next
// writer by whoever frees it, in the order of laneWriter and then of arrival,
// so which writer goes next never depends on which goroutine wakes first.
type ownerLane struct {
	mu      sync.Mutex
	wake    chan struct{}
	readers map[*laneHold]bool
	// commanding are the shared holders whose publication command has
	// started: what their commands write in their own folders is theirs.
	commanding map[*laneHold]bool
	// checking are the shared holders whose revalidation runs. No command
	// starts meanwhile, so the commands running while a revalidation reads
	// are known.
	checking map[*laneHold]bool
	writer   *laneHold
	waiting  []laneWaiter
}

func newOwnerLane() *ownerLane {
	return &ownerLane{wake: make(chan struct{}), readers: make(map[*laneHold]bool),
		commanding: make(map[*laneHold]bool), checking: make(map[*laneHold]bool)}
}

// notifyLocked wakes every waiter to look again. Call with mu held.
func (l *ownerLane) notifyLocked() {
	close(l.wake)
	l.wake = make(chan struct{})
}

// grantLocked hands a free lane to the first waiting writer of the kind that
// goes first. Call with mu held.
func (l *ownerLane) grantLocked() {
	if l.writer != nil || len(l.readers) != ownerLaneNoReaders || len(l.waiting) == ownerLaneNoWaitingWriters {
		return
	}
	next := ownerLaneFirstWaiter
	for index, waiter := range l.waiting {
		if waiter.writer.precedes(l.waiting[next].writer) {
			next = index
		}
	}
	l.writer = l.waiting[next].hold
	l.waiting = slices.Delete(l.waiting, next, next+1)
	l.notifyLocked()
}

// isSharedFreeLocked reports whether a reader may enter now: no writer holds
// the lane and none waits for it.
func (l *ownerLane) isSharedFreeLocked() bool {
	return l.writer == nil && len(l.waiting) == ownerLaneNoWaitingWriters
}

// describeLocked names who holds the lane, for the line a waiter logs.
func (l *ownerLane) describeLocked() (string, int) {
	if l.writer != nil {
		return l.writer.pkg, len(l.readers)
	}
	return ownerLaneNoHolder, len(l.readers)
}

// leaveSharedLocked ends h's shared hold. Call with mu held.
func (l *ownerLane) leaveSharedLocked(h *laneHold) {
	delete(l.readers, h)
	delete(l.commanding, h)
	delete(l.checking, h)
}

// lock takes the lane exclusively for h, a writer of kind writer. With
// isLeavingShared, h's shared hold ends in the same step in which h starts to
// wait, so no writer that asked later can come between the two.
func (l *ownerLane) lock(ctx context.Context, h *laneHold, writer laneWriter, isLeavingShared bool) error {
	l.mu.Lock()
	if isLeavingShared {
		l.leaveSharedLocked(h)
		l.notifyLocked()
	}
	return l.enqueueLocked(ctx, h, writer)
}

// lockAfterCommand ends h's shared hold once its command ended and, in the
// same step, starts to wait for the lane exclusively: to revalidate first
// where isRechecking and some command overlapped h's, else to record. It
// names, sorted, the packages whose commands overlapped h's.
func (l *ownerLane) lockAfterCommand(ctx context.Context, h *laneHold, isRechecking bool) ([]string, error) {
	l.mu.Lock()
	overlapped := l.overlappedLocked(h)
	writer := laneRecording
	if isRechecking && len(overlapped) != executorLaneNoOverlap {
		writer = laneRechecking
	}
	l.leaveSharedLocked(h)
	l.notifyLocked()
	return overlapped, l.enqueueLocked(ctx, h, writer)
}

// enqueueLocked queues h as a writer of kind writer and waits until the lane
// is handed to it. Call with mu held; it returns with mu released.
func (l *ownerLane) enqueueLocked(ctx context.Context, h *laneHold, writer laneWriter) error {
	l.waiting = append(l.waiting, laneWaiter{hold: h, writer: writer})
	l.grantLocked()
	if l.writer != h {
		holder, readers := l.describeLocked()
		if h.log.IsEnabled(logger.LevelDebug) {
			h.log.Debug(ownerLaneWaitLogMessage, logger.Str(ownerLaneModeLogKey, laneExclusive.String()),
				logger.Str(ownerLaneHolderLogKey, holder), logger.Int(ownerLaneReadersLogKey, readers))
		}
	}
	for l.writer != h {
		wake := l.wake
		l.mu.Unlock()
		select {
		case <-ctx.Done():
			return l.abandon(ctx, h)
		case <-wake:
		}
		l.mu.Lock()
	}
	l.mu.Unlock()
	return nil
}

// abandon ends h's wait for the lane after its context ended. A lane already
// handed to h is kept: the caller holds it and releases it as usual.
func (l *ownerLane) abandon(ctx context.Context, h *laneHold) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.writer == h {
		return nil
	}
	l.waiting = slices.DeleteFunc(l.waiting, func(waiter laneWaiter) bool { return waiter.hold == h })
	// Readers held back by this writer's preference may now enter.
	l.grantLocked()
	l.notifyLocked()
	return ctx.Err()
}

// rlock takes the lane shared for h, behind any waiting writer.
func (l *ownerLane) rlock(ctx context.Context, h *laneHold) error {
	l.mu.Lock()
	if !l.isSharedFreeLocked() {
		holder, readers := l.describeLocked()
		if h.log.IsEnabled(logger.LevelDebug) {
			h.log.Debug(ownerLaneWaitLogMessage, logger.Str(ownerLaneModeLogKey, laneShared.String()),
				logger.Str(ownerLaneHolderLogKey, holder), logger.Int(ownerLaneReadersLogKey, readers))
		}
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
	l.grantLocked()
	l.notifyLocked()
}

// runlock ends h's shared hold.
func (l *ownerLane) runlock(h *laneHold) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.leaveSharedLocked(h)
	l.grantLocked()
	l.notifyLocked()
}

// beginCheck records that h revalidates and names, sorted, the packages
// whose commands run meanwhile. No command starts until h's revalidation
// ends, so that list stays true while it reads.
func (l *ownerLane) beginCheck(h *laneHold) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.checking[h] = true
	names := make([]string, ownerLaneNoReaders, len(l.commanding))
	for other := range l.commanding {
		names = append(names, other.pkg)
	}
	slices.Sort(names)
	return names
}

// startCommand ends h's revalidation and waits until no other shared holder
// revalidates before it records that h's command starts.
func (l *ownerLane) startCommand(ctx context.Context, h *laneHold) error {
	l.mu.Lock()
	delete(l.checking, h)
	l.notifyLocked()
	for len(l.checking) != ownerLaneNoChecks {
		wake := l.wake
		l.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-wake:
		}
		l.mu.Lock()
	}
	defer l.mu.Unlock()
	l.commanding[h] = true
	return nil
}

// overlappedLocked names, sorted, the packages whose shared spans overlapped
// h's. Call with mu held.
func (l *ownerLane) overlappedLocked(h *laneHold) []string {
	names := make([]string, ownerLaneNoReaders, len(h.overlapped))
	for name := range h.overlapped {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// yieldToRechecks lets go of h's exclusive hold when another revalidation
// waits, so that one also reads the checkout before h writes, and waits for
// the lane again to record. It keeps the lane where none waits.
func (l *ownerLane) yieldToRechecks(ctx context.Context, h *laneHold) error {
	l.mu.Lock()
	isRecheckWaiting := slices.ContainsFunc(l.waiting,
		func(waiter laneWaiter) bool { return waiter.writer == laneRechecking })
	if !isRecheckWaiting {
		l.mu.Unlock()
		return nil
	}
	l.writer = nil
	l.grantLocked()
	l.mu.Unlock()
	return l.lock(ctx, h, laneRecording, false)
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
func (o *OwnerLanes) open(owner, pkg string, log *logger.Logger) *laneHold {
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
	log  *logger.Logger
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
// lets go first, in the same step in which it starts to wait: an upgrade in
// place would deadlock two readers that both want it.
func (h *laneHold) hold(ctx context.Context, writer laneWriter) error {
	if h == nil || h.mode == laneExclusive {
		return nil
	}
	isLeavingShared := h.mode == laneShared
	h.mode = laneFree
	if err := h.lane.lock(ctx, h, writer, isLeavingShared); err != nil {
		return err
	}
	h.mode = laneExclusive
	if h.log.IsEnabled(logger.LevelTrace) {
		h.log.Trace(ownerLaneAcquiredLogMessage, logger.Str(ownerLaneModeLogKey, h.mode.String()))
	}
	return nil
}

// retakeAfterCommand holds the lane exclusively again once this hold's
// command ended, and names the packages whose commands overlapped it. Where
// isRechecking and some did, it is handed the lane before any record or
// preparation that waits, so a revalidation reads the checkout as those
// commands left it. From any mode but shared it is hold.
func (h *laneHold) retakeAfterCommand(ctx context.Context, isRechecking bool) ([]string, error) {
	if h == nil {
		return nil, nil
	}
	if h.mode != laneShared {
		return h.overlappedPackages(), h.hold(ctx, laneRecording)
	}
	h.mode = laneFree
	overlapped, err := h.lane.lockAfterCommand(ctx, h, isRechecking)
	if err != nil {
		return overlapped, err
	}
	h.mode = laneExclusive
	if h.log.IsEnabled(logger.LevelTrace) {
		h.log.Trace(ownerLaneAcquiredLogMessage, logger.Str(ownerLaneModeLogKey, h.mode.String()))
	}
	return overlapped, nil
}

// yieldToRechecks lets another waiting revalidation read the checkout before
// this hold writes, and holds the lane again to record.
func (h *laneHold) yieldToRechecks(ctx context.Context) error {
	if h == nil || h.mode != laneExclusive {
		return nil
	}
	if err := h.lane.yieldToRechecks(ctx, h); err != nil {
		h.mode = laneFree
		return err
	}
	return nil
}

// beginCheck records that this shared hold revalidates and names the
// packages whose commands run meanwhile. An exclusive or free hold
// revalidates beside no command.
func (h *laneHold) beginCheck() []string {
	if h == nil || h.mode != laneShared {
		return nil
	}
	return h.lane.beginCheck(h)
}

// startCommand records that this hold's command starts, once no other
// revalidation of the owner reads the checkout.
func (h *laneHold) startCommand(ctx context.Context) error {
	if h == nil || h.mode != laneShared {
		return nil
	}
	return h.lane.startCommand(ctx, h)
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
		if h.log.IsEnabled(logger.LevelTrace) {
			h.log.Trace(ownerLaneDowngradeMessage)
		}
		return nil
	}
	if err := h.lane.rlock(ctx, h); err != nil {
		return err
	}
	h.mode = laneShared
	if h.log.IsEnabled(logger.LevelTrace) {
		h.log.Trace(ownerLaneAcquiredLogMessage, logger.Str(ownerLaneModeLogKey, h.mode.String()))
	}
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
	if h.log.IsEnabled(logger.LevelTrace) {
		h.log.Trace(ownerLaneReleasedLogMessage, logger.Str(ownerLaneModeLogKey, h.mode.String()))
	}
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
	return h.lane.overlappedLocked(h)
}
