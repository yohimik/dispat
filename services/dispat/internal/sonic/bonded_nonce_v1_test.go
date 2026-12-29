//go:build !tinygo && !windows

package sonic

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/stretchr/testify/require"
)

type v1NonceTest struct {
	node     *bondedV1EvidenceNode
	send     bondedV1Send
	journal  bondedV1IntentJournal
	path     string
	original *types.Transaction
	next     *types.Transaction
	inputs   bondedV1NonceInputs
}

func newV1NonceTest(t *testing.T) v1NonceTest {
	t.Helper()
	n, _, journal, path := startBondedV1SpendingTest(t)
	original := n.sent[0]
	next := signBondedV1SpendingTestBump(t, n, original, original.Nonce(), original.Data(), 3)
	return v1NonceTest{
		node: n, journal: journal, path: path, original: original, next: next,
		send: bondedV1Send{key: journal.active.Key, input: original.Data(), expectedTx: original.Hash(),
			check: func(context.Context, bondedV1View) error { return nil }},
		inputs: bondedV1NonceInputs{
			nonceAt: func(_ context.Context, address common.Address, block common.Hash) (uint64, error) {
				require.Equal(t, n.wallet, address)
				require.Equal(t, n.bondedDeploymentTestReaderV1.checkpoint, block)
				return original.Nonce(), nil
			},
			reprice: func(context.Context, *types.Transaction, *ecdsa.PrivateKey, *big.Int) (*types.Transaction, error) {
				return next, nil
			},
		},
	}
}

func (f v1NonceTest) sidecar() string { return f.journal.receiptPath + ".nonce" }

func (f v1NonceTest) state(t *testing.T) bondedV1NonceState {
	t.Helper()
	state, present, err := readBondedV1Record[bondedV1NonceState](f.sidecar())
	require.NoError(t, err)
	require.True(t, present)
	require.Equal(t, f.original.Hash(), state.Original)
	return state
}

func (f v1NonceTest) budget() string {
	return budgetFilename(f.path, f.journal.active.Spending.Scope.Budget)
}

func (f v1NonceTest) assertDebit(t *testing.T) {
	t.Helper()
	current, err := readSpendingBudget(f.budget())
	require.NoError(t, err)
	require.Equal(t, f.next.Hash(), current.LastTransaction)
	require.Equal(t, f.original.Hash(), current.LastNonce.Anchor)
	require.Equal(t, f.original.Nonce(), current.LastNonce.Nonce)
	require.Equal(t, big.NewInt(30000), current.Gas)
	require.Zero(t, current.Reward.Sign())
}

func (f v1NonceTest) bump(t *testing.T) {
	t.Helper()
	_, err := f.node.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
	require.ErrorIs(t, err, errBondedV1Unconfirmed)
	require.Len(t, f.node.sent, 2)
	require.Equal(t, f.next.Hash(), f.node.sent[1].Hash())
	f.assertDebit(t)
	state := f.state(t)
	require.Len(t, state.Candidates, 1)
	require.True(t, state.Candidates[0].Reserved)
	require.Equal(t, f.node.bondedDeploymentTestReaderV1.checkpoint, state.Candidates[0].AttemptHead)
}

func TestBondedV1NonceRetainsCandidatesAndCanonicalWinner(t *testing.T) {
	for _, test := range []struct {
		name     string
		replaced bool
		status   uint64
	}{
		{name: "original still wins", status: types.ReceiptStatusSuccessful},
		{name: "replacement wins", replaced: true, status: types.ReceiptStatusSuccessful},
		{name: "replacement reverts", replaced: true, status: types.ReceiptStatusFailed},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newV1NonceTest(t)
			guard := readBondedV1SpendingTestFile(t, f.journal.activePath)
			f.bump(t)
			_, err := f.node.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
			require.ErrorIs(t, err, errBondedV1Unconfirmed)
			require.Len(t, f.node.sent, 2, "ambiguous send cannot repeat at the same observed checkpoint")

			tx := f.original
			if test.replaced {
				tx = f.next
			}
			receipt := f.node.include(tx, bondedV1TestConfirmed, test.status)
			restarted := *f.node.BondedV1Adapter
			outcome, err := restarted.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
			require.NoError(t, err)
			require.Equal(t, tx.Hash(), outcome.Winner)
			require.Equal(t, &bondedV1ReceiptPosition{receipt.BlockHash, receipt.BlockNumber.Uint64(),
				receipt.TransactionIndex, test.status}, outcome.Receipt)
			require.Equal(t, outcome, f.state(t).Outcome)
			require.Equal(t, guard, readBondedV1SpendingTestFile(t, f.journal.activePath))
			require.Len(t, f.node.sent, 2)
		})
	}
}

func TestBondedV1NonceRestartsAfterCandidateAndDebitWrites(t *testing.T) {
	for _, cut := range []string{"signed only", "budget charged", "promoted before send"} {
		t.Run(cut, func(t *testing.T) {
			f := newV1NonceTest(t)
			raw, err := f.next.MarshalBinary()
			require.NoError(t, err)
			staged := bondedV1NonceState{Original: f.original.Hash(), Spending: f.journal.active.Spending,
				Candidates: []bondedV1NonceCandidate{{Signed: raw}}}
			_, unlock, err := f.node.lockSigner(t.Context(), f.node.wallet)
			require.NoError(t, err)
			t.Cleanup(unlock)
			require.NoError(t, writeBondedV1Record(f.sidecar(), staged))
			if cut != "signed only" {
				require.NoError(t, f.node.client.reserveBondedV1Intent(f.path, f.send, f.journal.active, f.next))
				f.assertDebit(t)
			}
			if cut == "promoted before send" {
				staged.Candidates[0].Reserved = true
				require.NoError(t, writeBondedV1Record(f.sidecar(), staged))
			}
			unlock()
			f.inputs.reprice = func(context.Context, *types.Transaction, *ecdsa.PrivateKey, *big.Int) (*types.Transaction, error) {
				return nil, errors.New("already signed candidate must be recovered without a new quote")
			}
			restarted := *f.node.BondedV1Adapter
			_, err = restarted.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
			require.ErrorIs(t, err, errBondedV1Unconfirmed)
			require.Len(t, f.node.sent, 2)
			require.Equal(t, f.next.Hash(), f.node.sent[1].Hash())
			f.assertDebit(t)
			state := f.state(t)
			require.Len(t, state.Candidates, 1)
			require.True(t, state.Candidates[0].Reserved)
		})
	}
}

func TestBondedV1NonceDepthReorgAndUnknownPreserveGuard(t *testing.T) {
	t.Run("depth 63 blocks replacement and 64 admits proof", func(t *testing.T) {
		f := newV1NonceTest(t)
		number := uint64(bondedV1TestConfirmed + 1)
		receipt := f.node.include(f.original, number, types.ReceiptStatusSuccessful)
		_, err := f.node.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
		require.ErrorIs(t, err, errBondedV1ReceiptAhead)
		require.NoFileExists(t, f.sidecar())
		require.Len(t, f.node.sent, 1)
		f.node.bondedDeploymentTestReaderV1.head++
		f.node.bondedDeploymentTestReaderV1.checkpoint = receipt.BlockHash
		outcome, err := f.node.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
		require.NoError(t, err)
		require.Equal(t, f.original.Hash(), outcome.Winner)
		require.Equal(t, number, outcome.Receipt.BlockNumber)
		require.FileExists(t, f.journal.activePath)
	})
	t.Run("confirmed reorg retains recorded evidence", func(t *testing.T) {
		f := newV1NonceTest(t)
		number := uint64(bondedV1TestConfirmed)
		f.node.include(f.original, number, types.ReceiptStatusSuccessful)
		_, err := f.node.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
		require.NoError(t, err)
		before := readBondedV1SpendingTestFile(t, f.sidecar())
		changed := types.CopyHeader(f.node.headers[number])
		changed.Time++
		f.node.headers[number], f.node.bondedDeploymentTestReaderV1.checkpoint = changed, changed.Hash()
		_, err = f.node.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
		require.ErrorIs(t, err, errBondedDeploymentCanonicalV1)
		require.Equal(t, before, readBondedV1SpendingTestFile(t, f.sidecar()))
		require.FileExists(t, f.journal.activePath)
		require.Len(t, f.node.sent, 1)
	})
	t.Run("confirmed nonce advance without effect evidence records unknown", func(t *testing.T) {
		f := newV1NonceTest(t)
		f.inputs.nonceAt = func(_ context.Context, _ common.Address, anchor common.Hash) (uint64, error) {
			require.Equal(t, f.node.bondedDeploymentTestReaderV1.checkpoint, anchor)
			return f.original.Nonce() + 1, nil
		}
		outcome, err := f.node.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
		require.NoError(t, err)
		require.NotNil(t, outcome.UnknownAt)
		require.Equal(t, f.node.bondedDeploymentTestReaderV1.checkpoint, outcome.UnknownAt.BlockHash)
		require.Empty(t, outcome.Winner)
		require.Nil(t, outcome.Receipt)
		require.Equal(t, outcome, f.state(t).Outcome)
		require.FileExists(t, f.journal.activePath)
		require.Len(t, f.node.sent, 1)
	})
	t.Run("shallow original conflicts with a recorded replacement", func(t *testing.T) {
		f := newV1NonceTest(t)
		f.bump(t)
		f.node.include(f.next, bondedV1TestConfirmed, types.ReceiptStatusSuccessful)
		winner, err := f.node.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
		require.NoError(t, err)
		require.Equal(t, f.next.Hash(), winner.Winner)
		f.node.include(f.original, bondedV1TestConfirmed+1, types.ReceiptStatusSuccessful)
		again, err := f.node.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
		require.ErrorIs(t, err, errBondedV1ReceiptAhead)
		require.Empty(t, again.Winner)
		require.Equal(t, winner, f.state(t).Outcome)
		require.Len(t, f.node.sent, 2)
	})
}

func TestBondedV1NonceHistoryCannotChangeAuthorityOrForgeDebit(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*bondedV1NonceState)
	}{
		{name: "present empty state", mutate: func(state *bondedV1NonceState) { *state = bondedV1NonceState{} }},
		{name: "changed scope", mutate: func(state *bondedV1NonceState) {
			state.Spending.Scope.Budget[0] ^= 1
		}},
		{name: "changed cap", mutate: func(state *bondedV1NonceState) {
			state.Spending.Scope.GasWei, state.Spending.GasCap = big.NewInt(99000), big.NewInt(99000)
		}},
		{name: "fabricated unbudgeted flag", mutate: func(state *bondedV1NonceState) {
			state.Spending.Budgeted, state.Spending.Scope, state.Spending.GasCap = false, nil, nil
		}},
		{name: "conflicting outcome", mutate: func(state *bondedV1NonceState) {
			state.Outcome = bondedV1NonceOutcome{Winner: common.Hash{1}, Receipt: &bondedV1ReceiptPosition{},
				UnknownAt: &BondedV1Checkpoint{}}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newV1NonceTest(t)
			f.bump(t)
			state := f.state(t)
			test.mutate(&state)
			require.NoError(t, writeBondedV1Record(f.sidecar(), state))
			_, err := f.node.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
			require.Error(t, err)
			require.NotErrorIs(t, err, errBondedV1Unconfirmed)
			require.Len(t, f.node.sent, 2)
			f.assertDebit(t)
		})
	}
	t.Run("removed original scope can recover only its anchored exact candidate", func(t *testing.T) {
		f := newV1NonceTest(t)
		f.bump(t)
		original := f.journal.active
		spending := *original.Spending
		spending.Scope = nil
		original.Spending = &spending
		require.NoError(t, writeBondedV1Record(f.journal.activePath, original))
		_, err := f.node.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
		require.ErrorIs(t, err, errBondedV1Unconfirmed)
		require.Len(t, f.node.sent, 2)
		f.assertDebit(t)
	})
	t.Run("original marked unbudgeted despite an exact budget", func(t *testing.T) {
		f := newV1NonceTest(t)
		original := f.journal.active
		original.Spending = &bondedV1IntentSpending{Nonce: f.original.Nonce(), Gas: gasCeiling(f.original), Value: f.original.Value()}
		require.NoError(t, writeBondedV1Record(f.journal.activePath, original))
		_, err := f.node.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
		require.ErrorContains(t, err, invalidSpendingScope)
		require.Len(t, f.node.sent, 1)
		require.NoFileExists(t, f.sidecar())
	})
	t.Run("recorded unknown still requires observed nonce advance", func(t *testing.T) {
		f := newV1NonceTest(t)
		f.bump(t)
		state := f.state(t)
		number := uint64(bondedV1TestConfirmed)
		header := f.node.headers[number]
		state.Outcome.UnknownAt = &BondedV1Checkpoint{BlockNumber: number, BlockHash: header.Hash(), Timestamp: header.Time}
		require.NoError(t, writeBondedV1Record(f.sidecar(), state))
		_, err := f.node.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
		require.ErrorIs(t, err, errBondedV1Transaction)
		require.Len(t, f.node.sent, 2)
	})
	t.Run("charged debit has wrong anchor", func(t *testing.T) {
		f := newV1NonceTest(t)
		f.bump(t)
		charged, err := readSpendingBudget(f.budget())
		require.NoError(t, err)
		charged.LastNonce.Anchor = f.next.Hash()
		require.NoError(t, writeBondedV1Record(f.budget(), charged))
		_, err = f.node.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
		require.ErrorContains(t, err, invalidSpendingJournal)
		require.Len(t, f.node.sent, 2)
		require.FileExists(t, f.journal.activePath)
	})
}

func TestBondedV1NoncePassesUseExclusiveSignerLock(t *testing.T) {
	f := newV1NonceTest(t)
	entered, release := make(chan struct{}), make(chan struct{})
	originalReprice := f.inputs.reprice
	f.inputs.reprice = func(ctx context.Context, tx *types.Transaction, key *ecdsa.PrivateKey, cap *big.Int) (*types.Transaction, error) {
		close(entered)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-release:
			return originalReprice(ctx, tx, key, cap)
		}
	}
	done := make(chan error, 1)
	go func() {
		_, err := f.node.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
		done <- err
	}()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("first pass returned before signing: %v", err)
	case <-time.After(time.Second):
		t.Fatal("first pass did not reach signing")
	}
	competing, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	_, err := f.node.advanceBondedV1Nonce(competing, f.send, f.inputs)
	close(release)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.ErrorIs(t, <-done, errBondedV1Unconfirmed)
	require.Len(t, f.node.sent, 2)
	require.Equal(t, f.next.Hash(), f.node.sent[1].Hash())
}
