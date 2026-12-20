//go:build !tinygo

package sonic

import (
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

// pinnedMarket is a client and three miners of pinned jobs on the fake chain, which follows DispatMarketplace,
// DispatEscrow and DispatReputation for unbonded jobs.
type pinnedMarket struct {
	t      *testing.T
	node   *sonictest.Node
	client *Client
	miners []*Client
	at     []common.Address
	id     [32]byte
}

func newPinnedMarket(t *testing.T) *pinnedMarket {
	t.Helper()
	node, url := fakeChain(t)
	m := &pinnedMarket{t: t, node: node}
	m.client, _ = fakeWallet(t, node, url, "CLIENT")
	for _, name := range []string{"FIRST", "SECOND", "THIRD"} {
		miner, address := fakeWallet(t, node, url, name)
		m.miners, m.at = append(m.miners, miner), append(m.at, address)
	}
	return m
}

func pinnedSpec(reward *big.Int, matches, maximum uint8, partition uint32, attempt uint8) JobSpec {
	return JobSpec{Reward: reward, Matches: matches, MaximumMiners: maximum, Timeout: 60, Attempt: attempt, Partition: partition,
		ExpiresAt: uint64(time.Now().Add(time.Hour).Unix()), Run: common.HexToHash("0x7e"), Task: common.HexToHash("0x7a"),
		Recipe: common.HexToHash("0x7f"), Policy: common.HexToHash("0x70")}
}

func (m *pinnedMarket) open(spec JobSpec) error {
	id, _, err := m.client.OpenJob(WithBudget(m.t.Context(), common.Hash(spec.Run).Hex(), sonictest.Wei(50)), spec)
	if err == nil {
		m.id = common.HexToHash(id)
	}
	return err
}

// join has miner i claim, get confirmed and commit digest.
func (m *pinnedMarket) join(i int, digest common.Hash) {
	t, ctx := m.t, m.t.Context()
	_, err := m.miners[i].Claim(WithBudget(ctx, "miner", nil), m.id)
	require.NoError(t, err)
	_, err = m.client.Confirm(WithBudget(ctx, "0x7e", sonictest.Wei(50)), m.id, m.at[i].Hex())
	require.NoError(t, err)
	_, err = m.miners[i].CommitResult(WithBudget(ctx, "miner", nil), Result{JobID: m.id, Digest: digest, Salt: common.HexToHash("0x5a")})
	require.NoError(t, err)
}

func (m *pinnedMarket) reveal(i int, digest common.Hash) {
	_, err := m.miners[i].Reveal(WithBudget(m.t.Context(), "miner", nil), Result{JobID: m.id, Digest: digest, Salt: common.HexToHash("0x5a")})
	require.NoError(m.t, err)
}

func (m *pinnedMarket) account(i int) Account {
	account, err := m.client.Account(m.t.Context(), m.at[i].Hex())
	require.NoError(m.t, err)
	return account
}

func (m *pinnedMarket) clientAccount() Account {
	account, err := m.client.Account(m.t.Context(), "")
	require.NoError(m.t, err)
	return account
}

func (m *pinnedMarket) credits(address common.Address) string {
	return m.node.Stake(address).EscrowCredits.ToInt().String()
}

func TestPinnedQuorumIsPaidFiftyFiveFortyFiveAndScoresBothRoles(t *testing.T) {
	m := newPinnedMarket(t)
	paid := common.HexToHash("0x900d")
	require.NoError(t, m.open(pinnedSpec(sonictest.Wei(10), 2, 2, 0, 1)))
	m.join(0, paid)
	m.join(1, paid)
	m.reveal(0, paid)
	m.reveal(1, paid)
	_, err := m.client.Accept(WithBudget(t.Context(), "0x7e", sonictest.Wei(50)), m.id, paid)
	require.NoError(t, err)
	// Escrow.t.sol testFuzzTwoPartitionsConserveCreditsAndFee: 35 % commission, net split 55/45.
	require.Equal(t, milli(3500).String(), m.credits(sonictest.TreasuryAddress))
	require.Equal(t, milli(3575).String(), m.credits(m.at[0]))
	require.Equal(t, milli(2925).String(), m.credits(m.at[1]))
	// Reputation.t.sol testPointsFollowTheSettledRewardAndTheDailyPeerCap: three points at most per task.
	for i := range 2 {
		require.Equal(t, uint8(3), m.account(i).MinerScore)
		require.Equal(t, uint64(1), m.account(i).CompletedTasks)
	}
	client := m.clientAccount()
	require.Equal(t, uint8(3), client.ClientScore, "the client scores the task once, for its first ranked miner")
	require.Equal(t, uint64(1), client.ClientCompletedTasks)
}

func TestPinnedTrioIsPaidFortyThirtyFiveTwentyFive(t *testing.T) {
	m := newPinnedMarket(t)
	paid := common.HexToHash("0x900d")
	require.NoError(t, m.open(pinnedSpec(sonictest.Wei(10), 3, 3, 0, 1)))
	for i := range 3 {
		m.join(i, paid)
	}
	for i := range 3 {
		m.reveal(i, paid)
	}
	_, err := m.miners[2].Accept(WithBudget(t.Context(), "miner", nil), m.id, paid)
	require.NoError(t, err, "anyone settles a disclosed quorum")
	require.Equal(t, milli(2600).String(), m.credits(m.at[0]))
	require.Equal(t, milli(2275).String(), m.credits(m.at[1]))
	require.Equal(t, milli(1625).String(), m.credits(m.at[2]))
}

func TestPinnedDisagreementAdmitsAThirdMinerAndChargesTheOutvotedOne(t *testing.T) {
	m := newPinnedMarket(t)
	paid, other := common.HexToHash("0x900d"), common.HexToHash("0xbad")
	require.NoError(t, m.open(pinnedSpec(sonictest.Wei(10), 2, 3, 0, 1)))
	m.join(0, paid)
	_, err := m.miners[2].Claim(WithBudget(t.Context(), "miner", nil), m.id)
	require.NoError(t, err)
	m.join(1, other)
	_, err = m.client.Confirm(WithBudget(t.Context(), "0x7e", sonictest.Wei(50)), m.id, m.at[2].Hex())
	require.Error(t, err, "a slot beyond the quorum opens only for a recorded disagreement")
	_, err = m.miners[0].RecordDisagreement(WithBudget(t.Context(), "miner", nil), m.id)
	require.Error(t, err, "only the client records a disagreement")
	_, err = m.client.RecordDisagreement(WithBudget(t.Context(), "0x7e", sonictest.Wei(50)), m.id)
	require.NoError(t, err)
	_, err = m.client.RecordDisagreement(WithBudget(t.Context(), "0x7e", sonictest.Wei(50)), m.id)
	require.Error(t, err, "once")
	_, err = m.client.Confirm(WithBudget(t.Context(), "0x7e", sonictest.Wei(50)), m.id, m.at[2].Hex())
	require.NoError(t, err)
	_, err = m.miners[2].CommitResult(WithBudget(t.Context(), "miner", nil), Result{JobID: m.id, Digest: paid, Salt: common.HexToHash("0x5a")})
	require.NoError(t, err)
	for i, digest := range []common.Hash{paid, other, paid} {
		m.reveal(i, digest)
	}
	_, err = m.client.Accept(WithBudget(t.Context(), "0x7e", sonictest.Wei(50)), m.id, paid)
	require.NoError(t, err)
	require.Equal(t, milli(3575).String(), m.credits(m.at[0]))
	require.Equal(t, milli(2925).String(), m.credits(m.at[2]), "the matching third miner takes the second rank")
	require.Equal(t, "0", m.credits(m.at[1]))
	require.Equal(t, uint8(0), m.account(1).MinerScore, "an outvoted result costs a timeout")
	require.Equal(t, uint8(3), m.clientAccount().ClientScore, "a confirmed disagreement costs the client nothing")
}

func TestPinnedRefutedDisagreementPaysOnlyTheFirstCommittersAndChargesTheClient(t *testing.T) {
	m := newPinnedMarket(t)
	paid := common.HexToHash("0x900d")
	require.NoError(t, m.open(pinnedSpec(sonictest.Wei(10), 2, 3, 0, 1)))
	m.join(0, paid)
	m.join(1, paid)
	_, err := m.client.RecordDisagreement(WithBudget(t.Context(), "0x7e", sonictest.Wei(50)), m.id)
	require.NoError(t, err)
	m.join(2, paid)
	for i := range 3 {
		m.reveal(i, paid)
	}
	_, err = m.client.Accept(WithBudget(t.Context(), "0x7e", sonictest.Wei(50)), m.id, paid)
	require.NoError(t, err)
	require.Equal(t, milli(3575).String(), m.credits(m.at[0]))
	require.Equal(t, milli(2925).String(), m.credits(m.at[1]))
	require.Equal(t, "0", m.credits(m.at[2]), "a wallet admitted on a false claim recovers nothing")
	require.Equal(t, uint8(0), m.account(2).MinerScore)
	// The client's two-point charge lands before its task points: max(0, 0-2) + 3.
	require.Equal(t, uint8(3), m.clientAccount().ClientScore)
}

func TestPinnedClientDisputesAPaidMinerOnceWithinSevenDays(t *testing.T) {
	m := newPinnedMarket(t)
	paid := common.HexToHash("0x900d")
	require.NoError(t, m.open(pinnedSpec(sonictest.Wei(10), 2, 2, 0, 1)))
	m.join(0, paid)
	m.join(1, paid)
	m.reveal(0, paid)
	m.reveal(1, paid)
	budget := WithBudget(t.Context(), "0x7e", sonictest.Wei(50))
	evidence := common.HexToHash("0xe1")
	_, err := m.client.Dispute(budget, m.id, m.at[0].Hex(), evidence)
	require.Error(t, err, "only a paid job can be disputed")
	_, err = m.client.Accept(budget, m.id, paid)
	require.NoError(t, err)
	_, err = m.client.Dispute(budget, m.id, m.at[2].Hex(), evidence)
	require.Error(t, err, "a miner that was not paid this digest")
	_, err = m.client.Dispute(budget, m.id, m.at[0].Hex(), [32]byte{})
	require.Error(t, err, "evidence is required")
	_, err = m.client.Dispute(budget, m.id, m.at[0].Hex(), evidence)
	require.NoError(t, err)
	_, err = m.client.Dispute(budget, m.id, m.at[0].Hex(), evidence)
	require.Error(t, err, "once per miner")
	require.Equal(t, uint8(1), m.account(0).MinerScore, "a dispute costs what a timeout costs")
	require.Equal(t, milli(3575).String(), m.credits(m.at[0]), "and moves no money")
	require.Equal(t, uint64(1), m.clientAccount().ClientDisputes, "and counts publicly against the client")
	m.node.Rewind(7 * 86400)
	_, err = m.client.Dispute(budget, m.id, m.at[1].Hex(), evidence)
	require.Error(t, err, "the dispute window is seven days")
}

func TestPinnedExcusedFailureLeavesWithoutPenaltyAndTheSponsorWithdraws(t *testing.T) {
	m := newPinnedMarket(t)
	require.NoError(t, m.open(pinnedSpec(sonictest.Wei(10), 1, 1, 0, 1)))
	ctx, budget := t.Context(), WithBudget(t.Context(), "0x7e", sonictest.Wei(50))
	_, err := m.miners[0].Claim(WithBudget(ctx, "miner", nil), m.id)
	require.NoError(t, err)
	_, err = m.client.Confirm(budget, m.id, m.at[0].Hex())
	require.NoError(t, err)
	_, err = m.client.ExcuseFailure(budget, m.id, m.at[0].Hex())
	require.Error(t, err, "only a reported failure is excused")
	_, err = m.client.WithdrawFunding(budget, m.id)
	require.Error(t, err, "a confirmed miner holds the escrow")
	_, err = m.miners[0].ReportFailure(WithBudget(ctx, "miner", nil), m.id, common.HexToHash("0xe1"))
	require.NoError(t, err)
	_, err = m.client.ExcuseFailure(budget, m.id, m.at[0].Hex())
	require.NoError(t, err)
	require.Equal(t, uint8(0), m.account(0).MinerScore)
	_, err = m.miners[0].TimeoutAssignment(WithBudget(ctx, "miner", nil), m.id, m.at[0].Hex())
	require.Error(t, err, "an excused miner holds no slot to time out")
	_, err = m.miners[1].WithdrawFunding(WithBudget(ctx, "miner", nil), m.id)
	require.Error(t, err, "only a sponsor takes a deposit back")
	_, err = m.client.WithdrawFunding(budget, m.id)
	require.NoError(t, err)
	require.Equal(t, sonictest.Wei(10).String(), m.clientAccount().CreditWei.String())
	_, err = m.miners[1].Claim(WithBudget(ctx, "miner", nil), m.id)
	require.Error(t, err, "an emptied job is no longer funded")
}

func TestPinnedSilentMinerTimesOutForTwoPoints(t *testing.T) {
	m := newPinnedMarket(t)
	paid := common.HexToHash("0x900d")
	for partition := range uint32(2) {
		require.NoError(t, m.open(pinnedSpec(sonictest.Wei(10), 1, 1, partition, 1)))
		m.join(0, paid)
		m.reveal(0, paid)
		_, err := m.client.Accept(WithBudget(t.Context(), "0x7e", sonictest.Wei(50)), m.id, paid)
		require.NoError(t, err)
	}
	require.Equal(t, uint8(3), m.account(0).MinerScore, "a task group scores once, whatever its partitions")
	require.NoError(t, m.open(pinnedSpec(sonictest.Wei(10), 1, 1, 2, 1)))
	_, err := m.miners[0].Claim(WithBudget(t.Context(), "miner", nil), m.id)
	require.NoError(t, err)
	_, err = m.client.Confirm(WithBudget(t.Context(), "0x7e", sonictest.Wei(50)), m.id, m.at[0].Hex())
	require.NoError(t, err)
	_, err = m.client.TimeoutAssignment(WithBudget(t.Context(), "0x7e", sonictest.Wei(50)), m.id, m.at[0].Hex())
	require.Error(t, err, "not before the deadline")
	m.node.Rewind(61)
	_, err = m.client.TimeoutAssignment(WithBudget(t.Context(), "0x7e", sonictest.Wei(50)), m.id, m.at[0].Hex())
	require.NoError(t, err)
	require.Equal(t, uint8(1), m.account(0).MinerScore)
}

func TestPinnedPartitionsTakeAttemptsInOrderAndCarryTheCommissionRemainder(t *testing.T) {
	m := newPinnedMarket(t)
	odd := new(big.Int).Add(sonictest.Wei(1), big.NewInt(1))
	require.NoError(t, m.open(pinnedSpec(odd, 1, 1, 0, 1)))
	first := m.id
	require.Error(t, m.open(pinnedSpec(odd, 1, 1, 0, 2)), "not while the last attempt is open")
	_, err := m.client.Cancel(WithBudget(t.Context(), "0x7e", sonictest.Wei(50)), first)
	require.NoError(t, err)
	require.Error(t, m.open(pinnedSpec(odd, 1, 1, 0, 3)), "attempts follow each other")
	require.NoError(t, m.open(pinnedSpec(odd, 1, 1, 0, 2)))
	paid := common.HexToHash("0x900d")
	ids := [][32]byte{m.id}
	for partition := range uint32(2) {
		require.NoError(t, m.open(pinnedSpec(odd, 1, 1, partition+1, 1)))
		ids = append(ids, m.id)
	}
	for _, id := range ids {
		m.id = id
		m.join(0, paid)
		m.reveal(0, paid)
		_, err := m.client.Accept(WithBudget(t.Context(), "0x7e", sonictest.Wei(50)), id, paid)
		require.NoError(t, err)
	}
	m.id = ids[0]
	require.Error(t, m.open(pinnedSpec(odd, 1, 1, 0, 3)), "a paid partition takes no further attempt")
	// Three settlements of 1 S + 1 wei: 3 x 0.35 S and 3 x 3500/10000 wei carried into one more wei.
	commission := new(big.Int).Add(new(big.Int).Mul(big.NewInt(105), big.NewInt(1e16)), big.NewInt(1))
	require.Equal(t, commission.String(), m.credits(sonictest.TreasuryAddress))
	require.Equal(t, uint64(1), m.clientAccount().ClientCompletedTasks)
}

func TestPinnedMinimumReputationKeepsNewMinersOut(t *testing.T) {
	m := newPinnedMarket(t)
	spec := pinnedSpec(sonictest.Wei(10), 1, 1, 0, 1)
	spec.MinimumReputation = 1
	require.NoError(t, m.open(spec))
	_, err := m.miners[0].Claim(WithBudget(t.Context(), "miner", nil), m.id)
	require.Error(t, err, "a miner of score 0 is ineligible for a job that asks for 1")
}
