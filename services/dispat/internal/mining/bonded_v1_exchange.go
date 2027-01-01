//go:build !tinygo

package mining

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"

	"github.com/rs/zerolog"
)

var (
	errV1Unavailable      = errors.New("Sonic V1 admission no longer available")
	errV1Inputs           = errors.New("Sonic V1 input commitment refused")
	errV1ExecutionWindow  = errors.New("Sonic V1 execution window cannot fit the command")
	errV1CommandUncertain = errors.New("Sonic V1 command start is uncertain; reconcile the assignment without rerunning it")
	errV1DeliveryPending  = errors.New("Sonic V1 encrypted delivery is waiting for canonical payment")
)

type v1Checkpoint struct {
	Number uint64
	Hash   [32]byte
	Time   uint64
}

type v1Inclusion struct {
	Number   uint64
	Block    [32]byte
	Tx       [32]byte
	TxIndex  uint
	LogIndex uint
}

func (inclusion v1Inclusion) isValid() bool {
	return inclusion.Block != ([32]byte{}) && inclusion.Tx != ([32]byte{})
}

type v1Admission struct {
	Head                 v1Checkpoint
	Generation           uint64
	OriginalAvailable    bool
	ReplacementAvailable bool
	Terminal             bool
	LiveReservation      bool
}

type v1ClaimRequest struct {
	Key         v1AttemptKey
	Proposal    [32]byte
	Replacement bool
	Tx          [32]byte
}

type v1Claim struct {
	Request   v1ClaimRequest
	Inclusion v1Inclusion
	Deadline  uint64
}

type v1Ready struct {
	Claim     v1ClaimRequest
	Approval  [32]byte
	Inputs    [32]byte
	Expires   uint64
	Signature []byte
}

type v1Activation struct {
	Head              v1Checkpoint
	Inclusion         v1Inclusion
	Deadline          uint64
	ActivationSeconds uint64
	TimeoutSeconds    uint64
	CommitmentSeconds uint64
	ExecutionSeconds  uint64
	HasReserve        bool
}

type v1Payment struct {
	Generation uint64
	Head       v1Checkpoint
	Terminal   bool
	Paid       bool
	Digest     [32]byte
}

type v1Chain interface {
	admission(context.Context, v1AttemptKey) (v1Admission, error)
	signProposal(v1JobRef, [32]byte) ([]byte, error)
	isValidProposal(v1JobRef, [20]byte, [32]byte, []byte) bool
	claim(context.Context, v1ClaimRequest) (v1Claim, error)
	verifyClaim(context.Context, v1ClaimRequest) (v1Claim, error)
	signReadiness(context.Context, v1Ready) ([]byte, error)
	activate(context.Context, v1Ready, [32]byte) (v1Activation, error)
	verifyActivation(context.Context, v1Ready, [32]byte) (v1Activation, error)
	latestActivationHead(context.Context, v1Activation) (v1Checkpoint, error)
	payment(context.Context, v1AttemptKey) (v1Payment, error)
}

// v1Wire signs immutable, ref-bound records and checks expected signer and ref on read. The complete signed
// packet is also the commitment echoed in the next phase. Only the packet, never the recipient secret, reaches it.
type v1Wire interface {
	prepareV1Git(v1AttemptKey, v1GitStage, []byte) ([]byte, error)
	publishV1Git(context.Context, v1AttemptKey, v1GitStage, []byte) error
	readV1Git(context.Context, v1AttemptKey, v1GitStage, string) (packet, body []byte, err error)
}

// v1ResultStore returns success only after the verified result is durably stored. Retrying the same offer
// after a crash must be safe.
type v1ResultStore func(context.Context, v1OfferKey, outcome) error

type v1Exchange struct {
	storeResult v1ResultStore
	terms       [32]byte
	journal     v1Journal
	chain       v1Chain
	wire        v1Wire
	log         zerolog.Logger
}

type v1ExchangeSpec struct {
	Offer      v1Offer
	Attempt    v1AttemptKey
	Terms      [32]byte
	Inputs     [32]byte
	ProjectKey string
	MinerKey   string
}

func (spec v1ExchangeSpec) isValid() bool {
	return spec.Offer.isValid() && spec.Attempt.Offer == spec.Offer.Key && spec.Attempt.Miner != ([20]byte{}) &&
		spec.Attempt.Generation != 0 && spec.Terms != ([32]byte{}) && spec.Inputs != ([32]byte{}) &&
		spec.ProjectKey != "" && spec.MinerKey != ""
}

type v1ProposalBody struct {
	Key         v1AttemptKey
	Terms       [32]byte
	Work        [32]byte
	Inputs      [32]byte
	GitKey      string
	Nonce       [32]byte
	Replacement bool
}

type v1Proposal struct {
	Body            v1ProposalBody
	WalletSignature []byte
}

type v1Approval struct {
	Claim  v1Claim
	Inputs [32]byte
}

type v1Ack struct {
	Approval [32]byte
	Inputs   [32]byte
}

type v1Command struct {
	Started    bool
	Activation v1Activation
	Ciphertext []byte
	Digest     [32]byte
	Success    bool
}

type v1Packet struct {
	BodyHash [32]byte
	Data     []byte
}

type v1AttemptState struct {
	Key                v1AttemptKey
	Binding            [32]byte
	Packets            map[v1GitStage]v1Packet
	Proposal           v1ClaimRequest
	ReadinessSignature []byte
	Command            v1Command
}

type v1InputCheck func(context.Context, Work) ([32]byte, error)
type v1RunCommand func(context.Context, Work) (outcome, error)

func (e v1Exchange) withAttempt(ctx context.Context, spec v1ExchangeSpec, step func(*v1AttemptState, func() error) error) error {
	if !spec.isValid() || (e.terms != ([32]byte{}) && spec.Terms != e.terms) {
		return errV1ExchangeMismatch
	}
	binding, err := v1Hash("dispat/mining/attempt/v1", spec)
	if err != nil {
		return err
	}
	return e.journal.withFile(ctx, spec.Attempt, func(base string) error {
		path := base + ".attempt"
		state := v1AttemptState{Key: spec.Attempt, Binding: binding, Packets: make(map[v1GitStage]v1Packet)}
		_, err := v1Read(path, &state)
		if err != nil {
			return err
		}
		if state.Key != spec.Attempt || state.Binding != binding || state.Packets == nil {
			return errV1ExchangeMismatch
		}
		return step(&state, func() error { return v1Write(path, state) })
	})
}

func (e v1Exchange) savePacket(key v1AttemptKey, stage v1GitStage, body any, prior v1Packet) (v1Packet, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return v1Packet{}, errV1ExchangeMismatch
	}
	bodyHash := sha256.Sum256(raw)
	if len(prior.Data) != 0 {
		if bodyHash != prior.BodyHash {
			return v1Packet{}, errV1ExchangeMismatch
		}
		return prior, nil
	}
	packet, err := e.wire.prepareV1Git(key, stage, raw)
	if err != nil {
		return v1Packet{}, err
	}
	if len(packet) == 0 {
		return v1Packet{}, errV1ExchangeMismatch
	}
	return v1Packet{BodyHash: bodyHash, Data: packet}, nil
}

func (e v1Exchange) read(ctx context.Context, key v1AttemptKey, stage v1GitStage, signer string, into any) ([32]byte, error) {
	packet, body, err := e.wire.readV1Git(ctx, key, stage, signer)
	if err != nil {
		return [32]byte{}, err
	}
	if len(packet) == 0 || json.Unmarshal(body, into) != nil {
		return [32]byte{}, errV1ExchangeMismatch
	}
	canonical, err := json.Marshal(into)
	if err != nil || !bytes.Equal(canonical, body) {
		return [32]byte{}, errV1ExchangeMismatch
	}
	return v1PacketHash(packet), nil
}

func v1PacketHash(packet []byte) [32]byte {
	return sha256.Sum256(append([]byte("dispat/mining/signed-packet/v1\x00"), packet...))
}

func (e v1Exchange) publish(ctx context.Context, state *v1AttemptState, persist func() error, stage v1GitStage, body any) error {
	packet, err := e.savePacket(state.Key, stage, body, state.Packets[stage])
	if err != nil {
		return err
	}
	state.Packets[stage] = packet
	if err := persist(); err != nil {
		return err
	}
	return e.wire.publishV1Git(ctx, state.Key, stage, packet.Data)
}

func (e v1Exchange) openOffer(ctx context.Context, job v1JobRef, work Work) (v1Offer, error) {
	offer, err := e.journal.prepareOffer(ctx, job, work)
	if err != nil {
		return v1Offer{}, err
	}
	key := v1AttemptKey{Offer: offer.Key}
	err = e.journal.withFile(ctx, offer.Key, func(base string) error {
		if _, err := v1ReadResultKey(base+".key", offer); err != nil {
			return err
		}
		path := base + ".packet"
		var prior v1Packet
		if _, err := v1Read(path, &prior); err != nil {
			return err
		}
		packet, err := e.savePacket(key, v1GitOffer, offer, prior)
		if err != nil {
			return err
		}
		if err := v1Write(path, packet); err != nil {
			return err
		}
		return e.wire.publishV1Git(ctx, key, v1GitOffer, packet.Data)
	})
	if err != nil {
		return v1Offer{}, err
	}
	return offer, nil
}

func (e v1Exchange) workBinding(ctx context.Context, spec v1ExchangeSpec) ([32]byte, error) {
	var signed v1Offer
	if _, err := e.read(ctx, v1AttemptKey{Offer: spec.Offer.Key}, v1GitOffer, spec.ProjectKey, &signed); err != nil {
		return [32]byte{}, err
	}
	if !signed.isValid() || signed.Key != spec.Offer.Key || signed.Work.Recipient != spec.Offer.Work.Recipient {
		return [32]byte{}, errV1ExchangeMismatch
	}
	return v1Hash("dispat/mining/offered-work/v1", signed.Work)
}

func (e v1Exchange) propose(ctx context.Context, spec v1ExchangeSpec, inputs v1InputCheck) error {
	return e.withAttempt(ctx, spec, func(state *v1AttemptState, persist func() error) error {
		work, err := e.workBinding(ctx, spec)
		if err != nil {
			return err
		}
		if len(state.Packets[v1GitProposal].Data) == 0 {
			if err := checkV1Inputs(ctx, spec, inputs); err != nil {
				return err
			}
			if err := e.prepareProposal(ctx, spec, work, state); err != nil {
				return err
			}
			if err := persist(); err != nil {
				return err
			}
		}
		packet := state.Packets[v1GitProposal].Data
		if state.Proposal.Key != spec.Attempt || state.Proposal.Proposal != v1PacketHash(packet) {
			return errV1ExchangeMismatch
		}
		if err := e.wire.publishV1Git(ctx, spec.Attempt, v1GitProposal, packet); err != nil {
			return err
		}
		published, hash, err := e.readProposal(ctx, spec, work)
		if err != nil {
			return err
		}
		if hash != state.Proposal.Proposal || published.Replacement != state.Proposal.Replacement {
			return errV1ExchangeMismatch
		}
		proof, err := e.chain.claim(ctx, state.Proposal)
		if proof.Request.Tx != ([32]byte{}) {
			if state.Proposal.Tx != ([32]byte{}) && state.Proposal.Tx != proof.Request.Tx {
				return errV1ExchangeMismatch
			}
			state.Proposal.Tx = proof.Request.Tx
			if saveErr := persist(); saveErr != nil {
				return saveErr
			}
		}
		if err != nil {
			return err
		}
		if !proof.isValid(state.Proposal) {
			return errV1ExchangeMismatch
		}
		e.log.Debug().Str("code", "SONIC_V1_CLAIM").Msg("confirmed Sonic V1 claim")
		return e.publish(ctx, state, persist, v1GitClaim, proof)
	})
}

func (e v1Exchange) prepareProposal(ctx context.Context, spec v1ExchangeSpec, work [32]byte, state *v1AttemptState) error {
	head, err := e.chain.admission(ctx, spec.Attempt)
	if err != nil {
		return err
	}
	if head.Terminal || head.LiveReservation || head.Head.Hash == ([32]byte{}) || head.Generation != spec.Attempt.Generation-1 ||
		(!head.OriginalAvailable && !head.ReplacementAvailable) {
		return errV1Unavailable
	}
	body := v1ProposalBody{Key: spec.Attempt, Terms: spec.Terms, Work: work, Inputs: spec.Inputs,
		GitKey: spec.MinerKey, Replacement: !head.OriginalAvailable}
	if _, err := rand.Read(body.Nonce[:]); err != nil {
		return errV1ExchangeMismatch
	}
	digest, err := v1Hash("dispat/mining/wallet-proposal/v1", body)
	if err != nil {
		return err
	}
	signature, err := e.chain.signProposal(spec.Offer.Key.Job, digest)
	if err != nil {
		return err
	}
	packet, err := e.savePacket(spec.Attempt, v1GitProposal, v1Proposal{body, signature}, v1Packet{})
	if err != nil {
		return err
	}
	state.Packets[v1GitProposal] = packet
	state.Proposal = v1ClaimRequest{Key: spec.Attempt, Proposal: v1PacketHash(packet.Data), Replacement: body.Replacement}
	return nil
}

func (proof v1Claim) isValid(request v1ClaimRequest) bool {
	return proof.Request == request && proof.Inclusion.isValid() && proof.Inclusion.Tx == request.Tx && proof.Deadline > 0
}

func (e v1Exchange) readProposal(ctx context.Context, spec v1ExchangeSpec, work [32]byte) (v1ProposalBody, [32]byte, error) {
	var proposal v1Proposal
	proposalHash, err := e.read(ctx, spec.Attempt, v1GitProposal, spec.MinerKey, &proposal)
	if err != nil {
		return v1ProposalBody{}, [32]byte{}, err
	}
	body := proposal.Body
	digest, err := v1Hash("dispat/mining/wallet-proposal/v1", body)
	if err != nil || body.Key != spec.Attempt || body.Terms != spec.Terms || body.Work != work ||
		body.Inputs != spec.Inputs || body.GitKey != spec.MinerKey || body.Nonce == ([32]byte{}) ||
		!e.chain.isValidProposal(spec.Offer.Key.Job, spec.Attempt.Miner, digest, proposal.WalletSignature) {
		return v1ProposalBody{}, [32]byte{}, errV1ExchangeMismatch
	}
	return body, proposalHash, nil
}

func (e v1Exchange) readClaim(ctx context.Context, spec v1ExchangeSpec) (v1Claim, error) {
	work, err := e.workBinding(ctx, spec)
	if err != nil {
		return v1Claim{}, err
	}
	body, proposalHash, err := e.readProposal(ctx, spec, work)
	if err != nil {
		return v1Claim{}, err
	}
	var announced v1Claim
	if _, err := e.read(ctx, spec.Attempt, v1GitClaim, spec.MinerKey, &announced); err != nil {
		return v1Claim{}, err
	}
	request := v1ClaimRequest{Key: spec.Attempt, Proposal: proposalHash, Replacement: body.Replacement, Tx: announced.Inclusion.Tx}
	if !announced.isValid(request) {
		return v1Claim{}, errV1ExchangeMismatch
	}
	canonical, err := e.chain.verifyClaim(ctx, request)
	if err != nil {
		return v1Claim{}, err
	}
	if canonical != announced {
		return v1Claim{}, errV1ExchangeMismatch
	}
	return canonical, nil
}

func checkV1Inputs(ctx context.Context, spec v1ExchangeSpec, ready v1InputCheck) error {
	if ready == nil {
		return errV1Inputs
	}
	available, err := ready(ctx, spec.Offer.Work)
	if err != nil || available != spec.Inputs {
		return errV1Inputs
	}
	return nil
}

func (e v1Exchange) approve(ctx context.Context, spec v1ExchangeSpec) error {
	return e.withAttempt(ctx, spec, func(state *v1AttemptState, persist func() error) error {
		claim, err := e.readClaim(ctx, spec)
		if err != nil {
			return err
		}
		e.log.Debug().Msg("approved Sonic V1 claim inputs")
		return e.publish(ctx, state, persist, v1GitApproval, v1Approval{Claim: claim, Inputs: spec.Inputs})
	})
}

func (e v1Exchange) readApproval(ctx context.Context, spec v1ExchangeSpec) (v1Approval, [32]byte, error) {
	var approved v1Approval
	hash, err := e.read(ctx, spec.Attempt, v1GitApproval, spec.ProjectKey, &approved)
	if err != nil {
		return v1Approval{}, [32]byte{}, err
	}
	if approved.Inputs != spec.Inputs || approved.Claim.Request.Key != spec.Attempt || !approved.Claim.isValid(approved.Claim.Request) {
		return v1Approval{}, [32]byte{}, errV1ExchangeMismatch
	}
	return approved, hash, nil
}

func (e v1Exchange) acknowledge(ctx context.Context, spec v1ExchangeSpec, inputs v1InputCheck) error {
	return e.withAttempt(ctx, spec, func(state *v1AttemptState, persist func() error) error {
		claim, err := e.readClaim(ctx, spec)
		if err != nil {
			return err
		}
		approved, hash, err := e.readApproval(ctx, spec)
		if err != nil {
			return err
		}
		if approved.Claim != claim {
			return errV1ExchangeMismatch
		}
		if err := checkV1Inputs(ctx, spec, inputs); err != nil {
			return err
		}
		e.log.Debug().Msg("acknowledged Sonic V1 usable inputs")
		return e.publish(ctx, state, persist, v1GitAck, v1Ack{Approval: hash, Inputs: spec.Inputs})
	})
}

func (e v1Exchange) readinessIntent(ctx context.Context, spec v1ExchangeSpec) (v1Ready, error) {
	approved, hash, err := e.readApproval(ctx, spec)
	if err != nil {
		return v1Ready{}, err
	}
	var ack v1Ack
	if _, err := e.read(ctx, spec.Attempt, v1GitAck, spec.MinerKey, &ack); err != nil {
		return v1Ready{}, err
	}
	if ack.Approval != hash || ack.Inputs != spec.Inputs {
		return v1Ready{}, errV1ExchangeMismatch
	}
	return v1Ready{Claim: approved.Claim.Request, Approval: hash, Inputs: ack.Inputs, Expires: approved.Claim.Deadline}, nil
}

func (e v1Exchange) authorize(ctx context.Context, spec v1ExchangeSpec) error {
	return e.withAttempt(ctx, spec, func(state *v1AttemptState, persist func() error) error {
		claim, err := e.readClaim(ctx, spec)
		if err != nil {
			return err
		}
		ready, err := e.readinessIntent(ctx, spec)
		if err != nil {
			return err
		}
		if ready.Claim != claim.Request || ready.Expires != claim.Deadline {
			return errV1ExchangeMismatch
		}
		if len(state.ReadinessSignature) == 0 {
			state.ReadinessSignature, err = e.chain.signReadiness(ctx, ready)
			if err != nil {
				return err
			}
		}
		ready.Signature = state.ReadinessSignature
		if len(ready.Signature) == 0 {
			return errV1ExchangeMismatch
		}
		e.log.Debug().Msg("signed Sonic V1 readiness")
		return e.publish(ctx, state, persist, v1GitReadiness, ready)
	})
}

func (e v1Exchange) readReady(ctx context.Context, spec v1ExchangeSpec) (v1Ready, error) {
	intent, err := e.readinessIntent(ctx, spec)
	if err != nil {
		return v1Ready{}, err
	}
	var signed v1Ready
	if _, err := e.read(ctx, spec.Attempt, v1GitReadiness, spec.ProjectKey, &signed); err != nil {
		return v1Ready{}, err
	}
	if signed.Claim != intent.Claim || signed.Approval != intent.Approval || signed.Inputs != intent.Inputs ||
		signed.Expires != intent.Expires || len(signed.Signature) == 0 {
		return v1Ready{}, errV1ExchangeMismatch
	}
	return signed, nil
}
