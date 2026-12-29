//go:build !tinygo

package sonic

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	v1 "github.com/yohimik/dispat/services/dispat/internal/sonic/bindings/v1"
)

const (
	bondedV1ProposalDomain  = "dispat.sonic.v1.proposal\x00"
	bondedV1SignatureOffset = 27
)

var (
	errBondedV1Selection   = errors.New("SONIC_V1_SELECTION: Sonic deployment selection refused")
	errBondedV1Claim       = errors.New("SONIC_V1_CLAIM: Sonic claim evidence refused")
	errBondedV1Readiness   = errors.New("SONIC_V1_READINESS: Sonic readiness refused")
	errBondedV1Admission   = errors.New("SONIC_V1_ADMISSION: Sonic admission no longer available")
	errBondedV1Transaction = errors.New("SONIC_V1_TRANSACTION: Sonic transaction evidence refused")
)

// BondedV1JobRef qualifies a job with the approved deployment's identity.
type BondedV1JobRef struct {
	ChainID     uint64
	Genesis     common.Hash
	Version     uint16
	Marketplace common.Address
	JobID       common.Hash
}

// BondedV1Creation names an approved contract and its direct creation transaction.
type BondedV1Creation struct {
	Address common.Address
	TxHash  common.Hash
}

// BondedV1Deployment is an injected approved V1 record. Data returned by an
// endpoint cannot serve as its own approval.
type BondedV1Deployment struct {
	ChainID                       uint64
	Genesis                       common.Hash
	Marketplace, Jury             BondedV1Creation
	Settlement, Admission         BondedV1Creation
	TimeoutCharge                 BondedV1Creation
	Escrow, Reputation, Stake     common.Address
	Treasury                      common.Address
	CommissionKind                uint8
	CommissionValue, BondedTiming *big.Int
	ChargeBps, CommitterShareBps  uint16
	BondedTerms                   common.Hash
}

// BondedV1Registry holds injected approved records for private native routing.
type BondedV1Registry []BondedV1Deployment

// BondedV1Checkpoint is the confirmed chain block used for an evidence read.
type BondedV1Checkpoint struct {
	BlockNumber uint64
	BlockHash   common.Hash
	Timestamp   uint64
}

// BondedV1Admission is native assignment and timing state at one checkpoint.
// Available classes express shared capacity, time, funding and eligibility.
// The current assignment phase and generation separately govern a new claim.
type BondedV1Admission struct {
	Checkpoint                                           BondedV1Checkpoint
	Generation, Deadline, FirstCommitAt, ExpiresAt       uint64
	Phase                                                AssignmentPhase
	Client                                               common.Address
	JobStatus                                            string
	IsTerminal, IsAdmissionOpen                          bool
	OriginalAvailable, ReplacementAvailable              bool
	ActivationSeconds, TimeoutSeconds, CommitmentSeconds uint64
	ExecutionSeconds, PairingSeconds                     uint64
	ReserveWei                                           *big.Int
}

// BondedV1ClaimRequest binds the class and immutable proposal to one generation.
// An inclusion check also requires the transaction hash obtained from the chain.
type BondedV1ClaimRequest struct {
	Job           BondedV1JobRef
	Miner         common.Address
	Generation    uint64
	Proposal      common.Hash
	IsReplacement bool
	TxHash        common.Hash
}

// BondedV1Claim is evidence for a current reserved assignment.
type BondedV1Claim struct {
	Request           BondedV1ClaimRequest
	Checkpoint        BondedV1Checkpoint
	Admission         BondedV1Admission
	BlockNumber       uint64
	BlockHash         common.Hash
	TxIndex, LogIndex uint
	Deadline          uint64
}

// BondedV1ReadinessRequest binds the project approval and the miner's verified
// usable inputs. The caller authenticates the Git records before supplying them.
type BondedV1ReadinessRequest struct {
	Claim            BondedV1ClaimRequest
	Approval, Inputs common.Hash
	ExpiresAt        uint64
	Signature        []byte
	ActivationTxHash common.Hash
}

// BondedV1Activation proves the exact included activation and its executing tag.
type BondedV1Activation struct {
	TxHash            common.Hash
	Checkpoint        BondedV1Checkpoint
	Admission         BondedV1Admission
	BlockNumber       uint64
	BlockHash         common.Hash
	TxIndex, LogIndex uint
	Deadline          uint64
	ReserveWei        *big.Int
}

type bondedV1Backend interface {
	bondedDeploymentReaderV1
	FilterLogs(context.Context, ethereum.FilterQuery) ([]types.Log, error)
	TransactionByHash(context.Context, common.Hash) (*types.Transaction, bool, error)
	SendTransaction(context.Context, *types.Transaction) error
}

// BondedV1Adapter is available only through explicit private injection. It uses
// the existing Sonic client's endpoint, signer and nonce and budget journals.
type BondedV1Adapter struct {
	client   *Client
	backend  bondedV1Backend
	approved bondedDeploymentRecordV1
	identity BondedV1JobRef
	market   *v1.Marketplace
	escrow   *v1.Escrow
	vault    *v1.Stake
	prepare  func(context.Context, *ecdsa.PrivateKey, []byte) (*types.Transaction, error)
}

// NewBondedV1Adapter resolves the configured chain and marketplace only among
// injected approved records and verifies that deployment before returning it.
func NewBondedV1Adapter(ctx context.Context, client *Client, registry BondedV1Registry) (*BondedV1Adapter, error) {
	if client == nil || client.rpc == nil {
		return nil, errBondedV1Selection
	}
	return newBondedV1Adapter(ctx, client, registry, client.rpc)
}

func newBondedV1Adapter(ctx context.Context, client *Client, registry BondedV1Registry, backend bondedV1Backend) (*BondedV1Adapter, error) {
	if backend == nil {
		return nil, errBondedV1Selection
	}
	adapter, err := selectBondedV1(client, registry)
	if err != nil {
		return nil, err
	}
	adapter.backend = backend
	if _, err := adapter.checkpoint(ctx); err != nil {
		return nil, err
	}
	return adapter, nil
}

func selectBondedV1(client *Client, registry BondedV1Registry) (*BondedV1Adapter, error) {
	if client == nil || client.chainID == nil || !client.chainID.IsUint64() || client.chainID.Sign() <= 0 {
		return nil, errBondedV1Selection
	}
	var approved *BondedV1Deployment
	for _, record := range registry {
		if record.ChainID != client.chainID.Uint64() || record.Marketplace.Address != client.market {
			continue
		}
		if approved != nil {
			return nil, fmt.Errorf("%w: ambiguous approved record for %s", errBondedV1Selection, client.market.Hex())
		}
		approved = &record
	}
	if approved == nil {
		return nil, fmt.Errorf("%w: no approved V1 deployment for %s", errBondedV1Selection, client.market.Hex())
	}
	a := &BondedV1Adapter{
		client: client, backend: client.rpc, approved: approved.verifierRecord(),
		identity: BondedV1JobRef{ChainID: approved.ChainID, Genesis: approved.Genesis, Version: bondedTimeoutProtocolVersionV1, Marketplace: client.market},
		market:   v1.NewMarketplace(), escrow: v1.NewEscrow(), vault: v1.NewStake(),
	}
	a.prepare = a.prepareTransaction
	return a, nil
}

func (d BondedV1Deployment) verifierRecord() bondedDeploymentRecordV1 {
	return bondedDeploymentRecordV1{
		chainID: new(big.Int).SetUint64(d.ChainID), genesis: d.Genesis,
		marketplace: d.Marketplace.verifierRecord(), jury: d.Jury.verifierRecord(),
		settlement: d.Settlement.verifierRecord(), admission: d.Admission.verifierRecord(),
		timeoutCharge: d.TimeoutCharge.verifierRecord(), escrow: d.Escrow, reputation: d.Reputation, stake: d.Stake,
		terms: bondedTimeoutTermsV1{
			treasury: d.Treasury, commissionKind: d.CommissionKind, commissionValue: copyBondedV1Number(d.CommissionValue),
			chargeBps: d.ChargeBps, committerShareBps: d.CommitterShareBps, packedTiming: copyBondedV1Number(d.BondedTiming), bondedTerms: d.BondedTerms,
		},
	}
}

func (c BondedV1Creation) verifierRecord() bondedCreationV1 {
	return bondedCreationV1{address: c.Address, transaction: c.TxHash}
}

func copyBondedV1Number(n *big.Int) *big.Int {
	if n == nil {
		return nil
	}
	return new(big.Int).Set(n)
}

// JournalDir returns the existing private journal directory for local exchange
// records. Callers create appropriately scoped state only when participating.
func (a *BondedV1Adapter) JournalDir() (string, error) { return a.client.journalDir() }

// BondedTerms returns the approved immutable V1 terms commitment.
func (a *BondedV1Adapter) BondedTerms() common.Hash { return a.approved.terms.bondedTerms }

func (a *BondedV1Adapter) validJob(ref BondedV1JobRef) error {
	identity := ref
	identity.JobID = common.Hash{}
	if identity != a.identity || ref.JobID == (common.Hash{}) {
		return fmt.Errorf("%w: job does not name this approved V1 deployment", errBondedV1Selection)
	}
	return nil
}

func (a *BondedV1Adapter) checkpoint(ctx context.Context) (BondedV1Checkpoint, error) {
	deployment, err := verifyBondedDeploymentV1(ctx, a.backend, a.approved)
	if err != nil {
		return BondedV1Checkpoint{}, err
	}
	checkpoint := BondedV1Checkpoint{BlockNumber: deployment.checkpoint.blockNumber, BlockHash: deployment.checkpoint.blockHash}
	header, err := a.checkpointHeader(ctx, checkpoint)
	if err != nil {
		return BondedV1Checkpoint{}, err
	}
	checkpoint.Timestamp = header.Time
	return checkpoint, nil
}

func (a *BondedV1Adapter) checkpointHeader(ctx context.Context, at BondedV1Checkpoint) (*types.Header, error) {
	header, err := readBondedHeaderV1(ctx, a.backend, at.BlockNumber)
	if err != nil {
		return nil, err
	}
	if header.Hash() != at.BlockHash {
		return nil, fmt.Errorf("%w: confirmed block %d changed", errBondedDeploymentCanonicalV1, at.BlockNumber)
	}
	return header, nil
}

// SignProposal binds the miner wallet to the immutable, versioned proposal body.
func (a *BondedV1Adapter) SignProposal(ref BondedV1JobRef, bodyHash common.Hash) ([]byte, error) {
	if err := a.validJob(ref); err != nil {
		return nil, err
	}
	if bodyHash == (common.Hash{}) {
		return nil, errBondedV1Claim
	}
	key, err := a.client.signer()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), rpcTimeout)
	defer cancel()
	if err := a.bindSigner(ctx, key); err != nil {
		return nil, err
	}
	return signBondedV1Digest(bondedV1ProposalDigest(ref, bodyHash), key)
}

// IsValidBondedV1Proposal checks the proposal's wallet binding. Git signature
// and proposal contents are authenticated independently by the caller.
func IsValidBondedV1Proposal(ref BondedV1JobRef, miner common.Address, bodyHash common.Hash, signature []byte) bool {
	return ref.Version == bondedTimeoutProtocolVersionV1 && ref.ChainID != 0 && ref.Genesis != (common.Hash{}) &&
		ref.Marketplace != (common.Address{}) && ref.JobID != (common.Hash{}) && bodyHash != (common.Hash{}) &&
		miner != (common.Address{}) && bondedV1RecoveredAddress(bondedV1ProposalDigest(ref, bodyHash), signature) == miner
}

func bondedV1ProposalDigest(ref BondedV1JobRef, bodyHash common.Hash) common.Hash {
	return crypto.Keccak256Hash([]byte(bondedV1ProposalDomain), bondedUintWordV1(ref.ChainID).Bytes(), ref.Genesis[:],
		bondedUintWordV1(uint64(ref.Version)).Bytes(), ref.Marketplace[:], ref.JobID[:], bodyHash[:])
}

func signBondedV1Digest(digest common.Hash, key *ecdsa.PrivateKey) ([]byte, error) {
	signature, err := crypto.Sign(digest[:], key)
	if err != nil {
		return nil, err
	}
	signature[crypto.RecoveryIDOffset] += bondedV1SignatureOffset
	return signature, nil
}

func bondedV1RecoveredAddress(digest common.Hash, signature []byte) common.Address {
	if len(signature) != crypto.SignatureLength || signature[crypto.RecoveryIDOffset] < bondedV1SignatureOffset {
		return common.Address{}
	}
	canonical := bytes.Clone(signature)
	canonical[crypto.RecoveryIDOffset] -= bondedV1SignatureOffset
	r := new(big.Int).SetBytes(canonical[:crypto.DigestLength])
	s := new(big.Int).SetBytes(canonical[crypto.DigestLength:crypto.RecoveryIDOffset])
	if !crypto.ValidateSignatureValues(canonical[crypto.RecoveryIDOffset], r, s, true) {
		return common.Address{}
	}
	public, err := crypto.SigToPub(digest[:], canonical)
	if err != nil {
		return common.Address{}
	}
	return crypto.PubkeyToAddress(*public)
}
