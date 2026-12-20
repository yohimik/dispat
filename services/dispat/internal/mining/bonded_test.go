package mining

import (
	"math/big"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
)

func TestBondedDefaultsAndBounds(t *testing.T) {
	b, err := ParseBonded(nil)
	require.NoError(t, err)
	require.Equal(t, Bonded{StakeMultiple: 9, ChallengeWindow: time.Hour, ChallengeProbability: 0.2}, b)
	b, err = ParseBonded(&models.BondedConfig{StakeMultiple: 3})
	require.NoError(t, err)
	require.Equal(t, 0.5, b.ChallengeProbability, "the default sample doubles the break-even 1/(1+k)")
	for _, bad := range []models.BondedConfig{
		{StakeMultiple: 2}, {StakeMultiple: 20}, {ChallengeWindow: "59m"}, {ChallengeWindow: "73h"}, {ChallengeWindow: "soon"},
		{ChallengeProbability: "0.1"}, {ChallengeProbability: "1.5"}, {ChallengeProbability: "NaN"}, {ChallengeProbability: "x"},
		{StakeMultiple: 3, ChallengeProbability: "0.25"}, {StakeMultiple: 9, ChallengeProbability: "0.12"},
	} {
		_, err := ParseBonded(&bad)
		require.Error(t, err, "%+v", bad)
	}
	b, err = ParseBonded(&models.BondedConfig{StakeMultiple: 19, ChallengeWindow: "72h", ChallengeProbability: "0.061"})
	require.NoError(t, err)
	require.Equal(t, Bonded{StakeMultiple: 19, ChallengeWindow: 72 * time.Hour, ChallengeProbability: 0.061}, b, "above 1.2/(1+k)")
}

// DispatMarketplace opens a bonded job only when now + timeout + disclosureWindow + ACCEPTANCE_SECONDS < expiresAt,
// and admits a miner only while that still holds: the lifetime must leave the whole disclosure window after the
// admission, however short the admission is.
func TestBondedJobLifetimeLeavesTheDisclosureAndAcceptanceWindows(t *testing.T) {
	admission := 25 * time.Second
	pinned := Offer{TimeoutSeconds: 120, Matches: 2, MaximumMiners: 3}
	require.Equal(t, 2*(120*time.Second+admission)+deadlineBuffer, pinned.lifetime(admission))
	bonded := Offer{TimeoutSeconds: 120, Matches: 2, MaximumMiners: 2, IsBonded: true, DisclosureWindowSeconds: int(bondedDisclosureWindow / time.Second)}
	contractFloor := time.Duration(bonded.TimeoutSeconds)*time.Second + bondedDisclosureWindow + acceptanceWindow
	require.Greater(t, bonded.lifetime(admission)-admission, contractFloor, "a miner admitted at the end of the admission can still commit")
}

// TestTheBondReservesCoverEachSidesWorstCaseUnderR5 pins the reserves against R5's rules for a 10 S job (fee
// 0.5 S): the client's 8 S is a lost challenge bond and a lost appeal bond, the miner's 5.5 S covers the larger of
// its appeal and its challenge of a wrong discloser, and a neutral escalation's five fees, shared by the two
// disclosers, fit the smallest stake lock a miner commits.
func TestTheBondReservesCoverEachSidesWorstCaseUnderR5(t *testing.T) {
	reward := new(big.Int).Mul(big.NewInt(10), big.NewInt(1e18))
	fee := new(big.Int).Div(challengeBond(reward), big.NewInt(jurySize))
	fees := func(count int64) *big.Int { return new(big.Int).Mul(fee, big.NewInt(count)) }
	require.Equal(t, "500000000000000000", fee.String())
	require.Equal(t, fees(jurySize+appealSize).String(), clientBondReserve(reward).String(), "a lost challenge and a lost appeal")
	require.Equal(t, fees(appealSize).String(), appealBond(reward).String())
	require.GreaterOrEqual(t, appealBond(reward).Cmp(challengeBond(reward)), 0, "the miner's appeal bond covers a challenge of a wrong discloser")
	neutralShare := new(big.Int).Div(fees(jurySize), big.NewInt(2))
	lastRankShare := new(big.Int).Mul(big.NewInt(2925), big.NewInt(1e15))
	smallestLock := new(big.Int).Mul(lastRankShare, big.NewInt(minimumStakeMultiple))
	require.Negative(t, neutralShare.Cmp(smallestLock), "1.25 S of a neutral escalation fits an 8.775 S lock")
}

func TestASamplingRateBetweenTheFloorAndTheDefaultIsWarnedAbout(t *testing.T) {
	warning, isLow := samplingWarning(&models.BondedConfig{StakeMultiple: 9, ChallengeProbability: "0.15"})
	require.True(t, isLow)
	require.Equal(t, "bonded.challengeProbability 0.1500 is below 2/(1+stakeMultiple) = 0.2000: it is above the refusal floor, but a garbage quorum then breaks even with about 0.38 of the jury's seats instead of 0.5", warning)
	for _, cfg := range []*models.BondedConfig{nil, {StakeMultiple: 9, ChallengeProbability: "0.2"}, {StakeMultiple: 9, ChallengeProbability: "0.1"}} {
		_, isLow = samplingWarning(cfg)
		require.False(t, isLow, "the default, or a rate the configuration refuses anyway")
	}
}
