// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package marketplace

import (
	"errors"
	"math/big"
)

const (
	baseUnitRadix        = 10
	invalidAmountError   = "amount requires a network asset and canonical unsigned base units"
	differentAssetsError = "amounts must refer to the same asset"
	amountUnderflowError = "amount subtraction would produce negative base units"
)

// Amount is a nonnegative amount in an asset's smallest units. The zero value
// is invalid; construct a zero amount for the intended asset with NewAmount.
type Amount struct {
	asset AssetRef
	units string
}

func NewAmount(asset AssetRef, units string) (Amount, error) {
	if asset.Network.Backend == "" || asset.Network.Token == "" || asset.Token == "" {
		return Amount{}, errors.New(invalidAmountError)
	}
	value, ok := new(big.Int).SetString(units, baseUnitRadix)
	if !ok || value.Sign() < 0 || value.String() != units {
		return Amount{}, errors.New(invalidAmountError)
	}
	return Amount{asset: asset, units: units}, nil
}

func (amount Amount) Asset() AssetRef { return amount.asset }

func (amount Amount) BaseUnits() string { return amount.units }

func (amount Amount) Add(other Amount) (Amount, error) {
	value, addend, err := amount.operands(other)
	if err != nil {
		return Amount{}, err
	}
	return Amount{asset: amount.asset, units: value.Add(value, addend).String()}, nil
}

func (amount Amount) Subtract(other Amount) (Amount, error) {
	value, subtrahend, err := amount.operands(other)
	if err != nil {
		return Amount{}, err
	}
	if value.Cmp(subtrahend) < 0 {
		return Amount{}, errors.New(amountUnderflowError)
	}
	return Amount{asset: amount.asset, units: value.Sub(value, subtrahend).String()}, nil
}

func (amount Amount) Compare(other Amount) (int, error) {
	value, compared, err := amount.operands(other)
	if err != nil {
		return 0, err
	}
	return value.Cmp(compared), nil
}

func (amount Amount) operands(other Amount) (*big.Int, *big.Int, error) {
	if amount.units == "" || other.units == "" {
		return nil, nil, errors.New(invalidAmountError)
	}
	if amount.asset != other.asset {
		return nil, nil, errors.New(differentAssetsError)
	}
	value, _ := new(big.Int).SetString(amount.units, baseUnitRadix)
	compared, _ := new(big.Int).SetString(other.units, baseUnitRadix)
	return value, compared, nil
}
