//go:build !tinygo && !windows

package sonic

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"math/big"
	"os"
	"syscall"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/stretchr/testify/require"
)

func TestBondedV1NonceBoundaryDebitedCandidateSurvivesCheckpointChange(t *testing.T) {
	f := newV1NonceTest(t)
	reader := f.node.bondedDeploymentTestReaderV1
	number := uint64(bondedV1TestConfirmed)
	originalHeader := reader.headers[number]
	reprice := f.inputs.reprice
	f.inputs.reprice = func(ctx context.Context, tx *types.Transaction, key *ecdsa.PrivateKey, cap *big.Int) (*types.Transaction, error) {
		changed := types.CopyHeader(originalHeader)
		changed.Time++
		reader.headers[number] = changed
		return reprice(ctx, tx, key, cap)
	}
	_, err := f.node.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
	require.ErrorIs(t, err, errBondedDeploymentCanonicalV1)
	require.Len(t, f.node.sent, 1, "the debit can persist without authorizing broadcast")
	f.assertDebit(t)
	state := f.state(t)
	require.Len(t, state.Candidates, 1)
	require.False(t, state.Candidates[0].Reserved)
	require.Empty(t, state.Candidates[0].AttemptHead)
	debit := readBondedV1SpendingTestFile(t, f.budget())

	reader.headers[number] = originalHeader
	f.inputs.reprice = func(context.Context, *types.Transaction, *ecdsa.PrivateKey, *big.Int) (*types.Transaction, error) {
		return nil, errors.New("unexpected second price quote")
	}
	restart := *f.node.BondedV1Adapter
	_, err = restart.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
	require.ErrorIs(t, err, errBondedV1Unconfirmed)
	require.Len(t, f.node.sent, 2)
	require.Equal(t, f.next.Hash(), f.node.sent[1].Hash())
	require.Equal(t, debit, readBondedV1SpendingTestFile(t, f.budget()))
}

func TestBondedV1NonceBoundaryCandidateWriteFailureDoesNotDebit(t *testing.T) {
	f := newV1NonceTest(t)
	before := readBondedV1SpendingTestFile(t, f.budget())
	reprice := f.inputs.reprice
	f.inputs.reprice = func(ctx context.Context, tx *types.Transaction, key *ecdsa.PrivateKey, cap *big.Int) (*types.Transaction, error) {
		require.NoError(t, os.Mkdir(f.sidecar(), 0700))
		return reprice(ctx, tx, key, cap)
	}
	_, err := f.node.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
	require.Error(t, err)
	require.NotErrorIs(t, err, errBondedV1Unconfirmed)
	require.Equal(t, before, readBondedV1SpendingTestFile(t, f.budget()))
	require.Len(t, f.node.sent, 1)
	require.FileExists(t, f.journal.activePath)

	require.NoError(t, os.Remove(f.sidecar()))
	f.inputs.reprice = reprice
	f.bump(t)
}

func TestBondedV1NonceBoundaryAbsentReplacementRetriesExactBytesAtNewHead(t *testing.T) {
	f := newV1NonceTest(t)
	f.bump(t)
	before := readBondedV1SpendingTestFile(t, f.budget())
	reader := f.node.bondedDeploymentTestReaderV1
	nextBlock := uint64(bondedV1TestConfirmed + 1)
	header := &types.Header{Number: new(big.Int).SetUint64(nextBlock), Time: uint64(bondedV1EvidenceTime) + 1}
	reader.headers[nextBlock], reader.checkpoint = header, header.Hash()
	reader.head++
	f.inputs.reprice = nil
	// Both sends in the fixture returned ambiguous errors, so the node's
	// mempool lookup still has no replacement. Advancing the checkpoint
	// permits only the same signed candidate to be sent again.
	_, err := f.node.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
	require.ErrorIs(t, err, errBondedV1Unconfirmed)
	require.Len(t, f.node.sent, 3)
	require.Equal(t, f.next.Hash(), f.node.sent[2].Hash())
	require.Equal(t, before, readBondedV1SpendingTestFile(t, f.budget()))
	state := f.state(t)
	require.Len(t, state.Candidates, 1)
	require.Equal(t, header.Hash(), state.Candidates[0].AttemptHead)
}

func TestBondedV1NonceBoundaryLegacyDebitBeforeLastNonce(t *testing.T) {
	f := newV1NonceTest(t)
	legacy, err := readSpendingBudget(f.budget())
	require.NoError(t, err)
	legacy.LastNonce = nil
	require.NoError(t, writeBondedV1Record(f.budget(), legacy))
	raw, err := f.next.MarshalBinary()
	require.NoError(t, err)
	require.NoError(t, writeBondedV1Record(f.sidecar(), bondedV1NonceState{
		Original: f.original.Hash(), Spending: f.journal.active.Spending,
		Candidates: []bondedV1NonceCandidate{{Signed: raw}},
	}))
	f.inputs.reprice = nil
	_, err = f.node.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
	require.ErrorIs(t, err, errBondedV1Unconfirmed)
	require.Len(t, f.node.sent, 2)
	require.Equal(t, f.next.Hash(), f.node.sent[1].Hash())
	f.assertDebit(t)
}

func TestBondedV1NonceBoundaryRejectsInconsistentReceipts(t *testing.T) {
	t.Run("two same-nonce receipts", func(t *testing.T) {
		f := newV1NonceTest(t)
		f.bump(t)
		f.node.include(f.original, bondedV1TestConfirmed, types.ReceiptStatusSuccessful)
		f.node.include(f.next, bondedV1TestConfirmed, types.ReceiptStatusSuccessful)
		outcome, err := f.node.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
		require.ErrorIs(t, err, errBondedV1Transaction)
		require.Empty(t, outcome.Winner)
		require.Equal(t, bondedV1NonceOutcome{}, f.state(t).Outcome)
		require.FileExists(t, f.journal.activePath)
		require.Len(t, f.node.sent, 2)
	})
	t.Run("invalid receipt status", func(t *testing.T) {
		f := newV1NonceTest(t)
		f.node.include(f.original, bondedV1TestConfirmed, 42)
		outcome, err := f.node.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
		require.ErrorIs(t, err, errBondedV1Transaction)
		require.Empty(t, outcome.Winner)
		require.NoFileExists(t, f.sidecar())
		require.Len(t, f.node.sent, 1)
	})
}

func TestBondedV1NonceBoundaryRefusalKeepsOriginalAuthority(t *testing.T) {
	t.Run("legacy pending writer", func(t *testing.T) {
		f := newV1NonceTest(t)
		require.NoError(t, os.WriteFile(f.path, []byte("legacy signer holds the nonce"), 0600))
		_, err := f.node.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
		require.ErrorContains(t, err, "legacy Sonic transaction still holds the nonce")
		require.NoFileExists(t, f.sidecar())
		require.Len(t, f.node.sent, 1)
	})
	t.Run("candidate exceeds saved cap", func(t *testing.T) {
		f := newV1NonceTest(t)
		before := readBondedV1SpendingTestFile(t, f.budget())
		f.node.client.cfg.MaximumGasWei = big.NewInt(99000)
		over := signBondedV1SpendingTestBump(t, f.node, f.original, f.original.Nonce(), f.original.Data(), 6)
		f.inputs.reprice = func(_ context.Context, _ *types.Transaction, _ *ecdsa.PrivateKey, cap *big.Int) (*types.Transaction, error) {
			require.Equal(t, big.NewInt(50000), cap)
			return over, nil
		}
		_, err := f.node.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
		require.ErrorContains(t, err, gasCapError)
		require.Equal(t, before, readBondedV1SpendingTestFile(t, f.budget()))
		require.Len(t, f.node.sent, 1)
		state := f.state(t)
		require.Len(t, state.Candidates, 1)
		require.False(t, state.Candidates[0].Reserved)
		require.FileExists(t, f.journal.activePath)
	})
	t.Run("anchored nonce read failure", func(t *testing.T) {
		f := newV1NonceTest(t)
		f.inputs.nonceAt = func(context.Context, common.Address, common.Hash) (uint64, error) {
			return 0, errors.New("private endpoint error")
		}
		_, err := f.node.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
		require.ErrorContains(t, err, "V1 confirmed signer nonce")
		require.NotContains(t, err.Error(), "private endpoint error")
		require.NoFileExists(t, f.sidecar())
		require.Len(t, f.node.sent, 1)
	})
}

func TestBondedV1NonceBoundaryExactSignerLockIsHeldDuringReprice(t *testing.T) {
	f := newV1NonceTest(t)
	anotherHandle, err := os.OpenFile(f.path+".lock", os.O_RDWR, 0)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, anotherHandle.Close()) })
	fd := int(anotherHandle.Fd())
	tryLock := func() error { return syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB) }

	require.NoError(t, tryLock(), "the independent handle can obtain the exact lock before the pass")
	require.NoError(t, syscall.Flock(fd, syscall.LOCK_UN))
	reprice := f.inputs.reprice
	f.inputs.reprice = func(ctx context.Context, tx *types.Transaction, key *ecdsa.PrivateKey, cap *big.Int) (*types.Transaction, error) {
		probeErr := tryLock()
		if probeErr == nil {
			require.NoError(t, syscall.Flock(fd, syscall.LOCK_UN))
		}
		require.ErrorIs(t, probeErr, syscall.EWOULDBLOCK, "repricing holds the exact signer .pending.lock")
		return reprice(ctx, tx, key, cap)
	}
	f.bump(t)
	require.NoError(t, tryLock(), "the same handle can obtain the lock after the pass")
	require.NoError(t, syscall.Flock(fd, syscall.LOCK_UN))
}
