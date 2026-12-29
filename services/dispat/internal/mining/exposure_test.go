//go:build !tinygo && !windows

package mining

import (
	"math/big"
	"sync"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

const (
	// The economics review's M3 trace: one operator's 3,520 S in 11 wallets, 64 tickets of 55 S at 100 S.
	operatorWallets        = 11
	operatorFullWallets    = 9
	operatorFullWalletS    = 330
	operatorSmallWalletS   = 275
	exposureWindowSeconds  = 40 * 86400
	dependableAgeSeconds   = 4 * 86400
	operatorDependableBond = "3520 S"
)

func bondedOffer(reward string) Offer {
	return Offer{Reward: reward, TimeoutSeconds: 60, Matches: 2, MaximumMiners: 2, IsBonded: true, StakeMultiple: 9, ChallengeWindowSeconds: 3600, DisclosureWindowSeconds: 900}
}

func TestBondedCapsRefuseARewardAndAStakeMultipleAboveTheMinersCaps(t *testing.T) {
	repo := models.MinerRepository{URL: "https://example.invalid/project.git"}
	cfg := &models.MinerConfig{Economics: &models.MinerEconomics{}}
	require.NoError(t, Eligible(cfg, repo, bondedOffer("100 S")), "no caps by default")
	cfg.Economics.MaximumBondedReward = "50 S"
	require.EqualError(t, Eligible(cfg, repo, bondedOffer("100 S")), "bonded job reward 100 S is above economics.maximumBondedReward 50 S")
	require.NoError(t, Eligible(cfg, repo, bondedOffer("50 S")))
	cfg.Economics.MaximumStakeMultiple = 5
	require.EqualError(t, Eligible(cfg, repo, bondedOffer("50 S")), "bonded job locks 9 times the miner's share, above economics.maximumStakeMultiple 5")
	pinned := bondedOffer("100 S")
	pinned.IsBonded, pinned.StakeMultiple, pinned.ClientScore = false, 0, maximumReputationPoints
	require.NoError(t, Eligible(cfg, repo, pinned), "the caps bound bonded jobs only")
}

func TestInvalidBondedCapsAreRefusedAtLoad(t *testing.T) {
	for _, tc := range []struct {
		economics models.MinerEconomics
		message   string
	}{
		{models.MinerEconomics{MaximumBondedReward: "0 S"}, maximumBondedRewardError},
		{models.MinerEconomics{MaximumBondedReward: "ten"}, maximumBondedRewardError},
		{models.MinerEconomics{MaximumStakeMultiple: 2}, maximumStakeMultipleError},
		{models.MinerEconomics{MaximumStakeMultiple: 20}, maximumStakeMultipleError},
		{models.MinerEconomics{ClientExposureMultiple: -1}, clientExposureMultipleError},
	} {
		require.EqualError(t, ValidateLimits(&models.MinerConfig{Economics: &tc.economics}), tc.message)
	}
	caps, err := parseBondedCaps(nil)
	require.NoError(t, err)
	require.Equal(t, int64(defaultClientExposureMultiple), caps.exposureMultiple)
}

// TestAMinerRefusesAJobWhosePoolHoldsNoTicketAtItsSeatLock: 64 wallets of 1.1 S judge a 2 S job; at 100 S the
// seat lock is 55 S and the same bond holds no ticket, so the miner's check at the job's own seat lock refuses it.
func TestAMinerRefusesAJobWhosePoolHoldsNoTicketAtItsSeatLock(t *testing.T) {
	f := newBondedFake(t)
	market, miner := f.minerMarket("MINER", false)
	for i := range minimumPoolTickets {
		f.node.Bond(common.BigToAddress(big.NewInt(int64(5000+i))), new(big.Int).Div(sonictest.Wei(11), big.NewInt(10)))
	}
	f.node.Rewind(dependableAgeSeconds)
	client := common.HexToAddress("0xc1")
	small, large := common.HexToHash("0x2001"), common.HexToHash("0x2002")
	f.node.AddJob(sonictest.JobOptions{ID: small, Client: client, Reward: (*hexutil.Big)(sonictest.Wei(2)), Status: sonictest.StatusOpen})
	f.node.AddJob(sonictest.JobOptions{ID: large, Client: client, Reward: (*hexutil.Big)(sonictest.Wei(100)), Status: sonictest.StatusOpen})
	for id, gross := range map[common.Hash]*big.Int{small: sonictest.Wei(2), large: sonictest.Wei(100)} {
		created, err := market.client.CreatedBlock(t.Context(), id.Hex())
		require.NoError(t, err)
		_, err = market.checkPool(t.Context(), gross, created, false, zerolog.Nop(), client.Hex(), miner.Hex())
		if gross.Cmp(sonictest.Wei(2)) == 0 {
			require.NoError(t, err, "64 tickets of 1.1 S")
			continue
		}
		require.ErrorContains(t, err, "holds 0 dependable seat-equivalents outside its parties")
		require.ErrorContains(t, err, "at a 55 S seat lock")
	}
}

// operatorPool bonds the review's one-operator pool and ages it: it passes every pool check at 100 S.
func operatorPool(f *bondedFake) {
	for i := range operatorWallets {
		bond := sonictest.Wei(operatorSmallWalletS)
		if i < operatorFullWallets {
			bond = sonictest.Wei(operatorFullWalletS)
		}
		f.node.Bond(common.BigToAddress(big.NewInt(int64(7000+i))), bond)
	}
	f.node.Rewind(dependableAgeSeconds)
}

// TestTheClientExposureCapsAPoolOfOneOperatorUntilTheWindowEnds: one operator's 11 aged wallets pass every pool
// check for a 100 S job (64 dependable tickets, none above a tenth), yet bond worth 35.2 rewards cannot judge two
// of one client's jobs: the second is refused in numbers, also after a restart, until the first is 40 days old.
func TestTheClientExposureCapsAPoolOfOneOperatorUntilTheWindowEnds(t *testing.T) {
	f := newBondedFake(t)
	market, miner := f.minerMarket("MINER", false)
	operatorPool(f)
	ctx := t.Context()
	client, other := common.HexToAddress("0xc1"), common.HexToAddress("0xc2")
	offers := map[string]Offer{}
	for i, owner := range []common.Address{client, client, other} {
		id := common.BigToHash(big.NewInt(int64(0x3001 + i)))
		f.node.AddJob(sonictest.JobOptions{ID: id, Client: owner, Reward: (*hexutil.Big)(sonictest.Wei(100)), Status: sonictest.StatusOpen})
		created, err := market.client.CreatedBlock(ctx, id.Hex())
		require.NoError(t, err)
		report, err := market.checkPool(ctx, sonictest.Wei(100), created, false, zerolog.Nop(), owner.Hex(), miner.Hex())
		require.NoError(t, err, "the operator's pool passes the pool check")
		require.Equal(t, uint64(minimumPoolTickets), report.Tickets)
		offer := bondedOffer("100 S")
		offer.ClientWallet, offer.DependableJurorBondWei = owner.Hex(), report.DependableWei()
		offers[id.Hex()] = offer
	}
	first, second, third := common.BigToHash(big.NewInt(0x3001)).Hex(), common.BigToHash(big.NewInt(0x3002)).Hex(), common.BigToHash(big.NewInt(0x3003)).Hex()
	ledger := newExposureLedger(bondedCaps{exposureMultiple: defaultClientExposureMultiple}, zerolog.Nop())
	require.NoError(t, ledger.admit(ctx, market, first, offers[first]))
	err := ledger.admit(ctx, market, second, offers[second])
	require.EqualError(t, err, "bonded jobs from client "+client.Hex()+" would hold 200 S of rewards within 40 days with this job of 100 S: the juror pool's dependable bond of "+operatorDependableBond+" divided by economics.clientExposureMultiple 32 allows 110 S",
		"a job admitted and not yet committed counts")
	require.NoError(t, ledger.admit(ctx, market, third, offers[third]), "another client has its own bound")
	ledger.release(third)
	require.NoError(t, ledger.commit(ctx, market, first))
	require.Empty(t, ledger.pending, "nothing stays pending")

	restarted := newExposureLedger(bondedCaps{exposureMultiple: defaultClientExposureMultiple}, zerolog.Nop())
	require.ErrorContains(t, restarted.admit(ctx, market, second, offers[second]), "would hold 200 S", "the journal outlives the process")
	f.node.Rewind(exposureWindowSeconds)
	require.NoError(t, restarted.admit(ctx, market, second, offers[second]), "the first job is 40 days old")
	entries, err := market.exposureEntries(t.Context())
	require.NoError(t, err)
	require.Empty(t, entries, "the old entry is pruned from the journal")
	restarted.release(second)
	require.Empty(t, restarted.pending)
}

// TestAHeldJobCountsAgainstItsClientWhateverItsAge: a job the miner still holds stake in stays in the bound past
// the window, until its record is forgotten.
func TestAHeldJobCountsAgainstItsClientWhateverItsAge(t *testing.T) {
	f := newBondedFake(t)
	market, _ := f.minerMarket("MINER", false)
	ctx := t.Context()
	offer := bondedOffer("100 S")
	offer.ClientWallet, offer.DependableJurorBondWei = "0x00000000000000000000000000000000000000c1", sonictest.Wei(3520)
	held, later := common.BigToHash(big.NewInt(0x4001)).Hex(), common.BigToHash(big.NewInt(0x4002)).Hex()
	ledger := newExposureLedger(bondedCaps{exposureMultiple: defaultClientExposureMultiple}, zerolog.Nop())
	require.NoError(t, ledger.admit(ctx, market, held, offer))
	require.NoError(t, market.RememberBonded(t.Context(), held, bondedRecord{}))
	require.NoError(t, ledger.commit(ctx, market, held))
	f.node.Rewind(exposureWindowSeconds)
	require.ErrorContains(t, ledger.admit(ctx, market, later, offer), "would hold 200 S")
	require.NoError(t, market.ForgetBonded(t.Context(), held))
	require.NoError(t, ledger.admit(ctx, market, later, offer))
}

func TestAnExposureCheckWithoutThePoolsMeasurementIsRefused(t *testing.T) {
	f := newBondedFake(t)
	market, _ := f.minerMarket("MINER", false)
	ledger := newExposureLedger(bondedCaps{exposureMultiple: defaultClientExposureMultiple}, zerolog.Nop())
	require.EqualError(t, ledger.admit(t.Context(), market, "0x01", bondedOffer("2 S")), unknownExposureError)
	require.EqualError(t, ledger.commit(t.Context(), market, "0x01"), unknownExposureError)
	require.NoError(t, market.client.SaveExposureLedger(t.Context(), []byte(`{"not":"a list"}`)))
	offer := bondedOffer("2 S")
	offer.ClientWallet, offer.DependableJurorBondWei = "0xc1", sonictest.Wei(100)
	require.ErrorContains(t, ledger.admit(t.Context(), market, "0x01", offer), "the miner's journal of bonded jobs per client is invalid")
}

// TestConcurrentPickupsOfOneClientPassTheBoundOnce: the miner's slots pick offers in parallel, and the bound counts
// a job from its admission, so of eight pickups of one client's jobs that fit once, one is admitted.
func TestConcurrentPickupsOfOneClientPassTheBoundOnce(t *testing.T) {
	f := newBondedFake(t)
	market, _ := f.minerMarket("MINER", false)
	offer := bondedOffer("100 S")
	offer.ClientWallet, offer.DependableJurorBondWei = "0x00000000000000000000000000000000000000c1", sonictest.Wei(3520)
	ledger := newExposureLedger(bondedCaps{exposureMultiple: defaultClientExposureMultiple}, zerolog.Nop())
	const pickups = 8
	admitted := make(chan error, pickups)
	var group sync.WaitGroup
	for i := range pickups {
		group.Go(func() {
			admitted <- ledger.admit(t.Context(), market, common.BigToHash(big.NewInt(int64(0x5000+i))).Hex(), offer)
		})
	}
	group.Wait()
	close(admitted)
	passed := 0
	for err := range admitted {
		if err == nil {
			passed++
		}
	}
	require.Equal(t, 1, passed)
}
