//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package sonic

import (
	"crypto/ecdsa"
	"errors"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/stretchr/testify/require"
)

// The public constructor needs a concrete ethclient. Use the existing approved
// deployment fixture through an in-process JSON-RPC endpoint.
type v1AdapterPathsRPC struct {
	reader *bondedDeploymentTestReaderV1
}

func (s v1AdapterPathsRPC) ChainId() *hexutil.Big       { return (*hexutil.Big)(s.reader.chainID) }
func (s v1AdapterPathsRPC) BlockNumber() hexutil.Uint64 { return hexutil.Uint64(s.reader.head) }

func (s v1AdapterPathsRPC) GetBlockByNumber(number rpc.BlockNumber, _ bool) *types.Header {
	header := s.reader.headers[uint64(number)]
	if header == nil {
		return nil
	}
	return types.CopyHeader(header)
}

func (s v1AdapterPathsRPC) GetCode(address common.Address, at rpc.BlockNumberOrHash) (hexutil.Bytes, error) {
	if block, ok := at.Hash(); !ok || block != s.reader.checkpoint {
		return nil, errors.New("code requested outside the fixture checkpoint")
	}
	return s.reader.code[address], nil
}

func (s v1AdapterPathsRPC) Call(args struct {
	To    common.Address
	Input hexutil.Bytes
}, at rpc.BlockNumberOrHash) (hexutil.Bytes, error) {
	if block, ok := at.Hash(); !ok || block != s.reader.checkpoint || len(args.Input) != 4 {
		return nil, errors.New("getter requested outside the fixture checkpoint")
	}
	return s.reader.calls[bondedDeploymentTestCallV1{args.To, [4]byte(args.Input)}], nil
}

func (s v1AdapterPathsRPC) GetTransactionReceipt(hash common.Hash) *types.Receipt {
	original := s.reader.receipts[hash]
	if original == nil {
		return nil
	}
	receipt := *original
	receipt.Logs = []*types.Log{}
	return &receipt
}

func (s v1AdapterPathsRPC) GetTransactionByBlockHashAndIndex(hash common.Hash, index hexutil.Uint64) *types.Transaction {
	return s.reader.transactions[hash][uint(index)]
}

func TestBondedV1AdapterRejectsUnverifiedDeploymentAndState(t *testing.T) {
	t.Run("public constructor authenticates the approved registry", func(t *testing.T) {
		approved, reader := newBondedDeploymentFixtureV1(t)
		record := bondedV1RegistryTestRecord(approved)
		server := rpc.NewServer()
		t.Cleanup(server.Stop)
		require.NoError(t, server.RegisterName("eth", v1AdapterPathsRPC{reader}))
		client := &Client{
			rpc: ethclient.NewClient(rpc.DialInProc(server)), chainID: new(big.Int).Set(approved.chainID), market: approved.marketplace.address,
		}
		t.Cleanup(client.Close)

		adapter, err := NewBondedV1Adapter(t.Context(), client, nil)
		require.ErrorIs(t, err, errBondedV1Selection)
		require.Nil(t, adapter)

		incomplete := record
		incomplete.BondedTiming = nil
		adapter, err = NewBondedV1Adapter(t.Context(), client, BondedV1Registry{incomplete})
		require.ErrorIs(t, err, errBondedDeploymentIdentityV1)
		require.ErrorContains(t, err, bondedTimeoutInvalidTimingErrorV1)
		require.Nil(t, adapter)

		wrongGenesis := record
		wrongGenesis.Genesis[0] ^= 1
		adapter, err = NewBondedV1Adapter(t.Context(), client, BondedV1Registry{wrongGenesis})
		require.ErrorIs(t, err, errBondedDeploymentIdentityV1)
		require.ErrorContains(t, err, "genesis hash differs")
		require.Nil(t, adapter)

		adapter, err = NewBondedV1Adapter(t.Context(), client, BondedV1Registry{record})
		require.NoError(t, err)
		require.NotNil(t, adapter)
		require.Equal(t, approved.terms.bondedTerms, adapter.BondedTerms())
		require.Equal(t, approved.marketplace.address, adapter.identity.Marketplace)
	})

	t.Run("checkpoint changed after deployment verification", func(t *testing.T) {
		n := newBondedV1EvidenceNode(t)
		v1AdapterPathsWrap(n).changedHeaderAt = 3
		at, err := n.BondedV1Adapter.checkpoint(t.Context())
		require.ErrorIs(t, err, errBondedDeploymentCanonicalV1)
		require.ErrorContains(t, err, "confirmed block 40 changed")
		require.Empty(t, at)
	})

	t.Run("admission refuses malformed or moving state", func(t *testing.T) {
		for _, test := range []struct {
			name   string
			change func(*bondedV1EvidenceNode, *v1AdapterPathsBackend)
			want   string
		}{
			{"malformed job response", func(n *bondedV1EvidenceNode, b *v1AdapterPathsBackend) {
				b.replaceCall(n.market.PackGetJob(n.job.JobID), []byte{1})
			}, "malformed V1 contract reply"},
			{"execution tag unavailable", func(n *bondedV1EvidenceNode, _ *v1AdapterPathsBackend) {
				n.phase.Phase = uint8(PhaseExecuting)
				n.callsErr = "executionPositions"
			}, "V1 contract state"},
			{"checkpoint vanished after admission", func(_ *bondedV1EvidenceNode, b *v1AdapterPathsBackend) {
				b.missingHeaderAt = 4
			}, "missing or mismatched block 40"},
		} {
			t.Run(test.name, func(t *testing.T) {
				n := newBondedV1EvidenceNode(t)
				test.change(n, v1AdapterPathsWrap(n))
				result, err := n.Admission(t.Context(), n.job, n.wallet)
				require.ErrorIs(t, err, errBondedDeploymentCanonicalV1)
				require.ErrorContains(t, err, test.want)
				require.NotContains(t, err.Error(), bondedV1TestPrivateError)
				require.Empty(t, result)
			})
		}
	})

	t.Run("delivery refuses incomplete terminal evidence", func(t *testing.T) {
		for _, test := range []struct {
			name, method   string
			foreign, reorg bool
			want           error
		}{
			{name: "foreign deployment", foreign: true, want: errBondedV1Selection},
			{name: "job unavailable", method: "getJob", want: errBondedDeploymentCanonicalV1},
			{name: "generation unavailable", method: "getBondedAdmission", want: errBondedDeploymentCanonicalV1},
			{name: "assignment unavailable", method: "getAssignment", want: errBondedDeploymentCanonicalV1},
			{name: "payment checkpoint moved", reorg: true, want: errBondedDeploymentCanonicalV1},
		} {
			t.Run(test.name, func(t *testing.T) {
				n := newBondedV1EvidenceNode(t)
				n.jobData.Status, n.state.ClaimGeneration = bondedV1StatusAccepted, 1
				n.jobData.Result = common.Hash{1}
				n.phase.Phase, n.phase.Digest = uint8(PhaseRevealed), n.jobData.Result
				job := n.job
				if test.foreign {
					job.Genesis[0] ^= 1
				}
				n.callsErr = test.method
				if test.reorg {
					v1AdapterPathsWrap(n).changedHeaderAt = 4
				}
				result, err := n.Delivery(t.Context(), job, n.wallet)
				require.ErrorIs(t, err, test.want)
				require.NotContains(t, err.Error(), bondedV1TestPrivateError)
				require.Empty(t, result)
			})
		}
	})

	t.Run("malformed keys and signatures refuse", func(t *testing.T) {
		digest := common.Hash{1}
		invalid := &ecdsa.PrivateKey{PublicKey: ecdsa.PublicKey{Curve: crypto.S256()}, D: new(big.Int)}
		out, err := signBondedV1Digest(digest, invalid)
		require.Error(t, err)
		require.Empty(t, out)

		// The encoding passes the scalar-range check but cannot recover a public key.
		signature := make([]byte, crypto.SignatureLength)
		signature[31], signature[63], signature[64] = 5, 1, 27
		require.True(t, crypto.ValidateSignatureValues(0, big.NewInt(5), big.NewInt(1), true))
		require.Zero(t, bondedV1RecoveredAddress(digest, signature))
	})
}
