//go:build !tinygo && !windows

package mining

import (
	"context"
	"crypto/rand"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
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
	r.factory = sonic.MarketplaceFactory{}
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
	pending, err := replacement.publish(ctx, replacement.artifacts, r.job.ID+"/pending/"+nonce(), p)
	require.NoError(t, err)
	worker := make(chan error, 1)
	go func() {
		var a approval
		oid, err := replacement.await(ctx, replacement.source, r.job.ID+"/assigned/"+pending, r.identity(), &a)
		if err == nil {
			var cipher []byte
			cipher, err = outcome{Offer: r.advert, Approval: oid, Success: true}.claim([32]byte{7}).seal(r.job.Recipient)
			if err == nil {
				_, err = replacement.publish(ctx, replacement.artifacts, r.job.ID+claimInfix+oid, cipher)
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
	evidence, err := failed.failureEvidence(r.job)
	require.NoError(t, err)
	constant, err := failed.digest(r.job)
	require.NoError(t, err)
	other, err := outcome{Log: "another run"}.failureEvidence(r.job)
	require.NoError(t, err)
	require.NotEqual(t, constant, evidence, "failure evidence depends on the run, not only on the offer")
	require.NotEqual(t, other, evidence)
	// A claim whose evidence is not the hash of the run it sealed is never excused.
	forged := a
	forged.oid, forged.wallet = nonce(), "0xforged"
	cipher, err := outcome{Offer: r.advert, Approval: forged.oid, Log: "exit 1"}.claim(constant).seal(r.job.Recipient)
	require.NoError(t, err)
	_, err = peer.publish(ctx, peer.artifacts, r.job.ID+claimInfix+forged.oid, cipher)
	require.NoError(t, err)
	require.ErrorContains(t, r.receive(ctx, &forged), unverifiedFailureError)
	require.Empty(t, chain.excused)
	cipher, err = failed.claim(evidence).seal(r.job.Recipient)
	require.NoError(t, err)
	_, err = peer.publish(ctx, peer.artifacts, r.job.ID+claimInfix+a.oid, cipher)
	require.NoError(t, err)
	require.ErrorIs(t, r.receive(ctx, &a), errSettledFailure)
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

type deliveryChain struct {
	settlementChain
	status           string
	paid             [32]byte
	acceptCalls      int
	expireCalls      int
	isAcceptableHere bool
}

func (c *deliveryChain) Settlement(context.Context, string) (string, [32]byte, error) {
	return c.status, c.paid, nil
}

func (c *deliveryChain) IsAcceptable(context.Context, string, [32]byte) (bool, error) {
	return c.isAcceptableHere, nil
}

func (c *deliveryChain) Accept(_ context.Context, _ string, hash [32]byte) error {
	c.acceptCalls++
	c.status, c.paid = jobStatusAccepted, hash
	return nil
}

func (c *deliveryChain) SettlementRank(context.Context, string, [32]byte) (SettlementRank, error) {
	return SettlementRank{Matching: 1, IsListed: true}, nil
}

func (c *deliveryChain) Expire(context.Context, string) error {
	c.expireCalls++
	c.status = "expired"
	return nil
}

func TestPaidMinerSettlesAndReleasesArtifactsOnlyAfterPayment(t *testing.T) {
	box, _ := localMailbox(t)
	hash := [32]byte{5}
	for _, tc := range []struct {
		name                      string
		chain                     *deliveryChain
		expiresAt                 time.Time
		wantDelivered             bool
		wantAccepts, wantExpiries int
		want                      string
	}{
		{name: "the miner settles a quorum the client left past its fallback time", chain: &deliveryChain{status: jobStatusOpen, isAcceptableHere: true}, expiresAt: time.Now().Add(time.Hour), wantDelivered: true, wantAccepts: 1},
		{name: "already paid by the client", chain: &deliveryChain{status: jobStatusAccepted, paid: hash}, expiresAt: time.Now().Add(time.Hour), wantDelivered: true},
		{name: "another digest was paid", chain: &deliveryChain{status: jobStatusAccepted, paid: [32]byte{6}}, expiresAt: time.Now().Add(time.Hour), want: unpaidResultError},
		{name: "an elapsed job is expired by the miner", chain: &deliveryChain{status: jobStatusOpen}, expiresAt: time.Now().Add(-time.Second), wantExpiries: 1, want: unpaidResultError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			job := Work{ID: nonce(), JobID: "paid", ExpiresAt: tc.expiresAt.Unix()}
			ref := job.ID + "/outcome/assignment"
			// Each read of the clock is a minute later: the fallback time passes at the second poll.
			clock := &fakeClock{at: time.Now()}
			now := func() time.Time { clock.set(clock.now().Add(time.Minute)); return clock.now() }
			err := paidDelivery{chain: tc.chain, box: box, job: job, ref: ref, hash: hash, ciphertext: []byte("sealed artifacts"), log: zerolog.Nop(),
				poll: time.Nanosecond, now: now}.deliver(t.Context())
			if tc.want != "" {
				require.ErrorContains(t, err, tc.want)
			} else {
				require.NoError(t, err)
			}
			refs, err := box.list(t.Context(), box.artifacts, ref)
			require.NoError(t, err)
			require.Equal(t, tc.wantDelivered, len(refs) == 1, "artifacts are released only for a paid digest")
			require.Equal(t, tc.wantAccepts, tc.chain.acceptCalls)
			require.Equal(t, tc.wantExpiries, tc.chain.expireCalls)
		})
	}
}

type commitmentChain struct {
	settlementChain
	committed int
}

func (c *commitmentChain) Commitments(context.Context, string) (int, error) { return c.committed, nil }

func TestMinerStatesItsDigestOnlyOnceAQuorumHasCommitted(t *testing.T) {
	chain := &commitmentChain{committed: 1}
	job := Work{JobID: "paid", Terms: Offer{Matches: 2}}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	require.ErrorIs(t, awaitCommitments(ctx, chain, job), context.DeadlineExceeded, "a lone commitment could be copied")
	chain.committed = 2
	require.NoError(t, awaitCommitments(t.Context(), chain, job))
	chain.committed, chain.disclosable = 0, true
	require.NoError(t, awaitCommitments(t.Context(), chain, job), "the forced disclosure window releases it")
}

type scoredChain struct {
	settlementChain
	scores map[string]int
}

func (c *scoredChain) MinerScore(_ context.Context, wallet string) (int, error) {
	return c.scores[wallet], nil
}

func TestProposalsAreAdmittedByOnChainScoreNotByChance(t *testing.T) {
	chain := &scoredChain{scores: map[string]int{"0xsybil1": 0, "0xsybil2": 0, "0xknown": 40}}
	r := settlementRound(t, chain)
	ctx := t.Context()
	refs := map[string]string{}
	for _, name := range []string{"sybil1", "known", "sybil2"} {
		peer := roundPeer(t)
		ref := r.job.ID + "/pending/" + nonce()
		oid, err := peer.publish(ctx, peer.artifacts, ref, proposal{Offer: r.advert, Name: name, Wallet: "0x" + name})
		require.NoError(t, err)
		refs[ref] = oid
	}
	found := r.candidates(ctx, refs)
	require.Len(t, found, 3)
	require.Equal(t, []string{"known", "sybil1", "sybil2"}, []string{found[0].Name, found[1].Name, found[2].Name})
	require.Len(t, r.candidates(ctx, refs), 3, "a proposal stays a candidate until admission weighs it")
	for _, c := range found {
		r.seen[c.id] = true
	}
	require.Empty(t, r.candidates(ctx, refs), "a weighed proposal is read once")
}

// stallingEvidenceListings puts a git first on PATH whose ls-remote never
// answers, so the read of a miner's evidence is still running when its
// deadline falls; every other git command is the real one.
func stallingEvidenceListings(t *testing.T) {
	t.Helper()
	real, err := exec.LookPath("git")
	require.NoError(t, err)
	bin := t.TempDir()
	script := "#!/bin/sh\nfor arg in \"$@\"; do\n  if [ \"$arg\" = ls-remote ]; then exec sleep 60; fi\ndone\nexec " + real + " \"$@\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// TestSilentMinerDeadlineDuringAnEvidenceReadTimesItOut: the deadline falls
// while a listing of the miner's evidence runs and kills it. That is the
// silent miner's deadline, not a failed read: it leads to the time-out and
// the replacement, never to a failed package with the escrow locked.
func TestSilentMinerDeadlineDuringAnEvidenceReadTimesItOut(t *testing.T) {
	r := settlementRound(t, &settlementChain{})
	stallingEvidenceListings(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	silent := assignment{key: roundPeer(t).identity(), oid: "silent", wallet: "0xsilent",
		deadline: time.Now().Add(time.Second - graced(outcomeGrace))}
	require.ErrorIs(t, r.receive(ctx, &silent), errSilentMiner)
}

// TestGitOnlyDeadlineDuringAnEvidenceReadEndsTheRead: without a contract the
// same killed read ends as the approval's deadline, as one that starts late does,
// and says that this deadline passed.
func TestGitOnlyDeadlineDuringAnEvidenceReadEndsTheRead(t *testing.T) {
	r := settlementRound(t, nil)
	stallingEvidenceListings(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	late := assignment{key: roundPeer(t).identity(), oid: "late", deadline: time.Now().Add(time.Second)}
	require.ErrorIs(t, r.receive(ctx, &late), errMissedDeadline)
}
