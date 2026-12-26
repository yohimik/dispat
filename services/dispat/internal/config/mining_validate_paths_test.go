package config

import (
	"fmt"
	"github.com/stretchr/testify/require"
	public "github.com/yohimik/dispat/pkg/models"
	"strings"
	"testing"
)

const (
	policyBad      = "not valid"
	policyOperator = "builder"
	policyOther    = "worker"
	policyOne      = 1
	policyTwo      = 2
	policyNegative = -1
	policyZero     = "0 S"
	policyFee      = "1 S"
	policyBudget   = "2 S"
	policyKey      = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	policyURL      = "https://mirror.example/sources.git"
)

func TestMarketConfigurationRefusesInconsistentPolicies(t *testing.T) {
	const poolKey = "pools"
	const taskReward = "rewards.perTask"
	const minerKeys = "minerKeys"
	const repository = "mirror"
	const invalidPercent = "101%"
	badRep := maxReputation + policyOne
	single := &public.Verification{Mode: verificationSingle, RequiredMatches: policyOne, MaximumMiners: policyOne}
	quorum := &public.Verification{Mode: verificationQuorum, RequiredMatches: policyTwo, MaximumMiners: policyTwo}
	for _, tc := range []struct {
		market public.MarketplaceConfig
		reason string
	}{
		{public.MarketplaceConfig{Visibility: policyBad}, invalidVisibilityError},
		{public.MarketplaceConfig{ArtifactsVisibility: policyBad}, invalidVisibilityError},
		{public.MarketplaceConfig{Visibility: visibilityPublic, ArtifactsVisibility: visibilityPrivate}, exposedArtifactsRepositoryError},
		{public.MarketplaceConfig{ArtifactsVisibility: visibilityPublic}, publicArtifactsRepositoryError},
		{public.MarketplaceConfig{Repositories: map[string]public.MiningSource{repository: {URL: policyBad}}}, repository},
		{public.MarketplaceConfig{Repositories: map[string]public.MiningSource{repository: {URL: policyURL, Visibility: policyBad}}}, invalidVisibilityError},
		{public.MarketplaceConfig{IdentityKeyEnv: policyBad}, invalidIdentityKeyEnvError},
		{public.MarketplaceConfig{MinerKeys: map[string]string{policyOperator: policyBad}}, fmt.Sprintf(invalidMinerKey, minerKeys)},
		{public.MarketplaceConfig{MinerKeys: map[string]string{policyOperator: policyKey, policyOther: policyKey}}, invalidMinerKeysError},
		{public.MarketplaceConfig{MinReputation: &badRep}, invalidReputationError},
		{public.MarketplaceConfig{Scheduling: &public.Scheduling{Strategy: policyBad}}, invalidSchedulingStrategyError},
		{public.MarketplaceConfig{Scheduling: &public.Scheduling{Fallback: policyBad}}, invalidSchedulingFallbackError},
		{public.MarketplaceConfig{Verification: &public.Verification{Mode: policyBad}}, invalidVerification},
		{public.MarketplaceConfig{Verification: quorum, Scheduling: &public.Scheduling{MaxConcurrentAssignments: policyOne}}, insufficientSchedulingCapacityError},
		{public.MarketplaceConfig{Verification: quorum, Scheduling: &public.Scheduling{MaxConcurrentMiners: policyOne}}, insufficientSchedulingCapacityError},
		{public.MarketplaceConfig{Pools: map[string]public.MinerPool{policyBad: {}}}, invalidPoolNameError},
		{public.MarketplaceConfig{Pools: map[string]public.MinerPool{policyOperator: {MinimumCompletedJobs: policyNegative}}}, poolKey},
		{public.MarketplaceConfig{Rewards: &public.RewardConfig{MaximumCommission: invalidPercent}}, invalidCommission},
		{public.MarketplaceConfig{Rewards: &public.RewardConfig{PerTask: policyBad}}, taskReward},
	} {
		require.ErrorContains(t, validateMarket(&tc.market), tc.reason)
	}
	for _, v := range []*public.Verification{single, quorum} {
		require.NoError(t, validateMarket(&public.MarketplaceConfig{Verification: v, MinerKeys: map[string]string{policyOperator: policyKey}}))
	}
	for _, v := range []public.Verification{
		{Mode: verificationSingle, RequiredMatches: policyTwo, MaximumMiners: policyTwo},
		{Mode: verificationQuorum, RequiredMatches: policyOne, MaximumMiners: policyTwo},
		{RequiredMatches: policyTwo, MaximumMiners: policyOne},
		{RequiredMatches: policyTwo, MaximumMiners: maxReplicas + policyOne},
	} {
		require.ErrorContains(t, validateVerification(&v), invalidVerification)
	}
}

func TestMinerPoolsAndTaskOverridesValidateEveryLimit(t *testing.T) {
	const minimumCPU = "minimumCPU"
	const minimumMemory = "minimumMemory"
	const timeoutKey = "mining.timeout"
	const rewardKey = "mining.reward"
	const countKey = "count"
	const task = true
	rep := policyNegative
	market := &public.MarketplaceConfig{Visibility: visibilityPublic, MinerKeys: map[string]string{policyOperator: policyKey}}
	for _, tc := range []struct {
		pool   public.MinerPool
		reason string
	}{
		{public.MinerPool{Visibility: policyBad}, invalidVisibilityError},
		{public.MinerPool{Visibility: visibilityPrivate}, exposedPrivatePoolError},
		{public.MinerPool{MinimumCompletedJobs: policyNegative}, negativeCompletedJobsError},
		{public.MinerPool{MinReputation: &rep}, invalidReputationError},
		{public.MinerPool{MinimumCPU: policyBad}, minimumCPU},
		{public.MinerPool{MinimumMemory: policyBad}, minimumMemory},
		{public.MinerPool{AllowedMiners: []string{policyOperator, strings.ToUpper(policyOperator)}}, invalidMinerNamesError},
	} {
		require.ErrorContains(t, validatePool(market, tc.pool), tc.reason)
	}
	require.NoError(t, validatePool(market, public.MinerPool{AllowedMiners: []string{policyOperator}}))
	for _, tc := range []struct {
		rule   public.Mining
		reason string
	}{
		{public.Mining{Placement: policyBad}, invalidMiningPlacementError},
		{public.Mining{Verification: policyBad}, invalidVerification},
		{public.Mining{Pool: policyOther}, fmt.Sprintf(undefinedMiningPoolErrorFormat, policyOther)},
		{public.Mining{Miners: []string{policyOther}}, policyOther},
		{public.Mining{MinReputation: &rep}, invalidReputationError},
		{public.Mining{Timeout: policyBad}, timeoutKey},
		{public.Mining{Reward: policyBad}, rewardKey},
		{public.Mining{Shards: &public.Shards{}}, invalidShardCountError},
		{public.Mining{Scripts: map[string]public.Mining{sourceScript: {}}}, nestedMiningRuleError},
	} {
		require.ErrorContains(t, validateMiningRule(market, &tc.rule, task), tc.reason)
		parent := &public.Mining{Stages: map[string]public.Mining{sourceStage: tc.rule}}
		err := validateMiningRule(market, parent, !task)
		require.ErrorContains(t, err, sourceStage)
		require.ErrorContains(t, err, tc.reason)
	}
	var count int
	set := positiveMiningCount(&count)
	require.NoError(t, set(policyTwo, countKey))
	for _, bad := range []any{policyBad, true, policyNegative, 0} {
		require.ErrorContains(t, set(bad, countKey), fmt.Sprintf(invalidMiningCount, countKey))
		require.Equal(t, policyTwo, count)
	}
}

func TestMiningBudgetDistinguishesReadOnlyAndPayingMarkets(t *testing.T) {
	const active = true
	require.NoError(t, validateTaskReward(nil, policyFee))
	market := &public.MarketplaceConfig{Rewards: &public.RewardConfig{}}
	require.NoError(t, validateTaskReward(market, policyFee))
	market.Rewards.MaximumPerRun = policyFee
	require.ErrorContains(t, validateTaskReward(market, policyBudget), invalidBudget)
	require.NoError(t, validateTaskReward(market, policyFee))
	market.Enabled = active
	require.ErrorContains(t, validateTaskReward(market, policyFee), invalidBudget)
	require.NoError(t, validateTaskReward(market, policyZero))
	for _, gas := range []string{"", policyZero, policyBad} {
		require.ErrorContains(t, validateSonicGasBudget(gas, active), invalidSonicGasBudgetError)
	}
	require.NoError(t, validateSonicGasBudget(policyFee, active))
}

func TestMinerConfigurationRejectsInvalidRepositoryAndIdentity(t *testing.T) {
	const payout = "payoutWallet"
	const duration = "maxTryDuration"
	const projectKey = "projectKey"
	const artifacts = "artifactsRepository"
	for _, tc := range []struct {
		miner  public.MinerConfig
		reason string
	}{
		{public.MinerConfig{Name: policyBad}, invalidMinerNameError},
		{public.MinerConfig{SignerEnv: policyBad}, invalidMinerEnvironmentError},
		{public.MinerConfig{IdentityKeyEnv: policyBad}, invalidMinerEnvironmentError},
		{public.MinerConfig{PayoutWallet: policyBad}, payout},
		{public.MinerConfig{MaxTryDuration: policyBad}, duration},
		{public.MinerConfig{Economics: &public.MinerEconomics{MinimumRewardPerHour: policyFee}}, invalidRewardRateError},
	} {
		require.ErrorContains(t, validateMiner(&tc.miner), tc.reason)
	}
	for _, tc := range []struct {
		repo   public.MinerRepository
		reason string
	}{
		{public.MinerRepository{URL: policyURL, ProjectKey: policyBad}, projectKey},
		{public.MinerRepository{URL: policyURL, MaxTryDuration: policyBad}, duration},
		{public.MinerRepository{URL: policyURL, ArtifactsRepository: policyBad}, artifacts},
	} {
		require.ErrorContains(t, validateRepositoryRule(tc.repo), tc.reason)
	}
	require.NoError(t, validateRepositoryRule(public.MinerRepository{URL: policyURL, MinimumReward: policyFee, ProjectKey: policyKey}))
}
