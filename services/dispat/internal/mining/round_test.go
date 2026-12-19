// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"golang.org/x/crypto/nacl/box"
)

func roundPeer(t *testing.T) *mailbox {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	b, err := newMailbox(t.Context(), t.TempDir(), models.MinerRepository{URL: testMailboxURL}, key)
	require.NoError(t, err)
	return b
}

func roundOffer(t *testing.T, ctx context.Context, b *mailbox, signer, previous string) (Work, string) {
	t.Helper()
	for {
		refs, err := b.list(ctx, b.source, "*/offer")
		require.NoError(t, err)
		for ref, oid := range refs {
			if oid == previous {
				continue
			}
			var job Work
			key, err := b.read(ctx, b.source, ref, oid, &job)
			require.NoError(t, err)
			require.Equal(t, signer, key)
			return job, oid
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func TestRoundGitRetryAndDisagreement(t *testing.T) {
	for _, tc := range []struct {
		name               string
		replicas, attempts int
	}{
		{"retry", 1, 2}, {"disagreement", 2, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project, _ := localMailbox(t)
			workers := map[string]*mailbox{"first": roundPeer(t)}
			if tc.replicas == 2 {
				workers["second"] = roundPeer(t)
			}
			cfg := &models.MarketplaceConfig{MinerKeys: map[string]string{}}
			for name, b := range workers {
				cfg.MinerKeys[name] = b.identity()
			}
			session := &Session{cfg: cfg, attempts: tc.attempts, key: project.private, admission: 20 * time.Second, log: zerolog.Nop()}
			job := Work{ID: nonce(), Project: testMailboxURL, Run: "run", Task: "build", Attempt: 1, Count: 1, Outputs: []string{"out"}, Terms: Offer{Matches: tc.replicas, MaximumMiners: tc.replicas, IsPrivate: true, TimeoutSeconds: 30, Reward: "0 S"}}
			ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
			done := make(chan struct{})
			var winner outcome
			var attemptErr error
			go func() {
				defer close(done)
				winner, attemptErr = session.attempt(ctx, job)
			}()
			defer func() { cancel(); <-done }()
			previous := ""
			for i := 1; i <= tc.attempts; i++ {
				offer, advert := roundOffer(t, ctx, workers["first"], project.identity(), previous)
				require.Equal(t, i, offer.Attempt)
				if i == 1 {
					require.Equal(t, job.ID, offer.ID)
				} else {
					require.NotEqual(t, job.ID, offer.ID)
				}
				previous = advert
				pending := map[string]string{}
				for name, b := range workers {
					oid, err := b.publish(ctx, b.result, offer.ID+"/pending/"+nonce(), proposal{Name: name, Offer: advert})
					require.NoError(t, err)
					pending[name] = oid
				}
				for name, b := range workers {
					var a approval
					oid, err := b.await(ctx, b.source, offer.ID+"/assigned/"+pending[name], project.identity(), &a)
					require.NoError(t, err)
					require.Equal(t, pending[name], a.Pending)
					result := outcome{Offer: advert, Approval: oid, Success: i == tc.attempts, Artifacts: artifactList{{Path: "out", Data: []byte(name)}}}
					cipher, err := result.seal(offer.Recipient)
					require.NoError(t, err)
					_, err = b.publish(ctx, b.result, offer.ID+"/outcome/"+oid, cipher)
					require.NoError(t, err)
				}
			}
			<-done
			offers, err := project.list(ctx, project.source, "*/offer")
			require.NoError(t, err)
			require.Empty(t, offers)
			proofs, err := project.list(ctx, project.source, "*/verified")
			require.NoError(t, err)
			h, _, _, err := project.history(ctx, workers["first"].identity())
			require.NoError(t, err)
			if tc.replicas == 2 {
				require.ErrorContains(t, attemptErr, "settlement disputed")
				require.Empty(t, proofs)
				require.Zero(t, h.Completed)
				return
			}
			require.NoError(t, attemptErr)
			require.Len(t, proofs, 1)
			require.Equal(t, previous, winner.Offer)
			require.Equal(t, 1, h.Completed)
			require.Equal(t, 1, h.Score)
		})
	}
}

func TestRoundHistoryAuthenticatesAndDeduplicates(t *testing.T) {
	project, _ := localMailbox(t)
	peer := roundPeer(t)
	ctx := t.Context()
	r := round{mailbox: project, log: zerolog.Nop(), job: Work{Run: "run", Task: "test"}}
	key := peer.identity()
	require.NoError(t, r.credit(ctx, key, "original"))
	r.job.Index++
	r.job.Attempt++
	require.NoError(t, r.credit(ctx, key, "duplicate"))
	h, _, _, err := project.history(ctx, key)
	require.NoError(t, err)
	require.Equal(t, 1, h.Completed)
	require.Equal(t, "original", h.LastEvidence)
	r.job.Task = "deploy"
	require.NoError(t, r.credit(ctx, key, "new"))
	h, _, _, err = project.history(ctx, key)
	require.NoError(t, err)
	require.Equal(t, 2, h.Score)
	require.Equal(t, "new", h.LastEvidence)
	for _, tc := range []struct {
		signer   *mailbox
		operator string
	}{
		{peer, "other"}, {project, "wrong"},
	} {
		target := nonce()
		_, ref, _, err := project.history(ctx, target)
		require.NoError(t, err)
		operator := tc.operator
		if tc.signer == peer {
			operator = target
		}
		_, err = tc.signer.publish(ctx, project.source, ref, history{Operator: operator, Score: 100})
		require.NoError(t, err)
		require.ErrorContains(t, r.credit(ctx, target, "proof"), badSignature)
	}
}

func TestRoundRejectsInvalidOutcomes(t *testing.T) {
	project, _ := localMailbox(t)
	peer := roundPeer(t)
	ctx := t.Context()
	public, secret, err := box.GenerateKey(rand.Reader)
	require.NoError(t, err)
	r := round{mailbox: project, secret: secret, advert: "offer", job: Work{ID: nonce(), Recipient: *public}}
	for _, tc := range []struct{ oid, want string }{
		{"cipher", "cannot authenticate"}, {"stale", badSignature}, {"undeclared", unsafeOutput}, {"signer", badSignature},
	} {
		a := assignment{key: peer.identity(), oid: tc.oid, deadline: time.Now().Add(time.Minute)}
		result := outcome{Offer: r.advert, Approval: a.oid, Success: true}
		switch tc.oid {
		case "stale":
			result.Approval = "old"
		case "undeclared":
			result.Artifacts = artifactList{{Path: "other"}}
		case "signer":
			a.key = project.identity()
		}
		cipher, err := result.seal(*public)
		require.NoError(t, err)
		if tc.oid == "cipher" {
			cipher[0] ^= 1
		}
		_, err = peer.publish(ctx, peer.result, r.job.ID+"/outcome/"+a.oid, cipher)
		require.NoError(t, err)
		require.ErrorContains(t, r.receive(ctx, &a), tc.want)
		require.Empty(t, a.hash)
	}
}

type roundChain struct {
	Chainx
	sealErr, acceptErr error
	accepted           [32]byte
	sealed             bool
}

func (c *roundChain) Seal(context.Context, string) error {
	c.sealed = true
	return c.sealErr
}

func (c *roundChain) Accept(_ context.Context, _ string, hash [32]byte) error {
	c.accepted = hash
	return c.acceptErr
}

func TestRoundFinancialSettlement(t *testing.T) {
	project, _ := localMailbox(t)
	peer := roundPeer(t)
	ctx := t.Context()
	hash := [32]byte{1}
	unavailable := errors.New("offline")
	for _, tc := range []struct {
		name, reveal       string
		sealErr, acceptErr error
		want               string
	}{
		{"seal", "offer", unavailable, nil, "offline"},
		{"wrong reveal", "stale", nil, nil, badSignature},
		{"ambiguous", "offer", nil, unavailable, "unresolved financial settlement"},
		{"accepted", "offer", nil, nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chain := &roundChain{sealErr: tc.sealErr, acceptErr: tc.acceptErr}
			job := Work{ID: nonce(), JobID: "paid", Terms: Offer{MaximumMiners: 2}}
			r := round{mailbox: project, log: zerolog.Nop(), chain: chain, advert: "offer", job: job, admitted: []assignment{{oid: "id", key: peer.identity()}}}
			_, err := peer.publish(ctx, peer.result, job.ID+"/revealed/id", tc.reveal)
			require.NoError(t, err)
			err = r.settle(ctx, hash)
			if tc.want != "" {
				require.ErrorContains(t, err, tc.want)
			} else {
				require.NoError(t, err)
			}
			require.True(t, chain.sealed)
			refs, err := project.list(ctx, project.source, job.ID+"/verified")
			require.NoError(t, err)
			if tc.sealErr != nil || tc.reveal != r.advert {
				require.Empty(t, chain.accepted)
				require.Empty(t, refs)
				return
			}
			require.Equal(t, hash, chain.accepted)
			require.Len(t, refs, 1)
		})
	}
}

func TestRoundUnavailableRepository(t *testing.T) {
	project, _ := localMailbox(t)
	cfg := &models.MarketplaceConfig{}
	session := &Session{cfg: cfg, attempts: 3, key: project.private, log: zerolog.Nop()}
	_, err := session.attempt(t.Context(), Work{ID: nonce(), Project: testMailboxURL, ResultRepository: "https://example.invalid/unavailable.git"})
	require.ErrorContains(t, err, "cannot read result repository")
	refs, err := project.list(t.Context(), project.source, "*")
	require.NoError(t, err)
	require.Empty(t, refs)
}

func TestRetireDoesNotDeleteAChangedOffer(t *testing.T) {
	project, _ := localMailbox(t)
	ctx := t.Context()
	r := round{mailbox: project, log: zerolog.Nop(), job: Work{ID: nonce()}}
	ref := r.job.ID + taskSuffix
	first, err := project.publish(ctx, project.source, ref, "original")
	require.NoError(t, err)
	r.advert = first
	replacement, err := project.appendSigned(ctx, project.source, ref, first, "replacement")
	require.NoError(t, err)
	r.retire(ctx)
	refs, err := project.list(ctx, project.source, ref)
	require.NoError(t, err)
	require.Equal(t, replacement, refs[ref])
	r.advert = replacement
	r.retire(ctx)
	r.retire(ctx)
	refs, err = project.list(ctx, project.source, ref)
	require.NoError(t, err)
	require.Empty(t, refs)
}

func TestRoundCannotOverwriteDecisionOrPayWithoutEvidence(t *testing.T) {
	project, _ := localMailbox(t)
	ctx := t.Context()
	peer := roundPeer(t)
	chain := &roundChain{}
	r := round{mailbox: project, log: zerolog.Nop(), chain: chain, advert: nonce(),
		job:      Work{ID: nonce(), JobID: "paid", Terms: Offer{MaximumMiners: 1}},
		admitted: []assignment{{oid: nonce(), key: peer.identity()}}}
	_, err := project.publish(ctx, project.source, r.job.ID+"/sealed", "already sealed")
	require.NoError(t, err)
	require.Error(t, r.settle(ctx, [32]byte{1}))
	require.Empty(t, chain.accepted)

	r.job.ID = nonce()
	_, err = peer.publish(ctx, peer.result, r.job.ID+"/revealed/"+r.admitted[0].oid, r.advert)
	require.NoError(t, err)
	_, err = project.publish(ctx, project.source, r.job.ID+"/verified", "different decision")
	require.NoError(t, err)
	require.Error(t, r.settle(ctx, [32]byte{2}))
	require.Empty(t, chain.accepted)

	r.job.ID = nonce()
	r.result = "https://example.invalid/unavailable.git"
	require.ErrorContains(t, r.settle(ctx, [32]byte{3}), "Git ls-remote")
	require.Empty(t, chain.accepted)
	require.ErrorContains(t, r.admit(ctx, 2), "Git ls-remote")
	session := Session{cfg: &models.MarketplaceConfig{}, key: project.private}
	_, err = session.partition(ctx, Work{Project: "http://example.invalid/source"})
	require.ErrorContains(t, err, badRemote)
}
