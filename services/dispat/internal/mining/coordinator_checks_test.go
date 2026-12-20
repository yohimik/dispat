//go:build !tinygo && !windows

package mining

import (
	"bytes"
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/nacl/box"
)

// TestASonicClaimStatesADigestAndNoArtifacts pins mutation gap Ca: a paid miner's claim names the digest it will
// be paid for and carries no artifacts, which arrive only after the payment; any other claim is refused.
func TestASonicClaimStatesADigestAndNoArtifacts(t *testing.T) {
	r := settlementRound(t, &settlementChain{})
	peer := roundPeer(t)
	ctx := t.Context()
	for name, claim := range map[string]func(oid string) outcome{
		"zero digest": func(oid string) outcome { return outcome{Offer: r.advert, Approval: oid, Success: true} },
		"artifacts": func(oid string) outcome {
			return outcome{Offer: r.advert, Approval: oid, Success: true, Digest: [32]byte{7}, Artifacts: artifactList{{Path: "out", Data: []byte("early")}}}
		},
	} {
		a := assignment{key: peer.identity(), oid: nonce(), wallet: "0xminer", deadline: time.Now().Add(time.Minute)}
		cipher, err := claim(a.oid).seal(r.job.Recipient)
		require.NoError(t, err)
		_, err = peer.publish(ctx, peer.artifacts, r.job.ID+claimInfix+a.oid, cipher)
		require.NoError(t, err)
		require.EqualError(t, r.receive(ctx, &a), badSignature, name)
		require.Zero(t, a.hash, name)
	}
	a := assignment{key: peer.identity(), oid: nonce(), wallet: "0xminer", deadline: time.Now().Add(time.Minute)}
	cipher, err := outcome{Offer: r.advert, Approval: a.oid, Success: true}.claim([32]byte{7}).seal(r.job.Recipient)
	require.NoError(t, err)
	_, err = peer.publish(ctx, peer.artifacts, r.job.ID+claimInfix+a.oid, cipher)
	require.NoError(t, err)
	require.NoError(t, r.receive(ctx, &a))
	require.Equal(t, [32]byte{7}, a.hash)
}

// TestOnlyAPaymentOfThisDigestSettlesTheRound pins mutation gap Cd: a job the contract paid for another digest,
// or that a bonded payout made challengeable for a pinned job, is not this round's payment.
func TestOnlyAPaymentOfThisDigestSettlesTheRound(t *testing.T) {
	hash, other := [32]byte{5}, [32]byte{6}
	for _, tc := range []struct {
		name, status string
		paid         [32]byte
		isBonded     bool
		want         string
	}{
		{name: "accepted for this digest", status: jobStatusAccepted, paid: hash},
		{name: "accepted for another digest", status: jobStatusAccepted, paid: other, want: unpaidResultError},
		{name: "bonded and challengeable for this digest", status: jobStatusChallengeable, paid: hash, isBonded: true},
		{name: "bonded and challengeable for another digest", status: jobStatusChallengeable, paid: other, isBonded: true, want: unpaidResultError},
		{name: "challengeable but not bonded", status: jobStatusChallengeable, paid: hash, want: unpaidResultError},
		{name: "expired", status: jobStatusExpired, paid: hash, want: unpaidResultError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chain := &deliveryChain{status: tc.status, paid: tc.paid}
			r := settlementRound(t, chain)
			r.job.Terms.IsBonded = tc.isBonded
			err := r.awaitPayment(t.Context(), hash)
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			require.EqualError(t, err, tc.want)
			require.Zero(t, chain.acceptCalls, "nothing is accepted for a job that ended")
		})
	}
}

// TestOnlyTheMinersPaidForTheDigestAreReadAndDisputed pins mutation gap Ck: a miner whose claim named another
// digest was not paid, so whatever it delivers is neither installed nor disputed; and a bonded job disputes no
// miner, since its stake answers for the digest and not for the transfer.
func TestOnlyTheMinersPaidForTheDigestAreReadAndDisputed(t *testing.T) {
	project, _ := localMailbox(t)
	public, secret, err := box.GenerateKey(rand.Reader)
	require.NoError(t, err)
	job := Work{ID: nonce(), JobID: "paid", Recipient: *public, Outputs: []string{"out"}, Terms: Offer{Matches: 2, MaximumMiners: 3}}
	paid := outcome{Offer: "offer", Success: true, Artifacts: artifactList{{Path: "out", Data: []byte("artifact")}}}
	hash, err := paid.digest(job)
	require.NoError(t, err)
	silent, outvoted := roundPeer(t), roundPeer(t)
	miners := []assignment{{oid: "silent", key: silent.identity(), wallet: "0xsilent", hash: hash}, {oid: "outvoted", key: outvoted.identity(), wallet: "0xoutvoted", hash: [32]byte{9}}}
	other := outcome{Offer: "offer", Approval: "outvoted", Success: true, Artifacts: artifactList{{Path: "out", Data: []byte("other")}}}
	cipher, err := other.seal(*public)
	require.NoError(t, err)
	_, err = outvoted.publish(t.Context(), outvoted.artifacts, job.ID+"/outcome/outvoted", cipher)
	require.NoError(t, err)
	for _, isBonded := range []bool{false, true} {
		chain := &roundChain{}
		var logs bytes.Buffer
		job.Terms.IsBonded = isBonded
		r := round{mailbox: project, log: zerolog.New(&logs), chain: chain, advert: "offer", job: job, secret: secret, admitted: miners, deliveryWindow: 3 * pollInterval}
		_, err = r.collectPaid(t.Context(), hash)
		require.EqualError(t, err, undeliveredArtifactsError)
		require.NotContains(t, logs.String(), "differ from the paid digest", "the outvoted delivery is never read")
		if isBonded {
			require.Empty(t, chain.disputed)
			require.Contains(t, logs.String(), `"level":"warn","miners":1,"message":"bonded miners did not deliver the paid artifacts"`)
			continue
		}
		require.Equal(t, []string{"0xsilent"}, chain.disputed, "the paid miner that stayed silent for its whole window alone")
	}
}

// TestTheFirstNodeNeverAdmitsItsOwnKey pins mutation gap M19: a proposal signed with the first node's own key is
// skipped even when the offer admits anyone.
func TestTheFirstNodeNeverAdmitsItsOwnKey(t *testing.T) {
	project, _ := localMailbox(t)
	peer := roundPeer(t)
	ctx := t.Context()
	job := Work{ID: nonce(), Terms: Offer{TimeoutSeconds: 1}}
	r := round{mailbox: project, job: job, advert: nonce(), log: zerolog.Nop(), seen: map[string]bool{}}
	for _, actor := range []*mailbox{project, peer} {
		_, err := actor.publish(ctx, project.artifacts, job.ID+"/pending/"+nonce(), proposal{Name: "worker", Offer: r.advert})
		require.NoError(t, err)
	}
	wait, stop := context.WithTimeout(ctx, 3*time.Second)
	defer stop()
	require.ErrorIs(t, r.admit(wait, 2), context.DeadlineExceeded)
	require.Len(t, r.seen, 2)
	require.Len(t, r.admitted, 1)
	require.Equal(t, peer.identity(), r.admitted[0].key)
}

// TestADeclaredOutputUnderALinkedFolderIsNotCollected pins mutation gap M16: an output root whose parent folder is
// a link resolves elsewhere, so collection refuses it before reading a file through it.
func TestADeclaredOutputUnderALinkedFolderIsNotCollected(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	outside, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(outside, "bin"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(outside, "bin", "secret"), []byte("outside the checkout"), 0600))
	require.NoError(t, os.Symlink(outside, filepath.Join(dir, "out")))
	_, err = collect(dir, []string{"out/bin"})
	require.EqualError(t, err, unsafeOutput)
}
