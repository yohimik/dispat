// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package marketplace_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

func TestAmountArithmeticIsExactAndValueSemantic(t *testing.T) {
	asset := assetOnFixture()
	const large = "99999999999999999999999999999999999999999999999999"
	a := amount(t, asset, large)
	one := amount(t, asset, "1")
	sum, err := a.Add(one)
	require.NoError(t, err)
	require.Equal(t, "100000000000000000000000000000000000000000000000000", sum.BaseUnits())
	require.Equal(t, asset, sum.Asset())
	require.Equal(t, large, a.BaseUnits())
	difference, err := sum.Subtract(one)
	require.NoError(t, err)
	require.Equal(t, a, difference)
	zero, err := a.Subtract(a)
	require.NoError(t, err)
	require.Equal(t, amount(t, asset, "0"), zero)
	greater, err := sum.Compare(a)
	require.NoError(t, err)
	require.Positive(t, greater)
	equal, err := a.Compare(difference)
	require.NoError(t, err)
	require.Zero(t, equal)
	smaller, err := zero.Compare(a)
	require.NoError(t, err)
	require.Negative(t, smaller)
}

func TestAmountRejectsInvalidUnitsAndAssetIdentity(t *testing.T) {
	asset := assetOnFixture()
	for _, units := range []string{"", " ", "+1", "-0", "-1", "00", "1.2", "0x1", "1e2", " 1", "１"} {
		t.Run(units, func(t *testing.T) {
			_, err := marketplace.NewAmount(asset, units)
			require.ErrorContains(t, err, "canonical unsigned base units")
		})
	}
	for _, invalid := range []marketplace.AssetRef{
		{},
		{Network: marketplace.NetworkRef{Token: "fixture"}, Token: "coins"},
		{Network: marketplace.NetworkRef{Backend: "memory"}, Token: "coins"},
		{Network: asset.Network},
	} {
		_, err := marketplace.NewAmount(invalid, "1")
		require.ErrorContains(t, err, "requires a network asset")
	}
}

func TestAmountRefusesCrossAssetArithmeticAndUnderflow(t *testing.T) {
	asset := assetOnFixture()
	one := amount(t, asset, "1")
	anotherAsset := asset
	anotherAsset.Token = "gas credits"
	anotherNetwork := asset
	anotherNetwork.Network.Token = "another ledger"
	for _, other := range []marketplace.Amount{amount(t, anotherAsset, "1"), amount(t, anotherNetwork, "1")} {
		_, err := one.Add(other)
		require.ErrorContains(t, err, "same asset")
		_, err = one.Subtract(other)
		require.ErrorContains(t, err, "same asset")
		_, err = one.Compare(other)
		require.ErrorContains(t, err, "same asset")
	}
	var invalid marketplace.Amount
	_, err := invalid.Add(one)
	require.ErrorContains(t, err, "requires a network asset")
	_, err = one.Subtract(invalid)
	require.ErrorContains(t, err, "requires a network asset")
	_, err = one.Compare(invalid)
	require.ErrorContains(t, err, "requires a network asset")
	_, err = one.Subtract(amount(t, asset, "2"))
	require.ErrorContains(t, err, "negative base units")
}
