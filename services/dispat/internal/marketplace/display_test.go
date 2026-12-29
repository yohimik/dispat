// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package marketplace_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

func TestAssetDisplayUsesExactUnitsAndRefusesOtherAssets(t *testing.T) {
	asset := marketplace.AssetRef{Network: marketplace.NetworkRef{Backend: "fixture", Token: "ledger-6"}, Token: "gas"}
	display := marketplace.AssetDisplay{Asset: asset, Symbol: "LAB", Decimals: 6, MaximumBits: 128}
	amount, err := display.Parse("00.000014 LAB")
	require.NoError(t, err)
	require.Equal(t, "14", amount.BaseUnits())
	rendered, err := display.Format(amount)
	require.NoError(t, err)
	require.Equal(t, "0.000014 LAB", rendered)

	for _, invalid := range []string{"0.0000001 LAB", "0.1 S", "0. LAB", ".1 LAB", "1e3 LAB", "-1 LAB", "1  LAB", "1 LAB ", "9999999999999999999999999999999999999999999 LAB"} {
		_, err := display.Parse(invalid)
		require.ErrorContains(t, err, "nonnegative amount in LAB", invalid)
	}
	other := asset
	other.Network.Token = "ledger-18"
	foreign, err := marketplace.NewAmount(other, "14")
	require.NoError(t, err)
	_, err = display.Format(foreign)
	require.ErrorContains(t, err, "different asset")
}
