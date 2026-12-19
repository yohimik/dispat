// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package config

import (
	"testing"

	"github.com/stretchr/testify/require"
	public "github.com/yohimik/dispat/pkg/models"
)

func TestMiningRulesRejectUnsafeVisibilityAndUnknownOperators(t *testing.T) {
	for name, market := range map[string]*public.MarketplaceConfig{
		"private pool on public project":              {Visibility: "public", Pools: map[string]public.MinerPool{"secret": {Visibility: "private"}}},
		"private result repo on public project":       {Visibility: "public", ResultVisibility: "private", ResultRepository: "git@example.org:acme/results.git"},
		"unknown result visibility on public project": {Visibility: "public", ResultRepository: "git@example.org:acme/results.git"},
		"public result repo on unknown project":       {ResultVisibility: "public"},
		"unbound operator":                            {Pools: map[string]public.MinerPool{"allowed": {AllowedMiners: []string{"unknown"}}}},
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
