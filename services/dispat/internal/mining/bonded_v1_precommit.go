//go:build !tinygo

package mining

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
)

const v1PrecommitJournalSuffix = ".precommit"

var errV1PrecommitUnconfirmed = errors.New("Sonic V1 precommit transaction is awaiting confirmation")

// v1PrecommitChain verifies canonical evidence and reconciles each signed
// operation before sending. A retry without a hash can still follow a send
// whose result never reached mining's journal.
type v1PrecommitChain interface {
	checkPrecommit(context.Context, v1PrecommitRequest) (v1PrecommitQuote, error)
	commitPrecommit(context.Context, v1PrecommitRequest) (v1PrecommitEvidence, error)
	verifyPrecommit(context.Context, v1PrecommitRequest) (v1PrecommitEvidence, error)
	verifyDisclosure(context.Context, v1PrecommitRequest) (v1DisclosureEvidence, error)
	revealPrecommit(context.Context, v1PrecommitRequest, [32]byte) (v1RevealEvidence, error)
	verifyPrecommitReveal(context.Context, v1PrecommitRequest, [32]byte) (v1RevealEvidence, error)
}

type v1PrecommitRequest struct {
	Ready       v1Ready
	Activation  v1Inclusion
	DeliveryRef [32]byte
	Digest      [32]byte
	Salt        [32]byte
	Tx          [32]byte
	Margin      uint64
}

type v1PrecommitQuote struct {
	Head       v1Checkpoint
	Commitment [32]byte
	Deadline   uint64
}

type v1PrecommitEvidence struct {
	Tx         [32]byte
	Head       v1Checkpoint
	Inclusion  v1Inclusion
	Commitment [32]byte
}

type v1DisclosureEvidence struct {
	Head     v1Checkpoint
	QuorumAt uint64
	Cutoff   uint64
}

type v1RevealEvidence struct {
	Tx        [32]byte
	Head      v1Checkpoint
	Inclusion v1Inclusion
	Digest    [32]byte
}

type v1DisclosedDigest struct {
	Attempt    v1AttemptKey
	Digest     [32]byte
	Commitment [32]byte
	Commit     v1Inclusion
}

// A publisher must sign and publish by attempt and tolerate replay of the
// exact digest after a crash between publication and the journal update.
type v1DigestPublisher func(context.Context, v1DisclosedDigest) error

type v1Precommit struct {
	exchange      v1Exchange
	chain         v1PrecommitChain
	publishDigest v1DigestPublisher
}

// Both locks are always taken in attempt-then-companion order.
type v1PrecommitJournalKey struct {
	Precommit v1AttemptKey
}

type v1PrecommitRecord struct {
	Request         v1PrecommitRequest
	Commitment      [32]byte
	Commit          v1Inclusion
	DigestPublished bool
	RevealTx        [32]byte
	Reveal          v1Inclusion
}

type v1PrecommitAttempt struct {
	state       *v1AttemptState
	persist     func() error
	record      v1PrecommitRecord
	path        string
	deliveryRef [32]byte
	present     bool
}

func (p v1Precommit) withAttempt(ctx context.Context, spec v1ExchangeSpec, step func(*v1PrecommitAttempt) error) error {
	if p.chain == nil || p.exchange.chain == nil || p.exchange.wire == nil {
		return errV1Unavailable
	}
	return p.exchange.withAttempt(ctx, spec, func(state *v1AttemptState, persist func() error) error {
		command := state.Command
		if !command.Started || !command.Success || len(command.Ciphertext) == 0 || !command.Activation.Inclusion.isValid() ||
			!command.Activation.HasReserve || command.Activation.Deadline == 0 || command.Activation.CommitmentSeconds == 0 ||
			command.Digest == ([32]byte{}) || state.Proposal.Key != spec.Attempt {
			return errV1Unavailable
		}
		return p.exchange.journal.withFile(ctx, v1PrecommitJournalKey{Precommit: spec.Attempt}, func(base string) error {
			attempt := v1PrecommitAttempt{state: state, persist: persist, path: base + v1PrecommitJournalSuffix,
				deliveryRef: sha256.Sum256(command.Ciphertext)}
			present, err := v1Read(attempt.path, &attempt.record)
			if err != nil {
				return err
			}
			attempt.present = present
			if present && !attempt.matches(spec) {
				return errV1ExchangeMismatch
			}
			return step(&attempt)
		})
	})
}

func (a *v1PrecommitAttempt) matches(spec v1ExchangeSpec) bool {
	r, command := a.record, a.state.Command
	return r.Request.Ready.Claim == a.state.Proposal && r.Request.Ready.Inputs == spec.Inputs &&
		r.Request.Ready.Approval != ([32]byte{}) && len(r.Request.Ready.Signature) != 0 &&
		r.Request.Activation == command.Activation.Inclusion && r.Request.Margin == command.Activation.CommitmentSeconds &&
		r.Request.Digest == command.Digest && r.Request.DeliveryRef == a.deliveryRef &&
		r.Request.Salt != ([32]byte{}) && r.Commitment != ([32]byte{}) &&
		(r.Commit == (v1Inclusion{}) || r.Commit.isValid() && r.Commit.Tx == r.Request.Tx) &&
		(!r.DigestPublished || r.Commit.isValid()) &&
		(r.RevealTx == ([32]byte{}) || r.DigestPublished) &&
		(r.Reveal == (v1Inclusion{}) || r.Reveal.isValid() && r.Reveal.Tx == r.RevealTx)
}

func (p v1Precommit) commit(ctx context.Context, spec v1ExchangeSpec) error {
	return p.withAttempt(ctx, spec, func(a *v1PrecommitAttempt) error {
		if a.record.Commit.isValid() {
			return p.verifyCommit(ctx, a.record)
		}
		if !a.present {
			if err := p.prepare(ctx, spec, a); err != nil {
				return err
			}
		}
		proof, err := p.chain.commitPrecommit(ctx, a.record.Request)
		if err != nil {
			proof.Inclusion = v1Inclusion{}
		}
		if saveErr := a.saveCommit(proof); saveErr != nil {
			return saveErr
		}
		if err != nil {
			return err
		}
		if !a.record.Commit.isValid() {
			return errV1ExchangeMismatch
		}
		return nil
	})
}

func (p v1Precommit) prepare(ctx context.Context, spec v1ExchangeSpec, a *v1PrecommitAttempt) error {
	ready, err := p.exchange.readReady(ctx, spec)
	if err != nil {
		return err
	}
	if ready.Claim != a.state.Proposal {
		return errV1ExchangeMismatch
	}
	command := a.state.Command
	opening := v1PrecommitRequest{Ready: ready, Activation: command.Activation.Inclusion,
		DeliveryRef: a.deliveryRef, Digest: command.Digest, Margin: command.Activation.CommitmentSeconds}
	if _, err := rand.Read(opening.Salt[:]); err != nil {
		return err
	}
	if opening.Salt == ([32]byte{}) {
		return errV1Unavailable
	}
	quote, err := p.chain.checkPrecommit(ctx, opening)
	if err != nil {
		return err
	}
	if quote.Commitment == ([32]byte{}) || !v1CheckpointCovers(quote.Head, opening.Activation) ||
		quote.Deadline != command.Activation.Deadline || quote.Head.Time >= quote.Deadline ||
		quote.Deadline-quote.Head.Time <= opening.Margin {
		return errV1ExecutionWindow
	}
	a.record.Request, a.record.Commitment = opening, quote.Commitment
	return v1Write(a.path, a.record)
}

func (a *v1PrecommitAttempt) saveCommit(proof v1PrecommitEvidence) error {
	if proof.Tx == ([32]byte{}) && proof.Inclusion == (v1Inclusion{}) {
		return nil
	}
	r := &a.record
	if !v1SameTransaction(r.Request.Tx, proof.Tx) || (proof.Commitment != ([32]byte{}) && proof.Commitment != r.Commitment) {
		return errV1ExchangeMismatch
	}
	if proof.Inclusion != (v1Inclusion{}) {
		if !r.matchesCommit(proof) {
			return errV1ExchangeMismatch
		}
		r.Commit = proof.Inclusion
	}
	r.Request.Tx = proof.Tx
	return v1Write(a.path, *r)
}

func (r v1PrecommitRecord) matchesCommit(proof v1PrecommitEvidence) bool {
	return proof.Tx != ([32]byte{}) && proof.Inclusion.Tx == proof.Tx && proof.Commitment == r.Commitment &&
		v1CheckpointCovers(proof.Head, proof.Inclusion) && v1InclusionAfter(proof.Inclusion, r.Request.Activation)
}

func (p v1Precommit) verifyCommit(ctx context.Context, r v1PrecommitRecord) error {
	proof, err := p.chain.verifyPrecommit(ctx, r.Request)
	if err != nil {
		return err
	}
	if !r.Commit.isValid() || r.Commit != proof.Inclusion || !r.matchesCommit(proof) {
		return errV1ExchangeMismatch
	}
	return nil
}

func (p v1Precommit) disclose(ctx context.Context, spec v1ExchangeSpec) error {
	return p.withAttempt(ctx, spec, func(a *v1PrecommitAttempt) error {
		r := &a.record
		if !r.Commit.isValid() {
			return errV1Unavailable
		}
		if err := p.verifyCommit(ctx, *r); err != nil {
			return err
		}
		if r.Reveal.isValid() {
			_, err := p.verifyReveal(ctx, *r)
			return err
		}
		if r.RevealTx != ([32]byte{}) {
			proof, err := p.chain.verifyPrecommitReveal(ctx, r.Request, r.RevealTx)
			if !errors.Is(err, errV1PrecommitUnconfirmed) {
				if err != nil {
					return err
				}
				if !r.matchesReveal(proof) {
					return errV1ExchangeMismatch
				}
				return a.saveReveal(proof)
			}
		}
		if err := p.disclosureGate(ctx, *r); err != nil {
			// With a lost hash, the adapter can still resolve the exact
			// previously signed opening without submitting after cutoff.
			if r.DigestPublished && r.RevealTx == ([32]byte{}) {
				proof, readErr := p.chain.verifyPrecommitReveal(ctx, r.Request, r.RevealTx)
				if readErr == nil && r.matchesReveal(proof) {
					return a.saveReveal(proof)
				}
				if errors.Is(readErr, errV1PrecommitUnconfirmed) && proof.Tx != ([32]byte{}) {
					if saveErr := a.saveReveal(v1RevealEvidence{Tx: proof.Tx}); saveErr != nil {
						return saveErr
					}
				}
			}
			return err
		}
		if err := p.beginDisclosure(ctx, spec.Attempt, a); err != nil {
			return err
		}
		proof, err := p.chain.revealPrecommit(ctx, r.Request, r.RevealTx)
		if err != nil {
			proof.Inclusion = v1Inclusion{}
		}
		if saveErr := a.saveReveal(proof); saveErr != nil {
			return saveErr
		}
		if err != nil {
			return err
		}
		if !r.Reveal.isValid() {
			return errV1ExchangeMismatch
		}
		return nil
	})
}

func (p v1Precommit) disclosureGate(ctx context.Context, r v1PrecommitRecord) error {
	gate, err := p.chain.verifyDisclosure(ctx, r.Request)
	if err != nil {
		return err
	}
	if !v1CheckpointCovers(gate.Head, r.Commit) || gate.QuorumAt == 0 || gate.QuorumAt > gate.Head.Time ||
		gate.Head.Time >= gate.Cutoff {
		return errV1Unavailable
	}
	return nil
}

func (p v1Precommit) beginDisclosure(ctx context.Context, key v1AttemptKey, a *v1PrecommitAttempt) error {
	r := &a.record
	if r.DigestPublished {
		return nil
	}
	if p.publishDigest == nil {
		return errV1Unavailable
	}
	announcement := v1DisclosedDigest{Attempt: key, Digest: r.Request.Digest, Commitment: r.Commitment, Commit: r.Commit}
	if err := p.publishDigest(ctx, announcement); err != nil {
		return err
	}
	r.DigestPublished = true
	return v1Write(a.path, *r)
}

func (a *v1PrecommitAttempt) saveReveal(proof v1RevealEvidence) error {
	if proof.Tx == ([32]byte{}) && proof.Inclusion == (v1Inclusion{}) {
		return nil
	}
	r := &a.record
	if !v1SameTransaction(r.RevealTx, proof.Tx) || (proof.Digest != ([32]byte{}) && proof.Digest != r.Request.Digest) {
		return errV1ExchangeMismatch
	}
	if proof.Inclusion != (v1Inclusion{}) {
		if !r.matchesReveal(proof) {
			return errV1ExchangeMismatch
		}
		r.Reveal = proof.Inclusion
	}
	r.RevealTx = proof.Tx
	return v1Write(a.path, *r)
}

func (r v1PrecommitRecord) matchesReveal(proof v1RevealEvidence) bool {
	return proof.Tx != ([32]byte{}) && proof.Inclusion.Tx == proof.Tx && proof.Digest == r.Request.Digest &&
		v1CheckpointCovers(proof.Head, proof.Inclusion) && v1InclusionAfter(proof.Inclusion, r.Commit)
}

func (p v1Precommit) verifyReveal(ctx context.Context, r v1PrecommitRecord) (v1RevealEvidence, error) {
	proof, err := p.chain.verifyPrecommitReveal(ctx, r.Request, r.RevealTx)
	if err != nil {
		return v1RevealEvidence{}, err
	}
	if r.Reveal != proof.Inclusion || !r.matchesReveal(proof) {
		return v1RevealEvidence{}, errV1ExchangeMismatch
	}
	return proof, nil
}

func (p v1Precommit) deliver(ctx context.Context, spec v1ExchangeSpec) error {
	return p.withAttempt(ctx, spec, func(a *v1PrecommitAttempt) error {
		r := a.record
		if !r.Reveal.isValid() {
			return errV1DeliveryPending
		}
		if err := p.verifyCommit(ctx, r); err != nil {
			return err
		}
		reveal, err := p.verifyReveal(ctx, r)
		if err != nil {
			return err
		}
		payment, err := p.exchange.chain.payment(ctx, spec.Attempt)
		if err != nil {
			return err
		}
		if err := payment.check(); err != nil {
			return err
		}
		if !payment.Paid || payment.Generation != spec.Attempt.Generation || payment.Digest != r.Request.Digest ||
			payment.Head != reveal.Head {
			return errV1ExchangeMismatch
		}
		return p.exchange.publish(ctx, a.state, a.persist, v1GitResult, a.state.Command.Ciphertext)
	})
}

func v1SameTransaction(previous, observed [32]byte) bool {
	return observed != ([32]byte{}) && (previous == ([32]byte{}) || previous == observed)
}

func v1CheckpointCovers(head v1Checkpoint, inclusion v1Inclusion) bool {
	return head.Hash != ([32]byte{}) && inclusion.isValid() && inclusion.Number > 0 && (head.Number > inclusion.Number ||
		head.Number == inclusion.Number && head.Hash == inclusion.Block)
}

func v1InclusionAfter(inclusion, earlier v1Inclusion) bool {
	return earlier.isValid() && (inclusion.Number > earlier.Number || inclusion.Number == earlier.Number &&
		inclusion.Block == earlier.Block && inclusion.TxIndex > earlier.TxIndex)
}
