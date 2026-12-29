//go:build !tinygo && !windows

package mining

import (
	"bytes"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

func TestTheSeedStepFollowsTheDeadlineAndTheHashHorizon(t *testing.T) {
	r := marketapi.RoundView{DrawBlock: 100, SeedDeadline: 5000}
	for _, c := range []struct {
		head, now uint64
		want      string
	}{
		{100, 10, nothingDueStep}, {101, 10, seedDrawStep}, {355, 10, seedDrawStep}, {356, 10, seedRescheduleStep}, {90, 5000, seedLapseStep},
	} {
		require.Equal(t, c.want, seedStep(c.head, c.now, r), "head %d at %d", c.head, c.now)
	}
}

func TestAThreeMinerQuorumNeedsAStakeMultipleOfFive(t *testing.T) {
	require.ErrorContains(t, CheckTrioStake(3, 4), "at least 5 for a three-miner quorum")
	require.NoError(t, CheckTrioStake(3, 5))
	require.NoError(t, CheckTrioStake(2, 3))
}

// TestAPoolWhoseCapacityIsReservedIsRefusedInWords pins R5's gate: a 10 S job reserves 176 fees (88 S) and is
// refused while open jobs reserve the rest of the bond that can back it, or while that bond is being released.
func TestAPoolWhoseCapacityIsReservedIsRefusedInWords(t *testing.T) {
	capacity := marketapi.PoolCapacity{FrozenWei: sonictest.Wei(176), BondedWei: sonictest.Wei(176), ReservedWei: sonictest.Wei(89), NeedWei: sonictest.Wei(88)}
	report := PoolReport{SeatLockWei: sonictest.Wei(1), IsNew: true, Capacity: capacity, Tickets: 100, Largest: 5}
	err := report.Check(true)
	require.ErrorContains(t, err, "the juror pool's capacity is exhausted (ShallowPool): open bonded jobs reserve 89 S of the 176 S", "the override never relaxes the chain's own gate")
	require.ErrorContains(t, err, "this job needs 88 S more, 176 juror fees; the pool must hold 8.8 times the rewards of all open bonded jobs. Wait until open bonded jobs end")
	report.Capacity.ReservedWei = sonictest.Wei(88)
	require.NoError(t, report.Check(false), "two reservations of 88 S fit 176 S")
	report.Capacity.BondedWei = sonictest.Wei(175)
	require.ErrorContains(t, report.Check(false), "of the 175 S of juror bond", "bond being released backs no new job")
	report.IsNew = false
	require.NoError(t, report.Check(false), "a created job was reserved when it was funded")
}

// TestEveryPoolTheCheckAdmitsSeatsAnAppealFromFreshTickets pins why the pool check needs no appeal warning: an appeal
// bars the appellant's wallet and the first round's five tickets (DispatJury.claimSeat), and a pool the check admits,
// even shallow, keeps at least 11 fresh dependable tickets outside both, whichever wallet appeals.
func TestEveryPoolTheCheckAdmitsSeatsAnAppealFromFreshTickets(t *testing.T) {
	admitted := 0
	for tickets := uint64(0); tickets <= 2*minimumPoolTickets; tickets++ {
		for largest := uint64(0); largest <= tickets; largest++ {
			report := PoolReport{SeatLockWei: sonictest.Wei(1), Tickets: tickets, Largest: largest}
			if report.Check(true) != nil {
				continue
			}
			admitted++
			require.GreaterOrEqual(t, tickets-largest-jurySize, uint64(appealSize), "%d tickets, largest wallet %d", tickets, largest)
		}
	}
	require.NotZero(t, admitted)
	require.Error(t, PoolReport{SeatLockWei: sonictest.Wei(1), Tickets: hardPoolTickets, Largest: hardPoolTickets/maximumWalletShare + 1}.Check(true),
		"a wallet above a tenth is refused before it could keep an appeal short of fresh tickets")
}

func TestAJobPostedOnAShallowPoolIsRefusedBeforeTheChainWouldRevert(t *testing.T) {
	f := newBondedFake(t)
	client, _ := f.projectDesk("CLIENT", "50 S")
	_, juror := f.minerDesk("JUROR")
	f.node.Bond(juror, sonictest.Wei(15))
	var logs bytes.Buffer
	_, err := client.market.checkPool(t.Context(), sonictest.Wei(2), 0, true, zerolog.New(&logs))
	require.ErrorContains(t, err, "ShallowPool", "15 S of bond cannot back the 17.6 S a 2 S job reserves")
}

// TestAJurorDrawsTheSeedOfACaseItHoldsTicketsFor: a juror records the seed of every case its bond buys a ticket
// in, seated or not, and leaves a case its bond does not reach.
func TestAJurorDrawsTheSeedOfACaseItHoldsTicketsFor(t *testing.T) {
	f := newBondedFake(t)
	market, juror := f.minerMarket("JUROR", true)
	poor, poorAddress := f.minerMarket("POOR", true)
	f.node.Bond(juror, sonictest.Wei(6))
	f.node.Bond(poorAddress, sonictest.Wei(1))
	id := common.HexToHash("0x11")
	disputedJob(t, f, id, common.HexToAddress("0xc1"), common.HexToAddress("0x01"), common.HexToAddress("0x02"))
	f.node.Mine(6)
	newDuty(poor, minerCapacity{}, &models.MinerConfig{Juror: true}, zerolog.Nop()).serveJury(t.Context())
	require.Zero(t, countSent(f.node, "jury.draw", poorAddress), "1 S of bond buys no ticket at a 1.1 S lock")
	require.NoError(t, newDuty(market, minerCapacity{}, &models.MinerConfig{Juror: true}, zerolog.Nop()).serveJury(t.Context()))
	require.Equal(t, 1, countSent(f.node, "jury.draw", juror))
	current, _ := f.node.Case(id)
	require.Equal(t, sonictest.PhaseClaiming, current.Phase)
}

func TestAMinerLoopLapsesASeedNobodyDrewForADay(t *testing.T) {
	f := newBondedFake(t)
	market, miner := f.minerMarket("MINER", false)
	id := common.HexToHash("0x12")
	disputedJob(t, f, id, common.HexToAddress("0xc1"), miner, common.HexToAddress("0x02"))
	require.NoError(t, market.RememberBonded(t.Context(), id.Hex(), bondedRecord{Location: "dispat-offer:e30"}))
	f.node.Mine(300)
	newDuty(market, minerCapacity{}, &models.MinerConfig{}, zerolog.Nop()).sweep(t.Context())
	r, err := market.client.JuryRound(t.Context(), id.Hex(), 0)
	require.NoError(t, err)
	require.Equal(t, uint16(1), r.Reschedules, "a seed block past the hash horizon is rescheduled by the miner's loop")
	f.node.Rewind(86400)
	newDuty(market, minerCapacity{}, &models.MinerConfig{}, zerolog.Nop()).sweep(t.Context())
	current, _ := f.node.Case(id)
	require.Equal(t, sonictest.PhaseFinal, current.Phase, "the lapse ends the case: the paid digest stands")
	require.Equal(t, [32]byte(common.HexToHash("0xbad")), current.Verdict)
}

func TestTheBondedEstimateQuotesTheGrossedUpSilentCharge(t *testing.T) {
	quote, err := sonic.EstimateBonded(sonictest.Wei(10), 2, 3)
	require.NoError(t, err)
	require.Equal(t, []string{"10.725 S", "8.775 S"}, []string{sonic.FormatAmount(quote.LockWei[0]), sonic.FormatAmount(quote.LockWei[1])})
	require.Equal(t, []string{"5 S", "6 S"}, []string{sonic.FormatAmount(quote.SilentChargeWei[0]), sonic.FormatAmount(quote.SilentChargeWei[1])},
		"one 0.5 S fee plus the other rank's share grossed up by the 35 % commission")
	trio, err := sonic.EstimateBonded(sonictest.Wei(10), 3, 5)
	require.NoError(t, err)
	require.Equal(t, "8 S", sonic.FormatAmount(trio.SilentChargeWei[2]), "a fee and 4.875 S grossed up to 7.5 S, under the 8.125 S lock")
}

// TestEveryLoopDrawsAgainAfterADrawThatLandedPastTheHorizon pins the repeat-draw rule: a draw sent while the seed
// block was drawable but mined past the hash horizon only schedules a new seed block, and the next pass of each
// loop, and the next `case next`, draws again until the seed is recorded.
func TestEveryLoopDrawsAgainAfterADrawThatLandedPastTheHorizon(t *testing.T) {
	type loop struct {
		name  string
		start func(f *bondedFake) (common.Hash, common.Address, func())
	}
	for _, l := range []loop{
		{"miner duty", func(f *bondedFake) (common.Hash, common.Address, func()) {
			id := common.HexToHash("0x13")
			market, miner := f.minerMarket("MINER", false)
			disputedJob(t, f, id, common.HexToAddress("0xc1"), miner, common.HexToAddress("0x02"))
			require.NoError(t, market.RememberBonded(t.Context(), id.Hex(), bondedRecord{Location: "dispat-offer:e30"}))
			return id, miner, func() { newDuty(market, minerCapacity{}, &models.MinerConfig{}, zerolog.Nop()).sweep(t.Context()) }
		}},
		{"juror duty", func(f *bondedFake) (common.Hash, common.Address, func()) {
			id := common.HexToHash("0x13")
			market, juror := f.minerMarket("JUROR", true)
			f.node.Bond(juror, sonictest.Wei(6))
			disputedJob(t, f, id, common.HexToAddress("0xc1"), common.HexToAddress("0x01"), common.HexToAddress("0x02"))
			duty := newDuty(market, minerCapacity{}, &models.MinerConfig{Juror: true}, zerolog.Nop())
			return id, juror, func() { require.NoError(t, duty.serveJury(t.Context())) }
		}},
		{"client duty", func(f *bondedFake) (common.Hash, common.Address, func()) {
			client, clientAddress := f.projectDesk("CLIENT", "50 S")
			_, pool := f.minerDesk("POOL")
			f.node.Bond(pool, sonictest.Wei(27))
			opened := openBondedJob(t, client.market, 2)
			f.node.Disclose(opened, common.HexToHash("0xbad"), []common.Address{common.HexToAddress("0x01"), common.HexToAddress("0x02")}, 60)
			watcher, _ := f.projectDesk("WATCHER", "50 S")
			_, err := watcher.Challenge(t.Context(), opened.Hex(), "")
			require.NoError(t, err)
			return opened, clientAddress, func() { client.market.sweepClient(t.Context(), zerolog.Nop()) }
		}},
		{"case next", func(f *bondedFake) (common.Hash, common.Address, func()) {
			id := common.HexToHash("0x13")
			desk, address := f.minerDesk("STEPPER")
			disputedJob(t, f, id, common.HexToAddress("0xc1"), common.HexToAddress("0x01"), common.HexToAddress("0x02"))
			return id, address, func() {
				_, err := desk.Next(t.Context(), id.Hex())
				require.NoError(t, err)
			}
		}},
	} {
		t.Run(l.name, func(t *testing.T) {
			f := newBondedFake(t)
			id, sender, pass := l.start(f)
			reader, _ := f.minerMarket("READER", false)
			f.node.Mine(6)
			f.node.Delay("jury.draw", 300)
			pass()
			r, err := reader.client.JuryRound(t.Context(), id.Hex(), 0)
			require.NoError(t, err)
			require.Equal(t, uint16(1), r.Reschedules, "the late draw only rescheduled the seed")
			current, _ := f.node.Case(id)
			require.Equal(t, sonictest.PhaseSeeding, current.Phase)
			pass()
			require.Equal(t, 1, countSent(f.node, "jury.draw", sender), "nothing to draw before the new seed block")
			f.node.Mine(6)
			pass()
			require.Equal(t, 2, countSent(f.node, "jury.draw", sender), "the loop draws again")
			current, _ = f.node.Case(id)
			require.Equal(t, sonictest.PhaseClaiming, current.Phase, "and the seed is recorded")
		})
	}
}

// A loop logs what its step did: a draw that landed past the horizon is reported as the reschedule it was.
func TestALateDrawIsReportedAsTheRescheduleItWas(t *testing.T) {
	f := newBondedFake(t)
	desk, _ := f.minerDesk("STEPPER")
	id := common.HexToHash("0x14")
	disputedJob(t, f, id, common.HexToAddress("0xc1"), common.HexToAddress("0x01"), common.HexToAddress("0x02"))
	f.node.Mine(6)
	f.node.Delay("jury.draw", 300)
	step, err := desk.Next(t.Context(), id.Hex())
	require.NoError(t, err)
	require.Equal(t, seedRescheduleStep, step)
	f.node.Mine(6)
	step, err = desk.Next(t.Context(), id.Hex())
	require.NoError(t, err)
	require.Equal(t, seedDrawStep, step)
}
