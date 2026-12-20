//go:build !tinygo

package sonic

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

const (
	firstRoundSeats  = 5
	appealRoundSeats = 11
	// The spec's disclosure window, and a second: a committer that has not revealed may be timed out.
	disclosureWindowSeconds = 601
)

// TestAFundingTheJurorPoolCannotBackIsRefusedInWords: the funding that completes a bonded job reserves 176 juror
// fees (DispatJury.admit); while another job holds the 88 S pool, the chain refuses it and the client says why.
func TestAFundingTheJurorPoolCannotBackIsRefusedInWords(t *testing.T) {
	m := newBondedMarket(t)
	ctx := t.Context()
	require.NoError(t, m.open(m.spec(2, 3)))
	reservation, err := m.client.Reservation(ctx, m.id)
	require.NoError(t, err)
	require.Equal(t, sonictest.Wei(88).String(), reservation.String())
	half := common.HexToHash("0x4a1f")
	m.node.OpenJob(sonictest.JobOptions{ID: half, Client: m.clientAt, Reward: (*hexutil.Big)(sonictest.Wei(10)), Deposited: (*hexutil.Big)(sonictest.Wei(5))})
	sponsor := WithBudget(ctx, common.Hash{}.Hex(), sonictest.Wei(50))
	_, err = m.other.Fund(sponsor, half.Hex(), sonictest.Wei(5))
	require.ErrorIs(t, err, ErrRejectedEstimate)
	require.ErrorContains(t, err, "the juror pool's capacity is exhausted (ShallowPool): open bonded jobs reserve 88 S of the 88 S of juror bond that can back a new job")
	require.ErrorContains(t, err, "this job needs 88 S more, 176 juror fees")
	_, err = m.client.Cancel(WithBudget(ctx, common.Hash(m.spec(2, 3).Run).Hex(), nil), m.id)
	require.NoError(t, err)
	reserved, err := m.client.Reserved(ctx)
	require.NoError(t, err)
	require.Zero(t, reserved.Sign(), "a cancelled job releases its reservation")
	_, err = m.other.Fund(sponsor, half.Hex(), sonictest.Wei(5))
	require.NoError(t, err)
	reservation, err = m.client.Reservation(ctx, half)
	require.NoError(t, err)
	require.Equal(t, sonictest.Wei(88).String(), reservation.String())
}

// TestAnAppealSkipsOnlyTheTicketsThatSatInTheFirstRound: a juror whose bond buys 16 tickets sits five in the first
// round and offers the other eleven to the appeal (DispatJury.claimSeat bars tickets, not wallets).
func TestAnAppealSkipsOnlyTheTicketsThatSatInTheFirstRound(t *testing.T) {
	m := newBondedMarket(t)
	ctx := t.Context()
	id := common.HexToHash("0x0a99")
	m.id = id
	miners := []common.Address{common.HexToAddress("0x01"), common.HexToAddress("0x02")}
	m.node.Deposit(miners[0], sonictest.Wei(100))
	m.node.Deposit(miners[1], sonictest.Wei(100))
	m.node.AddJob(sonictest.JobOptions{ID: id, Client: m.clientAt, Miners: miners, Reward: (*hexutil.Big)(sonictest.Wei(10)), Status: sonictest.StatusChallengeable,
		Result: m.paid, DisclosedAgo: 60})
	_, err := m.other.Challenge(ctx, id)
	require.NoError(t, err)
	lock := milli(5500)
	m.node.Mine(6)
	_, err = m.juror.Draw(ctx, id)
	require.NoError(t, err)
	first, err := m.juror.BestTickets(ctx, id, 0, lock, firstRoundSeats)
	require.NoError(t, err)
	for _, ticket := range first {
		_, err = m.juror.ClaimSeat(ctx, id, ticket)
		require.NoError(t, err)
	}
	m.node.Rewind(3601)
	_, err = m.client.SeatJury(ctx, id)
	require.NoError(t, err)
	m.node.Vote(id, m.jurorAt, m.paid)
	m.node.Rewind(3661 + 3601)
	_, err = m.client.Rule(ctx, id)
	require.NoError(t, err)
	_, err = m.other.Appeal(WithBudget(ctx, common.Hash{}.Hex(), sonictest.Wei(50)), id)
	require.NoError(t, err)
	m.node.Mine(6)
	_, err = m.juror.Draw(ctx, id)
	require.NoError(t, err)
	fresh, err := m.juror.FreshTickets(ctx, id, 1, "", big.NewInt(16))
	require.NoError(t, err)
	require.Equal(t, uint64(11), fresh, "16 tickets less the five that sat")
	appeal, err := m.juror.BestTickets(ctx, id, 1, lock, appealRoundSeats)
	require.NoError(t, err)
	require.Len(t, appeal, appealRoundSeats)
	for _, ticket := range appeal {
		require.NotContains(t, first, ticket, "a ticket that sat in the first round")
		_, err = m.juror.ClaimSeat(ctx, id, ticket)
		require.NoError(t, err, "ticket %d", ticket)
	}
	_, rounds := m.node.Case(id)
	require.Len(t, rounds[1], appealRoundSeats, "the first round's juror seats the appeal with its other tickets")
}

// TestANeutralEscalationChargesTheDisclosersOneFeePerSeatedSeat mirrors TestLocalEVMBondedMarket's
// NeutralEscalationChargesFiveFees on the fake: five NO_INPUTS seats cost the two disclosers 1.25 S each.
func TestANeutralEscalationChargesTheDisclosersOneFeePerSeatedSeat(t *testing.T) {
	m := newBondedMarket(t)
	ctx := t.Context()
	m.commit()
	_, err := m.first.Reveal(ctx, Result{JobID: m.id, Digest: m.paid, Salt: common.HexToHash("0x5a")})
	require.NoError(t, err)
	_, err = m.other.Reveal(ctx, Result{JobID: m.id, Digest: m.honest, Salt: common.HexToHash("0x5b")})
	require.NoError(t, err)
	_, err = m.client.Escalate(ctx, m.id)
	require.NoError(t, err)
	m.seat(0, firstRoundSeats)
	_, err = m.juror.CommitVote(ctx, m.id, 0, NoInputs)
	require.NoError(t, err)
	m.node.Rewind(3661)
	_, err = m.juror.RevealVote(ctx, m.id)
	require.NoError(t, err)
	m.node.Rewind(3601)
	_, err = m.client.Rule(ctx, m.id)
	require.NoError(t, err)
	m.node.Rewind(86401)
	_, err = m.client.CloseCase(ctx, m.id)
	require.NoError(t, err)
	_, err = m.client.Resolve(ctx, m.id)
	require.NoError(t, err)
	for _, miner := range []common.Address{m.firstAt, m.otherAt} {
		require.Equal(t, milli(18750).String(), m.stake(miner).Free.ToInt().String(), "half of five fees for every seated seat")
	}
	require.Zero(t, m.stake(m.jurorAt).Credits.ToInt().Sign(), "NO_INPUTS seats earn no fee")
	require.Zero(t, m.stake(m.jurorAt).SeatLocked.ToInt().Sign(), "and get their locks back")
	reserved, err := m.client.Reserved(ctx)
	require.NoError(t, err)
	require.Zero(t, reserved.Sign(), "resolve released the reservation")
}

// TestATimedOutCommitterIsNotRefundedWhenTheSilenceIsConvicted mirrors BondedR5.t.sol's
// testn1_TheSilentRefundGoesOnlyToTheCommitterTheSilenceCharged with its amounts: a 10 S trio at stake multiple 5;
// C is timed out first and pays the plain 0.5 S fee, A then reveals garbage and B is timed out into the silence
// (4.5 S: one fee and A's grossed-up share). C may not challenge; B's challenge convicts A, and B gets back all it
// paid beyond one fee and twice its bond while C, which the silence never charged, gets nothing.
func TestATimedOutCommitterIsNotRefundedWhenTheSilenceIsConvicted(t *testing.T) {
	m := newBondedMarket(t)
	ctx := t.Context()
	third, thirdAt := fakeWallet(t, m.node, m.url, "THIRD")
	outsider, _ := fakeWallet(t, m.node, m.url, "OUTSIDER")
	miners := []*Client{m.first, m.other, third}
	addresses := []common.Address{m.firstAt, m.otherAt, thirdAt}
	for _, miner := range addresses {
		m.node.Deposit(miner, new(big.Int).Sub(sonictest.Wei(200), m.stake(miner).Free.ToInt()))
	}
	require.NoError(t, m.open(m.spec(3, 5)))
	for i, miner := range miners {
		_, err := miner.Claim(ctx, m.id)
		require.NoError(t, err)
		_, err = m.client.Confirm(ctx, m.id, addresses[i].Hex())
		require.NoError(t, err)
	}
	digests := []common.Hash{m.paid, m.honest, m.honest}
	for i, miner := range miners {
		_, err := miner.CommitResult(ctx, Result{JobID: m.id, Digest: digests[i], Salt: common.BigToHash(big.NewInt(int64(i + 1)))})
		require.NoError(t, err)
	}
	_, err := m.client.Seal(ctx, m.id)
	require.NoError(t, err)
	m.node.Rewind(disclosureWindowSeconds)
	_, err = outsider.TimeoutAssignment(ctx, m.id, thirdAt.Hex())
	require.NoError(t, err)
	require.Equal(t, milli(199500).String(), m.stake(thirdAt).Free.ToInt().String(), "C paid one fee")
	_, err = m.first.Reveal(ctx, Result{JobID: m.id, Digest: m.paid, Salt: common.BigToHash(big.NewInt(1))})
	require.NoError(t, err)
	_, err = outsider.TimeoutAssignment(ctx, m.id, m.otherAt.Hex())
	require.NoError(t, err)
	job, err := m.client.Job(ctx, common.Hash(m.id).Hex())
	require.NoError(t, err)
	require.Equal(t, "silenced", job.Status, "silenced on A's late reveal")
	require.Equal(t, milli(195500).String(), m.stake(m.otherAt).Free.ToInt().String(), "B paid one fee and A's grossed-up share")
	_, err = third.Challenge(ctx, m.id)
	require.Error(t, err, "C, which the silence never charged, may not challenge")
	_, err = m.other.Challenge(ctx, m.id)
	require.NoError(t, err)
	m.seat(0, firstRoundSeats)
	_, err = m.juror.CommitVote(ctx, m.id, 0, m.honest)
	require.NoError(t, err)
	m.node.Rewind(3661)
	_, err = m.juror.RevealVote(ctx, m.id)
	require.NoError(t, err)
	m.node.Rewind(3601)
	_, err = m.client.Rule(ctx, m.id)
	require.NoError(t, err)
	m.node.Rewind(86401)
	_, err = m.client.CloseCase(ctx, m.id)
	require.NoError(t, err)
	_, err = m.client.Resolve(ctx, m.id)
	require.NoError(t, err)
	require.Zero(t, m.stake(thirdAt).Credits.ToInt().Sign(), "C gets nothing")
	require.Equal(t, sonictest.Wei(9).String(), m.stake(m.otherAt).Credits.ToInt().String(), "B gets back 4 S and twice its 2.5 S bond")
}
