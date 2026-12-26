// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
)

func testIdentity(t *testing.T, env string) string {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	t.Setenv(env, base64.RawURLEncoding.EncodeToString(key.Seed()))
	return base64.RawURLEncoding.EncodeToString(pub)
}

func miningImageFixture(t *testing.T) {
	t.Helper()
	bin := t.TempDir()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("MINING_INDEX", fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"digest":"sha256:%s","platform":{"os":"linux","architecture":"%s"}}]}`, strings.Repeat("b", 64), runtime.GOARCH))
	require.NoError(t, os.WriteFile(filepath.Join(bin, "docker"), []byte(`#!/bin/sh
set -eu
case "$1" in
 buildx) test "$4" = --raw; echo "$MINING_INDEX";;
 run)
  while [ "$1" != --workdir ]; do shift; done
  cd "$2"
  test ! -e .git
  cat source.txt > result.txt
 ;;
esac
`), 0700))
}

func TestPrivateGitMiningRoundTrip(t *testing.T) {
	if os.Getuid() <= 0 {
		t.Skip("miner requires non-root POSIX host")
	}
	const project = "git@project.invalid:team/source.git"
	const artifacts = "git@project.invalid:team/artifacts.git"
	dir := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(dir, "gitconfig"))
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	git := func(args ...string) string {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", out)
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("config", "--global", "url.file://"+dir+"/.insteadOf", "git@project.invalid:team/")
	git("remote", "add", "origin", project)
	git("init", "--bare", "source.git")
	git("init", "--bare", "artifacts.git")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "source.txt"), []byte("ok"), 0600))
	git("add", "source.txt")
	git("-c", "user.name=test", "-c", "user.email=test@example.org", "commit", "-qm", "fixture")
	git("push", "origin", "HEAD:refs/heads/main")
	miningImageFixture(t)
	projectKey := testIdentity(t, "PROJECT_ID")
	minerKey := testIdentity(t, "MINER_ID")
	starter := 0
	cfg := &models.ExecutionConfig{Decentralized: &models.MarketplaceConfig{
		MinReputation: &starter, Enabled: true, Tasks: true, ArtifactsRepository: artifacts, ArtifactsVisibility: "private", IdentityKeyEnv: "PROJECT_ID", MinerKeys: map[string]string{"bob": minerKey}}}
	s := NewSession(dir, cfg, zerolog.Nop(), false)
	defer s.Close()
	unpaid := true
	repo := models.MinerRepository{URL: project, ArtifactsRepository: artifacts, ProjectKey: projectKey, AllowUnpaid: &unpaid}
	worker := &models.MinerConfig{Name: "bob", IdentityKeyEnv: "MINER_ID", Repositories: &models.MinerRepositories{Include: []models.MinerRepository{repo}}}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, worker, zerolog.New(os.Stderr)) }()
	task := Task{Name: "unit", Dir: dir, Runtime: &models.Runtime{Type: "docker", Image: "alpine@sha256:" + strings.Repeat("a", 64)}, Commands: []string{"test"}, Outputs: []string{"result.txt"}}
	err := s.Execute(ctx, task)
	cancel()
	stop := <-done
	require.NoError(t, err, "worker stopped: %v", stop)
	require.ErrorIs(t, stop, context.Canceled)
	data, err := os.ReadFile(filepath.Join(dir, "result.txt"))
	require.NoError(t, err)
	require.Equal(t, "ok", string(data))
	refs := git("ls-remote", artifacts)
	require.NotContains(t, refs, "/outcome/", "settled evidence is pruned")
	require.NotContains(t, refs, "/pending/")
	require.NotContains(t, refs, "/probes/")
	require.NotContains(t, refs, "/assigned/")
	require.Contains(t, git("ls-remote", project), "/history/")
	require.Contains(t, git("ls-remote", project), "/verified")
	require.NotContains(t, git("ls-remote", project), "/offer", "a new miner must not pick up a settled assignment")
}

func TestReleaseStageNeedsPinnedMinersOrAQuorum(t *testing.T) {
	cfg := &models.MarketplaceConfig{Enabled: true, Releases: true, Visibility: "public", Sonic: &models.SonicConfig{}}
	s := NewSession("", &models.ExecutionConfig{Decentralized: cfg}, zerolog.Nop(), true)
	_, err := s.terms(models.Mining{}, models.MinerPool{}, 1)
	require.ErrorContains(t, err, unverifiedReleaseError)
	cfg.Verification = &models.Verification{RequiredMatches: 2, MaximumMiners: 3}
	_, err = s.terms(models.Mining{}, models.MinerPool{}, 1)
	require.NoError(t, err)
	cfg.Verification = nil
	_, err = s.terms(models.Mining{}, models.MinerPool{Visibility: "private"}, 1)
	require.NoError(t, err, "a private pool admits only pinned miners")
	task := NewSession("", &models.ExecutionConfig{Decentralized: &models.MarketplaceConfig{Enabled: true, Tasks: true, Visibility: "public", Sonic: &models.SonicConfig{}}}, zerolog.Nop(), false)
	_, err = task.terms(models.Mining{}, models.MinerPool{}, 1)
	require.NoError(t, err, "task mining keeps its own rules")
}

func TestFreeTermsForPinnedMinersNeedNoChainAtAnyQuorum(t *testing.T) {
	cfg := &models.MarketplaceConfig{Enabled: true, Tasks: true, Visibility: "private", MinerKeys: map[string]string{"alpha": "key"}}
	s := NewSession("", &models.ExecutionConfig{Decentralized: cfg}, zerolog.Nop(), false)
	for _, quorum := range []models.Verification{{RequiredMatches: 1, MaximumMiners: 1}, {RequiredMatches: 2, MaximumMiners: 2}, {RequiredMatches: 2, MaximumMiners: 3}, {RequiredMatches: 3, MaximumMiners: 3}} {
		cfg.Verification = &quorum
		terms, err := s.terms(models.Mining{}, models.MinerPool{}, 1)
		require.NoError(t, err, "%d of %d", quorum.RequiredMatches, quorum.MaximumMiners)
		require.Equal(t, Offer{Reward: zeroReward, GroupReward: zeroReward, TimeoutSeconds: s.timeout, Matches: quorum.RequiredMatches, MaximumMiners: quorum.MaximumMiners, MinimumReputation: 1, IsPrivate: true}, terms)
		require.True(t, terms.isFree())
	}
	cfg.Rewards = &models.RewardConfig{PerTask: "1 S", MaximumPerRun: "1 S"}
	_, err := s.terms(models.Mining{}, models.MinerPool{}, 1)
	require.ErrorContains(t, err, sonicRequiredForTaskError, "paid work still needs the chain")
	cfg.Rewards, cfg.Visibility = nil, "public"
	_, err = s.terms(models.Mining{}, models.MinerPool{}, 1)
	require.ErrorContains(t, err, sonicRequiredForTaskError, "work for miners nobody pinned still needs the chain")
	require.False(t, Offer{Reward: "1 S"}.isFree())
	require.False(t, Offer{Reward: "not an amount"}.isFree())
}

func TestMiningTerms(t *testing.T) {
	cfg := &models.MarketplaceConfig{Enabled: true, Tasks: true, Visibility: "public", Verification: &models.Verification{RequiredMatches: 2, MaximumMiners: 3}, Rewards: &models.RewardConfig{MaximumPerRun: "40 S", PerTask: "40 S"}, Sonic: &models.SonicConfig{}}
	s := NewSession("", &models.ExecutionConfig{Decentralized: cfg}, zerolog.Nop(), false)
	defer s.Close()
	require.False(t, s.IsRequired(nil))
	require.True(t, s.IsRequired(&models.Mining{Placement: "miner"}))
	_, err := s.terms(models.Mining{Timeout: "60s"}, models.MinerPool{}, 8)
	require.ErrorContains(t, err, unpinnedPaidWorkError, "paid work stays on pinned miners")
	cfg.OpenMarket = true
	_, err = s.terms(models.Mining{Timeout: "60s"}, models.MinerPool{}, 8)
	require.ErrorContains(t, err, bondedQuorumError, "a bonded job has no slot beyond its quorum")
	cfg.Verification.MaximumMiners = 2
	_, err = s.terms(models.Mining{Timeout: "60s"}, models.MinerPool{}, 8)
	require.ErrorContains(t, err, bondedBudgetError, "the run budget must also hold a challenge and an appeal bond per job")
	cfg.Rewards.MaximumPerRun = "71.9 S"
	_, err = s.terms(models.Mining{Timeout: "60s"}, models.MinerPool{}, 8)
	require.ErrorContains(t, err, bondedBudgetError, "40 S of rewards and 16 fees of 0.25 S for each of 8 jobs need 72 S")
	cfg.Rewards.MaximumPerRun = "72 S"
	terms, err := s.terms(models.Mining{Timeout: "60s"}, models.MinerPool{}, 8)
	require.NoError(t, err)
	require.Equal(t, Offer{Reward: "5 S", GroupReward: "40 S", Matches: 2, MaximumMiners: 2, TimeoutSeconds: 60, IsBonded: true, StakeMultiple: 9, ChallengeWindowSeconds: 3600, DisclosureWindowSeconds: 900}, terms)
	_, err = s.terms(models.Mining{Timeout: "60s"}, models.MinerPool{}, 32)
	require.ErrorContains(t, err, "a bonded job's reward is 1.25 S, below the marketplace's 2 S floor", "each shard's job must reach the floor")
	require.NoError(t, CheckBondedMode())
	cfg.Bonded = &models.BondedConfig{StakeMultiple: 1}
	_, err = s.terms(models.Mining{Timeout: "60s"}, models.MinerPool{}, 8)
	require.ErrorContains(t, err, stakeMultipleError)
	cfg.OpenMarket, cfg.Bonded, cfg.Verification.MaximumMiners, cfg.Rewards.MaximumPerRun = false, nil, 3, "40 S"
	cfg.Visibility = "private"
	terms, err = s.terms(models.Mining{Timeout: "60s"}, models.MinerPool{}, 8)
	require.NoError(t, err)
	require.Equal(t, Offer{Reward: "5 S", GroupReward: "40 S", Matches: 2, MaximumMiners: 3, TimeoutSeconds: 60, MinimumReputation: 1, IsPrivate: true}, terms)
	for _, rule := range []models.Mining{{Timeout: "1"}, {Reward: "41 S"}, {Reward: "42"}, {Reward: "0.000000000000000001 S"}} {
		_, err = s.terms(rule, models.MinerPool{}, 8)
		require.Error(t, err)
	}
	// The contract refuses a timeout over one day or an expiry over seven days ahead: refuse before signing.
	_, err = s.terms(models.Mining{Timeout: "24h1s"}, models.MinerPool{}, 8)
	require.ErrorContains(t, err, jobBoundsError)
	_, err = s.terms(models.Mining{Timeout: "24h"}, models.MinerPool{}, 8)
	require.NoError(t, err)
	s.admission = 3 * 24 * time.Hour
	_, err = s.terms(models.Mining{Timeout: "24h"}, models.MinerPool{}, 8)
	require.ErrorContains(t, err, jobBoundsError)
}

func BenchmarkShardTerms(b *testing.B) {
	for _, n := range []int{1, 2, 4, 8, 16} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			s := &Session{cfg: &models.MarketplaceConfig{Sonic: &models.SonicConfig{}, Rewards: &models.RewardConfig{PerTask: "40 S", MaximumPerRun: "200 S"}}, limit: 16}
			b.ReportAllocs()
			for b.Loop() {
				_, err := s.terms(models.Mining{}, models.MinerPool{}, n)
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestPrivateHistoryDeduplicatesAttemptsAndCapsOneProject(t *testing.T) {
	h := history{}
	for d := 1; d <= 6; d++ {
		day := fmt.Sprintf("2026-01-%02d", d)
		for n := range dailyPoints {
			group := fmt.Sprint(d, n)
			require.True(t, h.credit(day, group, "evidence"))
			require.False(t, h.credit(day, group, "other"))
		}
		require.False(t, h.credit(day, "excess", "proof"))
	}
	require.False(t, h.credit("2025-12-31", "stale", "proof"))
	require.Equal(t, 20, h.Score)
}

func TestSessionAdmissionAndBudgetBoundaries(t *testing.T) {
	log := zerolog.Nop()
	require.Nil(t, NewSession("", nil, log, false))
	cfg := &models.MarketplaceConfig{}
	x := &models.ExecutionConfig{Decentralized: cfg}
	require.Nil(t, NewSession("", x, log, false))
	cfg.Enabled = true
	cfg.Tasks = true
	cfg.IdentityKeyEnv = "SEED"
	cfg.Scheduling = &models.Scheduling{MaxConcurrentAssignments: 6, MaxConcurrentMiners: 3, Fallback: "local"}
	require.Nil(t, NewSession("", x, log, true))
	s := NewSession("", x, log, false)
	require.Equal(t, 3, s.limit)
	require.False(t, s.IsRequired(&models.Mining{Placement: "local"}))
	require.True(t, s.IsLocalFallback(models.Mining{Placement: "preferMiner"}, errUnclaimed))
	require.False(t, s.IsLocalFallback(models.Mining{Placement: "miner"}, errUnclaimed))
	require.False(t, s.IsLocalFallback(models.Mining{Placement: "preferMiner"}, errSettledFailure))
	no := false
	cfg.Participate = &no
	require.False(t, s.IsLocalFallback(models.Mining{Placement: "preferMiner"}, errUnclaimed))
	require.True(t, s.IsRequired(nil))
	require.Error(t, s.Execute(t.Context(), Task{}))
	for _, task := range []Task{
		{Rule: models.Mining{Shards: &models.Shards{Count: 0}}},
		{Rule: models.Mining{Shards: &models.Shards{Count: 2}}, Outputs: []string{"build"}},
		{Rule: models.Mining{Pool: "missing"}},
		{Repository: "unknown"},
		{},
	} {
		_, err := s.prepare(t.Context(), task)
		require.Error(t, err)
	}
	for _, pool := range []models.MinerPool{
		{Platforms: []string{"other/unknown"}}, {MinimumCPU: "12"}, {MinimumMemory: "100"}, {AllowedMiners: []string{"unlisted"}},
	} {
		cfg.Pools = map[string]models.MinerPool{"ci": pool}
		_, err := s.prepare(t.Context(), Task{Rule: models.Mining{Pool: "ci", Miners: []string{"bob"}}})
		require.Error(t, err)
	}
	zero, ten := 0, 10
	cfg.MinReputation = &ten
	got, err := s.terms(models.Mining{MinReputation: &zero}, models.MinerPool{}, 1)
	require.NoError(t, err)
	require.Equal(t, 10, got.MinimumReputation)
	got, err = s.terms(models.Mining{}, models.MinerPool{MinReputation: &zero}, 1)
	require.NoError(t, err)
	require.Zero(t, got.MinimumReputation)
	for _, rule := range []models.Mining{{Verification: "quorum"}, {Reward: "10 S"}, {Timeout: "1"}, {Reward: "not money"}} {
		_, err = s.terms(rule, models.MinerPool{}, 1)
		require.Error(t, err)
	}
	cfg.Rewards = &models.RewardConfig{MaximumPerRun: "2 S"}
	for _, reward := range []string{"3 S", "1 S", "0.000000000000000001 S"} {
		_, err = s.terms(models.Mining{Reward: reward}, models.MinerPool{}, 1)
		require.Error(t, err)
	}
	cfg.Visibility = "public"
	_, err = s.terms(models.Mining{}, models.MinerPool{}, 1)
	require.Error(t, err)
}

func TestFleetMiningRequiresPinnedSourceAndCommittedPublicCommands(t *testing.T) {
	miningImageFixture(t)
	b, _ := localMailbox(t)
	ctx := t.Context()
	command := "node --test"
	image := "alpine@sha256:" + strings.Repeat("a", 64)
	require.NoError(t, os.WriteFile(filepath.Join(b.dir, "dispat.yaml"), []byte("runtime: {type: docker, image: "+image+"}\nscripts: {test: "+command+"}\n"), 0600))
	for _, args := range [][]string{{"add", "dispat.yaml"}, {"commit", "-qm", "fixture"}, {"remote", "add", "origin", testMailboxURL}} {
		_, err := b.git(ctx, nil, args...)
		require.NoError(t, err)
	}
	cfg := &models.MarketplaceConfig{Sonic: &models.SonicConfig{}, Repositories: map[string]models.MiningSource{"frontend": {Visibility: "public", URL: testMailboxURL}}, Pools: map[string]models.MinerPool{"ci": {MinimumCPU: "200%", MinimumMemory: "2GiB"}}}
	s := &Session{cfg: cfg, limit: 2, root: t.TempDir()}
	task := Task{Repository: "frontend", RepoRoot: b.dir, Dir: b.dir, Commands: []string{command}, Rule: models.Mining{Pool: "ci"}, Runtime: &models.Runtime{Type: "docker", Image: image}}
	// A public miner could commit the digest of an output-less task without running it.
	_, err := s.prepare(ctx, task)
	require.ErrorContains(t, err, unverifiableTaskError)
	task.Outputs = []string{"coverage"}
	job, err := s.prepare(ctx, task)
	require.NoError(t, err)
	require.Equal(t, "linux/"+runtime.GOARCH, job.Platform)
	require.Equal(t, image, job.Image)
	require.Equal(t, "alpine@sha256:"+strings.Repeat("b", 64), job.Manifest)
	var manifests manifestCache
	require.NoError(t, manifests.verify(ctx, job))
	job.Manifest = job.Image
	require.ErrorContains(t, manifests.verify(ctx, job), "signed offer")
	job.Image = "mutable"
	require.Error(t, manifests.verify(ctx, job))
	t.Setenv("MINING_INDEX", "invalid") // the second prepare should reuse the run's first resolution
	require.False(t, job.Terms.IsPrivate)
	require.Equal(t, 200, job.MinimumCPU)
	require.Equal(t, int64(2<<30), job.MinimumMemory)
	for _, value := range []string{"secret command", "node --test\nsecret", ""} {
		task.Commands = []string{value}
		_, err = s.prepare(ctx, task)
		require.Error(t, err)
	}
	task.Commands = []string{command}
	cfg.Repositories["frontend"] = models.MiningSource{Visibility: "public", URL: "https://other.invalid/source"}
	_, err = s.prepare(ctx, task)
	require.Error(t, err)
	cfg.Repositories["frontend"] = models.MiningSource{URL: testMailboxURL}
	_, err = s.prepare(ctx, task)
	require.Error(t, err)
	cfg.MinerKeys = map[string]string{"bob": "test"}
	job, err = s.prepare(ctx, task)
	require.NoError(t, err)
	require.True(t, job.Terms.IsPrivate)
}

func TestRetiredOfferDoesNotHoldMinerSlot(t *testing.T) {
	b, _ := localMailbox(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	var reply approval
	_, err := b.await(ctx, b.source, nonce()+"/assigned/"+nonce(), b.identity(), &reply)
	require.ErrorContains(t, err, "offer retired")
	require.NoError(t, ctx.Err())
}

func TestMinerManifestCacheBoundedAndRetryable(t *testing.T) {
	var cache manifestCache
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, cache.verify(ctx, Work{}), context.Canceled)
	require.Error(t, cache.verify(t.Context(), Work{Image: strings.Repeat("x", maxImageBytes+1)}))
	for i := range manifestCacheSize {
		lookup, owner := cache.acquire(fmt.Sprint(i))
		require.True(t, owner)
		close(lookup.done)
	}
	require.Error(t, cache.verify(t.Context(), Work{Image: "mutable"}))
	require.Len(t, cache.entries, manifestCacheSize-1)
	lookup, owner := cache.acquire("mutable")
	require.True(t, owner)
	second, owner := cache.acquire("mutable")
	require.False(t, owner)
	require.Same(t, lookup, second)
	wait, stop := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer stop()
	require.ErrorIs(t, cache.verify(wait, Work{Image: "mutable"}), context.DeadlineExceeded)
	close(lookup.done)
}
