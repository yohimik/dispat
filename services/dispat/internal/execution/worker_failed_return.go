// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"time"

	"github.com/rs/zerolog"
)

const (
	// workerFailedReturnFinalityRetry is how long a node whose Result could
	// not be reported waits, with no wake from its feed, before it reads the
	// run's signed ledger for that pickup's finality again.
	workerFailedReturnFinalityRetry = 15 * time.Second

	workerFailedReturnSettledMessage   = "the lease of a task whose result could not be reported was settled by its signed finality"
	workerFailedReturnUnsettledMessage = "the lease of a task whose result could not be reported is not settled yet"
)

// awaitFailedReturnFinality keeps resolving the lease of a task whose Result
// could not be reported, while the node serves, as a restarted node resolves
// it: from the run's retained signed ledger, released only by its exact
// signed finality (§28.4), never by the failure itself. Without this the
// lease, and its share of the run's budget, stayed held until the next
// Serve, and a one-slot node reserved nothing until it was restarted.
//
// Only this lease is read: the task's process group has ended, and every
// other lease of the node belongs to a task still running, whose own wait
// settles it. The feed's finality events naming the pickup wake it; between
// them it reads again every workerFailedReturnFinalityRetry. The wait ends
// with the poll loop, and leaves the lease durable for the next start; a
// task claimed outside Serve does not wait.
func (w *Worker) awaitFailedReturnFinality(task *claimedTask, log zerolog.Logger) {
	lease := task.slotLease
	if w.NodeSlots == nil || task.servingCtx == nil || lease.ID == workerReturnNoIdentity ||
		lease.Intent.Recovery == nil {
		return
	}
	ctx := task.servingCtx
	wake := task.finalityNotifications()
	retry := time.NewTimer(0)
	defer retry.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-wake:
		case <-retry.C:
		}
		isSettled, err := w.settleFailedReturnLease(ctx, lease)
		if isSettled {
			log.Info().Msg(workerFailedReturnSettledMessage)
			return
		}
		if err != nil && ctx.Err() == nil {
			log.Debug().Err(err).Msg(workerFailedReturnUnsettledMessage)
		}
		retry.Reset(workerFailedReturnFinalityRetry)
	}
}

// settleFailedReturnLease reads the run's signed ledger for one lease and
// reports whether the journal holds it no longer.
func (w *Worker) settleFailedReturnLease(ctx context.Context, lease NodeSlotLease) (bool, error) {
	if err := w.recoverHeldNodeSlotsIn(ctx, nodeSlotRecoveryScope{
		run: lease.Intent.Run, lease: lease.ID, isServing: true}); err != nil {
		return false, err
	}
	held, err := w.NodeSlots.Held(ctx)
	if err != nil {
		return false, err
	}
	for _, other := range held {
		if other.ID == lease.ID {
			return false, nil
		}
	}
	return true, nil
}
