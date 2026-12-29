// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package marketplace

import (
	"errors"
	"math/big"
	"strings"
)

const basisPoints = 10_000

var (
	ErrRewardRanks  = errors.New("reward estimate requires one, two or three matching workers")
	ErrRewardAmount = errors.New("reward does not fit the deployment's permitted base units")
	ErrRewardTerms  = errors.New("reward schedule has invalid terms")
)

// RewardTerms describes the single-task quote. The protocol gives the first
// rank the integer remainder; the other ranks are rounded down individually.
type RewardTerms struct {
	CommissionBasisPoints uint16
	MinimumPaidBaseUnits  string
	MaximumBits           int
	PairSecondBasisPoints uint16
	TrioSecondBasisPoints uint16
	TrioThirdBasisPoints  uint16
}

type RewardQuote struct {
	Commission *big.Int
	Ranked     []*big.Int
}

func (terms RewardTerms) Estimate(gross *big.Int, ranks int) (RewardQuote, error) {
	if ranks < 1 || ranks > 3 {
		return RewardQuote{}, ErrRewardRanks
	}
	minimum, ok := new(big.Int).SetString(terms.MinimumPaidBaseUnits, baseUnitRadix)
	if terms.CommissionBasisPoints > basisPoints || terms.PairSecondBasisPoints > basisPoints ||
		int(terms.TrioSecondBasisPoints)+int(terms.TrioThirdBasisPoints) > basisPoints ||
		!ok || minimum.Sign() <= 0 || minimum.String() != terms.MinimumPaidBaseUnits || terms.MaximumBits <= 0 {
		return RewardQuote{}, ErrRewardTerms
	}
	if gross == nil || gross.Sign() < 0 || gross.BitLen() > terms.MaximumBits ||
		gross.Sign() > 0 && gross.Cmp(minimum) < 0 {
		return RewardQuote{}, ErrRewardAmount
	}
	return terms.split(gross, ranks, basisShare(gross, terms.CommissionBasisPoints)), nil
}

// MinimumShare includes the one base unit of fee carry that may be charged by
// the deployment for another partition of this task.
func (terms RewardTerms) MinimumShare(gross *big.Int, ranks int) (*big.Int, error) {
	quote, err := terms.Estimate(gross, ranks)
	if err != nil {
		return nil, err
	}
	fee := quote.Commission
	product := new(big.Int).Mul(gross, big.NewInt(int64(terms.CommissionBasisPoints)))
	if product.Rem(product, big.NewInt(basisPoints)).Sign() != 0 {
		fee.Add(fee, big.NewInt(1))
	}
	ranked := terms.split(gross, ranks, fee).Ranked
	minimum := ranked[0]
	for _, share := range ranked[1:] {
		if share.Cmp(minimum) < 0 {
			minimum = share
		}
	}
	return minimum, nil
}

func (terms RewardTerms) split(gross *big.Int, ranks int, fee *big.Int) RewardQuote {
	net := new(big.Int).Sub(gross, fee)
	ranked := make([]*big.Int, ranks)
	ranked[0] = new(big.Int).Set(net)
	switch ranks {
	case 2:
		ranked[1] = basisShare(net, terms.PairSecondBasisPoints)
	case 3:
		ranked[1] = basisShare(net, terms.TrioSecondBasisPoints)
		ranked[2] = basisShare(net, terms.TrioThirdBasisPoints)
	}
	for _, amount := range ranked[1:] {
		ranked[0].Sub(ranked[0], amount)
	}
	return RewardQuote{Commission: fee, Ranked: ranked}
}

func basisShare(amount *big.Int, share uint16) *big.Int {
	portion := new(big.Int).Mul(amount, big.NewInt(int64(share)))
	return portion.Quo(portion, big.NewInt(basisPoints))
}

// FormatUnits formats base units using the payment asset's display terms.
func FormatUnits(units *big.Int, decimals uint8, symbol string) string {
	digits := units.String()
	width := int(decimals)
	if width == 0 {
		return digits + " " + symbol
	}
	if len(digits) <= width {
		digits = strings.Repeat("0", width+1-len(digits)) + digits
	}
	separator := len(digits) - width
	return strings.TrimSuffix(strings.TrimRight(digits[:separator]+"."+digits[separator:], "0"), ".") + " " + symbol
}
