//go:build !tinygo && !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package sonic

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
)

const (
	v1NonceLateRelease      = 1900 * time.Millisecond
	v1NonceEarlyDeadline    = time.Second
	v1NonceClippedReconcile = 2500 * time.Millisecond
	v1NoncePhaseLimit       = 2 * time.Second
	v1NonceTotalLimit       = 4 * time.Second
)

func TestBondedV1NonceWaitAndReconciliationHaveSeparateBounds(t *testing.T) {
	for _, scenario := range []struct {
		name          string
		releaseAfter  time.Duration
		callerTimeout time.Duration
	}{
		{name: "full lock cap"},
		{name: "caller clips lock acquisition", callerTimeout: v1NonceEarlyDeadline},
		{name: "late lock release leaves a full reconcile interval", releaseAfter: v1NonceLateRelease},
		{name: "caller clips reconciliation", releaseAfter: v1NonceLateRelease, callerTimeout: v1NonceClippedReconcile},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture := newV1NonceTest(t)
			guard := readBondedV1SpendingTestFile(t, fixture.journal.activePath)
			debit := readBondedV1SpendingTestFile(t, fixture.budget())
			synctest.Test(t, func(t *testing.T) {
				parent := t.Context()
				_, unlock, err := fixture.node.lockSigner(parent, fixture.node.wallet)
				require.NoError(t, err)
				release := sync.OnceFunc(unlock)
				defer release()
				started := time.Now()
				if scenario.releaseAfter > 0 {
					timer := time.AfterFunc(scenario.releaseAfter, release)
					defer timer.Stop()
				}
				ctx := parent
				if scenario.callerTimeout > 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(parent, scenario.callerTimeout)
					defer cancel()
				}
				var enteredAt, reconcileDeadline time.Time
				inputs := fixture.inputs
				inputs.nonceAt = func(readCtx context.Context, _ common.Address, _ common.Hash) (uint64, error) {
					enteredAt = time.Now()
					var hasDeadline bool
					reconcileDeadline, hasDeadline = readCtx.Deadline()
					require.True(t, hasDeadline)
					<-readCtx.Done()
					return 0, readCtx.Err()
				}
				result, err := fixture.node.advanceBondedV1Nonce(ctx, fixture.send, inputs)
				finished := time.Now()
				require.Empty(t, result)
				if scenario.releaseAfter == 0 {
					require.ErrorIs(t, err, context.DeadlineExceeded)
					require.True(t, enteredAt.IsZero(), "lock failure never started reconciliation")
					wantWait := v1NoncePhaseLimit
					if scenario.callerTimeout > 0 {
						wantWait = scenario.callerTimeout
					}
					require.Equal(t, wantWait, finished.Sub(started))
				} else {
					require.ErrorIs(t, err, errBondedDeploymentCanonicalV1)
					require.WithinRange(t, enteredAt, started.Add(scenario.releaseAfter), started.Add(scenario.releaseAfter+signerRetryInterval))
					wantDeadline := enteredAt.Add(v1NoncePhaseLimit)
					if scenario.callerTimeout > 0 {
						wantDeadline = started.Add(scenario.callerTimeout)
					}
					require.WithinDuration(t, wantDeadline, reconcileDeadline, 0)
					require.WithinDuration(t, reconcileDeadline, finished, 0)
					require.LessOrEqual(t, finished.Sub(started), v1NonceTotalLimit)
				}
				release()
				_, releaseNext, err := fixture.node.lockSigner(parent, fixture.node.wallet)
				require.NoError(t, err)
				releaseNext()
			})
			require.Len(t, fixture.node.sent, 1)
			require.Equal(t, 1, fixture.node.signed)
			require.NoFileExists(t, fixture.sidecar())
			require.Equal(t, guard, readBondedV1SpendingTestFile(t, fixture.journal.activePath))
			require.Equal(t, debit, readBondedV1SpendingTestFile(t, fixture.budget()))
		})
	}
}

type v1NonceUnsignaledDeadline struct {
	context.Context
	deadline time.Time
}

func (ctx v1NonceUnsignaledDeadline) Deadline() (time.Time, bool) { return ctx.deadline, true }

func TestBondedV1NonceRejectsLateAcquisitionBeforeCancellationNotification(t *testing.T) {
	for _, scenario := range []struct {
		name         string
		releaseAfter time.Duration
		wantWait     time.Duration
	}{
		{"at deadline", time.Second - time.Millisecond, time.Second},
		{"after deadline", time.Second + time.Millisecond, time.Second + signerRetryInterval},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture := newV1NonceTest(t)
			guard := readBondedV1SpendingTestFile(t, fixture.journal.activePath)
			debit := readBondedV1SpendingTestFile(t, fixture.budget())
			synctest.Test(t, func(t *testing.T) {
				parent := t.Context()
				_, unlock, err := fixture.node.lockSigner(parent, fixture.node.wallet)
				require.NoError(t, err)
				release := sync.OnceFunc(unlock)
				defer release()
				timer := time.AfterFunc(scenario.releaseAfter, release)
				defer timer.Stop()
				started := time.Now()
				// Simulate reaching a real deadline before its timer publishes cancellation.
				ctx := v1NonceUnsignaledDeadline{parent, started.Add(time.Second)}
				inputs := fixture.inputs
				var reconciled bool
				inputs.nonceAt = func(context.Context, common.Address, common.Hash) (uint64, error) {
					reconciled = true
					return 0, context.Canceled
				}
				result, err := fixture.node.advanceBondedV1Nonce(ctx, fixture.send, inputs)
				require.NoError(t, ctx.Err())
				require.Equal(t, scenario.wantWait, time.Since(started))
				require.False(t, reconciled, "an expired wait cannot authorize reconciliation")
				require.ErrorIs(t, err, context.DeadlineExceeded)
				require.Empty(t, result)
				_, releaseNext, err := fixture.node.lockSigner(parent, fixture.node.wallet)
				require.NoError(t, err)
				releaseNext()
			})
			require.Len(t, fixture.node.sent, 1)
			require.Equal(t, 1, fixture.node.signed)
			require.NoFileExists(t, fixture.sidecar())
			require.Equal(t, guard, readBondedV1SpendingTestFile(t, fixture.journal.activePath))
			require.Equal(t, debit, readBondedV1SpendingTestFile(t, fixture.budget()))
		})
	}
}
