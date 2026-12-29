// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package marketplace_test

import (
	"fmt"
	"math/big"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

func TestRankedRewardConservesBaseUnitsAndAccountsForCarry(t *testing.T) {
	terms := marketplace.RewardTerms{
		CommissionBasisPoints: 3500,
		MinimumPaidBaseUnits:  "32",
		MaximumBits:           256,
		PairSecondBasisPoints: 4500,
		TrioSecondBasisPoints: 3500,
		TrioThirdBasisPoints:  2500,
	}
	for ranks, want := range [][]int64{{65}, {36, 29}, {27, 22, 16}} {
		t.Run(fmt.Sprintf("%d ranks", ranks+1), func(t *testing.T) {
			gross := big.NewInt(100)
			quote, err := terms.Estimate(gross, ranks+1)
			require.NoError(t, err)
			require.Equal(t, int64(35), quote.Commission.Int64())
			require.Len(t, quote.Ranked, len(want))
			total := new(big.Int).Set(quote.Commission)
			for i, share := range quote.Ranked {
				require.Equal(t, want[i], share.Int64())
				total.Add(total, share)
			}
			require.Equal(t, gross, total)
			quote.Commission.SetInt64(0)
			quote.Ranked[0].SetInt64(0)
			require.Equal(t, int64(100), gross.Int64(), "quote cannot mutate the request")
		})
	}
	before, err := terms.Estimate(big.NewInt(99), 2)
	require.NoError(t, err)
	require.Equal(t, int64(29), before.Ranked[1].Int64())
	withCarry, err := terms.MinimumShare(big.NewInt(99), 2)
	require.NoError(t, err)
	require.Equal(t, int64(28), withCarry.Int64())
	free, err := terms.MinimumShare(big.NewInt(0), 3)
	require.NoError(t, err)
	require.Zero(t, free.Sign())
	_, err = terms.MinimumShare(big.NewInt(31), 2)
	require.ErrorIs(t, err, marketplace.ErrRewardAmount)

	feeFree := terms
	feeFree.CommissionBasisPoints = 0
	feeFree.PairSecondBasisPoints = 6500
	minimum, err := feeFree.MinimumShare(big.NewInt(100), 2)
	require.NoError(t, err)
	require.Equal(t, int64(35), minimum.Int64(), "the first rank can be the smaller one under another schedule")
}

func TestRankedRewardRefusesInvalidWidthsFloorsAndSchedules(t *testing.T) {
	valid := marketplace.RewardTerms{
		CommissionBasisPoints: 3500, MinimumPaidBaseUnits: "32", MaximumBits: 8,
		PairSecondBasisPoints: 4500, TrioSecondBasisPoints: 3500, TrioThirdBasisPoints: 2500,
	}
	for _, ranks := range []int{0, 4} {
		_, err := valid.Estimate(big.NewInt(32), ranks)
		require.ErrorIs(t, err, marketplace.ErrRewardRanks)
	}
	for _, gross := range []*big.Int{nil, big.NewInt(-1), big.NewInt(31), big.NewInt(256)} {
		_, err := valid.Estimate(gross, 3)
		require.ErrorIs(t, err, marketplace.ErrRewardAmount)
	}
	for _, change := range []struct {
		name  string
		apply func(*marketplace.RewardTerms)
	}{
		{"commission", func(t *marketplace.RewardTerms) { t.CommissionBasisPoints = 10001 }},
		{"pair share", func(t *marketplace.RewardTerms) { t.PairSecondBasisPoints = 10001 }},
		{"trio shares", func(t *marketplace.RewardTerms) { t.TrioSecondBasisPoints = 8000 }},
		{"minimum text", func(t *marketplace.RewardTerms) { t.MinimumPaidBaseUnits = "unpriced" }},
		{"minimum zero", func(t *marketplace.RewardTerms) { t.MinimumPaidBaseUnits = "0" }},
		{"noncanonical minimum", func(t *marketplace.RewardTerms) { t.MinimumPaidBaseUnits = "032" }},
		{"maximum width", func(t *marketplace.RewardTerms) { t.MaximumBits = 0 }},
	} {
		t.Run(change.name, func(t *testing.T) {
			terms := valid
			change.apply(&terms)
			_, err := terms.Estimate(big.NewInt(32), 2)
			require.ErrorIs(t, err, marketplace.ErrRewardTerms)
		})
	}
}

func TestMarketplaceCapacityUsesTheTighterBackingAndCopiesIt(t *testing.T) {
	for _, amounts := range [][2]int64{{11, 12}, {12, 11}} {
		capacity := marketplace.PoolCapacity{
			FrozenWei: big.NewInt(amounts[0]), BondedWei: big.NewInt(amounts[1]),
			ReservedWei: big.NewInt(9), NeedWei: big.NewInt(2),
		}
		backing := capacity.BackingWei()
		require.Equal(t, int64(11), backing.Int64())
		backing.SetInt64(0)
		require.Equal(t, int64(11), capacity.BackingWei().Int64(), "returned capacity must be a copy")
		require.True(t, capacity.IsAdmitted())
		format := func(amount *big.Int) string { return marketplace.FormatUnits(amount, 0, "LAB") }
		require.NoError(t, capacity.Check(format))
		capacity.NeedWei.Add(capacity.NeedWei, big.NewInt(1))
		require.False(t, capacity.IsAdmitted())
		require.ErrorContains(t, capacity.Check(format), "reserve 9 LAB of the 11 LAB")
	}
}
