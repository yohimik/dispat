// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !tinygo

package mining

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/chainprofile"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

func TestMiningTimingKeepsLegacyOfferBytes(t *testing.T) {
	cfg := &models.MarketplaceConfig{
		Enabled: true, Tasks: true, OpenMarket: true, Visibility: "public", Sonic: &models.SonicConfig{},
		Verification: &models.Verification{RequiredMatches: 2, MaximumMiners: 2},
		Rewards:      &models.RewardConfig{MaximumPerRun: "72 S", PerTask: "40 S"},
	}
	session := NewSession("", &models.ExecutionConfig{Decentralized: cfg}, zerolog.Nop(), false)
	terms, err := session.terms(models.Mining{Timeout: "60s"}, models.MinerPool{}, 8)
	require.NoError(t, err)
	oldTerms := Offer{Reward: "5 S", GroupReward: "40 S", TimeoutSeconds: 60, Matches: 2,
		MaximumMiners: 2, IsBonded: true, StakeMultiple: 9, ChallengeWindowSeconds: 3600, DisclosureWindowSeconds: 900}
	require.Equal(t, oldTerms, terms)
	require.Equal(t, 1920*time.Second, terms.lifetime(session.admission))
	oldJSON, err := json.Marshal(oldTerms)
	require.NoError(t, err)
	work := Work{ID: "id", Run: "run", Task: "lib:build", Count: 8, Attempt: 1, ExpiresAt: 12_000, Terms: terms}
	spec, err := jobSpecFor(work, legacyMiningTiming.Job)
	require.NoError(t, err)
	require.Equal(t, sha256.Sum256(oldJSON), spec.Policy)
	require.Equal(t, uint64(900), spec.DisclosureWindow)
	require.Equal(t, uint64(3600), spec.ChallengeWindow)
	cfg.Bonded = &models.BondedConfig{ChallengeWindow: "2h"}
	terms, err = session.terms(models.Mining{Timeout: "90s"}, models.MinerPool{}, 8)
	require.NoError(t, err)
	require.Equal(t, 7200, terms.ChallengeWindowSeconds)
	require.Equal(t, 90, terms.TimeoutSeconds)
	require.Equal(t, 1950*time.Second, terms.lifetime(session.admission))
}

type n2TimingFactory struct {
	marketapi.Factoryx
	timing     chainprofile.MiningTiming
	err        error
	calls      int
	connection marketapi.Connection
}

func (f *n2TimingFactory) MiningTimingFor(connection marketapi.Connection) (chainprofile.MiningTiming, error) {
	f.calls++
	f.connection = connection
	return f.timing, f.err
}

type n2TimingChain struct {
	Chainx
	timing chainprofile.MiningTiming
	reads  int
}

func (chain *n2TimingChain) MiningTiming() chainprofile.MiningTiming { return chain.timing }

func (chain *n2TimingChain) IsDisclosable(context.Context, string) (bool, error) {
	chain.reads++
	return chain.reads == 2, nil
}

func TestMiningTimingKeepsOnePreparationSelection(t *testing.T) {
	cfg := &models.MarketplaceConfig{Sonic: &models.SonicConfig{ChainID: 11, Marketplace: "example"},
		Rewards: &models.RewardConfig{MaximumGasPerRun: "2 S"}}
	policy := legacyMiningTiming
	policy.PollInterval = 10 * time.Millisecond
	factory := &n2TimingFactory{timing: policy}
	session := &Session{cfg: cfg, factory: factory}
	selected, err := session.postingTiming(cfg)
	require.NoError(t, err)
	require.Equal(t, policy, selected)
	require.Equal(t, networkConnection(*cfg.Sonic, cfg.Rewards.MaximumGasPerRun), factory.connection)
	chain := &n2TimingChain{timing: policy}
	session.chain = chain
	require.NoError(t, session.checkPostingTiming())

	factory.timing.PollInterval *= 2
	chain.timing = factory.timing
	require.ErrorContains(t, session.checkPostingTiming(), "differs from offer preparation")
	require.Equal(t, 1, factory.calls)
	again, err := session.postingTiming(cfg)
	require.NoError(t, err)
	require.Equal(t, selected, again)
}

func TestMiningTimingDoesNotResolveFreeOrIncompleteChainSettings(t *testing.T) {
	for _, cfg := range []*models.MarketplaceConfig{{}, {Sonic: &models.SonicConfig{}}} {
		factory := &n2TimingFactory{err: errors.New("profile lookup must not run")}
		session := &Session{cfg: cfg, factory: factory}
		timing, err := session.postingTiming(cfg)
		require.NoError(t, err)
		require.Equal(t, legacyMiningTiming, timing)
		require.Zero(t, factory.calls)
	}
	cfg := &models.MarketplaceConfig{Sonic: &models.SonicConfig{}, Rewards: &models.RewardConfig{}}
	cause := errors.New("explicit profile missing")
	factory := &n2TimingFactory{err: cause}
	session := &Session{cfg: cfg, factory: factory}
	_, err := session.postingTiming(cfg)
	require.ErrorIs(t, err, cause)
	_, err = session.postingTiming(cfg)
	require.ErrorIs(t, err, cause)
	require.Equal(t, 1, factory.calls)
}

func TestMiningTimingDrivesChainRetries(t *testing.T) {
	policy := legacyMiningTiming
	policy.PollInterval = 10 * time.Millisecond
	policy.BondedPollInterval = 80 * time.Millisecond
	chain := &n2TimingChain{timing: policy}
	ctx, cancel := context.WithTimeout(t.Context(), 750*time.Millisecond)
	defer cancel()
	require.NoError(t, awaitDisclosure(ctx, chain, "job"))
	require.Equal(t, 2, chain.reads)
	r := round{chain: chain}
	require.Equal(t, policy.BondedPollInterval, r.finalPoll())
	r.finalPollInterval = 7 * time.Millisecond
	require.Equal(t, r.finalPollInterval, r.finalPoll())
	require.Equal(t, 2*time.Second, pollInterval, "Git polling does not follow the chain")
}
