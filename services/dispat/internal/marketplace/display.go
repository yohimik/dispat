// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package marketplace

import (
	"fmt"
	"math/big"
	"strings"
)

// AssetDisplay describes one authenticated asset. Parsing always returns an
// amount tagged with that asset, and formatting refuses any other asset.
type AssetDisplay struct {
	Asset       AssetRef
	Symbol      string
	Decimals    uint8
	MaximumBits uint16
}

func (display AssetDisplay) Parse(raw string) (Amount, error) {
	const base = 10
	invalidFormat := func() error {
		return fmt.Errorf("expected a nonnegative amount in %s with at most %d fractional digits", display.Symbol, display.Decimals)
	}
	text, ok := strings.CutSuffix(raw, " "+display.Symbol)
	if !ok || display.Symbol == "" || display.MaximumBits == 0 || len(raw) > int(display.MaximumBits)+int(display.Decimals)+len(display.Symbol)+2 {
		return Amount{}, invalidFormat()
	}
	whole, fraction, hasPoint := strings.Cut(text, ".")
	if whole == "" || (hasPoint && fraction == "") || len(fraction) > int(display.Decimals) {
		return Amount{}, invalidFormat()
	}
	digits := whole + fraction
	for _, digit := range digits {
		if digit < '0' || digit > '9' {
			return Amount{}, invalidFormat()
		}
	}
	units, ok := new(big.Int).SetString(digits+strings.Repeat("0", int(display.Decimals)-len(fraction)), base)
	if !ok || units.BitLen() > int(display.MaximumBits) {
		return Amount{}, invalidFormat()
	}
	return NewAmount(display.Asset, units.String())
}

func (display AssetDisplay) Format(amount Amount) (string, error) {
	if amount.Asset() != display.Asset {
		return "", fmt.Errorf("amount belongs to a different asset")
	}
	units, ok := new(big.Int).SetString(amount.BaseUnits(), baseUnitRadix)
	if !ok || units.BitLen() > int(display.MaximumBits) {
		return "", fmt.Errorf("amount does not fit the asset display terms")
	}
	return FormatUnits(units, display.Decimals, display.Symbol), nil
}
