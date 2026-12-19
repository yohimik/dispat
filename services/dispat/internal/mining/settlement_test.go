//go:build !tinygo && !windows

package mining

import (
	"context"
	"crypto/rand"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/nacl/box"
)

type settlementChain struct {
	roundChain
	timedOut, excused, confirmed []string
	evidence                     [32]byte
	released                     []bool
	disclosable                  bool
}

func (c *settlementChain) Open(context.Context, Work) (string, error) { return "paid", nil }

func (c *settlementChain) Confirm(_ context.Context, _, wallet string) error {
	c.confirmed = append(c.confirmed, wallet)
	return nil
}

func (c *settlementChain) TimeoutAssignment(_ context.Context, _, wallet string) error {
	c.timedOut = append(c.timedOut, wallet)
	return nil
}

func (c *settlementChain) ExcuseFailure(_ context.Context, _, wallet string, evidence [32]byte) error {
	c.excused = append(c.excused, wallet)
	c.evidence = evidence
	return nil
}

func (c *settlementChain) Release(_ context.Context, _ string, isCancellable bool) (bool, error) {
	c.released = append(c.released, isCancellable)
	return true, nil
}

func (c *settlementChain) IsDisclosable(context.Context, string) (bool, error) {
	return c.disclosable, nil
}

func settlementRound(t *testing.T, chain Chainx) *round {
	t.Helper()
	project, _ := localMailbox(t)
	public, secret, err := box.GenerateKey(rand.Reader)
	require.NoError(t, err)
	job := Work{ID: nonce(), JobID: "paid", Recipient: *public, Terms: Offer{Matches: 1, MaximumMiners: 1, TimeoutSeconds: 30}}
	return &round{mailbox: project, chain: chain, job: job, advert: nonce(), secret: secret, log: zerolog.Nop(), seen: map[string]bool{}}
}

func TestSilentMinerIsTimedOutAndReplacedWithinTheJob(t *testing.T) {
	f := newMarketFixture(t)
	chain := &settlementChain{}
	r := settlementRound(t, chain)
	silent, replacement := roundPeer(t), roundPeer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	var err error
	r.advert, err = r.publish(ctx, r.source, r.job.ID+taskSuffix, r.job)
	require.NoError(t, err)
	r.admitted = []assignment{{key: silent.identity(), oid: "silent", wallet: "0xsilent", deadline: time.Now().Add(time.Second - outcomeGrace)}}
	p := proposal{Offer: r.advert, Name: "replacement", Wallet: f.wallet}
	p.WalletSignature, err = f.miner.signProposal(p, replacement.identity())
	require.NoError(t, err)
	pending, err := replacement.publish(ctx, replacement.result, r.job.ID+"/pending/"+nonce(), p)
	require.NoError(t, err)
	worker := make(chan error, 1)
	go func() {
		var a approval
		oid, err := replacement.await(ctx, replacement.source, r.job.ID+"/assigned/"+pending, r.identity(), &a)
		if err == nil {
			var cipher []byte
			cipher, err = outcome{Offer: r.advert, Approval: oid, Success: true}.seal(r.job.Recipient)
			if err == nil {
				_, err = replacement.publish(ctx, replacement.result, r.job.ID+"/outcome/"+oid, cipher)
			}
		}
		worker <- err
	}()
	require.NoError(t, r.receiveAll(ctx, 0, 1, 20*time.Second))
	require.NoError(t, <-worker)
	require.Equal(t, []string{"0xsilent"}, chain.timedOut, "the silent miner alone is timed out")
	require.Equal(t, []string{f.wallet}, chain.confirmed)
	require.Len(t, r.admitted, 1)
	require.Equal(t, replacement.identity(), r.admitted[0].key)
	require.NotEmpty(t, r.admitted[0].hash)
}

func TestReportedFailureIsExcusedWithItsSignedEvidence(t *testing.T) {
	chain := &settlementChain{}
	r := settlementRound(t, chain)
	peer := roundPeer(t)
	ctx := t.Context()
	a := assignment{key: peer.identity(), oid: nonce(), wallet: "0xfailed", deadline: time.Now().Add(time.Minute)}
	failed := outcome{Offer: r.advert, Approval: a.oid, Success: false, Log: "exit 1"}
	cipher, err := failed.seal(r.job.Recipient)
	require.NoError(t, err)
	_, err = peer.publish(ctx, peer.result, r.job.ID+"/outcome/"+a.oid, cipher)
	require.NoError(t, err)
	require.ErrorIs(t, r.receive(ctx, &a), errSettledFailure)
	evidence, err := failed.digest(r.job)
	require.NoError(t, err)
	require.Equal(t, []string{"0xfailed"}, chain.excused)
	require.Equal(t, evidence, chain.evidence)
}

func TestFailedPaidJobReleasesItsEscrow(t *testing.T) {
	chain := &settlementChain{}
	r := settlementRound(t, chain)
	_, err := r.perform(t.Context(), time.Second)
	require.ErrorIs(t, err, errUnclaimed)
	require.Equal(t, []bool{true}, chain.released, "a failed job is cancelled and refunded at once")
}

func TestMinerDisclosesWithoutWaitingForTheClient(t *testing.T) {
	chain := &settlementChain{}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	require.ErrorIs(t, awaitDisclosure(ctx, chain, "paid"), context.DeadlineExceeded)
	chain.disclosable = true
	require.NoError(t, awaitDisclosure(t.Context(), chain, "paid"))
}
