package sonic

import (
	"errors"
	"math/big"
	"strings"
)

const (
	estimateMatchesError = "Sonic estimate requires one, two or three matching miners"
	dustRewardError      = "Sonic reward must be zero or at least 32 wei"
	bondedEstimateError  = "Sonic bonded estimate requires two or three matching miners and a positive reward"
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
		return Quote{}, errors.New(estimateMatchesError)
	}
	if gross == nil || gross.Sign() < 0 || gross.BitLen() > 256 || gross.Sign() > 0 && gross.Cmp(big.NewInt(minimumPaidJobWei)) < 0 {
		return Quote{}, errors.New(dustRewardError)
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

// BondedQuote is what each rank of a bonded quorum locks, and what it pays when it alone stays silent after the
// others disclosed: one juror fee plus the disclosers' shares grossed up by the commission, at most its lock.
type BondedQuote struct {
	LockWei, SilentChargeWei []*big.Int
}

const (
	jurorFeePercentNumerator = 5
	minimumJurorFeeWei       = 1e17
	netPercent               = totalPercent - platformCommissionPercent
)

// rankShareWei is DispatMarketplace.rankShare: the net reward's share of a rank, in its rounding.
func rankShareWei(gross *big.Int, matching, rank int) *big.Int {
	basis := map[int][]int64{2: {5500, 4500}, 3: {4000, 3500, 2500}}[matching][rank]
	net := new(big.Int).Div(new(big.Int).Mul(gross, big.NewInt(netPercent*100)), big.NewInt(totalPercent*100))
	return net.Div(net.Mul(net, big.NewInt(basis)), big.NewInt(totalPercent*100))
}

// EstimateBonded quotes the locks and the silent charges of a bonded quorum of two or three.
func EstimateBonded(gross *big.Int, matching, stakeMultiple int) (BondedQuote, error) {
	if matching < 2 || matching > 3 || gross == nil || gross.Sign() <= 0 {
		return BondedQuote{}, errors.New(bondedEstimateError)
	}
	fee := percent(gross, jurorFeePercentNumerator)
	if fee.Cmp(big.NewInt(minimumJurorFeeWei)) < 0 {
		fee = big.NewInt(minimumJurorFeeWei)
	}
	var quote BondedQuote
	for rank := range matching {
		lock := new(big.Int).Mul(rankShareWei(gross, matching, rank), big.NewInt(int64(stakeMultiple)))
		owed := new(big.Int)
		for other := range matching {
			if other != rank {
				owed.Add(owed, rankShareWei(gross, matching, other))
			}
		}
		charge := owed.Div(owed.Mul(owed, big.NewInt(totalPercent)), big.NewInt(netPercent)).Add(owed, fee)
		if charge.Cmp(lock) > 0 {
			charge.Set(lock)
		}
		quote.LockWei, quote.SilentChargeWei = append(quote.LockWei, lock), append(quote.SilentChargeWei, charge)
	}
	return quote, nil
}
