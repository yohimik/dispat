package config

import (
	"testing"

	"github.com/stretchr/testify/require"
	public "github.com/yohimik/dispat/pkg/models"
)

func TestMiningRulesMergeFoldedNamesWithoutMutatingThePackage(t *testing.T) {
	const (
		canonical = "Build"
		key       = "build"
		job       = "job"
		amount    = "3"
		period    = "5m"
		pool      = "west"
		placement = "remote"
		miner     = "server"
		mode      = "quorum"
		count     = 3
	)
	enabled := true
	threshold := count
	base := &public.Mining{Scripts: map[string]public.Mining{canonical: {Reward: amount}}}
	over := &public.Mining{Scripts: map[string]public.Mining{key: {Timeout: period}}, Stages: map[string]public.Mining{job: {Enabled: &enabled, Pool: pool, Placement: placement, Miners: []string{miner}, Verification: mode, MinReputation: &threshold, Shards: &public.Shards{Count: count}}}}
	merged := mergeMining(base, over)
	require.Same(t, over, mergeMining(nil, over))
	require.Nil(t, ResolveMining(nil, key, false))
	require.Same(t, merged, ResolveMining(merged, job, false))
	require.NotContains(t, merged.Scripts, key)
	require.Empty(t, base.Scripts[canonical].Timeout)
	script := ResolveMining(merged, key, false)
	require.Equal(t, amount, script.Reward)
	require.Equal(t, period, script.Timeout)
	stage := ResolveMining(merged, job, true)
	require.True(t, *stage.Enabled)
	require.Equal(t, threshold, *stage.MinReputation)
	require.Equal(t, pool, stage.Pool)
	require.Equal(t, placement, stage.Placement)
	require.Equal(t, []string{miner}, stage.Miners)
	require.Equal(t, mode, stage.Verification)
	require.Equal(t, count, stage.Shards.Count)
}

func TestMiningSettingsDecodeNestedLimitsAndRejectZeroChain(t *testing.T) {
	const (
		path     = "mining"
		project  = "org/repo"
		runtime  = "docker"
		memory   = "2GiB"
		amount   = "8"
		duration = "2m"
		count    = 2
		invalid  = "positive chain id"
	)
	type settings = map[string]any
	var miner public.MinerConfig
	require.NoError(t, decodeObject(settings{
		"repositories": settings{"include": []any{settings{"projectkey": project}}},
		"isolation":    settings{"runtime": runtime},
		"resources":    settings{"memory": memory},
	}, path, minerConfigFields(&miner)))
	require.Equal(t, project, miner.Repositories.Include[0].ProjectKey)
	require.Equal(t, runtime, miner.Isolation.Runtime)
	require.Equal(t, memory, miner.Resources.Memory)
	var market public.MarketplaceConfig
	require.NoError(t, decodeObject(settings{
		"repositories": settings{project: settings{"url": project}},
		"rewards":      settings{"pertask": amount},
		"bonded":       settings{"challengewindow": duration},
		"scheduling":   settings{"maxconcurrentminers": count},
		"verification": settings{"requiredmatches": count},
	}, path, marketplaceConfigFields(&market)))
	require.Equal(t, amount, market.Rewards.PerTask)
	require.Equal(t, duration, market.Bonded.ChallengeWindow)
	require.Equal(t, project, market.Repositories[project].URL)
	require.Equal(t, count, market.Scheduling.MaxConcurrentMiners)
	require.Equal(t, count, market.Verification.RequiredMatches)
	var id uint64
	require.ErrorContains(t, chainID(&id)(0, path), invalid)
	require.Zero(t, id)
}
