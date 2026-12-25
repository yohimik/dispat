//go:build !tinygo

package sonic

import (
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

func TestMatchingMinersAreTheRevealersOfADigestInCommitmentOrder(t *testing.T) {
	m := newPinnedMarket(t)
	require.NoError(t, m.open(pinnedSpec(sonictest.Wei(10), 2, 2, 0, 1)))
	good, other := common.HexToHash("0xd1"), common.HexToHash("0xd2")
	ctx := t.Context()
	// Miner 0 joins first and miner 1 second, but miner 1 commits first. Two miners fill the job, so both may reveal.
	for i := range 2 {
		_, err := m.miners[i].Claim(WithBudget(ctx, "miner", nil), m.id)
		require.NoError(t, err)
		_, err = m.client.Confirm(WithBudget(ctx, "0x7e", sonictest.Wei(50)), m.id, m.at[i].Hex())
		require.NoError(t, err)
	}
	for _, i := range []int{1, 0} {
		_, err := m.miners[i].CommitResult(WithBudget(ctx, "miner", nil), Result{JobID: m.id, Digest: good, Salt: common.HexToHash("0x5a")})
		require.NoError(t, err)
	}
	matching, err := m.client.MatchingMiners(ctx, m.id, good)
	require.NoError(t, err)
	require.Empty(t, matching, "a commitment is not a reveal")
	m.reveal(0, good)
	m.reveal(1, good)
	matching, err = m.client.MatchingMiners(ctx, m.id, good)
	require.NoError(t, err)
	require.Equal(t, []string{m.at[1].Hex(), m.at[0].Hex()}, matching, "in commitment order, not join or reveal order")
	matching, err = m.client.MatchingMiners(ctx, m.id, other)
	require.NoError(t, err)
	require.Empty(t, matching, "the revealers of another digest do not match")
}
