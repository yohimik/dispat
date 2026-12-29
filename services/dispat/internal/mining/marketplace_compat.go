// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"encoding/hex"
	"errors"
	"math/big"

	"github.com/yohimik/dispat/services/dispat/internal/chainprofile"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

// noInputsDigest is the established wire vote used with a signed Git offer.
var noInputsDigest = [32]byte{
	0x60, 0xc5, 0x25, 0x4a, 0x67, 0x63, 0x30, 0xb2, 0xe1, 0xbf, 0xa1, 0x5f, 0x4f, 0xe4, 0x84, 0xbb,
	0xad, 0xae, 0x81, 0x8b, 0x4c, 0x92, 0x38, 0x0f, 0x7d, 0x82, 0x28, 0xa9, 0xa0, 0xb0, 0x6c, 0x90,
}

var legacyProfile = chainprofile.LegacySonic()

// Git-only polling retains the released default independently of the selected chain.
var pollInterval = legacyProfile.Timing.PollInterval

var legacyRewardTerms = marketapi.RewardTerms{
	CommissionBasisPoints: legacyProfile.Economics.CommissionBPS,
	MinimumPaidBaseUnits:  legacyProfile.Economics.MinimumGross,
	MaximumBits:           int(legacyProfile.Economics.MaxBits),
	PairSecondBasisPoints: legacyProfile.Economics.RankBPS[1][1],
	TrioSecondBasisPoints: legacyProfile.Economics.RankBPS[2][1],
	TrioThirdBasisPoints:  legacyProfile.Economics.RankBPS[2][2],
}

func legacyEstimate(gross *big.Int, ranks int) (marketapi.RewardQuote, error) {
	quote, err := legacyRewardTerms.Estimate(gross, ranks)
	switch err {
	case marketapi.ErrRewardRanks:
		return marketapi.RewardQuote{}, errors.New("Sonic estimate requires one, two or three matching miners")
	default:
		return quote, legacyRewardAmountError(err)
	}
}

func legacyRewardAmountError(err error) error {
	if err == marketapi.ErrRewardAmount {
		return errors.New("Sonic reward must be zero or at least 32 wei")
	}
	return err
}

func formatAmount(amount *big.Int) string {
	return marketapi.FormatUnits(amount, legacyProfile.PaymentAsset.Decimals, legacyProfile.PaymentAsset.Symbol)
}

func wireDigest(digest [32]byte) string { return "0x" + hex.EncodeToString(digest[:]) }

func parseWireDigest(raw string) ([32]byte, error) {
	var digest [32]byte
	if len(raw) != hex.EncodedLen(len(digest)) {
		return [32]byte{}, errors.New("invalid result digest length")
	}
	_, err := hex.Decode(digest[:], []byte(raw))
	if err != nil || digest == ([32]byte{}) {
		return [32]byte{}, errors.New("invalid result digest")
	}
	return digest, nil
}

// formatTaggedAmount is used after a backend and asset identity check.
func formatTaggedAmount(amount marketapi.Amount) string {
	units, _ := new(big.Int).SetString(amount.BaseUnits(), 10)
	return formatAmount(units)
}
