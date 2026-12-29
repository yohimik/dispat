//go:build !tinygo && !windows

package mining

import (
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

// TestThePoolCheckReadsTheFrozenPoolAndRefusesPositionedBond is economics R3-2: the jury seats from bond as it
// stood before the job's creation block, so a cartel can bond just before the job, unbond, and bond again only to
// claim. The live pool misses it; the frozen check counts it as positioned and refuses past a quarter.
func TestThePoolCheckReadsTheFrozenPoolAndRefusesPositionedBond(t *testing.T) {
	f := newBondedFake(t)
	market, miner := f.minerMarket("MINER", false)
	gross := sonictest.Wei(2)
	for i := range minimumPoolTickets {
		f.node.Bond(common.BigToAddress(big.NewInt(int64(5000+i))), new(big.Int).Div(sonictest.Wei(11), big.NewInt(10)))
	}
	f.node.Rewind(4 * 86400)
	_, err := market.checkPool(t.Context(), gross, 0, false, zerolog.Nop())
	require.NoError(t, err, "64 dependable single-ticket wallets")
	var cartel []*Desk
	for i := range 17 {
		desk, _ := f.minerDesk("CARTEL" + string(rune('A'+i)))
		_, err := desk.DepositStake(t.Context(), sonictest.Wei(2))
		require.NoError(t, err)
		_, err = desk.SetJurorBond(t.Context(), new(big.Int).Div(sonictest.Wei(11), big.NewInt(10)))
		require.NoError(t, err)
		cartel = append(cartel, desk)
	}
	id := common.HexToHash("0x9001")
	client := common.HexToAddress("0xc1")
	f.node.AddJob(sonictest.JobOptions{ID: id, Client: client, Reward: (*hexutil.Big)(gross), Status: sonictest.StatusOpen})
	for _, desk := range cartel {
		_, err := desk.Unbond(t.Context())
		require.NoError(t, err)
	}
	live, err := market.client.JurorPool(t.Context())
	require.NoError(t, err)
	liveTickets := 0
	for _, bond := range live {
		liveTickets += int(new(big.Int).Div(bond, seatLock(gross)).Int64())
	}
	require.Equal(t, minimumPoolTickets, liveTickets, "the live pool shows only the honest wallets: the old check passed")
	created, err := market.client.CreatedBlock(t.Context(), id.Hex())
	require.NoError(t, err)
	_, err = market.checkPool(t.Context(), gross, created, true, zerolog.Nop(), client.Hex(), miner.Hex())
	require.ErrorContains(t, err, "holds 64 dependable seat-equivalents outside its parties")
	require.ErrorContains(t, err, "and 17 more that are not", "17 positioned tickets exceed a quarter of 64, even with allowShallowPool")
	report, err := market.pool(t.Context(), gross, created, client.Hex())
	require.NoError(t, err)
	require.Equal(t, uint64(1), report.Largest)
	require.True(t, report.IsTurnedOut())
}

// TestAJuryMidVoteDoesNotCountAsAbsent pins a bug the G1 end-to-end test found: a seated round whose reveal window
// was still open counted as zero of five seats voting, so while any jury voted every bonded job was refused for
// turnout. Only rounds past their reveal deadline count.
func TestAJuryMidVoteDoesNotCountAsAbsent(t *testing.T) {
	const now = 1000
	rounds := []marketapi.RoundTurnout{{Round: 0, Seats: 5, Voted: 5, RevealEnd: now - 1}, {Round: 0, Seats: 5, Voted: 0, RevealEnd: now + 1}}
	seats, voted := finalTurnout(rounds, now)
	require.Equal(t, 5, seats)
	require.Equal(t, 5, voted)
	require.True(t, PoolReport{Seats: seats, Voted: voted}.IsTurnedOut())
	seats, voted = finalTurnout(rounds, now+1)
	require.False(t, PoolReport{Seats: seats, Voted: voted}.IsTurnedOut(), "past its deadline the absent jury counts")
}
