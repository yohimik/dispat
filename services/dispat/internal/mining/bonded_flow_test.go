//go:build !tinygo && !windows

package mining

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/nacl/box"
)

type bondedChain struct {
	roundChain
	announced, challenged []string
	advances              int
	records               map[string]bondedRecord
	finalizeAfter         int
}

func (c *bondedChain) AnnounceInputs(_ context.Context, _, location string) error {
	c.announced = append(c.announced, location)
	return nil
}

func (c *bondedChain) Challenge(_ context.Context, id string) error {
	c.challenged = append(c.challenged, id)
	return nil
}

func (c *bondedChain) Advance(context.Context, string) (string, error) {
	c.advances++
	if c.status == jobStatusChallengeable && c.advances >= c.finalizeAfter {
		c.status = jobStatusAccepted
		return "finalize", nil
	}
	return "", nil
}

func (c *bondedChain) RememberBonded(ctx context.Context, id string, record bondedRecord) error {
	if c.records == nil {
		c.records = map[string]bondedRecord{}
	}
	c.records[id] = record
	return nil
}

func (c *bondedChain) UpdateBonded(ctx context.Context, id string, update func(*bondedRecord)) error {
	record := c.records[id]
	update(&record)
	return c.RememberBonded(ctx, id, record)
}

func (c *bondedChain) BondedRecords(ctx context.Context) (map[string]bondedRecord, error) {
	return c.records, nil
}

func (c *bondedChain) ForgetBonded(ctx context.Context, id string) error {
	delete(c.records, id)
	return nil
}

func TestTheOfferAnnouncedToAJuryHashesToTheRecipe(t *testing.T) {
	work := Work{ID: "partition", Run: "run", Task: "task", Count: 1, Attempt: 1, ExpiresAt: 1000, Image: "image", JobID: "0x01",
		Terms: Offer{TimeoutSeconds: 30, Matches: 2, MaximumMiners: 2, Reward: "2 S", IsBonded: true, StakeMultiple: 9, ChallengeWindowSeconds: 3600, DisclosureWindowSeconds: 600}}
	spec, err := jobSpec(work)
	require.NoError(t, err)
	location, err := offerLocation(work)
	require.NoError(t, err)
	job := marketapi.JobView{ID: common.HexToHash("0x02").Hex(), Recipe: common.Hash(spec.Recipe).Hex(), Policy: common.Hash(spec.Policy).Hex()}
	offer, err := announcedOffer(location, job)
	require.NoError(t, err)
	require.Equal(t, job.ID, offer.JobID, "a juror digests the offer under the job it judges")
	for _, bad := range []string{"https://example.org/offer", offerLocationPrefix + "!!", offerLocationPrefix + "e30"} {
		_, err := announcedOffer(bad, job)
		require.ErrorContains(t, err, invalidOfferError)
	}
	job.Recipe = common.Hash{1}.Hex()
	_, err = announcedOffer(location, job)
	require.ErrorContains(t, err, invalidOfferError, "an offer that does not hash to the recipe is ignored")
}

func bondedRound(t *testing.T, chain *bondedChain) (*round, outcome, [32]byte) {
	t.Helper()
	project, _ := localMailbox(t)
	peer := roundPeer(t)
	public, secret, err := box.GenerateKey(rand.Reader)
	require.NoError(t, err)
	job := Work{ID: nonce(), JobID: "bonded", Recipient: *public, Outputs: []string{"out"}, Terms: Offer{Matches: 2, MaximumMiners: 2, IsBonded: true}}
	winner := assignment{oid: "id", key: peer.identity(), wallet: "0xpaid"}
	delivered := outcome{Offer: "offer", Approval: winner.oid, Success: true, Artifacts: artifactList{{Path: "out", Data: []byte("artifact")}}}
	winner.hash, err = delivered.digest(job)
	require.NoError(t, err)
	cipher, err := delivered.seal(*public)
	require.NoError(t, err)
	_, err = peer.publish(t.Context(), peer.artifacts, job.ID+"/outcome/"+winner.oid, cipher)
	require.NoError(t, err)
	chain.status, chain.accepted = jobStatusChallengeable, winner.hash
	r := &round{mailbox: project, log: zerolog.Nop(), chain: chain, advert: "offer", job: job, secret: secret, admitted: []assignment{winner, winner}, finalPollInterval: 10 * time.Millisecond}
	return r, delivered, winner.hash
}

func TestABondedPayoutIsSampledFinalizedAndOnlyThenCollected(t *testing.T) {
	chain := &bondedChain{finalizeAfter: 3}
	r, delivered, hash := bondedRound(t, chain)
	r.sample = func() bool { return true }
	r.reexecute = func(context.Context, Work) ([32]byte, error) { return hash, nil }
	result, err := r.settle(t.Context(), r.admitted[0])
	require.NoError(t, err)
	require.Equal(t, delivered.Artifacts, result.Artifacts)
	require.Empty(t, chain.challenged, "a matching sample does not challenge")
	require.GreaterOrEqual(t, chain.advances, 3, "the payout is finalized before the delivery is read")
}

func TestABondedSampleThatDiffersChallengesWithTheAnnouncedOffer(t *testing.T) {
	chain := &bondedChain{}
	r, _, _ := bondedRound(t, chain)
	r.sample = func() bool { return true }
	r.reexecute = func(context.Context, Work) ([32]byte, error) { return [32]byte{9}, nil }
	_, err := r.settle(t.Context(), r.admitted[0])
	require.ErrorContains(t, err, challengedResultError)
	require.Equal(t, []string{"bonded"}, chain.challenged)
	require.Len(t, chain.announced, 1, "the offer is announced before the challenge")
	require.Zero(t, chain.advances, "a challenged payout is not finalized")
}

func TestABondedSampleThatCannotRunLeavesThePayoutUnchallenged(t *testing.T) {
	chain := &bondedChain{finalizeAfter: 1}
	r, _, _ := bondedRound(t, chain)
	r.sample = func() bool { return true }
	r.reexecute = func(context.Context, Work) ([32]byte, error) { return [32]byte{}, errors.New("docker down") }
	_, err := r.settle(t.Context(), r.admitted[0])
	require.NoError(t, err)
	require.Empty(t, chain.challenged)
	r, _, _ = bondedRound(t, &bondedChain{})
	r.chain.(*bondedChain).status = jobStatusCancelled
	_, err = r.settle(t.Context(), r.admitted[0])
	require.ErrorContains(t, err, unpaidResultError)
}

func TestABondedMinerHoldsItsArtifactsUntilThePayoutIsFinal(t *testing.T) {
	chain := &bondedChain{}
	project, _ := localMailbox(t)
	job := Work{ID: nonce(), JobID: "bonded", ExpiresAt: time.Now().Add(time.Hour).Unix(), Terms: Offer{IsBonded: true, Matches: 2, MaximumMiners: 2}}
	chain.status, chain.accepted = jobStatusChallengeable, [32]byte{3}
	paid := paidDelivery{chain: chain, box: project, job: job, ref: job.ID + "/outcome/x", hash: [32]byte{3}, ciphertext: []byte("sealed"), log: zerolog.Nop()}
	require.NoError(t, paid.deliver(t.Context()))
	record := chain.records["bonded"]
	require.NotNil(t, record.Delivery)
	require.Equal(t, []byte("sealed"), record.Delivery.Ciphertext)
	refs, err := project.list(t.Context(), project.artifacts, job.ID+"/outcome/*")
	require.NoError(t, err)
	require.Empty(t, refs, "nothing is delivered before the payout is final")
	encoded, err := json.Marshal(record)
	require.NoError(t, err)
	require.Contains(t, string(encoded), offerLocationPrefix)
}

func TestBondsFollowTheJurorFee(t *testing.T) {
	two := new(big.Int).Mul(big.NewInt(2), big.NewInt(1e18))
	hundred := new(big.Int).Mul(big.NewInt(100), big.NewInt(1e18))
	require.Equal(t, new(big.Int).Mul(big.NewInt(5), big.NewInt(1e17)), challengeBond(two), "five fees of the 0.1 S floor")
	require.Equal(t, new(big.Int).Mul(big.NewInt(25), big.NewInt(1e18)), challengeBond(hundred), "five fees of 5 S")
	require.Equal(t, new(big.Int).Mul(big.NewInt(55), big.NewInt(1e18)), appealBond(hundred), "eleven fees")
}

// A miner's duty can escalate a disagreement before the first node does: the first node then finds the job with
// the jury and ends the task instead of waiting for a step of its own until the job expires.
func TestAFirstNodeStopsEscalatingOnceAMinerSentTheJobToTheJury(t *testing.T) {
	chain := &bondedChain{}
	chain.status = jobStatusDisputed
	r, _, _ := bondedRound(t, chain)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	err := r.escalate(ctx)
	require.ErrorContains(t, err, disagreedBondedError)
	require.NoError(t, ctx.Err(), "the escalation returns at once")
	require.Zero(t, chain.advances, "nothing is left to send")
}

// jobDeadline and slowerThanTheDeadline time a bonded settlement whose sample or finalization outlives the job.
const (
	jobDeadline           = 200 * time.Millisecond
	slowerThanTheDeadline = 400 * time.Millisecond
)

// TestABondedSettlementOutlivingTheJobDeadlineStillCollects: a matching sample or a finalization that ends past
// the job's deadline is followed by the verified proof and the collection on the delivery's context.
func TestABondedSettlementOutlivingTheJobDeadlineStillCollects(t *testing.T) {
	for _, name := range []string{"sample", "finalization"} {
		t.Run(name, func(t *testing.T) {
			chain := &bondedChain{}
			r, delivered, hash := bondedRound(t, chain)
			r.delivery = t.Context()
			if name == "sample" {
				r.sample = func() bool { return true }
				r.reexecute = func(ctx context.Context, _ Work) ([32]byte, error) {
					select {
					case <-ctx.Done():
						return [32]byte{}, ctx.Err()
					case <-time.After(slowerThanTheDeadline):
						return hash, nil
					}
				}
			} else {
				chain.finalizeAfter = int(slowerThanTheDeadline / r.finalPollInterval)
			}
			ctx, cancel := context.WithTimeout(t.Context(), jobDeadline)
			defer cancel()
			result, err := r.settle(ctx, r.admitted[0])
			require.NoError(t, err)
			require.ErrorIs(t, ctx.Err(), context.DeadlineExceeded, "the settlement outlived the job's deadline")
			require.Equal(t, delivered.Artifacts, result.Artifacts)
			require.Empty(t, chain.challenged)
		})
	}
}
