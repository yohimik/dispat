//go:build !tinygo

// Code generated via abigen V2 - DO NOT EDIT.
// This file is a generated binding and any manual changes will be lost.

package v1

import (
	"bytes"
	"errors"
	"math/big"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/abi/bind/v2"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// Reference imports to suppress errors if they are not otherwise used.
var (
	_ = bytes.Equal
	_ = errors.New
	_ = big.NewInt
	_ = common.Big1
	_ = types.BloomLookup
	_ = abi.ConvertType
)

// DispatBondedAdmissionV1Readiness is an auto generated low-level Go binding around an user-defined struct.
type DispatBondedAdmissionV1Readiness struct {
	Generation  uint64
	ExpiresAt   uint64
	Proposal    [32]byte
	Approval    [32]byte
	Inputs      [32]byte
	Replacement bool
}

// DispatBondedAdmissionV1State is an auto generated low-level Go binding around an user-defined struct.
type DispatBondedAdmissionV1State struct {
	ClaimGeneration    uint64
	FirstCommitAt      uint64
	QuorumAt           uint64
	ExecutionSeconds   uint64
	PairingSeconds     uint64
	RevealCutoff       uint64
	OriginalAdmissions uint8
	Vacancies          uint8
}

// DispatMarketplaceJob is an auto generated low-level Go binding around an user-defined struct.
type DispatMarketplaceJob struct {
	Spec    MarketTypesJobSpec
	Client  common.Address
	GroupId [32]byte
	Status  uint8
	Result  [32]byte
}

// DispatVerificationAssignment is an auto generated low-level Go binding around an user-defined struct.
type DispatVerificationAssignment struct {
	Phase      uint8
	Deadline   uint64
	Commitment [32]byte
	Digest     [32]byte
}

// MarketTypesJobSpec is an auto generated low-level Go binding around an user-defined struct.
type MarketTypesJobSpec struct {
	Run               [32]byte
	Task              [32]byte
	Partition         uint32
	Attempt           uint8
	Recipe            [32]byte
	Policy            [32]byte
	Timeout           uint64
	ExpiresAt         uint64
	MinimumReputation uint8
	Matches           uint8
	MaximumMiners     uint8
	Reward            *big.Int
	Bonded            bool
	StakeMultiple     uint8
	ChallengeWindow   uint64
	DisclosureWindow  uint64
}

// MarketplaceMetaData contains all meta data concerning the Marketplace contract.
var MarketplaceMetaData = bind.MetaData{
	ABI: "[{\"type\":\"function\",\"name\":\"MINIMUM_TRIO_STAKE_MULTIPLE\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"uint8\",\"internalType\":\"uint8\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"accept\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"digest\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"activateBonded\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"ready\",\"type\":\"tuple\",\"internalType\":\"structDispatBondedAdmissionV1.Readiness\",\"components\":[{\"name\":\"generation\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"expiresAt\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"proposal\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"approval\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"inputs\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"replacement\",\"type\":\"bool\",\"internalType\":\"bool\"}]},{\"name\":\"signature\",\"type\":\"bytes\",\"internalType\":\"bytes\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"announceInputs\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"location\",\"type\":\"string\",\"internalType\":\"string\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"bondedReadinessDigest\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"miner\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"ready\",\"type\":\"tuple\",\"internalType\":\"structDispatBondedAdmissionV1.Readiness\",\"components\":[{\"name\":\"generation\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"expiresAt\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"proposal\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"approval\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"inputs\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"replacement\",\"type\":\"bool\",\"internalType\":\"bool\"}]}],\"outputs\":[{\"name\":\"\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"bondedTerms\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"bondedTiming\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"cancel\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"challenge\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"payable\"},{\"type\":\"function\",\"name\":\"challengers\",\"inputs\":[{\"name\":\"\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"claim\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"claimBonded\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"proposal\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"replacement\",\"type\":\"bool\",\"internalType\":\"bool\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"commissionKind\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"uint8\",\"internalType\":\"enumDispatCommission.Kind\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"commissionValue\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"commitResult\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"commitment\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"computeCommitment\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"miner\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"digest\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"salt\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[{\"name\":\"\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"confirm\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"miner\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"createdBlock\",\"inputs\":[{\"name\":\"\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint64\",\"internalType\":\"uint64\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"disclosedAt\",\"inputs\":[{\"name\":\"\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint64\",\"internalType\":\"uint64\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"dispute\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"miner\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"evidenceHash\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"escalate\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"escrow\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"contractDispatEscrow\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"excuseFailure\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"miner\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"expire\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"finalize\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"getAssignment\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"miner\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"tuple\",\"internalType\":\"structDispatVerification.Assignment\",\"components\":[{\"name\":\"phase\",\"type\":\"uint8\",\"internalType\":\"enumDispatVerification.Phase\"},{\"name\":\"deadline\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"commitment\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"digest\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}]}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"getBondedAdmission\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"miner\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"tuple\",\"internalType\":\"structDispatBondedAdmissionV1.State\",\"components\":[{\"name\":\"claimGeneration\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"firstCommitAt\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"quorumAt\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"executionSeconds\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"pairingSeconds\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"revealCutoff\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"originalAdmissions\",\"type\":\"uint8\",\"internalType\":\"uint8\"},{\"name\":\"vacancies\",\"type\":\"uint8\",\"internalType\":\"uint8\"}]}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"getJob\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[{\"name\":\"\",\"type\":\"tuple\",\"internalType\":\"structDispatMarketplace.Job\",\"components\":[{\"name\":\"spec\",\"type\":\"tuple\",\"internalType\":\"structMarketTypes.JobSpec\",\"components\":[{\"name\":\"run\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"task\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"partition\",\"type\":\"uint32\",\"internalType\":\"uint32\"},{\"name\":\"attempt\",\"type\":\"uint8\",\"internalType\":\"uint8\"},{\"name\":\"recipe\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"policy\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"timeout\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"expiresAt\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"minimumReputation\",\"type\":\"uint8\",\"internalType\":\"uint8\"},{\"name\":\"matches\",\"type\":\"uint8\",\"internalType\":\"uint8\"},{\"name\":\"maximumMiners\",\"type\":\"uint8\",\"internalType\":\"uint8\"},{\"name\":\"reward\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"bonded\",\"type\":\"bool\",\"internalType\":\"bool\"},{\"name\":\"stakeMultiple\",\"type\":\"uint8\",\"internalType\":\"uint8\"},{\"name\":\"challengeWindow\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"disclosureWindow\",\"type\":\"uint64\",\"internalType\":\"uint64\"}]},{\"name\":\"client\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"groupId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"status\",\"type\":\"uint8\",\"internalType\":\"enumDispatMarketplace.Status\"},{\"name\":\"result\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}]}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"getRound\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[{\"name\":\"\",\"type\":\"address[]\",\"internalType\":\"address[]\"},{\"name\":\"\",\"type\":\"address[]\",\"internalType\":\"address[]\"},{\"name\":\"\",\"type\":\"bool\",\"internalType\":\"bool\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"isAcceptable\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"digest\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[{\"name\":\"\",\"type\":\"bool\",\"internalType\":\"bool\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"isDisclosable\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[{\"name\":\"\",\"type\":\"bool\",\"internalType\":\"bool\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"jurorFee\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"jury\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"contractDispatJury\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"locks\",\"inputs\":[{\"name\":\"\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"openJob\",\"inputs\":[{\"name\":\"spec\",\"type\":\"tuple\",\"internalType\":\"structMarketTypes.JobSpec\",\"components\":[{\"name\":\"run\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"task\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"partition\",\"type\":\"uint32\",\"internalType\":\"uint32\"},{\"name\":\"attempt\",\"type\":\"uint8\",\"internalType\":\"uint8\"},{\"name\":\"recipe\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"policy\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"timeout\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"expiresAt\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"minimumReputation\",\"type\":\"uint8\",\"internalType\":\"uint8\"},{\"name\":\"matches\",\"type\":\"uint8\",\"internalType\":\"uint8\"},{\"name\":\"maximumMiners\",\"type\":\"uint8\",\"internalType\":\"uint8\"},{\"name\":\"reward\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"bonded\",\"type\":\"bool\",\"internalType\":\"bool\"},{\"name\":\"stakeMultiple\",\"type\":\"uint8\",\"internalType\":\"uint8\"},{\"name\":\"challengeWindow\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"disclosureWindow\",\"type\":\"uint64\",\"internalType\":\"uint64\"}]}],\"outputs\":[{\"name\":\"\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"stateMutability\":\"payable\"},{\"type\":\"function\",\"name\":\"protocolVersion\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"uint16\",\"internalType\":\"uint16\"}],\"stateMutability\":\"pure\"},{\"type\":\"function\",\"name\":\"recordDisagreement\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"releaseClaim\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"reportFailure\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"evidenceHash\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"reputation\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"contractDispatReputation\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"resolve\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"reveal\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"digest\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"salt\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"seal\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"silenced\",\"inputs\":[{\"name\":\"\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[{\"name\":\"\",\"type\":\"bool\",\"internalType\":\"bool\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"stake\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"contractDispatStake\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"stakeFor\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"rank\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"timeoutAssignment\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"miner\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"timeoutChargeBps\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"uint16\",\"internalType\":\"uint16\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"timeoutCommitterShareBps\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"uint16\",\"internalType\":\"uint16\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"withdrawFunding\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"event\",\"name\":\"AdmissionClosed\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"Assigned\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"miner\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"deadline\",\"type\":\"uint64\",\"indexed\":false,\"internalType\":\"uint64\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"AssignmentTimedOut\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"miner\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"ClaimReleased\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"miner\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"Claimed\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"miner\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"InputsAnnounced\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"announcer\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"location\",\"type\":\"string\",\"indexed\":false,\"internalType\":\"string\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"JobAccepted\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"digest\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"JobCancelled\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"JobDisputed\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"challenger\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"JobExpired\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"JobOpened\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"client\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"groupId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"JobSilenced\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"digest\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"finalizableAt\",\"type\":\"uint64\",\"indexed\":false,\"internalType\":\"uint64\"}],\"anonymous\":false}]",
	ID:  "Marketplace",
}

// Marketplace is an auto generated Go binding around an Ethereum contract.
type Marketplace struct {
	abi abi.ABI
}

// NewMarketplace creates a new instance of Marketplace.
func NewMarketplace() *Marketplace {
	parsed, err := MarketplaceMetaData.ParseABI()
	if err != nil {
		panic(errors.New("invalid ABI: " + err.Error()))
	}
	return &Marketplace{abi: *parsed}
}

// Instance creates a wrapper for a deployed contract instance at the given address.
// Use this to create the instance object passed to abigen v2 library functions Call, Transact, etc.
func (c *Marketplace) Instance(backend bind.ContractBackend, addr common.Address) *bind.BoundContract {
	return bind.NewBoundContract(addr, c.abi, backend, backend, backend)
}

// PackMINIMUMTRIOSTAKEMULTIPLE is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xedf52ea6.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function MINIMUM_TRIO_STAKE_MULTIPLE() view returns(uint8)
func (marketplace *Marketplace) PackMINIMUMTRIOSTAKEMULTIPLE() []byte {
	enc, err := marketplace.abi.Pack("MINIMUM_TRIO_STAKE_MULTIPLE")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackMINIMUMTRIOSTAKEMULTIPLE is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xedf52ea6.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function MINIMUM_TRIO_STAKE_MULTIPLE() view returns(uint8)
func (marketplace *Marketplace) TryPackMINIMUMTRIOSTAKEMULTIPLE() ([]byte, error) {
	return marketplace.abi.Pack("MINIMUM_TRIO_STAKE_MULTIPLE")
}

// UnpackMINIMUMTRIOSTAKEMULTIPLE is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xedf52ea6.
//
// Solidity: function MINIMUM_TRIO_STAKE_MULTIPLE() view returns(uint8)
func (marketplace *Marketplace) UnpackMINIMUMTRIOSTAKEMULTIPLE(data []byte) (uint8, error) {
	out, err := marketplace.abi.Unpack("MINIMUM_TRIO_STAKE_MULTIPLE", data)
	if err != nil {
		return *new(uint8), err
	}
	out0 := *abi.ConvertType(out[0], new(uint8)).(*uint8)
	return out0, nil
}

// PackAccept is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x531f4c40.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function accept(bytes32 jobId, bytes32 digest) returns()
func (marketplace *Marketplace) PackAccept(jobId [32]byte, digest [32]byte) []byte {
	enc, err := marketplace.abi.Pack("accept", jobId, digest)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackAccept is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x531f4c40.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function accept(bytes32 jobId, bytes32 digest) returns()
func (marketplace *Marketplace) TryPackAccept(jobId [32]byte, digest [32]byte) ([]byte, error) {
	return marketplace.abi.Pack("accept", jobId, digest)
}

// PackActivateBonded is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x88af5e74.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function activateBonded(bytes32 jobId, (uint64,uint64,bytes32,bytes32,bytes32,bool) ready, bytes signature) returns()
func (marketplace *Marketplace) PackActivateBonded(jobId [32]byte, ready DispatBondedAdmissionV1Readiness, signature []byte) []byte {
	enc, err := marketplace.abi.Pack("activateBonded", jobId, ready, signature)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackActivateBonded is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x88af5e74.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function activateBonded(bytes32 jobId, (uint64,uint64,bytes32,bytes32,bytes32,bool) ready, bytes signature) returns()
func (marketplace *Marketplace) TryPackActivateBonded(jobId [32]byte, ready DispatBondedAdmissionV1Readiness, signature []byte) ([]byte, error) {
	return marketplace.abi.Pack("activateBonded", jobId, ready, signature)
}

// PackAnnounceInputs is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xb7af61ef.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function announceInputs(bytes32 jobId, string location) returns()
func (marketplace *Marketplace) PackAnnounceInputs(jobId [32]byte, location string) []byte {
	enc, err := marketplace.abi.Pack("announceInputs", jobId, location)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackAnnounceInputs is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xb7af61ef.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function announceInputs(bytes32 jobId, string location) returns()
func (marketplace *Marketplace) TryPackAnnounceInputs(jobId [32]byte, location string) ([]byte, error) {
	return marketplace.abi.Pack("announceInputs", jobId, location)
}

// PackBondedReadinessDigest is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xf2dac1dd.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function bondedReadinessDigest(bytes32 jobId, address miner, (uint64,uint64,bytes32,bytes32,bytes32,bool) ready) view returns(bytes32)
func (marketplace *Marketplace) PackBondedReadinessDigest(jobId [32]byte, miner common.Address, ready DispatBondedAdmissionV1Readiness) []byte {
	enc, err := marketplace.abi.Pack("bondedReadinessDigest", jobId, miner, ready)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackBondedReadinessDigest is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xf2dac1dd.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function bondedReadinessDigest(bytes32 jobId, address miner, (uint64,uint64,bytes32,bytes32,bytes32,bool) ready) view returns(bytes32)
func (marketplace *Marketplace) TryPackBondedReadinessDigest(jobId [32]byte, miner common.Address, ready DispatBondedAdmissionV1Readiness) ([]byte, error) {
	return marketplace.abi.Pack("bondedReadinessDigest", jobId, miner, ready)
}

// UnpackBondedReadinessDigest is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xf2dac1dd.
//
// Solidity: function bondedReadinessDigest(bytes32 jobId, address miner, (uint64,uint64,bytes32,bytes32,bytes32,bool) ready) view returns(bytes32)
func (marketplace *Marketplace) UnpackBondedReadinessDigest(data []byte) ([32]byte, error) {
	out, err := marketplace.abi.Unpack("bondedReadinessDigest", data)
	if err != nil {
		return *new([32]byte), err
	}
	out0 := *abi.ConvertType(out[0], new([32]byte)).(*[32]byte)
	return out0, nil
}

// PackBondedTerms is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x2f9547d3.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function bondedTerms() view returns(bytes32)
func (marketplace *Marketplace) PackBondedTerms() []byte {
	enc, err := marketplace.abi.Pack("bondedTerms")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackBondedTerms is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x2f9547d3.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function bondedTerms() view returns(bytes32)
func (marketplace *Marketplace) TryPackBondedTerms() ([]byte, error) {
	return marketplace.abi.Pack("bondedTerms")
}

// UnpackBondedTerms is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x2f9547d3.
//
// Solidity: function bondedTerms() view returns(bytes32)
func (marketplace *Marketplace) UnpackBondedTerms(data []byte) ([32]byte, error) {
	out, err := marketplace.abi.Unpack("bondedTerms", data)
	if err != nil {
		return *new([32]byte), err
	}
	out0 := *abi.ConvertType(out[0], new([32]byte)).(*[32]byte)
	return out0, nil
}

// PackBondedTiming is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xa3528a90.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function bondedTiming() view returns(uint256)
func (marketplace *Marketplace) PackBondedTiming() []byte {
	enc, err := marketplace.abi.Pack("bondedTiming")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackBondedTiming is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xa3528a90.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function bondedTiming() view returns(uint256)
func (marketplace *Marketplace) TryPackBondedTiming() ([]byte, error) {
	return marketplace.abi.Pack("bondedTiming")
}

// UnpackBondedTiming is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xa3528a90.
//
// Solidity: function bondedTiming() view returns(uint256)
func (marketplace *Marketplace) UnpackBondedTiming(data []byte) (*big.Int, error) {
	out, err := marketplace.abi.Unpack("bondedTiming", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackCancel is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xc4d252f5.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function cancel(bytes32 jobId) returns()
func (marketplace *Marketplace) PackCancel(jobId [32]byte) []byte {
	enc, err := marketplace.abi.Pack("cancel", jobId)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackCancel is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xc4d252f5.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function cancel(bytes32 jobId) returns()
func (marketplace *Marketplace) TryPackCancel(jobId [32]byte) ([]byte, error) {
	return marketplace.abi.Pack("cancel", jobId)
}

// PackChallenge is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xcffd46dc.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function challenge(bytes32 jobId) payable returns()
func (marketplace *Marketplace) PackChallenge(jobId [32]byte) []byte {
	enc, err := marketplace.abi.Pack("challenge", jobId)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackChallenge is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xcffd46dc.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function challenge(bytes32 jobId) payable returns()
func (marketplace *Marketplace) TryPackChallenge(jobId [32]byte) ([]byte, error) {
	return marketplace.abi.Pack("challenge", jobId)
}

// PackChallengers is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xfc322d73.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function challengers(bytes32 ) view returns(address)
func (marketplace *Marketplace) PackChallengers(arg0 [32]byte) []byte {
	enc, err := marketplace.abi.Pack("challengers", arg0)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackChallengers is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xfc322d73.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function challengers(bytes32 ) view returns(address)
func (marketplace *Marketplace) TryPackChallengers(arg0 [32]byte) ([]byte, error) {
	return marketplace.abi.Pack("challengers", arg0)
}

// UnpackChallengers is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xfc322d73.
//
// Solidity: function challengers(bytes32 ) view returns(address)
func (marketplace *Marketplace) UnpackChallengers(data []byte) (common.Address, error) {
	out, err := marketplace.abi.Unpack("challengers", data)
	if err != nil {
		return *new(common.Address), err
	}
	out0 := *abi.ConvertType(out[0], new(common.Address)).(*common.Address)
	return out0, nil
}

// PackClaim is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xbd66528a.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function claim(bytes32 jobId) returns()
func (marketplace *Marketplace) PackClaim(jobId [32]byte) []byte {
	enc, err := marketplace.abi.Pack("claim", jobId)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackClaim is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xbd66528a.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function claim(bytes32 jobId) returns()
func (marketplace *Marketplace) TryPackClaim(jobId [32]byte) ([]byte, error) {
	return marketplace.abi.Pack("claim", jobId)
}

// PackClaimBonded is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xfa59e4e3.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function claimBonded(bytes32 jobId, bytes32 proposal, bool replacement) returns()
func (marketplace *Marketplace) PackClaimBonded(jobId [32]byte, proposal [32]byte, replacement bool) []byte {
	enc, err := marketplace.abi.Pack("claimBonded", jobId, proposal, replacement)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackClaimBonded is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xfa59e4e3.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function claimBonded(bytes32 jobId, bytes32 proposal, bool replacement) returns()
func (marketplace *Marketplace) TryPackClaimBonded(jobId [32]byte, proposal [32]byte, replacement bool) ([]byte, error) {
	return marketplace.abi.Pack("claimBonded", jobId, proposal, replacement)
}

// PackCommissionKind is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x98ff9c5b.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function commissionKind() view returns(uint8)
func (marketplace *Marketplace) PackCommissionKind() []byte {
	enc, err := marketplace.abi.Pack("commissionKind")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackCommissionKind is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x98ff9c5b.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function commissionKind() view returns(uint8)
func (marketplace *Marketplace) TryPackCommissionKind() ([]byte, error) {
	return marketplace.abi.Pack("commissionKind")
}

// UnpackCommissionKind is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x98ff9c5b.
//
// Solidity: function commissionKind() view returns(uint8)
func (marketplace *Marketplace) UnpackCommissionKind(data []byte) (uint8, error) {
	out, err := marketplace.abi.Unpack("commissionKind", data)
	if err != nil {
		return *new(uint8), err
	}
	out0 := *abi.ConvertType(out[0], new(uint8)).(*uint8)
	return out0, nil
}

// PackCommissionValue is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x4945e51e.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function commissionValue() view returns(uint256)
func (marketplace *Marketplace) PackCommissionValue() []byte {
	enc, err := marketplace.abi.Pack("commissionValue")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackCommissionValue is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x4945e51e.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function commissionValue() view returns(uint256)
func (marketplace *Marketplace) TryPackCommissionValue() ([]byte, error) {
	return marketplace.abi.Pack("commissionValue")
}

// UnpackCommissionValue is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x4945e51e.
//
// Solidity: function commissionValue() view returns(uint256)
func (marketplace *Marketplace) UnpackCommissionValue(data []byte) (*big.Int, error) {
	out, err := marketplace.abi.Unpack("commissionValue", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackCommitResult is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xdc2af29b.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function commitResult(bytes32 jobId, bytes32 commitment) returns()
func (marketplace *Marketplace) PackCommitResult(jobId [32]byte, commitment [32]byte) []byte {
	enc, err := marketplace.abi.Pack("commitResult", jobId, commitment)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackCommitResult is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xdc2af29b.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function commitResult(bytes32 jobId, bytes32 commitment) returns()
func (marketplace *Marketplace) TryPackCommitResult(jobId [32]byte, commitment [32]byte) ([]byte, error) {
	return marketplace.abi.Pack("commitResult", jobId, commitment)
}

// PackComputeCommitment is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xe563f4cc.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function computeCommitment(bytes32 jobId, address miner, bytes32 digest, bytes32 salt) view returns(bytes32)
func (marketplace *Marketplace) PackComputeCommitment(jobId [32]byte, miner common.Address, digest [32]byte, salt [32]byte) []byte {
	enc, err := marketplace.abi.Pack("computeCommitment", jobId, miner, digest, salt)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackComputeCommitment is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xe563f4cc.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function computeCommitment(bytes32 jobId, address miner, bytes32 digest, bytes32 salt) view returns(bytes32)
func (marketplace *Marketplace) TryPackComputeCommitment(jobId [32]byte, miner common.Address, digest [32]byte, salt [32]byte) ([]byte, error) {
	return marketplace.abi.Pack("computeCommitment", jobId, miner, digest, salt)
}

// UnpackComputeCommitment is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xe563f4cc.
//
// Solidity: function computeCommitment(bytes32 jobId, address miner, bytes32 digest, bytes32 salt) view returns(bytes32)
func (marketplace *Marketplace) UnpackComputeCommitment(data []byte) ([32]byte, error) {
	out, err := marketplace.abi.Unpack("computeCommitment", data)
	if err != nil {
		return *new([32]byte), err
	}
	out0 := *abi.ConvertType(out[0], new([32]byte)).(*[32]byte)
	return out0, nil
}

// PackConfirm is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x95b45ee7.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function confirm(bytes32 jobId, address miner) returns()
func (marketplace *Marketplace) PackConfirm(jobId [32]byte, miner common.Address) []byte {
	enc, err := marketplace.abi.Pack("confirm", jobId, miner)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackConfirm is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x95b45ee7.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function confirm(bytes32 jobId, address miner) returns()
func (marketplace *Marketplace) TryPackConfirm(jobId [32]byte, miner common.Address) ([]byte, error) {
	return marketplace.abi.Pack("confirm", jobId, miner)
}

// PackCreatedBlock is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x5e712874.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function createdBlock(bytes32 ) view returns(uint64)
func (marketplace *Marketplace) PackCreatedBlock(arg0 [32]byte) []byte {
	enc, err := marketplace.abi.Pack("createdBlock", arg0)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackCreatedBlock is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x5e712874.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function createdBlock(bytes32 ) view returns(uint64)
func (marketplace *Marketplace) TryPackCreatedBlock(arg0 [32]byte) ([]byte, error) {
	return marketplace.abi.Pack("createdBlock", arg0)
}

// UnpackCreatedBlock is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x5e712874.
//
// Solidity: function createdBlock(bytes32 ) view returns(uint64)
func (marketplace *Marketplace) UnpackCreatedBlock(data []byte) (uint64, error) {
	out, err := marketplace.abi.Unpack("createdBlock", data)
	if err != nil {
		return *new(uint64), err
	}
	out0 := *abi.ConvertType(out[0], new(uint64)).(*uint64)
	return out0, nil
}

// PackDisclosedAt is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xd92d2026.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function disclosedAt(bytes32 ) view returns(uint64)
func (marketplace *Marketplace) PackDisclosedAt(arg0 [32]byte) []byte {
	enc, err := marketplace.abi.Pack("disclosedAt", arg0)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackDisclosedAt is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xd92d2026.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function disclosedAt(bytes32 ) view returns(uint64)
func (marketplace *Marketplace) TryPackDisclosedAt(arg0 [32]byte) ([]byte, error) {
	return marketplace.abi.Pack("disclosedAt", arg0)
}

// UnpackDisclosedAt is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xd92d2026.
//
// Solidity: function disclosedAt(bytes32 ) view returns(uint64)
func (marketplace *Marketplace) UnpackDisclosedAt(data []byte) (uint64, error) {
	out, err := marketplace.abi.Unpack("disclosedAt", data)
	if err != nil {
		return *new(uint64), err
	}
	out0 := *abi.ConvertType(out[0], new(uint64)).(*uint64)
	return out0, nil
}

// PackDispute is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x8da77a47.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function dispute(bytes32 jobId, address miner, bytes32 evidenceHash) returns()
func (marketplace *Marketplace) PackDispute(jobId [32]byte, miner common.Address, evidenceHash [32]byte) []byte {
	enc, err := marketplace.abi.Pack("dispute", jobId, miner, evidenceHash)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackDispute is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x8da77a47.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function dispute(bytes32 jobId, address miner, bytes32 evidenceHash) returns()
func (marketplace *Marketplace) TryPackDispute(jobId [32]byte, miner common.Address, evidenceHash [32]byte) ([]byte, error) {
	return marketplace.abi.Pack("dispute", jobId, miner, evidenceHash)
}

// PackEscalate is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x7427ec6e.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function escalate(bytes32 jobId) returns()
func (marketplace *Marketplace) PackEscalate(jobId [32]byte) []byte {
	enc, err := marketplace.abi.Pack("escalate", jobId)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackEscalate is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x7427ec6e.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function escalate(bytes32 jobId) returns()
func (marketplace *Marketplace) TryPackEscalate(jobId [32]byte) ([]byte, error) {
	return marketplace.abi.Pack("escalate", jobId)
}

// PackEscrow is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xe2fdcc17.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function escrow() view returns(address)
func (marketplace *Marketplace) PackEscrow() []byte {
	enc, err := marketplace.abi.Pack("escrow")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackEscrow is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xe2fdcc17.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function escrow() view returns(address)
func (marketplace *Marketplace) TryPackEscrow() ([]byte, error) {
	return marketplace.abi.Pack("escrow")
}

// UnpackEscrow is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xe2fdcc17.
//
// Solidity: function escrow() view returns(address)
func (marketplace *Marketplace) UnpackEscrow(data []byte) (common.Address, error) {
	out, err := marketplace.abi.Unpack("escrow", data)
	if err != nil {
		return *new(common.Address), err
	}
	out0 := *abi.ConvertType(out[0], new(common.Address)).(*common.Address)
	return out0, nil
}

// PackExcuseFailure is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x1e06bd40.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function excuseFailure(bytes32 jobId, address miner) returns()
func (marketplace *Marketplace) PackExcuseFailure(jobId [32]byte, miner common.Address) []byte {
	enc, err := marketplace.abi.Pack("excuseFailure", jobId, miner)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackExcuseFailure is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x1e06bd40.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function excuseFailure(bytes32 jobId, address miner) returns()
func (marketplace *Marketplace) TryPackExcuseFailure(jobId [32]byte, miner common.Address) ([]byte, error) {
	return marketplace.abi.Pack("excuseFailure", jobId, miner)
}

// PackExpire is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xc6441798.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function expire(bytes32 jobId) returns()
func (marketplace *Marketplace) PackExpire(jobId [32]byte) []byte {
	enc, err := marketplace.abi.Pack("expire", jobId)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackExpire is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xc6441798.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function expire(bytes32 jobId) returns()
func (marketplace *Marketplace) TryPackExpire(jobId [32]byte) ([]byte, error) {
	return marketplace.abi.Pack("expire", jobId)
}

// PackFinalize is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x92584d80.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function finalize(bytes32 jobId) returns()
func (marketplace *Marketplace) PackFinalize(jobId [32]byte) []byte {
	enc, err := marketplace.abi.Pack("finalize", jobId)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackFinalize is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x92584d80.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function finalize(bytes32 jobId) returns()
func (marketplace *Marketplace) TryPackFinalize(jobId [32]byte) ([]byte, error) {
	return marketplace.abi.Pack("finalize", jobId)
}

// PackGetAssignment is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xecfffb5c.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function getAssignment(bytes32 jobId, address miner) view returns((uint8,uint64,bytes32,bytes32))
func (marketplace *Marketplace) PackGetAssignment(jobId [32]byte, miner common.Address) []byte {
	enc, err := marketplace.abi.Pack("getAssignment", jobId, miner)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackGetAssignment is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xecfffb5c.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function getAssignment(bytes32 jobId, address miner) view returns((uint8,uint64,bytes32,bytes32))
func (marketplace *Marketplace) TryPackGetAssignment(jobId [32]byte, miner common.Address) ([]byte, error) {
	return marketplace.abi.Pack("getAssignment", jobId, miner)
}

// UnpackGetAssignment is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xecfffb5c.
//
// Solidity: function getAssignment(bytes32 jobId, address miner) view returns((uint8,uint64,bytes32,bytes32))
func (marketplace *Marketplace) UnpackGetAssignment(data []byte) (DispatVerificationAssignment, error) {
	out, err := marketplace.abi.Unpack("getAssignment", data)
	if err != nil {
		return *new(DispatVerificationAssignment), err
	}
	out0 := *abi.ConvertType(out[0], new(DispatVerificationAssignment)).(*DispatVerificationAssignment)
	return out0, nil
}

// PackGetBondedAdmission is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x7921d607.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function getBondedAdmission(bytes32 jobId, address miner) view returns((uint64,uint64,uint64,uint64,uint64,uint64,uint8,uint8))
func (marketplace *Marketplace) PackGetBondedAdmission(jobId [32]byte, miner common.Address) []byte {
	enc, err := marketplace.abi.Pack("getBondedAdmission", jobId, miner)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackGetBondedAdmission is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x7921d607.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function getBondedAdmission(bytes32 jobId, address miner) view returns((uint64,uint64,uint64,uint64,uint64,uint64,uint8,uint8))
func (marketplace *Marketplace) TryPackGetBondedAdmission(jobId [32]byte, miner common.Address) ([]byte, error) {
	return marketplace.abi.Pack("getBondedAdmission", jobId, miner)
}

// UnpackGetBondedAdmission is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x7921d607.
//
// Solidity: function getBondedAdmission(bytes32 jobId, address miner) view returns((uint64,uint64,uint64,uint64,uint64,uint64,uint8,uint8))
func (marketplace *Marketplace) UnpackGetBondedAdmission(data []byte) (DispatBondedAdmissionV1State, error) {
	out, err := marketplace.abi.Unpack("getBondedAdmission", data)
	if err != nil {
		return *new(DispatBondedAdmissionV1State), err
	}
	out0 := *abi.ConvertType(out[0], new(DispatBondedAdmissionV1State)).(*DispatBondedAdmissionV1State)
	return out0, nil
}

// PackGetJob is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xf729cf0d.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function getJob(bytes32 jobId) view returns(((bytes32,bytes32,uint32,uint8,bytes32,bytes32,uint64,uint64,uint8,uint8,uint8,uint256,bool,uint8,uint64,uint64),address,bytes32,uint8,bytes32))
func (marketplace *Marketplace) PackGetJob(jobId [32]byte) []byte {
	enc, err := marketplace.abi.Pack("getJob", jobId)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackGetJob is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xf729cf0d.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function getJob(bytes32 jobId) view returns(((bytes32,bytes32,uint32,uint8,bytes32,bytes32,uint64,uint64,uint8,uint8,uint8,uint256,bool,uint8,uint64,uint64),address,bytes32,uint8,bytes32))
func (marketplace *Marketplace) TryPackGetJob(jobId [32]byte) ([]byte, error) {
	return marketplace.abi.Pack("getJob", jobId)
}

// UnpackGetJob is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xf729cf0d.
//
// Solidity: function getJob(bytes32 jobId) view returns(((bytes32,bytes32,uint32,uint8,bytes32,bytes32,uint64,uint64,uint8,uint8,uint8,uint256,bool,uint8,uint64,uint64),address,bytes32,uint8,bytes32))
func (marketplace *Marketplace) UnpackGetJob(data []byte) (DispatMarketplaceJob, error) {
	out, err := marketplace.abi.Unpack("getJob", data)
	if err != nil {
		return *new(DispatMarketplaceJob), err
	}
	out0 := *abi.ConvertType(out[0], new(DispatMarketplaceJob)).(*DispatMarketplaceJob)
	return out0, nil
}

// PackGetRound is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xdd2be61d.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function getRound(bytes32 jobId) view returns(address[], address[], bool)
func (marketplace *Marketplace) PackGetRound(jobId [32]byte) []byte {
	enc, err := marketplace.abi.Pack("getRound", jobId)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackGetRound is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xdd2be61d.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function getRound(bytes32 jobId) view returns(address[], address[], bool)
func (marketplace *Marketplace) TryPackGetRound(jobId [32]byte) ([]byte, error) {
	return marketplace.abi.Pack("getRound", jobId)
}

// GetRoundOutput serves as a container for the return parameters of contract
// method GetRound.
type GetRoundOutput struct {
	Arg0 []common.Address
	Arg1 []common.Address
	Arg2 bool
}

// UnpackGetRound is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xdd2be61d.
//
// Solidity: function getRound(bytes32 jobId) view returns(address[], address[], bool)
func (marketplace *Marketplace) UnpackGetRound(data []byte) (GetRoundOutput, error) {
	out, err := marketplace.abi.Unpack("getRound", data)
	outstruct := new(GetRoundOutput)
	if err != nil {
		return *outstruct, err
	}
	outstruct.Arg0 = *abi.ConvertType(out[0], new([]common.Address)).(*[]common.Address)
	outstruct.Arg1 = *abi.ConvertType(out[1], new([]common.Address)).(*[]common.Address)
	outstruct.Arg2 = *abi.ConvertType(out[2], new(bool)).(*bool)
	return *outstruct, nil
}

// PackIsAcceptable is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x7376cb1a.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function isAcceptable(bytes32 jobId, bytes32 digest) view returns(bool)
func (marketplace *Marketplace) PackIsAcceptable(jobId [32]byte, digest [32]byte) []byte {
	enc, err := marketplace.abi.Pack("isAcceptable", jobId, digest)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackIsAcceptable is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x7376cb1a.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function isAcceptable(bytes32 jobId, bytes32 digest) view returns(bool)
func (marketplace *Marketplace) TryPackIsAcceptable(jobId [32]byte, digest [32]byte) ([]byte, error) {
	return marketplace.abi.Pack("isAcceptable", jobId, digest)
}

// UnpackIsAcceptable is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x7376cb1a.
//
// Solidity: function isAcceptable(bytes32 jobId, bytes32 digest) view returns(bool)
func (marketplace *Marketplace) UnpackIsAcceptable(data []byte) (bool, error) {
	out, err := marketplace.abi.Unpack("isAcceptable", data)
	if err != nil {
		return *new(bool), err
	}
	out0 := *abi.ConvertType(out[0], new(bool)).(*bool)
	return out0, nil
}

// PackIsDisclosable is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x0a704eb9.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function isDisclosable(bytes32 jobId) view returns(bool)
func (marketplace *Marketplace) PackIsDisclosable(jobId [32]byte) []byte {
	enc, err := marketplace.abi.Pack("isDisclosable", jobId)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackIsDisclosable is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x0a704eb9.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function isDisclosable(bytes32 jobId) view returns(bool)
func (marketplace *Marketplace) TryPackIsDisclosable(jobId [32]byte) ([]byte, error) {
	return marketplace.abi.Pack("isDisclosable", jobId)
}

// UnpackIsDisclosable is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x0a704eb9.
//
// Solidity: function isDisclosable(bytes32 jobId) view returns(bool)
func (marketplace *Marketplace) UnpackIsDisclosable(data []byte) (bool, error) {
	out, err := marketplace.abi.Unpack("isDisclosable", data)
	if err != nil {
		return *new(bool), err
	}
	out0 := *abi.ConvertType(out[0], new(bool)).(*bool)
	return out0, nil
}

// PackJurorFee is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x10118342.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function jurorFee(bytes32 jobId) view returns(uint256)
func (marketplace *Marketplace) PackJurorFee(jobId [32]byte) []byte {
	enc, err := marketplace.abi.Pack("jurorFee", jobId)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackJurorFee is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x10118342.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function jurorFee(bytes32 jobId) view returns(uint256)
func (marketplace *Marketplace) TryPackJurorFee(jobId [32]byte) ([]byte, error) {
	return marketplace.abi.Pack("jurorFee", jobId)
}

// UnpackJurorFee is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x10118342.
//
// Solidity: function jurorFee(bytes32 jobId) view returns(uint256)
func (marketplace *Marketplace) UnpackJurorFee(data []byte) (*big.Int, error) {
	out, err := marketplace.abi.Unpack("jurorFee", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackJury is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x09fd3f6e.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function jury() view returns(address)
func (marketplace *Marketplace) PackJury() []byte {
	enc, err := marketplace.abi.Pack("jury")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackJury is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x09fd3f6e.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function jury() view returns(address)
func (marketplace *Marketplace) TryPackJury() ([]byte, error) {
	return marketplace.abi.Pack("jury")
}

// UnpackJury is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x09fd3f6e.
//
// Solidity: function jury() view returns(address)
func (marketplace *Marketplace) UnpackJury(data []byte) (common.Address, error) {
	out, err := marketplace.abi.Unpack("jury", data)
	if err != nil {
		return *new(common.Address), err
	}
	out0 := *abi.ConvertType(out[0], new(common.Address)).(*common.Address)
	return out0, nil
}

// PackLocks is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x64887425.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function locks(bytes32 , address ) view returns(uint256)
func (marketplace *Marketplace) PackLocks(arg0 [32]byte, arg1 common.Address) []byte {
	enc, err := marketplace.abi.Pack("locks", arg0, arg1)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackLocks is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x64887425.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function locks(bytes32 , address ) view returns(uint256)
func (marketplace *Marketplace) TryPackLocks(arg0 [32]byte, arg1 common.Address) ([]byte, error) {
	return marketplace.abi.Pack("locks", arg0, arg1)
}

// UnpackLocks is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x64887425.
//
// Solidity: function locks(bytes32 , address ) view returns(uint256)
func (marketplace *Marketplace) UnpackLocks(data []byte) (*big.Int, error) {
	out, err := marketplace.abi.Unpack("locks", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackOpenJob is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xa2ce472a.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function openJob((bytes32,bytes32,uint32,uint8,bytes32,bytes32,uint64,uint64,uint8,uint8,uint8,uint256,bool,uint8,uint64,uint64) spec) payable returns(bytes32)
func (marketplace *Marketplace) PackOpenJob(spec MarketTypesJobSpec) []byte {
	enc, err := marketplace.abi.Pack("openJob", spec)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackOpenJob is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xa2ce472a.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function openJob((bytes32,bytes32,uint32,uint8,bytes32,bytes32,uint64,uint64,uint8,uint8,uint8,uint256,bool,uint8,uint64,uint64) spec) payable returns(bytes32)
func (marketplace *Marketplace) TryPackOpenJob(spec MarketTypesJobSpec) ([]byte, error) {
	return marketplace.abi.Pack("openJob", spec)
}

// UnpackOpenJob is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xa2ce472a.
//
// Solidity: function openJob((bytes32,bytes32,uint32,uint8,bytes32,bytes32,uint64,uint64,uint8,uint8,uint8,uint256,bool,uint8,uint64,uint64) spec) payable returns(bytes32)
func (marketplace *Marketplace) UnpackOpenJob(data []byte) ([32]byte, error) {
	out, err := marketplace.abi.Unpack("openJob", data)
	if err != nil {
		return *new([32]byte), err
	}
	out0 := *abi.ConvertType(out[0], new([32]byte)).(*[32]byte)
	return out0, nil
}

// PackProtocolVersion is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x2ae9c600.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function protocolVersion() pure returns(uint16)
func (marketplace *Marketplace) PackProtocolVersion() []byte {
	enc, err := marketplace.abi.Pack("protocolVersion")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackProtocolVersion is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x2ae9c600.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function protocolVersion() pure returns(uint16)
func (marketplace *Marketplace) TryPackProtocolVersion() ([]byte, error) {
	return marketplace.abi.Pack("protocolVersion")
}

// UnpackProtocolVersion is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x2ae9c600.
//
// Solidity: function protocolVersion() pure returns(uint16)
func (marketplace *Marketplace) UnpackProtocolVersion(data []byte) (uint16, error) {
	out, err := marketplace.abi.Unpack("protocolVersion", data)
	if err != nil {
		return *new(uint16), err
	}
	out0 := *abi.ConvertType(out[0], new(uint16)).(*uint16)
	return out0, nil
}

// PackRecordDisagreement is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x073e8149.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function recordDisagreement(bytes32 jobId) returns()
func (marketplace *Marketplace) PackRecordDisagreement(jobId [32]byte) []byte {
	enc, err := marketplace.abi.Pack("recordDisagreement", jobId)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackRecordDisagreement is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x073e8149.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function recordDisagreement(bytes32 jobId) returns()
func (marketplace *Marketplace) TryPackRecordDisagreement(jobId [32]byte) ([]byte, error) {
	return marketplace.abi.Pack("recordDisagreement", jobId)
}

// PackReleaseClaim is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x7bd1c8b9.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function releaseClaim(bytes32 jobId) returns()
func (marketplace *Marketplace) PackReleaseClaim(jobId [32]byte) []byte {
	enc, err := marketplace.abi.Pack("releaseClaim", jobId)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackReleaseClaim is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x7bd1c8b9.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function releaseClaim(bytes32 jobId) returns()
func (marketplace *Marketplace) TryPackReleaseClaim(jobId [32]byte) ([]byte, error) {
	return marketplace.abi.Pack("releaseClaim", jobId)
}

// PackReportFailure is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x5832ae11.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function reportFailure(bytes32 jobId, bytes32 evidenceHash) returns()
func (marketplace *Marketplace) PackReportFailure(jobId [32]byte, evidenceHash [32]byte) []byte {
	enc, err := marketplace.abi.Pack("reportFailure", jobId, evidenceHash)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackReportFailure is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x5832ae11.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function reportFailure(bytes32 jobId, bytes32 evidenceHash) returns()
func (marketplace *Marketplace) TryPackReportFailure(jobId [32]byte, evidenceHash [32]byte) ([]byte, error) {
	return marketplace.abi.Pack("reportFailure", jobId, evidenceHash)
}

// PackReputation is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xc52164c6.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function reputation() view returns(address)
func (marketplace *Marketplace) PackReputation() []byte {
	enc, err := marketplace.abi.Pack("reputation")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackReputation is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xc52164c6.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function reputation() view returns(address)
func (marketplace *Marketplace) TryPackReputation() ([]byte, error) {
	return marketplace.abi.Pack("reputation")
}

// UnpackReputation is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xc52164c6.
//
// Solidity: function reputation() view returns(address)
func (marketplace *Marketplace) UnpackReputation(data []byte) (common.Address, error) {
	out, err := marketplace.abi.Unpack("reputation", data)
	if err != nil {
		return *new(common.Address), err
	}
	out0 := *abi.ConvertType(out[0], new(common.Address)).(*common.Address)
	return out0, nil
}

// PackResolve is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x5c23bdf5.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function resolve(bytes32 jobId) returns()
func (marketplace *Marketplace) PackResolve(jobId [32]byte) []byte {
	enc, err := marketplace.abi.Pack("resolve", jobId)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackResolve is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x5c23bdf5.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function resolve(bytes32 jobId) returns()
func (marketplace *Marketplace) TryPackResolve(jobId [32]byte) ([]byte, error) {
	return marketplace.abi.Pack("resolve", jobId)
}

// PackReveal is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xf569fbd1.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function reveal(bytes32 jobId, bytes32 digest, bytes32 salt) returns()
func (marketplace *Marketplace) PackReveal(jobId [32]byte, digest [32]byte, salt [32]byte) []byte {
	enc, err := marketplace.abi.Pack("reveal", jobId, digest, salt)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackReveal is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xf569fbd1.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function reveal(bytes32 jobId, bytes32 digest, bytes32 salt) returns()
func (marketplace *Marketplace) TryPackReveal(jobId [32]byte, digest [32]byte, salt [32]byte) ([]byte, error) {
	return marketplace.abi.Pack("reveal", jobId, digest, salt)
}

// PackSeal is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xb07eeda8.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function seal(bytes32 jobId) returns()
func (marketplace *Marketplace) PackSeal(jobId [32]byte) []byte {
	enc, err := marketplace.abi.Pack("seal", jobId)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackSeal is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xb07eeda8.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function seal(bytes32 jobId) returns()
func (marketplace *Marketplace) TryPackSeal(jobId [32]byte) ([]byte, error) {
	return marketplace.abi.Pack("seal", jobId)
}

// PackSilenced is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x6b6fb5c3.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function silenced(bytes32 ) view returns(bool)
func (marketplace *Marketplace) PackSilenced(arg0 [32]byte) []byte {
	enc, err := marketplace.abi.Pack("silenced", arg0)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackSilenced is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x6b6fb5c3.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function silenced(bytes32 ) view returns(bool)
func (marketplace *Marketplace) TryPackSilenced(arg0 [32]byte) ([]byte, error) {
	return marketplace.abi.Pack("silenced", arg0)
}

// UnpackSilenced is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x6b6fb5c3.
//
// Solidity: function silenced(bytes32 ) view returns(bool)
func (marketplace *Marketplace) UnpackSilenced(data []byte) (bool, error) {
	out, err := marketplace.abi.Unpack("silenced", data)
	if err != nil {
		return *new(bool), err
	}
	out0 := *abi.ConvertType(out[0], new(bool)).(*bool)
	return out0, nil
}

// PackStake is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x3a4b66f1.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function stake() view returns(address)
func (marketplace *Marketplace) PackStake() []byte {
	enc, err := marketplace.abi.Pack("stake")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackStake is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x3a4b66f1.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function stake() view returns(address)
func (marketplace *Marketplace) TryPackStake() ([]byte, error) {
	return marketplace.abi.Pack("stake")
}

// UnpackStake is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x3a4b66f1.
//
// Solidity: function stake() view returns(address)
func (marketplace *Marketplace) UnpackStake(data []byte) (common.Address, error) {
	out, err := marketplace.abi.Unpack("stake", data)
	if err != nil {
		return *new(common.Address), err
	}
	out0 := *abi.ConvertType(out[0], new(common.Address)).(*common.Address)
	return out0, nil
}

// PackStakeFor is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x9d2323b7.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function stakeFor(bytes32 jobId, uint256 rank) view returns(uint256)
func (marketplace *Marketplace) PackStakeFor(jobId [32]byte, rank *big.Int) []byte {
	enc, err := marketplace.abi.Pack("stakeFor", jobId, rank)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackStakeFor is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x9d2323b7.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function stakeFor(bytes32 jobId, uint256 rank) view returns(uint256)
func (marketplace *Marketplace) TryPackStakeFor(jobId [32]byte, rank *big.Int) ([]byte, error) {
	return marketplace.abi.Pack("stakeFor", jobId, rank)
}

// UnpackStakeFor is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x9d2323b7.
//
// Solidity: function stakeFor(bytes32 jobId, uint256 rank) view returns(uint256)
func (marketplace *Marketplace) UnpackStakeFor(data []byte) (*big.Int, error) {
	out, err := marketplace.abi.Unpack("stakeFor", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackTimeoutAssignment is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x3e0ce337.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function timeoutAssignment(bytes32 jobId, address miner) returns()
func (marketplace *Marketplace) PackTimeoutAssignment(jobId [32]byte, miner common.Address) []byte {
	enc, err := marketplace.abi.Pack("timeoutAssignment", jobId, miner)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackTimeoutAssignment is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x3e0ce337.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function timeoutAssignment(bytes32 jobId, address miner) returns()
func (marketplace *Marketplace) TryPackTimeoutAssignment(jobId [32]byte, miner common.Address) ([]byte, error) {
	return marketplace.abi.Pack("timeoutAssignment", jobId, miner)
}

// PackTimeoutChargeBps is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xa49e078a.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function timeoutChargeBps() view returns(uint16)
func (marketplace *Marketplace) PackTimeoutChargeBps() []byte {
	enc, err := marketplace.abi.Pack("timeoutChargeBps")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackTimeoutChargeBps is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xa49e078a.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function timeoutChargeBps() view returns(uint16)
func (marketplace *Marketplace) TryPackTimeoutChargeBps() ([]byte, error) {
	return marketplace.abi.Pack("timeoutChargeBps")
}

// UnpackTimeoutChargeBps is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xa49e078a.
//
// Solidity: function timeoutChargeBps() view returns(uint16)
func (marketplace *Marketplace) UnpackTimeoutChargeBps(data []byte) (uint16, error) {
	out, err := marketplace.abi.Unpack("timeoutChargeBps", data)
	if err != nil {
		return *new(uint16), err
	}
	out0 := *abi.ConvertType(out[0], new(uint16)).(*uint16)
	return out0, nil
}

// PackTimeoutCommitterShareBps is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x1c482528.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function timeoutCommitterShareBps() view returns(uint16)
func (marketplace *Marketplace) PackTimeoutCommitterShareBps() []byte {
	enc, err := marketplace.abi.Pack("timeoutCommitterShareBps")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackTimeoutCommitterShareBps is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x1c482528.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function timeoutCommitterShareBps() view returns(uint16)
func (marketplace *Marketplace) TryPackTimeoutCommitterShareBps() ([]byte, error) {
	return marketplace.abi.Pack("timeoutCommitterShareBps")
}

// UnpackTimeoutCommitterShareBps is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x1c482528.
//
// Solidity: function timeoutCommitterShareBps() view returns(uint16)
func (marketplace *Marketplace) UnpackTimeoutCommitterShareBps(data []byte) (uint16, error) {
	out, err := marketplace.abi.Unpack("timeoutCommitterShareBps", data)
	if err != nil {
		return *new(uint16), err
	}
	out0 := *abi.ConvertType(out[0], new(uint16)).(*uint16)
	return out0, nil
}

// PackWithdrawFunding is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xc8209ccd.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function withdrawFunding(bytes32 jobId) returns()
func (marketplace *Marketplace) PackWithdrawFunding(jobId [32]byte) []byte {
	enc, err := marketplace.abi.Pack("withdrawFunding", jobId)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackWithdrawFunding is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xc8209ccd.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function withdrawFunding(bytes32 jobId) returns()
func (marketplace *Marketplace) TryPackWithdrawFunding(jobId [32]byte) ([]byte, error) {
	return marketplace.abi.Pack("withdrawFunding", jobId)
}

// MarketplaceAdmissionClosed represents a AdmissionClosed event raised by the Marketplace contract.
type MarketplaceAdmissionClosed struct {
	JobId [32]byte
	Raw   *types.Log // Blockchain specific contextual infos
}

const MarketplaceAdmissionClosedEventName = "AdmissionClosed"

// ContractEventName returns the user-defined event name.
func (MarketplaceAdmissionClosed) ContractEventName() string {
	return MarketplaceAdmissionClosedEventName
}

// UnpackAdmissionClosedEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event AdmissionClosed(bytes32 indexed jobId)
func (marketplace *Marketplace) UnpackAdmissionClosedEvent(log *types.Log) (*MarketplaceAdmissionClosed, error) {
	event := "AdmissionClosed"
	if len(log.Topics) == 0 || log.Topics[0] != marketplace.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(MarketplaceAdmissionClosed)
	if len(log.Data) > 0 {
		if err := marketplace.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range marketplace.abi.Events[event].Inputs {
		if arg.Indexed {
			indexed = append(indexed, arg)
		}
	}
	if err := abi.ParseTopics(out, indexed, log.Topics[1:]); err != nil {
		return nil, err
	}
	out.Raw = log
	return out, nil
}

// MarketplaceAssigned represents a Assigned event raised by the Marketplace contract.
type MarketplaceAssigned struct {
	JobId    [32]byte
	Miner    common.Address
	Deadline uint64
	Raw      *types.Log // Blockchain specific contextual infos
}

const MarketplaceAssignedEventName = "Assigned"

// ContractEventName returns the user-defined event name.
func (MarketplaceAssigned) ContractEventName() string {
	return MarketplaceAssignedEventName
}

// UnpackAssignedEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event Assigned(bytes32 indexed jobId, address indexed miner, uint64 deadline)
func (marketplace *Marketplace) UnpackAssignedEvent(log *types.Log) (*MarketplaceAssigned, error) {
	event := "Assigned"
	if len(log.Topics) == 0 || log.Topics[0] != marketplace.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(MarketplaceAssigned)
	if len(log.Data) > 0 {
		if err := marketplace.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range marketplace.abi.Events[event].Inputs {
		if arg.Indexed {
			indexed = append(indexed, arg)
		}
	}
	if err := abi.ParseTopics(out, indexed, log.Topics[1:]); err != nil {
		return nil, err
	}
	out.Raw = log
	return out, nil
}

// MarketplaceAssignmentTimedOut represents a AssignmentTimedOut event raised by the Marketplace contract.
type MarketplaceAssignmentTimedOut struct {
	JobId [32]byte
	Miner common.Address
	Raw   *types.Log // Blockchain specific contextual infos
}

const MarketplaceAssignmentTimedOutEventName = "AssignmentTimedOut"

// ContractEventName returns the user-defined event name.
func (MarketplaceAssignmentTimedOut) ContractEventName() string {
	return MarketplaceAssignmentTimedOutEventName
}

// UnpackAssignmentTimedOutEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event AssignmentTimedOut(bytes32 indexed jobId, address indexed miner)
func (marketplace *Marketplace) UnpackAssignmentTimedOutEvent(log *types.Log) (*MarketplaceAssignmentTimedOut, error) {
	event := "AssignmentTimedOut"
	if len(log.Topics) == 0 || log.Topics[0] != marketplace.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(MarketplaceAssignmentTimedOut)
	if len(log.Data) > 0 {
		if err := marketplace.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range marketplace.abi.Events[event].Inputs {
		if arg.Indexed {
			indexed = append(indexed, arg)
		}
	}
	if err := abi.ParseTopics(out, indexed, log.Topics[1:]); err != nil {
		return nil, err
	}
	out.Raw = log
	return out, nil
}

// MarketplaceClaimReleased represents a ClaimReleased event raised by the Marketplace contract.
type MarketplaceClaimReleased struct {
	JobId [32]byte
	Miner common.Address
	Raw   *types.Log // Blockchain specific contextual infos
}

const MarketplaceClaimReleasedEventName = "ClaimReleased"

// ContractEventName returns the user-defined event name.
func (MarketplaceClaimReleased) ContractEventName() string {
	return MarketplaceClaimReleasedEventName
}

// UnpackClaimReleasedEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event ClaimReleased(bytes32 indexed jobId, address indexed miner)
func (marketplace *Marketplace) UnpackClaimReleasedEvent(log *types.Log) (*MarketplaceClaimReleased, error) {
	event := "ClaimReleased"
	if len(log.Topics) == 0 || log.Topics[0] != marketplace.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(MarketplaceClaimReleased)
	if len(log.Data) > 0 {
		if err := marketplace.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range marketplace.abi.Events[event].Inputs {
		if arg.Indexed {
			indexed = append(indexed, arg)
		}
	}
	if err := abi.ParseTopics(out, indexed, log.Topics[1:]); err != nil {
		return nil, err
	}
	out.Raw = log
	return out, nil
}

// MarketplaceClaimed represents a Claimed event raised by the Marketplace contract.
type MarketplaceClaimed struct {
	JobId [32]byte
	Miner common.Address
	Raw   *types.Log // Blockchain specific contextual infos
}

const MarketplaceClaimedEventName = "Claimed"

// ContractEventName returns the user-defined event name.
func (MarketplaceClaimed) ContractEventName() string {
	return MarketplaceClaimedEventName
}

// UnpackClaimedEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event Claimed(bytes32 indexed jobId, address indexed miner)
func (marketplace *Marketplace) UnpackClaimedEvent(log *types.Log) (*MarketplaceClaimed, error) {
	event := "Claimed"
	if len(log.Topics) == 0 || log.Topics[0] != marketplace.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(MarketplaceClaimed)
	if len(log.Data) > 0 {
		if err := marketplace.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range marketplace.abi.Events[event].Inputs {
		if arg.Indexed {
			indexed = append(indexed, arg)
		}
	}
	if err := abi.ParseTopics(out, indexed, log.Topics[1:]); err != nil {
		return nil, err
	}
	out.Raw = log
	return out, nil
}

// MarketplaceInputsAnnounced represents a InputsAnnounced event raised by the Marketplace contract.
type MarketplaceInputsAnnounced struct {
	JobId     [32]byte
	Announcer common.Address
	Location  string
	Raw       *types.Log // Blockchain specific contextual infos
}

const MarketplaceInputsAnnouncedEventName = "InputsAnnounced"

// ContractEventName returns the user-defined event name.
func (MarketplaceInputsAnnounced) ContractEventName() string {
	return MarketplaceInputsAnnouncedEventName
}

// UnpackInputsAnnouncedEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event InputsAnnounced(bytes32 indexed jobId, address indexed announcer, string location)
func (marketplace *Marketplace) UnpackInputsAnnouncedEvent(log *types.Log) (*MarketplaceInputsAnnounced, error) {
	event := "InputsAnnounced"
	if len(log.Topics) == 0 || log.Topics[0] != marketplace.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(MarketplaceInputsAnnounced)
	if len(log.Data) > 0 {
		if err := marketplace.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range marketplace.abi.Events[event].Inputs {
		if arg.Indexed {
			indexed = append(indexed, arg)
		}
	}
	if err := abi.ParseTopics(out, indexed, log.Topics[1:]); err != nil {
		return nil, err
	}
	out.Raw = log
	return out, nil
}

// MarketplaceJobAccepted represents a JobAccepted event raised by the Marketplace contract.
type MarketplaceJobAccepted struct {
	JobId  [32]byte
	Digest [32]byte
	Raw    *types.Log // Blockchain specific contextual infos
}

const MarketplaceJobAcceptedEventName = "JobAccepted"

// ContractEventName returns the user-defined event name.
func (MarketplaceJobAccepted) ContractEventName() string {
	return MarketplaceJobAcceptedEventName
}

// UnpackJobAcceptedEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event JobAccepted(bytes32 indexed jobId, bytes32 indexed digest)
func (marketplace *Marketplace) UnpackJobAcceptedEvent(log *types.Log) (*MarketplaceJobAccepted, error) {
	event := "JobAccepted"
	if len(log.Topics) == 0 || log.Topics[0] != marketplace.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(MarketplaceJobAccepted)
	if len(log.Data) > 0 {
		if err := marketplace.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range marketplace.abi.Events[event].Inputs {
		if arg.Indexed {
			indexed = append(indexed, arg)
		}
	}
	if err := abi.ParseTopics(out, indexed, log.Topics[1:]); err != nil {
		return nil, err
	}
	out.Raw = log
	return out, nil
}

// MarketplaceJobCancelled represents a JobCancelled event raised by the Marketplace contract.
type MarketplaceJobCancelled struct {
	JobId [32]byte
	Raw   *types.Log // Blockchain specific contextual infos
}

const MarketplaceJobCancelledEventName = "JobCancelled"

// ContractEventName returns the user-defined event name.
func (MarketplaceJobCancelled) ContractEventName() string {
	return MarketplaceJobCancelledEventName
}

// UnpackJobCancelledEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event JobCancelled(bytes32 indexed jobId)
func (marketplace *Marketplace) UnpackJobCancelledEvent(log *types.Log) (*MarketplaceJobCancelled, error) {
	event := "JobCancelled"
	if len(log.Topics) == 0 || log.Topics[0] != marketplace.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(MarketplaceJobCancelled)
	if len(log.Data) > 0 {
		if err := marketplace.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range marketplace.abi.Events[event].Inputs {
		if arg.Indexed {
			indexed = append(indexed, arg)
		}
	}
	if err := abi.ParseTopics(out, indexed, log.Topics[1:]); err != nil {
		return nil, err
	}
	out.Raw = log
	return out, nil
}

// MarketplaceJobDisputed represents a JobDisputed event raised by the Marketplace contract.
type MarketplaceJobDisputed struct {
	JobId      [32]byte
	Challenger common.Address
	Raw        *types.Log // Blockchain specific contextual infos
}

const MarketplaceJobDisputedEventName = "JobDisputed"

// ContractEventName returns the user-defined event name.
func (MarketplaceJobDisputed) ContractEventName() string {
	return MarketplaceJobDisputedEventName
}

// UnpackJobDisputedEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event JobDisputed(bytes32 indexed jobId, address indexed challenger)
func (marketplace *Marketplace) UnpackJobDisputedEvent(log *types.Log) (*MarketplaceJobDisputed, error) {
	event := "JobDisputed"
	if len(log.Topics) == 0 || log.Topics[0] != marketplace.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(MarketplaceJobDisputed)
	if len(log.Data) > 0 {
		if err := marketplace.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range marketplace.abi.Events[event].Inputs {
		if arg.Indexed {
			indexed = append(indexed, arg)
		}
	}
	if err := abi.ParseTopics(out, indexed, log.Topics[1:]); err != nil {
		return nil, err
	}
	out.Raw = log
	return out, nil
}

// MarketplaceJobExpired represents a JobExpired event raised by the Marketplace contract.
type MarketplaceJobExpired struct {
	JobId [32]byte
	Raw   *types.Log // Blockchain specific contextual infos
}

const MarketplaceJobExpiredEventName = "JobExpired"

// ContractEventName returns the user-defined event name.
func (MarketplaceJobExpired) ContractEventName() string {
	return MarketplaceJobExpiredEventName
}

// UnpackJobExpiredEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event JobExpired(bytes32 indexed jobId)
func (marketplace *Marketplace) UnpackJobExpiredEvent(log *types.Log) (*MarketplaceJobExpired, error) {
	event := "JobExpired"
	if len(log.Topics) == 0 || log.Topics[0] != marketplace.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(MarketplaceJobExpired)
	if len(log.Data) > 0 {
		if err := marketplace.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range marketplace.abi.Events[event].Inputs {
		if arg.Indexed {
			indexed = append(indexed, arg)
		}
	}
	if err := abi.ParseTopics(out, indexed, log.Topics[1:]); err != nil {
		return nil, err
	}
	out.Raw = log
	return out, nil
}

// MarketplaceJobOpened represents a JobOpened event raised by the Marketplace contract.
type MarketplaceJobOpened struct {
	JobId   [32]byte
	Client  common.Address
	GroupId [32]byte
	Raw     *types.Log // Blockchain specific contextual infos
}

const MarketplaceJobOpenedEventName = "JobOpened"

// ContractEventName returns the user-defined event name.
func (MarketplaceJobOpened) ContractEventName() string {
	return MarketplaceJobOpenedEventName
}

// UnpackJobOpenedEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event JobOpened(bytes32 indexed jobId, address indexed client, bytes32 indexed groupId)
func (marketplace *Marketplace) UnpackJobOpenedEvent(log *types.Log) (*MarketplaceJobOpened, error) {
	event := "JobOpened"
	if len(log.Topics) == 0 || log.Topics[0] != marketplace.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(MarketplaceJobOpened)
	if len(log.Data) > 0 {
		if err := marketplace.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range marketplace.abi.Events[event].Inputs {
		if arg.Indexed {
			indexed = append(indexed, arg)
		}
	}
	if err := abi.ParseTopics(out, indexed, log.Topics[1:]); err != nil {
		return nil, err
	}
	out.Raw = log
	return out, nil
}

// MarketplaceJobSilenced represents a JobSilenced event raised by the Marketplace contract.
type MarketplaceJobSilenced struct {
	JobId         [32]byte
	Digest        [32]byte
	FinalizableAt uint64
	Raw           *types.Log // Blockchain specific contextual infos
}

const MarketplaceJobSilencedEventName = "JobSilenced"

// ContractEventName returns the user-defined event name.
func (MarketplaceJobSilenced) ContractEventName() string {
	return MarketplaceJobSilencedEventName
}

// UnpackJobSilencedEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event JobSilenced(bytes32 indexed jobId, bytes32 indexed digest, uint64 finalizableAt)
func (marketplace *Marketplace) UnpackJobSilencedEvent(log *types.Log) (*MarketplaceJobSilenced, error) {
	event := "JobSilenced"
	if len(log.Topics) == 0 || log.Topics[0] != marketplace.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(MarketplaceJobSilenced)
	if len(log.Data) > 0 {
		if err := marketplace.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range marketplace.abi.Events[event].Inputs {
		if arg.Indexed {
			indexed = append(indexed, arg)
		}
	}
	if err := abi.ParseTopics(out, indexed, log.Topics[1:]); err != nil {
		return nil, err
	}
	out.Raw = log
	return out, nil
}
