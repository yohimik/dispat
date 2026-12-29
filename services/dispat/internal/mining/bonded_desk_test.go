//go:build !tinygo && !windows

package mining

import (
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

// bondedFake is the stateful loopback chain with the journals of every wallet in one private folder.
type bondedFake struct {
	t      testing.TB
	node   *sonictest.Node
	faults *sonictest.Faults
}

func newBondedFake(t testing.TB) *bondedFake {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	node := sonictest.New()
	server, faults, err := node.ServeFaults()
	require.NoError(t, err)
	t.Cleanup(server.Close)
	t.Setenv("FAKE_SONIC_RPC", server.URL)
	return &bondedFake{t: t, node: node, faults: faults}
}

// requireEveryDroppedCallFails drops each call of the JSON-RPC method the action makes, one run at a time, and
// requires every run to fail with the endpoint's fault; it returns how many calls of the method the action makes.
func (f *bondedFake) requireEveryDroppedCallFails(method string, action func() error) int {
	f.t.Helper()
	for skip := 0; ; skip++ {
		f.faults.Fail(method, skip)
		err := action()
		if !f.faults.IsFired() {
			f.faults.Clear()
			require.NoError(f.t, err, "%s with no dropped call", method)
			return skip
		}
		require.ErrorContains(f.t, err, sonictest.FaultMessage, "dropped %s call %d", method, skip)
	}
}

func (f *bondedFake) sonicConfig() *models.SonicConfig {
	return &models.SonicConfig{ChainID: sonictest.ChainID, RPCEnv: "FAKE_SONIC_RPC", Marketplace: sonictest.MarketAddress.Hex()}
}

// key makes a funded signer and names its environment variable.
func (f *bondedFake) key(name string) (string, common.Address) {
	key, err := crypto.GenerateKey()
	require.NoError(f.t, err)
	env := "FAKE_SONIC_KEY_" + name
	f.t.Setenv(env, hexutil.Encode(crypto.FromECDSA(key)))
	address := crypto.PubkeyToAddress(key.PublicKey)
	f.node.Fund(address, sonictest.Wei(1000))
	return env, address
}

func (f *bondedFake) minerConfig(name string) (*models.MinerConfig, common.Address) {
	env, address := f.key(name)
	return &models.MinerConfig{SignerEnv: env, Sonic: f.sonicConfig(), Economics: &models.MinerEconomics{MaximumGasPerAttempt: "1 S"}}, address
}

func (f *bondedFake) minerDesk(name string) (*Desk, common.Address) {
	cfg, address := f.minerConfig(name)
	desk, err := OpenMinerDesk(f.t.Context(), cfg, zerolog.Nop(), sonic.MarketplaceFactory{})
	require.NoError(f.t, err)
	f.t.Cleanup(desk.Close)
	return desk, address
}

func (f *bondedFake) projectDesk(name, budget string) (*Desk, common.Address) {
	env, address := f.key(name)
	network := f.sonicConfig()
	network.SignerEnv = env
	desk, err := OpenProjectDesk(f.t.Context(), &models.MarketplaceConfig{Sonic: network, Rewards: &models.RewardConfig{MaximumPerRun: budget, MaximumGasPerRun: "1 S"}}, zerolog.Nop(), sonic.MarketplaceFactory{})
	require.NoError(f.t, err)
	f.t.Cleanup(desk.Close)
	return desk, address
}

// challengeableJob places a 2 S bonded job of two staked miners whose digest was disclosed a minute ago.
func (f *bondedFake) challengeableJob(id common.Hash, client common.Address, paid common.Hash, miners ...common.Address) {
	for _, miner := range miners {
		f.node.Deposit(miner, sonictest.Wei(100))
	}
	f.node.AddJob(sonictest.JobOptions{ID: id, Client: client, Miners: miners, Reward: (*hexutil.Big)(sonictest.Wei(2)), Status: sonictest.StatusChallengeable, Result: paid, DisclosedAgo: 60})
}

func TestStakeCommandsNameWhatRefusesThem(t *testing.T) {
	f := newBondedFake(t)
	desk, address := f.minerDesk("STAKER")
	ctx := t.Context()
	_, err := desk.DepositStake(ctx, sonictest.Wei(5000))
	require.ErrorContains(t, err, "stake deposit of 5000 S needs that much in the wallet")
	_, err = desk.WithdrawStake(ctx, "")
	require.EqualError(t, err, nothingToWithdrawError)
	_, err = desk.DepositStake(ctx, sonictest.Wei(10))
	require.NoError(t, err)
	_, err = desk.RequestStakeWithdrawal(ctx, sonictest.Wei(11))
	require.ErrorContains(t, err, "exceeds the free stake 10 S")
	_, err = desk.SetJurorBond(ctx, big.NewInt(1))
	require.EqualError(t, err, "juror bond must be at least 1.1 S")
	_, err = desk.SetJurorBond(ctx, sonictest.Wei(11))
	require.ErrorContains(t, err, "needs 11 S of free stake beyond the releasing bond it takes back, and the free stake is 10 S")
	_, err = desk.Unbond(ctx)
	require.EqualError(t, err, noJurorBondError)
	_, err = desk.SetJurorBond(ctx, sonictest.Wei(4))
	require.NoError(t, err)
	_, err = desk.SetJurorBond(ctx, sonictest.Wei(4))
	require.EqualError(t, err, unchangedBondError)
	_, err = desk.RequestStakeWithdrawal(ctx, sonictest.Wei(6))
	require.NoError(t, err)
	_, err = desk.WithdrawStake(ctx, "")
	require.ErrorContains(t, err, "stake withdraw has nothing to pay yet: 6 S unbonds at ")
	_, err = desk.Unbond(ctx)
	require.NoError(t, err)
	_, err = desk.ReleaseJurorBond(ctx)
	require.ErrorContains(t, err, "juror release of 4 S is due at")
	f.node.Rewind(21 * 86400)
	_, err = desk.WithdrawStake(ctx, "")
	require.NoError(t, err)
	_, err = desk.ReleaseJurorBond(ctx)
	require.NoError(t, err)
	_, err = desk.ReleaseJurorBond(ctx)
	require.EqualError(t, err, noReleasingBondError)
	stake := f.node.Stake(address)
	require.Equal(t, sonictest.Wei(4).String(), stake.Free.ToInt().String())
	require.Zero(t, stake.Unbonding.ToInt().Sign())
	require.Equal(t, []string{"stake.deposit", "stake.setJurorBond", "stake.requestWithdraw", "stake.setJurorBond", "stake.withdraw", "stake.releaseJurorBond"}, f.node.Methods(), "no refused step reached the chain")
}

// TestAConvictedMinerAppealsFromItsReserveThroughTheChain pins bug B1: a miner's bonded budget carried no limit for
// bonds, so the spending journal refused every appeal and every challenge of a wrong discloser it signed.
func TestAConvictedMinerAppealsFromItsReserveThroughTheChain(t *testing.T) {
	f := newBondedFake(t)
	ctx := t.Context()
	client, clientAddress := f.projectDesk("CLIENT", "50 S")
	juror, jurorAddress := f.minerDesk("JUROR")
	miner, minerAddress := f.minerDesk("MINER")
	f.node.Bond(jurorAddress, sonictest.Wei(6))
	id, paid, other := common.HexToHash("0x0a"), common.HexToHash("0x0b"), common.HexToHash("0x0c")
	f.challengeableJob(id, clientAddress, paid, minerAddress, common.HexToAddress("0x02"))
	_, err := client.Finalize(ctx, id.Hex())
	require.ErrorContains(t, err, "is open until")
	_, err = client.Challenge(ctx, id.Hex(), "")
	require.NoError(t, err)
	_, err = client.Challenge(ctx, id.Hex(), "")
	require.ErrorContains(t, err, "is disputed; this step needs it challengeable or silenced")
	_, err = juror.Draw(ctx, id.Hex())
	require.ErrorContains(t, err, "is not mined yet")
	f.node.Mine(6)
	report, err := juror.Case(ctx, id.Hex())
	require.NoError(t, err)
	require.Equal(t, "draw", report.Next)
	_, err = juror.Draw(ctx, id.Hex())
	require.NoError(t, err)
	_, err = juror.Seat(ctx, id.Hex())
	require.ErrorContains(t, err, "waits until")
	tickets, err := juror.ClaimSeats(ctx, id.Hex(), zerolog.Nop())
	require.NoError(t, err)
	require.Len(t, tickets, jurySize)
	f.node.Rewind(3601)
	_, err = juror.ClaimSeats(ctx, id.Hex(), zerolog.Nop())
	require.ErrorContains(t, err, "closed this step")
	_, err = client.Seat(ctx, id.Hex())
	require.NoError(t, err)
	_, err = juror.Vote(ctx, id.Hex(), "")
	require.EqualError(t, err, noVoteError)
	_, err = client.Vote(ctx, id.Hex(), other.Hex())
	require.EqualError(t, err, noSeatError)
	_, err = juror.Vote(ctx, id.Hex(), "0x12")
	require.ErrorContains(t, err, "must be 32 bytes of hex or no-inputs")
	_, err = juror.Vote(ctx, id.Hex(), other.Hex())
	require.NoError(t, err)
	f.node.Rewind(3661)
	_, err = juror.Vote(ctx, id.Hex(), "")
	require.NoError(t, err, "the journaled vote is revealed")
	_, err = juror.Rule(ctx, id.Hex())
	require.ErrorContains(t, err, "waits until")
	f.node.Rewind(3601)
	_, err = juror.Rule(ctx, id.Hex())
	require.NoError(t, err)
	_, err = client.CloseCase(ctx, id.Hex())
	require.ErrorContains(t, err, "waits until")
	_, err = miner.Appeal(ctx, id.Hex())
	require.NoError(t, err, "the miner's appeal fits its per-job bond budget")
	current, _ := f.node.Case(id)
	require.Equal(t, minerAddress, current.Appellant)
	require.Equal(t, uint8(1), current.Round)
	sent := f.node.Sent()
	require.Equal(t, "jury.appeal", sent[len(sent)-1].Method)
	require.Equal(t, new(big.Int).Mul(current.Fee, big.NewInt(appealSize)).String(), sent[len(sent)-1].Value.String())
}

func TestAMinerBudgetHoldsOneChallengeAndOneAppealPerBondedJob(t *testing.T) {
	gross := sonictest.Wei(100)
	job := marketapi.JobView{ID: common.HexToHash("0x01").Hex(), Bonded: true, RewardWei: gross}
	limit := new(big.Int).Add(challengeBond(gross), appealBond(gross))
	require.Equal(t, sonictest.Wei(80).String(), limit.String(), "5 + 11 fees of 5 S")
	f := newBondedFake(t)
	miner, _ := f.minerDesk("MINER")
	require.NotNil(t, miner.market.budget(t.Context(), job))
}

func TestBondedModeOverrideRefusesEveryDesk(t *testing.T) {
	f := newBondedFake(t)
	previous := bondedModeOverride
	bondedModeOverride = bondedModeRefused
	t.Cleanup(func() { bondedModeOverride = previous })
	cfg, _ := f.minerConfig("REFUSED")
	_, err := OpenMinerDesk(t.Context(), cfg, zerolog.Nop(), sonic.MarketplaceFactory{})
	require.EqualError(t, err, bondedModeRefusedError)
	_, err = OpenProjectDesk(t.Context(), &models.MarketplaceConfig{Sonic: f.sonicConfig(), Rewards: &models.RewardConfig{}}, zerolog.Nop(), sonic.MarketplaceFactory{})
	require.EqualError(t, err, bondedModeRefusedError)
	require.EqualError(t, CheckBondedMode(), bondedModeRefusedError)
}

func TestABondedJobIsPostedOnlyWithItsChallengeAndAppealReserve(t *testing.T) {
	f := newBondedFake(t)
	client, _ := f.projectDesk("CLIENT", "3 S")
	spec := marketapi.JobCommitment{Reward: sonictest.Wei(2), Run: common.HexToHash("0x7e")}
	err := client.market.checkPostingReserve(t.Context(), spec)
	require.EqualError(t, err, "a bonded job of 2 S is posted only with 1.6 S more for a challenge and an appeal of it: rewards.maximumPerRun has 3 S left for this run and the wallet holds 1000 S")
	rich, _ := f.projectDesk("RICH", "3.6 S")
	require.NoError(t, rich.market.checkPostingReserve(t.Context(), spec))
	require.Equal(t, sonictest.Wei(16).String(), new(big.Int).Mul(clientBondReserve(sonictest.Wei(20)), big.NewInt(1)).String(), "16 fees of 1 S")
}

func TestAChallengeByHandIsJournaledForTheClientDutyToAppeal(t *testing.T) {
	f := newBondedFake(t)
	client, clientAddress := f.projectDesk("CLIENT", "50 S")
	id := common.HexToHash("0x11")
	f.challengeableJob(id, clientAddress, common.HexToHash("0xbad"), common.HexToAddress("0x01"), common.HexToAddress("0x02"))
	_, err := client.Challenge(t.Context(), id.Hex(), "0x12")
	require.ErrorContains(t, err, "must be 32 bytes of hex")
	_, err = client.Challenge(t.Context(), id.Hex(), "")
	require.NoError(t, err)
	records, err := client.market.BondedRecords(t.Context())
	require.NoError(t, err)
	require.NotNil(t, records[id.Hex()].Challenged, "the duty appeals an upheld ruling on it")
	require.Equal(t, [32]byte{}, *records[id.Hex()].Challenged)
}
