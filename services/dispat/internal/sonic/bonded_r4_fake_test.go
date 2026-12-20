//go:build !tinygo

package sonic

import (
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common/hexutil"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

// milli is thousandths of S in wei.
func milli(s int64) *big.Int { return new(big.Int).Mul(big.NewInt(s), big.NewInt(1e15)) }

// bondedMarket is a 10 S two-miner bonded job on the fake chain, its client, its miners and a juror whose 88 S
// bond seats 16 locks of 5.5 S: the pool DispatJury.admit asks for.
type bondedMarket struct {
	t                    *testing.T
	node                 *sonictest.Node
	client, first, other *Client
	juror                *Client
	clientAt, firstAt    common.Address
	otherAt, jurorAt     common.Address
	id                   [32]byte
	paid, honest         [32]byte
}

func newBondedMarket(t *testing.T) *bondedMarket {
	t.Helper()
	node, url := fakeChain(t)
	m := &bondedMarket{t: t, node: node, paid: common.HexToHash("0xbad"), honest: common.HexToHash("0x900d")}
	m.client, m.clientAt = fakeWallet(t, node, url, "CLIENT")
	m.first, m.firstAt = fakeWallet(t, node, url, "FIRST")
	m.other, m.otherAt = fakeWallet(t, node, url, "OTHER")
	m.juror, m.jurorAt = fakeWallet(t, node, url, "JUROR")
	node.Bond(m.jurorAt, sonictest.Wei(88))
	node.Deposit(m.firstAt, sonictest.Wei(20))
	node.Deposit(m.otherAt, sonictest.Wei(20))
	return m
}

func (m *bondedMarket) spec(matches uint8, multiple uint8) JobSpec {
	return JobSpec{Reward: sonictest.Wei(10), Bonded: true, Matches: matches, MaximumMiners: matches, StakeMultiple: multiple, ChallengeWindow: 3600, Timeout: 60, Attempt: 1,
		DisclosureWindow: 600, ExpiresAt: uint64(time.Now().Add(time.Hour).Unix()), Run: common.HexToHash("0x7e"), Task: common.HexToHash("0x7a"),
		Recipe: common.HexToHash("0x7f"), Policy: common.HexToHash("0x70")}
}

func (m *bondedMarket) open(spec JobSpec) error {
	id, _, err := m.client.OpenJob(WithBudget(m.t.Context(), common.Hash(spec.Run).Hex(), sonictest.Wei(50)), spec)
	m.id = common.HexToHash(id)
	return err
}

// commit opens the job and has both miners claim, get confirmed and commit, the first to the paid digest and
// the other to the honest one; both commitments close the admission.
func (m *bondedMarket) commit() {
	t, ctx := m.t, m.t.Context()
	require.NoError(t, m.open(m.spec(2, 3)))
	for _, miner := range []*Client{m.first, m.other} {
		_, err := miner.Claim(ctx, m.id)
		require.NoError(t, err)
	}
	for _, miner := range []common.Address{m.firstAt, m.otherAt} {
		_, err := m.client.Confirm(ctx, m.id, miner.Hex())
		require.NoError(t, err)
	}
	_, err := m.first.CommitResult(ctx, Result{JobID: m.id, Digest: m.paid, Salt: common.HexToHash("0x5a")})
	require.NoError(t, err)
	_, err = m.other.CommitResult(ctx, Result{JobID: m.id, Digest: m.honest, Salt: common.HexToHash("0x5b")})
	require.NoError(t, err)
}

// silence has only the first miner disclose and the client escalate past the disclosure window.
func (m *bondedMarket) silence() {
	t, ctx := m.t, m.t.Context()
	m.commit()
	_, err := m.first.Reveal(ctx, Result{JobID: m.id, Digest: m.paid, Salt: common.HexToHash("0x5a")})
	require.NoError(t, err)
	_, err = m.client.Escalate(ctx, m.id)
	require.Error(t, err, "the silent miner still has its disclosure window")
	m.node.Rewind(601)
	_, err = m.client.Escalate(ctx, m.id)
	require.NoError(t, err)
	job, err := m.client.Job(ctx, common.Hash(m.id).Hex())
	require.NoError(t, err)
	require.Equal(t, "silenced", job.Status)
}

// seat has the juror draw the case, claim five seats and vote: digests[i] for seat i, zero for an absent seat.
func (m *bondedMarket) seat(round uint8, size int) {
	t, ctx := m.t, m.t.Context()
	m.node.Mine(6)
	_, err := m.juror.Draw(ctx, m.id)
	require.NoError(t, err)
	current, err := m.juror.Case(ctx, m.id)
	require.NoError(t, err)
	tickets, err := m.juror.BestTickets(ctx, m.id, round, new(big.Int).Mul(current.Fee, big.NewInt(11)), size)
	require.NoError(t, err)
	require.Len(t, tickets, size)
	for _, ticket := range tickets {
		_, err = m.juror.ClaimSeat(ctx, m.id, ticket)
		require.NoError(t, err)
	}
	m.node.Rewind(3601)
}

func (m *bondedMarket) stake(account common.Address) sonictest.StakeOf { return m.node.Stake(account) }

func TestASilentCommitterPaysTheGrossedUpChargeAndTheDiscloserIsPaidAtTheWindowsEnd(t *testing.T) {
	m := newBondedMarket(t)
	ctx := t.Context()
	m.silence()
	other := m.stake(m.otherAt)
	require.Equal(t, milli(14000).String(), other.Free.ToInt().String(), "20 S less the 6 S charge: one fee and 5.5 S grossed up from 3.575 S")
	require.Zero(t, other.Locked.ToInt().Sign())
	_, err := m.client.Refund(ctx, common.Hash(m.id).Hex())
	require.NoError(t, err, "the sponsors are refunded at once")
	require.Equal(t, sonictest.Wei(10).String(), m.stake(m.clientAt).EscrowCredits.ToInt().String())
	_, err = m.client.Finalize(ctx, m.id)
	require.Error(t, err, "the compensation is held for the challenge window")
	m.node.Rewind(3600)
	_, err = m.client.Finalize(ctx, m.id)
	require.NoError(t, err)
	first := m.stake(m.firstAt)
	require.Equal(t, milli(3575).String(), first.Credits.ToInt().String())
	require.Equal(t, sonictest.Wei(20).String(), first.Free.ToInt().String(), "the discloser's lock is back")
	require.Equal(t, milli(1925).String(), m.stake(sonictest.TreasuryAddress).EscrowCredits.ToInt().String())
	require.Equal(t, milli(500).String(), first.Burned.ToInt().String())
}

func TestTheSilentMinerChallengesAWrongDiscloserAndGetsItsChargeBack(t *testing.T) {
	m := newBondedMarket(t)
	ctx := t.Context()
	m.silence()
	_, err := m.first.Challenge(ctx, m.id)
	require.Error(t, err, "the discloser cannot challenge its own digest")
	_, err = m.other.Challenge(ctx, m.id)
	require.NoError(t, err, "a timed-out miner with a commitment may challenge a silenced job")
	m.seat(0, 5)
	_, err = m.juror.CommitVote(ctx, m.id, 0, m.honest)
	require.NoError(t, err, "the first commit seats the jury")
	m.node.Rewind(3661)
	_, err = m.juror.RevealVote(ctx, m.id)
	require.NoError(t, err)
	m.node.Rewind(3601)
	_, err = m.juror.Rule(ctx, m.id)
	require.NoError(t, err)
	m.node.Rewind(86401)
	_, err = m.client.CloseCase(ctx, m.id)
	require.NoError(t, err)
	_, err = m.client.Resolve(ctx, m.id)
	require.NoError(t, err)
	require.Equal(t, milli(10500).String(), m.stake(m.otherAt).Credits.ToInt().String(), "5.5 S of its 6 S charge back and twice its 2.5 S bond")
	require.Equal(t, milli(2500).String(), m.stake(m.jurorAt).Credits.ToInt().String(), "five seats of the winning digest earn a fee each")
	require.Zero(t, m.stake(m.firstAt).Locked.ToInt().Sign())
	require.Equal(t, milli(9275).String(), m.stake(m.firstAt).Free.ToInt().String(), "the wrong discloser loses its 10.725 S lock")
}

func TestASeedLapsesAfterADayAndALateDrawReschedules(t *testing.T) {
	m := newBondedMarket(t)
	ctx := t.Context()
	m.commit()
	for _, miner := range []*Client{m.first, m.other} {
		digest, salt := m.paid, common.HexToHash("0x5a")
		if miner == m.other {
			digest, salt = m.honest, common.HexToHash("0x5b")
		}
		_, err := miner.Reveal(ctx, Result{JobID: m.id, Digest: digest, Salt: salt})
		require.NoError(t, err)
	}
	_, err := m.client.Escalate(ctx, m.id)
	require.NoError(t, err, "two disclosed digests disagree")
	m.node.Mine(300)
	_, err = m.juror.Draw(ctx, m.id)
	require.NoError(t, err)
	r, err := m.juror.JuryRound(ctx, m.id, 0)
	require.NoError(t, err)
	require.Equal(t, uint16(1), r.Reschedules, "a draw past the hash horizon reschedules")
	m.node.Rewind(86400)
	_, err = m.juror.Draw(ctx, m.id)
	require.NoError(t, err, "past the seed deadline the draw lapses the round")
	current, err := m.juror.Case(ctx, m.id)
	require.NoError(t, err)
	require.Equal(t, uint8(CaseFinal), current.Phase)
	require.False(t, current.HasMajority, "a lapsed escalation ends neutral")
	r, err = m.juror.JuryRound(ctx, m.id, 0)
	require.NoError(t, err)
	require.True(t, r.IsLapsed)
	_, err = m.client.Resolve(ctx, m.id)
	require.NoError(t, err)
	job, err := m.client.Job(ctx, common.Hash(m.id).Hex())
	require.NoError(t, err)
	require.Equal(t, "cancelled", job.Status)
}

func TestTheSeatTableSlashesThePaidDigestsVotersWhenAnotherDigestWins(t *testing.T) {
	m := newBondedMarket(t)
	ctx := t.Context()
	id := common.HexToHash("0x0b0e")
	m.id = id
	miners := []common.Address{common.HexToAddress("0x01"), common.HexToAddress("0x02")}
	m.node.Deposit(miners[0], sonictest.Wei(100))
	m.node.Deposit(miners[1], sonictest.Wei(100))
	m.node.AddJob(sonictest.JobOptions{ID: id, Client: m.clientAt, Miners: miners, Reward: (*hexutil.Big)(sonictest.Wei(10)), Status: sonictest.StatusChallengeable,
		Result: m.paid, DisclosedAgo: 60})
	_, err := m.other.Challenge(ctx, id)
	require.NoError(t, err)
	m.node.Mine(6)
	_, err = m.juror.Draw(ctx, id)
	require.NoError(t, err)
	_, rounds := m.node.Case(id)
	require.Empty(t, rounds[0])
	voters := []common.Address{common.HexToAddress("0xa1"), common.HexToAddress("0xa2"), common.HexToAddress("0xa3"), common.HexToAddress("0xa4"), common.HexToAddress("0xa5")}
	for i, voter := range voters {
		m.node.Bond(voter, sonictest.Wei(20))
		m.node.Seat(id, voter, common.BigToHash(big.NewInt(int64(i+1))))
	}
	m.node.Rewind(3601)
	_, err = m.client.SeatJury(ctx, id)
	require.NoError(t, err)
	for i, digest := range [][32]byte{m.honest, m.honest, m.honest, m.paid, {}} {
		m.node.Vote(id, voters[i], digest)
	}
	m.node.Rewind(3661 + 3601)
	_, err = m.client.Rule(ctx, id)
	require.NoError(t, err)
	m.node.Rewind(86401)
	_, err = m.client.CloseCase(ctx, id)
	require.NoError(t, err)
	_, err = m.client.Resolve(ctx, id)
	require.NoError(t, err)
	for i, want := range []int64{20000, 20000, 20000, 14500, 18500} {
		require.Equal(t, milli(want).String(), m.stake(voters[i]).Bond.ToInt().String(), "seat %d", i)
	}
	require.Equal(t, milli(500).String(), m.stake(voters[0]).Credits.ToInt().String(), "a winning seat earns one fee")
}

func TestJobCreationAndClaimsFollowTheR4Gates(t *testing.T) {
	m := newBondedMarket(t)
	ctx := t.Context()
	require.ErrorContains(t, m.open(m.spec(3, 4)), "rejected", "a three-miner job needs a stake multiple of 5")
	shallow := m.spec(2, 3)
	shallow.Reward = sonictest.Wei(20)
	require.Error(t, m.open(shallow), "88 S of bond is 8 seats of an 11 S lock: ShallowPool")
	require.NoError(t, m.open(m.spec(2, 19)))
	_, err := m.first.Claim(ctx, m.id)
	require.Error(t, err, "20 S of free stake is short of the last rank's 19 x 2.925 S lock")
}

func TestACutJurorBondStaysLockableUntilItsRelease(t *testing.T) {
	m := newBondedMarket(t)
	ctx := t.Context()
	_, err := m.juror.SetJurorBond(ctx, sonictest.Wei(44))
	require.NoError(t, err)
	status, err := m.juror.StakeStatus(ctx, "")
	require.NoError(t, err)
	require.Equal(t, sonictest.Wei(44).String(), status.ReleasingWei.String())
	require.Equal(t, uint64(15*86400+6*3600), status.ReleaseDelay)
	lockable, err := m.juror.LockableBond(ctx, "")
	require.NoError(t, err)
	require.Equal(t, sonictest.Wei(88).String(), lockable.String())
	head, err := m.juror.Head(ctx)
	require.NoError(t, err)
	total, err := m.juror.TotalBondedBefore(ctx, head+1)
	require.NoError(t, err)
	require.Equal(t, sonictest.Wei(44).String(), total.String(), "a new job counts the cut bond only")
	_, err = m.juror.ReleaseJurorBond(ctx)
	require.Error(t, err, "the release is not due")
	m.node.Rewind(15*86400 + 6*3600)
	_, err = m.juror.ReleaseJurorBond(ctx)
	require.NoError(t, err)
	status, err = m.juror.StakeStatus(ctx, "")
	require.NoError(t, err)
	require.Zero(t, status.ReleasingWei.Sign())
	require.Equal(t, sonictest.Wei(44).String(), status.FreeWei.String())
	_, err = m.juror.SetJurorBond(ctx, sonictest.Wei(50))
	require.NoError(t, err, "a rise takes free stake once nothing is releasing")
}

func TestAFailedDeploymentCheckNamesTheMismatch(t *testing.T) {
	m := newBondedMarket(t)
	checks, err := m.client.VerifyDeployment(t.Context())
	require.NoError(t, err)
	for _, check := range checks {
		require.True(t, check.IsPassed, check.Name)
	}
	m.node.SetCode(sonictest.JuryAddress, []byte("another jury build"))
	m.node.Rewire("stake.jury", common.HexToAddress("0x0bad"))
	m.node.SetCode(sonictest.SettlementAddress, []byte{1})
	checks, err = m.client.VerifyDeployment(t.Context())
	require.NoError(t, err)
	failed := map[string]bool{}
	for _, check := range checks {
		failed[check.Name] = !check.IsPassed
	}
	require.Equal(t, map[string]bool{"stake.marketplace": false, "stake.jury": true, "jury.marketplace": false, "jury.stake": false, "escrow.marketplace": false,
		"reputation.marketplace": false, "escrow.treasury": false, "jury code hash": true, "settlement library": true}, failed)
}
