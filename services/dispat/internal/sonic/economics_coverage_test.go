// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package sonic

import (
	"math/big"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBondedQuoteRoundsEachRankAndLimitsSilentChargesToTheLock(t *testing.T) {
	const (
		pair        = 2
		trio        = 3
		single      = 1
		four        = 4
		double      = 2
		triple      = 3
		large       = 4_000_000_000_000_000_000
		small       = 10_003
		firstLock   = 2_860_000_000_000_000_000
		secondLock  = 2_340_000_000_000_000_000
		firstCharge = 2_000_000_000_000_000_000
		top         = 7800
		middle      = 6825
		bottom      = 4875
	)
	gross := big.NewInt(large)
	q, err := EstimateBonded(gross, pair, double)
	require.NoError(t, err)
	require.Equal(t, []*big.Int{big.NewInt(firstLock), big.NewInt(secondLock)}, q.LockWei)
	require.Equal(t, []*big.Int{big.NewInt(firstCharge), big.NewInt(secondLock)}, q.SilentChargeWei)
	require.Equal(t, big.NewInt(large), gross)
	// On a tiny job the minimum juror fee alone exceeds all three locks.
	q, err = EstimateBonded(big.NewInt(small), trio, triple)
	require.NoError(t, err)
	locks := []*big.Int{big.NewInt(top), big.NewInt(middle), big.NewInt(bottom)}
	require.Equal(t, locks, q.LockWei)
	require.Equal(t, locks, q.SilentChargeWei)
	for _, n := range []int{single, four} {
		invalid, err := EstimateBonded(gross, n, double)
		require.EqualError(t, err, bondedEstimateError)
		require.Empty(t, invalid)
	}
	for _, amount := range []*big.Int{nil, new(big.Int), new(big.Int).Neg(gross)} {
		_, err := EstimateBonded(amount, pair, double)
		require.EqualError(t, err, bondedEstimateError)
	}
}
