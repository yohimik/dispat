//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestBondedV1DeliveryRejectsInvalidExecutionAndPayment(t *testing.T) {
	t.Run("empty-and-different-activation-hashes", testV1ActivationHashFaults)
	t.Run("activation-journal-failure-reconciles", testV1ActivationJournalFailure)
	t.Run("command-marker-write-failure-prevents-start", testV1CommandMarkerFailure)
	t.Run("cancellation-after-timing-check-prevents-start", testV1CancellationBeforeCommand)
	t.Run("full-execution-and-inclusion-budget", testV1ExecutionBudget)
	t.Run("canonical-assignment-lost-after-command", testV1PostCommandReorg)
	t.Run("failed-command-and-unsafe-output-never-deliver", testV1FailedCommandResults)
	t.Run("bad-payment-does-not-open-delivery", testV1BadPaymentProofs)
}

func testV1ActivationHashFaults(t *testing.T) {
	fixture := newV1ExchangeFixture(t, true)
	fixture.approve(t)
	e, spec := fixture.miner, fixture.spec
	runs := 0
	run := func(context.Context, Work) (outcome, error) { runs++; return v1TestOutput(), nil }
	e.chain = v1CoverageChain{v1Chain: fixture.chain, activateOverride: func(context.Context, v1Ready, [32]byte) (v1Activation, error) {
		return v1Activation{}, nil
	}}
	require.ErrorIs(t, e.activateAndRun(t.Context(), spec, fixture.inputs, run), errV1ExchangeMismatch)
	require.Zero(t, runs)

	fixture.chain.loseActivation, fixture.chain.reportPendingHash = true, true
	require.ErrorIs(t, fixture.miner.activateAndRun(t.Context(), spec, fixture.inputs, run), errV1TestLostResponse)
	e.chain = v1CoverageChain{v1Chain: fixture.chain, activateOverride: func(_ context.Context, _ v1Ready, previous [32]byte) (v1Activation, error) {
		require.Equal(t, fixture.chain.activationTx, previous)
		changed := previous
		changed[0] ^= 1
		return v1Activation{Inclusion: v1Inclusion{Tx: changed}}, nil
	}}
	require.ErrorIs(t, e.activateAndRun(t.Context(), spec, fixture.inputs, run), errV1ExchangeMismatch)
	require.Zero(t, runs)
	require.NoError(t, fixture.miner.activateAndRun(t.Context(), spec, fixture.inputs, run))
	require.Equal(t, 1, runs)
	require.Equal(t, 1, fixture.chain.activationSends)
}

func testV1ActivationJournalFailure(t *testing.T) {
	fixture := newV1ExchangeFixture(t, true)
	fixture.approve(t)
	e, spec := fixture.miner, fixture.spec
	path := v1CoveragePath(t, e.journal, spec.Attempt, ".attempt")
	var restore func()
	e.chain = v1CoverageChain{v1Chain: fixture.chain, activateOverride: func(ctx context.Context, ready v1Ready, hash [32]byte) (v1Activation, error) {
		activation, err := fixture.chain.activate(ctx, ready, hash)
		require.NoError(t, err)
		restore = blockV1Destination(t, path)
		return activation, nil
	}}
	runs := 0
	run := func(context.Context, Work) (outcome, error) { runs++; return v1TestOutput(), nil }
	require.ErrorIs(t, e.activateAndRun(t.Context(), spec, fixture.inputs, run), errV1Journal)
	restore()
	require.Zero(t, runs)
	require.NoError(t, fixture.miner.activateAndRun(t.Context(), spec, fixture.inputs, run))
	require.Equal(t, 1, runs)
	require.Equal(t, 1, fixture.chain.activationSends)
}

func testV1CommandMarkerFailure(t *testing.T) {
	fixture := newV1ExchangeFixture(t, true)
	fixture.approve(t)
	e, spec := fixture.miner, fixture.spec
	path := v1CoveragePath(t, e.journal, spec.Attempt, ".attempt")
	var restore func()
	e.chain = v1CoverageChain{v1Chain: fixture.chain, verifyOverride: func(ctx context.Context, ready v1Ready, hash [32]byte) (v1Activation, error) {
		proof, err := fixture.chain.verifyActivation(ctx, ready, hash)
		require.NoError(t, err)
		restore = blockV1Destination(t, path)
		return proof, nil
	}}
	runs := 0
	run := func(context.Context, Work) (outcome, error) { runs++; return v1TestOutput(), nil }
	require.ErrorIs(t, e.activateAndRun(t.Context(), spec, fixture.inputs, run), errV1Journal)
	restore()
	require.Zero(t, runs)
	require.NoError(t, fixture.miner.activateAndRun(t.Context(), spec, fixture.inputs, run))
	require.Equal(t, 1, runs)
	require.Equal(t, 1, fixture.chain.activationSends)
}

// Cancel immediately after the first command-budget check observes a live caller. The second check must see
// the cancellation after the durable start marker, before invoking the command.
type v1BudgetCancelContext struct {
	context.Context
	armed  atomic.Bool
	cancel context.CancelFunc
}

func (ctx *v1BudgetCancelContext) Err() error {
	err := ctx.Context.Err()
	if ctx.armed.CompareAndSwap(true, false) {
		ctx.cancel()
	}
	return err
}

func testV1CancellationBeforeCommand(t *testing.T) {
	fixture := newV1ExchangeFixture(t, true)
	fixture.approve(t)
	e, spec := fixture.miner, fixture.spec
	cancellable, stop := context.WithCancel(t.Context())
	t.Cleanup(stop)
	ctx := &v1BudgetCancelContext{Context: cancellable, cancel: stop}
	e.chain = v1CoverageChain{v1Chain: fixture.chain, verifyOverride: func(current context.Context, ready v1Ready, hash [32]byte) (v1Activation, error) {
		proof, err := fixture.chain.verifyActivation(current, ready, hash)
		ctx.armed.Store(true)
		return proof, err
	}}
	mustNotRun := func(context.Context, Work) (outcome, error) { t.Fatal("ran after cancellation"); return outcome{}, nil }
	require.ErrorIs(t, e.activateAndRun(ctx, spec, fixture.inputs, mustNotRun), context.Canceled)
	require.ErrorIs(t, fixture.miner.activateAndRun(t.Context(), spec, fixture.inputs, mustNotRun), errV1CommandUncertain)

	_, err := e.runWhileActive(cancellable, time.Second, v1Ready{}, v1Inclusion{}, spec.Offer.Work, mustNotRun)
	require.ErrorIs(t, err, context.Canceled)
}

func testV1ExecutionBudget(t *testing.T) {
	work := Work{Terms: Offer{TimeoutSeconds: 20}}
	confirmed := v1Activation{Head: v1Checkpoint{Hash: [32]byte{1}, Time: 110}, HasReserve: true,
		Deadline: 136, ActivationSeconds: 10, TimeoutSeconds: 20, CommitmentSeconds: 5, ExecutionSeconds: 36}
	limit, err := confirmed.executionBudget(work, time.Second-time.Nanosecond)
	require.NoError(t, err)
	require.Equal(t, 20*time.Second, limit)
	_, err = confirmed.executionBudget(work, time.Second)
	require.ErrorIs(t, err, errV1ExecutionWindow)
	noTag := confirmed
	noTag.HasReserve = false
	_, err = noTag.executionBudget(work, 0)
	require.ErrorIs(t, err, errV1ExecutionWindow)
	wrongTiming := confirmed
	wrongTiming.CommitmentSeconds++
	_, err = wrongTiming.executionBudget(work, 0)
	require.ErrorIs(t, err, errV1ExecutionWindow)
}

func testV1PostCommandReorg(t *testing.T) {
	fixture := newV1ExchangeFixture(t, true)
	fixture.approve(t)
	e, spec := fixture.miner, fixture.spec
	// Freeze polling so this case specifically exercises the verification after the command returns.
	e.journal.scheduler = newV1TestClock()
	var finished atomic.Bool
	e.chain = v1CoverageChain{v1Chain: fixture.chain, verifyOverride: func(ctx context.Context, ready v1Ready, hash [32]byte) (v1Activation, error) {
		proof, err := fixture.chain.verifyActivation(ctx, ready, hash)
		if finished.Load() {
			proof.Inclusion.Block[0] ^= 1
		}
		return proof, err
	}}
	run := func(context.Context, Work) (outcome, error) {
		finished.Store(true)
		return v1TestOutput(), nil
	}
	require.ErrorIs(t, e.activateAndRun(t.Context(), spec, fixture.inputs, run), errV1Unavailable)
	require.ErrorIs(t, e.activateAndRun(t.Context(), spec, fixture.inputs, run), errV1CommandUncertain)
	fixture.pay(t)
	require.ErrorIs(t, e.deliver(t.Context(), spec), errV1ExchangeMismatch)
	requireV1StageMissing(t, e, spec, v1GitResult, spec.MinerKey)
}

func testV1FailedCommandResults(t *testing.T) {
	t.Run("failure-evidence-encrypted", func(t *testing.T) {
		fixture := newV1ExchangeFixture(t, true)
		fixture.approve(t)
		e, spec := fixture.miner, fixture.spec
		failed := outcome{Success: false, Log: "fixture task failed"}
		run := func(context.Context, Work) (outcome, error) { return failed, nil }
		require.NoError(t, e.activateAndRun(t.Context(), spec, fixture.inputs, run))
		digest, err := failed.failureEvidence(spec.Offer.Work)
		require.NoError(t, err)
		require.NoError(t, e.withAttempt(t.Context(), spec, func(state *v1AttemptState, _ func() error) error {
			require.True(t, state.Command.Started)
			require.False(t, state.Command.Success)
			require.Equal(t, digest, state.Command.Digest)
			require.NotEmpty(t, state.Command.Ciphertext)
			require.NotContains(t, string(state.Command.Ciphertext), failed.Log)
			return nil
		}))
		fixture.pay(t)
		require.ErrorIs(t, e.deliver(t.Context(), spec), errV1ExchangeMismatch)
		requireV1StageMissing(t, e, spec, v1GitResult, spec.MinerKey)
	})

	t.Run("unsafe-success-artifact", func(t *testing.T) {
		fixture := newV1ExchangeFixture(t, true)
		fixture.approve(t)
		e, spec := fixture.miner, fixture.spec
		run := func(context.Context, Work) (outcome, error) {
			result := v1TestOutput()
			result.Artifacts[0].Path = "../unexpected"
			return result, nil
		}
		require.ErrorContains(t, e.activateAndRun(t.Context(), spec, fixture.inputs, run), unsafeOutput)
		require.ErrorIs(t, e.activateAndRun(t.Context(), spec, fixture.inputs, run), errV1CommandUncertain)
		requireV1StageMissing(t, e, spec, v1GitResult, spec.MinerKey)
	})
}

func testV1BadPaymentProofs(t *testing.T) {
	fixture := newV1ExchangeFixture(t, true)
	fixture.pay(t)
	e, spec := fixture.coordinator, fixture.spec
	paid := fixture.chain.paymentProof
	fixture.chain.paymentProof.Digest = [32]byte{}
	_, err := e.receive(t.Context(), spec)
	require.ErrorIs(t, err, errV1ExchangeMismatch)
	fixture.chain.paymentProof = paid

	other := spec
	other.Attempt.Miner[0]++
	contrary := paid
	contrary.Digest[0] ^= 1
	fixture.chain.payments = map[v1AttemptKey]v1Payment{other.Attempt: contrary}
	_, err = e.receive(t.Context(), spec, other)
	require.ErrorIs(t, err, errV1ExchangeMismatch)
	deadline, err := e.journal.resultWindow(t.Context(), spec.Offer, false)
	require.NoError(t, err)
	require.True(t, deadline.IsZero())
	reopened, err := e.journal.prepareOffer(t.Context(), spec.Offer.Key.Job, spec.Offer.Work)
	require.NoError(t, err)
	require.Equal(t, spec.Offer, reopened)

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = e.receivePaid(cancelled, spec.Offer, []v1PaidAttempt{{Spec: spec, Payment: paid}})
	require.ErrorIs(t, err, context.Canceled)
	require.NoFileExists(t, v1TestStoredResultPath(e.journal.root, spec.Offer.Key))
}
