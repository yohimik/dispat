// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package marketplace_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

func TestAssetDisplayRefusesAmountsOutsideItsWidth(t *testing.T) {
	asset := marketplace.AssetRef{Network: marketplace.NetworkRef{Backend: "fixture", Token: "ledger"}, Token: "native"}
	display := marketplace.AssetDisplay{Asset: asset, Symbol: "LAB", Decimals: 0, MaximumBits: 8}
	atom, err := display.Parse("255 LAB")
	require.NoError(t, err)
	text, err := display.Format(atom)
	require.NoError(t, err)
	require.Equal(t, "255 LAB", text)
	_, err = display.Parse("256 LAB")
	require.Error(t, err)
	_, err = display.Parse("1.0 LAB")
	require.Error(t, err)
	wider, err := marketplace.NewAmount(asset, "256")
	require.NoError(t, err)
	_, err = display.Format(wider)
	require.ErrorContains(t, err, "does not fit the asset display terms")
}
