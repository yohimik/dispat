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

// StakeMetaData contains all meta data concerning the Stake contract.
var StakeMetaData = bind.MetaData{
	ABI: "[{\"type\":\"function\",\"name\":\"JUROR_RELEASE_SECONDS\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"uint64\",\"internalType\":\"uint64\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"JURY_CODE_HASH\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"MINIMUM_JUROR_BOND\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"UNBONDING_SECONDS\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"uint64\",\"internalType\":\"uint64\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"bondBefore\",\"inputs\":[{\"name\":\"account\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"blockNumber\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"credits\",\"inputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"deposit\",\"inputs\":[],\"outputs\":[],\"stateMutability\":\"payable\"},{\"type\":\"function\",\"name\":\"executionPositions\",\"inputs\":[{\"name\":\"\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"state\",\"type\":\"uint8\",\"internalType\":\"enumDispatStake.ExecutionPositionState\"},{\"name\":\"amount\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"free\",\"inputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"jurorBond\",\"inputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"jury\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"lockableBond\",\"inputs\":[{\"name\":\"account\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"locked\",\"inputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"marketplace\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"releaseAt\",\"inputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint64\",\"internalType\":\"uint64\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"releaseJurorBond\",\"inputs\":[],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"releasingBond\",\"inputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"requestWithdraw\",\"inputs\":[{\"name\":\"amount\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"seatLocked\",\"inputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"setJurorBond\",\"inputs\":[{\"name\":\"bond\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"totalBonded\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"totalBondedBefore\",\"inputs\":[{\"name\":\"blockNumber\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"totalReleasing\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"unbonding\",\"inputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"unbondingAt\",\"inputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint64\",\"internalType\":\"uint64\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"withdraw\",\"inputs\":[{\"name\":\"recipient\",\"type\":\"address\",\"internalType\":\"addresspayable\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"event\",\"name\":\"ExecutionConverted\",\"inputs\":[{\"name\":\"attempt\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"account\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"amount\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"ExecutionReserved\",\"inputs\":[{\"name\":\"attempt\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"account\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"amount\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"ExecutionRetired\",\"inputs\":[{\"name\":\"attempt\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"account\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"amount\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"debit\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"JurorBondReleased\",\"inputs\":[{\"name\":\"account\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"amount\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"JurorBondReleasing\",\"inputs\":[{\"name\":\"account\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"releasing\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"releaseAt\",\"type\":\"uint64\",\"indexed\":false,\"internalType\":\"uint64\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"JurorBonded\",\"inputs\":[{\"name\":\"account\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"bond\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false}]",
	ID:  "Stake",
}

// Stake is an auto generated Go binding around an Ethereum contract.
type Stake struct {
	abi abi.ABI
}

// NewStake creates a new instance of Stake.
func NewStake() *Stake {
	parsed, err := StakeMetaData.ParseABI()
	if err != nil {
		panic(errors.New("invalid ABI: " + err.Error()))
	}
	return &Stake{abi: *parsed}
}

// Instance creates a wrapper for a deployed contract instance at the given address.
// Use this to create the instance object passed to abigen v2 library functions Call, Transact, etc.
func (c *Stake) Instance(backend bind.ContractBackend, addr common.Address) *bind.BoundContract {
	return bind.NewBoundContract(addr, c.abi, backend, backend, backend)
}

// PackJURORRELEASESECONDS is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x84697473.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function JUROR_RELEASE_SECONDS() view returns(uint64)
func (stake *Stake) PackJURORRELEASESECONDS() []byte {
	enc, err := stake.abi.Pack("JUROR_RELEASE_SECONDS")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackJURORRELEASESECONDS is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x84697473.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function JUROR_RELEASE_SECONDS() view returns(uint64)
func (stake *Stake) TryPackJURORRELEASESECONDS() ([]byte, error) {
	return stake.abi.Pack("JUROR_RELEASE_SECONDS")
}

// UnpackJURORRELEASESECONDS is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x84697473.
//
// Solidity: function JUROR_RELEASE_SECONDS() view returns(uint64)
func (stake *Stake) UnpackJURORRELEASESECONDS(data []byte) (uint64, error) {
	out, err := stake.abi.Unpack("JUROR_RELEASE_SECONDS", data)
	if err != nil {
		return *new(uint64), err
	}
	out0 := *abi.ConvertType(out[0], new(uint64)).(*uint64)
	return out0, nil
}

// PackJURYCODEHASH is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x5950aa95.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function JURY_CODE_HASH() view returns(bytes32)
func (stake *Stake) PackJURYCODEHASH() []byte {
	enc, err := stake.abi.Pack("JURY_CODE_HASH")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackJURYCODEHASH is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x5950aa95.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function JURY_CODE_HASH() view returns(bytes32)
func (stake *Stake) TryPackJURYCODEHASH() ([]byte, error) {
	return stake.abi.Pack("JURY_CODE_HASH")
}

// UnpackJURYCODEHASH is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x5950aa95.
//
// Solidity: function JURY_CODE_HASH() view returns(bytes32)
func (stake *Stake) UnpackJURYCODEHASH(data []byte) ([32]byte, error) {
	out, err := stake.abi.Unpack("JURY_CODE_HASH", data)
	if err != nil {
		return *new([32]byte), err
	}
	out0 := *abi.ConvertType(out[0], new([32]byte)).(*[32]byte)
	return out0, nil
}

// PackMINIMUMJURORBOND is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x35187f6e.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function MINIMUM_JUROR_BOND() view returns(uint256)
func (stake *Stake) PackMINIMUMJURORBOND() []byte {
	enc, err := stake.abi.Pack("MINIMUM_JUROR_BOND")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackMINIMUMJURORBOND is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x35187f6e.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function MINIMUM_JUROR_BOND() view returns(uint256)
func (stake *Stake) TryPackMINIMUMJURORBOND() ([]byte, error) {
	return stake.abi.Pack("MINIMUM_JUROR_BOND")
}

// UnpackMINIMUMJURORBOND is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x35187f6e.
//
// Solidity: function MINIMUM_JUROR_BOND() view returns(uint256)
func (stake *Stake) UnpackMINIMUMJURORBOND(data []byte) (*big.Int, error) {
	out, err := stake.abi.Unpack("MINIMUM_JUROR_BOND", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackUNBONDINGSECONDS is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x169763a9.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function UNBONDING_SECONDS() view returns(uint64)
func (stake *Stake) PackUNBONDINGSECONDS() []byte {
	enc, err := stake.abi.Pack("UNBONDING_SECONDS")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackUNBONDINGSECONDS is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x169763a9.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function UNBONDING_SECONDS() view returns(uint64)
func (stake *Stake) TryPackUNBONDINGSECONDS() ([]byte, error) {
	return stake.abi.Pack("UNBONDING_SECONDS")
}

// UnpackUNBONDINGSECONDS is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x169763a9.
//
// Solidity: function UNBONDING_SECONDS() view returns(uint64)
func (stake *Stake) UnpackUNBONDINGSECONDS(data []byte) (uint64, error) {
	out, err := stake.abi.Unpack("UNBONDING_SECONDS", data)
	if err != nil {
		return *new(uint64), err
	}
	out0 := *abi.ConvertType(out[0], new(uint64)).(*uint64)
	return out0, nil
}

// PackBondBefore is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x9073df3e.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function bondBefore(address account, uint256 blockNumber) view returns(uint256)
func (stake *Stake) PackBondBefore(account common.Address, blockNumber *big.Int) []byte {
	enc, err := stake.abi.Pack("bondBefore", account, blockNumber)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackBondBefore is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x9073df3e.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function bondBefore(address account, uint256 blockNumber) view returns(uint256)
func (stake *Stake) TryPackBondBefore(account common.Address, blockNumber *big.Int) ([]byte, error) {
	return stake.abi.Pack("bondBefore", account, blockNumber)
}

// UnpackBondBefore is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x9073df3e.
//
// Solidity: function bondBefore(address account, uint256 blockNumber) view returns(uint256)
func (stake *Stake) UnpackBondBefore(data []byte) (*big.Int, error) {
	out, err := stake.abi.Unpack("bondBefore", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackCredits is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xfe5ff468.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function credits(address ) view returns(uint256)
func (stake *Stake) PackCredits(arg0 common.Address) []byte {
	enc, err := stake.abi.Pack("credits", arg0)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackCredits is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xfe5ff468.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function credits(address ) view returns(uint256)
func (stake *Stake) TryPackCredits(arg0 common.Address) ([]byte, error) {
	return stake.abi.Pack("credits", arg0)
}

// UnpackCredits is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xfe5ff468.
//
// Solidity: function credits(address ) view returns(uint256)
func (stake *Stake) UnpackCredits(data []byte) (*big.Int, error) {
	out, err := stake.abi.Unpack("credits", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackDeposit is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xd0e30db0.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function deposit() payable returns()
func (stake *Stake) PackDeposit() []byte {
	enc, err := stake.abi.Pack("deposit")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackDeposit is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xd0e30db0.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function deposit() payable returns()
func (stake *Stake) TryPackDeposit() ([]byte, error) {
	return stake.abi.Pack("deposit")
}

// PackExecutionPositions is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xedbd34ed.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function executionPositions(bytes32 , address ) view returns(uint8 state, uint256 amount)
func (stake *Stake) PackExecutionPositions(arg0 [32]byte, arg1 common.Address) []byte {
	enc, err := stake.abi.Pack("executionPositions", arg0, arg1)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackExecutionPositions is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xedbd34ed.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function executionPositions(bytes32 , address ) view returns(uint8 state, uint256 amount)
func (stake *Stake) TryPackExecutionPositions(arg0 [32]byte, arg1 common.Address) ([]byte, error) {
	return stake.abi.Pack("executionPositions", arg0, arg1)
}

// ExecutionPositionsOutput serves as a container for the return parameters of contract
// method ExecutionPositions.
type ExecutionPositionsOutput struct {
	State  uint8
	Amount *big.Int
}

// UnpackExecutionPositions is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xedbd34ed.
//
// Solidity: function executionPositions(bytes32 , address ) view returns(uint8 state, uint256 amount)
func (stake *Stake) UnpackExecutionPositions(data []byte) (ExecutionPositionsOutput, error) {
	out, err := stake.abi.Unpack("executionPositions", data)
	outstruct := new(ExecutionPositionsOutput)
	if err != nil {
		return *outstruct, err
	}
	outstruct.State = *abi.ConvertType(out[0], new(uint8)).(*uint8)
	outstruct.Amount = abi.ConvertType(out[1], new(big.Int)).(*big.Int)
	return *outstruct, nil
}

// PackFree is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xc9b5bb17.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function free(address ) view returns(uint256)
func (stake *Stake) PackFree(arg0 common.Address) []byte {
	enc, err := stake.abi.Pack("free", arg0)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackFree is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xc9b5bb17.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function free(address ) view returns(uint256)
func (stake *Stake) TryPackFree(arg0 common.Address) ([]byte, error) {
	return stake.abi.Pack("free", arg0)
}

// UnpackFree is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xc9b5bb17.
//
// Solidity: function free(address ) view returns(uint256)
func (stake *Stake) UnpackFree(data []byte) (*big.Int, error) {
	out, err := stake.abi.Unpack("free", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackJurorBond is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x7f8f8d32.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function jurorBond(address ) view returns(uint256)
func (stake *Stake) PackJurorBond(arg0 common.Address) []byte {
	enc, err := stake.abi.Pack("jurorBond", arg0)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackJurorBond is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x7f8f8d32.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function jurorBond(address ) view returns(uint256)
func (stake *Stake) TryPackJurorBond(arg0 common.Address) ([]byte, error) {
	return stake.abi.Pack("jurorBond", arg0)
}

// UnpackJurorBond is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x7f8f8d32.
//
// Solidity: function jurorBond(address ) view returns(uint256)
func (stake *Stake) UnpackJurorBond(data []byte) (*big.Int, error) {
	out, err := stake.abi.Unpack("jurorBond", data)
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
func (stake *Stake) PackJury() []byte {
	enc, err := stake.abi.Pack("jury")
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
func (stake *Stake) TryPackJury() ([]byte, error) {
	return stake.abi.Pack("jury")
}

// UnpackJury is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x09fd3f6e.
//
// Solidity: function jury() view returns(address)
func (stake *Stake) UnpackJury(data []byte) (common.Address, error) {
	out, err := stake.abi.Unpack("jury", data)
	if err != nil {
		return *new(common.Address), err
	}
	out0 := *abi.ConvertType(out[0], new(common.Address)).(*common.Address)
	return out0, nil
}

// PackLockableBond is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x5011667f.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function lockableBond(address account) view returns(uint256)
func (stake *Stake) PackLockableBond(account common.Address) []byte {
	enc, err := stake.abi.Pack("lockableBond", account)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackLockableBond is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x5011667f.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function lockableBond(address account) view returns(uint256)
func (stake *Stake) TryPackLockableBond(account common.Address) ([]byte, error) {
	return stake.abi.Pack("lockableBond", account)
}

// UnpackLockableBond is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x5011667f.
//
// Solidity: function lockableBond(address account) view returns(uint256)
func (stake *Stake) UnpackLockableBond(data []byte) (*big.Int, error) {
	out, err := stake.abi.Unpack("lockableBond", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackLocked is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xcbf9fe5f.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function locked(address ) view returns(uint256)
func (stake *Stake) PackLocked(arg0 common.Address) []byte {
	enc, err := stake.abi.Pack("locked", arg0)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackLocked is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xcbf9fe5f.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function locked(address ) view returns(uint256)
func (stake *Stake) TryPackLocked(arg0 common.Address) ([]byte, error) {
	return stake.abi.Pack("locked", arg0)
}

// UnpackLocked is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xcbf9fe5f.
//
// Solidity: function locked(address ) view returns(uint256)
func (stake *Stake) UnpackLocked(data []byte) (*big.Int, error) {
	out, err := stake.abi.Unpack("locked", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackMarketplace is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xabc8c7af.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function marketplace() view returns(address)
func (stake *Stake) PackMarketplace() []byte {
	enc, err := stake.abi.Pack("marketplace")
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
func (stake *Stake) TryPackMarketplace() ([]byte, error) {
	return stake.abi.Pack("marketplace")
}

// UnpackMarketplace is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xabc8c7af.
//
// Solidity: function marketplace() view returns(address)
func (stake *Stake) UnpackMarketplace(data []byte) (common.Address, error) {
	out, err := stake.abi.Unpack("marketplace", data)
	if err != nil {
		return *new(common.Address), err
	}
	out0 := *abi.ConvertType(out[0], new(common.Address)).(*common.Address)
	return out0, nil
}

// PackReleaseAt is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x8fe85305.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function releaseAt(address ) view returns(uint64)
func (stake *Stake) PackReleaseAt(arg0 common.Address) []byte {
	enc, err := stake.abi.Pack("releaseAt", arg0)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackReleaseAt is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x8fe85305.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function releaseAt(address ) view returns(uint64)
func (stake *Stake) TryPackReleaseAt(arg0 common.Address) ([]byte, error) {
	return stake.abi.Pack("releaseAt", arg0)
}

// UnpackReleaseAt is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x8fe85305.
//
// Solidity: function releaseAt(address ) view returns(uint64)
func (stake *Stake) UnpackReleaseAt(data []byte) (uint64, error) {
	out, err := stake.abi.Unpack("releaseAt", data)
	if err != nil {
		return *new(uint64), err
	}
	out0 := *abi.ConvertType(out[0], new(uint64)).(*uint64)
	return out0, nil
}

// PackReleaseJurorBond is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x9f27be3b.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function releaseJurorBond() returns()
func (stake *Stake) PackReleaseJurorBond() []byte {
	enc, err := stake.abi.Pack("releaseJurorBond")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackReleaseJurorBond is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x9f27be3b.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function releaseJurorBond() returns()
func (stake *Stake) TryPackReleaseJurorBond() ([]byte, error) {
	return stake.abi.Pack("releaseJurorBond")
}

// PackReleasingBond is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xa39f443f.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function releasingBond(address ) view returns(uint256)
func (stake *Stake) PackReleasingBond(arg0 common.Address) []byte {
	enc, err := stake.abi.Pack("releasingBond", arg0)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackReleasingBond is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xa39f443f.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function releasingBond(address ) view returns(uint256)
func (stake *Stake) TryPackReleasingBond(arg0 common.Address) ([]byte, error) {
	return stake.abi.Pack("releasingBond", arg0)
}

// UnpackReleasingBond is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xa39f443f.
//
// Solidity: function releasingBond(address ) view returns(uint256)
func (stake *Stake) UnpackReleasingBond(data []byte) (*big.Int, error) {
	out, err := stake.abi.Unpack("releasingBond", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackRequestWithdraw is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x745400c9.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function requestWithdraw(uint256 amount) returns()
func (stake *Stake) PackRequestWithdraw(amount *big.Int) []byte {
	enc, err := stake.abi.Pack("requestWithdraw", amount)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackRequestWithdraw is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x745400c9.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function requestWithdraw(uint256 amount) returns()
func (stake *Stake) TryPackRequestWithdraw(amount *big.Int) ([]byte, error) {
	return stake.abi.Pack("requestWithdraw", amount)
}

// PackSeatLocked is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xad0c55be.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function seatLocked(address ) view returns(uint256)
func (stake *Stake) PackSeatLocked(arg0 common.Address) []byte {
	enc, err := stake.abi.Pack("seatLocked", arg0)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackSeatLocked is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xad0c55be.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function seatLocked(address ) view returns(uint256)
func (stake *Stake) TryPackSeatLocked(arg0 common.Address) ([]byte, error) {
	return stake.abi.Pack("seatLocked", arg0)
}

// UnpackSeatLocked is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xad0c55be.
//
// Solidity: function seatLocked(address ) view returns(uint256)
func (stake *Stake) UnpackSeatLocked(data []byte) (*big.Int, error) {
	out, err := stake.abi.Unpack("seatLocked", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackSetJurorBond is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x4140401e.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function setJurorBond(uint256 bond) returns()
func (stake *Stake) PackSetJurorBond(bond *big.Int) []byte {
	enc, err := stake.abi.Pack("setJurorBond", bond)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackSetJurorBond is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x4140401e.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function setJurorBond(uint256 bond) returns()
func (stake *Stake) TryPackSetJurorBond(bond *big.Int) ([]byte, error) {
	return stake.abi.Pack("setJurorBond", bond)
}

// PackTotalBonded is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x44d96e95.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function totalBonded() view returns(uint256)
func (stake *Stake) PackTotalBonded() []byte {
	enc, err := stake.abi.Pack("totalBonded")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackTotalBonded is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x44d96e95.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function totalBonded() view returns(uint256)
func (stake *Stake) TryPackTotalBonded() ([]byte, error) {
	return stake.abi.Pack("totalBonded")
}

// UnpackTotalBonded is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x44d96e95.
//
// Solidity: function totalBonded() view returns(uint256)
func (stake *Stake) UnpackTotalBonded(data []byte) (*big.Int, error) {
	out, err := stake.abi.Unpack("totalBonded", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackTotalBondedBefore is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x9f9ece0f.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function totalBondedBefore(uint256 blockNumber) view returns(uint256)
func (stake *Stake) PackTotalBondedBefore(blockNumber *big.Int) []byte {
	enc, err := stake.abi.Pack("totalBondedBefore", blockNumber)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackTotalBondedBefore is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x9f9ece0f.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function totalBondedBefore(uint256 blockNumber) view returns(uint256)
func (stake *Stake) TryPackTotalBondedBefore(blockNumber *big.Int) ([]byte, error) {
	return stake.abi.Pack("totalBondedBefore", blockNumber)
}

// UnpackTotalBondedBefore is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x9f9ece0f.
//
// Solidity: function totalBondedBefore(uint256 blockNumber) view returns(uint256)
func (stake *Stake) UnpackTotalBondedBefore(data []byte) (*big.Int, error) {
	out, err := stake.abi.Unpack("totalBondedBefore", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackTotalReleasing is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x57919157.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function totalReleasing() view returns(uint256)
func (stake *Stake) PackTotalReleasing() []byte {
	enc, err := stake.abi.Pack("totalReleasing")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackTotalReleasing is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x57919157.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function totalReleasing() view returns(uint256)
func (stake *Stake) TryPackTotalReleasing() ([]byte, error) {
	return stake.abi.Pack("totalReleasing")
}

// UnpackTotalReleasing is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x57919157.
//
// Solidity: function totalReleasing() view returns(uint256)
func (stake *Stake) UnpackTotalReleasing(data []byte) (*big.Int, error) {
	out, err := stake.abi.Unpack("totalReleasing", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackUnbonding is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xced4cd2e.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function unbonding(address ) view returns(uint256)
func (stake *Stake) PackUnbonding(arg0 common.Address) []byte {
	enc, err := stake.abi.Pack("unbonding", arg0)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackUnbonding is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xced4cd2e.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function unbonding(address ) view returns(uint256)
func (stake *Stake) TryPackUnbonding(arg0 common.Address) ([]byte, error) {
	return stake.abi.Pack("unbonding", arg0)
}

// UnpackUnbonding is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xced4cd2e.
//
// Solidity: function unbonding(address ) view returns(uint256)
func (stake *Stake) UnpackUnbonding(data []byte) (*big.Int, error) {
	out, err := stake.abi.Unpack("unbonding", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackUnbondingAt is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xa56d0793.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function unbondingAt(address ) view returns(uint64)
func (stake *Stake) PackUnbondingAt(arg0 common.Address) []byte {
	enc, err := stake.abi.Pack("unbondingAt", arg0)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackUnbondingAt is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xa56d0793.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function unbondingAt(address ) view returns(uint64)
func (stake *Stake) TryPackUnbondingAt(arg0 common.Address) ([]byte, error) {
	return stake.abi.Pack("unbondingAt", arg0)
}

// UnpackUnbondingAt is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xa56d0793.
//
// Solidity: function unbondingAt(address ) view returns(uint64)
func (stake *Stake) UnpackUnbondingAt(data []byte) (uint64, error) {
	out, err := stake.abi.Unpack("unbondingAt", data)
	if err != nil {
		return *new(uint64), err
	}
	out0 := *abi.ConvertType(out[0], new(uint64)).(*uint64)
	return out0, nil
}

// PackWithdraw is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x51cff8d9.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function withdraw(address recipient) returns()
func (stake *Stake) PackWithdraw(recipient common.Address) []byte {
	enc, err := stake.abi.Pack("withdraw", recipient)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackWithdraw is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x51cff8d9.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function withdraw(address recipient) returns()
func (stake *Stake) TryPackWithdraw(recipient common.Address) ([]byte, error) {
	return stake.abi.Pack("withdraw", recipient)
}

// StakeExecutionConverted represents a ExecutionConverted event raised by the Stake contract.
type StakeExecutionConverted struct {
	Attempt [32]byte
	Account common.Address
	Amount  *big.Int
	Raw     *types.Log // Blockchain specific contextual infos
}

const StakeExecutionConvertedEventName = "ExecutionConverted"

// ContractEventName returns the user-defined event name.
func (StakeExecutionConverted) ContractEventName() string {
	return StakeExecutionConvertedEventName
}

// UnpackExecutionConvertedEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event ExecutionConverted(bytes32 indexed attempt, address indexed account, uint256 amount)
func (stake *Stake) UnpackExecutionConvertedEvent(log *types.Log) (*StakeExecutionConverted, error) {
	event := "ExecutionConverted"
	if len(log.Topics) == 0 || log.Topics[0] != stake.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(StakeExecutionConverted)
	if len(log.Data) > 0 {
		if err := stake.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range stake.abi.Events[event].Inputs {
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

// StakeExecutionReserved represents a ExecutionReserved event raised by the Stake contract.
type StakeExecutionReserved struct {
	Attempt [32]byte
	Account common.Address
	Amount  *big.Int
	Raw     *types.Log // Blockchain specific contextual infos
}

const StakeExecutionReservedEventName = "ExecutionReserved"

// ContractEventName returns the user-defined event name.
func (StakeExecutionReserved) ContractEventName() string {
	return StakeExecutionReservedEventName
}

// UnpackExecutionReservedEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event ExecutionReserved(bytes32 indexed attempt, address indexed account, uint256 amount)
func (stake *Stake) UnpackExecutionReservedEvent(log *types.Log) (*StakeExecutionReserved, error) {
	event := "ExecutionReserved"
	if len(log.Topics) == 0 || log.Topics[0] != stake.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(StakeExecutionReserved)
	if len(log.Data) > 0 {
		if err := stake.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range stake.abi.Events[event].Inputs {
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

// StakeExecutionRetired represents a ExecutionRetired event raised by the Stake contract.
type StakeExecutionRetired struct {
	Attempt [32]byte
	Account common.Address
	Amount  *big.Int
	Debit   *big.Int
	Raw     *types.Log // Blockchain specific contextual infos
}

const StakeExecutionRetiredEventName = "ExecutionRetired"

// ContractEventName returns the user-defined event name.
func (StakeExecutionRetired) ContractEventName() string {
	return StakeExecutionRetiredEventName
}

// UnpackExecutionRetiredEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event ExecutionRetired(bytes32 indexed attempt, address indexed account, uint256 amount, uint256 debit)
func (stake *Stake) UnpackExecutionRetiredEvent(log *types.Log) (*StakeExecutionRetired, error) {
	event := "ExecutionRetired"
	if len(log.Topics) == 0 || log.Topics[0] != stake.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(StakeExecutionRetired)
	if len(log.Data) > 0 {
		if err := stake.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range stake.abi.Events[event].Inputs {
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

// StakeJurorBondReleased represents a JurorBondReleased event raised by the Stake contract.
type StakeJurorBondReleased struct {
	Account common.Address
	Amount  *big.Int
	Raw     *types.Log // Blockchain specific contextual infos
}

const StakeJurorBondReleasedEventName = "JurorBondReleased"

// ContractEventName returns the user-defined event name.
func (StakeJurorBondReleased) ContractEventName() string {
	return StakeJurorBondReleasedEventName
}

// UnpackJurorBondReleasedEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event JurorBondReleased(address indexed account, uint256 amount)
func (stake *Stake) UnpackJurorBondReleasedEvent(log *types.Log) (*StakeJurorBondReleased, error) {
	event := "JurorBondReleased"
	if len(log.Topics) == 0 || log.Topics[0] != stake.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(StakeJurorBondReleased)
	if len(log.Data) > 0 {
		if err := stake.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range stake.abi.Events[event].Inputs {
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

// StakeJurorBondReleasing represents a JurorBondReleasing event raised by the Stake contract.
type StakeJurorBondReleasing struct {
	Account   common.Address
	Releasing *big.Int
	ReleaseAt uint64
	Raw       *types.Log // Blockchain specific contextual infos
}

const StakeJurorBondReleasingEventName = "JurorBondReleasing"

// ContractEventName returns the user-defined event name.
func (StakeJurorBondReleasing) ContractEventName() string {
	return StakeJurorBondReleasingEventName
}

// UnpackJurorBondReleasingEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event JurorBondReleasing(address indexed account, uint256 releasing, uint64 releaseAt)
func (stake *Stake) UnpackJurorBondReleasingEvent(log *types.Log) (*StakeJurorBondReleasing, error) {
	event := "JurorBondReleasing"
	if len(log.Topics) == 0 || log.Topics[0] != stake.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(StakeJurorBondReleasing)
	if len(log.Data) > 0 {
		if err := stake.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range stake.abi.Events[event].Inputs {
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

// StakeJurorBonded represents a JurorBonded event raised by the Stake contract.
type StakeJurorBonded struct {
	Account common.Address
	Bond    *big.Int
	Raw     *types.Log // Blockchain specific contextual infos
}

const StakeJurorBondedEventName = "JurorBonded"

// ContractEventName returns the user-defined event name.
func (StakeJurorBonded) ContractEventName() string {
	return StakeJurorBondedEventName
}

// UnpackJurorBondedEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event JurorBonded(address indexed account, uint256 bond)
func (stake *Stake) UnpackJurorBondedEvent(log *types.Log) (*StakeJurorBonded, error) {
	event := "JurorBonded"
	if len(log.Topics) == 0 || log.Topics[0] != stake.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(StakeJurorBonded)
	if len(log.Data) > 0 {
		if err := stake.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range stake.abi.Events[event].Inputs {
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
