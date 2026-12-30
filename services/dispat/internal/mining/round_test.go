// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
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
					oid, err := b.publish(ctx, b.artifacts, offer.ID+"/pending/"+nonce(), proposal{Name: name, Offer: advert})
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
					_, err = b.publish(ctx, b.artifacts, offer.ID+"/outcome/"+oid, cipher)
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
				require.EqualError(t, attemptErr, "no matching miner quorum: the results of 2 miners disagree")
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

// TestGitQuorumCreditsTheMatchingMinersNotTheOutvotedOne runs a free 2-of-3 round over Git alone: the first
// admitted miner is outvoted, and only the two whose artifacts match earn a point of private history.
func TestGitQuorumCreditsTheMatchingMinersNotTheOutvotedOne(t *testing.T) {
	project, _ := localMailbox(t)
	names := []string{"first", "second", "third"}
	results := map[string]string{"first": "outvoted", "second": "agreed", "third": "agreed"}
	workers := map[string]*mailbox{}
	cfg := &models.MarketplaceConfig{MinerKeys: map[string]string{}}
	for _, name := range names {
		workers[name] = roundPeer(t)
		cfg.MinerKeys[name] = workers[name].identity()
	}
	var logs bytes.Buffer
	session := &Session{cfg: cfg, attempts: 1, key: project.private, admission: 20 * time.Second, log: zerolog.New(&logs).Level(zerolog.DebugLevel)}
	job := Work{ID: nonce(), Project: testMailboxURL, Run: "run", Task: "build", Attempt: 1, Count: 1, Outputs: []string{"out"}, Terms: Offer{Matches: 2, MaximumMiners: 3, IsPrivate: true, TimeoutSeconds: 30, Reward: zeroReward}}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	done := make(chan struct{})
	var winner outcome
	var attemptErr error
	go func() {
		defer close(done)
		winner, attemptErr = session.attempt(ctx, job)
	}()
	offer, advert := roundOffer(t, ctx, workers["first"], project.identity(), "")
	// Proposals in name order: admission takes them in that order, so the outvoted miner is admitted first.
	pending := map[string]string{}
	for _, name := range names {
		oid, err := workers[name].publish(ctx, workers[name].artifacts, offer.ID+"/pending/"+nonce(), proposal{Name: name, Offer: advert})
		require.NoError(t, err)
		pending[name] = oid
	}
	delivered := make(chan error, len(names))
	for _, name := range names {
		go func() {
			b := workers[name]
			var a approval
			oid, err := b.await(ctx, b.source, offer.ID+"/assigned/"+pending[name], project.identity(), &a)
			if err == nil {
				result := outcome{Offer: advert, Approval: oid, Success: true, Artifacts: artifactList{{Path: "out", Data: []byte(results[name])}}}
				var cipher []byte
				if cipher, err = result.seal(offer.Recipient); err == nil {
					_, err = b.publish(ctx, b.artifacts, offer.ID+"/outcome/"+oid, cipher)
				}
			}
			delivered <- err
		}()
	}
	<-done
	require.NoError(t, attemptErr)
	require.Equal(t, "agreed", string(winner.Artifacts[0].Data))
	for _, name := range names {
		h, _, _, err := project.history(t.Context(), workers[name].identity())
		require.NoError(t, err)
		if name == "first" {
			require.Zero(t, h.Completed, "the outvoted miner earns nothing")
			continue
		}
		require.Equal(t, 1, h.Completed, name)
		require.Equal(t, 1, h.Score, name)
	}
	require.Equal(t, len(names), strings.Count(logs.String(), `"free":true,"message":"assigned miner"`), "every assignment of a free task says so")
	require.Contains(t, logs.String(), gitOnlyRoundMessage)
	cancel()
	for range names {
		<-delivered
	}
}

// TestGitQuorumReplacesASilentMinerWithTheNextProposal runs a free 2-of-3 round over Git alone: the first
// admitted miner never answers, so the miner that proposed later takes its seat and the round completes with the
// two that answered. The silent miner earns nothing.
func TestGitQuorumReplacesASilentMinerWithTheNextProposal(t *testing.T) {
	project, _ := localMailbox(t)
	workers := map[string]*mailbox{}
	cfg := &models.MarketplaceConfig{MinerKeys: map[string]string{}}
	for _, name := range []string{"silent", "second", "third"} {
		workers[name] = roundPeer(t)
		cfg.MinerKeys[name] = workers[name].identity()
	}
	var logs bytes.Buffer
	session := &Session{cfg: cfg, attempts: 1, key: project.private, admission: 20 * time.Second, log: zerolog.New(&logs).Level(zerolog.DebugLevel)}
	job := Work{ID: nonce(), Project: testMailboxURL, Run: "run", Task: "build", Attempt: 1, Count: 1, Outputs: []string{"out"}, Terms: Offer{Matches: 2, MaximumMiners: 3, IsPrivate: true, TimeoutSeconds: 10, Reward: zeroReward}}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	done := make(chan struct{})
	var winner outcome
	var attemptErr error
	go func() {
		defer close(done)
		winner, attemptErr = session.attempt(ctx, job)
	}()
	offer, advert := roundOffer(t, ctx, workers["silent"], project.identity(), "")
	propose := func(name string) string {
		oid, err := workers[name].publish(ctx, workers[name].artifacts, offer.ID+"/pending/"+nonce(), proposal{Name: name, Offer: advert})
		require.NoError(t, err)
		return oid
	}
	answer := func(name, pending string) error {
		b := workers[name]
		var a approval
		oid, err := b.await(ctx, b.source, offer.ID+"/assigned/"+pending, project.identity(), &a)
		if err != nil || name == "silent" {
			return err
		}
		result := outcome{Offer: advert, Approval: oid, Success: true, Artifacts: artifactList{{Path: "out", Data: []byte("agreed")}}}
		cipher, err := result.seal(offer.Recipient)
		if err == nil {
			_, err = b.publish(ctx, b.artifacts, offer.ID+"/outcome/"+oid, cipher)
		}
		return err
	}
	// The third miner proposes only once both seats are taken: it can enter only as a replacement.
	silent, second := propose("silent"), propose("second")
	require.NoError(t, answer("silent", silent))
	require.NoError(t, answer("second", second))
	require.NoError(t, answer("third", propose("third")))
	<-done
	require.NoError(t, attemptErr)
	require.Equal(t, "agreed", string(winner.Artifacts[0].Data))
	require.Contains(t, logs.String(), "replacing a miner that returned no usable result")
	for name, completed := range map[string]int{"silent": 0, "second": 1, "third": 1} {
		h, _, _, err := project.history(t.Context(), workers[name].identity())
		require.NoError(t, err)
		require.Equal(t, completed, h.Completed, name)
	}
}

// TestGitRoundFailureNamesTheMinerAndTheDeadline runs free rounds over Git alone that end without a quorum. The
// error names the miner that left its assignment unanswered by its key's start, the assignment, the task and the
// deadline that passed, and how many results arrived of how many the quorum needs.
func TestGitRoundFailureNamesTheMinerAndTheDeadline(t *testing.T) {
	const answers, silent = "answers", "silent"
	for _, tc := range []struct {
		name             string
		matches, maximum int
		// miners propose in this order, each once the one before it was assigned.
		miners []string
		want   string
	}{
		{"one of one", 1, 1, []string{silent}, `miner silent (key %s) sent no usable result for assignment %s of task "build": its assignment deadline passed; 0 of 1 required results arrived`},
		{"two of two", 2, 2, []string{answers, silent}, `miner silent (key %s) sent no usable result for assignment %s of task "build": its assignment deadline passed; 1 of 2 required results arrived`},
		{"two of three", 2, 3, []string{answers, silent}, `miner silent (key %s) sent no usable result for assignment %s of task "build": its assignment deadline passed; 1 of 2 required results arrived; no other miner claimed the task before the admission deadline`},
		{"fewer claimed than required", 2, 2, []string{answers}, `miner admission: only 1 of 2 required miners claimed task "build" before the admission deadline`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project, _ := localMailbox(t)
			workers := map[string]*mailbox{}
			cfg := &models.MarketplaceConfig{MinerKeys: map[string]string{}}
			for _, name := range []string{answers, silent} {
				workers[name] = roundPeer(t)
				cfg.MinerKeys[name] = workers[name].identity()
			}
			session := &Session{cfg: cfg, attempts: 1, key: project.private, admission: 12 * time.Second, log: zerolog.Nop()}
			job := Work{ID: nonce(), Project: testMailboxURL, Run: "run", Task: "build", Attempt: 1, Count: 1, Outputs: []string{"out"}, Terms: Offer{Matches: tc.matches, MaximumMiners: tc.maximum, IsPrivate: true, TimeoutSeconds: 8, Reward: zeroReward}}
			ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
			defer cancel()
			done := make(chan struct{})
			var attemptErr error
			go func() {
				defer close(done)
				_, attemptErr = session.attempt(ctx, job)
			}()
			offer, advert := roundOffer(t, ctx, workers[answers], project.identity(), "")
			assigned := ""
			for _, name := range tc.miners {
				b := workers[name]
				pending, err := b.publish(ctx, b.artifacts, offer.ID+"/pending/"+nonce(), proposal{Name: name, Offer: advert})
				require.NoError(t, err)
				var a approval
				oid, err := b.await(ctx, b.source, offer.ID+"/assigned/"+pending, project.identity(), &a)
				require.NoError(t, err)
				if name == silent {
					assigned = oid
					continue
				}
				result := outcome{Offer: advert, Approval: oid, Success: true, Artifacts: artifactList{{Path: "out", Data: []byte("agreed")}}}
				cipher, err := result.seal(offer.Recipient)
				require.NoError(t, err)
				_, err = b.publish(ctx, b.artifacts, offer.ID+"/outcome/"+oid, cipher)
				require.NoError(t, err)
			}
			<-done
			want := tc.want
			if assigned != "" {
				want = fmt.Sprintf(tc.want, workers[silent].identity()[:8], assigned[:12])
			}
			require.EqualError(t, attemptErr, want)
			require.NotContains(t, attemptErr.Error(), workers[silent].identity()[8:], "only the start of a key is shown")
		})
	}
}

// TestGitAdmissionSaysThatProposalsFellBelowTheReputationFloor runs a free round whose only proposal comes from a
// new miner while the floor stays at its default of 1: the skip is logged, and the error says that a miner
// proposed below the floor instead of that none claimed the task. It stays unclaimed, so local fallback may run.
func TestGitAdmissionSaysThatProposalsFellBelowTheReputationFloor(t *testing.T) {
	project, _ := localMailbox(t)
	miner := roundPeer(t)
	cfg := &models.MarketplaceConfig{MinerKeys: map[string]string{"newcomer": miner.identity()}}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	published := make(chan struct{})
	var logs bytes.Buffer
	log := zerolog.New(&logs).Level(zerolog.DebugLevel).Hook(zerolog.HookFunc(func(_ *zerolog.Event, _ zerolog.Level, message string) {
		if message == "opened miner assignment" {
			// Let the admission window start once the miner has verified its proposal ref.
			select {
			case <-published:
			case <-ctx.Done():
			}
		}
	}))
	session := &Session{cfg: cfg, attempts: 1, key: project.private, admission: 3 * time.Second, log: log}
	job := Work{ID: nonce(), Project: testMailboxURL, Run: "run", Task: "build", Attempt: 1, Count: 1, Outputs: []string{"out"}, Terms: Offer{Matches: 1, MaximumMiners: 1, IsPrivate: true, TimeoutSeconds: 3, Reward: zeroReward, MinimumReputation: 1}}
	done := make(chan struct{})
	defer func() {
		cancel()
		<-done
	}()
	var attemptErr error
	go func() {
		defer close(done)
		_, attemptErr = session.attempt(ctx, job)
	}()
	offer, advert := roundOffer(t, ctx, miner, project.identity(), "")
	_, err := miner.publish(ctx, miner.artifacts, offer.ID+"/pending/"+nonce(), proposal{Name: "newcomer", Offer: advert})
	require.NoError(t, err)
	close(published)
	<-done
	require.EqualError(t, attemptErr, "miner admission: miners proposed, but no proposal met the reputation floor of minReputation 1 before the admission deadline (1 skipped)")
	require.ErrorIs(t, attemptErr, errUnclaimed, "no miner was approved, so the task stays unclaimed")
	require.Contains(t, logs.String(), `"level":"debug","run":"run","task":"build","partition":0,"attempt":1,"miner":"newcomer","reputation":0,"completed":0,"minReputation":1,"minimumCompletedJobs":0,"message":"`+belowFloorMessage+`"`)
	require.Contains(t, logs.String(), `"level":"warn","run":"run","task":"build","partition":0,"attempt":1,"proposals":1,"minReputation":1,"minimumCompletedJobs":0,"message":"`+allBelowFloorMessage+`"`)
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
		_, err = peer.publish(ctx, peer.artifacts, r.job.ID+"/outcome/"+a.oid, cipher)
		require.NoError(t, err)
		require.ErrorContains(t, r.receive(ctx, &a), tc.want)
		require.Empty(t, a.hash)
	}
}

type roundChain struct {
	Chainx
	sealErr, acceptErr, acceptableErr error
	isAcceptable                      bool
	status                            string
	accepted                          [32]byte
	disputed                          []string
	sealed                            bool
}

func (c *roundChain) Seal(context.Context, string) error {
	c.sealed = true
	return c.sealErr
}

func (c *roundChain) IsAcceptable(context.Context, string, [32]byte) (bool, error) {
	return c.isAcceptable, c.acceptableErr
}

func (c *roundChain) Accept(_ context.Context, _ string, hash [32]byte) error {
	if c.acceptErr != nil {
		return c.acceptErr
	}
	c.status, c.accepted = jobStatusAccepted, hash
	return nil
}

func (c *roundChain) Settlement(context.Context, string) (string, [32]byte, error) {
	if c.status == "" {
		return jobStatusOpen, [32]byte{}, nil
	}
	return c.status, c.accepted, nil
}

func (c *roundChain) Dispute(_ context.Context, _, wallet string, _ [32]byte) error {
	c.disputed = append(c.disputed, wallet)
	return nil
}

func TestRoundFinancialSettlement(t *testing.T) {
	project, _ := localMailbox(t)
	peer := roundPeer(t)
	public, secret, err := box.GenerateKey(rand.Reader)
	require.NoError(t, err)
	unavailable := errors.New("offline")
	for _, tc := range []struct {
		name                              string
		isAcceptable                      bool
		sealErr, acceptErr, acceptableErr error
		paidByMiner, wrongDelivery        bool
		want                              string
	}{
		{name: "seal", isAcceptable: true, sealErr: unavailable, want: "offline"},
		{name: "quorum not yet acceptable", want: "deadline exceeded"},
		{name: "unreadable", isAcceptable: true, acceptableErr: unavailable, want: "offline"},
		{name: "ambiguous", isAcceptable: true, acceptErr: unavailable, want: "unresolved financial settlement"},
		{name: "accepted", isAcceptable: true},
		{name: "paid by a miner", paidByMiner: true},
		{name: "delivery differs from the paid digest", isAcceptable: true, wrongDelivery: true, want: undeliveredArtifactsError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			chain := &roundChain{sealErr: tc.sealErr, acceptErr: tc.acceptErr, acceptableErr: tc.acceptableErr, isAcceptable: tc.isAcceptable}
			job := Work{ID: nonce(), JobID: "paid", Recipient: *public, Outputs: []string{"out"}, Terms: Offer{MaximumMiners: 2}}
			winner := assignment{oid: "id", key: peer.identity(), wallet: "0xpaid"}
			delivered := outcome{Offer: "offer", Approval: winner.oid, Success: true, Artifacts: artifactList{{Path: "out", Data: []byte("artifact")}}}
			winner.hash, err = delivered.digest(job)
			require.NoError(t, err)
			if tc.paidByMiner {
				chain.status, chain.accepted = jobStatusAccepted, winner.hash
			}
			if tc.wrongDelivery {
				delivered.Artifacts[0].Data = []byte("different")
			}
			cipher, err := delivered.seal(*public)
			require.NoError(t, err)
			_, err = peer.publish(ctx, peer.artifacts, job.ID+"/outcome/"+winner.oid, cipher)
			require.NoError(t, err)
			r := round{mailbox: project, log: zerolog.Nop(), chain: chain, advert: "offer", job: job, secret: secret, admitted: []assignment{winner}}
			result, err := r.settle(ctx, winner)
			refs, listErr := project.list(t.Context(), project.source, job.ID+verifiedSuffix)
			require.NoError(t, listErr)
			if tc.want != "" {
				require.ErrorContains(t, err, tc.want)
				if tc.wrongDelivery {
					require.Equal(t, []string{"0xpaid"}, chain.disputed, "a wrong delivery is disputed")
					return
				}
				require.Empty(t, chain.accepted)
				require.Empty(t, refs, "no verified decision before payment")
				return
			}
			require.NoError(t, err)
			require.Equal(t, winner.hash, chain.accepted)
			require.Equal(t, []byte("artifact"), result.Artifacts[0].Data, "artifacts arrive after payment")
			require.Len(t, refs, 1)
		})
	}
}

func TestRoundUnavailableRepository(t *testing.T) {
	project, _ := localMailbox(t)
	cfg := &models.MarketplaceConfig{}
	session := &Session{cfg: cfg, attempts: 3, key: project.private, log: zerolog.Nop()}
	_, err := session.attempt(t.Context(), Work{ID: nonce(), Project: testMailboxURL, ArtifactsRepository: "https://example.invalid/unavailable.git"})
	require.ErrorContains(t, err, "cannot read artifacts repository")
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
	chain := &roundChain{isAcceptable: true, status: jobStatusAccepted, accepted: [32]byte{2}}
	r := round{mailbox: project, log: zerolog.Nop(), chain: chain, advert: nonce(),
		job:      Work{ID: nonce(), JobID: "paid", Terms: Offer{MaximumMiners: 1}},
		admitted: []assignment{{oid: nonce(), key: peer.identity()}}}
	_, err := project.publish(ctx, project.source, r.job.ID+"/verified", "different decision")
	require.NoError(t, err)
	_, err = r.settle(ctx, assignment{hash: [32]byte{2}})
	require.Error(t, err, "a signed decision is never overwritten")
	var decision string
	refs, err := project.list(ctx, project.source, r.job.ID+verifiedSuffix)
	require.NoError(t, err)
	_, err = project.read(ctx, project.source, r.job.ID+verifiedSuffix, refs[r.job.ID+verifiedSuffix], &decision)
	require.NoError(t, err)
	require.Equal(t, "different decision", decision)

	r.job.ID = nonce()
	r.artifacts = "https://example.invalid/unavailable.git"
	require.ErrorContains(t, r.admit(ctx, 2), "Git ls-remote")
	session := Session{cfg: &models.MarketplaceConfig{}, key: project.private}
	_, err = session.partition(ctx, Work{Project: "http://example.invalid/source"})
	require.ErrorContains(t, err, badRemote)
}

func TestEvidenceListingAndPruningScaleToTenThousandRefs(t *testing.T) {
	const otherJobRefCount = 10000
	project, remote := localMailbox(t)
	ctx := t.Context()
	oid, err := project.publish(ctx, project.artifacts, "seed/outcome/seed", "seed")
	require.NoError(t, err)
	var updates strings.Builder
	for i := range otherJobRefCount {
		fmt.Fprintf(&updates, "create %s%032x/outcome/%d %s\n", branchRoot, i, i, oid)
	}
	_, err = project.git(ctx, []byte(updates.String()), "--git-dir="+remote, "update-ref", "--stdin")
	require.NoError(t, err)
	_, err = project.list(ctx, project.artifacts, "*")
	require.ErrorContains(t, err, "ls-remote", "a repository-wide listing exceeds the response bound")
	r := round{mailbox: project, log: zerolog.Nop(), job: Work{ID: nonce()}}
	refs, err := r.list(ctx, r.artifacts, r.job.ID+"/*")
	require.NoError(t, err)
	require.Empty(t, refs)
	for _, name := range []string{"/pending/a", "/outcome/b", "/assigned/a", verifiedSuffix} {
		_, err = project.publish(ctx, project.artifacts, r.job.ID+name, name)
		require.NoError(t, err)
	}
	refs, err = r.list(ctx, r.artifacts, r.job.ID+"/pending/*")
	require.NoError(t, err)
	require.Len(t, refs, 1)
	r.prune(ctx)
	refs, err = r.list(ctx, r.artifacts, r.job.ID+"/*")
	require.NoError(t, err)
	require.Equal(t, []string{r.job.ID + verifiedSuffix}, slices.Collect(maps.Keys(refs)))
}

func TestPaidMinersAreReadTogetherAndOnlyAnUndeliveredWindowIsDisputed(t *testing.T) {
	project, _ := localMailbox(t)
	public, secret, err := box.GenerateKey(rand.Reader)
	require.NoError(t, err)
	job := Work{ID: nonce(), JobID: "paid", Recipient: *public, Outputs: []string{"out"}, Terms: Offer{Matches: 2, MaximumMiners: 2}}
	good := outcome{Offer: "offer", Success: true, Artifacts: artifactList{{Path: "out", Data: []byte("artifact")}}}
	hash, err := good.digest(job)
	require.NoError(t, err)
	silent, late := roundPeer(t), roundPeer(t)
	miners := []assignment{{oid: "silent", key: silent.identity(), wallet: "0xsilent", hash: hash}, {oid: "late", key: late.identity(), wallet: "0xlate", hash: hash}}
	deliver := func(peer *mailbox, a assignment, result outcome) {
		result.Approval = a.oid
		cipher, err := result.seal(*public)
		require.NoError(t, err)
		_, err = peer.publish(t.Context(), peer.artifacts, job.ID+"/outcome/"+a.oid, cipher)
		require.NoError(t, err)
	}
	t.Run("the second miner delivers while the first stays silent", func(t *testing.T) {
		chain := &roundChain{}
		r := round{mailbox: project, log: zerolog.Nop(), chain: chain, advert: "offer", job: job, secret: secret, admitted: miners, deliveryWindow: 20 * time.Second}
		go func() {
			time.Sleep(3 * pollInterval / 2)
			deliver(late, miners[1], good)
		}()
		result, err := r.collectPaid(t.Context(), hash)
		require.NoError(t, err)
		require.Equal(t, "late", result.Approval)
		require.Empty(t, chain.disputed, "a silent miner is disputed only when nobody delivered")
	})
	t.Run("a wrong delivery and a silent window are both disputed", func(t *testing.T) {
		job := job
		job.ID = nonce()
		chain := &roundChain{}
		r := round{mailbox: project, log: zerolog.Nop(), chain: chain, advert: "offer", job: job, secret: secret, admitted: miners, deliveryWindow: 3 * pollInterval}
		wrong := good
		wrong.Artifacts = artifactList{{Path: "out", Data: []byte("different")}}
		cipher, err := (outcome{Offer: "offer", Approval: "late", Success: true, Artifacts: wrong.Artifacts}).seal(*public)
		require.NoError(t, err)
		_, err = late.publish(t.Context(), late.artifacts, job.ID+"/outcome/late", cipher)
		require.NoError(t, err)
		_, err = r.collectPaid(t.Context(), hash)
		require.ErrorContains(t, err, undeliveredArtifactsError)
		slices.Sort(chain.disputed)
		require.Equal(t, []string{"0xlate", "0xsilent"}, chain.disputed, "the wrong delivery and the miner silent for the whole window")
	})
}
