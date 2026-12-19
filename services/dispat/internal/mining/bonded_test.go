package mining

import (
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
