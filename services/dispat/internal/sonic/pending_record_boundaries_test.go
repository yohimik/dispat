//go:build !tinygo && !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package sonic

import (
	"bytes"
	"encoding/json"
	"math/big"
	"os"
	"path/filepath"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// The journal and accounting stages receive candidates that were already
// checked by the caller. These unsigned fixtures never leave those stages.
func journalBoundaryTransaction(nonce uint64, gasPrice, value int64, input byte) *types.Transaction {
	to := common.Address{0xf1}
	return types.NewTx(&types.LegacyTx{
		Nonce: nonce, GasPrice: big.NewInt(gasPrice), Gas: 60000,
		To: &to, Value: big.NewInt(value), Data: []byte{input},
	})
}

func writeJournalBoundaryValue(t *testing.T, path string, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, raw, 0600))
	return raw
}

func requireJournalBoundaryValue(t *testing.T, path string, want []byte) {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, want, data)
}

func TestReplacementJournalKeepsCurrentRecordUntilBothWritesFinish(t *testing.T) {
	for _, cut := range []string{"history path obstructed", "current path obstructed"} {
		t.Run(cut, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "writer.pending")
			old := journalBoundaryTransaction(8, 3, 0, 0x92)
			next := journalBoundaryTransaction(8, 5, 0, 0x92)
			record := &pendingRecord{path: path, current: journaledTransaction{path: path, tx: old}}
			before, err := old.MarshalBinary()
			require.NoError(t, err)
			replaced := path + replacedRecordMarker + old.Hash().Hex()
			blocked := replaced
			if cut == "current path obstructed" {
				blocked = path
			} else {
				require.NoError(t, os.WriteFile(path, before, 0600))
			}
			require.NoError(t, os.Mkdir(blocked, 0700))

			client := &Client{}
			require.Error(t, client.journalOver(record, next))
			require.Equal(t, old.Hash(), record.current.tx.Hash())
			require.Empty(t, record.replaced)
			if blocked == path {
				requireJournalBoundaryValue(t, replaced, before)
			} else {
				requireJournalBoundaryValue(t, path, before)
			}
			require.NoError(t, os.Remove(blocked))
			if blocked == path {
				require.NoError(t, os.WriteFile(path, before, 0600))
			}

			require.NoError(t, client.journalOver(record, next))
			require.Equal(t, next.Hash(), record.current.tx.Hash())
			require.Len(t, record.replaced, 1)
			require.Equal(t, old.Hash(), record.replaced[0].tx.Hash())
			after, err := next.MarshalBinary()
			require.NoError(t, err)
			requireJournalBoundaryValue(t, replaced, before)
			requireJournalBoundaryValue(t, path, after)
		})
	}
}

func TestPendingJournalRefusesInvalidBytesAndCleansOnlyUntrackedHistory(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "writer.pending")
	orphan := path + replacedRecordMarker + (common.Hash{0x53}).Hex()
	other := filepath.Join(root, "other.pending"+replacedRecordMarker+(common.Hash{0x53}).Hex())
	bad := []byte("incomplete journal payload")
	var logs bytes.Buffer
	client := &Client{chainID: big.NewInt(146), cfg: Config{Log: zerolog.New(&logs)}}

	require.NoError(t, os.WriteFile(path, bad, 0600))
	require.NoError(t, os.WriteFile(orphan, bad, 0600))
	require.NoError(t, os.WriteFile(other, bad, 0600))
	record, err := client.loadPending(path, common.Address{})
	require.ErrorContains(t, err, pendingJournalError)
	require.Nil(t, record)
	requireJournalBoundaryValue(t, path, bad)
	requireJournalBoundaryValue(t, orphan, bad)
	requireJournalBoundaryValue(t, other, bad)

	require.NoError(t, os.Remove(path))
	record, err = client.loadPending(path, common.Address{})
	require.NoError(t, err)
	require.Nil(t, record)
	require.NoFileExists(t, orphan)
	requireJournalBoundaryValue(t, other, bad)
	require.Contains(t, logs.String(), filepath.Base(orphan))
	require.Contains(t, logs.String(), orphanReplacedMessage)

	record, err = client.loadPending(filepath.Join(root, "missing", "writer.pending"), common.Address{})
	require.ErrorIs(t, err, os.ErrNotExist)
	require.Nil(t, record)
}

func TestPendingAccountingRefusesUnverifiedLegacyOwnership(t *testing.T) {
	for _, tc := range []struct {
		name    string
		prepare func(*pendingRecord, *expenditure, *types.Transaction)
		wantErr string
	}{
		{
			name: "two reservations for the same candidate", wantErr: ambiguousSpendingJournal,
		},
		{
			name: "matching nonce and anchor without the new bytes", wantErr: ambiguousSpendingJournal,
			prepare: func(r *pendingRecord, charge *expenditure, _ *types.Transaction) {
				charge.LastTransaction = common.Hash{0xb1}
				charge.LastNonce.Anchor = r.current.tx.Hash()
			},
		},
		{
			name: "charge below the candidate gas ceiling", wantErr: invalidSpendingJournal,
			prepare: func(_ *pendingRecord, charge *expenditure, tx *types.Transaction) {
				charge.Gas = new(big.Int).Sub(gasCeiling(tx), big.NewInt(1))
				charge.LastNonce = nil
			},
		},
		{
			name: "charge below the candidate value", wantErr: invalidSpendingJournal,
			prepare: func(_ *pendingRecord, charge *expenditure, tx *types.Transaction) {
				charge.Reward = new(big.Int).Sub(tx.Value(), big.NewInt(1))
				charge.LastNonce = nil
			},
		},
		{
			name: "another operation at the same nonce cannot claim this scope",
			prepare: func(r *pendingRecord, charge *expenditure, tx *types.Transaction) {
				other := journalBoundaryTransaction(tx.Nonce(), 1, 7, 0xf4)
				r.replaced = []journaledTransaction{{tx: other}}
				*charge = transactionCharge(other)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "writer.pending")
			tx := journalBoundaryTransaction(7, 2, 5, 0xf3)
			record := &pendingRecord{path: path, current: journaledTransaction{path: path, tx: tx}}
			charge := transactionCharge(tx)
			if tc.prepare != nil {
				tc.prepare(record, &charge, tx)
			}
			first := budgetFilename(path, common.Hash{0xa1})
			second := budgetFilename(path, common.Hash{0xa2})
			before := writeJournalBoundaryValue(t, first, charge)
			if tc.prepare == nil {
				writeJournalBoundaryValue(t, second, charge)
			}
			client := &Client{cfg: Config{MaximumGasWei: big.NewInt(240000), Log: zerolog.Nop()}}
			scope, err := client.pendingSpendingScope(record, tx)
			require.Nil(t, scope)
			if tc.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.wantErr)
			}
			requireJournalBoundaryValue(t, first, before)
			if tc.prepare == nil {
				requireJournalBoundaryValue(t, second, before)
			}
			require.NoFileExists(t, scopeFilePrefix(path)+tx.Hash().Hex())
		})
	}
}

func TestLegacyReservationIsPinnedBeforeItCanBeOverwritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "writer.pending")
	origin := common.Hash{0x81}
	old := journalBoundaryTransaction(13, 4, 9, 0xa3)
	record := &pendingRecord{path: path, current: journaledTransaction{path: path, tx: old}}
	limit := big.NewInt(400000)
	client := &Client{cfg: Config{MaximumGasWei: limit, Log: zerolog.Nop()}}
	existing := budgetFilename(path, origin)
	before := writeJournalBoundaryValue(t, existing, transactionCharge(old))
	scope := &spendingScope{Budget: origin, GasWei: limit, RewardWei: big.NewInt(20)}

	require.NoError(t, client.preserveLegacySpendingScope(record, scope))
	requireJournalBoundaryValue(t, existing, before)
	got, err := readSpendingScope(path, old.Hash())
	require.NoError(t, err)
	require.Equal(t, &spendingScope{Transaction: old.Hash(), Budget: origin, GasWei: limit, RewardWei: old.Value()}, got)

	newOperation := journalBoundaryTransaction(old.Nonce(), 5, 10, 0xa4)
	writeJournalBoundaryValue(t, existing, transactionCharge(newOperation))
	restarted := &Client{cfg: client.cfg}
	retained, err := restarted.existingSpendingScope(record, old, scope)
	require.NoError(t, err)
	require.Equal(t, got, retained)
	other := &spendingScope{Budget: common.Hash{0x82}, GasWei: limit}
	unknown, err := restarted.existingSpendingScope(record, old, other)
	require.ErrorContains(t, err, ambiguousSpendingJournal)
	require.Nil(t, unknown)
}
