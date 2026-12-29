//go:build !tinygo && !windows

package sonic

import (
	"context"
	"crypto/ecdsa"
	"fmt"
	"math/big"
	"os"
	"syscall"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type v1SignerRereadGate struct {
	*bondedV1EvidenceNode
	waitHash common.Hash
	entered  chan struct{}
	release  chan struct{}
}

func (n *v1SignerRereadGate) SendTransaction(ctx context.Context, tx *types.Transaction) error {
	if tx.Hash() == n.waitHash {
		select {
		case n.entered <- struct{}{}:
		case <-ctx.Done():
			return ctx.Err()
		}
		select {
		case <-n.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return n.bondedV1EvidenceNode.SendTransaction(ctx, tx)
}

func restartBondedV1RereadClient(n *bondedV1EvidenceNode) BondedV1Adapter {
	client := &Client{cfg: n.client.cfg, chainID: n.client.chainID, market: n.client.market}
	adapter := *n.BondedV1Adapter
	adapter.client = client
	return adapter
}

func advanceBondedV1RereadHead(n *bondedV1EvidenceNode) common.Hash {
	reader := n.bondedDeploymentTestReaderV1
	number := bondedV1ConfirmedBlock(reader.head + 1)
	header := types.CopyHeader(reader.headers[number-1])
	header.Number = new(big.Int).SetUint64(number)
	reader.head++
	reader.checkpoint = header.Hash()
	reader.headers[number] = header
	return reader.checkpoint
}

func TestBondedV1SignerRereadsAfterMixedWriterPromotion(t *testing.T) {
	for run := 1; run <= 3; run++ {
		for _, order := range []struct {
			name    string
			first   string
			promote bool
		}{
			{name: "baseline exact original replays"},
			{name: "companion holds lock first", first: "companion", promote: true},
			{name: "old V1 writer holds lock first", first: "old", promote: true},
		} {
			t.Run(fmt.Sprintf("%s/trial-%d", order.name, run), func(t *testing.T) {
				n, request, journal, path := startBondedV1SpendingTest(t)
				original := n.sent[0]
				request.TxHash = original.Hash()
				send := bondedV1Send{key: journal.active.Key, input: original.Data(), expectedTx: original.Hash(),
					check: func(context.Context, bondedV1View) error { return nil }}
				next := signBondedV1SpendingTestBump(t, n, original, original.Nonce(), original.Data(), 3)
				inputs := bondedV1NonceInputs{
					nonceAt: func(context.Context, common.Address, common.Hash) (uint64, error) {
						return original.Nonce(), nil
					},
					reprice: func(context.Context, *types.Transaction, *ecdsa.PrivateKey, *big.Int) (*types.Transaction, error) {
						return next, nil
					},
				}
				n.broadcastErr = nil
				old := func(ctx context.Context) error {
					_, err := n.Claim(ctx, request)
					return err
				}
				companion := func(ctx context.Context) error {
					_, err := n.advanceBondedV1Nonce(ctx, send, inputs)
					return err
				}
				require.FileExists(t, journal.activePath)
				if !order.promote {
					require.ErrorIs(t, old(t.Context()), errBondedV1Unconfirmed)
					require.Len(t, n.sent, 2)
					require.Equal(t, original.Hash(), n.sent[1].Hash())
					require.NoFileExists(t, journal.receiptPath+".nonce")
					return
				}

				gate := &v1SignerRereadGate{bondedV1EvidenceNode: n, entered: make(chan struct{}, 1),
					release: make(chan struct{})}
				n.backend = gate
				first := companion
				gate.waitHash = next.Hash()
				if order.first == "old" {
					first = old
					gate.waitHash = original.Hash()
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				done := make(chan error, 1)
				go func() { done <- first(ctx) }()
				select {
				case <-gate.entered:
				case err := <-done:
					t.Fatalf("first writer returned before the broadcast gate: %v", err)
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
				probe, err := os.OpenFile(path+".lock", os.O_RDWR, 0)
				require.NoError(t, err)
				defer probe.Close()
				fd := int(probe.Fd())
				require.ErrorIs(t, syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB), syscall.EWOULDBLOCK,
					"the first writer holds the signer lock while broadcasting")
				close(gate.release)
				require.ErrorIs(t, <-done, errBondedV1Unconfirmed)
				require.NoError(t, syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB))
				require.NoError(t, syscall.Flock(fd, syscall.LOCK_UN))

				if order.first == "old" {
					require.Len(t, n.sent, 2)
					delete(n.known, original.Hash()) // model another drop before the independent B pass
					require.ErrorIs(t, companion(t.Context()), errBondedV1Unconfirmed)
				}
				require.Equal(t, next.Hash(), n.sent[len(n.sent)-1].Hash())
				var state bondedV1NonceState
				state, exists, err := readBondedV1Record[bondedV1NonceState](journal.receiptPath + ".nonce")
				require.NoError(t, err)
				require.True(t, exists)
				require.Len(t, state.Candidates, 1)
				require.True(t, state.Candidates[0].Reserved)
				charged, err := readSpendingBudget(budgetFilename(path, bondedV1SpendingTestScope(request.Job.JobID)))
				require.NoError(t, err)
				require.Equal(t, next.Hash(), charged.LastTransaction)
				require.Equal(t, original.Hash(), charged.LastNonce.Anchor)

				before := len(n.sent)
				restarted := restartBondedV1RereadClient(n)
				budgetPath := budgetFilename(path, bondedV1SpendingTestScope(request.Job.JobID))
				budget := readBondedV1SpendingTestFile(t, budgetPath)
				delete(n.known, next.Hash())
				result, err := restarted.Claim(WithBudget(t.Context(), "later wake", big.NewInt(1)), request)
				require.ErrorIs(t, err, errBondedV1Unconfirmed)
				assert.Equal(t, next.Hash(), result.Request.TxHash, "the caller receives the current hash with the ordinary pending result")
				assert.Len(t, n.sent, before, "the old exact-A writer must not rebroadcast after B was promoted")
				assert.Equal(t, budget, readBondedV1SpendingTestFile(t, budgetPath))
				require.NoFileExists(t, budgetFilename(path, crypto.Keccak256Hash([]byte("later wake"))))
			})
		}
	}
}

func TestBondedV1SignerRereadsMissingCurrentCandidateAtLaterHead(t *testing.T) {
	for _, handle := range []string{"original", "current"} {
		t.Run(handle, func(t *testing.T) {
			f := newV1NonceTest(t)
			f.bump(t)
			before := readBondedV1SpendingTestFile(t, f.budget())
			head := advanceBondedV1RereadHead(f.node)

			restarted := restartBondedV1RereadClient(f.node)
			send := f.send
			if handle == "current" {
				send.expectedTx = f.next.Hash()
			}
			_, hash, err := restarted.sendIntent(WithBudget(t.Context(), "later wake", big.NewInt(1)), send)
			require.ErrorIs(t, err, errBondedV1Unconfirmed)
			require.Equal(t, f.next.Hash(), hash)
			require.Len(t, f.node.sent, 3)
			require.Equal(t, f.next.Hash(), f.node.sent[2].Hash())
			require.Equal(t, before, readBondedV1SpendingTestFile(t, f.budget()))
			f.assertDebit(t)
			require.NoFileExists(t, budgetFilename(f.path, crypto.Keccak256Hash([]byte("later wake"))))
			require.Equal(t, head, f.state(t).Candidates[0].AttemptHead)

			_, err = restarted.advanceBondedV1Nonce(t.Context(), send, f.inputs)
			require.ErrorIs(t, err, errBondedV1Unconfirmed)
			require.Len(t, f.node.sent, 3)
		})
	}
}

func TestBondedV1SignerRereadsThroughSecondReplacement(t *testing.T) {
	f := newV1NonceTest(t)
	f.bump(t)
	advanceBondedV1RereadHead(f.node)
	latest := signBondedV1SpendingTestBump(t, f.node, f.next, f.next.Nonce(), f.next.Data(), 4)
	f.inputs.reprice = func(_ context.Context, predecessor *types.Transaction, _ *ecdsa.PrivateKey, cap *big.Int) (*types.Transaction, error) {
		require.Equal(t, f.next.Hash(), predecessor.Hash())
		require.Equal(t, big.NewInt(50000), cap)
		return latest, nil
	}
	send := f.send
	send.expectedTx = f.next.Hash()
	restarted := restartBondedV1RereadClient(f.node)
	_, err := restarted.advanceBondedV1Nonce(t.Context(), send, f.inputs)
	require.ErrorIs(t, err, errBondedV1Unconfirmed)
	require.Len(t, f.node.sent, 3)
	require.Equal(t, latest.Hash(), f.node.sent[2].Hash())
	require.Len(t, f.state(t).Candidates, 2)
	charged, err := readSpendingBudget(f.budget())
	require.NoError(t, err)
	require.Equal(t, latest.Hash(), charged.LastTransaction)
	require.Equal(t, f.original.Hash(), charged.LastNonce.Anchor)
	require.Equal(t, f.original.Nonce(), charged.LastNonce.Nonce)
	require.Equal(t, big.NewInt(40000), charged.Gas)

	advanceBondedV1RereadHead(f.node)
	restarted = restartBondedV1RereadClient(f.node)
	before := readBondedV1SpendingTestFile(t, f.budget())
	wake := WithBudget(t.Context(), "later wake", big.NewInt(1))
	_, current, err := restarted.sendIntent(wake, send)
	require.ErrorIs(t, err, errBondedV1Unconfirmed)
	require.Equal(t, latest.Hash(), current)
	require.Len(t, f.node.sent, 4)
	require.Equal(t, latest.Hash(), f.node.sent[3].Hash())
	require.Equal(t, before, readBondedV1SpendingTestFile(t, f.budget()))
	require.NoFileExists(t, budgetFilename(f.path, crypto.Keccak256Hash([]byte("later wake"))))
}

func TestBondedV1SignerRereadsRecordedNonceOutcome(t *testing.T) {
	for _, outcome := range []struct {
		name     string
		replaced bool
		unknown  bool
		status   uint64
	}{
		{name: "original winner", status: types.ReceiptStatusSuccessful},
		{name: "replacement winner", replaced: true, status: types.ReceiptStatusSuccessful},
		{name: "replacement reverts", replaced: true, status: types.ReceiptStatusFailed},
		{name: "confirmed nonce with unknown winner", replaced: true, unknown: true},
	} {
		t.Run(outcome.name, func(t *testing.T) {
			f := newV1NonceTest(t)
			f.bump(t)
			winner := f.original
			if outcome.replaced {
				winner = f.next
			}
			if outcome.unknown {
				f.inputs.nonceAt = func(context.Context, common.Address, common.Hash) (uint64, error) {
					return f.original.Nonce() + 1, nil
				}
			} else {
				f.node.include(winner, bondedV1TestConfirmed, outcome.status)
			}
			_, err := f.node.advanceBondedV1Nonce(t.Context(), f.send, f.inputs)
			require.NoError(t, err)
			guard := readBondedV1SpendingTestFile(t, f.journal.activePath)
			history := readBondedV1SpendingTestFile(t, f.sidecar())
			budget := readBondedV1SpendingTestFile(t, f.budget())

			restarted := restartBondedV1RereadClient(f.node)
			_, hash, err := restarted.sendIntent(t.Context(), f.send)
			switch {
			case outcome.unknown:
				require.ErrorIs(t, err, errBondedV1Unconfirmed)
			case outcome.status == types.ReceiptStatusFailed:
				require.ErrorContains(t, err, winner.Hash().Hex()+" reverted")
				require.ErrorIs(t, err, errBondedV1Transaction)
			default:
				require.NoError(t, err)
			}
			require.Equal(t, winner.Hash(), hash)
			require.Len(t, f.node.sent, 2)
			require.Equal(t, guard, readBondedV1SpendingTestFile(t, f.journal.activePath))
			require.Equal(t, history, readBondedV1SpendingTestFile(t, f.sidecar()))
			require.Equal(t, budget, readBondedV1SpendingTestFile(t, f.budget()))
		})
	}
}

func TestBondedV1SignerRereadsAndRecordsCurrentReceipt(t *testing.T) {
	for _, status := range []uint64{types.ReceiptStatusSuccessful, types.ReceiptStatusFailed} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			f := newV1NonceTest(t)
			f.bump(t)
			receipt := f.node.include(f.next, bondedV1TestConfirmed, status)
			restarted := restartBondedV1RereadClient(f.node)
			_, hash, err := restarted.sendIntent(t.Context(), f.send)
			if status == types.ReceiptStatusFailed {
				require.ErrorIs(t, err, errBondedV1Transaction)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, f.next.Hash(), hash)
			outcome := f.state(t).Outcome
			require.Equal(t, hash, outcome.Winner)
			require.Equal(t, &bondedV1ReceiptPosition{receipt.BlockHash, receipt.BlockNumber.Uint64(),
				receipt.TransactionIndex, status}, outcome.Receipt)

			delete(f.node.receipts, hash)
			delete(f.node.known, hash)
			advanceBondedV1RereadHead(f.node)

			_, hash, err = restarted.sendIntent(t.Context(), f.send)
			require.ErrorIs(t, err, errBondedV1Unconfirmed)
			require.Equal(t, f.next.Hash(), hash)
			require.Equal(t, outcome, f.state(t).Outcome)
			require.Len(t, f.node.sent, 2)
			require.FileExists(t, f.journal.activePath)
		})
	}
}
