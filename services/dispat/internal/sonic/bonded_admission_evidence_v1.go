//go:build !tinygo

package sonic

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/big"
	"slices"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	v1 "github.com/yohimik/dispat/services/dispat/internal/sonic/bindings/v1"
)

var (
	errBondedV1Unconfirmed  = errors.New("SONIC_V1_CANONICAL: Sonic V1 transaction is awaiting confirmation")
	errBondedV1ReceiptAhead = fmt.Errorf("%w: receipt is above the confirmed checkpoint", errBondedV1Unconfirmed)
	bondedV1AssignedEvent   = crypto.Keccak256Hash([]byte("Assigned(bytes32,address,uint64)"))
	bondedV1ReservedEvent   = crypto.Keccak256Hash([]byte("ExecutionReserved(bytes32,address,uint256)"))
)

type bondedV1Inclusion struct {
	transaction *types.Transaction
	receipt     *types.Receipt
	sender      common.Address
	timestamp   uint64
}

func (view bondedV1View) inclusion(ctx context.Context, hash common.Hash) (bondedV1Inclusion, error) {
	a := view.adapter
	receipt, err := a.backend.TransactionReceipt(ctx, hash)
	if errors.Is(err, ethereum.NotFound) || (err == nil && receipt == nil) {
		return bondedV1Inclusion{}, errBondedV1Unconfirmed
	}
	if err != nil {
		return bondedV1Inclusion{}, bondedDeploymentReadErrorV1("V1 transaction receipt", err)
	}
	if !isMinedReceipt(hash, receipt) || !receipt.BlockNumber.IsUint64() || receipt.BlockNumber.Sign() <= 0 {
		return bondedV1Inclusion{}, fmt.Errorf("%w: malformed transaction receipt", errBondedV1Transaction)
	}
	number := receipt.BlockNumber.Uint64()
	if number > view.at.BlockNumber {
		return bondedV1Inclusion{}, errBondedV1ReceiptAhead
	}
	header, err := readBondedHeaderV1(ctx, a.backend, number)
	if err != nil {
		return bondedV1Inclusion{}, err
	}
	if header.Hash() != receipt.BlockHash || (number == view.at.BlockNumber && receipt.BlockHash != view.at.BlockHash) {
		return bondedV1Inclusion{}, fmt.Errorf("%w: V1 receipt is outside its confirmed block", errBondedDeploymentCanonicalV1)
	}
	tx, err := a.backend.TransactionInBlock(ctx, receipt.BlockHash, receipt.TransactionIndex)
	if err != nil {
		return bondedV1Inclusion{}, bondedDeploymentReadErrorV1("V1 included transaction", err)
	}
	if tx == nil || tx.Hash() != hash || !tx.Protected() || tx.ChainId().Cmp(a.approved.chainID) != 0 {
		return bondedV1Inclusion{}, fmt.Errorf("%w: included transaction differs from the V1 receipt", errBondedV1Transaction)
	}
	sender, err := types.Sender(types.LatestSignerForChainID(a.approved.chainID), tx)
	if err != nil {
		return bondedV1Inclusion{}, fmt.Errorf("%w: included transaction has no verified sender", errBondedV1Transaction)
	}
	return bondedV1Inclusion{transaction: tx, receipt: receipt, sender: sender, timestamp: header.Time}, nil
}

type bondedV1Event struct {
	contract common.Address
	topic    common.Hash
	attempt  bondedV1Attempt
}

func (i bondedV1Inclusion) event(want bondedV1Event) (*types.Log, error) {
	var matched *types.Log
	miner := bondedAddressWordV1(want.attempt.miner)
	for _, log := range i.receipt.Logs {
		if log == nil || log.Address != want.contract || len(log.Topics) == 0 || log.Topics[0] != want.topic {
			continue
		}
		if len(log.Topics) != 3 || log.Topics[1] != want.attempt.job.JobID || log.Topics[2] != miner || matched != nil || log.Removed ||
			log.TxHash != i.receipt.TxHash || log.BlockHash != i.receipt.BlockHash || log.BlockNumber != i.receipt.BlockNumber.Uint64() || log.TxIndex != i.receipt.TransactionIndex {
			return nil, fmt.Errorf("%w: ambiguous or mismatched V1 receipt event", errBondedV1Transaction)
		}
		matched = log
	}
	if matched == nil {
		return nil, fmt.Errorf("%w: matching V1 receipt event is missing", errBondedV1Transaction)
	}
	return matched, nil
}

func (i bondedV1Inclusion) matches(contract, sender common.Address, input []byte) bool {
	return i.sender == sender && i.transaction.To() != nil && *i.transaction.To() == contract &&
		i.transaction.Value().Sign() == 0 && bytes.Equal(i.transaction.Data(), input)
}

func (r BondedV1ClaimRequest) attempt() bondedV1Attempt {
	return bondedV1Attempt{job: r.Job, miner: r.Miner}
}

// VerifyClaim authenticates the protected direct claim and canonical history
// for the currently reserved generation, including its original class.
func (a *BondedV1Adapter) VerifyClaim(ctx context.Context, request BondedV1ClaimRequest) (BondedV1Claim, error) {
	view, err := a.admissionView(ctx, request.attempt())
	if err != nil {
		return BondedV1Claim{}, err
	}
	return view.claim(ctx, request)
}

func (view bondedV1View) claim(ctx context.Context, request BondedV1ClaimRequest) (BondedV1Claim, error) {
	a, attempt := view.adapter, request.attempt()
	if request.Generation == 0 || request.TxHash == (common.Hash{}) || request.Proposal == (common.Hash{}) {
		return BondedV1Claim{}, fmt.Errorf("%w: missing claim identity", errBondedV1Claim)
	}
	admission, err := view.admission(ctx, attempt)
	if err != nil {
		return BondedV1Claim{}, err
	}
	if !admission.IsAdmissionOpen || admission.Phase != PhaseReserved || admission.Generation != request.Generation ||
		admission.Deadline <= view.at.Timestamp || !admission.allowsClass(request.IsReplacement) {
		return BondedV1Claim{}, fmt.Errorf("%w: the reserved generation or its class is unavailable", errBondedV1Claim)
	}
	market, id := a.identity.Marketplace, request.Job.JobID
	created, err := readBondedV1(ctx, view, bondedV1Call[uint64]{market, a.market.PackCreatedBlock(id), a.market.UnpackCreatedBlock})
	if err != nil {
		return BondedV1Claim{}, err
	}
	if created == 0 || created > view.at.BlockNumber {
		return BondedV1Claim{}, fmt.Errorf("%w: job creation block is outside its confirmed history", errBondedV1Claim)
	}
	history, inclusion, err := view.claimHistory(ctx, request, created)
	if err != nil {
		return BondedV1Claim{}, err
	}
	checkpoint := bondedClaimCheckpointV1{blockNumber: view.at.BlockNumber, blockHash: view.at.BlockHash}
	state := bondedClaimStateV1{
		domain: a.domain(), checkpoint: checkpoint, chainTimestamp: view.at.Timestamp, creationBlock: created,
		generation: admission.Generation, claimDeadline: admission.Deadline, jobID: id, miner: request.Miner,
		assignmentPhase: admission.Phase, isJobOpen: admission.JobStatus == bondedV1StatusNames[bondedV1StatusOpen], isAdmissionOpen: admission.IsAdmissionOpen,
	}
	claim, err := verifyBondedClaimV1(state, bondedClaimHistoryV1{checkpoint: checkpoint, claims: history}, bondedClaimInclusionV1{
		transaction: inclusion.transaction, receipt: inclusion.receipt, sender: inclusion.sender,
	})
	if err != nil {
		return BondedV1Claim{}, fmt.Errorf("%w: %w", errBondedV1Claim, err)
	}
	if claim.proposal != request.Proposal || claim.isReplacement != request.IsReplacement {
		return BondedV1Claim{}, fmt.Errorf("%w: transaction binds a different proposal or class", errBondedV1Claim)
	}
	if _, err := a.checkpointHeader(ctx, view.at); err != nil {
		return BondedV1Claim{}, err
	}
	latest := history[len(history)-1]
	return BondedV1Claim{Request: request, Checkpoint: view.at, Admission: admission, BlockNumber: latest.BlockNumber,
		BlockHash: latest.BlockHash, TxIndex: latest.TxIndex, LogIndex: latest.Index, Deadline: admission.Deadline}, nil
}

func (view bondedV1View) claimHistory(ctx context.Context, request BondedV1ClaimRequest, created uint64) ([]types.Log, bondedV1Inclusion, error) {
	var history []types.Log
	var requested bondedV1Inclusion
	want := bondedV1Event{request.Job.Marketplace, bondedClaimedEventV1, request.attempt()}
	end := view.at.BlockNumber
	for from := created; ; {
		last := from + min(end-from, logPageBlocks-1)
		page, err := view.adapter.backend.FilterLogs(ctx, ethereum.FilterQuery{
			FromBlock: new(big.Int).SetUint64(from), ToBlock: new(big.Int).SetUint64(last),
			Addresses: []common.Address{want.contract}, Topics: [][]common.Hash{{want.topic}, {request.Job.JobID}, {bondedAddressWordV1(request.Miner)}},
		})
		if err != nil {
			return nil, bondedV1Inclusion{}, bondedDeploymentReadErrorV1("V1 claim history page", err)
		}
		for _, log := range page {
			if log.BlockNumber < from || log.BlockNumber > last || uint64(len(history)) >= request.Generation {
				return nil, bondedV1Inclusion{}, fmt.Errorf("%w: unexpected event in claim page", errBondedV1Claim)
			}
			included, err := view.inclusion(ctx, log.TxHash)
			if err != nil {
				return nil, bondedV1Inclusion{}, err
			}
			event, err := included.event(want)
			tx := included.transaction
			if err != nil || included.receipt.Status != types.ReceiptStatusSuccessful || included.sender != request.Miner ||
				tx.To() == nil || *tx.To() != want.contract || tx.Value().Sign() != 0 || len(log.Data) != 0 ||
				log.Address != event.Address || log.TxHash != event.TxHash || log.BlockHash != event.BlockHash ||
				log.BlockNumber != event.BlockNumber || log.TxIndex != event.TxIndex || log.Index != event.Index || log.Removed ||
				!bytes.Equal(log.Data, event.Data) || !slices.Equal(log.Topics, event.Topics) {
				return nil, bondedV1Inclusion{}, fmt.Errorf("%w: filtered event differs from its canonical claim receipt", errBondedV1Claim)
			}
			history = append(history, *event)
			if log.TxHash == request.TxHash {
				requested = included
			}
		}
		if last == end {
			break
		}
		from = last + 1
	}
	return history, requested, nil
}

func (a *BondedV1Adapter) domain() bondedReadinessDomainV1 {
	return bondedReadinessDomainV1{chainID: a.approved.chainID, marketplace: a.identity.Marketplace, bondedTerms: a.approved.terms.bondedTerms}
}

func (r BondedV1ReadinessRequest) contractTuple() v1.DispatBondedAdmissionV1Readiness {
	return v1.DispatBondedAdmissionV1Readiness{
		Generation: r.Claim.Generation, ExpiresAt: r.ExpiresAt, Proposal: r.Claim.Proposal,
		Approval: r.Approval, Inputs: r.Inputs, Replacement: r.Claim.IsReplacement,
	}
}

func (view bondedV1View) readiness(ctx context.Context, request BondedV1ReadinessRequest) (BondedV1Claim, common.Hash, error) {
	claim, err := view.claim(ctx, request.Claim)
	if err != nil {
		return BondedV1Claim{}, common.Hash{}, err
	}
	r := claim.Request
	proved := bondedReadinessClaimV1{jobID: r.Job.JobID, miner: r.Miner, generation: r.Generation, proposal: r.Proposal, isReplacement: r.IsReplacement}
	digest, err := hashBondedReadinessV1(view.adapter.domain(), bondedReadinessV1{
		claim: proved, expiresAt: request.ExpiresAt, approval: request.Approval, inputs: request.Inputs,
	}, bondedReadinessEvidenceV1{
		claim: proved, chainTimestamp: view.at.Timestamp, claimDeadline: claim.Deadline, isReserved: true,
		approval: request.Approval, usableInputs: request.Inputs,
	})
	if err != nil {
		return BondedV1Claim{}, common.Hash{}, fmt.Errorf("%w: %w", errBondedV1Readiness, err)
	}
	return claim, digest, nil
}

// SignReadiness authorizes the checked V1 claim as the EOA job client. The
// caller first verifies the project approval and miner's input acknowledgment.
func (a *BondedV1Adapter) SignReadiness(ctx context.Context, request BondedV1ReadinessRequest) ([]byte, error) {
	view, err := a.admissionView(ctx, request.Claim.attempt())
	if err != nil {
		return nil, err
	}
	claim, digest, err := view.readiness(ctx, request)
	if err != nil {
		return nil, err
	}
	key, err := a.client.signer()
	if err != nil {
		return nil, err
	}
	if crypto.PubkeyToAddress(key.PublicKey) != claim.Admission.Client {
		return nil, fmt.Errorf("%w: signer is not the job client", errBondedV1Readiness)
	}
	if err := view.requireEOA(ctx, claim.Admission.Client); err != nil {
		return nil, err
	}
	if err := a.bindSigner(ctx, key); err != nil {
		return nil, err
	}
	if _, err := a.checkpointHeader(ctx, view.at); err != nil {
		return nil, err
	}
	return signBondedV1Digest(digest, key)
}

// VerifyReadiness checks the exact authorized digest and the live reservation.
func (a *BondedV1Adapter) VerifyReadiness(ctx context.Context, request BondedV1ReadinessRequest) error {
	view, err := a.admissionView(ctx, request.Claim.attempt())
	if err != nil {
		return err
	}
	return view.verifyReadiness(ctx, request)
}

func (view bondedV1View) verifyReadiness(ctx context.Context, request BondedV1ReadinessRequest) error {
	claim, digest, err := view.readiness(ctx, request)
	if err != nil {
		return err
	}
	if claim.Admission.Client == (common.Address{}) || bondedV1RecoveredAddress(digest, request.Signature) != claim.Admission.Client {
		return fmt.Errorf("%w: readiness signature did not recover the job client", errBondedV1Readiness)
	}
	return view.requireEOA(ctx, claim.Admission.Client)
}

func (view bondedV1View) requireEOA(ctx context.Context, client common.Address) error {
	code, err := view.adapter.backend.CodeAtHash(ctx, client, view.at.BlockHash)
	if err != nil {
		return bondedDeploymentReadErrorV1("readiness signer code", err)
	}
	if len(code) != 0 {
		return fmt.Errorf("%w: V1 readiness writer requires an EOA job client", errBondedV1Readiness)
	}
	return nil
}

// VerifyActivation authenticates an already included activation without sending.
// A current executing tag and the full remaining command window are separate
// prerequisites for the caller to start its command.
func (a *BondedV1Adapter) VerifyActivation(ctx context.Context, request BondedV1ReadinessRequest, txHash common.Hash) (BondedV1Activation, error) {
	if txHash == (common.Hash{}) || (request.ActivationTxHash != (common.Hash{}) && request.ActivationTxHash != txHash) {
		return BondedV1Activation{}, fmt.Errorf("%w: activation hash differs from the saved intent", errBondedV1Transaction)
	}
	view, err := a.admissionView(ctx, request.Claim.attempt())
	if err != nil {
		return BondedV1Activation{}, err
	}
	return view.activation(ctx, request, txHash)
}

func (view bondedV1View) activation(ctx context.Context, request BondedV1ReadinessRequest, hash common.Hash) (BondedV1Activation, error) {
	a, attempt := view.adapter, request.Claim.attempt()
	inclusion, err := view.inclusion(ctx, hash)
	if err != nil {
		return BondedV1Activation{}, err
	}
	tuple := request.contractTuple()
	market, miner, id := attempt.job.Marketplace, attempt.miner, attempt.job.JobID
	input := a.market.PackActivateBonded(id, tuple, request.Signature)
	if inclusion.receipt.Status != types.ReceiptStatusSuccessful || !inclusion.matches(market, miner, input) || inclusion.timestamp >= request.ExpiresAt {
		return BondedV1Activation{}, fmt.Errorf("%w: activation does not match the authorized direct call", errBondedV1Transaction)
	}
	admission, err := view.admission(ctx, attempt)
	if err != nil {
		return BondedV1Activation{}, err
	}
	if admission.Phase != PhaseExecuting || admission.Generation != request.Claim.Generation || admission.Deadline <= view.at.Timestamp ||
		admission.JobStatus != bondedV1StatusNames[bondedV1StatusOpen] || admission.Deadline < inclusion.timestamp ||
		admission.Deadline-inclusion.timestamp != admission.ExecutionSeconds {
		return BondedV1Activation{}, fmt.Errorf("%w: no matching live execution", errBondedV1Admission)
	}
	if err := view.requireEOA(ctx, admission.Client); err != nil {
		return BondedV1Activation{}, err
	}
	if err := view.verifyActivationClaim(ctx, request.Claim, inclusion); err != nil {
		return BondedV1Activation{}, err
	}
	digest, err := readBondedV1(ctx, view, bondedV1Call[[32]byte]{market, a.market.PackBondedReadinessDigest(id, miner, tuple), a.market.UnpackBondedReadinessDigest})
	if err != nil {
		return BondedV1Activation{}, err
	}
	if admission.Client == (common.Address{}) || bondedV1RecoveredAddress(digest, request.Signature) != admission.Client {
		return BondedV1Activation{}, fmt.Errorf("%w: included readiness did not recover the job client", errBondedV1Readiness)
	}
	assigned, err := inclusion.event(bondedV1Event{market, bondedV1AssignedEvent, attempt})
	if err != nil {
		return BondedV1Activation{}, err
	}
	if !bytes.Equal(assigned.Data, bondedUintWordV1(admission.Deadline).Bytes()) {
		return BondedV1Activation{}, fmt.Errorf("%w: assigned deadline differs from confirmed assignment", errBondedV1Transaction)
	}
	reserved, err := inclusion.event(bondedV1Event{a.approved.stake, bondedV1ReservedEvent, attempt})
	if err != nil {
		return BondedV1Activation{}, err
	}
	if reserved.Index >= assigned.Index || !bytes.Equal(reserved.Data, common.BigToHash(admission.ReserveWei).Bytes()) {
		return BondedV1Activation{}, fmt.Errorf("%w: reserve event differs from the tagged position", errBondedV1Transaction)
	}
	if _, err := a.checkpointHeader(ctx, view.at); err != nil {
		return BondedV1Activation{}, err
	}
	return BondedV1Activation{TxHash: hash, Checkpoint: view.at, Admission: admission, BlockNumber: assigned.BlockNumber,
		BlockHash: assigned.BlockHash, TxIndex: assigned.TxIndex, LogIndex: assigned.Index, Deadline: admission.Deadline, ReserveWei: copyBondedV1Number(admission.ReserveWei)}, nil
}

func (view bondedV1View) verifyActivationClaim(ctx context.Context, request BondedV1ClaimRequest, activation bondedV1Inclusion) error {
	a := view.adapter
	if request.Generation == 0 || request.TxHash == (common.Hash{}) || request.Proposal == (common.Hash{}) {
		return fmt.Errorf("%w: activation has no saved claim identity", errBondedV1Claim)
	}
	created, err := readBondedV1(ctx, view, bondedV1Call[uint64]{a.identity.Marketplace, a.market.PackCreatedBlock(request.Job.JobID), a.market.UnpackCreatedBlock})
	if err != nil {
		return err
	}
	if created == 0 || created > view.at.BlockNumber {
		return fmt.Errorf("%w: activation claim has no confirmed creation block", errBondedV1Claim)
	}
	history, included, err := view.claimHistory(ctx, request, created)
	if err != nil {
		return err
	}
	latest, err := findLatestBondedClaimV1(bondedClaimStateV1{
		domain: a.domain(), jobID: request.Job.JobID, miner: request.Miner, generation: request.Generation,
		creationBlock: created, checkpoint: bondedClaimCheckpointV1{view.at.BlockNumber, view.at.BlockHash},
	}, history)
	if err != nil {
		return fmt.Errorf("%w: %w", errBondedV1Claim, err)
	}
	if latest.TxHash != request.TxHash || !included.matches(request.Job.Marketplace, request.Miner,
		a.market.PackClaimBonded(request.Job.JobID, request.Proposal, request.IsReplacement)) {
		return fmt.Errorf("%w: activation names a different claim", errBondedV1Claim)
	}
	block := activation.receipt.BlockNumber.Uint64()
	if latest.BlockNumber > block || (latest.BlockNumber == block && latest.TxIndex >= activation.receipt.TransactionIndex) {
		return fmt.Errorf("%w: claim must precede activation", errBondedV1Claim)
	}
	return nil
}
