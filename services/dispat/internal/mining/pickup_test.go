// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/script"
	boxkeys "golang.org/x/crypto/nacl/box"
)

const unlistedRepository = "https://example.invalid/unlisted.git"

func pickupFixture(t *testing.T) (*miner, *mailbox, Work) {
	t.Helper()
	box, _ := localMailbox(t)
	miningImageFixture(t)
	testIdentity(t, "PICKUP_TEST_KEY")
	allow := true
	repo := models.MinerRepository{URL: box.source, ProjectKey: box.identity(), AllowUnpaid: &allow}
	cfg := &models.MinerConfig{Name: "bob", IdentityKeyEnv: "PICKUP_TEST_KEY", Repositories: &models.MinerRepositories{Include: []models.MinerRepository{repo}}}
	limits, _, err := capacity(cfg)
	require.NoError(t, err)
	source, err := box.publish(t.Context(), box.source, "pinned/source", "fixture")
	require.NoError(t, err)
	return &miner{cfg: cfg, log: zerolog.Nop(), limits: limits, exposure: newExposureLedger(bondedCaps{exposureMultiple: defaultClientExposureMultiple}, zerolog.Nop())}, box, Work{
		ID: nonce(), Project: box.source, ArtifactsRepository: box.source, Source: source, Directory: ".", Platform: script.MinerPlatform, Task: "test", Command: "work", Count: 1, Attempt: 1,
		Image: "alpine@sha256:" + strings.Repeat("a", 64), Manifest: "alpine@sha256:" + strings.Repeat("b", 64),
		ExpiresAt: time.Now().Add(time.Minute).Unix(),
		Terms:     Offer{IsPrivate: true, MaximumMiners: 1, Matches: 1, TimeoutSeconds: 30, Reward: zeroReward},
	}
}

func postPickup(t *testing.T, box *mailbox, m *miner, work Work) pickup {
	t.Helper()
	ref := work.ID + taskSuffix
	id, err := box.publish(t.Context(), box.source, ref, work)
	require.NoError(t, err)
	return pickup{repo: m.cfg.Repositories.Include[0], ref: ref, id: id}
}

func TestPickupRejectsOutOfScopeAndUnfundedOffers(t *testing.T) {
	m, box, base := pickupFixture(t)
	for _, tc := range []struct {
		name, want string
		modify     func(*Work)
	}{
		{"wrong source", invalidSourceError, func(w *Work) { w.Project = unlistedRepository }},
		{"wrong destination", invalidSourceError, func(w *Work) { w.ArtifactsRepository = unlistedRepository }},
		{"wrong platform", "offer is for darwin/arm64 and this miner executes only " + script.MinerPlatform + ": an offer carries its first node's platform", func(w *Work) { w.Platform = "darwin/arm64" }},
		{"outside project", invalidSourceError, func(w *Work) { w.Directory = "../" }},
		{"insufficient cpu", "CPU or memory", func(w *Work) { w.MinimumCPU = defaultCPU + 1 }},
		{"insufficient ram", "CPU or memory", func(w *Work) { w.MinimumMemory = defaultMemoryBytes + 1 }},
		{"wrong pool", "outside this task pool", func(w *Work) { w.Miners = []string{"other"} }},
		{"public disabled", "public mining is disabled", func(w *Work) { w.Terms.IsPrivate = false }},
		{"unfunded", "requires Sonic", func(w *Work) { w.Terms.Reward = "1 S" }},
		{"unverified quorum", invalidPolicyError, func(w *Work) { w.Terms.MaximumMiners = 2 }},
		// A free quorum of pinned miners needs no chain: the offer passes the Sonic gate and fails later, here on
		// its directory, before any proposal.
		{"free quorum", "invalid miner working directory", func(w *Work) { w.Terms.Matches, w.Terms.MaximumMiners, w.Directory = 2, 3, "missing" }},
		{"deadline exceeded", "deadline exceeded", func(w *Work) { w.ExpiresAt = 1 }},
		{"too slow", "exceeds miner maximum", func(w *Work) { w.Terms.TimeoutSeconds = 7200 }},
		{"manifest mismatch", manifestMismatch, func(w *Work) { w.Manifest = w.Image }},
		{"missing object", "Git fetch", func(w *Work) { w.Source = strings.Repeat("0", 40) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := base
			work.ID = nonce()
			tc.modify(&work)
			err := m.pick(t.Context(), postPickup(t, box, m, work))
			require.ErrorContains(t, err, tc.want)
		})
	}
	base.JobID = "0x1"
	require.Error(t, m.pick(t.Context(), postPickup(t, box, m, base)))
	refs, err := box.list(t.Context(), box.source, "*/pending/*", "*/outcome/*", "probes/*")
	require.NoError(t, err)
	require.Empty(t, refs)
}

func TestPickupRequiresTrustedSignerAndReadableSource(t *testing.T) {
	m, box, work := pickupFixture(t)
	p := postPickup(t, box, m, work)
	wrong := p
	wrong.repo.ProjectKey = "other"
	require.ErrorContains(t, m.pick(t.Context(), wrong), invalidSourceError)
	wrong.repo.URL = unlistedRepository
	require.ErrorContains(t, m.pick(t.Context(), wrong), "Git fetch")
	wrong.repo.URL = "http://bad.example/repo"
	require.ErrorContains(t, m.pick(t.Context(), wrong), badRemote)
	m.limits.storage = 1
	require.ErrorIs(t, m.pick(t.Context(), p), errStorageLimit)
	m.limits.storage = storageBlockBytes
	require.ErrorIs(t, m.pick(t.Context(), p), errStorageLimit)
	t.Setenv(m.cfg.IdentityKeyEnv, "")
	require.ErrorContains(t, m.pick(t.Context(), p), signingError)
}

func TestServeWriteDeniedStopsBeforePickup(t *testing.T) {
	if os.Getuid() <= 0 {
		t.Skip("requires non-root POSIX Docker client")
	}
	m, box, work := pickupFixture(t)
	work.ArtifactsRepository = unlistedRepository
	m.cfg.Repositories.Include[0].ArtifactsRepository = unlistedRepository
	postPickup(t, box, m, work)
	_, err := box.publish(t.Context(), box.source, "invalid/offer", "ignored")
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	require.ErrorIs(t, Serve(ctx, m.cfg, m.log), errWriteDenied)
	refs, err := box.list(t.Context(), box.source, "*/pending/*", "*/outcome/*", "probes/*")
	require.NoError(t, err)
	require.Empty(t, refs, "a denied result remote must not fall back to writing the project")
}

func TestServeRequiresUsableRepositoryAndIdentity(t *testing.T) {
	m, _, _ := pickupFixture(t)
	serve := func() error {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		return Serve(ctx, m.cfg, m.log)
	}
	require.ErrorContains(t, Serve(t.Context(), nil, m.log), invalidSourceError)
	m.cfg.Repositories.Include[0].URL = "http://example.invalid/repo"
	require.ErrorContains(t, serve(), badRemote)
	m.cfg.Repositories.Include[0].URL = unlistedRepository
	var logs bytes.Buffer
	m.log = zerolog.New(&logs)
	require.ErrorIs(t, serve(), context.DeadlineExceeded, "a repository that cannot be listed stops neither the miner nor its duty")
	require.Equal(t, 1, strings.Count(logs.String(), "offers of a repository not listed"), "reported once per outage")
	require.Contains(t, logs.String(), "Git ls-remote")
	m.log = zerolog.Nop()
	m.cfg.Resources = &models.MinerResources{Storage: "4KiB"}
	require.ErrorIs(t, serve(), errStorageLimit)
	if os.PathSeparator == '/' {
		t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "missing"))
		require.ErrorIs(t, serve(), os.ErrNotExist)
		require.ErrorIs(t, m.pick(t.Context(), pickup{}), os.ErrNotExist)
	}
	t.Setenv(m.cfg.IdentityKeyEnv, "")
	require.ErrorContains(t, serve(), signingError)
}

func TestAwaitRejectsUnexpectedSignerMalformedBodyAndTimeout(t *testing.T) {
	b, _ := localMailbox(t)
	ref := "task/approved"
	id, err := b.publish(t.Context(), b.source, ref, approval{Pending: "first"})
	require.NoError(t, err)
	var body approval
	_, err = b.await(t.Context(), unlistedRepository, ref, b.identity(), &body)
	require.ErrorContains(t, err, "Git ls-remote")
	_, err = b.await(t.Context(), b.source, ref, b.identity(), new(int))
	require.ErrorContains(t, err, "unmarshal")
	_, err = b.await(t.Context(), b.source, ref, "wrong", &body)
	require.ErrorContains(t, err, badSignature)
	got, err := b.await(t.Context(), b.source, ref, b.identity(), &body)
	require.NoError(t, err)
	require.Equal(t, id, got)
	require.Equal(t, "first", body.Pending)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	_, err = b.await(ctx, b.source, "missing", b.identity(), &body)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestPickupRejectsMissingDirectoryBeforeMakingProposal(t *testing.T) {
	if os.Getuid() <= 0 {
		t.Skip("requires non-root POSIX Docker client")
	}
	for _, tc := range []struct {
		name, dir, want string
		outputs         []string
	}{
		{"missing", "missing", "invalid miner working directory", nil},
		{"regular file", evidenceFile, "invalid miner working directory", nil},
		{"escaping artifact", ".", "artifact", []string{"../outside"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, box, work := pickupFixture(t)
			work.Directory = tc.dir
			work.Outputs = tc.outputs
			p := postPickup(t, box, m, work)
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			err := m.pick(ctx, p)
			refs, listErr := box.list(t.Context(), box.source, "*/pending/*")
			require.NoError(t, listErr)
			require.Empty(t, refs)
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestPickupVerifiesSignedApprovalBeforeExecution(t *testing.T) {
	if os.Getuid() <= 0 {
		t.Skip("requires non-root POSIX Docker client")
	}
	for _, tc := range []struct {
		name, want string
		modify     func(*approval)
	}{
		{"different request", "does not bind", func(a *approval) { a.Pending = "another" }},
		{"past offer expiry", "does not bind", func(a *approval) { a.Deadline += 3600 }},
		{"already expired", "expired before execution", func(a *approval) { a.Deadline = 1 }},
		{"confirmed command failure", "miner command failed", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, box, work := pickupFixture(t)
			// The signed source intentionally lacks source.txt. Only a valid
			// approval may reach the fixture's failing command and publish a result.
			public, secret, err := boxkeys.GenerateKey(rand.Reader)
			require.NoError(t, err)
			work.Recipient = *public
			p := postPickup(t, box, m, work)
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			done := make(chan struct{})
			var picked error
			go func() { defer close(done); picked = m.pick(ctx, p) }()
			defer func() { cancel(); <-done }()
			var pending string
			require.Eventually(t, func() bool {
				refs, err := box.list(ctx, box.source, work.ID+"/pending/*")
				if err != nil {
					return false
				}
				for _, id := range refs {
					pending = id
					return true
				}
				return false
			}, 8*time.Second, 100*time.Millisecond)
			reply := approval{Pending: pending, Deadline: time.Now().Add(20 * time.Second).Unix()}
			if tc.modify != nil {
				tc.modify(&reply)
			}
			approved, err := box.publish(ctx, box.source, work.ID+"/assigned/"+pending, reply)
			require.NoError(t, err)
			<-done
			require.ErrorContains(t, picked, tc.want)
			results, err := box.list(ctx, box.artifacts, work.ID+"/outcome/*")
			require.NoError(t, err)
			if tc.modify != nil {
				require.Empty(t, results)
				return
			}
			ref := work.ID + "/outcome/" + approved
			require.Contains(t, results, ref)
			var encrypted []byte
			_, err = box.read(ctx, box.artifacts, ref, results[ref], &encrypted)
			require.NoError(t, err)
			outcome, err := openSealedArtifacts(encrypted, public, secret)
			require.NoError(t, err)
			require.False(t, outcome.Success)
			require.Empty(t, outcome.Artifacts)
			require.Equal(t, approved, outcome.Approval)
			require.Equal(t, p.id, outcome.Offer)
		})
	}
}

// TestLateMinerPublishesNoResultAfterItsDeadline makes a free task outlast its assignment: the command is stopped
// at the deadline, and the miner publishes no result the first node has already stopped reading.
func TestLateMinerPublishesNoResultAfterItsDeadline(t *testing.T) {
	if os.Getuid() <= 0 {
		t.Skip("requires non-root POSIX Docker client")
	}
	m, box, work := pickupFixture(t)
	slow := t.TempDir()
	t.Setenv("PATH", slow+string(os.PathListSeparator)+os.Getenv("PATH"))
	require.NoError(t, os.WriteFile(filepath.Join(slow, "docker"), []byte(`#!/bin/sh
case "$1" in
 buildx) echo "$MINING_INDEX";;
 run) exec sleep 30;;
esac
`), 0o700))
	public, _, err := boxkeys.GenerateKey(rand.Reader)
	require.NoError(t, err)
	work.Recipient = *public
	p := postPickup(t, box, m, work)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	done := make(chan struct{})
	var picked error
	go func() { defer close(done); picked = m.pick(ctx, p) }()
	var pending string
	require.Eventually(t, func() bool {
		refs, err := box.list(ctx, box.source, work.ID+"/pending/*")
		for _, id := range refs {
			pending = id
		}
		return err == nil && pending != ""
	}, 8*time.Second, 100*time.Millisecond)
	// The miner polls for its approval every two seconds: leave it time to start before the deadline.
	_, err = box.publish(ctx, box.source, work.ID+"/assigned/"+pending, approval{Pending: pending, Deadline: time.Now().Add(8 * time.Second).Unix()})
	require.NoError(t, err)
	<-done
	require.EqualError(t, picked, fmt.Sprintf(lateOutcomeFormat, pending))
	results, err := box.list(t.Context(), box.artifacts, work.ID+"/outcome/*")
	require.NoError(t, err)
	require.Empty(t, results, "nothing is left for the first node to prune")
}
