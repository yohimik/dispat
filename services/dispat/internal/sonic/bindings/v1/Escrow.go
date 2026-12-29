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

// EscrowMetaData contains all meta data concerning the Escrow contract.
var EscrowMetaData = bind.MetaData{
	ABI: "[{\"type\":\"function\",\"name\":\"commissionKind\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"uint8\",\"internalType\":\"enumDispatCommission.Kind\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"commissionValue\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"contributions\",\"inputs\":[{\"name\":\"\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"credits\",\"inputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"fund\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"payable\"},{\"type\":\"function\",\"name\":\"isFunded\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[{\"name\":\"\",\"type\":\"bool\",\"internalType\":\"bool\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"marketplace\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"refund\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"treasury\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"withdraw\",\"inputs\":[{\"name\":\"recipient\",\"type\":\"address\",\"internalType\":\"addresspayable\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"}]",
	ID:  "Escrow",
}

// Escrow is an auto generated Go binding around an Ethereum contract.
type Escrow struct {
	abi abi.ABI
}

// NewEscrow creates a new instance of Escrow.
func NewEscrow() *Escrow {
	parsed, err := EscrowMetaData.ParseABI()
	if err != nil {
		panic(errors.New("invalid ABI: " + err.Error()))
	}
	return &Escrow{abi: *parsed}
}

// Instance creates a wrapper for a deployed contract instance at the given address.
// Use this to create the instance object passed to abigen v2 library functions Call, Transact, etc.
func (c *Escrow) Instance(backend bind.ContractBackend, addr common.Address) *bind.BoundContract {
	return bind.NewBoundContract(addr, c.abi, backend, backend, backend)
}

// PackCommissionKind is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x98ff9c5b.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function commissionKind() view returns(uint8)
func (escrow *Escrow) PackCommissionKind() []byte {
	enc, err := escrow.abi.Pack("commissionKind")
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
func (escrow *Escrow) TryPackCommissionKind() ([]byte, error) {
	return escrow.abi.Pack("commissionKind")
}

// UnpackCommissionKind is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x98ff9c5b.
//
// Solidity: function commissionKind() view returns(uint8)
func (escrow *Escrow) UnpackCommissionKind(data []byte) (uint8, error) {
	out, err := escrow.abi.Unpack("commissionKind", data)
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
func (escrow *Escrow) PackCommissionValue() []byte {
	enc, err := escrow.abi.Pack("commissionValue")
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
func (escrow *Escrow) TryPackCommissionValue() ([]byte, error) {
	return escrow.abi.Pack("commissionValue")
}

// UnpackCommissionValue is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x4945e51e.
//
// Solidity: function commissionValue() view returns(uint256)
func (escrow *Escrow) UnpackCommissionValue(data []byte) (*big.Int, error) {
	out, err := escrow.abi.Unpack("commissionValue", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackContributions is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x1ac44b95.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function contributions(bytes32 , address ) view returns(uint256)
func (escrow *Escrow) PackContributions(arg0 [32]byte, arg1 common.Address) []byte {
	enc, err := escrow.abi.Pack("contributions", arg0, arg1)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackContributions is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x1ac44b95.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function contributions(bytes32 , address ) view returns(uint256)
func (escrow *Escrow) TryPackContributions(arg0 [32]byte, arg1 common.Address) ([]byte, error) {
	return escrow.abi.Pack("contributions", arg0, arg1)
}

// UnpackContributions is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x1ac44b95.
//
// Solidity: function contributions(bytes32 , address ) view returns(uint256)
func (escrow *Escrow) UnpackContributions(data []byte) (*big.Int, error) {
	out, err := escrow.abi.Unpack("contributions", data)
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
func (escrow *Escrow) PackCredits(arg0 common.Address) []byte {
	enc, err := escrow.abi.Pack("credits", arg0)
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
func (escrow *Escrow) TryPackCredits(arg0 common.Address) ([]byte, error) {
	return escrow.abi.Pack("credits", arg0)
}

// UnpackCredits is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xfe5ff468.
//
// Solidity: function credits(address ) view returns(uint256)
func (escrow *Escrow) UnpackCredits(data []byte) (*big.Int, error) {
	out, err := escrow.abi.Unpack("credits", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackFund is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xbf14c119.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function fund(bytes32 jobId) payable returns()
func (escrow *Escrow) PackFund(jobId [32]byte) []byte {
	enc, err := escrow.abi.Pack("fund", jobId)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackFund is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xbf14c119.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function fund(bytes32 jobId) payable returns()
func (escrow *Escrow) TryPackFund(jobId [32]byte) ([]byte, error) {
	return escrow.abi.Pack("fund", jobId)
}

// PackIsFunded is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x2b5fe3d9.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function isFunded(bytes32 jobId) view returns(bool)
func (escrow *Escrow) PackIsFunded(jobId [32]byte) []byte {
	enc, err := escrow.abi.Pack("isFunded", jobId)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackIsFunded is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x2b5fe3d9.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function isFunded(bytes32 jobId) view returns(bool)
func (escrow *Escrow) TryPackIsFunded(jobId [32]byte) ([]byte, error) {
	return escrow.abi.Pack("isFunded", jobId)
}

// UnpackIsFunded is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x2b5fe3d9.
//
// Solidity: function isFunded(bytes32 jobId) view returns(bool)
func (escrow *Escrow) UnpackIsFunded(data []byte) (bool, error) {
	out, err := escrow.abi.Unpack("isFunded", data)
	if err != nil {
		return *new(bool), err
	}
	out0 := *abi.ConvertType(out[0], new(bool)).(*bool)
	return out0, nil
}

// PackMarketplace is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xabc8c7af.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function marketplace() view returns(address)
func (escrow *Escrow) PackMarketplace() []byte {
	enc, err := escrow.abi.Pack("marketplace")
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
func (escrow *Escrow) TryPackMarketplace() ([]byte, error) {
	return escrow.abi.Pack("marketplace")
}

// UnpackMarketplace is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xabc8c7af.
//
// Solidity: function marketplace() view returns(address)
func (escrow *Escrow) UnpackMarketplace(data []byte) (common.Address, error) {
	out, err := escrow.abi.Unpack("marketplace", data)
	if err != nil {
		return *new(common.Address), err
	}
	out0 := *abi.ConvertType(out[0], new(common.Address)).(*common.Address)
	return out0, nil
}

// PackRefund is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x7249fbb6.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function refund(bytes32 jobId) returns()
func (escrow *Escrow) PackRefund(jobId [32]byte) []byte {
	enc, err := escrow.abi.Pack("refund", jobId)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackRefund is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x7249fbb6.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function refund(bytes32 jobId) returns()
func (escrow *Escrow) TryPackRefund(jobId [32]byte) ([]byte, error) {
	return escrow.abi.Pack("refund", jobId)
}

// PackTreasury is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x61d027b3.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function treasury() view returns(address)
func (escrow *Escrow) PackTreasury() []byte {
	enc, err := escrow.abi.Pack("treasury")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackTreasury is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x61d027b3.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function treasury() view returns(address)
func (escrow *Escrow) TryPackTreasury() ([]byte, error) {
	return escrow.abi.Pack("treasury")
}

// UnpackTreasury is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x61d027b3.
//
// Solidity: function treasury() view returns(address)
func (escrow *Escrow) UnpackTreasury(data []byte) (common.Address, error) {
	out, err := escrow.abi.Unpack("treasury", data)
	if err != nil {
		return *new(common.Address), err
	}
	out0 := *abi.ConvertType(out[0], new(common.Address)).(*common.Address)
	return out0, nil
}

// PackWithdraw is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x51cff8d9.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function withdraw(address recipient) returns()
func (escrow *Escrow) PackWithdraw(recipient common.Address) []byte {
	enc, err := escrow.abi.Pack("withdraw", recipient)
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
func (escrow *Escrow) TryPackWithdraw(recipient common.Address) ([]byte, error) {
	return escrow.abi.Pack("withdraw", recipient)
}
