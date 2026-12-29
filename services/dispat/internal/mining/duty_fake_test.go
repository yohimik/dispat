//go:build !tinygo && !windows

package mining

import (
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"math/big"
	"slices"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

func countSent(node *sonictest.Node, method string, from common.Address) int {
	return len(slices.DeleteFunc(node.Sent(), func(sent sonictest.Sent) bool { return sent.Method != method || sent.From != from }))
}

// disputedJob places a challengeable job of two staked miners and has a third wallet challenge it.
func disputedJob(t *testing.T, f *bondedFake, id common.Hash, client common.Address, miners ...common.Address) {
	t.Helper()
	f.challengeableJob(id, client, common.HexToHash("0xbad"), miners...)
	watcher, _ := f.projectDesk("WATCHER", "50 S")
	_, err := watcher.Challenge(t.Context(), id.Hex(), "")
	require.NoError(t, err)
}

func (f *bondedFake) minerMarket(name string, isJuror bool) (*marketplace, common.Address) {
	cfg, address := f.minerConfig(name)
	cfg.Juror = isJuror
	chain, err := MinerChain(f.t.Context(), cfg, zerolog.Nop(), sonic.MarketplaceFactory{})
	require.NoError(f.t, err)
	f.t.Cleanup(chain.Close)
	return chain.(*marketplace), address
}

// TestAJurorRestartedBeforeItVotedStillServesItsSeat pins bug B2: the duty loop kept the cases it had found in
// memory only, so a restart after the seed scan and before the commit lost a seat it then missed.
func TestAJurorRestartedBeforeItVotedStillServesItsSeat(t *testing.T) {
	f := newBondedFake(t)
	market, juror := f.minerMarket("JUROR", true)
	id := common.HexToHash("0x0e")
	disputedJob(t, f, id, common.HexToAddress("0xc1"), common.HexToAddress("0x01"), common.HexToAddress("0x02"))
	f.node.Mine(6)
	desk := &Desk{market: market}
	_, err := desk.Draw(t.Context(), id.Hex())
	require.NoError(t, err)
	for key := range jurySize {
		f.node.Seat(id, juror, common.BigToHash(big.NewInt(int64(key+1))))
	}
	f.node.Rewind(3601)
	_, err = desk.Seat(t.Context(), id.Hex())
	require.NoError(t, err)
	first := newDuty(market, minerCapacity{}, &models.MinerConfig{Juror: true}, zerolog.Nop())
	require.NoError(t, first.serveJury(t.Context()))
	require.Zero(t, countSent(f.node, "jury.commitVote", juror), "no announced offer yet and the commit window is far off")
	// The window nears its end; a restarted loop must still know the case.
	_, rounds := f.node.Case(id)
	require.Len(t, rounds, 1)
	report, err := desk.Case(t.Context(), id.Hex())
	require.NoError(t, err)
	f.node.Rewind(report.Round.CommitEnd - unixNow() - uint64(jurorCommitMargin/time.Second/2))
	restarted := newDuty(market, minerCapacity{}, &models.MinerConfig{Juror: true}, zerolog.Nop())
	require.NoError(t, restarted.serveJury(t.Context()))
	require.Equal(t, 1, countSent(f.node, "jury.commitVote", juror), "the restarted juror votes NO_INPUTS before its window closes")
	observedVotes, err := market.client.PendingVotes(t.Context())
	votes := make([]sonic.PendingVote, len(observedVotes))
	for i, observed := range observedVotes {
		votes[i].JobID = common.HexToHash(observed.JobID)
		votes[i].Round = observed.Round
		votes[i].Digest = common.Hash(observed.Digest)
	}
	require.NoError(t, err)
	require.Len(t, votes, 1)
	require.Equal(t, sonic.NoInputs, votes[0].Digest)
}

// TestAMinerDutyDrawsACaseAThirdWalletOpenedOnItsJob: the seed of a case on a job this miner staked on is drawn by
// its own loop, after a restart too, whoever challenged.
func TestAMinerDutyDrawsACaseAThirdWalletOpenedOnItsJob(t *testing.T) {
	f := newBondedFake(t)
	market, miner := f.minerMarket("MINER", false)
	id := common.HexToHash("0x0f")
	disputedJob(t, f, id, common.HexToAddress("0xc1"), miner, common.HexToAddress("0x02"))
	require.NoError(t, market.RememberBonded(t.Context(), id.Hex(), bondedRecord{Location: "dispat-offer:e30"}))
	first := newDuty(market, minerCapacity{}, &models.MinerConfig{}, zerolog.Nop())
	first.sweep(t.Context())
	require.Zero(t, countSent(f.node, "jury.draw", miner), "the seed block is not mined yet")
	require.Equal(t, 1, countSent(f.node, "market.announceInputs", miner), "the miner announces the offer to the jury")
	f.node.Mine(6)
	restarted := newDuty(market, minerCapacity{}, &models.MinerConfig{}, zerolog.Nop())
	restarted.sweep(t.Context())
	require.Equal(t, 1, countSent(f.node, "jury.draw", miner))
	require.Equal(t, 1, countSent(f.node, "market.announceInputs", miner), "a restarted miner does not pay for the announcement again")
	current, _ := f.node.Case(id)
	require.Equal(t, sonictest.PhaseClaiming, current.Phase)
}

// openBondedJob opens a job in its own partition per reward: DispatMarketplace opens the next attempt of a
// partition only after the last one ended.
func openBondedJob(t *testing.T, market *marketplace, reward int64) common.Hash {
	t.Helper()
	spec := marketapi.JobCommitment{Reward: sonictest.Wei(reward), Bonded: true, Matches: 2, MaximumMiners: 2, StakeMultiple: 9, ChallengeWindow: 3600, Timeout: 60, Attempt: 1, Partition: uint32(reward), DisclosureWindow: 900,
		ExpiresAt: uint64(time.Now().Add(time.Hour).Unix()), Run: common.HexToHash("0x7e"), Task: common.HexToHash("0x7a"), Recipe: common.HexToHash("0x7f"), Policy: common.HexToHash("0x70")}
	id, _, err := market.client.OpenJob(sonic.WithBudget(t.Context(), common.Hash(spec.Run).Hex(), market.rewardBudget), spec)
	require.NoError(t, err)
	return common.HexToHash(id)
}

// TestTheClientDutyDrawsACaseOnItsJobAndAppealsAnUpheldChallenge covers the client's duty: it draws a case a
// third wallet opened on its job, and it appeals a ruling that upholds a digest its own re-execution disputed,
// once, also across a restart.
func TestTheClientDutyDrawsACaseOnItsJobAndAppealsAnUpheldChallenge(t *testing.T) {
	f := newBondedFake(t)
	client, clientAddress := f.projectDesk("CLIENT", "50 S")
	_, jurorAddress := f.minerDesk("JUROR")
	// Both jobs stay open together and each reserves 176 juror fees (DispatJury.admit): 17.6 S and 26.4 S.
	f.node.Bond(jurorAddress, sonictest.Wei(44))
	miners := []common.Address{common.HexToAddress("0x01"), common.HexToAddress("0x02")}
	paid, own := common.HexToHash("0xbad"), common.HexToHash("0x900d")
	drawn := openBondedJob(t, client.market, 2)
	f.node.Disclose(drawn, paid, miners, 60)
	watcher, _ := f.projectDesk("WATCHER", "50 S")
	_, err := watcher.Challenge(t.Context(), drawn.Hex(), "")
	require.NoError(t, err)
	client.market.sweepClient(t.Context(), zerolog.Nop())
	require.Zero(t, countSent(f.node, "jury.draw", clientAddress))
	f.node.Mine(6)
	client.market.sweepClient(t.Context(), zerolog.Nop())
	require.Equal(t, 1, countSent(f.node, "jury.draw", clientAddress), "the client draws a case on its job that it did not open")

	appealed := openBondedJob(t, client.market, 3)
	f.node.Disclose(appealed, paid, miners, 60)
	require.NoError(t, client.market.RememberBonded(t.Context(), appealed.Hex(), bondedRecord{Location: "dispat-offer:e30", Challenged: (*[32]byte)(&own)}))
	_, err = client.Challenge(t.Context(), appealed.Hex(), "")
	require.NoError(t, err)
	f.node.Mine(6)
	client.market.sweepClient(t.Context(), zerolog.Nop())
	for key := range jurySize {
		f.node.Seat(appealed, jurorAddress, common.BigToHash(big.NewInt(int64(key+1))))
	}
	f.node.Rewind(3601)
	client.market.sweepClient(t.Context(), zerolog.Nop())
	f.node.Vote(appealed, jurorAddress, paid)
	f.node.Rewind(3660 + 3601)
	client.market.sweepClient(t.Context(), zerolog.Nop())
	current, _ := f.node.Case(appealed)
	require.Equal(t, sonictest.PhaseRuled, current.Phase, "the client rules the round")
	require.Equal(t, [32]byte(paid), current.FirstVerdict)
	network := f.sonicConfig()
	network.SignerEnv = "FAKE_SONIC_KEY_CLIENT"
	restarted, err := OpenChain(t.Context(), &models.MarketplaceConfig{Sonic: network, Rewards: &models.RewardConfig{MaximumPerRun: "50 S", MaximumGasPerRun: "1 S"}}, zerolog.Nop(), sonic.MarketplaceFactory{})
	require.NoError(t, err)
	t.Cleanup(restarted.Close)
	restarted.(*marketplace).sweepClient(t.Context(), zerolog.Nop())
	restarted.(*marketplace).sweepClient(t.Context(), zerolog.Nop())
	require.Equal(t, 1, countSent(f.node, "jury.appeal", clientAddress), "appealed once, after a restart")
	current, _ = f.node.Case(appealed)
	require.Equal(t, clientAddress, current.Appellant)
}

func TestAClientChallengeKeepsAnAppealBondInItsBudget(t *testing.T) {
	f := newBondedFake(t)
	client, clientAddress := f.projectDesk("CLIENT", "1 S")
	id := common.HexToHash("0x10")
	f.challengeableJob(id, clientAddress, common.HexToHash("0xbad"), common.HexToAddress("0x01"), common.HexToAddress("0x02"))
	_, err := client.Challenge(t.Context(), id.Hex(), "")
	require.EqualError(t, err, "a challenge bonds 0.5 S and keeps 1.1 S for an appeal of a ruling that upholds the paid digest: rewards.maximumPerRun has 1 S left for this run and the wallet holds 1000 S")
	require.Empty(t, f.node.Methods())
}
