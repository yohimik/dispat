//go:build !tinygo && !windows

package sonic_test

import (
	"context"
	"fmt"
	"math/big"
	"os"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/accounts/abi/bind/v2"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
)

const (
	anvilChainID          = 31337
	anvilFunds            = "0x3635c9adc5dea00000" // 1000 S
	bondedReleaseSeconds  = 15*86400 + 6*3600
	bondedSeedSeconds     = 86400
	bondedClaimSeconds    = 3600
	bondedRevealSeconds   = 3600
	bondedAppealSeconds   = 86400
	bondedTimeoutSeconds  = 300
	bondedWindowSeconds   = 3600
	bondedDisclosureDelay = 600
	bondedHorizonBlocks   = 300
	bondedSeatLock        = 11
)

// milli is thousandths of S in wei.
func milli(s int64) *big.Int { return new(big.Int).Mul(big.NewInt(s), big.NewInt(1e15)) }

// bondedChain is the real bonded market on an ephemeral Anvil chain: the library, the jury and the marketplace
// deployed in that order from one account, as script/DeployBondedMarket.s.sol does.
type bondedChain struct {
	t        *testing.T
	ctx      context.Context
	rpc      *ethclient.Client
	conf     sonic.Config
	treasury common.Address
	wallets  int
	runs     byte
}

func newBondedChain(t *testing.T, ctx context.Context) *bondedChain {
	t.Helper()
	c := &bondedChain{t: t, ctx: ctx, rpc: localChain(t, ctx), treasury: common.HexToAddress("0x5501")}
	c.conf = sonic.Config{ChainID: anvilChainID, RPCEnv: "SONIC_LOCAL_RPC", MaximumGasWei: milli(1000), JournalDir: t.TempDir()}
	require.NoError(t, os.Chmod(c.conf.JournalDir, 0o700))
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	c.fund(crypto.PubkeyToAddress(key.PublicKey))
	opts := bind.NewKeyedTransactor(key, big.NewInt(anvilChainID))
	opts.Context = ctx
	c.conf.Marketplace = deployMarketplace(t, ctx, opts, c.rpc, c.treasury).Hex()
	return c
}

func (c *bondedChain) call(method string, args ...any) {
	c.t.Helper()
	var response any
	require.NoError(c.t, c.rpc.Client().CallContext(c.ctx, &response, method, args...))
}

func (c *bondedChain) fund(account common.Address) { c.call("anvil_setBalance", account, anvilFunds) }

// pass moves the chain's clock and mines a block at the new time.
func (c *bondedChain) pass(seconds uint64) {
	c.call("evm_increaseTime", seconds)
	c.call("evm_mine")
}

func (c *bondedChain) now() uint64 {
	header, err := c.rpc.HeaderByNumber(c.ctx, nil)
	require.NoError(c.t, err)
	return header.Time
}

// wallet is a funded client with its own key and journal.
func (c *bondedChain) wallet() (*sonic.Client, common.Address) {
	c.t.Helper()
	key, err := crypto.GenerateKey()
	require.NoError(c.t, err)
	address := crypto.PubkeyToAddress(key.PublicKey)
	c.fund(address)
	c.wallets++
	conf := c.conf
	conf.SignerEnv = fmt.Sprintf("LOCAL_BONDED_%d", c.wallets)
	conf.JournalDir = c.t.TempDir()
	require.NoError(c.t, os.Chmod(conf.JournalDir, 0o700))
	c.t.Setenv(conf.SignerEnv, hexutil.Encode(crypto.FromECDSA(key)))
	client, err := sonic.NewClient(c.ctx, conf)
	require.NoError(c.t, err)
	c.t.Cleanup(client.Close)
	return client, address
}

// staked is a wallet with 30 S of free stake.
func (c *bondedChain) staked() (*sonic.Client, common.Address) {
	client, address := c.wallet()
	_, err := client.DepositStake(c.ctx, milli(30000))
	require.NoError(c.t, err)
	return client, address
}

func (c *bondedChain) stake(client *sonic.Client) sonic.StakeStatus {
	status, err := client.StakeStatus(c.ctx, "")
	require.NoError(c.t, err)
	return status
}

func (c *bondedChain) credit(client *sonic.Client, wallet common.Address) *big.Int {
	account, err := client.Account(c.ctx, wallet.Hex())
	require.NoError(c.t, err)
	return account.CreditWei
}

// bondedJob is one 10 S two-miner job at stake multiple 3: both miners commit, the first to paid and the second
// to second; reveals lists which of them disclose.
type bondedJob struct {
	id              common.Hash
	client          *sonic.Client
	miners          []*sonic.Client
	addresses       []common.Address
	paid, second    [32]byte
	firstR, secondR sonic.Result
}

func (c *bondedChain) job(client *sonic.Client, paid, second [32]byte, reveals ...int) *bondedJob {
	c.t.Helper()
	c.runs++
	spec := sonic.JobSpec{Run: [32]byte{c.runs}, Task: [32]byte{2}, Recipe: [32]byte{3}, Policy: [32]byte{4}, Attempt: 1, Timeout: bondedTimeoutSeconds,
		ExpiresAt: c.now() + 4*3600, Matches: 2, MaximumMiners: 2, Reward: milli(10000), Bonded: true, StakeMultiple: 3, ChallengeWindow: bondedWindowSeconds,
		DisclosureWindow: bondedDisclosureDelay}
	raw, _, err := client.OpenJob(c.ctx, spec)
	require.NoError(c.t, err)
	j := &bondedJob{id: common.HexToHash(raw), client: client, paid: paid, second: second}
	for i, digest := range [][32]byte{paid, second} {
		miner, address := c.staked()
		j.miners, j.addresses = append(j.miners, miner), append(j.addresses, address)
		_, err = miner.Claim(c.ctx, j.id)
		require.NoError(c.t, err)
		_, err = client.Confirm(c.ctx, j.id, address.Hex())
		require.NoError(c.t, err)
		result := sonic.Result{JobID: j.id, Digest: digest, Salt: [32]byte{byte(i + 1)}}
		_, err = miner.CommitResult(c.ctx, result)
		require.NoError(c.t, err)
		if i == 0 {
			j.firstR = result
		} else {
			j.secondR = result
		}
	}
	for _, i := range reveals {
		result := j.firstR
		if i == 1 {
			result = j.secondR
		}
		_, err = j.miners[i].Reveal(c.ctx, result)
		require.NoError(c.t, err)
	}
	return j
}

func (c *bondedChain) status(client *sonic.Client, id common.Hash) string {
	job, err := client.Job(c.ctx, id.Hex())
	require.NoError(c.t, err)
	return job.Status
}

// seat has the juror draw the case and claim the round's five seats with its best tickets.
func (c *bondedChain) seat(juror *sonic.Client, id common.Hash) {
	c.t.Helper()
	c.call("anvil_mine", "0x6")
	_, err := juror.Draw(c.ctx, id)
	require.NoError(c.t, err)
	current, err := juror.Case(c.ctx, id)
	require.NoError(c.t, err)
	tickets, err := juror.BestTickets(c.ctx, id, 0, new(big.Int).Mul(current.Fee, big.NewInt(bondedSeatLock)), 5)
	require.NoError(c.t, err)
	require.Len(c.t, tickets, 5)
	for _, ticket := range tickets {
		_, err = juror.ClaimSeat(c.ctx, id, ticket)
		require.NoError(c.t, err)
	}
	c.pass(bondedClaimSeconds)
}

// TestLocalEVMBondedMarket drives the real bonded contracts through the Go client: the deployment check, juror
// bonds, a finalized job, a conviction, a silenced job, a lapsed seed and a bond release, with the amounts of the
// contracts' own tests.
func TestLocalEVMBondedMarket(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	c := newBondedChain(t, ctx)
	client, _ := c.wallet()
	checks, err := client.VerifyDeployment(ctx)
	require.NoError(t, err)
	for _, check := range checks {
		require.True(t, check.IsPassed, "%s: expected %s, found %s", check.Name, check.Expected, check.Found)
	}
	juror, _ := c.staked()
	_, err = juror.DepositStake(ctx, milli(70000))
	require.NoError(t, err)
	_, err = juror.SetJurorBond(ctx, milli(88000))
	require.NoError(t, err, "88 S seats 16 locks of a 10 S job's 5.5 S: DispatJury.admit's pool")
	c.call("anvil_mine", "0x1")
	paid, honest := [32]byte{0xba}, [32]byte{0x90}

	t.Run("FinalizedAfterTheWindow", func(t *testing.T) {
		j := c.job(client, paid, paid, 0, 1)
		_, err := client.Accept(ctx, j.id, paid)
		require.NoError(t, err)
		require.Equal(t, "challengeable", c.status(client, j.id))
		_, err = client.Finalize(ctx, j.id)
		require.Error(t, err, "the payout waits for the challenge window")
		c.pass(bondedWindowSeconds)
		_, err = client.Finalize(ctx, j.id)
		require.NoError(t, err)
		require.Equal(t, milli(3575).String(), c.credit(client, j.addresses[0]).String())
		require.Equal(t, milli(2925).String(), c.credit(client, j.addresses[1]).String())
		require.Equal(t, milli(30000).String(), c.stake(j.miners[0]).FreeWei.String(), "the lock is back")
	})

	t.Run("ChallengeConvicts", func(t *testing.T) {
		j := c.job(client, paid, paid, 0, 1)
		_, err := client.Accept(ctx, j.id, paid)
		require.NoError(t, err)
		challenger, _ := c.wallet()
		_, err = challenger.Challenge(ctx, j.id)
		require.NoError(t, err)
		c.seat(juror, j.id)
		_, err = juror.CommitVote(ctx, j.id, 0, honest)
		require.NoError(t, err, "the first commit seats the jury")
		c.pass(bondedTimeoutSeconds + 3600)
		_, err = juror.RevealVote(ctx, j.id)
		require.NoError(t, err)
		c.pass(bondedRevealSeconds)
		_, err = client.Rule(ctx, j.id)
		require.NoError(t, err)
		c.pass(bondedAppealSeconds)
		_, err = client.CloseCase(ctx, j.id)
		require.NoError(t, err)
		_, err = client.Resolve(ctx, j.id)
		require.NoError(t, err)
		require.Equal(t, "cancelled", c.status(client, j.id))
		require.Equal(t, milli(5000).String(), c.stake(challenger).CreditWei.String(), "a challenger outside the sponsors gets twice its 2.5 S bond")
		require.Equal(t, milli(2500).String(), c.stake(juror).CreditWei.String(), "five winning seats earn a 0.5 S fee each")
		require.Equal(t, milli(19275).String(), c.stake(j.miners[0]).FreeWei.String(), "the convicted first rank loses its 10.725 S lock")
	})

	t.Run("SilencedGrossedUpCharge", func(t *testing.T) {
		j := c.job(client, paid, honest, 0)
		_, err := client.Escalate(ctx, j.id)
		require.Error(t, err, "the silent miner still has its disclosure window")
		c.pass(bondedDisclosureDelay)
		_, err = client.Escalate(ctx, j.id)
		require.NoError(t, err)
		require.Equal(t, "silenced", c.status(client, j.id))
		require.Equal(t, milli(24000).String(), c.stake(j.miners[1]).FreeWei.String(), "the silent rank pays 6 S")
		raw, err := client.Address()
		require.NoError(t, err)
		address := common.HexToAddress(raw)
		before := c.credit(client, address)
		_, err = client.Refund(ctx, j.id.Hex())
		require.NoError(t, err, "the sponsor is refunded at once")
		require.Equal(t, milli(10000).String(), new(big.Int).Sub(c.credit(client, address), before).String())
		treasury := c.credit(client, c.treasury)
		c.pass(bondedWindowSeconds)
		_, err = client.Finalize(ctx, j.id)
		require.NoError(t, err)
		require.Equal(t, milli(3575).String(), c.stake(j.miners[0]).CreditWei.String(), "the discloser's held share")
		require.Equal(t, milli(1925).String(), new(big.Int).Sub(c.credit(client, c.treasury), treasury).String(), "the commission on it")
	})

	t.Run("SeedRescheduledThenLapsed", func(t *testing.T) {
		j := c.job(client, paid, paid, 0, 1)
		_, err := client.Accept(ctx, j.id, paid)
		require.NoError(t, err)
		challenger, _ := c.wallet()
		_, err = challenger.Challenge(ctx, j.id)
		require.NoError(t, err)
		c.call("anvil_mine", hexutil.EncodeUint64(bondedHorizonBlocks))
		_, err = client.Draw(ctx, j.id)
		require.NoError(t, err)
		r, err := client.JuryRound(ctx, j.id, 0)
		require.NoError(t, err)
		require.Equal(t, uint16(1), r.Reschedules, "the seed block's hash is past the horizon")
		c.pass(bondedSeedSeconds)
		_, err = client.Draw(ctx, j.id)
		require.NoError(t, err)
		current, err := client.Case(ctx, j.id)
		require.NoError(t, err)
		require.Equal(t, uint8(sonic.CaseFinal), current.Phase, "a round with no seed after a day lapses")
		_, err = client.Resolve(ctx, j.id)
		require.NoError(t, err)
		require.Equal(t, "accepted", c.status(client, j.id), "the paid digest stands")
		require.Zero(t, c.stake(challenger).CreditWei.Sign(), "and the challenge bond is lost")
	})

	t.Run("ReservationHoldsThePoolUntilTheJobEnds", func(t *testing.T) {
		j := c.job(client, paid, paid, 0, 1)
		reservation, err := client.Reservation(ctx, j.id)
		require.NoError(t, err)
		require.Equal(t, milli(88000).String(), reservation.String(), "a funded 10 S job reserves 176 fees of 0.5 S")
		other, otherAddress := c.wallet()
		head, err := other.Head(ctx)
		require.NoError(t, err)
		capacity, err := other.PoolCapacity(ctx, sonic.CapacityRequest{Client: otherAddress.Hex(), FeeWei: milli(500), CreatedBlock: head + 1})
		require.NoError(t, err)
		require.ErrorContains(t, capacity.Check(), "open bonded jobs reserve 88 S of the 88 S of juror bond", "the client reads what DispatJury.admit measures")
		c.runs++
		spec := sonic.JobSpec{Run: [32]byte{c.runs}, Task: [32]byte{2}, Recipe: [32]byte{3}, Policy: [32]byte{4}, Attempt: 1, Timeout: bondedTimeoutSeconds,
			ExpiresAt: c.now() + 4*3600, Matches: 2, MaximumMiners: 2, Reward: milli(10000), Bonded: true, StakeMultiple: 3, ChallengeWindow: bondedWindowSeconds,
			DisclosureWindow: bondedDisclosureDelay}
		_, _, err = other.OpenJob(ctx, spec)
		require.ErrorIs(t, err, sonic.ErrRejectedEstimate, "the chain refuses a second reservation (ShallowPool)")
		_, err = client.Accept(ctx, j.id, paid)
		require.NoError(t, err)
		c.pass(bondedWindowSeconds)
		_, err = client.Finalize(ctx, j.id)
		require.NoError(t, err)
		reserved, err := client.Reserved(ctx)
		require.NoError(t, err)
		require.Zero(t, reserved.Sign(), "finalize released the reservation")
		raw, _, err := other.OpenJob(ctx, spec)
		require.NoError(t, err, "admitted once the first job ended")
		_, err = other.Cancel(ctx, common.HexToHash(raw))
		require.NoError(t, err)
	})

	t.Run("NeutralEscalationChargesFiveFees", func(t *testing.T) {
		j := c.job(client, paid, honest, 0, 1)
		_, err := client.Escalate(ctx, j.id)
		require.NoError(t, err)
		credit := c.stake(juror).CreditWei
		c.seat(juror, j.id)
		_, err = juror.CommitVote(ctx, j.id, 0, sonic.NoInputs)
		require.NoError(t, err)
		c.pass(bondedTimeoutSeconds + 3600)
		_, err = juror.RevealVote(ctx, j.id)
		require.NoError(t, err)
		c.pass(bondedRevealSeconds)
		_, err = client.Rule(ctx, j.id)
		require.NoError(t, err)
		c.pass(bondedAppealSeconds)
		_, err = client.CloseCase(ctx, j.id)
		require.NoError(t, err)
		_, err = client.Resolve(ctx, j.id)
		require.NoError(t, err)
		require.Equal(t, "cancelled", c.status(client, j.id), "neutral: the sponsors are refunded")
		for _, miner := range j.miners {
			require.Equal(t, milli(28750).String(), c.stake(miner).FreeWei.String(), "half of five fees for every seated seat")
		}
		require.Equal(t, credit.String(), c.stake(juror).CreditWei.String(), "NO_INPUTS seats earn no fee")
		require.Zero(t, c.stake(juror).SeatLockedWei.Sign(), "and get their locks back")
	})

	t.Run("JurorBondReleasedAfterTheDelay", func(t *testing.T) {
		_, err := juror.SetJurorBond(ctx, milli(44000))
		require.NoError(t, err)
		status := c.stake(juror)
		require.Equal(t, milli(44000).String(), status.ReleasingWei.String())
		_, err = juror.ReleaseJurorBond(ctx)
		require.Error(t, err)
		c.pass(bondedReleaseSeconds)
		free := c.stake(juror).FreeWei
		_, err = juror.ReleaseJurorBond(ctx)
		require.NoError(t, err)
		require.Equal(t, milli(44000).String(), new(big.Int).Sub(c.stake(juror).FreeWei, free).String())
	})

	t.Run("WrongJuryFailsTheDeploymentCheck", func(t *testing.T) {
		require.Equal(t, "stake.jury", checks[1].Name)
		jury := checks[1].Found
		c.call("anvil_setCode", jury, "0x6001")
		checks, err := client.VerifyDeployment(ctx)
		require.NoError(t, err)
		failed := map[string]bool{}
		for _, check := range checks {
			failed[check.Name] = !check.IsPassed
		}
		require.True(t, failed["jury code hash"])
		require.True(t, failed["jury.marketplace"], "a jury with other code does not answer its wiring reads")
		require.False(t, failed["stake.jury"])
	})
}
