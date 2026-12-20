//go:build !tinygo && !windows

package cli

import (
	"bytes"
	"math/big"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

type bondedCLI struct {
	t              *testing.T
	node           *sonictest.Node
	cfg            *config.File
	miner, project common.Address
	output         bytes.Buffer
}

func newBondedCLI(t *testing.T) *bondedCLI {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	c := &bondedCLI{t: t, node: sonictest.New()}
	server, err := c.node.Serve()
	require.NoError(t, err)
	t.Cleanup(server.Close)
	t.Setenv("CLI_SONIC_RPC", server.URL)
	c.miner, c.project = c.key("CLI_MINER_KEY"), c.key("CLI_PROJECT_KEY")
	network := func(signer string) *public.SonicConfig {
		return &public.SonicConfig{ChainID: sonictest.ChainID, RPCEnv: "CLI_SONIC_RPC", SignerEnv: signer, Marketplace: sonictest.MarketAddress.Hex()}
	}
	c.cfg = &config.File{
		Miner:     &public.MinerConfig{Sonic: network("CLI_MINER_KEY"), Economics: &public.MinerEconomics{MaximumGasPerAttempt: "1 S"}},
		Execution: &public.ExecutionConfig{Decentralized: &public.MarketplaceConfig{Sonic: network("CLI_PROJECT_KEY"), Rewards: &public.RewardConfig{PerTask: "10 S", MaximumPerRun: "50 S", MaximumGasPerRun: "1 S"}}},
	}
	return c
}

func (c *bondedCLI) key(env string) common.Address {
	key, err := crypto.GenerateKey()
	require.NoError(c.t, err)
	c.t.Setenv(env, hexutil.Encode(crypto.FromECDSA(key)))
	address := crypto.PubkeyToAddress(key.PublicKey)
	c.node.Fund(address, sonictest.Wei(1000))
	return address
}

// run runs one command line and returns its log and error; a word "--reward=X" sets the flag.
func (c *bondedCLI) run(words ...string) (string, error) {
	c.output.Reset()
	inv := sonicInvocation{}
	for _, word := range words {
		if reward, ok := strings.CutPrefix(word, "--reward="); ok {
			inv.reward = reward
			continue
		}
		inv.args = append(inv.args, word)
	}
	err := runSonicCommand(c.t.Context(), inv, c.cfg, zerolog.New(&c.output))
	return c.output.String(), err
}

func TestBondedCommandLinesAreCheckedBeforeTheChain(t *testing.T) {
	c := newBondedCLI(t)
	for _, line := range [][]string{
		{"miner", "stake"}, {"miner", "stake", "deposit"}, {"miner", "stake", "withdraw", "a", "b"}, {"miner", "stake", "lend", "1 S"},
		{"miner", "juror", "bond"}, {"miner", "juror", "unbond", "x"}, {"miner", "pool", "x", "y"},
		{"miner", "case", "draw"}, {"miner", "case", "vote", "0x01", "a", "b"}, {"miner", "case", "explode", "0x01"},
		{"marketplace", "case", "claim-seat", "0x01"}, {"marketplace", "stake", "deposit", "1 S"}, {"marketplace", "case", "vote", "0x01", "x"}, {"marketplace", "duty", "now"},
	} {
		_, err := c.run(line...)
		require.ErrorContains(t, err, "usage: dispat", line)
	}
	for _, line := range [][]string{{"marketplace", "juror", "status"}, {"miner", "duty"}, {"miner", "jobs", "--reward=1 S"}} {
		_, err := c.run(line...)
		require.EqualError(t, err, invalidSonicArguments, line)
	}
	err := runSonicCommand(t.Context(), sonicInvocation{args: []string{"miner", "stake", "status"}}, &config.File{}, zerolog.Nop())
	require.EqualError(t, err, missingSonicConfig)
	_, err = c.run("miner", "stake", "deposit", "-1 S")
	require.Error(t, err)
	require.Empty(t, c.node.Methods())
}

func TestMinerStakeAndJurorCommands(t *testing.T) {
	c := newBondedCLI(t)
	log, err := c.run("miner", "stake", "deposit", "20 S")
	require.NoError(t, err)
	require.Contains(t, log, `"message":"stake deposited"`)
	require.Contains(t, log, `"amount":"20 S"`)
	_, err = c.run("miner", "stake", "request-withdraw", "30 S")
	require.ErrorContains(t, err, "exceeds the free stake 20 S")
	log, err = c.run("miner", "juror", "bond", "11 S")
	require.NoError(t, err)
	require.Contains(t, log, "juror bond 11 S holds whole seat locks of a 2 S job with 0 S to spare", "ten 1.1 S locks of the smallest job")
	log, err = c.run("miner", "juror", "status", "--reward=10 S")
	require.NoError(t, err)
	require.Contains(t, log, `"seatLock":"5.5 S"`, "a 10 S reward's fee is 0.5 S and a seat locks 11 fees")
	require.Contains(t, log, `"tickets":2`)
	require.Contains(t, log, `"openCases":0`)
	require.Contains(t, log, "seats that revealed a vote among seats seated")
	require.Contains(t, log, `"level":"warn"`)
	require.Contains(t, log, "juror bond 11 S holds whole seat locks of a 10 S job with 0 S to spare, below the 1.5 S a seat claims at least")
	log, err = c.run("miner", "juror", "status", "--reward=9 S")
	require.NoError(t, err)
	require.Contains(t, log, "juror bond 11 S holds whole seat locks of a 9 S job with 1.1 S to spare, below the 1.35 S a seat claims at least", "two 4.95 S locks leave 1.1 S, below three 0.45 S fees")
	log, err = c.run("miner", "juror", "status", "--reward=8 S")
	require.NoError(t, err)
	require.NotContains(t, log, "to spare", "11 S holds two 4.4 S locks and 2.2 S, above the 1.2 S floor")
	log, err = c.run("miner", "stake", "status")
	require.NoError(t, err)
	require.Contains(t, log, `"free":"9 S"`)
	require.Contains(t, log, `"jurorBond":"11 S"`)
	require.Contains(t, log, `"unbondingDelay":"504h0m0s"`)
	log, err = c.run("miner", "juror", "unbond")
	require.NoError(t, err)
	require.Contains(t, log, `"releasingBond":"11 S"`, "a cut bond is releasing, not free")
	require.Contains(t, log, `"releaseAt"`)
	_, err = c.run("miner", "stake", "request-withdraw", "20 S")
	require.ErrorContains(t, err, "exceeds the free stake 9 S")
	_, err = c.run("miner", "juror", "release")
	require.ErrorContains(t, err, "juror release of 11 S is due at")
	c.node.Rewind(15*86400 + 6*3600)
	log, err = c.run("miner", "juror", "release")
	require.NoError(t, err)
	require.Contains(t, log, "released juror bond returned to free stake")
	_, err = c.run("miner", "juror", "release")
	require.ErrorContains(t, err, "juror release has nothing to release")
	_, err = c.run("miner", "stake", "request-withdraw", "20 S")
	require.NoError(t, err)
	_, err = c.run("miner", "stake", "withdraw")
	require.ErrorContains(t, err, "stake withdraw has nothing to pay yet: 20 S unbonds at")
	log, err = c.run("miner", "stake", "status", c.miner.Hex())
	require.NoError(t, err)
	require.Contains(t, log, `"unbonding":"20 S"`)
	require.Contains(t, log, `"unbondsAt"`)
	require.Equal(t, []string{"stake.deposit", "stake.setJurorBond", "stake.setJurorBond", "stake.releaseJurorBond", "stake.requestWithdraw"}, c.node.Methods())
}

func TestPoolCommandPrintsThePreconditionsAndTheVerdict(t *testing.T) {
	c := newBondedCLI(t)
	log, err := c.run("marketplace", "pool")
	require.Error(t, err, "an empty pool refuses")
	require.Contains(t, log, `"verdict":"refused"`)
	require.Contains(t, log, `"seatLock":"5.5 S"`, "the configured 10 S per task")
	for i := range 40 {
		c.node.Bond(common.BigToAddress(big.NewInt(int64(1000+i))), sonictest.Wei(11))
	}
	log, err = c.run("marketplace", "pool", "--reward=10 S")
	require.ErrorContains(t, err, "holds 0 dependable seat-equivalents")
	require.Contains(t, log, `"otherTickets":80`, "bond younger than three days is not dependable")
	c.node.Rewind(4 * 86400)
	log, err = c.run("marketplace", "pool", "--reward=10 S")
	require.NoError(t, err)
	require.Contains(t, log, `"tickets":80`)
	require.Contains(t, log, `"largestWallet":2`)
	require.Contains(t, log, `"wallets":40`)
	require.Contains(t, log, `"verdict":"deep"`, "80 tickets, none above a tenth")
	require.Contains(t, log, "no jury has sat yet")
	log, err = c.run("marketplace", "pool", "--reward=20 S")
	require.ErrorContains(t, err, "the juror pool for this job holds 40 dependable seat-equivalents")
	require.Contains(t, log, `"verdict":"refused"`)
	c.cfg.Execution.Decentralized.Bonded = &public.BondedConfig{AllowShallowPool: true}
	log, err = c.run("marketplace", "pool", "--reward=20 S")
	require.NoError(t, err)
	require.Contains(t, log, `"verdict":"shallow, accepted by allowShallowPool"`)
	_, err = c.run("marketplace", "pool", "--reward=30 S")
	require.ErrorContains(t, err, "holds 0 dependable seat-equivalents", "below 32 no override accepts")
	c.node.Bond(common.BigToAddress(big.NewInt(999)), sonictest.Wei(110))
	log, err = c.run("miner", "pool", "--reward=10 S")
	require.ErrorContains(t, err, "and 20 more that are not, the largest wallet 20")
	require.Contains(t, log, `"tickets":80`)
	require.Empty(t, c.node.Methods(), "the pool check reads only")
}

func TestCaseCommandsWalkAChallengeToItsAppeal(t *testing.T) {
	c := newBondedCLI(t)
	c.node.Bond(c.miner, sonictest.Wei(6))
	id := common.HexToHash("0x0c")
	paid, honest := common.HexToHash("0xbad"), common.HexToHash("0x900d")
	miners := []common.Address{common.HexToAddress("0x01"), common.HexToAddress("0x02")}
	for _, miner := range miners {
		c.node.Deposit(miner, sonictest.Wei(100))
	}
	c.node.AddJob(sonictest.JobOptions{ID: id, Client: c.project, Miners: miners, Reward: (*hexutil.Big)(sonictest.Wei(2)), Status: sonictest.StatusChallengeable, Result: paid, DisclosedAgo: 60})
	job := id.Hex()
	log, err := c.run("marketplace", "case", "status", job)
	require.NoError(t, err)
	require.Contains(t, log, `"status":"challengeable"`)
	require.Contains(t, log, `"next":""`)
	require.Contains(t, log, `"challengeEnd"`)
	_, err = c.run("marketplace", "case", "finalize", job)
	require.ErrorContains(t, err, "is open until")
	log, err = c.run("marketplace", "case", "challenge", job)
	require.NoError(t, err)
	require.Contains(t, log, `"step":"challenge"`)
	_, err = c.run("miner", "case", "draw", job)
	require.ErrorContains(t, err, "is not mined yet")
	log, err = c.run("miner", "case", "next", job)
	require.NoError(t, err)
	require.Contains(t, log, "no step of this bonded job is due now")
	c.node.Mine(6)
	log, err = c.run("miner", "case", "next", job)
	require.NoError(t, err)
	require.Contains(t, log, `"step":"draw"`)
	log, err = c.run("miner", "case", "claim-seat", job)
	require.NoError(t, err)
	require.Contains(t, log, `"seats":5`)
	log, err = c.run("miner", "juror", "status")
	require.NoError(t, err)
	require.Contains(t, log, `"phase":"claiming"`)
	require.Contains(t, log, `"seatsHeld":5`)
	c.node.Rewind(3601)
	_, err = c.run("marketplace", "case", "seat", job)
	require.NoError(t, err)
	_, err = c.run("miner", "case", "vote", job)
	require.EqualError(t, err, "the commit window is open: pass the digest your re-execution produced, or no-inputs")
	log, err = c.run("miner", "case", "vote", job, honest.Hex())
	require.NoError(t, err)
	require.Contains(t, log, "its salt is journaled")
	c.node.Rewind(3661)
	log, err = c.run("miner", "case", "vote", job)
	require.NoError(t, err)
	require.Contains(t, log, "journaled juror vote revealed")
	c.node.Rewind(3601)
	_, err = c.run("marketplace", "case", "rule", job)
	require.NoError(t, err)
	log, err = c.run("marketplace", "case", "status", job)
	require.NoError(t, err)
	require.Contains(t, log, `"phase":"ruled"`)
	_, err = c.run("marketplace", "case", "close", job)
	require.ErrorContains(t, err, "waits until")
	_, err = c.run("miner", "case", "appeal", job)
	require.ErrorContains(t, err, "sat in the first round")
	_, err = c.run("marketplace", "case", "appeal", job)
	require.NoError(t, err)
	log, err = c.run("marketplace", "case", "status", job)
	require.NoError(t, err)
	require.Contains(t, log, `"phase":"seeding"`)
	require.Contains(t, log, `"round":1`)
	_, err = c.run("marketplace", "case", "resolve", job)
	require.ErrorContains(t, err, "is seeding; this step needs it final")
	_, err = c.run("marketplace", "case", "expire", job)
	require.ErrorContains(t, err, "is disputed; this step needs it open")
	_, err = c.run("marketplace", "case", "escalate", job)
	require.ErrorContains(t, err, "is disputed; this step needs it open")
}
