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

// ReputationHistoryStats is an auto generated low-level Go binding around an user-defined struct.
type ReputationHistoryStats struct {
	CompletedTasks      uint64
	TimedOutAssignments uint64
	DistinctPeers       uint64
	Score               uint8
}

// ReputationMetaData contains all meta data concerning the Reputation contract.
var ReputationMetaData = bind.MetaData{
	ABI: "[{\"type\":\"function\",\"name\":\"clientActivity\",\"inputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"fundedJobs\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"cancelledJobs\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"disputes\",\"type\":\"uint64\",\"internalType\":\"uint64\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"clientHistory\",\"inputs\":[{\"name\":\"client\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"tuple\",\"internalType\":\"structReputationHistory.Stats\",\"components\":[{\"name\":\"completedTasks\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"timedOutAssignments\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"distinctPeers\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"score\",\"type\":\"uint8\",\"internalType\":\"uint8\"}]}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"clientScore\",\"inputs\":[{\"name\":\"client\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint8\",\"internalType\":\"uint8\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"marketplace\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"minerHistory\",\"inputs\":[{\"name\":\"miner\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"tuple\",\"internalType\":\"structReputationHistory.Stats\",\"components\":[{\"name\":\"completedTasks\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"timedOutAssignments\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"distinctPeers\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"score\",\"type\":\"uint8\",\"internalType\":\"uint8\"}]}],\"stateMutability\":\"view\"}]",
	ID:  "Reputation",
}

// Reputation is an auto generated Go binding around an Ethereum contract.
type Reputation struct {
	abi abi.ABI
}

// NewReputation creates a new instance of Reputation.
func NewReputation() *Reputation {
	parsed, err := ReputationMetaData.ParseABI()
	if err != nil {
		panic(errors.New("invalid ABI: " + err.Error()))
	}
	return &Reputation{abi: *parsed}
}

// Instance creates a wrapper for a deployed contract instance at the given address.
// Use this to create the instance object passed to abigen v2 library functions Call, Transact, etc.
func (c *Reputation) Instance(backend bind.ContractBackend, addr common.Address) *bind.BoundContract {
	return bind.NewBoundContract(addr, c.abi, backend, backend, backend)
}

// PackClientActivity is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x7846eacc.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function clientActivity(address ) view returns(uint64 fundedJobs, uint64 cancelledJobs, uint64 disputes)
func (reputation *Reputation) PackClientActivity(arg0 common.Address) []byte {
	enc, err := reputation.abi.Pack("clientActivity", arg0)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackClientActivity is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x7846eacc.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function clientActivity(address ) view returns(uint64 fundedJobs, uint64 cancelledJobs, uint64 disputes)
func (reputation *Reputation) TryPackClientActivity(arg0 common.Address) ([]byte, error) {
	return reputation.abi.Pack("clientActivity", arg0)
}

// ClientActivityOutput serves as a container for the return parameters of contract
// method ClientActivity.
type ClientActivityOutput struct {
	FundedJobs    uint64
	CancelledJobs uint64
	Disputes      uint64
}

// UnpackClientActivity is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x7846eacc.
//
// Solidity: function clientActivity(address ) view returns(uint64 fundedJobs, uint64 cancelledJobs, uint64 disputes)
func (reputation *Reputation) UnpackClientActivity(data []byte) (ClientActivityOutput, error) {
	out, err := reputation.abi.Unpack("clientActivity", data)
	outstruct := new(ClientActivityOutput)
	if err != nil {
		return *outstruct, err
	}
	outstruct.FundedJobs = *abi.ConvertType(out[0], new(uint64)).(*uint64)
	outstruct.CancelledJobs = *abi.ConvertType(out[1], new(uint64)).(*uint64)
	outstruct.Disputes = *abi.ConvertType(out[2], new(uint64)).(*uint64)
	return *outstruct, nil
}

// PackClientHistory is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xc97dfb9f.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function clientHistory(address client) view returns((uint64,uint64,uint64,uint8))
func (reputation *Reputation) PackClientHistory(client common.Address) []byte {
	enc, err := reputation.abi.Pack("clientHistory", client)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackClientHistory is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xc97dfb9f.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function clientHistory(address client) view returns((uint64,uint64,uint64,uint8))
func (reputation *Reputation) TryPackClientHistory(client common.Address) ([]byte, error) {
	return reputation.abi.Pack("clientHistory", client)
}

// UnpackClientHistory is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xc97dfb9f.
//
// Solidity: function clientHistory(address client) view returns((uint64,uint64,uint64,uint8))
func (reputation *Reputation) UnpackClientHistory(data []byte) (ReputationHistoryStats, error) {
	out, err := reputation.abi.Unpack("clientHistory", data)
	if err != nil {
		return *new(ReputationHistoryStats), err
	}
	out0 := *abi.ConvertType(out[0], new(ReputationHistoryStats)).(*ReputationHistoryStats)
	return out0, nil
}

// PackClientScore is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x31c5e696.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function clientScore(address client) view returns(uint8)
func (reputation *Reputation) PackClientScore(client common.Address) []byte {
	enc, err := reputation.abi.Pack("clientScore", client)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackClientScore is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x31c5e696.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function clientScore(address client) view returns(uint8)
func (reputation *Reputation) TryPackClientScore(client common.Address) ([]byte, error) {
	return reputation.abi.Pack("clientScore", client)
}

// UnpackClientScore is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x31c5e696.
//
// Solidity: function clientScore(address client) view returns(uint8)
func (reputation *Reputation) UnpackClientScore(data []byte) (uint8, error) {
	out, err := reputation.abi.Unpack("clientScore", data)
	if err != nil {
		return *new(uint8), err
	}
	out0 := *abi.ConvertType(out[0], new(uint8)).(*uint8)
	return out0, nil
}

// PackMarketplace is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xabc8c7af.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function marketplace() view returns(address)
func (reputation *Reputation) PackMarketplace() []byte {
	enc, err := reputation.abi.Pack("marketplace")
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
func (reputation *Reputation) TryPackMarketplace() ([]byte, error) {
	return reputation.abi.Pack("marketplace")
}

// UnpackMarketplace is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xabc8c7af.
//
// Solidity: function marketplace() view returns(address)
func (reputation *Reputation) UnpackMarketplace(data []byte) (common.Address, error) {
	out, err := reputation.abi.Unpack("marketplace", data)
	if err != nil {
		return *new(common.Address), err
	}
	out0 := *abi.ConvertType(out[0], new(common.Address)).(*common.Address)
	return out0, nil
}

// PackMinerHistory is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x460b6988.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function minerHistory(address miner) view returns((uint64,uint64,uint64,uint8))
func (reputation *Reputation) PackMinerHistory(miner common.Address) []byte {
	enc, err := reputation.abi.Pack("minerHistory", miner)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackMinerHistory is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x460b6988.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function minerHistory(address miner) view returns((uint64,uint64,uint64,uint8))
func (reputation *Reputation) TryPackMinerHistory(miner common.Address) ([]byte, error) {
	return reputation.abi.Pack("minerHistory", miner)
}

// UnpackMinerHistory is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x460b6988.
//
// Solidity: function minerHistory(address miner) view returns((uint64,uint64,uint64,uint8))
func (reputation *Reputation) UnpackMinerHistory(data []byte) (ReputationHistoryStats, error) {
	out, err := reputation.abi.Unpack("minerHistory", data)
	if err != nil {
		return *new(ReputationHistoryStats), err
	}
	out0 := *abi.ConvertType(out[0], new(ReputationHistoryStats)).(*ReputationHistoryStats)
	return out0, nil
}
