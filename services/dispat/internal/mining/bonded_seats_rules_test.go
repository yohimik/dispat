//go:build !tinygo && !windows

package mining

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
)

// TestTheSeatTableFollowsTheDecidingMajority is the seat table of DispatJury.resolve, row by row: NO_INPUTS keeps
// its lock unless a digest other than the paid one won; a vote for the paid digest against another winner loses
// its lock; another losing vote and an absent seat lose three fees; without a strict majority every digest voter
// is paid.
func TestTheSeatTableFollowsTheDecidingMajority(t *testing.T) {
	paid, honest, third := [32]byte{1}, [32]byte{2}, [32]byte{3}
	noInputs := [32]byte(sonic.NoInputs)
	for _, tc := range []struct {
		name                 string
		vote, strict, wanted [32]byte
		outcome              string
	}{
		{"absent", [32]byte{}, honest, paid, seatAbsent},
		{"no inputs against a conviction", noInputs, honest, paid, seatLostFees},
		{"no inputs when the paid digest is upheld", noInputs, paid, paid, seatReturned},
		{"no inputs without a majority", noInputs, [32]byte{}, paid, seatReturned},
		{"paid digest against a conviction", paid, honest, paid, seatLostLock},
		{"a third digest against a conviction", third, honest, paid, seatLostFees},
		{"a third digest against an upheld payout", third, paid, paid, seatLostFees},
		{"the winning digest", honest, honest, paid, seatPaid},
		{"any digest without a majority", third, [32]byte{}, paid, seatPaid},
	} {
		require.Equal(t, tc.outcome, seatOutcome(tc.vote, tc.strict, tc.wanted), tc.name)
	}
}

func TestAStrictMajorityIsMoreThanHalfTheSeatsAndNeverNoInputs(t *testing.T) {
	seats := []string{"a", "b", "c", "d", "e"}
	digest, other := [32]byte{2}, [32]byte{3}
	noInputs := [32]byte(sonic.NoInputs)
	require.Equal(t, digest, strictMajority(seats, map[string][32]byte{"a": digest, "b": digest, "c": digest, "d": other}))
	require.Zero(t, strictMajority(seats, map[string][32]byte{"a": digest, "b": digest, "c": other, "d": other}), "two of five is no majority")
	require.Zero(t, strictMajority(seats, map[string][32]byte{"a": noInputs, "b": noInputs, "c": noInputs}), "NO_INPUTS never wins")
	require.Zero(t, strictMajority(seats, map[string][32]byte{"a": digest, "b": digest}), "absent seats count in the denominator")
	require.Equal(t, NoInputsVote, voteName(noInputs))
	require.Equal(t, absentVoteName, voteName([32]byte{}))
}
