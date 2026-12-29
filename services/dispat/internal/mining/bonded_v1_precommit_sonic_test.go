//go:build !tinygo && !windows

package mining

import (
	"context"
	"errors"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
)

// The private bridge uses exactly the real adapter's surface while keeping
// the mining companion's production types independent of Sonic and the EVM.
type v1PrecommitSonic interface {
	CheckPrecommit(context.Context, sonic.BondedV1PrecommitRequest) (sonic.BondedV1PrecommitQuote, error)
	CommitPrecommit(context.Context, sonic.BondedV1PrecommitRequest) (sonic.BondedV1PrecommitEvidence, error)
	VerifyPrecommit(context.Context, sonic.BondedV1PrecommitRequest) (sonic.BondedV1PrecommitEvidence, error)
	VerifyDisclosure(context.Context, sonic.BondedV1PrecommitRequest) (sonic.BondedV1DisclosureEvidence, error)
	RevealPrecommit(context.Context, sonic.BondedV1PrecommitRequest, common.Hash) (sonic.BondedV1RevealEvidence, error)
	VerifyPrecommitReveal(context.Context, sonic.BondedV1PrecommitRequest, common.Hash) (sonic.BondedV1RevealEvidence, error)
}

type v1PrecommitSonicBridge struct{ adapter v1PrecommitSonic }

var (
	_ v1PrecommitSonic = (*sonic.BondedV1Adapter)(nil)
	_ v1PrecommitChain = v1PrecommitSonicBridge{}
)

func toSonicPrecommit(req v1PrecommitRequest) sonic.BondedV1PrecommitRequest {
	return sonic.BondedV1PrecommitRequest{Readiness: req.Ready.sonic(req.Activation.Tx),
		OfferID: req.Ready.Claim.Key.Offer.Offer, DeliveryRef: req.DeliveryRef, Digest: req.Digest,
		Salt: req.Salt, TxHash: req.Tx, InclusionMarginSeconds: req.Margin}
}

func precommitSonicError(err error) error {
	if errors.Is(err, sonic.ErrBondedV1PrecommitUnconfirmed) {
		return errors.Join(errV1PrecommitUnconfirmed, err)
	}
	return err
}

func sonicPrecommitInclusion(number uint64, block, hash common.Hash, txIndex, logIndex uint) v1Inclusion {
	if number == 0 && block == (common.Hash{}) {
		return v1Inclusion{}
	}
	return v1Inclusion{Number: number, Block: block, Tx: hash, TxIndex: txIndex, LogIndex: logIndex}
}

func fromSonicPrecommit(proof sonic.BondedV1PrecommitEvidence) v1PrecommitEvidence {
	return v1PrecommitEvidence{Tx: proof.TxHash, Head: v1CheckpointFromSonic(proof.Checkpoint), Commitment: proof.Commitment,
		Inclusion: sonicPrecommitInclusion(proof.BlockNumber, proof.BlockHash, proof.TxHash, proof.TxIndex, proof.LogIndex)}
}

func fromSonicPrecommitReveal(proof sonic.BondedV1RevealEvidence) v1RevealEvidence {
	return v1RevealEvidence{Tx: proof.TxHash, Head: v1CheckpointFromSonic(proof.Checkpoint), Digest: proof.Digest,
		Inclusion: sonicPrecommitInclusion(proof.BlockNumber, proof.BlockHash, proof.TxHash, proof.TxIndex, proof.LogIndex)}
}

func (b v1PrecommitSonicBridge) checkPrecommit(ctx context.Context, req v1PrecommitRequest) (v1PrecommitQuote, error) {
	quote, err := b.adapter.CheckPrecommit(ctx, toSonicPrecommit(req))
	return v1PrecommitQuote{Head: v1CheckpointFromSonic(quote.Checkpoint), Commitment: quote.Commitment,
		Deadline: quote.Deadline}, precommitSonicError(err)
}

func (b v1PrecommitSonicBridge) commitPrecommit(ctx context.Context, req v1PrecommitRequest) (v1PrecommitEvidence, error) {
	proof, err := b.adapter.CommitPrecommit(ctx, toSonicPrecommit(req))
	return fromSonicPrecommit(proof), precommitSonicError(err)
}

func (b v1PrecommitSonicBridge) verifyPrecommit(ctx context.Context, req v1PrecommitRequest) (v1PrecommitEvidence, error) {
	proof, err := b.adapter.VerifyPrecommit(ctx, toSonicPrecommit(req))
	return fromSonicPrecommit(proof), precommitSonicError(err)
}

func (b v1PrecommitSonicBridge) verifyDisclosure(ctx context.Context, req v1PrecommitRequest) (v1DisclosureEvidence, error) {
	proof, err := b.adapter.VerifyDisclosure(ctx, toSonicPrecommit(req))
	return v1DisclosureEvidence{Head: v1CheckpointFromSonic(proof.Checkpoint), QuorumAt: proof.QuorumAt,
		Cutoff: proof.Cutoff}, precommitSonicError(err)
}

func (b v1PrecommitSonicBridge) revealPrecommit(ctx context.Context, req v1PrecommitRequest, expected [32]byte) (v1RevealEvidence, error) {
	proof, err := b.adapter.RevealPrecommit(ctx, toSonicPrecommit(req), expected)
	return fromSonicPrecommitReveal(proof), precommitSonicError(err)
}

func (b v1PrecommitSonicBridge) verifyPrecommitReveal(ctx context.Context, req v1PrecommitRequest, expected [32]byte) (v1RevealEvidence, error) {
	proof, err := b.adapter.VerifyPrecommitReveal(ctx, toSonicPrecommit(req), expected)
	return fromSonicPrecommitReveal(proof), precommitSonicError(err)
}

type v1SonicPrecommitCapture struct {
	requests       []sonic.BondedV1PrecommitRequest
	revealHashes   []common.Hash
	quote          sonic.BondedV1PrecommitQuote
	commit, verify sonic.BondedV1PrecommitEvidence
	disclosure     sonic.BondedV1DisclosureEvidence
	reveal         sonic.BondedV1RevealEvidence
}

func (c *v1SonicPrecommitCapture) CheckPrecommit(_ context.Context, req sonic.BondedV1PrecommitRequest) (sonic.BondedV1PrecommitQuote, error) {
	c.requests = append(c.requests, req)
	return c.quote, nil
}

func (c *v1SonicPrecommitCapture) CommitPrecommit(_ context.Context, req sonic.BondedV1PrecommitRequest) (sonic.BondedV1PrecommitEvidence, error) {
	c.requests = append(c.requests, req)
	return c.commit, sonic.ErrBondedV1PrecommitUnconfirmed
}

func (c *v1SonicPrecommitCapture) VerifyPrecommit(_ context.Context, req sonic.BondedV1PrecommitRequest) (sonic.BondedV1PrecommitEvidence, error) {
	c.requests = append(c.requests, req)
	return c.verify, nil
}

func (c *v1SonicPrecommitCapture) VerifyDisclosure(_ context.Context, req sonic.BondedV1PrecommitRequest) (sonic.BondedV1DisclosureEvidence, error) {
	c.requests = append(c.requests, req)
	return c.disclosure, nil
}

func (c *v1SonicPrecommitCapture) RevealPrecommit(_ context.Context, req sonic.BondedV1PrecommitRequest, expected common.Hash) (sonic.BondedV1RevealEvidence, error) {
	c.requests = append(c.requests, req)
	c.revealHashes = append(c.revealHashes, expected)
	return sonic.BondedV1RevealEvidence{TxHash: c.reveal.TxHash}, sonic.ErrBondedV1PrecommitUnconfirmed
}

func (c *v1SonicPrecommitCapture) VerifyPrecommitReveal(_ context.Context, req sonic.BondedV1PrecommitRequest, expected common.Hash) (sonic.BondedV1RevealEvidence, error) {
	c.requests = append(c.requests, req)
	c.revealHashes = append(c.revealHashes, expected)
	return c.reveal, nil
}

func TestBondedV1PrecommitSonicBridgePreservesAttemptAndCanonicalEvidence(t *testing.T) {
	ctx := t.Context()
	job := v1JobRef{ChainID: 146, Version: 1, Genesis: [32]byte{1}, Marketplace: [20]byte{2}, JobID: [32]byte{3}}
	key := v1AttemptKey{Offer: v1OfferKey{Job: job, Offer: [32]byte{4}}, Miner: [20]byte{5}, Generation: 7}
	claim := v1ClaimRequest{Key: key, Proposal: [32]byte{6}, Replacement: true, Tx: [32]byte{7}}
	activation := v1Inclusion{Tx: [32]byte{8}}
	req := v1PrecommitRequest{Ready: v1Ready{Claim: claim, Approval: [32]byte{9}, Inputs: [32]byte{10}, Expires: 101,
		Signature: []byte{11}}, Activation: activation, DeliveryRef: [32]byte{12}, Digest: [32]byte{13}, Salt: [32]byte{14}, Margin: 5}
	commitTx, revealTx := common.Hash{15}, common.Hash{16}
	checkpoint := sonic.BondedV1Checkpoint{BlockNumber: 91, BlockHash: common.Hash{17}, Timestamp: 99}
	head := v1Checkpoint{Number: 91, Hash: [32]byte{17}, Time: 99}
	commitPosition := v1Inclusion{Number: 89, Block: [32]byte{18}, Tx: commitTx, TxIndex: 2, LogIndex: 3}
	revealPosition := v1Inclusion{Number: 90, Block: [32]byte{19}, Tx: revealTx, TxIndex: 4, LogIndex: 5}
	adapter := &v1SonicPrecommitCapture{
		quote:  sonic.BondedV1PrecommitQuote{Checkpoint: checkpoint, Commitment: common.Hash{20}, Deadline: 120},
		commit: sonic.BondedV1PrecommitEvidence{TxHash: commitTx},
		verify: sonic.BondedV1PrecommitEvidence{TxHash: commitTx, Checkpoint: checkpoint, Commitment: common.Hash{20},
			BlockNumber: commitPosition.Number, BlockHash: commitPosition.Block, TxIndex: commitPosition.TxIndex, LogIndex: commitPosition.LogIndex},
		disclosure: sonic.BondedV1DisclosureEvidence{Checkpoint: checkpoint, QuorumAt: 98, Cutoff: 111},
		reveal: sonic.BondedV1RevealEvidence{TxHash: revealTx, Digest: req.Digest, Checkpoint: checkpoint,
			BlockNumber: revealPosition.Number, BlockHash: revealPosition.Block, TxIndex: revealPosition.TxIndex, LogIndex: revealPosition.LogIndex},
	}
	bridge := v1PrecommitSonicBridge{adapter: adapter}
	quote, err := bridge.checkPrecommit(ctx, req)
	require.NoError(t, err)
	require.Equal(t, v1PrecommitQuote{Head: head, Commitment: [32]byte{20}, Deadline: 120}, quote)

	commit, err := bridge.commitPrecommit(ctx, req)
	require.ErrorIs(t, err, errV1PrecommitUnconfirmed)
	require.ErrorIs(t, err, sonic.ErrBondedV1PrecommitUnconfirmed)
	require.Equal(t, v1PrecommitEvidence{Tx: commitTx}, commit)
	req.Tx = commit.Tx
	verified, err := bridge.verifyPrecommit(ctx, req)
	require.NoError(t, err)
	require.Equal(t, v1PrecommitEvidence{Tx: commitTx, Head: head, Inclusion: commitPosition, Commitment: quote.Commitment}, verified)

	gate, err := bridge.verifyDisclosure(ctx, req)
	require.NoError(t, err)
	require.Equal(t, v1DisclosureEvidence{Head: head, QuorumAt: 98, Cutoff: 111}, gate)
	pendingReveal, err := bridge.revealPrecommit(ctx, req, [32]byte{})
	require.ErrorIs(t, err, errV1PrecommitUnconfirmed)
	require.Equal(t, v1RevealEvidence{Tx: revealTx}, pendingReveal)
	revealed, err := bridge.verifyPrecommitReveal(ctx, req, pendingReveal.Tx)
	require.NoError(t, err)
	require.Equal(t, v1RevealEvidence{Tx: revealTx, Head: head, Inclusion: revealPosition, Digest: req.Digest}, revealed)
	require.Equal(t, []common.Hash{{}, revealTx}, adapter.revealHashes)

	expected := sonic.BondedV1PrecommitRequest{Readiness: sonic.BondedV1ReadinessRequest{
		Claim: sonic.BondedV1ClaimRequest{Job: sonic.BondedV1JobRef{ChainID: job.ChainID, Genesis: job.Genesis,
			Version: job.Version, Marketplace: job.Marketplace, JobID: job.JobID}, Miner: key.Miner, Generation: key.Generation,
			Proposal: claim.Proposal, IsReplacement: true, TxHash: claim.Tx},
		Approval: req.Ready.Approval, Inputs: req.Ready.Inputs, ExpiresAt: req.Ready.Expires,
		Signature: req.Ready.Signature, ActivationTxHash: activation.Tx}, OfferID: key.Offer.Offer,
		DeliveryRef: req.DeliveryRef, Digest: req.Digest, Salt: req.Salt, InclusionMarginSeconds: req.Margin}
	require.Len(t, adapter.requests, 6)
	require.Equal(t, []sonic.BondedV1PrecommitRequest{expected, expected}, adapter.requests[:2])
	expected.TxHash = commitTx
	require.Equal(t, []sonic.BondedV1PrecommitRequest{expected, expected, expected, expected}, adapter.requests[2:])
}
