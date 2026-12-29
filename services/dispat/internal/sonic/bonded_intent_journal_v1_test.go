//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package sonic

import (
	"math/big"
	"os"
	"path/filepath"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"
)

func checkBondedV1IntentJournalControls(t *testing.T) {
	wallet, err := crypto.ToECDSA(common.HexToHash("0x41").Bytes())
	require.NoError(t, err)
	wrongWallet, err := crypto.ToECDSA(common.HexToHash("0x42").Bytes())
	require.NoError(t, err)
	market := common.Address{1}
	chain := big.NewInt(2181)
	miner := crypto.PubkeyToAddress(wallet.PublicKey)
	key := bondedV1IntentKey{
		Job:   BondedV1JobRef{ChainID: chain.Uint64(), Genesis: common.Hash{2}, Version: 1, Marketplace: market, JobID: common.Hash{3}},
		Miner: miner, Generation: 7, Operation: bondedV1ActivateOperation,
	}
	send := bondedV1Send{key: key, input: []byte{4, 5, 6}, sourceClaim: common.Hash{4}}
	sign := func(t *testing.T, change func(*types.DynamicFeeTx), foreignSigner bool) *types.Transaction {
		t.Helper()
		value := &types.DynamicFeeTx{
			ChainID: new(big.Int).Set(chain), Nonce: 17, To: &market, Value: new(big.Int),
			Data: send.input, Gas: 80000, GasFeeCap: big.NewInt(3), GasTipCap: big.NewInt(1),
		}
		if change != nil {
			change(value)
		}
		signer := wallet
		if foreignSigner {
			signer = wrongWallet
		}
		signed, err := types.SignNewTx(signer, types.LatestSignerForChainID(value.ChainID), value)
		require.NoError(t, err)
		return signed
	}
	original := sign(t, nil, false)
	raw, err := original.MarshalBinary()
	require.NoError(t, err)
	active := bondedV1SignedIntent{Key: key, SourceClaim: send.sourceClaim, Signed: raw}
	mined := active
	mined.Receipt = &bondedV1ReceiptPosition{BlockHash: common.Hash{8}, BlockNumber: 40, TxIndex: 2, Status: types.ReceiptStatusSuccessful}

	t.Run("signed intent identity", func(t *testing.T) {
		exact := send
		exact.expectedTx = original.Hash()
		tx, err := exact.signed(active)
		require.NoError(t, err)
		require.Equal(t, original.Hash(), tx.Hash())
		require.Equal(t, big.NewInt(240000), bondedV1GasCeiling(tx))

		for _, tc := range []struct {
			name   string
			change func(*bondedV1Send, *bondedV1SignedIntent)
		}{
			{"mismatched transaction hash", func(s *bondedV1Send, _ *bondedV1SignedIntent) { s.expectedTx[0] ^= 1 }},
			{"mismatched proposal generation", func(_ *bondedV1Send, i *bondedV1SignedIntent) { i.Key.Generation++ }},
			{"mismatched action", func(_ *bondedV1Send, i *bondedV1SignedIntent) { i.Key.Operation = bondedV1ClaimOperation }},
			{"mismatched source claim", func(_ *bondedV1Send, i *bondedV1SignedIntent) { i.SourceClaim[0] ^= 1 }},
			{"malformed signed bytes", func(_ *bondedV1Send, i *bondedV1SignedIntent) { i.Signed = []byte{0xff} }},
		} {
			t.Run(tc.name, func(t *testing.T) {
				request, saved := exact, active
				tc.change(&request, &saved)
				_, err := request.signed(saved)
				require.ErrorIs(t, err, errBondedV1Transaction)
			})
		}
		for _, tc := range []struct {
			name          string
			change        func(*types.DynamicFeeTx)
			foreignSigner bool
		}{
			{name: "foreign chain", change: func(f *types.DynamicFeeTx) { f.ChainID.Add(f.ChainID, big.NewInt(1)) }},
			{name: "foreign marketplace", change: func(f *types.DynamicFeeTx) { f.To = &common.Address{6} }},
			{name: "creation transaction", change: func(f *types.DynamicFeeTx) { f.To = nil }},
			{name: "changed value", change: func(f *types.DynamicFeeTx) { f.Value.SetUint64(1) }},
			{name: "changed calldata", change: func(f *types.DynamicFeeTx) { f.Data = []byte{4, 5, 7} }},
			{name: "foreign signer", foreignSigner: true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				other := sign(t, tc.change, tc.foreignSigner)
				saved := active
				signed, err := other.MarshalBinary()
				require.NoError(t, err)
				saved.Signed = signed
				// Without a supplied receipt hash the saved signature and
				// transaction fields still have to match the request.
				_, err = send.signed(saved)
				require.ErrorIs(t, err, errBondedV1Transaction)
			})
		}
		unprotected, err := types.SignNewTx(wallet, types.HomesteadSigner{}, &types.LegacyTx{
			Nonce: original.Nonce(), To: &market, Value: new(big.Int), Gas: original.Gas(),
			GasPrice: original.GasFeeCap(), Data: send.input,
		})
		require.NoError(t, err)
		saved := active
		saved.Signed, err = unprotected.MarshalBinary()
		require.NoError(t, err)
		_, err = send.signed(saved)
		require.ErrorIs(t, err, errBondedV1Transaction)
	})

	t.Run("nonce guards and settled receipt", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "signer.pending")
		journal, err := readBondedV1IntentJournal(path, key)
		require.NoError(t, err)
		_, present, err := journal.intent(key)
		require.NoError(t, err)
		require.False(t, present)
		require.NoError(t, refuseLegacyPendingV1(path))
		require.NoError(t, refuseBondedV1Pending(path))

		require.NoError(t, os.WriteFile(path, raw, 0600))
		require.ErrorContains(t, refuseLegacyPendingV1(path), "legacy Sonic transaction still holds the nonce")
		require.NoError(t, refuseBondedV1Pending(path))
		require.NoError(t, os.Remove(path))
		require.NoError(t, writeBondedV1Record(journal.activePath, active))
		require.NoError(t, refuseLegacyPendingV1(path))
		require.ErrorContains(t, refuseBondedV1Pending(path), "Sonic V1 transaction still holds the nonce")
		journal, err = readBondedV1IntentJournal(path, key)
		require.NoError(t, err)
		current, present, err := journal.intent(key)
		require.NoError(t, err)
		require.True(t, present)
		require.Equal(t, active, current)

		newGeneration := key
		newGeneration.Generation++
		_, _, err = journal.intent(newGeneration)
		require.ErrorContains(t, err, "different V1 transaction still holds the nonce")
		require.NoError(t, writeBondedV1Record(journal.receiptPath, mined))
		journal, err = readBondedV1IntentJournal(path, key)
		require.NoError(t, err)
		current, present, err = journal.intent(key)
		require.NoError(t, err)
		require.True(t, present)
		require.Equal(t, mined, current)

		newActive := active
		newActive.Key = newGeneration
		require.NoError(t, writeBondedV1Record(journal.activePath, newActive))
		journal, err = readBondedV1IntentJournal(path, key)
		require.NoError(t, err)
		current, present, err = journal.intent(key)
		require.NoError(t, err)
		require.True(t, present)
		require.Equal(t, mined, current)
		require.ErrorIs(t, refuseBondedV1Pending(path), errBondedV1Transaction)

		other := active
		other.SourceClaim[0] ^= 1
		require.NoError(t, writeBondedV1Record(journal.activePath, other))
		journal, err = readBondedV1IntentJournal(path, key)
		require.NoError(t, err)
		_, _, err = journal.intent(key)
		require.ErrorContains(t, err, "active and settled V1 intents differ")

		other = active
		other.Signed = []byte{0x41}
		require.NoError(t, writeBondedV1Record(journal.activePath, other))
		journal, err = readBondedV1IntentJournal(path, key)
		require.NoError(t, err)
		_, _, err = journal.intent(key)
		require.ErrorContains(t, err, "active and settled V1 intents differ")
	})

	t.Run("malformed or nonprivate journal records", func(t *testing.T) {
		wrongJob := mined
		wrongJob.Key.Job.JobID[0] ^= 1
		emptyReceipt := mined
		emptyReceipt.Signed = nil
		for _, tc := range []struct {
			name    string
			file    string
			record  *bondedV1SignedIntent
			content string
			mode    os.FileMode
			want    string
		}{
			{name: "directory in place of active", file: "active", mode: os.ModeDir, want: "cannot read a private V1 journal record"},
			{name: "public active record", file: "active", content: "{}", mode: 0644, want: "cannot read a private V1 journal record"},
			{name: "malformed active JSON", file: "active", content: "{", mode: 0600, want: "invalid private V1 journal record"},
			{name: "malformed receipt JSON", file: "receipt", content: "{", mode: 0600, want: "invalid private V1 journal record"},
			{name: "active has no saved transaction", file: "active", record: &bondedV1SignedIntent{}, want: "malformed V1 intent journal"},
			{name: "active contains receipt metadata", file: "active", record: &mined, want: "malformed V1 intent journal"},
			{name: "receipt lacks position", file: "receipt", record: &active, want: "malformed V1 intent journal"},
			{name: "receipt lacks signed bytes", file: "receipt", record: &emptyReceipt, want: "malformed V1 intent journal"},
			{name: "receipt names another job", file: "receipt", record: &wrongJob, want: "malformed V1 intent journal"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "signer.pending")
				journal, err := readBondedV1IntentJournal(path, key)
				require.NoError(t, err)
				recordPath := journal.activePath
				if tc.file == "receipt" {
					recordPath = journal.receiptPath
				}
				switch {
				case tc.record != nil:
					require.NoError(t, writeBondedV1Record(recordPath, tc.record))
				case tc.mode == os.ModeDir:
					require.NoError(t, os.Mkdir(recordPath, 0700))
				default:
					require.NoError(t, os.WriteFile(recordPath, []byte(tc.content), tc.mode))
					require.NoError(t, os.Chmod(recordPath, tc.mode))
				}
				_, err = readBondedV1IntentJournal(path, key)
				require.ErrorIs(t, err, errBondedV1Transaction)
				require.ErrorContains(t, err, tc.want)
			})
		}
		path := filepath.Join(t.TempDir(), "absent", "signer.pending")
		require.Error(t, writeBondedV1Record(path, active))
		require.Error(t, writeBondedV1Record(path, make(chan string)))
	})
}
