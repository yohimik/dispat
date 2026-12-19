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
	require.Equal(t, Bonded{StakeMultiple: 9, ChallengeWindow: 6 * time.Hour, ChallengeProbability: 0.2}, b)
	b, err = ParseBonded(&models.BondedConfig{StakeMultiple: 3})
	require.NoError(t, err)
	require.Equal(t, 0.5, b.ChallengeProbability, "the default sample doubles the break-even 1/(1+k)")
	for _, bad := range []models.BondedConfig{
		{StakeMultiple: 2}, {StakeMultiple: 20}, {ChallengeWindow: "59m"}, {ChallengeWindow: "73h"}, {ChallengeWindow: "soon"},
		{ChallengeProbability: "0.1"}, {ChallengeProbability: "1.5"}, {ChallengeProbability: "NaN"}, {ChallengeProbability: "x"},
		{StakeMultiple: 3, ChallengeProbability: "0.25"},
	} {
		_, err := ParseBonded(&bad)
		require.Error(t, err, "%+v", bad)
	}
	b, err = ParseBonded(&models.BondedConfig{StakeMultiple: 19, ChallengeWindow: "72h", ChallengeProbability: "0.051"})
	require.NoError(t, err)
	require.Equal(t, Bonded{StakeMultiple: 19, ChallengeWindow: 72 * time.Hour, ChallengeProbability: 0.051}, b)
}
