// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package chainprofile

import (
	"fmt"
	"math/big"
)

const (
	fullBPS              = 10000
	minimumProtocolGross = 32
)

func (e Economics) validate(asset Asset) error {
	if e.MaxBits == 0 || e.MaxBits > 256 || e.CommissionBPS >= fullBPS ||
		e.JurorFeeBPS == 0 || e.JurorFeeBPS > fullBPS {
		return fmt.Errorf("invalid amount width, commission or juror fee rate")
	}
	floors := []struct{ name, units string }{
		{"gross", e.MinimumGross}, {"net", e.MinimumNet}, {"bonded gross", e.MinimumBondedGross},
		{"juror bond", e.MinimumJurorBond}, {"juror fee", e.MinimumFee},
	}
	values := make([]*big.Int, len(floors))
	for i, floor := range floors {
		value, ok := new(big.Int).SetString(floor.units, 10)
		if !ok || value.Sign() <= 0 || value.String() != floor.units || value.BitLen() > int(e.MaxBits) {
			return fmt.Errorf("minimum %s must be a positive canonical %s amount within %d bits",
				floor.name, asset.Symbol, e.MaxBits)
		}
		values[i] = value
	}
	gross, net, bonded, bond, fee := values[0], values[1], values[2], values[3], values[4]
	worstNet := new(big.Int).Sub(gross, rateCeil(gross, e.CommissionBPS))
	if gross.Cmp(big.NewInt(minimumProtocolGross)) < 0 || worstNet.Cmp(net) < 0 {
		return fmt.Errorf("minimum gross cannot meet the net floor after worst-case commission carry")
	}
	if bonded.Cmp(gross) < 0 || rateFloor(bonded, e.JurorFeeBPS).Cmp(fee) < 0 || bond.Cmp(fee) < 0 {
		return fmt.Errorf("bonded gross and juror bond must cover the juror fee floor")
	}
	for i, ranks := range e.RankBPS {
		if len(ranks) != i+1 {
			return fmt.Errorf("reward split needs %d rank weights", i+1)
		}
		total := 0
		for j, share := range ranks {
			total += int(share)
			if share == 0 || j != 0 && share >= ranks[j-1] {
				return fmt.Errorf("reward rank weights must strictly descend")
			}
		}
		if total != fullBPS {
			return fmt.Errorf("reward rank weights must sum to 10000 basis points")
		}
		if !ranksAlwaysDistinct(worstNet, ranks) {
			return fmt.Errorf("admitted net amounts must give positive, distinct ranked credits")
		}
	}
	return nil
}

// ranksAlwaysDistinct checks the finite range where adjacent exact shares can be less than one unit apart.
// Above that range independent flooring still separates them, and giving the remainder to rank one only
// increases its lead. The smallest rank's floor is nondecreasing.
func ranksAlwaysDistinct(minimumNet *big.Int, ranks []uint16) bool {
	if rateFloor(minimumNet, ranks[len(ranks)-1]).Sign() <= 0 {
		return false
	}
	var guaranteedAt uint64
	for i, share := range ranks[1:] {
		gap := uint64(ranks[i] - share)
		guaranteedAt = max(guaranteedAt, (fullBPS+gap-1)/gap)
	}
	if minimumNet.Cmp(new(big.Int).SetUint64(guaranteedAt)) >= 0 {
		return true
	}

	// guaranteedAt is at most 10000 and every weight is at most 10000, so the products fit.
	for net := minimumNet.Uint64(); net < guaranteedAt; net++ {
		awards := [3]uint64{net}
		for i, share := range ranks[1:] {
			awards[i+1] = net * uint64(share) / fullBPS
			awards[0] -= awards[i+1]
		}
		for i := 1; i < len(ranks); i++ {
			if awards[i-1] <= awards[i] {
				return false
			}
		}
	}
	return true
}

func rateFloor(units *big.Int, bps uint16) *big.Int {
	numerator := new(big.Int).Mul(units, big.NewInt(int64(bps)))
	return numerator.Quo(numerator, big.NewInt(fullBPS))
}

func rateCeil(units *big.Int, bps uint16) *big.Int {
	numerator := new(big.Int).Mul(units, big.NewInt(int64(bps)))
	numerator.Add(numerator, big.NewInt(fullBPS-1))
	return numerator.Quo(numerator, big.NewInt(fullBPS))
}
