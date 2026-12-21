//go:build !tinygo

package sonic

import (
	"math/big"
	"os"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

// fakeWallet is a client signing for its own key against the stateful fake chain.
func fakeWallet(t *testing.T, node *sonictest.Node, url, name string) (*Client, common.Address) {
	t.Helper()
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	t.Setenv("FAKE_RPC", url)
	t.Setenv("FAKE_KEY_"+name, hexutil.Encode(crypto.FromECDSA(key)))
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0700))
	c, err := NewClient(t.Context(), Config{Marketplace: sonictest.MarketAddress.Hex(), ChainID: sonictest.ChainID, RPCEnv: "FAKE_RPC", SignerEnv: "FAKE_KEY_" + name, JournalDir: dir, MaximumGasWei: sonictest.Wei(1)})
	require.NoError(t, err)
	t.Cleanup(c.Close)
	address := crypto.PubkeyToAddress(key.PublicKey)
	node.Fund(address, sonictest.Wei(100))
	return c, address
}

func fakeChain(t *testing.T) (*sonictest.Node, string) {
	t.Helper()
	node := sonictest.New()
	server, err := node.Serve()
	require.NoError(t, err)
	t.Cleanup(server.Close)
	return node, server.URL
}

func TestStakeMovesThroughDepositBondAndUnbonding(t *testing.T) {
	node, url := fakeChain(t)
	miner, address := fakeWallet(t, node, url, "MINER")
	ctx := t.Context()
	_, err := miner.DepositStake(ctx, sonictest.Wei(10))
	require.NoError(t, err)
	_, err = miner.SetJurorBond(ctx, sonictest.Wei(4))
	require.NoError(t, err)
	_, err = miner.RequestStakeWithdrawal(ctx, sonictest.Wei(2))
	require.NoError(t, err)
	status, err := miner.StakeStatus(ctx, "")
	require.NoError(t, err)
	require.Equal(t, sonictest.Wei(4).String(), status.FreeWei.String())
	require.Equal(t, sonictest.Wei(4).String(), status.JurorBondWei.String())
	require.Equal(t, sonictest.Wei(2).String(), status.UnbondingWei.String())
	require.Equal(t, uint64(21*86400), status.UnbondingSeconds)
	pool, err := miner.JurorPool(ctx)
	require.NoError(t, err)
	require.Equal(t, sonictest.Wei(4).String(), pool[address.Hex()].String())
	_, err = miner.WithdrawStake(ctx, "")
	require.Error(t, err, "an immature withdrawal and no credits leave nothing to pay")
	node.Rewind(21 * 86400)
	before := node.Balance(address)
	_, err = miner.WithdrawStake(ctx, "")
	require.NoError(t, err)
	require.Equal(t, 1, node.Balance(address).Cmp(before))
	require.Equal(t, []string{"stake.deposit", "stake.setJurorBond", "stake.requestWithdraw", "stake.withdraw"}, node.Methods())
}

func TestAChallengeSeatsAJuryThatConvictsAndRepaysTheChallenger(t *testing.T) {
	node, url := fakeChain(t)
	challenger, challengerAddress := fakeWallet(t, node, url, "CHALLENGER")
	juror, jurorAddress := fakeWallet(t, node, url, "JUROR")
	node.Bond(jurorAddress, sonictest.Wei(6))
	ctx := t.Context()
	id := common.HexToHash("0x0b0d")
	paid, honest := common.HexToHash("0xbad"), common.HexToHash("0x900d")
	miners := []common.Address{common.HexToAddress("0x01"), common.HexToAddress("0x02")}
	node.Deposit(miners[0], sonictest.Wei(100))
	node.Deposit(miners[1], sonictest.Wei(100))
	node.AddJob(sonictest.JobOptions{ID: id, Client: common.HexToAddress("0xc1"), Miners: miners, Reward: (*hexutil.Big)(sonictest.Wei(2)), Status: sonictest.StatusChallengeable, Result: paid, DisclosedAgo: 60})
	_, err := challenger.Challenge(ctx, id)
	require.NoError(t, err)
	_, err = juror.Draw(ctx, id)
	require.Error(t, err, "the seed block is still ahead")
	node.Mine(6)
	_, err = juror.Draw(ctx, id)
	require.NoError(t, err)
	current, err := juror.Case(ctx, id)
	require.NoError(t, err)
	lock := new(big.Int).Mul(current.Fee, big.NewInt(11))
	tickets, err := juror.BestTickets(ctx, id, 0, lock, 5)
	require.NoError(t, err)
	require.Len(t, tickets, 5, "6 S of bond at a 1.1 S seat lock is five tickets")
	for _, ticket := range tickets {
		_, err = juror.ClaimSeat(ctx, id, ticket)
		require.NoError(t, err)
	}
	node.Rewind(3601)
	_, err = juror.SeatJury(ctx, id)
	require.NoError(t, err)
	_, err = juror.CommitVote(ctx, id, 0, honest)
	require.NoError(t, err)
	votes, err := juror.PendingVotes(t.Context())
	require.NoError(t, err)
	require.Len(t, votes, 1)
	node.Rewind(3661)
	_, err = juror.RevealVote(ctx, id)
	require.NoError(t, err)
	node.Rewind(3601)
	_, err = juror.Rule(ctx, id)
	require.NoError(t, err)
	current, err = juror.Case(ctx, id)
	require.NoError(t, err)
	require.Equal(t, uint8(CaseRuled), current.Phase)
	require.Equal(t, [32]byte(honest), current.FirstVerdict)
	node.Rewind(86401)
	_, err = challenger.CloseCase(ctx, id)
	require.NoError(t, err)
	_, err = challenger.Resolve(ctx, id)
	require.NoError(t, err)
	job, err := challenger.Job(ctx, id.Hex())
	require.NoError(t, err)
	require.Equal(t, "cancelled", job.Status)
	status, err := challenger.StakeStatus(ctx, challengerAddress.Hex())
	require.NoError(t, err)
	require.Equal(t, new(big.Int).Mul(current.Fee, big.NewInt(10)).String(), status.CreditWei.String(), "a challenger outside the sponsors gets twice its bond on a conviction")
	turnout, err := juror.Turnout(ctx)
	require.NoError(t, err)
	round, err := juror.JuryRound(ctx, id, 0)
	require.NoError(t, err)
	require.Equal(t, []RoundTurnout{{JobID: id, Round: 0, Seats: 5, Voted: 5, RevealEnd: round.RevealEnd}}, turnout, "the round's reveal deadline tells when its turnout is final")
	require.Zero(t, node.Stake(miners[0]).Locked.ToInt().Sign(), "the convicted quorum's locks are gone")
}
