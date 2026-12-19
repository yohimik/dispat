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
	DrawsLeft        uint8
	HasMajority      bool
	IsSettled        bool
	DrawBlock        uint64
	CommitEnd        uint64
	RevealEnd        uint64
	AppealEnd        uint64
	VotingSeconds    uint64
	Fee              *big.Int
	Verdict          [32]byte
	FirstVerdict     [32]byte
	FirstHasMajority bool
	Appellant        common.Address
	IsAppealUnseated bool
}

// JuryMetaData contains all meta data concerning the Jury contract.
var JuryMetaData = bind.MetaData{
	ABI: "[{\"type\":\"function\",\"name\":\"APPEAL_SIZE\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"uint8\",\"internalType\":\"uint8\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"JURY_SIZE\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"uint8\",\"internalType\":\"uint8\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"appeal\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"payable\"},{\"type\":\"function\",\"name\":\"close\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"commitVote\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"commitment\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"draw\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"getCase\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[{\"name\":\"\",\"type\":\"tuple\",\"internalType\":\"structDispatJury.Case\",\"components\":[{\"name\":\"phase\",\"type\":\"uint8\",\"internalType\":\"enumDispatJury.Phase\"},{\"name\":\"round\",\"type\":\"uint8\",\"internalType\":\"uint8\"},{\"name\":\"drawsLeft\",\"type\":\"uint8\",\"internalType\":\"uint8\"},{\"name\":\"hasMajority\",\"type\":\"bool\",\"internalType\":\"bool\"},{\"name\":\"isSettled\",\"type\":\"bool\",\"internalType\":\"bool\"},{\"name\":\"drawBlock\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"commitEnd\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"revealEnd\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"appealEnd\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"votingSeconds\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"fee\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"verdict\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"firstVerdict\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"firstHasMajority\",\"type\":\"bool\",\"internalType\":\"bool\"},{\"name\":\"appellant\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"isAppealUnseated\",\"type\":\"bool\",\"internalType\":\"bool\"}]}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"getJurors\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"round\",\"type\":\"uint8\",\"internalType\":\"uint8\"}],\"outputs\":[{\"name\":\"\",\"type\":\"address[]\",\"internalType\":\"address[]\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"revealVote\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"digest\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"salt\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"rule\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"verdict\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[{\"name\":\"isFinal\",\"type\":\"bool\",\"internalType\":\"bool\"},{\"name\":\"hasMajority\",\"type\":\"bool\",\"internalType\":\"bool\"},{\"name\":\"digest\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"voteCommitment\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"round\",\"type\":\"uint8\",\"internalType\":\"uint8\"},{\"name\":\"juror\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"digest\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"salt\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[{\"name\":\"\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"stateMutability\":\"view\"},{\"type\":\"event\",\"name\":\"JurorDrawn\",\"inputs\":[{\"name\":\"jobId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"round\",\"type\":\"uint8\",\"indexed\":true,\"internalType\":\"uint8\"},{\"name\":\"juror\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"}],\"anonymous\":false}]",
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
// Solidity: function getCase(bytes32 jobId) view returns((uint8,uint8,uint8,bool,bool,uint64,uint64,uint64,uint64,uint64,uint256,bytes32,bytes32,bool,address,bool))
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
// Solidity: function getCase(bytes32 jobId) view returns((uint8,uint8,uint8,bool,bool,uint64,uint64,uint64,uint64,uint64,uint256,bytes32,bytes32,bool,address,bool))
func (jury *Jury) TryPackGetCase(jobId [32]byte) ([]byte, error) {
	return jury.abi.Pack("getCase", jobId)
}

// UnpackGetCase is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x487e19d5.
//
// Solidity: function getCase(bytes32 jobId) view returns((uint8,uint8,uint8,bool,bool,uint64,uint64,uint64,uint64,uint64,uint256,bytes32,bytes32,bool,address,bool))
func (jury *Jury) UnpackGetCase(data []byte) (DispatJuryCase, error) {
	out, err := jury.abi.Unpack("getCase", data)
	if err != nil {
		return *new(DispatJuryCase), err
	}
	out0 := *abi.ConvertType(out[0], new(DispatJuryCase)).(*DispatJuryCase)
	return out0, nil
}

// PackGetJurors is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x3cef424f.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function getJurors(bytes32 jobId, uint8 round) view returns(address[])
func (jury *Jury) PackGetJurors(jobId [32]byte, round uint8) []byte {
	enc, err := jury.abi.Pack("getJurors", jobId, round)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackGetJurors is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x3cef424f.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function getJurors(bytes32 jobId, uint8 round) view returns(address[])
func (jury *Jury) TryPackGetJurors(jobId [32]byte, round uint8) ([]byte, error) {
	return jury.abi.Pack("getJurors", jobId, round)
}

// UnpackGetJurors is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x3cef424f.
//
// Solidity: function getJurors(bytes32 jobId, uint8 round) view returns(address[])
func (jury *Jury) UnpackGetJurors(data []byte) ([]common.Address, error) {
	out, err := jury.abi.Unpack("getJurors", data)
	if err != nil {
		return *new([]common.Address), err
	}
	out0 := *abi.ConvertType(out[0], new([]common.Address)).(*[]common.Address)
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

// PackVerdict is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x79cc6bca.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function verdict(bytes32 jobId) view returns(bool isFinal, bool hasMajority, bytes32 digest)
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
// Solidity: function verdict(bytes32 jobId) view returns(bool isFinal, bool hasMajority, bytes32 digest)
func (jury *Jury) TryPackVerdict(jobId [32]byte) ([]byte, error) {
	return jury.abi.Pack("verdict", jobId)
}

// VerdictOutput serves as a container for the return parameters of contract
// method Verdict.
type VerdictOutput struct {
	IsFinal     bool
	HasMajority bool
	Digest      [32]byte
}

// UnpackVerdict is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x79cc6bca.
//
// Solidity: function verdict(bytes32 jobId) view returns(bool isFinal, bool hasMajority, bytes32 digest)
func (jury *Jury) UnpackVerdict(data []byte) (VerdictOutput, error) {
	out, err := jury.abi.Unpack("verdict", data)
	outstruct := new(VerdictOutput)
	if err != nil {
		return *outstruct, err
	}
	outstruct.IsFinal = *abi.ConvertType(out[0], new(bool)).(*bool)
	outstruct.HasMajority = *abi.ConvertType(out[1], new(bool)).(*bool)
	outstruct.Digest = *abi.ConvertType(out[2], new([32]byte)).(*[32]byte)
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
