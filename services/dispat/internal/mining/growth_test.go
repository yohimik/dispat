//go:build !tinygo && !windows

package mining

import (
	"context"
	"fmt"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

const (
	growthCycleCount = 4
	growthPoll       = 20 * time.Millisecond
)

func (w *reexecutions) count() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.runs)
}

// TestTheJurorDutyForgetsEveryCaseItClosed runs a juror through whole cases one after another and requires its
// case set, claim and reveal marks, re-execution backlog and journaled duty state to return to empty after each.
func TestTheJurorDutyForgetsEveryCaseItClosed(t *testing.T) {
	f := newBondedFake(t)
	market, juror := f.minerMarket("JUROR", true)
	f.node.Bond(juror, sonictest.Wei(12))
	d := newDuty(market, minerCapacity{}, &models.MinerConfig{Juror: true}, zerolog.Nop())
	defer d.work.stop()
	d.decide = func(context.Context, marketapi.JobView, marketapi.RoundView, uint64, zerolog.Logger) ([32]byte, error) {
		return [32]byte(common.HexToHash("0xbad")), nil
	}
	serve := func() {
		t.Helper()
		require.NoError(t, d.serveJury(t.Context()))
	}
	for cycle := range growthCycleCount {
		id := common.HexToHash(fmt.Sprintf("0x%x", 0x700+cycle))
		seatedCase(t, f, d, id, fastRunSeconds)
		require.Len(t, d.cases, 1, "cycle %d", cycle)
		f.node.Rewind(claimWindowSeconds)
		serve()
		require.Eventually(t, func() bool { serve(); return countSent(f.node, "jury.commitVote", juror) == cycle+1 }, reexecutionWait, growthPoll)
		f.node.Rewind(fastCommitWindowSeconds)
		serve()
		f.node.Rewind(revealWindowSeconds)
		serve()
		f.node.Rewind(appealWindowSeconds)
		serve()
		serve()
		require.Equal(t, cycle+1, countSent(f.node, "market.resolve", juror), "cycle %d closes its case", cycle)
		serve()
		require.Empty(t, d.cases, "cycle %d", cycle)
		require.Empty(t, d.claimed, "cycle %d", cycle)
		require.Empty(t, d.revealed, "cycle %d", cycle)
		require.Zero(t, d.work.count(), "cycle %d", cycle)
		state, err := market.client.DutyState(t.Context())
		require.NoError(t, err)
		require.Empty(t, state.Cases, "cycle %d", cycle)
		votes, err := market.client.PendingVotes(t.Context())
		require.NoError(t, err)
		require.Empty(t, votes, "cycle %d", cycle)
	}
}

// TestTheClientDutyForgetsEveryJobThatEnded opens bonded jobs one after another, each with a journaled hand
// challenge, lets each expire, and requires the client duty's journals of opened jobs and challenges to return
// to empty after each.
func TestTheClientDutyForgetsEveryJobThatEnded(t *testing.T) {
	f := newBondedFake(t)
	client, _ := f.projectDesk("CLIENT", "50 S")
	_, jurorAddress := f.minerDesk("JUROR")
	f.node.Bond(jurorAddress, sonictest.Wei(44))
	own := common.HexToHash("0x900d")
	for cycle := range growthCycleCount {
		id := openGrowthJob(t, client.market, uint32(cycle))
		require.NoError(t, client.market.RememberBonded(t.Context(), id.Hex(), bondedRecord{Location: "dispat-offer:e30", Challenged: (*[32]byte)(&own)}))
		f.node.Rewind(2 * 3600)
		for range growthCycleCount {
			client.market.sweepClient(t.Context(), zerolog.Nop())
		}
		opened, err := client.market.client.OpenedJobs(t.Context())
		require.NoError(t, err)
		require.Empty(t, opened, "cycle %d", cycle)
		records, err := client.market.BondedRecords(t.Context())
		require.NoError(t, err)
		require.Empty(t, records, "cycle %d", cycle)
	}
}

// TestTheExposureLedgerHoldsOnlyOneWindowOfJobs commits a bonded job of a new client in every 40-day window and
// requires the journal to keep only the current window's job and nothing pending.
func TestTheExposureLedgerHoldsOnlyOneWindowOfJobs(t *testing.T) {
	f := newBondedFake(t)
	market, _ := f.minerMarket("MINER", false)
	ledger := newExposureLedger(bondedCaps{exposureMultiple: defaultClientExposureMultiple}, zerolog.Nop())
	ctx := t.Context()
	for cycle := range growthCycleCount {
		id := common.BigToHash(big.NewInt(int64(0x7100 + cycle))).Hex()
		offer := bondedOffer("2 S")
		offer.ClientWallet, offer.DependableJurorBondWei = common.BigToAddress(big.NewInt(int64(0xc100+cycle))).Hex(), sonictest.Wei(1000)
		require.NoError(t, ledger.admit(ctx, market, id, offer))
		require.NoError(t, ledger.commit(ctx, market, id))
		ledger.release(id)
		entries, err := market.exposureEntries(t.Context())
		require.NoError(t, err)
		require.Len(t, entries, 1, "cycle %d: the jobs of earlier windows are pruned", cycle)
		require.Empty(t, ledger.pending, "cycle %d", cycle)
		f.node.Rewind(exposureWindowSeconds)
	}
}

// openGrowthJob opens a 2 S bonded job of its own partition that expires an hour after the chain's current time.
func openGrowthJob(t *testing.T, market *marketplace, partition uint32) common.Hash {
	t.Helper()
	ctx := t.Context()
	head, err := market.client.Head(ctx)
	require.NoError(t, err)
	now, err := market.client.BlockTime(ctx, head)
	require.NoError(t, err)
	spec := marketapi.JobCommitment{Reward: sonictest.Wei(2), Bonded: true, Matches: 2, MaximumMiners: 2, StakeMultiple: 9, ChallengeWindow: 3600, Timeout: 60, Attempt: 1, Partition: partition, DisclosureWindow: 900,
		ExpiresAt: now + 3600, Run: common.HexToHash("0x7e"), Task: common.HexToHash("0x7a"), Recipe: common.HexToHash("0x7f"), Policy: common.HexToHash("0x70")}
	id, _, err := market.client.OpenJob(sonic.WithBudget(ctx, common.Hash(spec.Run).Hex(), market.rewardBudget), spec)
	require.NoError(t, err)
	return common.HexToHash(id)
}
