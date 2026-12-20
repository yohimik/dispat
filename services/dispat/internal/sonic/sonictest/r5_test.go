//go:build !tinygo

package sonictest

import (
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

// The amounts of contracts/sonic/test/BondedR5.t.sol: a 10 S bonded job of two miners at stake multiple 9, a 0.5 S
// juror fee, a 5.5 S seat lock and a reservation of 176 fees (88 S).
var (
	r5Truth       = common.HexToHash("0x900d")
	r5Garbage     = common.HexToHash("0xbad")
	r5Reservation = Wei(88)
)

func r5Milli(thousandths int64) *big.Int {
	return new(big.Int).Mul(big.NewInt(thousandths), big.NewInt(1e15))
}

// r5Chain drives the fake's contract rules directly, as BondedR5.t.sol drives the contracts.
type r5Chain struct {
	t                                         *testing.T
	n                                         *Node
	client, minerA, minerB, sponsor, outsider common.Address
	partition                                 uint32
	nextJuror                                 int64
}

func newR5Chain(t *testing.T) *r5Chain {
	h := &r5Chain{t: t, n: New(), client: common.HexToAddress("0xc1"), minerA: common.HexToAddress("0xa1"), minerB: common.HexToAddress("0xb1"),
		sponsor: common.HexToAddress("0x5905"), outsider: common.HexToAddress("0x0b5"), nextJuror: 0x1000}
	for _, account := range []common.Address{h.client, h.sponsor, h.outsider} {
		h.n.Fund(account, Wei(1000))
	}
	h.n.Deposit(h.minerA, Wei(200))
	h.n.Deposit(h.minerB, Wei(200))
	return h
}

func (h *r5Chain) send(from, to common.Address, value *big.Int, name string, args ...any) error {
	h.n.mu.Lock()
	defer h.n.mu.Unlock()
	return h.n.apply(call{from: from, to: to, value: value, name: name, args: args}, true)
}

func (h *r5Chain) do(from, to common.Address, name string, args ...any) {
	h.t.Helper()
	require.NoError(h.t, h.send(from, to, new(big.Int), name, args...), name)
}

func (h *r5Chain) spec(matches uint8) bindings.MarketTypesJobSpec {
	h.partition++
	return bindings.MarketTypesJobSpec{Reward: Wei(10), Bonded: true, Matches: matches, MaximumMiners: matches, StakeMultiple: 9, ChallengeWindow: 3600,
		DisclosureWindow: 600, Timeout: 60, Attempt: 1, Partition: h.partition, ExpiresAt: uint64(time.Now().Add(2 * time.Hour).Unix()),
		Run: common.HexToHash("0x7e"), Task: common.HexToHash("0x7a"), Recipe: common.HexToHash("0x7f"), Policy: common.HexToHash("0x70")}
}

// open opens a two-miner job with the given deposit and returns its ID.
func (h *r5Chain) open(deposit *big.Int) (common.Hash, error) {
	known := map[common.Hash]bool{}
	for _, id := range h.n.Jobs() {
		known[id] = true
	}
	if err := h.send(h.client, MarketAddress, deposit, "openJob", h.spec(2)); err != nil {
		return common.Hash{}, err
	}
	for _, id := range h.n.Jobs() {
		if !known[id] {
			return id, nil
		}
	}
	h.t.Fatal("openJob opened no job")
	return common.Hash{}, nil
}

func (h *r5Chain) openFunded() common.Hash {
	h.t.Helper()
	id, err := h.open(Wei(10))
	require.NoError(h.t, err)
	return id
}

func (h *r5Chain) reservation(id common.Hash) *big.Int {
	h.n.mu.Lock()
	defer h.n.mu.Unlock()
	return h.n.reservations.of(id)
}

func (h *r5Chain) reserved() *big.Int {
	h.n.mu.Lock()
	defer h.n.mu.Unlock()
	return new(big.Int).Set(h.n.reservations.total)
}

// jurors bonds new wallets before the next job's creation block.
func (h *r5Chain) jurors(count int, bond *big.Int) []common.Address {
	wallets := make([]common.Address, count)
	for i := range wallets {
		h.nextJuror++
		wallets[i] = common.BigToAddress(big.NewInt(h.nextJuror))
		h.n.Bond(wallets[i], bond)
	}
	return wallets
}

func (h *r5Chain) pair(id common.Hash, first, second common.Hash) {
	h.t.Helper()
	require.NoError(h.t, h.n.Join(id, h.minerA, first))
	require.NoError(h.t, h.n.Join(id, h.minerB, second))
	require.NoError(h.t, h.n.Reveal(id, h.minerA, first))
	require.NoError(h.t, h.n.Reveal(id, h.minerB, second))
}

// draw records the seed of the case's current round.
func (h *r5Chain) draw(id common.Hash) {
	h.n.Mine(drawDelayBlocks + 1)
	h.do(h.outsider, JuryAddress, "draw", [32]byte(id))
}

// seat draws the round and seats the wallets directly, then closes the claim window.
func (h *r5Chain) seat(id common.Hash, wallets []common.Address) {
	h.draw(id)
	for i, wallet := range wallets {
		h.n.Seat(id, wallet, common.BigToHash(big.NewInt(int64(i+1))))
	}
	h.closeClaims(id)
}

func (h *r5Chain) closeClaims(id common.Hash) {
	h.n.Rewind(claimSeconds + 1)
	h.do(h.outsider, JuryAddress, "seatJury", [32]byte(id))
}

// voteAndRule records each seat's vote (zero: absent) and rules the round.
func (h *r5Chain) voteAndRule(id common.Hash, wallets []common.Address, digests []common.Hash) {
	for i, wallet := range wallets {
		h.n.Vote(id, wallet, digests[i])
	}
	h.n.Rewind(60 + juryMarginSeconds + revealSeconds + 1)
	h.do(h.outsider, JuryAddress, "rule", [32]byte(id))
}

func (h *r5Chain) closeAndResolve(id common.Hash) {
	h.n.Rewind(appealSeconds + 1)
	h.do(h.outsider, JuryAddress, "close", [32]byte(id))
	h.do(h.outsider, MarketAddress, "resolve", [32]byte(id))
}

func (h *r5Chain) escalated() common.Hash {
	id := h.openFunded()
	h.pair(id, r5Truth, r5Garbage)
	h.do(h.client, MarketAddress, "escalate", [32]byte(id))
	return id
}

func uniform(count int, digest common.Hash) []common.Hash {
	digests := make([]common.Hash, count)
	for i := range digests {
		digests[i] = digest
	}
	return digests
}

func (h *r5Chain) requireWei(want *big.Int, got any, message string) {
	h.t.Helper()
	if wei, isHex := got.(*hexutil.Big); isHex {
		got = wei.ToInt()
	}
	require.Equal(h.t, want.String(), got.(*big.Int).String(), message)
}

// TestR5ReservationIsReleasedOnEveryTerminalPath is BondedR5.t.sol testReservationIsReleasedOnEveryTerminalPath.
func TestR5ReservationIsReleasedOnEveryTerminalPath(t *testing.T) {
	h := newR5Chain(t)
	h.jurors(1, Wei(5*88))
	accepted := h.openFunded()
	h.requireWei(r5Reservation, h.reservation(accepted), "a funded bonded job reserves 176 fees")
	h.pair(accepted, r5Truth, r5Truth)
	h.do(h.client, MarketAddress, "accept", [32]byte(accepted), [32]byte(r5Truth))
	h.requireWei(r5Reservation, h.reservation(accepted), "a challengeable job keeps its reservation")
	h.n.Rewind(3601)
	h.do(h.outsider, MarketAddress, "finalize", [32]byte(accepted))
	require.Zero(t, h.reservation(accepted).Sign(), "finalize releases")

	silenced := h.openFunded()
	require.NoError(t, h.n.Join(silenced, h.minerA, r5Truth))
	require.NoError(t, h.n.Join(silenced, h.minerB, r5Truth))
	require.NoError(t, h.n.Reveal(silenced, h.minerA, r5Truth))
	h.n.Rewind(601)
	h.do(h.client, MarketAddress, "escalate", [32]byte(silenced))
	require.Equal(t, StatusSilenced, h.n.Job(silenced).Status)
	h.requireWei(r5Reservation, h.reservation(silenced), "a silenced job can still be challenged: kept")
	h.n.Rewind(3601)
	h.do(h.outsider, MarketAddress, "finalize", [32]byte(silenced))
	require.Zero(t, h.reservation(silenced).Sign(), "finalize of a silenced job releases")

	expired := h.openFunded()
	h.n.Rewind(2*3600 + 1)
	h.do(h.outsider, MarketAddress, "expire", [32]byte(expired))
	require.Zero(t, h.reservation(expired).Sign(), "expire without a quorum releases")

	cancelled := h.openFunded()
	h.do(h.client, MarketAddress, "cancel", [32]byte(cancelled))
	require.Zero(t, h.reservation(cancelled).Sign(), "cancel releases")

	resolved := h.escalated()
	h.requireWei(r5Reservation, h.reservation(resolved), "kept while a case is open")
	h.draw(resolved)
	h.closeClaims(resolved)
	h.do(h.outsider, MarketAddress, "resolve", [32]byte(resolved))
	require.Zero(t, h.reservation(resolved).Sign(), "resolve of an unseated case releases")
	require.Zero(t, h.reserved().Sign(), "nothing left reserved")
	h.n.mu.Lock()
	h.n.release(resolved)
	h.n.mu.Unlock()
	require.Zero(t, h.reserved().Sign(), "a second release changes nothing")
}

// TestR5FundingReservesAndWithdrawingReleases is testFundingReservesAndWithdrawingReleases: a job reserves when its
// funding completes, a funding that cannot reserve is refused with ShallowPool, and a withdrawal releases.
func TestR5FundingReservesAndWithdrawingReleases(t *testing.T) {
	h := newR5Chain(t)
	h.jurors(1, Wei(88))
	half, err := h.open(Wei(5))
	require.NoError(t, err)
	require.Zero(t, h.reservation(half).Sign(), "half funded: nothing reserved")
	require.ErrorContains(t, h.send(h.minerA, MarketAddress, new(big.Int), "claim", [32]byte(half)), unfunded)
	require.NoError(t, h.send(h.sponsor, EscrowAddress, Wei(5), "fund", [32]byte(half)))
	h.requireWei(r5Reservation, h.reservation(half), "funding completed: reserved")
	h.do(h.sponsor, MarketAddress, "withdrawFunding", [32]byte(half))
	require.Zero(t, h.reserved().Sign(), "withdrawn before work: released")

	first := h.openFunded()
	second, err := h.open(Wei(5))
	require.NoError(t, err)
	require.ErrorContains(t, h.send(h.sponsor, EscrowAddress, Wei(5), "fund", [32]byte(second)), shallowPool, "the pool holds one reservation")
	_, err = h.open(Wei(10))
	require.ErrorContains(t, err, shallowPool, "a fully funded open is admitted the same way")
	h.do(h.client, MarketAddress, "cancel", [32]byte(first))
	require.NoError(t, h.send(h.sponsor, EscrowAddress, Wei(5), "fund", [32]byte(second)))
	h.requireWei(r5Reservation, h.reservation(second), "reserved once the pool has room")
}

// TestR5ABatchReservesEachJobAgainstTheOthers pins openJobs: each funded job of a batch counts the reservations of
// the batch's earlier jobs.
func TestR5ABatchReservesEachJobAgainstTheOthers(t *testing.T) {
	h := newR5Chain(t)
	h.jurors(1, Wei(2*88))
	batch := []bindings.MarketTypesJobSpec{h.spec(2), h.spec(2), h.spec(2)}
	require.ErrorContains(t, h.send(h.client, MarketAddress, Wei(30), "openJobs", batch), shallowPool, "three reservations of 88 S need 264 S")
	require.NoError(t, h.send(h.client, MarketAddress, Wei(20), "openJobs", batch[:2]))
	h.requireWei(Wei(2*88), h.reserved(), "two reservations")
}

// TestR5BondBeingReleasedBacksNoNewJob is the captive-bond rule (rc 50bcd1c1): a cut bond still counts for jobs
// created before it, backs no new reservation, and is released only above the reservations.
func TestR5BondBeingReleasedBacksNoNewJob(t *testing.T) {
	h := newR5Chain(t)
	leaving := h.jurors(1, Wei(88))[0]
	h.n.Deposit(leaving, Wei(1))
	held := h.openFunded()
	h.do(leaving, StakeAddress, "setJurorBond", new(big.Int))
	_, err := h.open(Wei(10))
	require.ErrorContains(t, err, shallowPool, "releasing bond backs no new job")
	h.n.Rewind(releaseSeconds + 1)
	require.ErrorContains(t, h.send(leaving, StakeAddress, new(big.Int), "releaseJurorBond"), invalidAmount, "the open job's reservation holds the bond")
	h.do(h.outsider, MarketAddress, "expire", [32]byte(held))
	h.do(leaving, StakeAddress, "releaseJurorBond")
	h.requireWei(Wei(89), h.n.Stake(leaving).Free, "released whole once nothing is reserved")
}

// TestR5ANeutralEscalationWithoutAnyDigestCostsTheDisclosersFiveFees is the test of the same name: one fee per
// seated seat of round 0, burned, and the NO_INPUTS seats get their locks back.
func TestR5ANeutralEscalationWithoutAnyDigestCostsTheDisclosersFiveFees(t *testing.T) {
	h := newR5Chain(t)
	pool := h.jurors(16, Wei(6))
	id := h.escalated()
	h.seat(id, pool[:jurySize])
	h.voteAndRule(id, pool[:jurySize], uniform(jurySize, noInputs))
	h.closeAndResolve(id)
	for _, miner := range []common.Address{h.minerA, h.minerB} {
		h.requireWei(new(big.Int).Sub(Wei(200), r5Milli(1250)), h.n.Stake(miner).Free, "half of five fees")
	}
	h.requireWei(r5Milli(2500), h.n.Stake(h.client).Burned, "five fees burned")
	for _, juror := range pool[:jurySize] {
		stake := h.n.Stake(juror)
		require.Zero(t, stake.Credits.ToInt().Sign(), "no fee")
		require.Zero(t, stake.SeatLocked.ToInt().Sign(), "lock back")
	}
	require.Equal(t, StatusCancelled, h.n.Job(id).Status, "neutral: the sponsors are refunded")
}

// TestR5AHungAppealOfANeutralEscalationIsPaidByItsBondOnly is the test of the same name.
func TestR5AHungAppealOfANeutralEscalationIsPaidByItsBondOnly(t *testing.T) {
	h := newR5Chain(t)
	pool := h.jurors(16, Wei(6))
	id := h.escalated()
	h.seat(id, pool[:jurySize])
	h.voteAndRule(id, pool[:jurySize], uniform(jurySize, noInputs))
	appellant := common.HexToAddress("0xa99")
	h.n.Fund(appellant, Wei(10))
	require.NoError(t, h.send(appellant, JuryAddress, r5Milli(5500), "appeal", [32]byte(id)))
	second := pool[jurySize:]
	h.seat(id, second)
	digests := append(append(uniform(5, r5Truth), uniform(5, r5Garbage)...), common.Hash{})
	h.voteAndRule(id, second, digests)
	current, _ := h.n.Case(id)
	require.Equal(t, PhaseFinal, current.Phase, "a hung appeal ends the case")
	require.False(t, current.HasMajority, "the first ruling, neutral, stands")
	h.do(h.outsider, MarketAddress, "resolve", [32]byte(id))
	require.Equal(t, StatusCancelled, h.n.Job(id).Status, "still neutral")
	for _, miner := range []common.Address{h.minerA, h.minerB} {
		h.requireWei(new(big.Int).Sub(Wei(200), r5Milli(1250)), h.n.Stake(miner).Free, "the miners pay round 0 only")
	}
	require.Zero(t, h.n.Stake(appellant).Credits.ToInt().Sign(), "the appeal bond is lost")
	for _, juror := range second[:10] {
		h.requireWei(r5Milli(500), h.n.Stake(juror).Credits, "every digest-voting appeal seat is paid")
	}
	h.requireWei(r5Milli(4500), h.n.Stake(second[10]).Bond, "the absent appeal seat pays three fees")
}

// TestR5AHungAppealLeavesAnEscalationMajorityInForce is the test of the same name: the miner the first round
// convicted loses its lock and its appeal bond; the honest miner is paid.
func TestR5AHungAppealLeavesAnEscalationMajorityInForce(t *testing.T) {
	h := newR5Chain(t)
	pool := h.jurors(16, Wei(6))
	id := h.escalated()
	h.seat(id, pool[:jurySize])
	h.voteAndRule(id, pool[:jurySize], uniform(jurySize, r5Truth))
	h.n.Fund(h.minerB, Wei(10))
	require.NoError(t, h.send(h.minerB, JuryAddress, r5Milli(5500), "appeal", [32]byte(id)))
	second := pool[jurySize:]
	h.seat(id, second)
	h.voteAndRule(id, second, append(append(uniform(5, r5Truth), uniform(5, r5Garbage)...), common.Hash{}))
	current, _ := h.n.Case(id)
	require.True(t, current.HasMajority)
	require.Equal(t, [32]byte(r5Truth), current.Verdict, "the first round's majority stands")
	h.do(h.outsider, MarketAddress, "resolve", [32]byte(id))
	h.requireWei(r5Milli(3575), h.n.Stake(h.minerA).EscrowCredits, "honest miner paid")
	h.requireWei(Wei(200), h.n.Stake(h.minerA).Free, "honest miner's lock back")
	h.requireWei(new(big.Int).Sub(Wei(200), r5Milli(9*2925)), h.n.Stake(h.minerB).Free, "the convicted miner loses its lock")
	require.Zero(t, h.n.Stake(h.minerB).Credits.ToInt().Sign(), "and its appeal bond")
}

// TestR5APartialSeatLosesAtMostWhatItLocked is testAPartialSeatLosesAtMostWhatItLocked: a claim locks what is
// free above the floor (the absence charge, three 0.5 S fees), and an absent seat that locked the 1.5 S floor loses
// all of it, the three fees.
func TestR5APartialSeatLosesAtMostWhatItLocked(t *testing.T) {
	h := newR5Chain(t)
	h.jurors(1, r5Reservation)
	pool := h.jurors(4, Wei(6))
	short := h.jurors(1, r5Milli(5500))[0]
	id := h.escalated()
	h.draw(id)
	h.n.mu.Lock()
	h.n.vault.lockSeat(short, Wei(5))
	h.n.mu.Unlock()
	require.ErrorContains(t, h.send(short, JuryAddress, new(big.Int), "claimSeat", [32]byte(id), big.NewInt(0)), invalidAmount, "0.5 S free is below the 1.5 S floor")
	h.n.mu.Lock()
	h.n.vault.unlockSeat(short, r5Milli(900))
	h.n.mu.Unlock()
	require.ErrorContains(t, h.send(short, JuryAddress, new(big.Int), "claimSeat", [32]byte(id), big.NewInt(0)), invalidAmount, "1.4 S free is above an eighth of the seat lock and still below the 1.5 S floor")
	h.n.mu.Lock()
	h.n.vault.unlockSeat(short, r5Milli(100))
	h.n.mu.Unlock()
	h.do(short, JuryAddress, "claimSeat", [32]byte(id), big.NewInt(0))
	_, seats := h.n.Case(id)
	h.requireWei(r5Milli(1500), seats[0][0].Locked, "the seat locked what was free")
	for i, wallet := range pool {
		h.n.Seat(id, wallet, common.BigToHash(new(big.Int).Lsh(big.NewInt(int64(i+1)), 250)))
	}
	h.closeClaims(id)
	h.voteAndRule(id, append([]common.Address{short}, pool...), append([]common.Hash{{}}, uniform(4, r5Truth)...))
	h.closeAndResolve(id)
	h.requireWei(r5Milli(4000), h.n.Stake(short).Bond, "absent: three fees, all of the 1.5 S it locked")
	h.requireWei(Wei(4), h.n.Stake(short).SeatLocked, "only its own lock was released")
}

// TestR5OnlyTheTicketsThatSatAreBarredFromTheAppeal is testn5_TwoSeatWalletsSeatTheAppealWithTheirOtherTickets.
func TestR5OnlyTheTicketsThatSatAreBarredFromTheAppeal(t *testing.T) {
	h := newR5Chain(t)
	h.jurors(1, r5Reservation)
	twoSeats := h.jurors(1, Wei(11))[0]
	pool := h.jurors(4, Wei(6))
	id := h.escalated()
	h.draw(id)
	h.do(twoSeats, JuryAddress, "claimSeat", [32]byte(id), big.NewInt(0))
	for i, wallet := range pool {
		h.n.Seat(id, wallet, common.BigToHash(new(big.Int).Lsh(big.NewInt(int64(i+1)), 250)))
	}
	h.closeClaims(id)
	h.voteAndRule(id, append([]common.Address{twoSeats}, pool...), uniform(jurySize, r5Truth))
	appellant := common.HexToAddress("0xa99")
	h.n.Fund(appellant, Wei(10))
	require.ErrorContains(t, h.send(twoSeats, JuryAddress, r5Milli(5500), "appeal", [32]byte(id)), unauthorized, "a first-round juror does not appeal")
	require.NoError(t, h.send(appellant, JuryAddress, r5Milli(5500), "appeal", [32]byte(id)))
	h.draw(id)
	require.ErrorContains(t, h.send(twoSeats, JuryAddress, new(big.Int), "claimSeat", [32]byte(id), big.NewInt(0)), unauthorized, "the ticket that sat")
	h.do(twoSeats, JuryAddress, "claimSeat", [32]byte(id), big.NewInt(1))
	require.ErrorContains(t, h.send(appellant, JuryAddress, new(big.Int), "claimSeat", [32]byte(id), big.NewInt(0)), unauthorized, "the appellant")
}

// TestR5SilenceNeedsEveryCommitmentAndMarksTheCommittersItCharged is teste4m4 and the challenge rule of n1: a job
// whose every slot did not commit is never silenced, and only a committer the silence charged may challenge.
func TestR5SilenceNeedsEveryCommitmentAndMarksTheCommittersItCharged(t *testing.T) {
	h := newR5Chain(t)
	h.jurors(1, Wei(3*88))
	third := common.HexToAddress("0xc3")
	h.n.Deposit(third, Wei(200))
	spec := h.spec(3)
	require.NoError(t, h.send(h.client, MarketAddress, Wei(10), "openJob", spec))
	var trio common.Hash
	for _, id := range h.n.Jobs() {
		if h.n.Job(id).Spec.Matches == 3 {
			trio = id
		}
	}
	require.NoError(t, h.n.Join(trio, h.minerA, r5Truth))
	require.NoError(t, h.n.Join(trio, h.minerB, r5Truth))
	h.n.Rewind(2*3600 - 600)
	require.NoError(t, h.n.Reveal(trio, h.minerA, r5Truth), "the forced disclosure window")
	h.n.mu.Lock()
	job := h.n.job(trio)
	job.Closed, job.ClosedAt = true, h.n.now()
	_, _, _, isSilenced := job.silence(h.n.now() + 3600)
	h.n.mu.Unlock()
	require.False(t, isSilenced, "two of three slots committed: no silence")

	id := h.openFunded()
	require.NoError(t, h.n.Join(id, h.minerA, r5Truth))
	require.NoError(t, h.n.Join(id, h.minerB, r5Truth))
	require.NoError(t, h.n.Reveal(id, h.minerA, r5Truth))
	h.n.Rewind(601)
	h.do(h.client, MarketAddress, "escalate", [32]byte(id))
	require.Zero(t, h.n.Job(id).Assignments[h.minerB].Deadline, "the silence marks the committer it charged")
	h.n.Fund(h.minerA, Wei(10))
	h.n.Fund(h.minerB, Wei(10))
	require.ErrorContains(t, h.send(h.minerA, MarketAddress, r5Milli(2500), "challenge", [32]byte(id)), unauthorized, "a discloser does not challenge")
	require.NoError(t, h.send(h.minerB, MarketAddress, r5Milli(2500), "challenge", [32]byte(id)), "the charged committer challenges")
}

// TestR5TheJuryCountsSeatsAndRevealedDigestsAndLogsItsReservations: seatedCount counts every seat, revealedSeats
// only those that revealed a digest (NO_INPUTS and absence are none), and admit and release are logged as
// SeatsReserved and SeatsReleased with the job's amount and the total left.
func TestR5TheJuryCountsSeatsAndRevealedDigestsAndLogsItsReservations(t *testing.T) {
	h := newR5Chain(t)
	pool := h.jurors(16, Wei(6))
	id := h.escalated()
	h.seat(id, pool[:jurySize])
	digests := uniform(jurySize, common.HexToHash("0x900d"))
	digests[0], digests[1] = noInputs, common.Hash{}
	h.voteAndRule(id, pool[:jurySize], digests)
	for name, want := range map[string]int64{"seatedCount": jurySize, "revealedSeats": jurySize - 2} {
		values, err := h.n.readJury(call{name: name, args: []any{[32]byte(id), uint8(0)}})
		require.NoError(t, err)
		require.Equal(t, big.NewInt(want), values[0], name)
	}
	h.closeAndResolve(id)
	reserved, released := h.n.contract[JuryAddress].Events["SeatsReserved"], h.n.contract[JuryAddress].Events["SeatsReleased"]
	var amounts []string
	for _, entry := range h.n.logs {
		if entry.Topics[1] != id || entry.Topics[0] != reserved.ID && entry.Topics[0] != released.ID {
			continue
		}
		values, err := reserved.Inputs.NonIndexed().Unpack(entry.Data)
		require.NoError(t, err)
		amounts = append(amounts, values[0].(*big.Int).String()+"/"+values[1].(*big.Int).String())
	}
	need := new(big.Int).Mul(jurorFee(h.n.jobs[id]), big.NewInt(poolSeats*jurorLockMultiple)).String()
	require.Equal(t, []string{need + "/" + need, need + "/0"}, amounts, "reserved at funding, released at resolve")
}
