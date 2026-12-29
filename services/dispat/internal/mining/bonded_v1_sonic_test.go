//go:build !tinygo

package mining

import (
	"context"
	"crypto/ecdsa"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
	"github.com/yohimik/kit/pkg/clock"
)

// v1Sonic is the private native adapter boundary. The exchange, Git evidence and local journals use
// chain-neutral value types. Series II composes it only for offline tests.
type v1Sonic interface {
	JournalDir() (string, error)
	BondedTerms() common.Hash
	Admission(context.Context, sonic.BondedV1JobRef, common.Address) (sonic.BondedV1Admission, error)
	SignProposal(sonic.BondedV1JobRef, common.Hash) ([]byte, error)
	Claim(context.Context, sonic.BondedV1ClaimRequest) (sonic.BondedV1Claim, error)
	VerifyClaim(context.Context, sonic.BondedV1ClaimRequest) (sonic.BondedV1Claim, error)
	SignReadiness(context.Context, sonic.BondedV1ReadinessRequest) ([]byte, error)
	Activate(context.Context, sonic.BondedV1ReadinessRequest) (sonic.BondedV1Activation, error)
	VerifyActivation(context.Context, sonic.BondedV1ReadinessRequest, common.Hash) (sonic.BondedV1Activation, error)
	Delivery(context.Context, sonic.BondedV1JobRef, common.Address) (sonic.BondedV1Delivery, error)
}

var _ v1Sonic = (*sonic.BondedV1Adapter)(nil)

type v1SonicChain struct{ adapter v1Sonic }

func newSonicV1Exchange(adapter v1Sonic, wire v1Wire, scheduler clock.Schedulerx, log zerolog.Logger) (v1Exchange, error) {
	root, err := adapter.JournalDir()
	if err != nil {
		return v1Exchange{}, err
	}
	return v1Exchange{
		journal: v1Journal{root: root, scheduler: scheduler}, chain: v1SonicChain{adapter},
		wire: wire, log: log, terms: adapter.BondedTerms(),
	}, nil
}

func (job v1JobRef) sonic() sonic.BondedV1JobRef {
	return sonic.BondedV1JobRef{
		ChainID: job.ChainID, Genesis: job.Genesis, Version: job.Version, Marketplace: job.Marketplace, JobID: job.JobID,
	}
}

func v1JobFromSonic(job sonic.BondedV1JobRef) v1JobRef {
	return v1JobRef{
		ChainID: job.ChainID, Genesis: job.Genesis, Version: job.Version, Marketplace: job.Marketplace, JobID: job.JobID,
	}
}

func v1CheckpointFromSonic(at sonic.BondedV1Checkpoint) v1Checkpoint {
	return v1Checkpoint{Number: at.BlockNumber, Hash: at.BlockHash, Time: at.Timestamp}
}

func (c v1SonicChain) admission(ctx context.Context, key v1AttemptKey) (v1Admission, error) {
	a, err := c.adapter.Admission(ctx, key.Offer.Job.sonic(), key.Miner)
	return v1Admission{
		Head: v1CheckpointFromSonic(a.Checkpoint), Generation: a.Generation, Terminal: a.IsTerminal,
		OriginalAvailable: a.OriginalAvailable, ReplacementAvailable: a.ReplacementAvailable,
		LiveReservation: a.Phase != sonic.PhaseMissing && (a.Phase != sonic.PhaseReserved || a.Checkpoint.Timestamp < a.Deadline),
	}, err
}

func (c v1SonicChain) signProposal(ref v1JobRef, digest [32]byte) ([]byte, error) {
	return c.adapter.SignProposal(ref.sonic(), digest)
}

func (v1SonicChain) isValidProposal(ref v1JobRef, miner [20]byte, digest [32]byte, signature []byte) bool {
	return sonic.IsValidBondedV1Proposal(ref.sonic(), miner, digest, signature)
}

func (request v1ClaimRequest) sonic() sonic.BondedV1ClaimRequest {
	return sonic.BondedV1ClaimRequest{
		Job: request.Key.Offer.Job.sonic(), Miner: request.Key.Miner, Generation: request.Key.Generation,
		Proposal: request.Proposal, IsReplacement: request.Replacement, TxHash: request.Tx,
	}
}

func v1ClaimFromSonic(key v1OfferKey, claim sonic.BondedV1Claim) v1Claim {
	key.Job = v1JobFromSonic(claim.Request.Job)
	return v1Claim{
		Request: v1ClaimRequest{
			Key:      v1AttemptKey{Offer: key, Miner: claim.Request.Miner, Generation: claim.Request.Generation},
			Proposal: claim.Request.Proposal, Replacement: claim.Request.IsReplacement, Tx: claim.Request.TxHash,
		},
		Inclusion: v1Inclusion{
			Number: claim.BlockNumber, Block: claim.BlockHash, Tx: claim.Request.TxHash, TxIndex: claim.TxIndex, LogIndex: claim.LogIndex,
		},
		Deadline: claim.Deadline,
	}
}

func (c v1SonicChain) claim(ctx context.Context, request v1ClaimRequest) (v1Claim, error) {
	proof, err := c.adapter.Claim(ctx, request.sonic())
	return v1ClaimFromSonic(request.Key.Offer, proof), err
}

func (c v1SonicChain) verifyClaim(ctx context.Context, request v1ClaimRequest) (v1Claim, error) {
	proof, err := c.adapter.VerifyClaim(ctx, request.sonic())
	return v1ClaimFromSonic(request.Key.Offer, proof), err
}

func (ready v1Ready) sonic(expectedActivation [32]byte) sonic.BondedV1ReadinessRequest {
	return sonic.BondedV1ReadinessRequest{
		Claim: ready.Claim.sonic(), Approval: ready.Approval, Inputs: ready.Inputs,
		ExpiresAt: ready.Expires, Signature: ready.Signature, ActivationTxHash: expectedActivation,
	}
}

func (c v1SonicChain) signReadiness(ctx context.Context, ready v1Ready) ([]byte, error) {
	return c.adapter.SignReadiness(ctx, ready.sonic([32]byte{}))
}

func v1ActivationFromSonic(activation sonic.BondedV1Activation) v1Activation {
	a := activation.Admission
	return v1Activation{
		Head: v1CheckpointFromSonic(activation.Checkpoint), Deadline: activation.Deadline,
		Inclusion: v1Inclusion{
			Number: activation.BlockNumber, Block: activation.BlockHash, Tx: activation.TxHash,
			TxIndex: activation.TxIndex, LogIndex: activation.LogIndex,
		},
		ActivationSeconds: a.ActivationSeconds, TimeoutSeconds: a.TimeoutSeconds, CommitmentSeconds: a.CommitmentSeconds,
		ExecutionSeconds: a.ExecutionSeconds, HasReserve: activation.ReserveWei != nil && activation.ReserveWei.Sign() > 0,
	}
}

func (c v1SonicChain) activate(ctx context.Context, ready v1Ready, expected [32]byte) (v1Activation, error) {
	proof, err := c.adapter.Activate(ctx, ready.sonic(expected))
	return v1ActivationFromSonic(proof), err
}

func (c v1SonicChain) verifyActivation(ctx context.Context, ready v1Ready, tx [32]byte) (v1Activation, error) {
	proof, err := c.adapter.VerifyActivation(ctx, ready.sonic(tx), tx)
	return v1ActivationFromSonic(proof), err
}

func (c v1SonicChain) payment(ctx context.Context, key v1AttemptKey) (v1Payment, error) {
	proof, err := c.adapter.Delivery(ctx, key.Offer.Job.sonic(), key.Miner)
	return v1Payment{
		Head: v1CheckpointFromSonic(proof.Checkpoint), Generation: proof.Generation,
		Terminal: proof.IsTerminal, Paid: proof.IsPaid, Digest: proof.Digest,
	}, err
}

// v1LocalSonic supplies offline canonical evidence at the Sonic API boundary. The composed test uses the real
// mining bridge, Git transport, journal and recipient crypto, including a real EOA proposal signature.
type v1LocalSonic struct {
	chain     *v1ExchangeChainFixture
	offer     v1OfferKey
	root      string
	wallet    *ecdsa.PrivateKey
	rootError error
}

func (s v1LocalSonic) JournalDir() (string, error) { return s.root, s.rootError }
func (v1LocalSonic) BondedTerms() common.Hash      { return common.Hash{5} }

func (s v1LocalSonic) Admission(ctx context.Context, job sonic.BondedV1JobRef, miner common.Address) (sonic.BondedV1Admission, error) {
	a, err := s.chain.admission(ctx, v1AttemptKey{Offer: v1OfferKey{Job: v1JobFromSonic(job), Offer: s.offer.Offer}, Miner: miner})
	return sonic.BondedV1Admission{
		Checkpoint: sonic.BondedV1Checkpoint{BlockNumber: a.Head.Number, BlockHash: a.Head.Hash, Timestamp: a.Head.Time},
		Generation: a.Generation, IsTerminal: a.Terminal, OriginalAvailable: a.OriginalAvailable, ReplacementAvailable: a.ReplacementAvailable,
	}, err
}

func (s v1LocalSonic) SignProposal(ref sonic.BondedV1JobRef, digest common.Hash) ([]byte, error) {
	chain := common.BigToHash(new(big.Int).SetUint64(ref.ChainID))
	version := common.BigToHash(new(big.Int).SetUint64(uint64(ref.Version)))
	hash := crypto.Keccak256Hash([]byte("dispat.sonic.v1.proposal\x00"), chain[:], ref.Genesis[:], version[:], ref.Marketplace[:], ref.JobID[:], digest[:])
	s.chain.proposalSigns++
	signature, err := crypto.Sign(hash[:], s.wallet)
	if err != nil {
		return nil, err
	}
	signature[crypto.RecoveryIDOffset] += 27
	return signature, nil
}

func (s v1LocalSonic) request(r sonic.BondedV1ClaimRequest) v1ClaimRequest {
	return v1ClaimRequest{Key: v1AttemptKey{Offer: v1OfferKey{Job: v1JobFromSonic(r.Job), Offer: s.offer.Offer}, Miner: r.Miner, Generation: r.Generation},
		Proposal: r.Proposal, Replacement: r.IsReplacement, Tx: r.TxHash}
}

func v1LocalClaim(proof v1Claim) sonic.BondedV1Claim {
	return sonic.BondedV1Claim{Request: proof.Request.sonic(), BlockNumber: proof.Inclusion.Number, BlockHash: proof.Inclusion.Block,
		TxIndex: proof.Inclusion.TxIndex, LogIndex: proof.Inclusion.LogIndex, Deadline: proof.Deadline}
}

func (s v1LocalSonic) Claim(ctx context.Context, r sonic.BondedV1ClaimRequest) (sonic.BondedV1Claim, error) {
	proof, err := s.chain.claim(ctx, s.request(r))
	return v1LocalClaim(proof), err
}

func (s v1LocalSonic) VerifyClaim(ctx context.Context, r sonic.BondedV1ClaimRequest) (sonic.BondedV1Claim, error) {
	proof, err := s.chain.verifyClaim(ctx, s.request(r))
	return v1LocalClaim(proof), err
}

func (s v1LocalSonic) readiness(r sonic.BondedV1ReadinessRequest) v1Ready {
	return v1Ready{Claim: s.request(r.Claim), Approval: r.Approval, Inputs: r.Inputs, Expires: r.ExpiresAt, Signature: r.Signature}
}

func (s v1LocalSonic) SignReadiness(ctx context.Context, r sonic.BondedV1ReadinessRequest) ([]byte, error) {
	return s.chain.signReadiness(ctx, s.readiness(r))
}

func v1LocalActivation(a v1Activation) sonic.BondedV1Activation {
	var reserve *big.Int
	if a.HasReserve {
		reserve = big.NewInt(1)
	}
	return sonic.BondedV1Activation{
		TxHash: a.Inclusion.Tx, Checkpoint: sonic.BondedV1Checkpoint{BlockNumber: a.Head.Number, BlockHash: a.Head.Hash, Timestamp: a.Head.Time},
		BlockNumber: a.Inclusion.Number, BlockHash: a.Inclusion.Block, TxIndex: a.Inclusion.TxIndex, LogIndex: a.Inclusion.LogIndex,
		Deadline: a.Deadline, ReserveWei: reserve, Admission: sonic.BondedV1Admission{
			ActivationSeconds: a.ActivationSeconds, TimeoutSeconds: a.TimeoutSeconds, CommitmentSeconds: a.CommitmentSeconds,
			ExecutionSeconds: a.ExecutionSeconds,
		},
	}
}

func (s v1LocalSonic) Activate(ctx context.Context, r sonic.BondedV1ReadinessRequest) (sonic.BondedV1Activation, error) {
	proof, err := s.chain.activate(ctx, s.readiness(r), r.ActivationTxHash)
	return v1LocalActivation(proof), err
}

func (s v1LocalSonic) VerifyActivation(ctx context.Context, r sonic.BondedV1ReadinessRequest, tx common.Hash) (sonic.BondedV1Activation, error) {
	proof, err := s.chain.verifyActivation(ctx, s.readiness(r), tx)
	return v1LocalActivation(proof), err
}

func (s v1LocalSonic) Delivery(ctx context.Context, job sonic.BondedV1JobRef, miner common.Address) (sonic.BondedV1Delivery, error) {
	proof, err := s.chain.payment(ctx, v1AttemptKey{Offer: v1OfferKey{Job: v1JobFromSonic(job), Offer: s.offer.Offer}, Miner: miner})
	return sonic.BondedV1Delivery{
		Generation: proof.Generation, Checkpoint: sonic.BondedV1Checkpoint{BlockNumber: proof.Head.Number, BlockHash: proof.Head.Hash, Timestamp: proof.Head.Time},
		IsTerminal: proof.Terminal, IsPaid: proof.Paid, Digest: proof.Digest,
	}, err
}

func useV1SonicBridge(t *testing.T, fixture *v1ExchangeFixture) {
	t.Helper()
	wallet, err := crypto.HexToECDSA("000000000000000000000000000000000000000000000000000000000000001f")
	require.NoError(t, err)
	offer := fixture.spec.Offer.Key
	fixture.spec.Attempt.Miner = crypto.PubkeyToAddress(wallet.PublicKey)
	adapter := v1LocalSonic{chain: fixture.chain, offer: offer, root: fixture.miner.journal.root, wallet: wallet}
	fixture.miner, err = newSonicV1Exchange(adapter, fixture.miner.wire, clock.System{}, zerolog.Nop())
	require.NoError(t, err)
	adapter.root = fixture.coordinator.journal.root
	storeResult := fixture.coordinator.storeResult
	fixture.coordinator, err = newSonicV1Exchange(adapter, fixture.coordinator.wire, clock.System{}, zerolog.Nop())
	require.NoError(t, err)
	fixture.coordinator.storeResult = storeResult
	adapter.rootError = errV1Journal
	_, err = newSonicV1Exchange(adapter, fixture.coordinator.wire, clock.System{}, zerolog.Nop())
	require.ErrorIs(t, err, errV1Journal)
}
