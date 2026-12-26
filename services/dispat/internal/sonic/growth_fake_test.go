//go:build !tinygo

package sonic

import (
	"encoding/json"
	"math/big"
	"os"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

// TestTheTurnoutCursorKeepsOnlyTheLatestRounds seats more juries than the participation measure keeps and requires
// the turnout journal, its rounds, their reveal deadlines and the seat holders awaiting a vote, to stay at the bound.
func TestTheTurnoutCursorKeepsOnlyTheLatestRounds(t *testing.T) {
	node, url := fakeChain(t)
	challenger, _ := fakeWallet(t, node, url, "CHALLENGER")
	juror, jurorAddress := fakeWallet(t, node, url, "JUROR")
	const roundCount = participationRounds + 3
	node.Bond(jurorAddress, sonictest.Wei(6*roundCount))
	ctx := t.Context()
	miners := []common.Address{common.HexToAddress("0x01"), common.HexToAddress("0x02")}
	node.Deposit(miners[0], sonictest.Wei(1000))
	node.Deposit(miners[1], sonictest.Wei(1000))
	var first, last common.Hash
	for i := range roundCount {
		id := common.BigToHash(big.NewInt(int64(0x6000 + i)))
		if i == 0 {
			first = id
		}
		last = id
		node.AddJob(sonictest.JobOptions{ID: id, Client: common.HexToAddress("0xc1"), Miners: miners, Reward: (*hexutil.Big)(sonictest.Wei(2)), Status: sonictest.StatusChallengeable, Result: common.HexToHash("0xbad"), DisclosedAgo: 60})
		_, err := challenger.Challenge(ctx, id)
		require.NoError(t, err)
		node.Mine(6)
		_, err = juror.Draw(ctx, id)
		require.NoError(t, err)
		current, err := juror.Case(ctx, id)
		require.NoError(t, err)
		tickets, err := juror.BestTickets(ctx, id, 0, new(big.Int).Mul(current.Fee, big.NewInt(11)), 5)
		require.NoError(t, err)
		for _, ticket := range tickets {
			_, err = juror.ClaimSeat(ctx, id, ticket)
			require.NoError(t, err)
		}
		node.Rewind(3601)
		_, err = juror.SeatJury(ctx, id)
		require.NoError(t, err)
		if i%2 == 0 {
			node.Vote(id, jurorAddress, common.HexToHash("0x900d"))
		}
		turnout, err := juror.Turnout(ctx)
		require.NoError(t, err)
		require.Len(t, turnout, min(i+1, participationRounds), "round %d", i)
	}
	// The journal keeps only rounds seated scanConfirmationBlocks behind the head.
	node.Mine(scanConfirmationBlocks)
	turnout, err := juror.Turnout(ctx)
	require.NoError(t, err)
	require.Equal(t, [32]byte(last), turnout[len(turnout)-1].JobID)
	require.NotEqual(t, [32]byte(first), turnout[0].JobID, "the oldest rounds left the measure")
	for _, round := range turnout {
		require.Equal(t, 5, round.Seats)
		require.NotZero(t, round.RevealEnd)
	}
	path, err := juror.journalPath(juror.jury.Hex() + ".turnout")
	require.NoError(t, err)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var cursor turnoutCursor
	require.NoError(t, json.Unmarshal(data, &cursor))
	require.Len(t, cursor.Rounds, participationRounds)
	require.Len(t, cursor.Seated, participationRounds, "seat holders of pruned rounds are forgotten")
}
