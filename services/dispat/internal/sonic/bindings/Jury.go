//go:build !tinygo

// Code generated via abigen V2 - DO NOT EDIT.
// This file is a generated binding and any manual changes will be lost.

package bindings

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

// DispatJuryCase is an auto generated low-level Go binding around an user-defined struct.
type DispatJuryCase struct {
	Phase            uint8
	Round            uint8
	HasMajority      bool
	IsUpheld         bool
	IsSettled        bool
	FirstHasMajority bool
	FirstIsUpheld    bool
	CreatedBlock     uint64
	AppealEnd        uint64
	VotingSeconds    uint64
	Fee              *big.Int
	Paid             [32]byte
	Verdict          [32]byte
	FirstVerdict     [32]byte
	Appellant        common.Address
}

// DispatJuryRound is an auto generated low-level Go binding around an user-defined struct.
type DispatJuryRound struct {
	Seed         [32]byte
	DrawBlock    uint64
	SeedDeadline uint64
	ClaimEnd     uint64
	CommitEnd    uint64
	RevealEnd    uint64
	Reschedules  uint16
	IsUnseated   bool
	IsLapsed     bool
}

// DispatJurySeat is an auto generated low-level Go binding around an user-defined struct.
type DispatJurySeat struct {
	Juror  common.Address
	Locked *big.Int
	Key    [32]byte
}

// JuryMetaData contains all meta data concerning the Jury contract.
var JuryMetaData = bind.MetaData{
	ABI: "[{\"type\":\"function\",\"name\":\"APPEAL_SIZE\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"uint8\",\"internalType\":\"uint8\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"JUROR_LOCK_MULTIPLE\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"JURY_SIZE\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"uint8\",\"internalType\":\"uint8\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"NO_INPUTS\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"POOL_SEATS\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"SEAT_FLOOR_DIVISOR\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"SEED_SECONDS\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"uint64\",\"internalType\":\"uint64\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"admit\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"client\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"fee\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"createdBlock\",\"type\":\"uint64\",\"internalType\":\"uint64\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"appeal\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"payable\"},{\"type\":\"function\",\"name\":\"claimSeat\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"ticket\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"close\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"commitVote\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"commitment\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"draw\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"getCase\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[{\"name\":\"\",\"type\":\"tuple\",\"internalType\":\"structDispatJury.Case\",\"components\":[{\"name\":\"phase\",\"type\":\"uint8\",\"internalType\":\"enumDispatJury.Phase\"},{\"name\":\"round\",\"type\":\"uint8\",\"internalType\":\"uint8\"},{\"name\":\"hasMajority\",\"type\":\"bool\",\"internalType\":\"bool\"},{\"name\":\"isUpheld\",\"type\":\"bool\",\"internalType\":\"bool\"},{\"name\":\"isSettled\",\"type\":\"bool\",\"internalType\":\"bool\"},{\"name\":\"firstHasMajority\",\"type\":\"bool\",\"internalType\":\"bool\"},{\"name\":\"firstIsUpheld\",\"type\":\"bool\",\"internalType\":\"bool\"},{\"name\":\"createdBlock\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"appealEnd\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"votingSeconds\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"fee\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"paid\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"verdict\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"firstVerdict\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"appellant\",\"type\":\"address\",\"internalType\":\"address\"}]}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"getRound\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"round\",\"type\":\"uint8\",\"internalType\":\"uint8\"}],\"outputs\":[{\"name\":\"\",\"type\":\"tuple\",\"internalType\":\"structDispatJury.Round\",\"components\":[{\"name\":\"seed\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"drawBlock\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"seedDeadline\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"claimEnd\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"commitEnd\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"revealEnd\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"reschedules\",\"type\":\"uint16\",\"internalType\":\"uint16\"},{\"name\":\"isUnseated\",\"type\":\"bool\",\"internalType\":\"bool\"},{\"name\":\"isLapsed\",\"type\":\"bool\",\"internalType\":\"bool\"}]}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"getSeats\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"round\",\"type\":\"uint8\",\"internalType\":\"uint8\"}],\"outputs\":[{\"name\":\"\",\"type\":\"tuple[]\",\"internalType\":\"structDispatJury.Seat[]\",\"components\":[{\"name\":\"juror\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"locked\",\"type\":\"uint96\",\"internalType\":\"uint96\"},{\"name\":\"key\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}]}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"marketplace\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"reservations\",\"inputs\":[{\"name\":\"\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"reserved\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"revealVote\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"digest\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"salt\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"revealedSeats\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"round\",\"type\":\"uint8\",\"internalType\":\"uint8\"}],\"outputs\":[{\"name\":\"count\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"rule\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"seatJury\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"seatedCount\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"round\",\"type\":\"uint8\",\"internalType\":\"uint8\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"stake\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"contractDispatStake\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"ticketKey\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"round\",\"type\":\"uint8\",\"internalType\":\"uint8\"},{\"name\":\"juror\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"ticket\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"outputs\":[{\"name\":\"\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"verdict\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[{\"name\":\"isFinal\",\"type\":\"bool\",\"internalType\":\"bool\"},{\"name\":\"hasMajority\",\"type\":\"bool\",\"internalType\":\"bool\"},{\"name\":\"digest\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"isUnseated\",\"type\":\"bool\",\"internalType\":\"bool\"},{\"name\":\"isUpheld\",\"type\":\"bool\",\"internalType\":\"bool\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"voteCommitment\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"round\",\"type\":\"uint8\",\"internalType\":\"uint8\"},{\"name\":\"juror\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"digest\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"salt\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[{\"name\":\"\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"stateMutability\":\"view\"},{\"type\":\"event\",\"name\":\"CaseFinal\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"hasMajority\",\"type\":\"bool\",\"indexed\":false,\"internalType\":\"bool\"},{\"name\":\"verdict\",\"type\":\"bytes32\",\"indexed\":false,\"internalType\":\"bytes32\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"CaseOpened\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"round\",\"type\":\"uint8\",\"indexed\":false,\"internalType\":\"uint8\"},{\"name\":\"drawBlock\",\"type\":\"uint64\",\"indexed\":false,\"internalType\":\"uint64\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"JurorDrawn\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"round\",\"type\":\"uint8\",\"indexed\":true,\"internalType\":\"uint8\"},{\"name\":\"juror\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"SeatsReleased\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"amount\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"reserved\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"SeatsReserved\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"amount\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"reserved\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"SeedDrawn\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"round\",\"type\":\"uint8\",\"indexed\":true,\"internalType\":\"uint8\"},{\"name\":\"seed\",\"type\":\"bytes32\",\"indexed\":false,\"internalType\":\"bytes32\"},{\"name\":\"claimEnd\",\"type\":\"uint64\",\"indexed\":false,\"internalType\":\"uint64\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"SeedLapsed\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"round\",\"type\":\"uint8\",\"indexed\":true,\"internalType\":\"uint8\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"SeedRescheduled\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"round\",\"type\":\"uint8\",\"indexed\":true,\"internalType\":\"uint8\"},{\"name\":\"drawBlock\",\"type\":\"uint64\",\"indexed\":false,\"internalType\":\"uint64\"},{\"name\":\"reschedules\",\"type\":\"uint16\",\"indexed\":false,\"internalType\":\"uint16\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"VoteRevealed\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"round\",\"type\":\"uint8\",\"indexed\":true,\"internalType\":\"uint8\"},{\"name\":\"juror\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"digest\",\"type\":\"bytes32\",\"indexed\":false,\"internalType\":\"bytes32\"}],\"anonymous\":false}]",
	ID:  "Jury",
}

// Jury is an auto generated Go binding around an Ethereum contract.
type Jury struct {
	abi abi.ABI
}

// NewJury creates a new instance of Jury.
func NewJury() *Jury {
	parsed, err := JuryMetaData.ParseABI()
	if err != nil {
		panic(errors.New("invalid ABI: " + err.Error()))
	}
	return &Jury{abi: *parsed}
}

// Instance creates a wrapper for a deployed contract instance at the given address.
// Use this to create the instance object passed to abigen v2 library functions Call, Transact, etc.
func (c *Jury) Instance(backend bind.ContractBackend, addr common.Address) *bind.BoundContract {
	return bind.NewBoundContract(addr, c.abi, backend, backend, backend)
}

// PackAPPEALSIZE is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x0fcbdf2c.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function APPEAL_SIZE() view returns(uint8)
func (jury *Jury) PackAPPEALSIZE() []byte {
	enc, err := jury.abi.Pack("APPEAL_SIZE")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackAPPEALSIZE is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x0fcbdf2c.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function APPEAL_SIZE() view returns(uint8)
func (jury *Jury) TryPackAPPEALSIZE() ([]byte, error) {
	return jury.abi.Pack("APPEAL_SIZE")
}

// UnpackAPPEALSIZE is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x0fcbdf2c.
//
// Solidity: function APPEAL_SIZE() view returns(uint8)
func (jury *Jury) UnpackAPPEALSIZE(data []byte) (uint8, error) {
	out, err := jury.abi.Unpack("APPEAL_SIZE", data)
	if err != nil {
		return *new(uint8), err
	}
	out0 := *abi.ConvertType(out[0], new(uint8)).(*uint8)
	return out0, nil
}

// PackJURORLOCKMULTIPLE is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xa212ce6e.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function JUROR_LOCK_MULTIPLE() view returns(uint256)
func (jury *Jury) PackJURORLOCKMULTIPLE() []byte {
	enc, err := jury.abi.Pack("JUROR_LOCK_MULTIPLE")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackJURORLOCKMULTIPLE is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xa212ce6e.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function JUROR_LOCK_MULTIPLE() view returns(uint256)
func (jury *Jury) TryPackJURORLOCKMULTIPLE() ([]byte, error) {
	return jury.abi.Pack("JUROR_LOCK_MULTIPLE")
}

// UnpackJURORLOCKMULTIPLE is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xa212ce6e.
//
// Solidity: function JUROR_LOCK_MULTIPLE() view returns(uint256)
func (jury *Jury) UnpackJURORLOCKMULTIPLE(data []byte) (*big.Int, error) {
	out, err := jury.abi.Unpack("JUROR_LOCK_MULTIPLE", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackJURYSIZE is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xafaec527.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function JURY_SIZE() view returns(uint8)
func (jury *Jury) PackJURYSIZE() []byte {
	enc, err := jury.abi.Pack("JURY_SIZE")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackJURYSIZE is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xafaec527.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function JURY_SIZE() view returns(uint8)
func (jury *Jury) TryPackJURYSIZE() ([]byte, error) {
	return jury.abi.Pack("JURY_SIZE")
}

// UnpackJURYSIZE is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xafaec527.
//
// Solidity: function JURY_SIZE() view returns(uint8)
func (jury *Jury) UnpackJURYSIZE(data []byte) (uint8, error) {
	out, err := jury.abi.Unpack("JURY_SIZE", data)
	if err != nil {
		return *new(uint8), err
	}
	out0 := *abi.ConvertType(out[0], new(uint8)).(*uint8)
	return out0, nil
}

// PackNOINPUTS is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x08838c93.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function NO_INPUTS() view returns(bytes32)
func (jury *Jury) PackNOINPUTS() []byte {
	enc, err := jury.abi.Pack("NO_INPUTS")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackNOINPUTS is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x08838c93.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function NO_INPUTS() view returns(bytes32)
func (jury *Jury) TryPackNOINPUTS() ([]byte, error) {
	return jury.abi.Pack("NO_INPUTS")
}

// UnpackNOINPUTS is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x08838c93.
//
// Solidity: function NO_INPUTS() view returns(bytes32)
func (jury *Jury) UnpackNOINPUTS(data []byte) ([32]byte, error) {
	out, err := jury.abi.Unpack("NO_INPUTS", data)
	if err != nil {
		return *new([32]byte), err
	}
	out0 := *abi.ConvertType(out[0], new([32]byte)).(*[32]byte)
	return out0, nil
}

// PackPOOLSEATS is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x2993d418.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function POOL_SEATS() view returns(uint256)
func (jury *Jury) PackPOOLSEATS() []byte {
	enc, err := jury.abi.Pack("POOL_SEATS")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackPOOLSEATS is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x2993d418.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function POOL_SEATS() view returns(uint256)
func (jury *Jury) TryPackPOOLSEATS() ([]byte, error) {
	return jury.abi.Pack("POOL_SEATS")
}

// UnpackPOOLSEATS is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x2993d418.
//
// Solidity: function POOL_SEATS() view returns(uint256)
func (jury *Jury) UnpackPOOLSEATS(data []byte) (*big.Int, error) {
	out, err := jury.abi.Unpack("POOL_SEATS", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackSEATFLOORDIVISOR is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x383821f9.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function SEAT_FLOOR_DIVISOR() view returns(uint256)
func (jury *Jury) PackSEATFLOORDIVISOR() []byte {
	enc, err := jury.abi.Pack("SEAT_FLOOR_DIVISOR")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackSEATFLOORDIVISOR is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x383821f9.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function SEAT_FLOOR_DIVISOR() view returns(uint256)
func (jury *Jury) TryPackSEATFLOORDIVISOR() ([]byte, error) {
	return jury.abi.Pack("SEAT_FLOOR_DIVISOR")
}

// UnpackSEATFLOORDIVISOR is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x383821f9.
//
// Solidity: function SEAT_FLOOR_DIVISOR() view returns(uint256)
func (jury *Jury) UnpackSEATFLOORDIVISOR(data []byte) (*big.Int, error) {
	out, err := jury.abi.Unpack("SEAT_FLOOR_DIVISOR", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackSEEDSECONDS is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x8ca9d567.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function SEED_SECONDS() view returns(uint64)
func (jury *Jury) PackSEEDSECONDS() []byte {
	enc, err := jury.abi.Pack("SEED_SECONDS")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackSEEDSECONDS is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x8ca9d567.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function SEED_SECONDS() view returns(uint64)
func (jury *Jury) TryPackSEEDSECONDS() ([]byte, error) {
	return jury.abi.Pack("SEED_SECONDS")
}

// UnpackSEEDSECONDS is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x8ca9d567.
//
// Solidity: function SEED_SECONDS() view returns(uint64)
func (jury *Jury) UnpackSEEDSECONDS(data []byte) (uint64, error) {
	out, err := jury.abi.Unpack("SEED_SECONDS", data)
	if err != nil {
		return *new(uint64), err
	}
	out0 := *abi.ConvertType(out[0], new(uint64)).(*uint64)
	return out0, nil
}

// PackAdmit is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x4e62d166.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function admit(bytes32 jobId, address client, uint256 fee, uint64 createdBlock) returns()
func (jury *Jury) PackAdmit(jobId [32]byte, client common.Address, fee *big.Int, createdBlock uint64) []byte {
	enc, err := jury.abi.Pack("admit", jobId, client, fee, createdBlock)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackAdmit is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x4e62d166.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function admit(bytes32 jobId, address client, uint256 fee, uint64 createdBlock) returns()
func (jury *Jury) TryPackAdmit(jobId [32]byte, client common.Address, fee *big.Int, createdBlock uint64) ([]byte, error) {
	return jury.abi.Pack("admit", jobId, client, fee, createdBlock)
}

// PackAppeal is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xece1de44.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function appeal(bytes32 jobId) payable returns()
func (jury *Jury) PackAppeal(jobId [32]byte) []byte {
	enc, err := jury.abi.Pack("appeal", jobId)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackAppeal is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xece1de44.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function appeal(bytes32 jobId) payable returns()
func (jury *Jury) TryPackAppeal(jobId [32]byte) ([]byte, error) {
	return jury.abi.Pack("appeal", jobId)
}

// PackClaimSeat is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x4163d438.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function claimSeat(bytes32 jobId, uint256 ticket) returns()
func (jury *Jury) PackClaimSeat(jobId [32]byte, ticket *big.Int) []byte {
	enc, err := jury.abi.Pack("claimSeat", jobId, ticket)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackClaimSeat is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x4163d438.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function claimSeat(bytes32 jobId, uint256 ticket) returns()
func (jury *Jury) TryPackClaimSeat(jobId [32]byte, ticket *big.Int) ([]byte, error) {
	return jury.abi.Pack("claimSeat", jobId, ticket)
}

// PackClose is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x39c79e0c.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function close(bytes32 jobId) returns()
func (jury *Jury) PackClose(jobId [32]byte) []byte {
	enc, err := jury.abi.Pack("close", jobId)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackClose is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x39c79e0c.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function close(bytes32 jobId) returns()
func (jury *Jury) TryPackClose(jobId [32]byte) ([]byte, error) {
	return jury.abi.Pack("close", jobId)
}

// PackCommitVote is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x3bbd2235.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function commitVote(bytes32 jobId, bytes32 commitment) returns()
func (jury *Jury) PackCommitVote(jobId [32]byte, commitment [32]byte) []byte {
	enc, err := jury.abi.Pack("commitVote", jobId, commitment)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackCommitVote is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x3bbd2235.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function commitVote(bytes32 jobId, bytes32 commitment) returns()
func (jury *Jury) TryPackCommitVote(jobId [32]byte, commitment [32]byte) ([]byte, error) {
	return jury.abi.Pack("commitVote", jobId, commitment)
}

// PackDraw is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x629374ab.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function draw(bytes32 jobId) returns()
func (jury *Jury) PackDraw(jobId [32]byte) []byte {
	enc, err := jury.abi.Pack("draw", jobId)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackDraw is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x629374ab.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function draw(bytes32 jobId) returns()
func (jury *Jury) TryPackDraw(jobId [32]byte) ([]byte, error) {
	return jury.abi.Pack("draw", jobId)
}

// PackGetCase is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x487e19d5.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function getCase(bytes32 jobId) view returns((uint8,uint8,bool,bool,bool,bool,bool,uint64,uint64,uint64,uint256,bytes32,bytes32,bytes32,address))
func (jury *Jury) PackGetCase(jobId [32]byte) []byte {
	enc, err := jury.abi.Pack("getCase", jobId)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackGetCase is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x487e19d5.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function getCase(bytes32 jobId) view returns((uint8,uint8,bool,bool,bool,bool,bool,uint64,uint64,uint64,uint256,bytes32,bytes32,bytes32,address))
func (jury *Jury) TryPackGetCase(jobId [32]byte) ([]byte, error) {
	return jury.abi.Pack("getCase", jobId)
}

// UnpackGetCase is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x487e19d5.
//
// Solidity: function getCase(bytes32 jobId) view returns((uint8,uint8,bool,bool,bool,bool,bool,uint64,uint64,uint64,uint256,bytes32,bytes32,bytes32,address))
func (jury *Jury) UnpackGetCase(data []byte) (DispatJuryCase, error) {
	out, err := jury.abi.Unpack("getCase", data)
	if err != nil {
		return *new(DispatJuryCase), err
	}
	out0 := *abi.ConvertType(out[0], new(DispatJuryCase)).(*DispatJuryCase)
	return out0, nil
}

// PackGetRound is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x03f2202f.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function getRound(bytes32 jobId, uint8 round) view returns((bytes32,uint64,uint64,uint64,uint64,uint64,uint16,bool,bool))
func (jury *Jury) PackGetRound(jobId [32]byte, round uint8) []byte {
	enc, err := jury.abi.Pack("getRound", jobId, round)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackGetRound is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x03f2202f.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function getRound(bytes32 jobId, uint8 round) view returns((bytes32,uint64,uint64,uint64,uint64,uint64,uint16,bool,bool))
func (jury *Jury) TryPackGetRound(jobId [32]byte, round uint8) ([]byte, error) {
	return jury.abi.Pack("getRound", jobId, round)
}

// UnpackGetRound is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x03f2202f.
//
// Solidity: function getRound(bytes32 jobId, uint8 round) view returns((bytes32,uint64,uint64,uint64,uint64,uint64,uint16,bool,bool))
func (jury *Jury) UnpackGetRound(data []byte) (DispatJuryRound, error) {
	out, err := jury.abi.Unpack("getRound", data)
	if err != nil {
		return *new(DispatJuryRound), err
	}
	out0 := *abi.ConvertType(out[0], new(DispatJuryRound)).(*DispatJuryRound)
	return out0, nil
}

// PackGetSeats is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x2d3e2099.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function getSeats(bytes32 jobId, uint8 round) view returns((address,uint96,bytes32)[])
func (jury *Jury) PackGetSeats(jobId [32]byte, round uint8) []byte {
	enc, err := jury.abi.Pack("getSeats", jobId, round)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackGetSeats is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x2d3e2099.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function getSeats(bytes32 jobId, uint8 round) view returns((address,uint96,bytes32)[])
func (jury *Jury) TryPackGetSeats(jobId [32]byte, round uint8) ([]byte, error) {
	return jury.abi.Pack("getSeats", jobId, round)
}

// UnpackGetSeats is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x2d3e2099.
//
// Solidity: function getSeats(bytes32 jobId, uint8 round) view returns((address,uint96,bytes32)[])
func (jury *Jury) UnpackGetSeats(data []byte) ([]DispatJurySeat, error) {
	out, err := jury.abi.Unpack("getSeats", data)
	if err != nil {
		return *new([]DispatJurySeat), err
	}
	out0 := *abi.ConvertType(out[0], new([]DispatJurySeat)).(*[]DispatJurySeat)
	return out0, nil
}

// PackMarketplace is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xabc8c7af.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function marketplace() view returns(address)
func (jury *Jury) PackMarketplace() []byte {
	enc, err := jury.abi.Pack("marketplace")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackMarketplace is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xabc8c7af.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function marketplace() view returns(address)
func (jury *Jury) TryPackMarketplace() ([]byte, error) {
	return jury.abi.Pack("marketplace")
}

// UnpackMarketplace is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xabc8c7af.
//
// Solidity: function marketplace() view returns(address)
func (jury *Jury) UnpackMarketplace(data []byte) (common.Address, error) {
	out, err := jury.abi.Unpack("marketplace", data)
	if err != nil {
		return *new(common.Address), err
	}
	out0 := *abi.ConvertType(out[0], new(common.Address)).(*common.Address)
	return out0, nil
}

// PackReservations is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xa1b416f9.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function reservations(bytes32 ) view returns(uint256)
func (jury *Jury) PackReservations(arg0 [32]byte) []byte {
	enc, err := jury.abi.Pack("reservations", arg0)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackReservations is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xa1b416f9.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function reservations(bytes32 ) view returns(uint256)
func (jury *Jury) TryPackReservations(arg0 [32]byte) ([]byte, error) {
	return jury.abi.Pack("reservations", arg0)
}

// UnpackReservations is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xa1b416f9.
//
// Solidity: function reservations(bytes32 ) view returns(uint256)
func (jury *Jury) UnpackReservations(data []byte) (*big.Int, error) {
	out, err := jury.abi.Unpack("reservations", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackReserved is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xfe60d12c.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function reserved() view returns(uint256)
func (jury *Jury) PackReserved() []byte {
	enc, err := jury.abi.Pack("reserved")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackReserved is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xfe60d12c.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function reserved() view returns(uint256)
func (jury *Jury) TryPackReserved() ([]byte, error) {
	return jury.abi.Pack("reserved")
}

// UnpackReserved is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xfe60d12c.
//
// Solidity: function reserved() view returns(uint256)
func (jury *Jury) UnpackReserved(data []byte) (*big.Int, error) {
	out, err := jury.abi.Unpack("reserved", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackRevealVote is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x2e177989.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function revealVote(bytes32 jobId, bytes32 digest, bytes32 salt) returns()
func (jury *Jury) PackRevealVote(jobId [32]byte, digest [32]byte, salt [32]byte) []byte {
	enc, err := jury.abi.Pack("revealVote", jobId, digest, salt)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackRevealVote is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x2e177989.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function revealVote(bytes32 jobId, bytes32 digest, bytes32 salt) returns()
func (jury *Jury) TryPackRevealVote(jobId [32]byte, digest [32]byte, salt [32]byte) ([]byte, error) {
	return jury.abi.Pack("revealVote", jobId, digest, salt)
}

// PackRevealedSeats is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x4e5ccbc5.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function revealedSeats(bytes32 jobId, uint8 round) view returns(uint256 count)
func (jury *Jury) PackRevealedSeats(jobId [32]byte, round uint8) []byte {
	enc, err := jury.abi.Pack("revealedSeats", jobId, round)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackRevealedSeats is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x4e5ccbc5.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function revealedSeats(bytes32 jobId, uint8 round) view returns(uint256 count)
func (jury *Jury) TryPackRevealedSeats(jobId [32]byte, round uint8) ([]byte, error) {
	return jury.abi.Pack("revealedSeats", jobId, round)
}

// UnpackRevealedSeats is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x4e5ccbc5.
//
// Solidity: function revealedSeats(bytes32 jobId, uint8 round) view returns(uint256 count)
func (jury *Jury) UnpackRevealedSeats(data []byte) (*big.Int, error) {
	out, err := jury.abi.Unpack("revealedSeats", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackRule is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x1856c709.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function rule(bytes32 jobId) returns()
func (jury *Jury) PackRule(jobId [32]byte) []byte {
	enc, err := jury.abi.Pack("rule", jobId)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackRule is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x1856c709.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function rule(bytes32 jobId) returns()
func (jury *Jury) TryPackRule(jobId [32]byte) ([]byte, error) {
	return jury.abi.Pack("rule", jobId)
}

// PackSeatJury is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x70b7e99b.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function seatJury(bytes32 jobId) returns()
func (jury *Jury) PackSeatJury(jobId [32]byte) []byte {
	enc, err := jury.abi.Pack("seatJury", jobId)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackSeatJury is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x70b7e99b.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function seatJury(bytes32 jobId) returns()
func (jury *Jury) TryPackSeatJury(jobId [32]byte) ([]byte, error) {
	return jury.abi.Pack("seatJury", jobId)
}

// PackSeatedCount is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x574ded26.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function seatedCount(bytes32 jobId, uint8 round) view returns(uint256)
func (jury *Jury) PackSeatedCount(jobId [32]byte, round uint8) []byte {
	enc, err := jury.abi.Pack("seatedCount", jobId, round)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackSeatedCount is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x574ded26.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function seatedCount(bytes32 jobId, uint8 round) view returns(uint256)
func (jury *Jury) TryPackSeatedCount(jobId [32]byte, round uint8) ([]byte, error) {
	return jury.abi.Pack("seatedCount", jobId, round)
}

// UnpackSeatedCount is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x574ded26.
//
// Solidity: function seatedCount(bytes32 jobId, uint8 round) view returns(uint256)
func (jury *Jury) UnpackSeatedCount(data []byte) (*big.Int, error) {
	out, err := jury.abi.Unpack("seatedCount", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackStake is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x3a4b66f1.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function stake() view returns(address)
func (jury *Jury) PackStake() []byte {
	enc, err := jury.abi.Pack("stake")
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
func (jury *Jury) TryPackStake() ([]byte, error) {
	return jury.abi.Pack("stake")
}

// UnpackStake is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x3a4b66f1.
//
// Solidity: function stake() view returns(address)
func (jury *Jury) UnpackStake(data []byte) (common.Address, error) {
	out, err := jury.abi.Unpack("stake", data)
	if err != nil {
		return *new(common.Address), err
	}
	out0 := *abi.ConvertType(out[0], new(common.Address)).(*common.Address)
	return out0, nil
}

// PackTicketKey is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xf26eaeef.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function ticketKey(bytes32 jobId, uint8 round, address juror, uint256 ticket) view returns(bytes32)
func (jury *Jury) PackTicketKey(jobId [32]byte, round uint8, juror common.Address, ticket *big.Int) []byte {
	enc, err := jury.abi.Pack("ticketKey", jobId, round, juror, ticket)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackTicketKey is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xf26eaeef.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function ticketKey(bytes32 jobId, uint8 round, address juror, uint256 ticket) view returns(bytes32)
func (jury *Jury) TryPackTicketKey(jobId [32]byte, round uint8, juror common.Address, ticket *big.Int) ([]byte, error) {
	return jury.abi.Pack("ticketKey", jobId, round, juror, ticket)
}

// UnpackTicketKey is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xf26eaeef.
//
// Solidity: function ticketKey(bytes32 jobId, uint8 round, address juror, uint256 ticket) view returns(bytes32)
func (jury *Jury) UnpackTicketKey(data []byte) ([32]byte, error) {
	out, err := jury.abi.Unpack("ticketKey", data)
	if err != nil {
		return *new([32]byte), err
	}
	out0 := *abi.ConvertType(out[0], new([32]byte)).(*[32]byte)
	return out0, nil
}

// PackVerdict is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x79cc6bca.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function verdict(bytes32 jobId) view returns(bool isFinal, bool hasMajority, bytes32 digest, bool isUnseated, bool isUpheld)
func (jury *Jury) PackVerdict(jobId [32]byte) []byte {
	enc, err := jury.abi.Pack("verdict", jobId)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackVerdict is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x79cc6bca.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function verdict(bytes32 jobId) view returns(bool isFinal, bool hasMajority, bytes32 digest, bool isUnseated, bool isUpheld)
func (jury *Jury) TryPackVerdict(jobId [32]byte) ([]byte, error) {
	return jury.abi.Pack("verdict", jobId)
}

// VerdictOutput serves as a container for the return parameters of contract
// method Verdict.
type VerdictOutput struct {
	IsFinal     bool
	HasMajority bool
	Digest      [32]byte
	IsUnseated  bool
	IsUpheld    bool
}

// UnpackVerdict is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x79cc6bca.
//
// Solidity: function verdict(bytes32 jobId) view returns(bool isFinal, bool hasMajority, bytes32 digest, bool isUnseated, bool isUpheld)
func (jury *Jury) UnpackVerdict(data []byte) (VerdictOutput, error) {
	out, err := jury.abi.Unpack("verdict", data)
	outstruct := new(VerdictOutput)
	if err != nil {
		return *outstruct, err
	}
	outstruct.IsFinal = *abi.ConvertType(out[0], new(bool)).(*bool)
	outstruct.HasMajority = *abi.ConvertType(out[1], new(bool)).(*bool)
	outstruct.Digest = *abi.ConvertType(out[2], new([32]byte)).(*[32]byte)
	outstruct.IsUnseated = *abi.ConvertType(out[3], new(bool)).(*bool)
	outstruct.IsUpheld = *abi.ConvertType(out[4], new(bool)).(*bool)
	return *outstruct, nil
}

// PackVoteCommitment is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x3a8303c8.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function voteCommitment(bytes32 jobId, uint8 round, address juror, bytes32 digest, bytes32 salt) view returns(bytes32)
func (jury *Jury) PackVoteCommitment(jobId [32]byte, round uint8, juror common.Address, digest [32]byte, salt [32]byte) []byte {
	enc, err := jury.abi.Pack("voteCommitment", jobId, round, juror, digest, salt)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackVoteCommitment is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x3a8303c8.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function voteCommitment(bytes32 jobId, uint8 round, address juror, bytes32 digest, bytes32 salt) view returns(bytes32)
func (jury *Jury) TryPackVoteCommitment(jobId [32]byte, round uint8, juror common.Address, digest [32]byte, salt [32]byte) ([]byte, error) {
	return jury.abi.Pack("voteCommitment", jobId, round, juror, digest, salt)
}

// UnpackVoteCommitment is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x3a8303c8.
//
// Solidity: function voteCommitment(bytes32 jobId, uint8 round, address juror, bytes32 digest, bytes32 salt) view returns(bytes32)
func (jury *Jury) UnpackVoteCommitment(data []byte) ([32]byte, error) {
	out, err := jury.abi.Unpack("voteCommitment", data)
	if err != nil {
		return *new([32]byte), err
	}
	out0 := *abi.ConvertType(out[0], new([32]byte)).(*[32]byte)
	return out0, nil
}

// JuryCaseFinal represents a CaseFinal event raised by the Jury contract.
type JuryCaseFinal struct {
	JobId       [32]byte
	HasMajority bool
	Verdict     [32]byte
	Raw         *types.Log // Blockchain specific contextual infos
}

const JuryCaseFinalEventName = "CaseFinal"

// ContractEventName returns the user-defined event name.
func (JuryCaseFinal) ContractEventName() string {
	return JuryCaseFinalEventName
}

// UnpackCaseFinalEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event CaseFinal(bytes32 indexed jobId, bool hasMajority, bytes32 verdict)
func (jury *Jury) UnpackCaseFinalEvent(log *types.Log) (*JuryCaseFinal, error) {
	event := "CaseFinal"
	if len(log.Topics) == 0 || log.Topics[0] != jury.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(JuryCaseFinal)
	if len(log.Data) > 0 {
		if err := jury.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range jury.abi.Events[event].Inputs {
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

// JuryCaseOpened represents a CaseOpened event raised by the Jury contract.
type JuryCaseOpened struct {
	JobId     [32]byte
	Round     uint8
	DrawBlock uint64
	Raw       *types.Log // Blockchain specific contextual infos
}

const JuryCaseOpenedEventName = "CaseOpened"

// ContractEventName returns the user-defined event name.
func (JuryCaseOpened) ContractEventName() string {
	return JuryCaseOpenedEventName
}

// UnpackCaseOpenedEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event CaseOpened(bytes32 indexed jobId, uint8 round, uint64 drawBlock)
func (jury *Jury) UnpackCaseOpenedEvent(log *types.Log) (*JuryCaseOpened, error) {
	event := "CaseOpened"
	if len(log.Topics) == 0 || log.Topics[0] != jury.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(JuryCaseOpened)
	if len(log.Data) > 0 {
		if err := jury.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range jury.abi.Events[event].Inputs {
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

// JuryJurorDrawn represents a JurorDrawn event raised by the Jury contract.
type JuryJurorDrawn struct {
	JobId [32]byte
	Round uint8
	Juror common.Address
	Raw   *types.Log // Blockchain specific contextual infos
}

const JuryJurorDrawnEventName = "JurorDrawn"

// ContractEventName returns the user-defined event name.
func (JuryJurorDrawn) ContractEventName() string {
	return JuryJurorDrawnEventName
}

// UnpackJurorDrawnEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event JurorDrawn(bytes32 indexed jobId, uint8 indexed round, address indexed juror)
func (jury *Jury) UnpackJurorDrawnEvent(log *types.Log) (*JuryJurorDrawn, error) {
	event := "JurorDrawn"
	if len(log.Topics) == 0 || log.Topics[0] != jury.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(JuryJurorDrawn)
	if len(log.Data) > 0 {
		if err := jury.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range jury.abi.Events[event].Inputs {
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

// JurySeatsReleased represents a SeatsReleased event raised by the Jury contract.
type JurySeatsReleased struct {
	JobId    [32]byte
	Amount   *big.Int
	Reserved *big.Int
	Raw      *types.Log // Blockchain specific contextual infos
}

const JurySeatsReleasedEventName = "SeatsReleased"

// ContractEventName returns the user-defined event name.
func (JurySeatsReleased) ContractEventName() string {
	return JurySeatsReleasedEventName
}

// UnpackSeatsReleasedEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event SeatsReleased(bytes32 indexed jobId, uint256 amount, uint256 reserved)
func (jury *Jury) UnpackSeatsReleasedEvent(log *types.Log) (*JurySeatsReleased, error) {
	event := "SeatsReleased"
	if len(log.Topics) == 0 || log.Topics[0] != jury.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(JurySeatsReleased)
	if len(log.Data) > 0 {
		if err := jury.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range jury.abi.Events[event].Inputs {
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

// JurySeatsReserved represents a SeatsReserved event raised by the Jury contract.
type JurySeatsReserved struct {
	JobId    [32]byte
	Amount   *big.Int
	Reserved *big.Int
	Raw      *types.Log // Blockchain specific contextual infos
}

const JurySeatsReservedEventName = "SeatsReserved"

// ContractEventName returns the user-defined event name.
func (JurySeatsReserved) ContractEventName() string {
	return JurySeatsReservedEventName
}

// UnpackSeatsReservedEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event SeatsReserved(bytes32 indexed jobId, uint256 amount, uint256 reserved)
func (jury *Jury) UnpackSeatsReservedEvent(log *types.Log) (*JurySeatsReserved, error) {
	event := "SeatsReserved"
	if len(log.Topics) == 0 || log.Topics[0] != jury.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(JurySeatsReserved)
	if len(log.Data) > 0 {
		if err := jury.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range jury.abi.Events[event].Inputs {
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

// JurySeedDrawn represents a SeedDrawn event raised by the Jury contract.
type JurySeedDrawn struct {
	JobId    [32]byte
	Round    uint8
	Seed     [32]byte
	ClaimEnd uint64
	Raw      *types.Log // Blockchain specific contextual infos
}

const JurySeedDrawnEventName = "SeedDrawn"

// ContractEventName returns the user-defined event name.
func (JurySeedDrawn) ContractEventName() string {
	return JurySeedDrawnEventName
}

// UnpackSeedDrawnEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event SeedDrawn(bytes32 indexed jobId, uint8 indexed round, bytes32 seed, uint64 claimEnd)
func (jury *Jury) UnpackSeedDrawnEvent(log *types.Log) (*JurySeedDrawn, error) {
	event := "SeedDrawn"
	if len(log.Topics) == 0 || log.Topics[0] != jury.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(JurySeedDrawn)
	if len(log.Data) > 0 {
		if err := jury.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range jury.abi.Events[event].Inputs {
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

// JurySeedLapsed represents a SeedLapsed event raised by the Jury contract.
type JurySeedLapsed struct {
	JobId [32]byte
	Round uint8
	Raw   *types.Log // Blockchain specific contextual infos
}

const JurySeedLapsedEventName = "SeedLapsed"

// ContractEventName returns the user-defined event name.
func (JurySeedLapsed) ContractEventName() string {
	return JurySeedLapsedEventName
}

// UnpackSeedLapsedEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event SeedLapsed(bytes32 indexed jobId, uint8 indexed round)
func (jury *Jury) UnpackSeedLapsedEvent(log *types.Log) (*JurySeedLapsed, error) {
	event := "SeedLapsed"
	if len(log.Topics) == 0 || log.Topics[0] != jury.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(JurySeedLapsed)
	if len(log.Data) > 0 {
		if err := jury.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range jury.abi.Events[event].Inputs {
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

// JurySeedRescheduled represents a SeedRescheduled event raised by the Jury contract.
type JurySeedRescheduled struct {
	JobId       [32]byte
	Round       uint8
	DrawBlock   uint64
	Reschedules uint16
	Raw         *types.Log // Blockchain specific contextual infos
}

const JurySeedRescheduledEventName = "SeedRescheduled"

// ContractEventName returns the user-defined event name.
func (JurySeedRescheduled) ContractEventName() string {
	return JurySeedRescheduledEventName
}

// UnpackSeedRescheduledEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event SeedRescheduled(bytes32 indexed jobId, uint8 indexed round, uint64 drawBlock, uint16 reschedules)
func (jury *Jury) UnpackSeedRescheduledEvent(log *types.Log) (*JurySeedRescheduled, error) {
	event := "SeedRescheduled"
	if len(log.Topics) == 0 || log.Topics[0] != jury.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(JurySeedRescheduled)
	if len(log.Data) > 0 {
		if err := jury.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range jury.abi.Events[event].Inputs {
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

// JuryVoteRevealed represents a VoteRevealed event raised by the Jury contract.
type JuryVoteRevealed struct {
	JobId  [32]byte
	Round  uint8
	Juror  common.Address
	Digest [32]byte
	Raw    *types.Log // Blockchain specific contextual infos
}

const JuryVoteRevealedEventName = "VoteRevealed"

// ContractEventName returns the user-defined event name.
func (JuryVoteRevealed) ContractEventName() string {
	return JuryVoteRevealedEventName
}

// UnpackVoteRevealedEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event VoteRevealed(bytes32 indexed jobId, uint8 indexed round, address indexed juror, bytes32 digest)
func (jury *Jury) UnpackVoteRevealedEvent(log *types.Log) (*JuryVoteRevealed, error) {
	event := "VoteRevealed"
	if len(log.Topics) == 0 || log.Topics[0] != jury.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(JuryVoteRevealed)
	if len(log.Data) > 0 {
		if err := jury.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range jury.abi.Events[event].Inputs {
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
