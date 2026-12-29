//go:build !tinygo

package sonic

import (
	"encoding/binary"
	"errors"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

const (
	bondedReadinessDomainTypeV1 = "EIP712Domain(string name,string version,uint256 chainId,address verifyingContract,bytes32 salt)"
	bondedReadinessNameV1       = "DispatMarketplace"
	bondedReadinessVersionV1    = "1"
	bondedReadinessTypeV1       = "BondedReadiness(bytes32 jobId,address miner,uint64 generation,uint64 expiresAt,bytes32 proposal,bytes32 approval,bytes32 inputs,bool replacement)"
	bondedReadinessPrefixV1     = "\x19\x01"

	maximumReadinessChainIDBits = 256
	zeroReadinessChainIDSign    = 0
	missingReadinessGeneration  = 0
	readinessUint64SizeBytes    = 8
	readinessUint64WordOffset   = common.HashLength - readinessUint64SizeBytes
	readinessTrueABIValue       = 1

	readinessInvalidChainIDError   = "Sonic bonded readiness requires a positive uint256 chain ID"
	readinessMissingDomainError    = "Sonic bonded readiness requires a verified marketplace and bonded terms"
	readinessMissingFieldsError    = "Sonic bonded readiness requires a job, miner, generation, proposal, approval, and inputs"
	readinessInactiveClaimError    = "Sonic bonded readiness requires a live reserved claim"
	readinessExpiredError          = "Sonic bonded readiness authorization has expired"
	readinessClaimMismatchError    = "Sonic bonded readiness does not match the reserved claim"
	readinessApprovalMismatchError = "Sonic bonded readiness does not match the verified approval"
	readinessInputsMismatchError   = "Sonic bonded readiness does not match the verified usable inputs"
)

var (
	bondedReadinessDomainTypeHashV1 = crypto.Keccak256Hash([]byte(bondedReadinessDomainTypeV1))
	bondedReadinessNameHashV1       = crypto.Keccak256Hash([]byte(bondedReadinessNameV1))
	bondedReadinessVersionHashV1    = crypto.Keccak256Hash([]byte(bondedReadinessVersionV1))
	bondedReadinessTypeHashV1       = crypto.Keccak256Hash([]byte(bondedReadinessTypeV1))
)

// bondedReadinessDomainV1 comes from the caller's verified native V1 deployment.
type bondedReadinessDomainV1 struct {
	chainID     *big.Int
	marketplace common.Address
	bondedTerms common.Hash
}

type bondedReadinessClaimV1 struct {
	jobID         common.Hash
	miner         common.Address
	generation    uint64
	proposal      common.Hash
	isReplacement bool
}

type bondedReadinessV1 struct {
	claim     bondedReadinessClaimV1
	expiresAt uint64
	approval  common.Hash
	inputs    common.Hash
}

// bondedReadinessEvidenceV1 comes from the caller's canonical claim and input checks.
// The generation from getBondedAdmission alone cannot establish the reservation,
// proposal or replacement flag. usableInputs commits to the complete closure the
// designated miner can already use.
type bondedReadinessEvidenceV1 struct {
	claim          bondedReadinessClaimV1
	chainTimestamp uint64
	claimDeadline  uint64
	isReserved     bool
	approval       common.Hash
	usableInputs   common.Hash
}

// hashBondedReadinessV1 checks the request against the supplied evidence at
// its chain timestamp and returns the V1 typed-data digest. A digest by itself confers
// no authorization. The caller verifies the evidence against the deployment.
func hashBondedReadinessV1(domain bondedReadinessDomainV1, ready bondedReadinessV1, evidence bondedReadinessEvidenceV1) (common.Hash, error) {
	if domain.chainID == nil || domain.chainID.Sign() <= zeroReadinessChainIDSign || domain.chainID.BitLen() > maximumReadinessChainIDBits {
		return common.Hash{}, errors.New(readinessInvalidChainIDError)
	}
	if domain.marketplace == (common.Address{}) || domain.bondedTerms == (common.Hash{}) {
		return common.Hash{}, errors.New(readinessMissingDomainError)
	}

	claim := ready.claim
	if claim.jobID == (common.Hash{}) || claim.miner == (common.Address{}) || claim.generation == missingReadinessGeneration ||
		claim.proposal == (common.Hash{}) || ready.approval == (common.Hash{}) || ready.inputs == (common.Hash{}) {
		return common.Hash{}, errors.New(readinessMissingFieldsError)
	}
	if !evidence.isReserved || evidence.chainTimestamp >= evidence.claimDeadline {
		return common.Hash{}, errors.New(readinessInactiveClaimError)
	}
	if evidence.chainTimestamp >= ready.expiresAt {
		return common.Hash{}, errors.New(readinessExpiredError)
	}
	if claim != evidence.claim {
		return common.Hash{}, errors.New(readinessClaimMismatchError)
	}
	if ready.approval != evidence.approval {
		return common.Hash{}, errors.New(readinessApprovalMismatchError)
	}
	if ready.inputs != evidence.usableInputs {
		return common.Hash{}, errors.New(readinessInputsMismatchError)
	}

	// Solidity's abi.encode flattens the static Readiness tuple. Every field,
	// including the bool, occupies one 32-byte word.
	var generation, expiresAt, replacement common.Hash
	binary.BigEndian.PutUint64(generation[readinessUint64WordOffset:], claim.generation)
	binary.BigEndian.PutUint64(expiresAt[readinessUint64WordOffset:], ready.expiresAt)
	if claim.isReplacement {
		binary.BigEndian.PutUint64(replacement[readinessUint64WordOffset:], readinessTrueABIValue)
	}

	separator := crypto.Keccak256Hash(
		bondedReadinessDomainTypeHashV1[:], bondedReadinessNameHashV1[:], bondedReadinessVersionHashV1[:],
		common.BigToHash(domain.chainID).Bytes(), common.BytesToHash(domain.marketplace[:]).Bytes(), domain.bondedTerms[:],
	)
	message := crypto.Keccak256Hash(
		bondedReadinessTypeHashV1[:], claim.jobID[:], common.BytesToHash(claim.miner[:]).Bytes(),
		generation[:], expiresAt[:], claim.proposal[:], ready.approval[:], ready.inputs[:], replacement[:],
	)
	return crypto.Keccak256Hash([]byte(bondedReadinessPrefixV1), separator[:], message[:]), nil
}
