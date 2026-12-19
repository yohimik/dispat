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

// StakeMetaData contains all meta data concerning the Stake contract.
var StakeMetaData = bind.MetaData{
	ABI: "[{\"type\":\"function\",\"name\":\"MINIMUM_JUROR_STAKE\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"UNBONDING_SECONDS\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"uint64\",\"internalType\":\"uint64\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"credits\",\"inputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"deposit\",\"inputs\":[],\"outputs\":[],\"stateMutability\":\"payable\"},{\"type\":\"function\",\"name\":\"free\",\"inputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"leafOf\",\"inputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"locked\",\"inputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"optInJuror\",\"inputs\":[],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"optOutJuror\",\"inputs\":[],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"requestWithdraw\",\"inputs\":[{\"name\":\"amount\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"unbonding\",\"inputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"unbondingAt\",\"inputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint64\",\"internalType\":\"uint64\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"withdraw\",\"inputs\":[{\"name\":\"recipient\",\"type\":\"address\",\"internalType\":\"addresspayable\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"}]",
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

// PackMINIMUMJURORSTAKE is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xa90079c7.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function MINIMUM_JUROR_STAKE() view returns(uint256)
func (stake *Stake) PackMINIMUMJURORSTAKE() []byte {
	enc, err := stake.abi.Pack("MINIMUM_JUROR_STAKE")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackMINIMUMJURORSTAKE is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xa90079c7.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function MINIMUM_JUROR_STAKE() view returns(uint256)
func (stake *Stake) TryPackMINIMUMJURORSTAKE() ([]byte, error) {
	return stake.abi.Pack("MINIMUM_JUROR_STAKE")
}

// UnpackMINIMUMJURORSTAKE is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xa90079c7.
//
// Solidity: function MINIMUM_JUROR_STAKE() view returns(uint256)
func (stake *Stake) UnpackMINIMUMJURORSTAKE(data []byte) (*big.Int, error) {
	out, err := stake.abi.Unpack("MINIMUM_JUROR_STAKE", data)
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

// PackLeafOf is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xfd6bc547.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function leafOf(address ) view returns(uint256)
func (stake *Stake) PackLeafOf(arg0 common.Address) []byte {
	enc, err := stake.abi.Pack("leafOf", arg0)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackLeafOf is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xfd6bc547.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function leafOf(address ) view returns(uint256)
func (stake *Stake) TryPackLeafOf(arg0 common.Address) ([]byte, error) {
	return stake.abi.Pack("leafOf", arg0)
}

// UnpackLeafOf is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xfd6bc547.
//
// Solidity: function leafOf(address ) view returns(uint256)
func (stake *Stake) UnpackLeafOf(data []byte) (*big.Int, error) {
	out, err := stake.abi.Unpack("leafOf", data)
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

// PackOptInJuror is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x83aeed31.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function optInJuror() returns()
func (stake *Stake) PackOptInJuror() []byte {
	enc, err := stake.abi.Pack("optInJuror")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackOptInJuror is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x83aeed31.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function optInJuror() returns()
func (stake *Stake) TryPackOptInJuror() ([]byte, error) {
	return stake.abi.Pack("optInJuror")
}

// PackOptOutJuror is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x7ddafc2f.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function optOutJuror() returns()
func (stake *Stake) PackOptOutJuror() []byte {
	enc, err := stake.abi.Pack("optOutJuror")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackOptOutJuror is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x7ddafc2f.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function optOutJuror() returns()
func (stake *Stake) TryPackOptOutJuror() ([]byte, error) {
	return stake.abi.Pack("optOutJuror")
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
