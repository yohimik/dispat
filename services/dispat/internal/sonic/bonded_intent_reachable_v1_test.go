//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package sonic

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/stretchr/testify/require"
)

// Exercise the real bind transaction preparation without sending anything.
type bondedV1IntentCoverageRPC struct {
	refuseEstimate bool
	broadcasts     int
}

func (*bondedV1IntentCoverageRPC) GetBlockByNumber(string, bool) *types.Header {
	return &types.Header{Number: big.NewInt(41), Difficulty: big.NewInt(1)}
}

func (*bondedV1IntentCoverageRPC) GasPrice() *hexutil.Big { return (*hexutil.Big)(big.NewInt(2)) }

func (*bondedV1IntentCoverageRPC) GetCode(common.Address, string) hexutil.Bytes {
	return hexutil.Bytes{0x60}
}

func (*bondedV1IntentCoverageRPC) GetTransactionCount(common.Address, string) hexutil.Uint64 {
	return 8
}

func (r *bondedV1IntentCoverageRPC) EstimateGas(map[string]any) (hexutil.Uint64, error) {
	if r.refuseEstimate {
		return 0, errors.New("fixture estimate rejected")
	}
	return 41000, nil
}

func (r *bondedV1IntentCoverageRPC) SendRawTransaction(hexutil.Bytes) common.Hash {
	r.broadcasts++
	return common.Hash{}
}

type bondedV1IntentCoverageNode struct {
	*bondedV1EvidenceNode
	changeCheckpoint bool
	afterCall        func([]byte)
	afterLookup      func()
	afterInclusion   func(*types.Transaction)
}

func (n *bondedV1IntentCoverageNode) HeaderByNumber(ctx context.Context, number *big.Int) (*types.Header, error) {
	header, err := n.bondedV1EvidenceNode.HeaderByNumber(ctx, number)
	if err == nil && header != nil && n.changeCheckpoint && number.Uint64() == bondedV1TestConfirmed {
		header = types.CopyHeader(header)
		header.Time++
	}
	return header, err
}

func (n *bondedV1IntentCoverageNode) CallContractAtHash(ctx context.Context, call ethereum.CallMsg, block common.Hash) ([]byte, error) {
	output, err := n.bondedV1EvidenceNode.CallContractAtHash(ctx, call, block)
	if n.afterCall != nil {
		n.afterCall(call.Data)
	}
	return output, err
}

func (n *bondedV1IntentCoverageNode) TransactionByHash(ctx context.Context, hash common.Hash) (*types.Transaction, bool, error) {
	tx, pending, err := n.bondedV1EvidenceNode.TransactionByHash(ctx, hash)
	if n.afterLookup != nil {
		n.afterLookup()
	}
	return tx, pending, err
}

func (n *bondedV1IntentCoverageNode) TransactionInBlock(ctx context.Context, block common.Hash, index uint) (*types.Transaction, error) {
	tx, err := n.bondedV1EvidenceNode.TransactionInBlock(ctx, block, index)
	if n.afterInclusion != nil {
		n.afterInclusion(tx)
	}
	return tx, err
}

func newBondedV1IntentCoverageNode(t *testing.T) *bondedV1IntentCoverageNode {
	t.Helper()
	n := &bondedV1IntentCoverageNode{bondedV1EvidenceNode: newBondedV1EvidenceNode(t)}
	n.backend = n
	return n
}

func bondedV1IntentCoveragePaths(t *testing.T, n *bondedV1EvidenceNode, r BondedV1ClaimRequest) (string, bondedV1IntentJournal) {
	t.Helper()
	pending, err := n.client.journalPath(n.wallet.Hex() + ".pending")
	require.NoError(t, err)
	key := bondedV1IntentKey{r.Job, r.Miner, r.Generation, bondedV1ClaimOperation}
	journal, err := readBondedV1IntentJournal(pending, key)
	require.NoError(t, err)
	return pending, journal
}

func TestBondedV1IntentRefusesSigningAndCheckpointFaults(t *testing.T) {
	t.Run("actual transaction preparation and estimate refusal", func(t *testing.T) {
		n := newBondedV1EvidenceNode(t)
		service := &bondedV1IntentCoverageRPC{}
		server := rpc.NewServer()
		t.Cleanup(server.Stop)
		require.NoError(t, server.RegisterName("eth", service))
		n.client.rpc = ethclient.NewClient(rpc.DialInProc(server))
		t.Cleanup(n.client.rpc.Close)
		r := n.request(false)
		input := n.market.PackClaimBonded(r.Job.JobID, r.Proposal, false)
		tx, err := n.prepareTransaction(t.Context(), n.miner, input)
		require.NoError(t, err)
		require.Equal(t, input, tx.Data())
		require.Equal(t, r.Job.Marketplace, *tx.To())
		require.Equal(t, uint64(8), tx.Nonce())
		require.Equal(t, big.NewInt(82000), bondedV1GasCeiling(tx))
		sender, err := types.Sender(types.LatestSignerForChainID(n.approved.chainID), tx)
		require.NoError(t, err)
		require.Equal(t, r.Miner, sender)
		service.refuseEstimate = true
		n.prepare = n.prepareTransaction
		claim, err := n.Claim(t.Context(), r)
		require.ErrorIs(t, err, ErrRejectedEstimate)
		require.Zero(t, claim.Request.TxHash)
		require.Equal(t, 0, service.broadcasts)
		require.Empty(t, n.sent)
		_, journal := bondedV1IntentCoveragePaths(t, n, r)
		require.NoFileExists(t, journal.activePath)
	})

	t.Run("prepared signature for different calldata is refused", func(t *testing.T) {
		n := newBondedV1EvidenceNode(t)
		r := n.request(false)
		other := r.Proposal
		other[0] ^= 1
		original := n.prepare
		n.prepare = func(ctx context.Context, key *ecdsa.PrivateKey, _ []byte) (*types.Transaction, error) {
			return original(ctx, key, n.market.PackClaimBonded(r.Job.JobID, other, false))
		}
		claim, err := n.Claim(t.Context(), r)
		require.ErrorIs(t, err, errBondedV1Transaction)
		require.ErrorContains(t, err, "saved signed calldata or signer differs")
		require.Zero(t, claim.Request.TxHash)
		pending, journal := bondedV1IntentCoveragePaths(t, n, r)
		require.NoFileExists(t, journal.activePath)
		require.NoFileExists(t, bondedV1IntentCoverageBudget(pending, r.Job.JobID))
		require.Empty(t, n.sent)
	})

	t.Run("configured signer or private journal refuses before signing", func(t *testing.T) {
		for _, name := range []string{"missing signer", "signer changed", "uncreatable journal directory", "invalid nonce lock", "interrupted nonce lock", "corrupt signer binding", "corrupt active guard"} {
			t.Run(name, func(t *testing.T) {
				n := newBondedV1EvidenceNode(t)
				r := n.request(false)
				pending, journal := bondedV1IntentCoveragePaths(t, n, r)
				ctx := t.Context()
				var want string
				switch name {
				case "missing signer":
					t.Setenv(bondedV1EvidenceSignerEnv, "")
					want = invalidSignerError
				case "signer changed":
					_, unlock, err := n.lockSigner(ctx, n.jobData.Client)
					require.ErrorIs(t, err, errBondedV1Transaction)
					require.ErrorContains(t, err, "configured signer changed")
					require.Nil(t, unlock)
					return
				case "uncreatable journal directory":
					// The missing parent hides the overlong component on the initial read.
					const invalidComponentBytes = 512
					component := strings.Repeat("a", invalidComponentBytes)
					n.client.cfg.JournalDir = filepath.Join(n.client.cfg.JournalDir, "absent", component)
					want = component
				case "invalid nonce lock":
					require.NoError(t, os.Mkdir(pending+".lock", 0700))
					want = pending + ".lock"
				case "interrupted nonce lock":
					var cancel context.CancelFunc
					ctx, cancel = context.WithCancel(ctx)
					cancel()
					want = context.Canceled.Error()
				case "corrupt signer binding":
					require.NoError(t, os.WriteFile(pending+bondedV1SignerBindingSuffix, []byte("invalid binding"), recordFileMode))
					want = "invalid private V1 journal record"
				case "corrupt active guard":
					require.NoError(t, os.WriteFile(journal.activePath, []byte("invalid guard"), recordFileMode))
					want = "invalid private V1 journal record"
				}
				claim, err := n.Claim(ctx, r)
				require.ErrorContains(t, err, want)
				require.Zero(t, claim.Request.TxHash)
				require.Zero(t, n.signed)
				require.Empty(t, n.sent)
			})
		}
	})

	t.Run("admission read and checkpoint refuse before preparing", func(t *testing.T) {
		n := newBondedV1IntentCoverageNode(t)
		r := n.request(false)
		n.callsErr = "getJob"
		_, err := n.Claim(t.Context(), r)
		require.ErrorIs(t, err, errBondedDeploymentCanonicalV1)
		require.ErrorContains(t, err, "contract state")
		n.callsErr = ""
		lastRank := n.market.PackStakeFor(r.Job.JobID, big.NewInt(2))
		n.afterCall = func(data []byte) {
			if bytes.Equal(data, lastRank) {
				n.changeCheckpoint = true
			}
		}
		_, err = n.Claim(t.Context(), r)
		require.ErrorIs(t, err, errBondedDeploymentCanonicalV1)
		require.ErrorContains(t, err, "confirmed block 40 changed")
		require.Zero(t, n.signed)
		require.Empty(t, n.sent)
	})
}

func TestBondedV1IntentRetainsEvidenceAcrossJournalFaults(t *testing.T) {
	t.Run("recorded nonce does not authorize an unproved claim or activation", func(t *testing.T) {
		t.Run("claim receipt without matching history", func(t *testing.T) {
			n := newBondedV1EvidenceNode(t)
			r := n.request(false)
			pending, err := n.Claim(t.Context(), r)
			require.ErrorIs(t, err, errBondedV1Unconfirmed)
			n.reserveClaim(r, n.sent[0])
			n.events = nil
			claim, err := n.Claim(t.Context(), r)
			require.ErrorIs(t, err, errBondedV1Claim)
			require.Equal(t, pending.Request.TxHash, claim.Request.TxHash)
			require.Zero(t, claim.Deadline)
			_, journal := bondedV1IntentCoveragePaths(t, n, r)
			require.True(t, journal.hasReceipt)
			require.False(t, journal.hasActive)
			require.Len(t, n.sent, 1)
		})

		t.Run("activation receipt without Assigned", func(t *testing.T) {
			n := newBondedV1EvidenceNode(t)
			r := n.request(false)
			r = n.reserveClaim(r, n.sign(n.miner, 1, n.market.PackClaimBonded(n.job.JobID, r.Proposal, false)))
			n.signed = 1
			ready := n.provisionalReadiness(r)
			pending, err := n.Activate(t.Context(), ready)
			require.ErrorIs(t, err, errBondedV1Unconfirmed)
			receipt := n.includeActivation(n.sent[0])
			receipt.Logs = receipt.Logs[:1]
			proved, err := n.Activate(t.Context(), ready)
			require.ErrorIs(t, err, errBondedV1Transaction)
			require.ErrorContains(t, err, "matching V1 receipt event is missing")
			require.Equal(t, pending.TxHash, proved.TxHash)
			require.Zero(t, proved.Deadline)
			require.Len(t, n.sent, 1)
		})
	})

	t.Run("unconfirmed checkpoint failure retains the signed hash", func(t *testing.T) {
		n := newBondedV1EvidenceNode(t)
		r := n.request(false)
		pending, err := n.Claim(t.Context(), r)
		require.ErrorIs(t, err, errBondedV1Unconfirmed)
		n.failRead = "head"
		claim, err := n.Claim(t.Context(), r)
		require.ErrorIs(t, err, errBondedDeploymentCanonicalV1)
		require.ErrorContains(t, err, "head block")
		require.Equal(t, pending.Request.TxHash, claim.Request.TxHash)
		_, journal := bondedV1IntentCoveragePaths(t, n, r)
		require.True(t, journal.hasActive)
		require.False(t, journal.hasReceipt)
		require.Len(t, n.sent, 1)
	})

	t.Run("checkpoint changes immediately before broadcast", func(t *testing.T) {
		n := newBondedV1IntentCoverageNode(t)
		r := n.request(false)
		n.afterLookup = func() { n.changeCheckpoint = true }
		claim, err := n.Claim(t.Context(), r)
		require.ErrorIs(t, err, errBondedDeploymentCanonicalV1)
		require.ErrorContains(t, err, "confirmed block 40 changed")
		require.NotZero(t, claim.Request.TxHash)
		pending, journal := bondedV1IntentCoveragePaths(t, n.bondedV1EvidenceNode, r)
		require.True(t, journal.hasActive)
		require.NoFileExists(t, bondedV1IntentCoverageBudget(pending, r.Job.JobID))
		require.Empty(t, n.sent)
	})

	t.Run("cannot write the active guard before broadcasting", func(t *testing.T) {
		n := newBondedV1EvidenceNode(t)
		r := n.request(false)
		pending, journal := bondedV1IntentCoveragePaths(t, n, r)
		original := n.prepare
		n.prepare = func(ctx context.Context, key *ecdsa.PrivateKey, input []byte) (*types.Transaction, error) {
			tx, err := original(ctx, key, input)
			require.NoError(t, os.Mkdir(journal.activePath, 0700))
			return tx, err
		}
		claim, err := n.Claim(t.Context(), r)
		var failure *os.LinkError
		require.ErrorAs(t, err, &failure)
		require.Equal(t, journal.activePath, failure.New)
		require.Zero(t, claim.Request.TxHash)
		require.NoFileExists(t, bondedV1IntentCoverageBudget(pending, r.Job.JobID))
		require.Empty(t, n.sent)
	})

	t.Run("corrupt saved budget retains the original guard", checkBondedV1IntentCoverageBudgetFailure)
	t.Run("directory sync must succeed before broadcasting", checkBondedV1IntentCoverageDirectorySync)
	for _, fault := range []string{"reorg", "invalid receipt status", "archive write", "guard cleanup"} {
		t.Run(fault, func(t *testing.T) { checkBondedV1IntentCoverageReceiptFault(t, fault) })
	}
}

func bondedV1IntentCoverageBudget(pending string, job common.Hash) string {
	return pending + "." + crypto.Keccak256Hash([]byte(job.Hex())).Hex() + ".budget"
}

func checkBondedV1IntentCoverageBudgetFailure(t *testing.T) {
	n := newBondedV1EvidenceNode(t)
	r := n.request(false)
	n.broadcastErr = errors.New("fixture transport lost the response")
	claim, err := n.Claim(t.Context(), r)
	require.ErrorIs(t, err, errBondedV1Unconfirmed)
	pending, journal := bondedV1IntentCoveragePaths(t, n, r)
	budget := bondedV1IntentCoverageBudget(pending, r.Job.JobID)
	require.NoError(t, os.WriteFile(budget, []byte("corrupt expenditure"), recordFileMode))
	n.broadcastErr = nil
	retry, err := n.Claim(t.Context(), r)
	require.ErrorContains(t, err, invalidSpendingJournal)
	require.Equal(t, claim.Request.TxHash, retry.Request.TxHash)
	require.FileExists(t, journal.activePath)
	require.Len(t, n.sent, 1)
	require.Equal(t, 1, n.signed)
}

func checkBondedV1IntentCoverageDirectorySync(t *testing.T) {
	n := newBondedV1IntentCoverageNode(t)
	r := n.request(false)
	pending, journal := bondedV1IntentCoveragePaths(t, n.bondedV1EvidenceNode, r)
	dir := n.client.cfg.JournalDir
	t.Cleanup(func() { require.NoError(t, os.Chmod(dir, 0700)) })
	// The already-open journal can still create and rename the budget file.
	// A subsequent directory open for fsync must fail before any broadcast.
	var probeErr error
	n.afterLookup = func() {
		require.NoError(t, os.Chmod(dir, 0300))
		probe, err := os.Open(dir)
		probeErr = err
		if err == nil {
			require.NoError(t, probe.Close())
		}
	}
	claim, err := n.Claim(t.Context(), r)
	require.NotZero(t, claim.Request.TxHash)
	if probeErr == nil {
		// A privileged process can open this directory despite its mode.
		require.ErrorIs(t, err, errBondedV1Unconfirmed)
		require.Len(t, n.sent, 1)
	} else {
		require.ErrorIs(t, probeErr, os.ErrPermission)
		require.ErrorIs(t, err, os.ErrPermission)
		var failure *os.PathError
		require.ErrorAs(t, err, &failure)
		require.Equal(t, dir, failure.Path)
		require.Empty(t, n.sent)
	}
	require.NoError(t, os.Chmod(dir, 0700))
	n.afterLookup = nil
	require.FileExists(t, journal.activePath)
	budgetPath := bondedV1IntentCoverageBudget(pending, r.Job.JobID)
	before, err := os.ReadFile(budgetPath)
	require.NoError(t, err)
	retried, err := n.Claim(t.Context(), r)
	require.ErrorIs(t, err, errBondedV1Unconfirmed)
	require.Equal(t, claim.Request.TxHash, retried.Request.TxHash)
	require.Len(t, n.sent, 1)
	require.Equal(t, 1, n.signed)
	after, err := os.ReadFile(budgetPath)
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func checkBondedV1IntentCoverageReceiptFault(t *testing.T, fault string) {
	n := newBondedV1IntentCoverageNode(t)
	r := n.request(false)
	pending, err := n.Claim(t.Context(), r)
	require.ErrorIs(t, err, errBondedV1Unconfirmed)
	n.reserveClaim(r, n.sent[0])
	_, journal := bondedV1IntentCoveragePaths(t, n.bondedV1EvidenceNode, r)
	originalGuard, err := os.ReadFile(journal.activePath)
	require.NoError(t, err)
	guardBlocker := filepath.Join(journal.activePath, "cannot-remove-nonempty")
	receipt := n.receipts[pending.Request.TxHash]
	n.afterInclusion = func(tx *types.Transaction) {
		if tx == nil || tx.Hash() != pending.Request.TxHash {
			return
		}
		n.afterInclusion = nil
		switch fault {
		case "reorg":
			n.changeCheckpoint = true
		case "invalid receipt status":
			receipt.Status = 2
		case "archive write":
			require.NoError(t, os.Mkdir(journal.receiptPath, 0700))
		case "guard cleanup":
			require.NoError(t, os.Remove(journal.activePath))
			require.NoError(t, os.Mkdir(journal.activePath, 0700))
			require.NoError(t, os.WriteFile(guardBlocker, []byte("occupies directory"), recordFileMode))
		}
	}
	claim, err := n.Claim(t.Context(), r)
	require.Equal(t, pending.Request.TxHash, claim.Request.TxHash)
	require.Zero(t, claim.Deadline)
	require.Len(t, n.sent, 1)
	switch fault {
	case "reorg":
		require.ErrorIs(t, err, errBondedDeploymentCanonicalV1)
		require.ErrorContains(t, err, "confirmed block 40 changed")
		require.NoFileExists(t, journal.receiptPath)
		n.changeCheckpoint = false
	case "invalid receipt status":
		require.ErrorIs(t, err, errBondedV1Transaction)
		require.ErrorContains(t, err, "invalid receipt status")
		require.NoFileExists(t, journal.receiptPath)
		receipt.Status = types.ReceiptStatusSuccessful
	case "archive write":
		var failure *os.LinkError
		require.ErrorAs(t, err, &failure)
		require.Equal(t, journal.receiptPath, failure.New)
		require.NoError(t, os.Remove(journal.receiptPath))
	case "guard cleanup":
		var failure *os.PathError
		require.ErrorAs(t, err, &failure)
		require.Equal(t, journal.activePath, failure.Path)
		archived, ok, err := readBondedV1Record[bondedV1SignedIntent](journal.receiptPath)
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, journal.active.Signed, archived.Signed)
		require.Equal(t, receipt.BlockHash, archived.Receipt.BlockHash)
		require.NoError(t, os.Remove(guardBlocker))
		require.NoError(t, os.Remove(journal.activePath))
		require.NoError(t, os.WriteFile(journal.activePath, originalGuard, recordFileMode))
	}
	currentGuard, err := os.ReadFile(journal.activePath)
	require.NoError(t, err)
	require.Equal(t, originalGuard, currentGuard)
	reconciled, err := n.Claim(t.Context(), r)
	require.NoError(t, err)
	require.Equal(t, pending.Request.TxHash, reconciled.Request.TxHash)
	require.NotZero(t, reconciled.Deadline)
	require.FileExists(t, journal.receiptPath)
	require.NoFileExists(t, journal.activePath)
	require.Len(t, n.sent, 1)
	require.Equal(t, 1, n.signed)
}
