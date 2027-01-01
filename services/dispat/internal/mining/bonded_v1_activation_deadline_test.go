//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package mining

import (
	"context"
	"math"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/require"
)

const (
	v1DeadlineConfirmedTime     = 105
	v1DeadlineHeadWithRoom      = 109
	v1DeadlineHeadAtReserve     = 111
	v1DeadlineUnconfirmedNumber = 74
	v1DeadlineConfirmedNumber   = 10
)

// v1DeadlineObservationChain separates the confirmed assignment proof from an
// available, newer chain clock at the time the miner decides whether to start.
type v1DeadlineObservationChain struct {
	v1Chain
	latest v1Checkpoint
}

func (c v1DeadlineObservationChain) latestActivationHead(context.Context, v1Activation) (v1Checkpoint, error) {
	return c.latest, nil
}

func TestBondedV1ActivationBudgetAccountsForUnconfirmedHeadTime(t *testing.T) {
	current := v1Checkpoint{Number: v1DeadlineUnconfirmedNumber, Hash: [32]byte{v1DeadlineUnconfirmedNumber}, Time: v1DeadlineHeadWithRoom}
	for _, fixture := range []struct {
		name   string
		change func(*v1Checkpoint)
		want   error
	}{
		{name: "full window remains"},
		{"only command and reserve remain", func(h *v1Checkpoint) { h.Time = v1DeadlineHeadAtReserve }, errV1ExecutionWindow},
		{"missing observation", func(h *v1Checkpoint) { *h = v1Checkpoint{} }, errV1ExecutionWindow},
		{"head number regressed", func(h *v1Checkpoint) { h.Number = v1DeadlineConfirmedNumber - 1 }, errV1ExecutionWindow},
		{"head timestamp regressed", func(h *v1Checkpoint) { h.Time = v1DeadlineConfirmedTime - 1 }, errV1ExecutionWindow},
		{"head conflicts with checkpoint at same height", func(h *v1Checkpoint) { h.Number = v1DeadlineConfirmedNumber }, errV1ExecutionWindow},
		{"head lag overflows duration", func(h *v1Checkpoint) { h.Time = math.MaxUint64 }, errV1ExecutionWindow},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			caseFixture := newV1ExchangeFixture(t, true)
			caseFixture.approve(t)
			caseFixture.chain.headTime = v1DeadlineConfirmedTime
			miner := caseFixture.miner
			latest := current
			if fixture.change != nil {
				fixture.change(&latest)
			}
			miner.chain = v1DeadlineObservationChain{v1Chain: caseFixture.chain, latest: latest}
			synctest.Test(t, func(t *testing.T) {
				var runs int
				err := miner.activateAndRun(t.Context(), caseFixture.spec, caseFixture.inputs, func(ctx context.Context, work Work) (outcome, error) {
					runs++
					require.Equal(t, caseFixture.spec.Offer.Work, work)
					_, hasDeadline := ctx.Deadline()
					require.True(t, hasDeadline)
					return v1TestOutput(), nil
				})
				if fixture.want == nil {
					require.NoError(t, err)
					require.Equal(t, 1, runs)
					return
				}
				require.ErrorIs(t, err, fixture.want)
				require.Zero(t, runs)
			})
			if fixture.want == nil {
				return
			}
			require.NoError(t, miner.withAttempt(t.Context(), caseFixture.spec, func(state *v1AttemptState, _ func() error) error {
				require.False(t, state.Command.Started)
				require.Empty(t, state.Command.Ciphertext)
				return nil
			}))
		})
	}
}
