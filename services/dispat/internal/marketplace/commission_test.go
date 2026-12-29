// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package marketplace_test

import (
	"math/big"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

func TestCommissionTermsDistinguishTheRateBase(t *testing.T) {
	const tenPercentBasisPoints = 1_000
	deduction := marketplace.CommissionTerms{Kind: marketplace.CommissionPercentOfTotal, Value: big.NewInt(tenPercentBasisPoints)}
	surcharge := marketplace.CommissionTerms{Kind: marketplace.CommissionExtraRelative, Value: big.NewInt(tenPercentBasisPoints)}
	require.Equal(t, deduction.Value, surcharge.Value)
	require.NotEqual(t, deduction.Kind, surcharge.Kind)
	require.NotEqual(t, deduction, surcharge)
	require.NotEqual(t, surcharge.Kind, marketplace.CommissionExtraAbsolute)
}

func TestCommissionTermsCarryTheFullAbsoluteAmount(t *testing.T) {
	const (
		maximumAbsoluteFee = "340282366920938463463374607431768211455"
		baseUnitRadix      = 10
	)
	value, ok := new(big.Int).SetString(maximumAbsoluteFee, baseUnitRadix)
	require.True(t, ok)
	terms := marketplace.CommissionTerms{Kind: marketplace.CommissionExtraAbsolute, Value: value}
	require.Equal(t, marketplace.CommissionExtraAbsolute, terms.Kind)
	require.Equal(t, maximumAbsoluteFee, terms.Value.String())
}
