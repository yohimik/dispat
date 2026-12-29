//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package sonic

import (
	"bytes"
	"context"
	"errors"
	"math/big"
	"os"
	"testing"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/stretchr/testify/require"
)

type v1AdapterPathsBackend struct {
	*bondedV1EvidenceNode
	changedHeaderAt, missingHeaderAt int
	callInput, callOutput            []byte
	receiptErr, txErrBlock           common.Hash
	codeErr                          common.Address
	pageLogs                         bool
}

func v1AdapterPathsWrap(n *bondedV1EvidenceNode) *v1AdapterPathsBackend {
	wrapper := &v1AdapterPathsBackend{bondedV1EvidenceNode: n}
	n.backend = wrapper
	return wrapper
}

func (b *v1AdapterPathsBackend) HeaderByNumber(ctx context.Context, number *big.Int) (*types.Header, error) {
	header, err := b.bondedDeploymentTestReaderV1.HeaderByNumber(ctx, number)
	if err != nil || number.Uint64() != bondedV1TestConfirmed {
		return header, err
	}
	switch b.checkpointRead {
	case b.missingHeaderAt:
		return nil, nil
	case b.changedHeaderAt:
		changed := types.CopyHeader(header)
		changed.Time++
		return changed, nil
	default:
		return header, nil
	}
}

func (b *v1AdapterPathsBackend) replaceCall(input, output []byte) {
	b.callInput, b.callOutput = input, output
}

func (b *v1AdapterPathsBackend) CallContractAtHash(ctx context.Context, call ethereum.CallMsg, at common.Hash) ([]byte, error) {
	if bytes.Equal(call.Data, b.callInput) {
		require.Equal(b.t, b.bondedDeploymentTestReaderV1.checkpoint, at)
		return b.callOutput, nil
	}
	return b.bondedV1EvidenceNode.CallContractAtHash(ctx, call, at)
}

func (b *v1AdapterPathsBackend) CodeAtHash(ctx context.Context, address common.Address, at common.Hash) ([]byte, error) {
	if address == b.codeErr {
		return nil, errors.New(bondedV1TestPrivateError)
	}
	return b.bondedV1EvidenceNode.CodeAtHash(ctx, address, at)
}

func (b *v1AdapterPathsBackend) TransactionReceipt(ctx context.Context, hash common.Hash) (*types.Receipt, error) {
	if hash == b.receiptErr {
		return nil, errors.New(bondedV1TestPrivateError)
	}
	return b.bondedV1EvidenceNode.TransactionReceipt(ctx, hash)
}

func (b *v1AdapterPathsBackend) TransactionInBlock(ctx context.Context, hash common.Hash, index uint) (*types.Transaction, error) {
	if hash == b.txErrBlock {
		return nil, errors.New(bondedV1TestPrivateError)
	}
	return b.bondedV1EvidenceNode.TransactionInBlock(ctx, hash, index)
}

func (b *v1AdapterPathsBackend) FilterLogs(ctx context.Context, query ethereum.FilterQuery) ([]types.Log, error) {
	logs, err := b.bondedV1EvidenceNode.FilterLogs(ctx, query)
	if err != nil || !b.pageLogs {
		return logs, err
	}
	var page []types.Log
	for _, log := range logs {
		if log.BlockNumber >= query.FromBlock.Uint64() && log.BlockNumber <= query.ToBlock.Uint64() {
			page = append(page, log)
		}
	}
	return page, nil
}

func v1AdapterPathsClaim(n *bondedV1EvidenceNode) BondedV1ClaimRequest {
	request := n.request(false)
	return n.reserveClaim(request, n.sign(n.miner, 1, n.market.PackClaimBonded(n.job.JobID, request.Proposal, false)))
}

func TestBondedV1ClaimEvidenceRequiresCanonicalPagesAndInclusions(t *testing.T) {
	t.Run("scan from creation through the last partial page", func(t *testing.T) {
		n := newBondedV1EvidenceNode(t)
		first := v1AdapterPathsClaim(n)
		const end = bondedV1EvidenceCreated + logPageBlocks + 20
		newHead := &types.Header{Number: big.NewInt(end), Time: bondedV1EvidenceTime}
		n.headers[end] = newHead
		n.head = end + scanConfirmationBlocks
		n.bondedDeploymentTestReaderV1.checkpoint = newHead.Hash()
		n.backend = &v1AdapterPathsBackend{bondedV1EvidenceNode: n, pageLogs: true}
		next := n.request(false)
		next.Proposal[0] ^= 1
		tx := n.sign(n.miner, 2, n.market.PackClaimBonded(n.job.JobID, next.Proposal, false))
		receipt := n.include(tx, end-1, types.ReceiptStatusSuccessful)
		n.events = append(n.events, *n.eventFor(receipt, n.job.Marketplace, bondedClaimedEventV1, nil))
		n.state.ClaimGeneration, next.TxHash = next.Generation, tx.Hash()

		proof, err := n.VerifyClaim(t.Context(), next)
		require.NoError(t, err)
		require.Equal(t, next, proof.Request)
		require.NotEqual(t, first.TxHash, proof.Request.TxHash)
		require.Equal(t, uint64(end-1), proof.BlockNumber)
		require.Equal(t, newHead.Hash(), proof.Checkpoint.BlockHash)
		require.Len(t, n.filters, 2)
		require.Equal(t, uint64(bondedV1EvidenceCreated), n.filters[0].FromBlock.Uint64())
		require.Equal(t, uint64(bondedV1EvidenceCreated+logPageBlocks-1), n.filters[0].ToBlock.Uint64())
		require.Equal(t, n.filters[0].ToBlock.Uint64()+1, n.filters[1].FromBlock.Uint64())
		require.Equal(t, uint64(end), n.filters[1].ToBlock.Uint64())
	})

	for _, test := range []struct {
		name    string
		change  func(*bondedV1EvidenceNode, *v1AdapterPathsBackend, *BondedV1ClaimRequest)
		want    error
		message string
	}{
		{"missing claim identity", func(_ *bondedV1EvidenceNode, _ *v1AdapterPathsBackend, r *BondedV1ClaimRequest) {
			r.TxHash = common.Hash{}
		}, errBondedV1Claim, "missing claim identity"},
		{"admission unavailable", func(n *bondedV1EvidenceNode, _ *v1AdapterPathsBackend, _ *BondedV1ClaimRequest) {
			n.callsErr = "getJob"
		}, errBondedDeploymentCanonicalV1, "V1 contract state"},
		{"future job creation", func(n *bondedV1EvidenceNode, b *v1AdapterPathsBackend, _ *BondedV1ClaimRequest) {
			b.replaceCall(n.market.PackCreatedBlock(n.job.JobID), bondedUintWordV1(bondedV1TestConfirmed+1).Bytes())
		}, errBondedV1Claim, "creation block is outside"},
		{"receipt read failure", func(_ *bondedV1EvidenceNode, b *v1AdapterPathsBackend, r *BondedV1ClaimRequest) {
			b.receiptErr = r.TxHash
		}, errBondedDeploymentCanonicalV1, "V1 transaction receipt"},
		{"included transaction read failure", func(n *bondedV1EvidenceNode, b *v1AdapterPathsBackend, r *BondedV1ClaimRequest) {
			b.txErrBlock = n.receipts[r.TxHash].BlockHash
		}, errBondedDeploymentCanonicalV1, "V1 included transaction"},
		{"included transaction has invalid signature", func(n *bondedV1EvidenceNode, _ *v1AdapterPathsBackend, r *BondedV1ClaimRequest) {
			tx := types.NewTx(&types.LegacyTx{
				To: &n.job.Marketplace, Gas: 10000, GasPrice: big.NewInt(2),
				Data: n.market.PackClaimBonded(n.job.JobID, r.Proposal, false),
				V:    new(big.Int).Add(new(big.Int).Mul(n.approved.chainID, big.NewInt(2)), big.NewInt(35)),
				R:    new(big.Int), S: big.NewInt(1),
			})
			n.events = nil
			*r = n.reserveClaim(*r, tx)
		}, errBondedV1Transaction, "no verified sender"},
		{"checkpoint changed after claim verification", func(_ *bondedV1EvidenceNode, b *v1AdapterPathsBackend, _ *BondedV1ClaimRequest) {
			b.changedHeaderAt = 4
		}, errBondedDeploymentCanonicalV1, "confirmed block 40 changed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			n := newBondedV1EvidenceNode(t)
			request := v1AdapterPathsClaim(n)
			test.change(n, v1AdapterPathsWrap(n), &request)
			result, err := n.VerifyClaim(t.Context(), request)
			require.ErrorIs(t, err, test.want)
			require.ErrorContains(t, err, test.message)
			require.NotContains(t, err.Error(), bondedV1TestPrivateError)
			require.Empty(t, result)
			require.Empty(t, n.sent)
		})
	}
}

func TestBondedV1ReadinessAndActivationRejectInconsistentEvidence(t *testing.T) {
	t.Run("readiness refuses signer and checkpoint faults", checkV1AdapterPathsReadiness)
	t.Run("activation refuses mismatched receipt and claim history", checkV1AdapterPathsActivation)
}

func checkV1AdapterPathsReadiness(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*testing.T, *bondedV1EvidenceNode, *v1AdapterPathsBackend, *BondedV1ReadinessRequest)
		want   string
	}{
		{"deployment does not match", func(_ *testing.T, _ *bondedV1EvidenceNode, _ *v1AdapterPathsBackend, r *BondedV1ReadinessRequest) {
			r.Claim.Job.Genesis[0] ^= 1
		}, "job does not name this approved V1 deployment"},
		{"signer configuration unavailable", func(t *testing.T, _ *bondedV1EvidenceNode, _ *v1AdapterPathsBackend, _ *BondedV1ReadinessRequest) {
			t.Setenv(bondedV1EvidenceSignerEnv, "")
		}, invalidSignerError},
		{"signer code unavailable", func(_ *testing.T, n *bondedV1EvidenceNode, b *v1AdapterPathsBackend, _ *BondedV1ReadinessRequest) {
			b.codeErr = n.jobData.Client
		}, "readiness signer code"},
		{"cannot bind a public journal", func(t *testing.T, n *bondedV1EvidenceNode, _ *v1AdapterPathsBackend, _ *BondedV1ReadinessRequest) {
			require.NoError(t, os.Chmod(n.client.cfg.JournalDir, 0755))
		}, publicJournalDirectoryError},
		{"checkpoint changed after readiness checks", func(_ *testing.T, _ *bondedV1EvidenceNode, b *v1AdapterPathsBackend, _ *BondedV1ReadinessRequest) {
			b.changedHeaderAt = 5
		}, "confirmed block 40 changed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			n := newBondedV1EvidenceNode(t)
			ready := n.provisionalReadiness(v1AdapterPathsClaim(n))
			n.useSigner(n.owner)
			n.checkpointRead = 0
			test.change(t, n, v1AdapterPathsWrap(n), &ready)
			signature, err := n.SignReadiness(t.Context(), ready)
			require.ErrorContains(t, err, test.want)
			require.NotContains(t, err.Error(), bondedV1TestPrivateError)
			require.Empty(t, signature)
			require.Empty(t, n.sent)
			if test.name == "deployment does not match" {
				require.ErrorIs(t, n.VerifyReadiness(t.Context(), ready), errBondedV1Selection)
			}
		})
	}
}

func checkV1AdapterPathsActivation(t *testing.T) {
	for _, test := range []struct {
		name    string
		change  func(*bondedV1EvidenceNode, *v1AdapterPathsBackend, *BondedV1ReadinessRequest, *types.Receipt)
		want    error
		message string
	}{
		{"activation hash differs", func(_ *bondedV1EvidenceNode, _ *v1AdapterPathsBackend, r *BondedV1ReadinessRequest, _ *types.Receipt) {
			r.ActivationTxHash = common.Hash{1}
		}, errBondedV1Transaction, "activation hash differs"},
		{"deployment does not match", func(_ *bondedV1EvidenceNode, _ *v1AdapterPathsBackend, r *BondedV1ReadinessRequest, _ *types.Receipt) {
			r.Claim.Job.Genesis[0] ^= 1
		}, errBondedV1Selection, "job does not name this approved V1 deployment"},
		{"readiness digest differs", func(n *bondedV1EvidenceNode, b *v1AdapterPathsBackend, r *BondedV1ReadinessRequest, _ *types.Receipt) {
			b.replaceCall(n.market.PackBondedReadinessDigest(n.job.JobID, n.wallet, r.contractTuple()), common.Hash{9}.Bytes())
		}, errBondedV1Readiness, "did not recover the job client"},
		{"saved claim identity absent", func(_ *bondedV1EvidenceNode, _ *v1AdapterPathsBackend, r *BondedV1ReadinessRequest, _ *types.Receipt) {
			r.Claim.TxHash = common.Hash{}
		}, errBondedV1Claim, "activation has no saved claim identity"},
		{"creation read unavailable", func(n *bondedV1EvidenceNode, _ *v1AdapterPathsBackend, _ *BondedV1ReadinessRequest, _ *types.Receipt) {
			n.callsErr = "createdBlock"
		}, errBondedDeploymentCanonicalV1, "V1 contract state"},
		{"no confirmed creation block", func(n *bondedV1EvidenceNode, b *v1AdapterPathsBackend, _ *BondedV1ReadinessRequest, _ *types.Receipt) {
			b.replaceCall(n.market.PackCreatedBlock(n.job.JobID), bondedUintWordV1(0).Bytes())
		}, errBondedV1Claim, "no confirmed creation block"},
		{"claim page unavailable", func(n *bondedV1EvidenceNode, _ *v1AdapterPathsBackend, _ *BondedV1ReadinessRequest, _ *types.Receipt) {
			n.filterErr = true
		}, errBondedDeploymentCanonicalV1, "V1 claim history page"},
		{"claim generation absent from page", func(n *bondedV1EvidenceNode, _ *v1AdapterPathsBackend, _ *BondedV1ReadinessRequest, _ *types.Receipt) {
			n.events = nil
		}, errBondedV1Claim, bondedClaimHistoryGenerationErrorV1},
		{"claim included after activation in the same block", func(n *bondedV1EvidenceNode, _ *v1AdapterPathsBackend, r *BondedV1ReadinessRequest, activation *types.Receipt) {
			prior := n.receipts[r.Claim.TxHash]
			tx := n.transactions[prior.BlockHash][prior.TransactionIndex]
			claim := n.include(tx, activation.BlockNumber.Uint64(), types.ReceiptStatusSuccessful)
			n.events = []types.Log{*n.eventFor(claim, n.job.Marketplace, bondedClaimedEventV1, nil)}
		}, errBondedV1Claim, "claim must precede activation"},
		{"checkpoint changed after activation verification", func(_ *bondedV1EvidenceNode, b *v1AdapterPathsBackend, _ *BondedV1ReadinessRequest, _ *types.Receipt) {
			b.changedHeaderAt = 4
		}, errBondedDeploymentCanonicalV1, "confirmed block 40 changed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			n := newBondedV1EvidenceNode(t)
			ready := n.provisionalReadiness(v1AdapterPathsClaim(n))
			tx := n.sign(n.miner, 2, n.market.PackActivateBonded(n.job.JobID, ready.contractTuple(), ready.Signature))
			receipt := n.includeActivation(tx)
			n.checkpointRead = 0
			test.change(n, v1AdapterPathsWrap(n), &ready, receipt)
			result, err := n.VerifyActivation(t.Context(), ready, tx.Hash())
			require.ErrorIs(t, err, test.want)
			require.ErrorContains(t, err, test.message)
			require.NotContains(t, err.Error(), bondedV1TestPrivateError)
			require.Empty(t, result)
			require.Empty(t, n.sent)
		})
	}
}
