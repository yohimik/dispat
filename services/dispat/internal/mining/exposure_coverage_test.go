//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"errors"
	"math/big"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
)

type interruptedExposure struct {
	Chainx
	loadErr, saveErr, heldErr error
	entries                   []exposureEntry
}

const exposureTestHead = 47

func (j *interruptedExposure) head(context.Context) (uint64, error)              { return exposureTestHead, nil }
func (j *interruptedExposure) blockTime(context.Context, uint64) (uint64, error) { return 0, nil }
func (j *interruptedExposure) BondedRecords(context.Context) (map[string]bondedRecord, error) {
	return nil, j.heldErr
}
func (j *interruptedExposure) exposureEntries(context.Context) ([]exposureEntry, error) {
	return j.entries, j.loadErr
}
func (j *interruptedExposure) saveExposure(_ context.Context, entries []exposureEntry) error {
	if j.saveErr != nil {
		return j.saveErr
	}
	j.entries = entries
	return nil
}

func TestJournalFailuresPreservePendingExposureUntilOneSuccessfulCommit(t *testing.T) {
	const (
		job              = "new"
		previous         = "old"
		client           = "client"
		failure          = "journal unavailable"
		amount           = 17
		n                = 1
		invalid          = "invalid"
		badMultiple      = -1
		clientWallet     = "0x00000000000000000000000000000000000000c1"
		jurorBond        = "100 S"
		rewardParseError = "expected a nonnegative amount in S with at most 18 fractional digits"
	)
	ctx := t.Context()
	fail := errors.New(failure)
	ledger := newExposureLedger(bondedCaps{exposureMultiple: defaultClientExposureMultiple}, zerolog.Nop())
	j := &interruptedExposure{heldErr: fail}
	_, err := ledger.current(ctx, j)
	require.ErrorIs(t, err, fail)
	j.heldErr = nil
	j.entries = []exposureEntry{{Job: previous, Client: client, Reward: big.NewInt(amount)}}
	j.saveErr = fail
	_, err = ledger.current(ctx, j)
	require.ErrorIs(t, err, fail)
	require.Len(t, j.entries, n)
	require.Equal(t, previous, j.entries[0].Job)
	j.entries = nil
	bond, err := models.ParseSonicAmount(jurorBond)
	require.NoError(t, err)
	invalidOffer := Offer{Reward: invalid, ClientWallet: clientWallet, DependableJurorBondWei: bond}
	require.EqualError(t, ledger.admit(ctx, &interruptedExposure{}, job, invalidOffer), rewardParseError)
	require.Empty(t, ledger.pending)
	cfg := &models.MinerConfig{Economics: &models.MinerEconomics{ClientExposureMultiple: badMultiple}}
	require.EqualError(t, checkBondedCaps(cfg, Offer{}, big.NewInt(amount)), clientExposureMultipleError)
	entry := exposureEntry{Job: job, Client: client, Reward: big.NewInt(amount)}
	ledger.pending[job] = entry
	j.loadErr = fail
	require.ErrorIs(t, ledger.commit(ctx, j, job), fail)
	require.Equal(t, entry, ledger.pending[job])
	j.loadErr = nil
	require.ErrorIs(t, ledger.commit(ctx, j, job), fail)
	require.Equal(t, entry, ledger.pending[job])
	require.Empty(t, j.entries)
	j.saveErr = nil
	require.NoError(t, ledger.commit(ctx, j, job))
	require.Empty(t, ledger.pending)
	entry.Block = exposureTestHead
	require.Equal(t, []exposureEntry{entry}, j.entries)
	require.EqualError(t, ledger.commit(ctx, j, job), unknownExposureError)
	require.Len(t, j.entries, n)
}
