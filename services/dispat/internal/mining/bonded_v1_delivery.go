//go:build !tinygo

package mining

import (
	"context"
	"encoding/hex"
	"errors"
	"math"
	"time"
)

var (
	errV1DeliveryExpired = errors.New("Sonic V1 result delivery window expired")
	errV1ResultStore     = errors.New("Sonic V1 result was not durably stored")
	errV1CommandTimeout  = errors.New("Sonic V1 command reached its local execution timeout")
)

func (e v1Exchange) activateAndRun(ctx context.Context, spec v1ExchangeSpec, inputs v1InputCheck, run v1RunCommand) error {
	return e.withAttempt(ctx, spec, func(state *v1AttemptState, persist func() error) error {
		if state.Command.Started {
			if len(state.Command.Ciphertext) == 0 {
				return errV1CommandUncertain
			}
			return nil
		}
		if run == nil {
			return errV1Unavailable
		}
		ready, err := e.readReady(ctx, spec)
		if err != nil {
			return err
		}
		if ready.Claim != state.Proposal || ready.Claim.Key != spec.Attempt || ready.Claim.Proposal == ([32]byte{}) {
			return errV1ExchangeMismatch
		}
		if err := checkV1Inputs(ctx, spec, inputs); err != nil {
			return err
		}
		previous := state.Command.Activation.Inclusion.Tx
		if !state.Command.Activation.Inclusion.isValid() {
			// The adapter first reconciles the exact signed intent, even if a crash lost our response after inclusion.
			activation, err := e.chain.activate(ctx, ready, previous)
			if previous != ([32]byte{}) && activation.Inclusion.Tx != ([32]byte{}) && previous != activation.Inclusion.Tx {
				return errV1ExchangeMismatch
			}
			if activation.Inclusion.Tx != ([32]byte{}) {
				state.Command.Activation = activation
				if saveErr := persist(); saveErr != nil {
					return saveErr
				}
			}
			if err != nil {
				return err
			}
			previous = activation.Inclusion.Tx
		}
		if previous == ([32]byte{}) {
			return errV1ExchangeMismatch
		}
		observedAt := time.Now()
		proof, err := e.chain.verifyActivation(ctx, ready, previous)
		if err != nil {
			return err
		}
		if proof.Inclusion.Tx != previous || !proof.Inclusion.isValid() {
			return errV1ExchangeMismatch
		}
		latest, err := e.chain.latestActivationHead(ctx, proof)
		if err != nil {
			return err
		}
		if _, err := proof.commandBudget(ctx, spec.Offer.Work, latest, time.Since(observedAt)); err != nil {
			return err
		}
		state.Command.Started = true
		state.Command.Activation = proof
		if err := persist(); err != nil {
			return err
		}
		limit, err := proof.commandBudget(ctx, spec.Offer.Work, latest, time.Since(observedAt))
		if err != nil {
			return err
		}
		result, err := e.runWhileActive(ctx, limit, ready, proof.Inclusion, spec.Offer.Work, run)
		if err != nil {
			return err
		}
		result.Offer = hex.EncodeToString(spec.Offer.Key.Offer[:])
		result.Approval = hex.EncodeToString(ready.Approval[:])
		return saveV1CommandResult(result, spec.Offer.Work, &state.Command, persist)
	})
}

func (a v1Activation) commandBudget(ctx context.Context, work Work, latest v1Checkpoint, elapsed time.Duration) (time.Duration, error) {
	if !a.isConsistentHead(latest) || elapsed < 0 {
		return 0, errV1ExecutionWindow
	}
	lagSeconds := latest.Time - a.Head.Time
	if lagSeconds > uint64((math.MaxInt64-elapsed)/time.Second) {
		return 0, errV1ExecutionWindow
	}
	limit, err := a.executionBudget(work, elapsed+time.Duration(lagSeconds)*time.Second)
	if err != nil {
		return 0, err
	}
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= limit+time.Duration(a.CommitmentSeconds)*time.Second {
		return 0, errV1ExecutionWindow
	}
	return limit, ctx.Err()
}

func (a v1Activation) isConsistentHead(latest v1Checkpoint) bool {
	return latest.Hash != ([32]byte{}) && latest.Time >= a.Head.Time &&
		(latest.Number > a.Head.Number || latest == a.Head)
}

func (a v1Activation) executionBudget(work Work, elapsed time.Duration) (time.Duration, error) {
	if !a.HasReserve || a.Head.Hash == ([32]byte{}) || a.Deadline <= a.Head.Time || a.Deadline < a.ExecutionSeconds ||
		a.ExecutionSeconds <= a.ActivationSeconds || a.ExecutionSeconds-a.ActivationSeconds <= a.TimeoutSeconds ||
		a.ExecutionSeconds-a.ActivationSeconds-a.TimeoutSeconds-1 != a.CommitmentSeconds || a.TimeoutSeconds == 0 ||
		work.Terms.TimeoutSeconds < 0 || a.TimeoutSeconds != uint64(work.Terms.TimeoutSeconds) || elapsed < 0 ||
		a.ExecutionSeconds > uint64(math.MaxInt64/int64(time.Second)) {
		return 0, errV1ExecutionWindow
	}
	activatedAt := a.Deadline - a.ExecutionSeconds
	if a.Head.Time < activatedAt || a.Head.Time-activatedAt > a.ActivationSeconds {
		return 0, errV1ExecutionWindow
	}
	remaining := time.Duration(a.Deadline-a.Head.Time)*time.Second - elapsed
	needed := time.Duration(a.TimeoutSeconds+a.CommitmentSeconds) * time.Second
	if remaining <= needed {
		return 0, errV1ExecutionWindow
	}
	return time.Duration(a.TimeoutSeconds) * time.Second, nil
}

func (e v1Exchange) runWhileActive(ctx context.Context, limit time.Duration, ready v1Ready, expected v1Inclusion, work Work, run v1RunCommand) (outcome, error) {
	timed, end := context.WithTimeoutCause(ctx, limit, errV1CommandTimeout)
	defer end()
	attempt, stop := context.WithCancelCause(timed)
	defer stop(nil)
	if err := attempt.Err(); err != nil {
		return outcome{}, err
	}
	checked := make(chan struct{})
	hasLostActivation := false
	go func() {
		defer close(checked)
		for e.journal.scheduler.Sleep(attempt, pollInterval) == nil {
			proof, err := e.chain.verifyActivation(attempt, ready, expected.Tx)
			// The final read uses the live caller context after the command ends.
			if err != nil && errors.Is(err, attempt.Err()) {
				return
			}
			if err != nil || proof.Inclusion != expected || !proof.HasReserve {
				hasLostActivation = true
				stop(errV1Unavailable)
				return
			}
		}
	}()
	e.log.Info().Str("job", work.JobID).Int("partition", work.Index).Msg("miner started task")
	result, err := run(attempt, work)
	cause := context.Cause(attempt)
	stop(nil)
	<-checked
	isLocalTimeout := errors.Is(cause, errV1CommandTimeout)
	if hasLostActivation || ctx.Err() != nil || cause != nil && (!isLocalTimeout || result.Success || err != nil) {
		return outcome{}, errV1Unavailable
	}
	if err != nil {
		return outcome{}, err
	}
	proof, err := e.chain.verifyActivation(ctx, ready, expected.Tx)
	if err != nil || proof.Inclusion != expected || !proof.HasReserve {
		return outcome{}, errV1Unavailable
	}
	if isLocalTimeout {
		latest, err := e.chain.latestActivationHead(ctx, proof)
		if err != nil || !proof.isConsistentHead(latest) || latest.Time >= proof.Deadline || ctx.Err() != nil {
			return outcome{}, errV1Unavailable
		}
	}
	return result, nil
}

func saveV1CommandResult(result outcome, work Work, command *v1Command, persist func() error) error {
	digest, err := result.digest(work)
	if !result.Success {
		digest, err = result.failureEvidence(work)
	}
	if err != nil {
		return err
	}
	if result.Success {
		if err := result.validate(work.Outputs); err != nil {
			return err
		}
	}
	ciphertext, err := result.seal(work.Recipient)
	if err != nil {
		return err
	}
	command.Ciphertext = ciphertext
	command.Digest = digest
	command.Success = result.Success
	return persist()
}

func (e v1Exchange) deliver(ctx context.Context, spec v1ExchangeSpec) error {
	return e.withAttempt(ctx, spec, func(state *v1AttemptState, persist func() error) error {
		payment, err := e.chain.payment(ctx, spec.Attempt)
		if err != nil {
			return err
		}
		if err := payment.check(); err != nil {
			return err
		}
		command := state.Command
		if !payment.Paid || payment.Generation != spec.Attempt.Generation || !command.Started || !command.Success || len(command.Ciphertext) == 0 || payment.Digest != command.Digest {
			return errV1ExchangeMismatch
		}
		return e.publish(ctx, state, persist, v1GitResult, command.Ciphertext)
	})
}

func (p v1Payment) check() error {
	if p.Head.Hash == ([32]byte{}) || p.Paid && p.Digest == ([32]byte{}) {
		return errV1ExchangeMismatch
	}
	if !p.Terminal {
		return errV1DeliveryPending
	}
	return nil
}

type v1PaidAttempt struct {
	Spec    v1ExchangeSpec
	Payment v1Payment
}

// receive tries all canonically paid miners within the offer's original delivery window. Only successful
// local storage or reaching that deadline consumes the disk key, so another process can resume this window.
func (e v1Exchange) receive(ctx context.Context, specs ...v1ExchangeSpec) (outcome, error) {
	if len(specs) == 0 {
		return outcome{}, errV1ExchangeMismatch
	}
	offer := specs[0].Offer
	for _, spec := range specs {
		if !spec.isValid() || spec.Offer.Key != offer.Key || spec.Offer.Work.Recipient != offer.Work.Recipient {
			return outcome{}, errV1ExchangeMismatch
		}
	}
	paid, terminal, proofErr := e.paidAttempts(ctx, specs)
	deadline, err := e.deliveryWindow(ctx, offer, terminal && proofErr == nil)
	if err != nil {
		return outcome{}, err
	}
	if proofErr != nil {
		return outcome{}, proofErr
	}
	if len(paid) == 0 {
		return outcome{}, errV1Unavailable
	}
	wait, finish := e.journal.scheduler.WithDeadline(ctx, deadline)
	defer finish()
	result, err := e.receivePaid(wait, offer, paid)
	if err != nil && !e.journal.scheduler.Now().Before(deadline) {
		if _, cleanupErr := e.deliveryWindow(ctx, offer, false); cleanupErr != nil {
			err = cleanupErr
		}
	}
	return result, err
}

func (e v1Exchange) deliveryWindow(ctx context.Context, offer v1Offer, terminal bool) (time.Time, error) {
	cleanup, done := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
	defer done()
	return e.journal.resultWindow(cleanup, offer, terminal)
}

func (e v1Exchange) receivePaid(ctx context.Context, offer v1Offer, paid []v1PaidAttempt) (outcome, error) {
	if err := ctx.Err(); err != nil {
		return outcome{}, err
	}
	secret, err := e.journal.loadDeliveryKey(ctx, offer)
	if err != nil {
		return outcome{}, err
	}
	for len(paid) > 0 {
		waiting := paid[:0]
		for _, candidate := range paid {
			result, err := e.receiveWithKey(ctx, candidate, secret)
			if err == nil {
				if e.storeResult == nil {
					return outcome{}, errV1ResultStore
				}
				if err := e.journal.finishDelivery(ctx, offer, func() error {
					return e.storeResult(ctx, offer.Key, result)
				}); err != nil {
					return outcome{}, err
				}
				return result, nil
			}
			if errors.Is(err, errV1GitMissing) {
				waiting = append(waiting, candidate)
			}
		}
		paid = waiting
		if len(paid) > 0 {
			if err := e.journal.scheduler.Sleep(ctx, pollInterval); err != nil {
				return outcome{}, err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return outcome{}, err
	}
	return outcome{}, errV1Unavailable
}

func (e v1Exchange) paidAttempts(ctx context.Context, specs []v1ExchangeSpec) ([]v1PaidAttempt, bool, error) {
	var paid []v1PaidAttempt
	var terminal bool
	var pendingErr error = errV1DeliveryPending
	for _, spec := range specs {
		payment, err := e.chain.payment(ctx, spec.Attempt)
		if err != nil {
			pendingErr = err
			continue
		}
		if err := payment.check(); err != nil {
			if !errors.Is(err, errV1DeliveryPending) {
				pendingErr = err
			}
			continue
		}
		terminal = true
		if !payment.Paid || payment.Generation != spec.Attempt.Generation {
			continue
		}
		if len(paid) != 0 && payment.Digest != paid[0].Payment.Digest {
			return nil, terminal, errV1ExchangeMismatch
		}
		paid = append(paid, v1PaidAttempt{Spec: spec, Payment: payment})
	}
	if !terminal {
		return nil, false, pendingErr
	}
	return paid, true, nil
}

func (e v1Exchange) receiveWithKey(ctx context.Context, candidate v1PaidAttempt, secret [32]byte) (outcome, error) {
	spec := candidate.Spec
	_, approval, err := e.readApproval(ctx, spec)
	if err != nil {
		return outcome{}, err
	}
	var ciphertext []byte
	if _, err := e.read(ctx, spec.Attempt, v1GitResult, spec.MinerKey, &ciphertext); err != nil {
		return outcome{}, err
	}
	result, err := openSealedArtifacts(ciphertext, &spec.Offer.Work.Recipient, &secret)
	if err != nil || !result.Success || result.Offer != hex.EncodeToString(spec.Offer.Key.Offer[:]) ||
		result.Approval != hex.EncodeToString(approval[:]) {
		return outcome{}, errV1ExchangeMismatch
	}
	if err := result.validate(spec.Offer.Work.Outputs); err != nil {
		return outcome{}, err
	}
	digest, err := result.digest(spec.Offer.Work)
	if err != nil || digest != candidate.Payment.Digest {
		return outcome{}, errV1ExchangeMismatch
	}
	current, err := e.chain.payment(ctx, spec.Attempt)
	if err != nil || current.check() != nil || !current.Paid || current.Digest != digest ||
		current.Generation != spec.Attempt.Generation {
		return outcome{}, errV1ExchangeMismatch
	}
	return result, nil
}
