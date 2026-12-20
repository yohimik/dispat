// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package config

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	public "github.com/yohimik/dispat/pkg/models"
)

func TestMiningRulesRejectUnsafeVisibilityAndUnknownOperators(t *testing.T) {
	for name, market := range map[string]*public.MarketplaceConfig{
		"private pool on public project":                 {Visibility: "public", Pools: map[string]public.MinerPool{"secret": {Visibility: "private"}}},
		"private artifacts repo on public project":       {Visibility: "public", ArtifactsVisibility: "private", ArtifactsRepository: "git@example.org:acme/artifacts.git"},
		"unknown artifacts visibility on public project": {Visibility: "public", ArtifactsRepository: "git@example.org:acme/artifacts.git"},
		"public artifacts repo on unknown project":       {ArtifactsVisibility: "public"},
		"unbound operator":                               {Pools: map[string]public.MinerPool{"allowed": {AllowedMiners: []string{"unknown"}}}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := loadModel(t, executionConfig(&ExecutionConfig{Decentralized: market}), "pkgs/core")
			require.Error(t, err)
		})
	}
	cfg := executionConfig(&ExecutionConfig{Decentralized: &public.MarketplaceConfig{Visibility: "private"}})
	cfg.Mining = &public.Mining{Miners: []string{"unverified"}}
	_, err := loadModel(t, cfg, "pkgs/core")
	require.Error(t, err)
}

func TestMiningScriptOverridePreservesPolicyIgnoringKeyCase(t *testing.T) {
	base := &public.Mining{Scripts: map[string]public.Mining{"verify": {Miners: []string{"trusted"}, Timeout: "1h"}}}
	over := &public.Mining{Scripts: map[string]public.Mining{"VERIFY": {Timeout: "10m"}}}
	merged := mergeMining(base, over)
	require.Len(t, merged.Scripts, 1)
	policy := ResolveMining(merged, "Verify", false)
	require.Equal(t, []string{"trusted"}, policy.Miners)
	require.Equal(t, "10m", policy.Timeout)
}

func TestReleaseMiningNeedsPinnedMinersOrAQuorum(t *testing.T) {
	key := "11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo"
	for name, tc := range map[string]struct {
		market  *public.MarketplaceConfig
		refused bool
	}{
		"public single":            {&public.MarketplaceConfig{Enabled: true, Releases: true, Visibility: "public"}, true},
		"private without pins":     {&public.MarketplaceConfig{Enabled: true, Releases: true, Visibility: "private"}, true},
		"private pinned":           {&public.MarketplaceConfig{Enabled: true, Releases: true, Visibility: "private", MinerKeys: map[string]string{"trusted": key}}, false},
		"public quorum of two":     {&public.MarketplaceConfig{Enabled: true, Releases: true, Visibility: "public", Verification: &public.Verification{Mode: "quorum", RequiredMatches: 2, MaximumMiners: 3}}, false},
		"task mining only, public": {&public.MarketplaceConfig{Enabled: true, Tasks: true, Visibility: "public"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			err := validateReleaseMining(tc.market)
			if tc.refused {
				require.ErrorContains(t, err, "release mining publishes what miners return")
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestPaidWorkStaysOnPinnedMinersOrBondedJobs(t *testing.T) {
	key := "11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo"
	paid := &public.RewardConfig{PerTask: "1 S", MaximumPerRun: "1 S"}
	quorum := &public.Verification{RequiredMatches: 2, MaximumMiners: 2}
	require.ErrorContains(t, validateTrustMode(&public.MarketplaceConfig{OpenMarket: true, Visibility: "private", Verification: quorum, MinerKeys: map[string]string{"trusted": key}}), bondedVisibilityError)
	require.ErrorContains(t, validateTrustMode(&public.MarketplaceConfig{OpenMarket: true, Visibility: "public", Verification: &public.Verification{RequiredMatches: 2, MaximumMiners: 3}}), bondedQuorumError)
	require.ErrorContains(t, validateTrustMode(&public.MarketplaceConfig{OpenMarket: true, Visibility: "public"}), bondedQuorumError)
	trio := &public.Verification{RequiredMatches: 3, MaximumMiners: 3}
	require.ErrorContains(t, validateTrustMode(&public.MarketplaceConfig{OpenMarket: true, Visibility: "public", Verification: trio, Bonded: &public.BondedConfig{StakeMultiple: 4}}),
		"at least 5 for a three-miner quorum")
	require.NoError(t, validateTrustMode(&public.MarketplaceConfig{OpenMarket: true, Visibility: "public", Verification: trio, Bonded: &public.BondedConfig{StakeMultiple: 5}}))
	require.ErrorContains(t, validateTrustMode(&public.MarketplaceConfig{Visibility: "public", Bonded: &public.BondedConfig{}}), bondedWithoutOpenMarketError)
	require.ErrorContains(t, validateTrustMode(&public.MarketplaceConfig{OpenMarket: true, Visibility: "public", Verification: quorum, Bonded: &public.BondedConfig{ChallengeProbability: "0.05"}}), "challengeProbability")
	require.NoError(t, validateTrustMode(&public.MarketplaceConfig{Enabled: true, OpenMarket: true, Visibility: "public", Verification: quorum, Rewards: paid}))
	require.ErrorContains(t, validateTrustMode(&public.MarketplaceConfig{Enabled: true, Visibility: "public", Rewards: paid}), "pinned in minerKeys")
	require.NoError(t, validateTrustMode(&public.MarketplaceConfig{Enabled: true, Visibility: "private", MinerKeys: map[string]string{"trusted": key}, Rewards: paid}))
	require.NoError(t, validateTrustMode(&public.MarketplaceConfig{Enabled: true, Visibility: "public", Rewards: &public.RewardConfig{PerTask: "0 S"}}))
	require.NoError(t, validateTrustMode(&public.MarketplaceConfig{Rewards: paid}), "read-only lookups keep their budget")
	_, err := loadModel(t, executionConfig(&ExecutionConfig{Decentralized: &public.MarketplaceConfig{OpenMarket: true}}), "pkgs/core")
	require.ErrorContains(t, err, bondedVisibilityError)
}

func TestMinerBondedCapsLoadAndInvalidOnesAreRefused(t *testing.T) {
	root := writeRawFile(t, `{"spaces":{"libs":{"path":"packages"}},"miner":{"economics":{"maximumBondedReward":"50 S","maximumStakeMultiple":9,"clientExposureMultiple":79}}}`, "packages")
	cfg, err := Load(filepath.Join(root, "dispat.json"), nil)
	require.NoError(t, err)
	require.Equal(t, public.MinerEconomics{MaximumBondedReward: "50 S", MaximumStakeMultiple: 9, ClientExposureMultiple: 79}, *cfg.Miner.Economics)
	for setting, message := range map[string]string{
		`"maximumBondedReward":"0 S"`:  "economics.maximumBondedReward must be a positive S amount",
		`"maximumStakeMultiple":20`:    "economics.maximumStakeMultiple must be between 3 and 19",
		`"clientExposureMultiple":-32`: "economics.clientExposureMultiple must be at least 1",
	} {
		root := writeRawFile(t, `{"spaces":{"libs":{"path":"packages"}},"miner":{"economics":{`+setting+`}}}`, "packages")
		_, err := Load(filepath.Join(root, "dispat.json"), nil)
		require.ErrorContains(t, err, message)
	}
	for mirror, message := range map[string]string{
		"git@mirror.example:me/sources.git":  "miner.sourceMirror must be an HTTPS Git URL without embedded credentials",
		"https://mirror.example/sources.git": "",
	} {
		root := writeRawFile(t, `{"spaces":{"libs":{"path":"packages"}},"miner":{"sourceMirror":"`+mirror+`"}}`, "packages")
		cfg, err := Load(filepath.Join(root, "dispat.json"), nil)
		if message == "" {
			require.NoError(t, err)
			require.Equal(t, mirror, cfg.Miner.SourceMirror)
			continue
		}
		require.ErrorContains(t, err, message)
	}
}
