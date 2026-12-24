// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

const (
	// workerFailedReturnFinalityRetry is how long the watch of the leases of
	// tasks whose Result could not be reported waits, with no wake from the
	// feed, before it looks at their runs' ledgers again.
	workerFailedReturnFinalityRetry = 15 * time.Second
	workerFailedReturnWakeCapacity  = 1
	workerFailedReturnTipSeparator  = "\n"
	// The watch's goroutine runs, or does not; a pass of it answers whether
	// the watch ended with nothing left to watch.
	workerFailedReturnWatchRuns    = true
	workerFailedReturnWatchStopped = false
	workerFailedReturnWatchEnded   = true
	workerFailedReturnWatchGoesOn  = false
	workerFailedReturnStillHeld    = true
	// workerFailedReturnIsServing scopes the watch's recovery to a node
	// that serves, whose stores are already prepared.
	workerFailedReturnIsServing = true

	workerFailedReturnWaitMessage = "the node keeps the lease of a task whose result could not be reported " +
		"until the first node signs the task's end, or until the node stops"
	workerFailedReturnSettledMessage   = "the lease of a task whose result could not be reported was settled by its signed finality"
	workerFailedReturnStoppedMessage   = "the node stopped serving; the lease of a task whose result could not be reported stays held for its next start"
	workerFailedReturnUnsettledMessage = "the lease of a task whose result could not be reported is not settled yet"
	workerFailedReturnUnchangedMessage = "the ledgers of the tasks whose results could not be reported did not move"
	workerFailedReturnLeaseLogField    = "lease"
	workerFailedReturnPickupLogField   = "pickup"
	workerFailedReturnIdleLogField     = "idleTimeout"
	workerFailedReturnWaitedLogField   = "waited"
	workerFailedReturnLeasesLogField   = "leases"
)

// failedReturnWatch holds the leases of tasks whose Result could not be
// reported, and resolves them while the node serves, as a restarted node
// resolves them: from the runs' retained signed ledgers, released only by
// their exact signed finality (§28.4), never by the failure itself. One
// goroutine watches every such lease, so a node with several of them reads
// each changed ledger once. The tasks themselves have ended: their
// checkouts are gone and they do not count as in flight, so a node with an
// idle timeout still stops when it has nothing else to do, which ends the
// watch and leaves the leases durable for the next start.
type failedReturnWatch struct {
	mu        sync.Mutex
	leases    map[string]failedReturnLease
	wake      chan struct{}
	isRunning bool
	// generation counts the leases handed to the watch, so a read that
	// raced with a new one does not count as having covered it.
	generation uint64
	// tips is where the watched runs' ledgers were at the last read that
	// left a lease held; a read finds nothing new while they have not moved.
	tips string
}

// failedReturnLease is one watched lease with the logger of its task.
type failedReturnLease struct {
	lease NodeSlotLease
	log   zerolog.Logger
	since time.Time
}

// watchFailedReturn hands the lease of a task whose Result could not be
// reported to the node's watch, which settles it once its finality is
// signed. A task claimed outside Serve, or whose lease no ledger can
// settle, leaves it to the next start's recovery, as before.
func (w *Worker) watchFailedReturn(task *claimedTask, log zerolog.Logger) {
	lease := task.slotLease
	if w.NodeSlots == nil || task.servingCtx == nil || task.servingCtx.Err() != nil ||
		lease.ID == workerReturnNoIdentity || lease.Intent.Recovery == nil {
		return
	}
	log.Warn().Str(workerFailedReturnLeaseLogField, lease.ID).
		Str(workerFailedReturnPickupLogField, lease.Intent.PickupID).
		Dur(workerFailedReturnIdleLogField, w.IdleTimeout).Msg(workerFailedReturnWaitMessage)
	watch := &w.failedReturns
	watch.mu.Lock()
	defer watch.mu.Unlock()
	if watch.leases == nil {
		watch.leases = make(map[string]failedReturnLease)
		watch.wake = make(chan struct{}, workerFailedReturnWakeCapacity)
	}
	watch.leases[lease.ID] = failedReturnLease{lease: lease, log: log, since: time.Now()}
	watch.generation++
	watch.notify()
	if watch.isRunning {
		return
	}
	watch.isRunning = workerFailedReturnWatchRuns
	w.running.Add(1)
	go func() {
		defer w.running.Done()
		w.serveFailedReturns(task.servingCtx)
	}()
}

// notify wakes the watch; the caller holds mu.
func (watch *failedReturnWatch) notify() {
	select {
	case watch.wake <- struct{}{}:
	default:
	}
}

// notifyFailedReturnFinality wakes the watch when the feed shows a
// finality event of a watched pickup. The feed is only a hint: the watch
// reads the signed ledger before it releases anything.
func (w *Worker) notifyFailedReturnFinality(event ChoreographyEvent) {
	watch := &w.failedReturns
	watch.mu.Lock()
	defer watch.mu.Unlock()
	for _, watched := range watch.leases {
		intent := watched.lease.Intent
		if intent.Task == event.Task && intent.Attempt == event.Attempt && intent.PickupID == event.PickupID {
			watch.notify()
			return
		}
	}
}

// serveFailedReturns is the watch's goroutine. It ends once no lease is
// left to watch, or with the poll loop.
func (w *Worker) serveFailedReturns(ctx context.Context) {
	watch := &w.failedReturns
	retry := time.NewTimer(workerFailedReturnFinalityRetry)
	defer retry.Stop()
	for {
		select {
		case <-ctx.Done():
			watch.mu.Lock()
			for id, watched := range watch.leases {
				watched.log.Info().Str(workerFailedReturnLeaseLogField, id).
					Dur(workerFailedReturnWaitedLogField, time.Since(watched.since)).
					Msg(workerFailedReturnStoppedMessage)
			}
			clear(watch.leases)
			watch.isRunning, watch.tips = workerFailedReturnWatchStopped, workerReturnNoIdentity
			watch.mu.Unlock()
			return
		case <-watch.wake:
		case <-retry.C:
		}
		if w.settleFailedReturns(ctx) {
			return
		}
		retry.Reset(workerFailedReturnFinalityRetry)
	}
}

// settleFailedReturns reads the watched runs' ledgers once and releases
// every lease whose finality they hold. It answers that the watch ended,
// with its goroutine stopped, once nothing is left to watch. The pass is
// bounded as the start-up recovery is, so a read that hangs leaves the
// leases to the next pass instead of holding the watch until the node stops.
func (w *Worker) settleFailedReturns(serving context.Context) bool {
	ctx, done := context.WithTimeout(serving, w.resolvePollTimeout())
	defer done()
	watch := &w.failedReturns
	watch.mu.Lock()
	watched := maps.Clone(watch.leases)
	lastTips, generation := watch.tips, watch.generation
	watch.mu.Unlock()
	tips := w.readFailedReturnTips(ctx, watched)
	if tips != workerReturnNoIdentity && tips == lastTips {
		w.Log.Trace().Int(workerFailedReturnLeasesLogField, len(watched)).Msg(workerFailedReturnUnchangedMessage)
		return workerFailedReturnWatchGoesOn
	}
	ids := make(map[string]struct{}, len(watched))
	for id := range watched {
		ids[id] = struct{}{}
	}
	err := w.recoverHeldNodeSlotsIn(ctx, nodeSlotRecoveryScope{leases: ids, isServing: workerFailedReturnIsServing})
	held, heldErr := w.NodeSlots.Held(ctx)
	watch.mu.Lock()
	defer watch.mu.Unlock()
	if heldErr == nil {
		stillHeld := make(map[string]bool, len(held))
		for _, lease := range held {
			stillHeld[lease.ID] = workerFailedReturnStillHeld
		}
		for id, entry := range watched {
			if stillHeld[id] {
				continue
			}
			entry.log.Info().Str(workerFailedReturnLeaseLogField, id).
				Dur(workerFailedReturnWaitedLogField, time.Since(entry.since)).Msg(workerFailedReturnSettledMessage)
			delete(watch.leases, id)
		}
	}
	if err = errors.Join(err, heldErr); err != nil {
		if serving.Err() == nil {
			w.Log.Debug().Err(err).Int(workerFailedReturnLeasesLogField, len(watched)).
				Msg(workerFailedReturnUnsettledMessage)
		}
		watch.tips = workerReturnNoIdentity
	} else if watch.generation == generation {
		// Only a read that covered every lease now watched may skip the next.
		watch.tips = tips
	} else {
		watch.tips = workerReturnNoIdentity
	}
	if len(watch.leases) == workerRuntimeNoActiveWork {
		watch.isRunning = workerFailedReturnWatchStopped
		return workerFailedReturnWatchEnded
	}
	return workerFailedReturnWatchGoesOn
}

// readFailedReturnTips is where the ledgers of the watched leases' runs
// are, one listing per run, or the empty string where one cannot be read
// cheaply, which makes the watch read the ledgers in full.
func (w *Worker) readFailedReturnTips(ctx context.Context, watched map[string]failedReturnLease) string {
	mailbox, ok := w.Mailbox.(*GitMailbox)
	if !ok {
		return workerReturnNoIdentity
	}
	runs := make(map[string]string)
	for _, entry := range watched {
		recovery := entry.lease.Intent.Recovery
		if recovery == nil || recovery.CanonicalEndpoint != mailbox.endpoint {
			return workerReturnNoIdentity
		}
		runs[entry.lease.Intent.Run] = FormatChoreographyLedgerBranch(entry.lease.Intent.Run)
	}
	var tips strings.Builder
	for _, run := range slices.Sorted(maps.Keys(runs)) {
		tip, err := mailbox.listRemoteTip(ctx, runs[run])
		if err != nil || tip == workerReturnNoIdentity {
			return workerReturnNoIdentity
		}
		tips.WriteString(run + workerFailedReturnTipSeparator + tip + workerFailedReturnTipSeparator)
	}
	return tips.String()
}
