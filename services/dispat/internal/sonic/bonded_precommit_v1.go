//go:build !tinygo

package sonic

import (
	"context"
	"errors"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

const (
	bondedV1PrecommitOperation = "precommit"
	bondedV1RevealOperation    = "reveal"
	bondedV1SelectorBytes      = 4
)

var (
	errBondedV1Precommit  = errors.New("SONIC_V1_PRECOMMIT: Sonic tagged commitment evidence refused")
	errBondedV1Disclosure = errors.New("SONIC_V1_DISCLOSURE: Sonic disclosure evidence refused")
)

// ErrBondedV1PrecommitUnconfirmed means the exact signed candidate still lacks a confirmed receipt.
var ErrBondedV1PrecommitUnconfirmed = errBondedV1Unconfirmed

// BondedV1PrecommitRequest carries a private opening already saved with the
// offer's encrypted result. TxHash, once known, is the exact precommit candidate.
// InclusionMarginSeconds is the caller's validated next-inclusion allowance.
type BondedV1PrecommitRequest struct {
	Readiness                                  BondedV1ReadinessRequest
	OfferID, DeliveryRef, Digest, Salt, TxHash common.Hash
	InclusionMarginSeconds                     uint64
}

// BondedV1PrecommitQuote is the live tagged reserve and its next append quote.
type BondedV1PrecommitQuote struct {
	Checkpoint          BondedV1Checkpoint
	Commitment          common.Hash
	NextRank            int
	Deadline            uint64
	ReserveWei, RankWei *big.Int
}

// BondedV1PrecommitEvidence proves the actual zero-based append rank, its
// converted lock, and any subsequent authenticated retirement.
type BondedV1PrecommitEvidence struct {
	Checkpoint                      BondedV1Checkpoint
	TxHash, Commitment, BlockHash   common.Hash
	BlockNumber                     uint64
	TxIndex, LogIndex               uint
	Rank                            int
	ReserveWei, LockWei, SurplusWei *big.Int
	IsRetired                       bool
}

// BondedV1DisclosureEvidence describes a canonical frozen roster's window.
type BondedV1DisclosureEvidence struct {
	Checkpoint       BondedV1Checkpoint
	QuorumAt, Cutoff uint64
}

// BondedV1RevealEvidence proves the exact included opening on its confirmed chain.
type BondedV1RevealEvidence struct {
	Checkpoint                BondedV1Checkpoint
	TxHash, Digest, BlockHash common.Hash
	BlockNumber               uint64
	TxIndex, LogIndex         uint
}

func (r BondedV1PrecommitRequest) validate() error {
	if r.Readiness.Claim.Generation == 0 || r.Readiness.Claim.TxHash == (common.Hash{}) ||
		r.Readiness.ActivationTxHash == (common.Hash{}) || r.OfferID == (common.Hash{}) ||
		r.DeliveryRef == (common.Hash{}) || r.Digest == (common.Hash{}) || r.Salt == (common.Hash{}) {
		return fmt.Errorf("%w: a saved activation, offer, encrypted result and opening are required", errBondedV1Precommit)
	}
	return nil
}

func (a *BondedV1Adapter) precommitHash(r BondedV1PrecommitRequest) common.Hash {
	claim := r.Readiness.Claim
	input := a.market.PackComputeCommitment(claim.Job.JobID, claim.Miner, r.Digest, r.Salt)
	return crypto.Keccak256Hash(common.BigToHash(a.approved.chainID).Bytes(),
		common.BytesToHash(claim.Job.Marketplace.Bytes()).Bytes(), input[bondedV1SelectorBytes:])
}

func (r BondedV1PrecommitRequest) operation(operation string) bondedV1IntentKey {
	claim := r.Readiness.Claim
	return bondedV1IntentKey{Job: claim.Job, Miner: claim.Miner, Generation: claim.Generation, Operation: operation}
}

// The journal source binds the offer and encrypted artifact to its preceding
// on-chain operation. The key stays fixed for one operation per generation,
// so changing the local identity cannot bypass an existing receipt's guard.
func (r BondedV1PrecommitRequest) operationSource(predecessor common.Hash) common.Hash {
	return crypto.Keccak256Hash(predecessor[:], r.OfferID[:], r.DeliveryRef[:])
}

func (a *BondedV1Adapter) precommitSend(r BondedV1PrecommitRequest) bondedV1Send {
	return bondedV1Send{
		key: r.operation(bondedV1PrecommitOperation), sourceClaim: r.operationSource(r.Readiness.ActivationTxHash), expectedTx: r.TxHash,
		input: a.market.PackCommitResult(r.Readiness.Claim.Job.JobID, a.precommitHash(r)),
		check: func(ctx context.Context, view bondedV1View) error {
			_, err := view.precommitQuote(ctx, r)
			return err
		},
	}
}

// CheckPrecommit verifies the current execution and every still-reachable rank.
func (a *BondedV1Adapter) CheckPrecommit(ctx context.Context, request BondedV1PrecommitRequest) (BondedV1PrecommitQuote, error) {
	if err := request.validate(); err != nil {
		return BondedV1PrecommitQuote{}, err
	}
	view, err := a.admissionView(ctx, request.Readiness.Claim.attempt())
	if err != nil {
		return BondedV1PrecommitQuote{}, err
	}
	return view.precommitQuote(ctx, request)
}

// CommitPrecommit submits or reconciles the saved opening through the shared
// signer journal. An ambiguous send returns the exact candidate hash.
func (a *BondedV1Adapter) CommitPrecommit(ctx context.Context, request BondedV1PrecommitRequest) (BondedV1PrecommitEvidence, error) {
	if err := request.validate(); err != nil {
		return BondedV1PrecommitEvidence{}, err
	}
	view, hash, err := a.sendIntent(ctx, a.precommitSend(request))
	if err != nil {
		return BondedV1PrecommitEvidence{TxHash: hash}, err
	}
	request.TxHash = hash
	proof, err := view.precommitInclusion(ctx, request)
	if err != nil {
		proof.TxHash = hash
	}
	return proof, err
}

// VerifyPrecommit authenticates a saved candidate and its confirmed conversion.
func (a *BondedV1Adapter) VerifyPrecommit(ctx context.Context, request BondedV1PrecommitRequest) (BondedV1PrecommitEvidence, error) {
	view, err := a.savedPrecommitView(ctx, &request)
	if err != nil {
		return BondedV1PrecommitEvidence{}, err
	}
	proof, err := view.precommitInclusion(ctx, request)
	if err != nil {
		proof.TxHash = request.TxHash
	}
	return proof, err
}

func (a *BondedV1Adapter) savedPrecommitView(ctx context.Context, request *BondedV1PrecommitRequest) (bondedV1View, error) {
	if err := request.validate(); err != nil {
		return bondedV1View{}, err
	}
	hash, err := a.savedPrecommitHash(ctx, a.precommitSend(*request))
	if err != nil {
		return bondedV1View{}, err
	}
	request.TxHash = hash
	return a.admissionView(ctx, request.Readiness.Claim.attempt())
}

func (a *BondedV1Adapter) savedPrecommitHash(ctx context.Context, send bondedV1Send) (common.Hash, error) {
	if err := a.validJob(send.key.Job); err != nil {
		return common.Hash{}, err
	}
	path, unlock, err := a.lockSigner(ctx, send.key.Miner)
	if err != nil {
		return common.Hash{}, err
	}
	defer unlock()
	return readBondedV1PrecommitHash(path, send)
}

func readBondedV1PrecommitHash(path string, send bondedV1Send) (common.Hash, error) {
	journal, err := readBondedV1IntentJournal(path, send.key)
	if err != nil {
		return common.Hash{}, err
	}
	intent, present, err := journal.intent(send.key)
	if err != nil {
		return common.Hash{}, err
	}
	if !present {
		return common.Hash{}, fmt.Errorf("%w: no local intent for the supplied transaction", errBondedV1Transaction)
	}
	tx, err := send.signed(intent)
	if err != nil {
		return common.Hash{}, err
	}
	return tx.Hash(), nil
}

// VerifyDisclosure is the common confirmed roster and deadline gate before
// publishing the digest or sending an on-chain opening.
func (a *BondedV1Adapter) VerifyDisclosure(ctx context.Context, request BondedV1PrecommitRequest) (BondedV1DisclosureEvidence, error) {
	view, err := a.savedPrecommitView(ctx, &request)
	if err != nil {
		return BondedV1DisclosureEvidence{}, err
	}
	window, err := view.precommitDisclosure(ctx, bondedV1DisclosureCheck{request: request})
	if err != nil {
		return BondedV1DisclosureEvidence{}, err
	}
	if err := view.precommitInclusionWindow(ctx, window.Cutoff, request.InclusionMarginSeconds); err != nil {
		return BondedV1DisclosureEvidence{}, fmt.Errorf("%w: %w", errBondedV1Disclosure, err)
	}
	return window, nil
}

func (a *BondedV1Adapter) revealPrecommitSend(r BondedV1PrecommitRequest, revealHash common.Hash) bondedV1Send {
	return bondedV1Send{
		key: r.operation(bondedV1RevealOperation), sourceClaim: r.operationSource(r.TxHash), expectedTx: revealHash,
		input: a.market.PackReveal(r.Readiness.Claim.Job.JobID, r.Digest, r.Salt),
		check: func(ctx context.Context, view bondedV1View) error {
			path, err := a.client.journalPath(r.Readiness.Claim.Miner.Hex() + ".pending")
			if err != nil {
				return err
			}
			if _, err := readBondedV1PrecommitHash(path, a.precommitSend(r)); err != nil {
				return err
			}
			window, err := view.precommitDisclosure(ctx, bondedV1DisclosureCheck{request: r, requireUnrevealed: true})
			if err != nil {
				return err
			}
			if err := view.precommitInclusionWindow(ctx, window.Cutoff, r.InclusionMarginSeconds); err != nil {
				return fmt.Errorf("%w: %w", errBondedV1Disclosure, err)
			}
			return nil
		},
	}
}

// RevealPrecommit sends the saved opening after checking the disclosure gate
// under the shared signer lock. An ambiguous send returns its candidate hash.
func (a *BondedV1Adapter) RevealPrecommit(ctx context.Context, request BondedV1PrecommitRequest, expectedRevealTx common.Hash) (BondedV1RevealEvidence, error) {
	if err := request.validate(); err != nil {
		return BondedV1RevealEvidence{}, err
	}
	commitHash, err := a.savedPrecommitHash(ctx, a.precommitSend(request))
	if err != nil {
		return BondedV1RevealEvidence{}, err
	}
	request.TxHash = commitHash
	send := a.revealPrecommitSend(request, expectedRevealTx)
	view, hash, err := a.sendIntent(ctx, send)
	if err != nil {
		return BondedV1RevealEvidence{TxHash: hash}, err
	}
	proof, err := view.precommitReveal(ctx, request, hash)
	if err != nil {
		proof.TxHash = hash
	}
	return proof, err
}

// VerifyPrecommitReveal proves the prior signed opening without signing or broadcasting.
func (a *BondedV1Adapter) VerifyPrecommitReveal(ctx context.Context, request BondedV1PrecommitRequest, revealTx common.Hash) (BondedV1RevealEvidence, error) {
	view, err := a.savedPrecommitView(ctx, &request)
	if err != nil {
		return BondedV1RevealEvidence{}, err
	}
	hash, err := a.savedPrecommitHash(ctx, a.revealPrecommitSend(request, revealTx))
	if err != nil {
		return BondedV1RevealEvidence{}, err
	}
	proof, err := view.precommitReveal(ctx, request, hash)
	if err != nil {
		proof.TxHash = hash
	}
	return proof, err
}
