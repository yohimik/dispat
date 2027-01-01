//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package mining

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/script"
	"github.com/yohimik/kit/pkg/clock"
)

const (
	v1DeadlineFailureLog   = "command stopped at its execution timeout"
	v1DeadlineControlLimit = 20 * time.Second
)

type v1DeadlineScheduler struct{ clock.System }

func (v1DeadlineScheduler) Sleep(ctx context.Context, _ time.Duration) error {
	<-ctx.Done()
	return ctx.Err()
}

func TestBondedV1CommandTimeoutKeepsVerifiedFailureEvidence(t *testing.T) {
	fixture := newV1ExchangeFixture(t, true)
	fixture.approve(t)
	miner, spec := fixture.miner, fixture.spec
	miner.journal.scheduler = v1DeadlineScheduler{}
	failed := outcome{Log: v1DeadlineFailureLog}
	var runs int
	synctest.Test(t, func(t *testing.T) {
		run := func(ctx context.Context, work Work) (outcome, error) {
			runs++
			require.Equal(t, spec.Offer.Work, work)
			<-ctx.Done()
			require.ErrorIs(t, ctx.Err(), context.DeadlineExceeded)
			return failed, nil
		}
		require.NoError(t, miner.activateAndRun(t.Context(), spec, fixture.inputs, run))
	})
	require.Equal(t, 1, runs)
	digest, err := failed.failureEvidence(spec.Offer.Work)
	require.NoError(t, err)
	_, err = fixture.coordinator.journal.loadDeliveryKey(t.Context(), spec.Offer)
	require.ErrorIs(t, err, errV1DeliveryPending)
	fixture.chain.paymentProof.Terminal = true
	fixture.chain.paymentProof.Generation = spec.Attempt.Generation
	_, err = fixture.coordinator.receive(t.Context(), spec)
	require.ErrorIs(t, err, errV1Unavailable)
	secret, err := fixture.coordinator.journal.loadDeliveryKey(t.Context(), spec.Offer)
	require.NoError(t, err)
	require.NoError(t, miner.withAttempt(t.Context(), spec, func(state *v1AttemptState, _ func() error) error {
		command := state.Command
		require.True(t, command.Started)
		require.False(t, command.Success)
		require.Equal(t, digest, command.Digest)
		require.NotEmpty(t, command.Ciphertext)
		require.NotContains(t, string(command.Ciphertext), failed.Log)
		decoded, err := openSealedArtifacts(command.Ciphertext, &spec.Offer.Work.Recipient, &secret)
		require.NoError(t, err)
		require.False(t, decoded.Success)
		require.Empty(t, decoded.Artifacts)
		require.Equal(t, failed.Log, decoded.Log)
		return nil
	}))
	mustNotRun := func(context.Context, Work) (outcome, error) {
		t.Fatal("restarted a command with durable failure evidence")
		return outcome{}, nil
	}
	require.NoError(t, miner.activateAndRun(t.Context(), spec, fixture.inputs, mustNotRun))
}

func TestBondedV1CommandTimeoutRefusesUntrustedResults(t *testing.T) {
	for _, fixture := range []struct {
		name        string
		result      outcome
		runnerErr   error
		loseReserve bool
		changeBlock bool
		cancel      bool
		expired     bool
	}{
		{name: "success after timeout", result: v1TestOutput()},
		{name: "unsettled process group", runnerErr: script.ErrProcessGroupUnsettled},
		{name: "lost canonical reserve", loseReserve: true},
		{name: "changed canonical activation", changeBlock: true},
		{name: "parent cancellation", cancel: true},
		{name: "live chain deadline reached", expired: true},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				expected := v1Inclusion{Number: 9, Block: [32]byte{9}, Tx: [32]byte{9}}
				confirmed := v1Checkpoint{Number: 10, Hash: [32]byte{10}, Time: 102}
				latest := v1Checkpoint{Number: 74, Hash: [32]byte{74}, Time: 103}
				const deadline = 136
				if fixture.expired {
					latest.Time = deadline
				}
				chain := v1CoverageChain{
					verifyOverride: func(context.Context, v1Ready, [32]byte) (v1Activation, error) {
						actual := expected
						if fixture.changeBlock {
							actual.Block[0]++
						}
						return v1Activation{Head: confirmed, Inclusion: actual, Deadline: deadline, HasReserve: !fixture.loseReserve}, nil
					},
				}
				miner := v1Exchange{journal: v1Journal{scheduler: v1DeadlineScheduler{}},
					chain: v1DeadlineObservationChain{v1Chain: chain, latest: latest}}
				result, err := miner.runWhileActive(ctx, v1DeadlineControlLimit, v1Ready{}, expected, Work{}, func(attempt context.Context, _ Work) (outcome, error) {
					if fixture.cancel {
						cancel()
					}
					<-attempt.Done()
					return fixture.result, fixture.runnerErr
				})
				require.Error(t, err)
				require.Empty(t, result)
			})
		})
	}
}

func TestBondedV1CommandTimeoutCannotRestoreLostActivation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		returnAfterTimeout, cancel := context.WithTimeout(ctx, v1DeadlineControlLimit)
		defer cancel()
		expected := v1Inclusion{Number: 9, Block: [32]byte{9}, Tx: [32]byte{9}}
		var proofs int
		miner := v1Exchange{journal: v1Journal{scheduler: clock.System{}}, chain: v1CoverageChain{
			verifyOverride: func(context.Context, v1Ready, [32]byte) (v1Activation, error) {
				proofs++
				return v1Activation{Inclusion: expected, HasReserve: proofs > 1}, nil
			},
		}}
		result, err := miner.runWhileActive(ctx, v1DeadlineControlLimit, v1Ready{}, expected, Work{}, func(attempt context.Context, _ Work) (outcome, error) {
			<-attempt.Done()
			require.ErrorIs(t, context.Cause(attempt), errV1Unavailable)
			<-returnAfterTimeout.Done()
			return outcome{Log: v1DeadlineFailureLog}, nil
		})
		require.ErrorIs(t, err, errV1Unavailable)
		require.Empty(t, result)
		require.Equal(t, 1, proofs, "a later valid observation cannot restore authority after the watcher saw a lost reserve")
	})
}
