//go:build !tinygo && !windows

package mining

import (
	"bytes"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

const (
	pinnedRunID          = "0x7e"
	pinnedTimeoutSeconds = 60
	pinnedLifetime       = time.Hour
	pinnedExpirySeconds  = 3601
	// bondedDisclosureSeconds passes the fake's ten-minute disclosure window of an open bonded job.
	bondedDisclosureSeconds = 601
)

// pinnedChain is a project's marketplace and three miners' clients on the stateful fake chain.
type pinnedChain struct {
	f       *bondedFake
	project *marketplace
	miners  []*sonic.Client
	at      []common.Address
}

func newPinnedChain(t *testing.T) *pinnedChain {
	f := newBondedFake(t)
	project, _ := f.projectDesk("PROJECT", "50 S")
	c := &pinnedChain{f: f, project: project.market}
	for _, name := range []string{"FIRST", "SECOND", "THIRD"} {
		cfg, address := f.minerConfig(name)
		network := minerNetwork(cfg)
		gas, err := models.ParseSonicAmount(cfg.Economics.MaximumGasPerAttempt)
		if err != nil {
			t.Fatal(err)
		}
		miner, err := sonic.NewClient(t.Context(), sonic.Config{
			ChainID: network.ChainID, Marketplace: network.Marketplace, RPCEnv: network.RPCEnv,
			SignerEnv: network.SignerEnv, MaximumGasWei: gas, Log: zerolog.Nop(),
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(miner.Close)
		c.miners, c.at = append(c.miners, miner), append(c.at, address)
	}
	return c
}

// open places a pinned job of 10 S that needs matches of maximum miners.
func (c *pinnedChain) open(partition uint32, matches, maximum uint8) common.Hash {
	t := c.f.t
	spec := marketapi.JobCommitment{Reward: sonictest.Wei(10), Matches: matches, MaximumMiners: maximum, Timeout: pinnedTimeoutSeconds, Attempt: 1, Partition: partition,
		ExpiresAt: uint64(time.Now().Add(pinnedLifetime).Unix()), Run: common.HexToHash(pinnedRunID), Task: common.HexToHash("0x7a"),
		Recipe: common.HexToHash("0x7f"), Policy: common.HexToHash("0x70")}
	id, _, err := c.project.client.OpenJob(sonic.WithBudget(t.Context(), pinnedRunID, c.project.rewardBudget), spec)
	require.NoError(t, err)
	return common.HexToHash(id)
}

// confirm has miner i claim the job and the project confirm it.
func (c *pinnedChain) confirm(id common.Hash, i int) {
	t := c.f.t
	_, err := c.miners[i].Claim(sonic.WithBudget(t.Context(), "miner", nil), id)
	require.NoError(t, err)
	require.NoError(t, c.project.Confirm(t.Context(), id.Hex(), c.at[i].Hex()))
}

// commit has confirmed miner i commit and reveal a digest.
func (c *pinnedChain) commit(id common.Hash, i int, digest common.Hash, isRevealed bool) {
	t := c.f.t
	result := sonic.Result{JobID: id, Digest: digest, Salt: common.HexToHash("0x5a")}
	_, err := c.miners[i].CommitResult(sonic.WithBudget(t.Context(), "miner", nil), result)
	require.NoError(t, err)
	if !isRevealed {
		return
	}
	_, err = c.miners[i].Reveal(sonic.WithBudget(t.Context(), "miner", nil), result)
	require.NoError(t, err)
}

func (c *pinnedChain) score(i int) uint8 {
	account, err := c.project.client.Account(c.f.t.Context(), c.at[i].Hex())
	require.NoError(c.f.t, err)
	return account.MinerScore
}

func (c *pinnedChain) status(id common.Hash) string {
	status, _, err := c.project.Settlement(c.f.t.Context(), id.Hex())
	require.NoError(c.f.t, err)
	return status
}

func TestThePinnedChainStepsOfAProjectReachTheContractOnlyWhenTheyHold(t *testing.T) {
	c := newPinnedChain(t)
	ctx := t.Context()
	unknown := common.HexToHash("0x0dd").Hex()
	for name, step := range map[string]func() error{
		"dispute":      func() error { return c.project.Dispute(ctx, unknown, c.at[0].Hex(), [32]byte{1}) },
		"timeout":      func() error { return c.project.TimeoutAssignment(ctx, unknown, c.at[0].Hex()) },
		"disagreement": func() error { return c.project.RecordDisagreement(ctx, unknown) },
		"expire":       func() error { return c.project.Expire(ctx, unknown) },
	} {
		require.ErrorIs(t, step(), sonic.ErrUnknownJob, name)
	}
	require.EqualError(t, c.project.ExcuseFailure(ctx, unknown, c.at[0].Hex(), [32]byte{1}), evidenceMismatchError, "an unknown job has no reported failure")
	require.Empty(t, c.f.node.Methods(), "no step on an unknown job is signed")

	failed := c.open(0, 1, 1)
	c.confirm(failed, 0)
	evidence := common.HexToHash("0xe1")
	require.EqualError(t, c.project.ExcuseFailure(ctx, failed.Hex(), c.at[0].Hex(), evidence), evidenceMismatchError, "no failure is reported yet")
	_, err := c.miners[0].ReportFailure(sonic.WithBudget(ctx, "miner", nil), failed, evidence)
	require.NoError(t, err)
	require.EqualError(t, c.project.ExcuseFailure(ctx, failed.Hex(), c.at[0].Hex(), common.HexToHash("0xe2")), evidenceMismatchError, "the evidence is another outcome")
	require.NoError(t, c.project.ExcuseFailure(ctx, failed.Hex(), c.at[0].Hex(), evidence))
	require.Zero(t, c.score(0), "an excused failure costs nothing")

	silent := c.open(1, 1, 1)
	c.confirm(silent, 1)
	require.ErrorIs(t, c.project.TimeoutAssignment(ctx, silent.Hex(), c.at[1].Hex()), sonic.ErrRejectedEstimate, "not before the miner's deadline")
	c.f.node.Rewind(pinnedTimeoutSeconds + 1)
	require.NoError(t, c.project.TimeoutAssignment(ctx, silent.Hex(), c.at[1].Hex()))

	paid, other := common.HexToHash("0x900d"), common.HexToHash("0xbad")
	split := c.open(2, 2, 3)
	c.confirm(split, 0)
	c.commit(split, 0, paid, false)
	c.confirm(split, 2)
	c.commit(split, 2, other, false)
	require.NoError(t, c.project.RecordDisagreement(ctx, split.Hex()), "two commitments that may differ admit a third miner")

	accepted := c.open(3, 1, 1)
	c.confirm(accepted, 2)
	c.commit(accepted, 2, paid, true)
	require.ErrorIs(t, c.project.Dispute(ctx, accepted.Hex(), c.at[2].Hex(), evidence), sonic.ErrRejectedEstimate, "only a paid job is disputed")
	require.NoError(t, c.project.Accept(ctx, accepted.Hex(), paid))
	require.NoError(t, c.project.Dispute(ctx, accepted.Hex(), c.at[2].Hex(), evidence))
	require.ErrorIs(t, c.project.Dispute(ctx, accepted.Hex(), c.at[2].Hex(), evidence), sonic.ErrRejectedEstimate, "once per miner")

	elapsed := c.open(4, 1, 1)
	require.ErrorIs(t, c.project.Expire(ctx, elapsed.Hex()), sonic.ErrRejectedEstimate, "not before the job's expiry")
	c.f.node.Rewind(pinnedExpirySeconds)
	require.NoError(t, c.project.Expire(ctx, elapsed.Hex()))
	require.Equal(t, "expired", c.status(elapsed))
	methods := c.f.node.Methods()
	for _, method := range []string{"market.excuseFailure", "market.timeoutAssignment", "market.recordDisagreement", "market.dispute", "market.expire"} {
		require.Contains(t, methods, method)
	}
}

// TestARestartedFirstNodeRecoversOnlyTheEscrowsThatEnded pins RecoverOpened: a job still running is left to its
// expiry (another process may own it), an elapsed one is expired and its deposit taken back, and a journaled job
// the chain never saw is forgotten.
func TestARestartedFirstNodeRecoversOnlyTheEscrowsThatEnded(t *testing.T) {
	c := newPinnedChain(t)
	ctx := t.Context()
	running := c.open(0, 1, 1)
	c.confirm(running, 0)
	elapsed := c.open(1, 1, 1)
	c.f.node.Fail("market.openJob")
	spec := marketapi.JobCommitment{Reward: sonictest.Wei(10), Matches: 1, MaximumMiners: 1, Timeout: pinnedTimeoutSeconds, Attempt: 1, Partition: 2,
		ExpiresAt: uint64(time.Now().Add(pinnedLifetime).Unix()), Run: common.HexToHash(pinnedRunID), Task: common.HexToHash("0x7a"),
		Recipe: common.HexToHash("0x7f"), Policy: common.HexToHash("0x70")}
	lost, _, err := c.project.client.OpenJob(sonic.WithBudget(ctx, pinnedRunID, c.project.rewardBudget), spec)
	require.ErrorIs(t, err, sonic.ErrRejectedEstimate, "journaled, then never mined")
	c.f.node.Fail("")
	opened, err := c.project.client.OpenedJobs(t.Context())
	require.NoError(t, err)
	require.Len(t, opened, 3)

	var logs bytes.Buffer
	log := zerolog.New(&logs).Level(zerolog.DebugLevel)
	c.project.RecoverOpened(ctx, log)
	require.Contains(t, logs.String(), `"job":"`+running.Hex()+`","message":"earlier Sonic job still running"`)
	require.Equal(t, "open", c.status(elapsed), "nothing ends before the expiry")
	c.f.node.Rewind(pinnedExpirySeconds + pinnedTimeoutSeconds)
	logs.Reset()
	c.project.RecoverOpened(ctx, log)
	require.Contains(t, logs.String(), `"job":"`+elapsed.Hex()+`","message":"recovered the escrow of an earlier Sonic job"`)
	require.Equal(t, "expired", c.status(elapsed))
	require.Equal(t, "expired", c.status(running), "an elapsed job with a silent miner is expired too")
	opened, err = c.project.client.OpenedJobs(t.Context())
	require.NoError(t, err)
	require.Empty(t, opened, "the lost job %s is forgotten with the ended ones", lost)
	credit := c.f.node.Stake(c.f.node.Job(elapsed).Client).EscrowCredits.ToInt()
	require.Equal(t, new(big.Int).Mul(sonictest.Wei(10), big.NewInt(2)).String(), credit.String(), "both deposits are back")
}

// TestARecoveredSilencedBondedJobReturnsTheDepositAtOnceAndKeepsTheJobOpenForItsWindow pins Release on a silenced
// bonded job: the sponsors' deposit comes back at once, and the job stays journaled until the challenge window ends.
func TestARecoveredSilencedBondedJobReturnsTheDepositAtOnceAndKeepsTheJobOpenForItsWindow(t *testing.T) {
	f := newBondedFake(t)
	ctx := t.Context()
	project, client := f.projectDesk("PROJECT", "50 S")
	id := common.HexToHash("0x51e")
	miners := []common.Address{common.HexToAddress("0x01"), common.HexToAddress("0x02")}
	for _, miner := range miners {
		f.node.Deposit(miner, sonictest.Wei(100))
	}
	f.node.OpenJob(sonictest.JobOptions{ID: id, Client: client, Reward: (*hexutil.Big)(sonictest.Wei(2))})
	digest := common.HexToHash("0xd1")
	for _, miner := range miners {
		require.NoError(t, f.node.Join(id, miner, digest))
	}
	require.NoError(t, f.node.Reveal(id, miners[0], digest))
	f.node.Rewind(bondedDisclosureSeconds)
	_, err := project.Escalate(ctx, id.Hex())
	require.NoError(t, err)
	require.Equal(t, sonictest.StatusSilenced, f.node.Job(id).Status, "the second miner never disclosed")
	escalated := len(f.node.Methods())
	released, err := project.market.Release(ctx, id.Hex(), false)
	require.NoError(t, err)
	require.False(t, released, "the disclosers' compensation waits for the window")
	require.Equal(t, sonictest.Wei(2).String(), f.node.Stake(client).EscrowCredits.ToInt().String())
	released, err = project.market.Release(ctx, id.Hex(), false)
	require.NoError(t, err)
	require.False(t, released)
	require.Equal(t, []string{"escrow.refund"}, f.node.Methods()[escalated:], "the deposit is taken back once")
}
