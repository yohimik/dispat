package sonic

import (
	"errors"
	"math/big"
	"strings"
)

const (
	platformCommissionPercent = 35
	totalPercent              = 100
	pairSecondPercent         = 45
	trioSecondPercent         = 35
	trioThirdPercent          = 25
	minimumPaidJobWei         = 32
	decimalsPerS              = 18
)

// Quote is the single-task payout, before gas and before any sub-wei fee carry from earlier shards.
type Quote struct {
	CommissionWei *big.Int
	RankedWei     []*big.Int
}

func Estimate(gross *big.Int, matching int) (Quote, error) {
	if matching < 1 || matching > 3 {
		return Quote{}, errors.New("Sonic estimate requires one, two or three matching miners")
	}
	if gross == nil || gross.Sign() < 0 || gross.BitLen() > 256 || gross.Sign() > 0 && gross.Cmp(big.NewInt(minimumPaidJobWei)) < 0 {
		return Quote{}, errors.New("Sonic reward must be zero or at least 32 wei")
	}
	commission := percent(gross, platformCommissionPercent)
	net := new(big.Int).Sub(gross, commission)
	ranked := make([]*big.Int, matching)
	ranked[0] = new(big.Int).Set(net)
	if matching == 2 {
		ranked[1] = percent(net, pairSecondPercent)
	}
	if matching == 3 {
		ranked[1] = percent(net, trioSecondPercent)
		ranked[2] = percent(net, trioThirdPercent)
	}
	for _, amount := range ranked[1:] {
		ranked[0].Sub(ranked[0], amount)
	}
	return Quote{CommissionWei: commission, RankedWei: ranked}, nil
}

func percent(amount *big.Int, share int64) *big.Int {
	portion := new(big.Int).Mul(amount, big.NewInt(share))
	return portion.Quo(portion, big.NewInt(totalPercent))
}

func FormatAmount(wei *big.Int) string {
	digits := wei.String()
	if len(digits) <= decimalsPerS {
		digits = strings.Repeat("0", decimalsPerS+1-len(digits)) + digits
	}
	separator := len(digits) - decimalsPerS
	return strings.TrimSuffix(strings.TrimRight(digits[:separator]+"."+digits[separator:], "0"), ".") + " S"
}

// MinimumShare accounts for the highest allowed winner count and the largest
// possible sub-wei fee carry from earlier partitions in the same logical task.
func MinimumShare(gross *big.Int, winners int) (*big.Int, error) {
	quote, err := Estimate(gross, winners)
	if err != nil {
		return nil, err
	}
	pool := new(big.Int).Sub(gross, quote.CommissionWei)
	product := new(big.Int).Mul(gross, big.NewInt(platformCommissionPercent))
	if product.Mod(product, big.NewInt(totalPercent)).Sign() != 0 {
		pool.Sub(pool, big.NewInt(1))
	}
	switch winners {
	case 2:
		return percent(pool, pairSecondPercent), nil
	case 3:
		return percent(pool, trioThirdPercent), nil
	default:
		return pool, nil
	}
}
