//go:build !tinygo && !windows

package mining

import (
	"context"
	"fmt"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"math/big"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

// spelledJobID has a letter at every position the spellings change.
const spelledJobID = "0xabcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"

const (
	// hostileJobLifetime keeps a disputed job open through the jury's windows, which the fake's rewinds take off it.
	hostileJobLifetime = 2 * 24 * time.Hour
	hostileJobTimeout  = 60
	hostileJurorBondS  = 20
	hostileMinerStakeS = 100
)

// jobIDSpellings are the ways of writing one job ID that the chain client reads as that job: any case, with or
// without the 0x prefix. Only the first is how the chain writes it.
func jobIDSpellings(canonical string) map[string]string {
	digits := canonical[len(jobIDPrefix):]
	mixed := []byte(digits)
	for i := range mixed {
		if i%2 == 0 {
			mixed[i] = strings.ToUpper(string(mixed[i]))[0]
		}
	}
	return map[string]string{
		"canonical":        canonical,
		"upper case":       jobIDPrefix + strings.ToUpper(digits),
		"mixed case":       jobIDPrefix + string(mixed),
		"no prefix":        digits,
		"upper, no prefix": strings.ToUpper(digits),
		"upper-case 0X":    "0X" + digits,
		"one upper digit":  jobIDPrefix + strings.ToUpper(digits[:1]) + digits[1:],
	}
}

// hostileWork is a bonded offer a hostile client signs; its job ID is set by the caller.
func hostileWork() Work {
	return Work{ID: "partition", Run: "run", Task: "task", Count: 1, Attempt: 1, ExpiresAt: time.Now().Add(hostileJobLifetime).Unix(), Image: "image",
		Terms: Offer{TimeoutSeconds: hostileJobTimeout, Matches: 2, MaximumMiners: 2, Reward: "2 S", IsBonded: true, StakeMultiple: 9, ChallengeWindowSeconds: 3600, DisclosureWindowSeconds: 600}}
}

// TestTheMinersAndTheJurorsDigestAgreeForEverySpellingOfTheJobID pins M-F1 part (ii): a miner digests the offer it
// read, a juror the announced offer under the chain's job ID; one result gives one digest whatever the offer wrote.
func TestTheMinersAndTheJurorsDigestAgreeForEverySpellingOfTheJobID(t *testing.T) {
	canonical := spelledJobID
	result := outcome{Success: true, Artifacts: artifactList{{Path: "out", Data: []byte("artifact")}}}
	failed := outcome{Log: "exit status 1"}
	for name, written := range jobIDSpellings(canonical) {
		t.Run(name, func(t *testing.T) {
			offer := hostileWork()
			offer.JobID = written
			spec, err := jobSpec(offer)
			require.NoError(t, err)
			job := marketapi.JobView{ID: canonical, Recipe: common.Hash(spec.Recipe).Hex(), Policy: common.Hash(spec.Policy).Hex()}
			location, err := offerLocation(offer)
			require.NoError(t, err)
			announced, err := announcedOffer(location, job)
			require.NoError(t, err, "the jury takes the announced offer")
			miner, err := result.digest(offer)
			require.NoError(t, err)
			juror, err := result.digest(announced)
			require.NoError(t, err)
			require.Equal(t, juror, miner, "the miner commits the digest the jury computes")
			reported, err := failed.failureEvidence(offer)
			require.NoError(t, err)
			checked, err := failed.failureEvidence(announced)
			require.NoError(t, err)
			require.Equal(t, checked, reported, "a failure report names the job as the chain does")
		})
	}
}

func TestOnlyTheChainsSpellingOfAJobIDIsCanonical(t *testing.T) {
	canonical := spelledJobID
	for name, written := range jobIDSpellings(canonical) {
		require.Equal(t, name == "canonical", isCanonicalJobID(written), name)
	}
	for _, malformed := range []string{"", "0x", "0x1", jobIDPrefix + strings.Repeat("g", hashHexDigits), canonical + "0", " " + canonical} {
		require.False(t, isCanonicalJobID(malformed), malformed)
		require.EqualError(t, checkJobID(malformed), fmt.Sprintf(nonCanonicalJobIDFormat, malformed))
	}
}

// TestAMinerRefusesAnOfferThatSpellsItsJobIDOtherwiseBeforeConnecting pins the miner's own check of an offer: it
// refuses before it connects to the chain, before any proposal, claim or spending.
func TestAMinerRefusesAnOfferThatSpellsItsJobIDOtherwiseBeforeConnecting(t *testing.T) {
	m, box, work := pickupFixture(t)
	work.JobID = jobIDPrefix + strings.ToUpper(spelledJobID[len(jobIDPrefix):])
	err := m.pick(t.Context(), postPickup(t, box, m, work))
	require.EqualError(t, err, fmt.Sprintf(nonCanonicalJobIDFormat, work.JobID))
	refs, err := box.list(t.Context(), box.source, "*/pending/*")
	require.NoError(t, err)
	require.Empty(t, refs, "no proposal is published")
}

// TestInspectRefusesAnOfferThatSpellsItsJobIDOtherwise: the miner's check against the chain names the value and
// sends nothing, for every spelling the chain client would read as the same job.
func TestInspectRefusesAnOfferThatSpellsItsJobIDOtherwise(t *testing.T) {
	f := newMarketFixture(t)
	for name, written := range jobIDSpellings(spelledJobID) {
		work := f.work
		work.JobID = written
		_, wallet, err := f.miner.Inspect(t.Context(), work)
		if name == "canonical" {
			require.NoError(t, err)
			require.Equal(t, f.wallet, wallet)
			continue
		}
		require.EqualError(t, err, fmt.Sprintf(nonCanonicalJobIDFormat, written), name)
		require.Empty(t, wallet)
	}
	require.Empty(t, f.node.estimates, "nothing is estimated, so nothing is signed")
}

// hostileMarket is a bonded job of a hostile client on the fake chain, two honest staked miners and a lone juror.
type hostileMarket struct {
	f             *bondedFake
	id            string
	client        *Desk
	alpha, beta   *marketplace
	minerWallets  []common.Address
	juror         *marketplace
	jurorWallet   common.Address
	work, written Work
}

// openHostileJob opens the job of hostileWork on the chain, as its client does, and returns the offer it signs with
// the job ID written in upper case. A juror bonds jurorBond, unless it is zero.
func openHostileJob(t *testing.T, f *bondedFake, jurorBond int64) hostileMarket {
	t.Helper()
	h := hostileMarket{f: f}
	h.juror, h.jurorWallet = f.minerMarket("JUROR", true)
	if jurorBond > 0 {
		f.node.Bond(h.jurorWallet, sonictest.Wei(jurorBond))
	}
	h.client, _ = f.projectDesk("CLIENT", "50 S")
	var alphaWallet, betaWallet common.Address
	h.alpha, alphaWallet = f.minerMarket("ALPHA", false)
	h.beta, betaWallet = f.minerMarket("BETA", false)
	h.minerWallets = []common.Address{alphaWallet, betaWallet}
	for _, wallet := range h.minerWallets {
		f.node.Deposit(wallet, sonictest.Wei(hostileMinerStakeS))
	}
	h.work = hostileWork()
	spec, err := jobSpec(h.work)
	require.NoError(t, err)
	market := h.client.market
	h.id, _, err = market.client.OpenJob(sonic.WithBudget(t.Context(), common.Hash(spec.Run).Hex(), market.rewardBudget), spec)
	require.NoError(t, err)
	require.True(t, isCanonicalJobID(h.id))
	h.work.JobID = h.id
	h.written = h.work
	h.written.JobID = jobIDPrefix + strings.ToUpper(h.id[len(jobIDPrefix):])
	return h
}

// TestAHostileClientsJobIDSpellingPutsNoHonestMinersStakeAtRisk is M-F1 end to end on the fake chain, part (i): an
// honest miner's check of the offer refuses it before it claims, so its stake is never locked for the job.
func TestAHostileClientsJobIDSpellingPutsNoHonestMinersStakeAtRisk(t *testing.T) {
	f := newBondedFake(t)
	for i := range minimumPoolTickets {
		f.node.Bond(common.BigToAddress(big.NewInt(int64(5000+i))), new(big.Int).Div(sonictest.Wei(11), big.NewInt(10)))
	}
	f.node.Rewind(dependableAgeSeconds)
	h := openHostileJob(t, f, 0)
	for _, miner := range []*marketplace{h.alpha, h.beta} {
		_, _, err := miner.Inspect(t.Context(), h.written)
		require.EqualError(t, err, fmt.Sprintf(nonCanonicalJobIDFormat, h.written.JobID))
		_, _, err = miner.Inspect(t.Context(), h.work)
		require.NoError(t, err, "the same offer naming its job as the chain does passes every check")
	}
	for _, wallet := range h.minerWallets {
		require.Zero(t, countSent(f.node, "market.claim", wallet), "no claim is sent")
		require.Zero(t, f.node.Stake(wallet).Locked.ToInt().Sign(), "no stake is locked")
	}
}

// TestAJuryUpholdsHonestMinersWhoServedAnOfferThatSpelledItsJobIDOtherwise is M-F1 end to end on the fake chain,
// part (ii): two honest miners that served the hostile offer anyway, as the miner did before the check, commit
// and reveal the digest the miner computes; the client's second wallet challenges, and an honest juror re-executes
// the offer a miner announced. The jury upholds the miners, and they are paid and keep their stake.
func TestAJuryUpholdsHonestMinersWhoServedAnOfferThatSpelledItsJobIDOtherwise(t *testing.T) {
	f := newBondedFake(t)
	h := openHostileJob(t, f, hostileJurorBondS)
	ctx := t.Context()
	// Every honest run of the task writes these artifacts; the juror's run is the same as the miners'.
	result := outcome{Success: true, Artifacts: artifactList{{Path: "out", Data: []byte("artifact")}}}
	hash, err := result.digest(h.written)
	require.NoError(t, err)
	miners := []*marketplace{h.alpha, h.beta}
	salt := [32]byte(common.HexToHash("0x5a17"))
	for i, miner := range miners {
		require.NoError(t, miner.Claim(ctx, h.written.JobID))
		require.NoError(t, h.client.market.Confirm(ctx, h.id, h.minerWallets[i].Hex()))
		require.NoError(t, rememberBonded(ctx, miner, h.written))
		require.NoError(t, miner.Commit(ctx, h.written.JobID, hash, salt))
	}
	for _, miner := range miners {
		require.NoError(t, miner.Reveal(ctx, h.written.JobID, hash, salt))
	}
	require.NoError(t, h.client.market.Accept(ctx, h.id, hash), "the client accepts the disclosed quorum")
	status, paid, err := h.client.market.Settlement(ctx, h.id)
	require.NoError(t, err)
	require.Equal(t, jobStatusChallengeable, status)
	require.Equal(t, hash, paid)
	second, _ := f.projectDesk("SECOND", "50 S")
	_, err = second.Challenge(ctx, h.id, "")
	require.NoError(t, err)
	newDuty(h.alpha, minerCapacity{}, &models.MinerConfig{}, zerolog.Nop()).sweep(ctx)
	require.Equal(t, 1, countSent(f.node, "market.announceInputs", h.minerWallets[0]), "the miner announces the offer it served")

	d := newDuty(h.juror, minerCapacity{}, &models.MinerConfig{Juror: true}, zerolog.Nop())
	defer d.work.stop()
	d.decide = func(ctx context.Context, job marketapi.JobView, _ marketapi.RoundView, head uint64, _ zerolog.Logger) ([32]byte, error) {
		// verdict without the container: the newest announced offer that hashes to the recipe, digested as rerun.
		locations, err := d.market.client.Announcements(ctx, job.ID, 0, head)
		if err != nil {
			return [32]byte{}, err
		}
		for i := len(locations) - 1; i >= 0; i-- {
			if work, err := announcedOffer(locations[i], job); err == nil {
				return result.digest(work)
			}
		}
		return [32]byte{}, errMissingInputs
	}
	serve := func() {
		t.Helper()
		require.NoError(t, d.serveJury(ctx))
	}
	f.node.Mine(6)
	serve()
	serve()
	require.Positive(t, countSent(f.node, "jury.claimSeat", h.jurorWallet), "the juror claims its seats")
	f.node.Rewind(claimWindowSeconds)
	serve()
	serve()
	require.Eventually(t, func() bool { serve(); return countSent(f.node, "jury.commitVote", h.jurorWallet) == 1 }, reexecutionWait, 20*time.Millisecond)
	f.node.Rewind(fastCommitWindowSeconds)
	serve()
	require.Equal(t, 1, countSent(f.node, "jury.revealVote", h.jurorWallet))
	f.node.Rewind(revealWindowSeconds)
	serve()
	require.Equal(t, 1, countSent(f.node, "jury.rule", h.jurorWallet))
	ruled, _ := f.node.Case(common.HexToHash(h.id))
	require.True(t, ruled.IsUpheld, "the honest juror's digest is the honest miners' digest")
	f.node.Rewind(appealWindowSeconds)
	serve()
	serve()
	status, _, err = h.client.market.Settlement(ctx, h.id)
	require.NoError(t, err)
	require.Equal(t, jobStatusAccepted, status, "the upheld payout stands")
	for _, wallet := range h.minerWallets {
		stake := f.node.Stake(wallet)
		require.Zero(t, stake.Locked.ToInt().Sign(), "no honest miner's lock is kept")
		require.Equal(t, sonictest.Wei(hostileMinerStakeS).String(), stake.Free.ToInt().String(), "no honest miner is slashed")
		require.Positive(t, stake.EscrowCredits.ToInt().Sign(), "each honest miner is paid")
	}
}

// TestAMinerMirrorsTheSourceUnderTheJobIDTheJuryFetches: the mirror ref is the chain's job ID however the offer
// wrote it, since a juror fetches the chain's.
func TestAMinerMirrorsTheSourceUnderTheJobIDTheJuryFetches(t *testing.T) {
	_, second, project := mirrorRemotes(t)
	miner := mirrorMailbox(t)
	_, err := miner.materialize(t.Context(), second)
	require.NoError(t, err)
	written := strings.ToUpper(mirroredJobID[len(jobIDPrefix):])
	require.NoError(t, miner.mirrorSource(t.Context(), mirrorURL, second, written))
	require.NoError(t, os.RemoveAll(project), "the client withholds its repository")
	_, err = mirrorMailbox(t).materializeFrom(t.Context(), second, mirroredJobID, []string{mirrorURL})
	require.NoError(t, err)
}
