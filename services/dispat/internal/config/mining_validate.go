// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package config

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/envname"
	"github.com/yohimik/dispat/services/dispat/internal/mining"
)

// Error messages of the mining and marketplace settings.
const (
	invalidSonicChainError                    = "Sonic requires a positive chainId and valid RPC and signer environment variable names"
	invalidSonicGasBudgetError                = "Sonic requires a positive gas budget in S"
	invalidReputationError                    = "reputation must be between 0 and 100"
	invalidVisibilityError                    = "visibility must be private or public"
	invalidMinerNamesError                    = "miner names must be distinct execution node names"
	missingMinerKeyErrorFormat                = "miner %q requires a matching entry in execution.decentralized.minerKeys"
	exposedPrivatePoolError                   = "private pool assignments cannot be exposed in a public Git project"
	negativeCompletedJobsError                = "minimumCompletedJobs cannot be negative"
	invalidMinimumCPUErrorFormat              = "minimumCPU: %w"
	invalidMinimumMemoryErrorFormat           = "minimumMemory: %w"
	invalidArtifactsRepositoryErrorFormat     = "artifactsRepository: %w"
	exposedArtifactsRepositoryError           = "public assignments cannot expose a private or unverified artifacts repository"
	publicArtifactsRepositoryError            = "private or unverified inputs cannot use a public artifacts repository"
	invalidDecentralizedRepositoryErrorFormat = "decentralized.repositories[%q]: %w"
	invalidIdentityKeyEnvError                = "identityKeyEnv must name an environment variable"
	invalidMinerKeysError                     = "minerKeys requires distinct identities under valid miner names"
	invalidSchedulingStrategyError            = "scheduling.strategy must be balanced"
	invalidSchedulingFallbackError            = "scheduling.fallback must be local or fail"
	insufficientSchedulingCapacityError       = "scheduling capacity cannot admit the verification policy"
	invalidPoolNameError                      = "invalid execution pool name"
	invalidPoolErrorFormat                    = "pools[%q]: %w"
	invalidPerTaskRewardErrorFormat           = "rewards.perTask: %w"
	invalidMiningPlacementError               = "mining.placement must be local, miner or preferMiner"
	undefinedMiningPoolErrorFormat            = "mining.pool %q is undefined"
	invalidMiningTimeoutErrorFormat           = "mining.timeout: %w"
	invalidMiningRewardErrorFormat            = "mining.reward: %w"
	invalidShardCountError                    = "mining.shards.count exceeds the permitted range"
	nestedMiningRuleError                     = "nested mining stages or scripts are not supported"
	invalidNamedMiningRuleErrorFormat         = "mining[%q]: %w"
	invalidMinerNameError                     = "miner.name must be an execution node name"
	invalidMinerEnvironmentError              = "miner identity and signer settings must name environment variables"
	invalidMaxTryDurationErrorFormat          = "maxTryDuration: %w"
	invalidRewardRateError                    = "minimumRewardPerHour requires S/h units"
	duplicateMinerRepositoryError             = "miner repository appears more than once"
	invalidMinerRepositoryErrorFormat         = "repositories.include[%d]: %w"
	choreographyWithMiningError               = "cannot combine execution.choreographers with active decentralized task or release mining"
	bondedVisibilityError                     = "openMarket runs bonded jobs that jurors must re-execute, so it needs public visibility"
	bondedWithoutOpenMarketError              = "bonded settings apply only with openMarket"
	bondedQuorumError                         = "openMarket needs verification.requiredMatches of 2 or 3 and maximumMiners equal to it"
	unpinnedPaidWorkError                     = "paid work runs only on miners pinned in minerKeys with private visibility, or as bonded jobs on the open market (openMarket)"
	unverifiedReleaseMiningError              = "release mining publishes what miners return: set visibility private with minerKeys, or verification quorum with requiredMatches of at least 2"
	labelledMiningErrorFormat                 = "%s: %w"
	invalidMinerErrorFormat                   = "miner: %w"
	invalidSpaceMiningErrorFormat             = "spaces[%q]: %w"
	invalidPackageMiningErrorFormat           = "packages[%q]: %w"
)

const (
	maxReputation      = 100
	maxReplicas        = 3
	commissionFloor    = 35
	commissionCeiling  = 100
	visibilityPrivate  = "private"
	visibilityPublic   = "public"
	verificationSingle = "single"
	verificationQuorum = "quorum"
	// A published artefact needs at least two independent matching results unless every miner is pinned.
	minimumReleaseMatches = 2
	marketLabel           = "execution.decentralized"
	invalidMiningCount    = "%s must be a positive whole number"
	invalidMinerKey       = "%s must be a canonical base64url Ed25519 public key"
	invalidMarketAddress  = "%s requires a nonzero 20-byte Ethereum address"
	invalidCommission     = "execution.decentralized.rewards.maximumCommission must be between 35% and 100%"
	invalidVerification   = "verification requires single with one miner or quorum with two or three matching miners and at most three miners"
	invalidBudget         = "paid work requires Sonic and a maximumPerRun budget covering the gross reward"
)

var walletAddress = regexp.MustCompile(`^0x[0-9a-fA-F]{40}$`)

func positiveMiningCount(dst *int) setter {
	return func(value any, at string) error {
		n, err := weakInt(value, at)
		if _, boolean := value.(bool); err != nil || boolean || n <= 0 {
			return fmt.Errorf(invalidMiningCount, at)
		}
		*dst = n
		return nil
	}
}

func validateMinerKey(at, value string) error {
	key, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || len(key) != ed25519.PublicKeySize || base64.RawURLEncoding.EncodeToString(key) != value {
		return fmt.Errorf(invalidMinerKey, at)
	}
	return nil
}

func validateMiningAddress(at, value string) error {
	if !walletAddress.MatchString(value) || strings.Trim(value[2:], "0") == "" {
		return fmt.Errorf(invalidMarketAddress, at)
	}
	return nil
}

func validateSonicConfig(c *public.SonicConfig, signer, gas string, active bool) error {
	if c == nil {
		return nil
	}
	if err := validateSonicNetworks(c, signer, active); err != nil {
		return err
	}
	return validateSonicGasBudget(gas, active)
}

// validateSonicNetworks validates the flat block, or every entry of the named form exactly as a flat block.
func validateSonicNetworks(c *public.SonicConfig, signer string, active bool) error {
	if !c.IsNamed() {
		return validateSonicNetwork(*c, signer, active)
	}
	if err := validateSonicForm(c, signer); err != nil {
		return err
	}
	for _, name := range sortedKeys(c.Networks) {
		if err := validateSonicNetwork(c.Networks[name], "", active); err != nil {
			return fmt.Errorf(invalidSonicNetworkErrorFormat, name, err)
		}
	}
	return nil
}

func validateSonicNetwork(c public.SonicConfig, signer string, active bool) error {
	if signer == "" {
		signer = c.SignerEnv
	}
	if c.ChainID == 0 || !envname.IsValid(c.RPCEnv) || (active || signer != "") && !envname.IsValid(signer) || c.SignerEnv != "" && !envname.IsValid(c.SignerEnv) {
		return errors.New(invalidSonicChainError)
	}
	return validateMiningAddress("sonic.marketplace", c.Marketplace)
}

func validateSonicGasBudget(gas string, active bool) error {
	if !active && gas == "" {
		return nil
	}
	amount, err := public.ParseSonicAmount(gas)
	if err != nil || amount.Sign() <= 0 {
		return errors.New(invalidSonicGasBudgetError)
	}
	return nil
}

func validateReputation(value *int) error {
	if value != nil && (*value < 0 || *value > maxReputation) {
		return errors.New(invalidReputationError)
	}
	return nil
}

func validateVisibility(value string) error {
	if value != "" && value != visibilityPrivate && value != visibilityPublic {
		return errors.New(invalidVisibilityError)
	}
	return nil
}

func validateOperatorList(market *public.MarketplaceConfig, names []string) error {
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		folded := strings.ToLower(name)
		if !isExecutionNodeName(name) || seen[folded] {
			return errors.New(invalidMinerNamesError)
		}
		if market != nil && market.MinerKeys[name] == "" {
			return fmt.Errorf(missingMinerKeyErrorFormat, name)
		}
		seen[folded] = true
	}
	return nil
}

func validatePool(market *public.MarketplaceConfig, pool public.MinerPool) error {
	if err := validateVisibility(pool.Visibility); err != nil {
		return err
	}
	if market.Visibility == visibilityPublic && pool.Visibility == visibilityPrivate {
		return errors.New(exposedPrivatePoolError)
	}
	if err := validateReputation(pool.MinReputation); err != nil {
		return err
	}
	if pool.MinimumCompletedJobs < 0 {
		return errors.New(negativeCompletedJobsError)
	}
	if pool.MinimumCPU != "" {
		if _, err := public.ParseCPUPercent(pool.MinimumCPU); err != nil {
			return fmt.Errorf(invalidMinimumCPUErrorFormat, err)
		}
	}
	if pool.MinimumMemory != "" {
		if _, err := public.ParseBytes(pool.MinimumMemory); err != nil {
			return fmt.Errorf(invalidMinimumMemoryErrorFormat, err)
		}
	}
	if err := validateBuildPlatforms("platforms", pool.Platforms); err != nil {
		return err
	}
	return validateOperatorList(market, pool.AllowedMiners)
}

func validateVerification(v *public.Verification) error {
	if v == nil {
		return nil
	}
	matches, maxMiners := v.RequiredMatches, v.MaximumMiners
	switch v.Mode {
	case verificationSingle:
		if matches > 1 || maxMiners > 1 {
			return errors.New(invalidVerification)
		}
	case verificationQuorum:
		if matches == 1 || maxMiners == 1 {
			return errors.New(invalidVerification)
		}
	case "":
	default:
		return errors.New(invalidVerification)
	}
	if matches < 1 || maxMiners > maxReplicas || matches > maxMiners || matches == 1 && maxMiners > 1 {
		return errors.New(invalidVerification)
	}
	return nil
}

func marketFor(c *File) *public.MarketplaceConfig {
	if c.Execution == nil {
		return nil
	}
	return c.Execution.Decentralized
}

func validateMarket(c *public.MarketplaceConfig) error {
	if c == nil {
		return nil
	}
	if err := validateVisibility(c.Visibility); err != nil {
		return err
	}
	if err := validateVisibility(c.ArtifactsVisibility); err != nil {
		return err
	}
	if c.ArtifactsRepository != "" {
		if err := mining.ValidateURL(c.ArtifactsRepository); err != nil {
			return fmt.Errorf(invalidArtifactsRepositoryErrorFormat, err)
		}
	}
	if c.Visibility == visibilityPublic && (c.ArtifactsVisibility == visibilityPrivate || c.ArtifactsRepository != "" && c.ArtifactsVisibility != visibilityPublic) {
		return errors.New(exposedArtifactsRepositoryError)
	}
	if c.ArtifactsVisibility == visibilityPublic && c.Visibility != visibilityPublic {
		return errors.New(publicArtifactsRepositoryError)
	}
	for _, name := range sortedKeys(c.Repositories) {
		repo := c.Repositories[name]
		if err := mining.ValidateURL(repo.URL); err != nil {
			return fmt.Errorf(invalidDecentralizedRepositoryErrorFormat, name, err)
		}
		if err := validateMarket(&public.MarketplaceConfig{Visibility: repo.Visibility, ArtifactsVisibility: repo.ArtifactsVisibility, ArtifactsRepository: repo.ArtifactsRepository}); err != nil {
			return fmt.Errorf(invalidDecentralizedRepositoryErrorFormat, name, err)
		}
	}
	if c.IdentityKeyEnv != "" && !envname.IsValid(c.IdentityKeyEnv) {
		return errors.New(invalidIdentityKeyEnvError)
	}
	keys := make(map[string]bool, len(c.MinerKeys))
	for _, name := range sortedKeys(c.MinerKeys) {
		key := c.MinerKeys[name]
		if !isExecutionNodeName(name) || keys[key] {
			return errors.New(invalidMinerKeysError)
		}
		if err := validateMinerKey("minerKeys", key); err != nil {
			return err
		}
		keys[key] = true
	}
	if err := validateReputation(c.MinReputation); err != nil {
		return err
	}
	if s := c.Scheduling; s != nil {
		if s.Strategy != "" && s.Strategy != "balanced" {
			return errors.New(invalidSchedulingStrategyError)
		}
		if s.Fallback != "" && s.Fallback != "local" && s.Fallback != "fail" {
			return errors.New(invalidSchedulingFallbackError)
		}
	}
	if err := validateVerification(c.Verification); err != nil {
		return err
	}
	if c.Scheduling != nil && c.Verification != nil {
		for _, limit := range []int{c.Scheduling.MaxConcurrentAssignments, c.Scheduling.MaxConcurrentMiners} {
			if limit > 0 && limit < c.Verification.MaximumMiners {
				return errors.New(insufficientSchedulingCapacityError)
			}
		}
	}
	for _, name := range sortedKeys(c.Pools) {
		if !isExecutionNodeName(name) {
			return errors.New(invalidPoolNameError)
		}
		if err := validatePool(c, c.Pools[name]); err != nil {
			return fmt.Errorf(invalidPoolErrorFormat, name, err)
		}
	}
	var gas string
	if rewards := c.Rewards; rewards != nil {
		gas = rewards.MaximumGasPerRun
		if rewards.MaximumCommission != "" {
			raw, ok := strings.CutSuffix(rewards.MaximumCommission, "%")
			percent, err := strconv.ParseUint(raw, 10, 8)
			if !ok || err != nil || percent < commissionFloor || percent > commissionCeiling {
				return errors.New(invalidCommission)
			}
		}
		if err := validateAmounts(gas, rewards.MaximumPerRun); err != nil {
			return err
		}
		if err := validateTaskReward(c, rewards.PerTask); err != nil {
			return fmt.Errorf(invalidPerTaskRewardErrorFormat, err)
		}
	}
	return validateSonicConfig(c.Sonic, "", gas, c.Enabled)
}

func validateAmounts(values ...string) error {
	for _, value := range values {
		if value != "" {
			if _, err := public.ParseSonicAmount(value); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateTaskReward(c *public.MarketplaceConfig, value string) error {
	if value == "" {
		return nil
	}
	reward, err := public.ParseSonicAmount(value)
	if err != nil {
		return err
	}
	if reward.Sign() == 0 {
		return nil
	}
	if _, _, err = mining.SplitReward(reward, 1); err != nil {
		return err
	}
	// An imported repository has no spending authority. Disabled markets
	// permit a read-only estimate without a wallet.
	if c == nil || !c.Enabled && c.Rewards != nil && c.Rewards.MaximumPerRun == "" {
		return nil
	}
	if c.Enabled && c.Sonic == nil || c.Rewards == nil {
		return errors.New(invalidBudget)
	}
	budget, err := public.ParseSonicAmount(c.Rewards.MaximumPerRun)
	if err != nil || budget.Cmp(reward) < 0 {
		return errors.New(invalidBudget)
	}
	return nil
}

func validateMiningRule(market *public.MarketplaceConfig, rule *public.Mining, task bool) error {
	if rule == nil {
		return nil
	}
	if rule.Placement != "" && rule.Placement != "miner" && rule.Placement != "preferMiner" && rule.Placement != "local" {
		return errors.New(invalidMiningPlacementError)
	}
	if rule.Verification != "" && rule.Verification != verificationSingle && rule.Verification != verificationQuorum {
		return errors.New(invalidVerification)
	}
	if rule.Pool != "" && market != nil {
		if _, ok := market.Pools[rule.Pool]; !ok {
			return fmt.Errorf(undefinedMiningPoolErrorFormat, rule.Pool)
		}
	}
	if err := validateOperatorList(market, rule.Miners); err != nil {
		return err
	}
	if err := validateReputation(rule.MinReputation); err != nil {
		return err
	}
	if rule.Timeout != "" {
		if _, err := public.ParseTaskDuration(rule.Timeout); err != nil {
			return fmt.Errorf(invalidMiningTimeoutErrorFormat, err)
		}
	}
	if err := validateTaskReward(market, rule.Reward); err != nil {
		return fmt.Errorf(invalidMiningRewardErrorFormat, err)
	}
	if rule.Shards != nil && (rule.Shards.Count <= 0 || rule.Shards.Count > mining.MaxShards) {
		return errors.New(invalidShardCountError)
	}
	if task && (len(rule.Stages) > 0 || len(rule.Scripts) > 0) {
		return errors.New(nestedMiningRuleError)
	}
	for _, rules := range []map[string]public.Mining{rule.Stages, rule.Scripts} {
		for _, name := range sortedKeys(rules) {
			variant := rules[name]
			if err := validateMiningRule(market, &variant, true); err != nil {
				return fmt.Errorf(invalidNamedMiningRuleErrorFormat, name, err)
			}
		}
	}
	return nil
}

func validateMiner(c *public.MinerConfig) error {
	if c == nil {
		return nil
	}
	if c.Name != "" && !isExecutionNodeName(c.Name) {
		return errors.New(invalidMinerNameError)
	}
	for _, name := range []string{c.IdentityKeyEnv, c.SignerEnv} {
		if name != "" && !envname.IsValid(name) {
			return errors.New(invalidMinerEnvironmentError)
		}
	}
	if c.PayoutWallet != "" {
		if err := validateMiningAddress("payoutWallet", c.PayoutWallet); err != nil {
			return err
		}
	}
	if c.MaxTryDuration != "" {
		if _, err := public.ParseTaskDuration(c.MaxTryDuration); err != nil {
			return fmt.Errorf(invalidMaxTryDurationErrorFormat, err)
		}
	}
	if err := mining.ValidateLimits(c); err != nil {
		return err
	}
	if c.SourceMirror != "" {
		if err := mining.ValidateSourceMirror(c.SourceMirror); err != nil {
			return err
		}
	}
	var gas string
	if e := c.Economics; e != nil {
		gas = e.MaximumGasPerAttempt
		if err := validateReputation(e.MinimumProjectReputation); err != nil {
			return err
		}
		if err := validateAmounts(e.MinimumReward, gas); err != nil {
			return err
		}
		if e.MinimumRewardPerHour != "" {
			hourly, ok := strings.CutSuffix(e.MinimumRewardPerHour, "/h")
			if _, err := public.ParseSonicAmount(hourly); err != nil || !ok {
				return errors.New(invalidRewardRateError)
			}
		}
	}
	if err := validateSonicConfig(c.Sonic, c.SignerEnv, gas, c.Repositories != nil); err != nil {
		return err
	}
	if repos := c.Repositories; repos != nil {
		seen := make(map[string]bool, len(repos.Include))
		for i, repo := range repos.Include {
			if seen[repo.URL] {
				return errors.New(duplicateMinerRepositoryError)
			}
			seen[repo.URL] = true
			if err := validateRepositoryRule(repo); err != nil {
				return fmt.Errorf(invalidMinerRepositoryErrorFormat, i, err)
			}
		}
	}
	return nil
}

func validateRepositoryRule(repo public.MinerRepository) error {
	if err := mining.ValidateURL(repo.URL); err != nil {
		return err
	}
	if repo.ArtifactsRepository != "" {
		if err := mining.ValidateURL(repo.ArtifactsRepository); err != nil {
			return fmt.Errorf(invalidArtifactsRepositoryErrorFormat, err)
		}
	}
	if repo.ProjectKey != "" {
		if err := validateMinerKey("projectKey", repo.ProjectKey); err != nil {
			return err
		}
	}
	if repo.MaxTryDuration != "" {
		if _, err := public.ParseTaskDuration(repo.MaxTryDuration); err != nil {
			return fmt.Errorf(invalidMaxTryDurationErrorFormat, err)
		}
	}
	return validateAmounts(repo.MinimumReward)
}

// validateReleaseMining keeps a single anonymous miner's outputs out of a
// publication: release stages run on pinned miners or under a quorum.
func validateReleaseMining(c *public.MarketplaceConfig) error {
	if c == nil || !c.Enabled || !c.Releases {
		return nil
	}
	if c.Visibility == visibilityPrivate && len(c.MinerKeys) > 0 {
		return nil
	}
	if c.Verification != nil && c.Verification.RequiredMatches >= minimumReleaseMatches {
		return nil
	}
	return errors.New(unverifiedReleaseMiningError)
}

// validateTrustMode keeps paid work on pinned miners. A disclosed quorum is
// paid whatever it delivered, so unpinned paid miners need the bonded mode.
func validateTrustMode(c *public.MarketplaceConfig) error {
	if c == nil {
		return nil
	}
	if c.Bonded != nil && !c.OpenMarket {
		return errors.New(bondedWithoutOpenMarketError)
	}
	if c.OpenMarket {
		if err := mining.CheckBondedMode(); err != nil {
			return err
		}
		if c.Visibility != visibilityPublic {
			return errors.New(bondedVisibilityError)
		}
		if v := c.Verification; v == nil || v.RequiredMatches < 2 || v.MaximumMiners != v.RequiredMatches {
			return errors.New(bondedQuorumError)
		}
		bonded, err := mining.ParseBonded(c.Bonded)
		if err != nil {
			return err
		}
		return mining.CheckTrioStake(c.Verification.RequiredMatches, bonded.StakeMultiple)
	}
	if !c.Enabled || c.Visibility != visibilityPublic || c.Rewards == nil || c.Rewards.PerTask == "" {
		return nil
	}
	if amount, err := public.ParseSonicAmount(c.Rewards.PerTask); err != nil || amount.Sign() == 0 {
		return nil
	}
	return errors.New(unpinnedPaidWorkError)
}

func validateMining(c *File) error {
	market := marketFor(c)
	// Both transports currently own the full inventory. Do not let two
	// independent admission protocols authorize the same task.
	if c.Execution.IsDistributed() && market != nil && market.Enabled && (market.Tasks || market.Releases) {
		return errors.New(choreographyWithMiningError)
	}
	if err := validateMarket(market); err != nil {
		return fmt.Errorf(labelledMiningErrorFormat, marketLabel, err)
	}
	if err := validateReleaseMining(market); err != nil {
		return fmt.Errorf(labelledMiningErrorFormat, marketLabel, err)
	}
	if err := validateTrustMode(market); err != nil {
		return fmt.Errorf(labelledMiningErrorFormat, marketLabel, err)
	}
	if err := validateMiner(c.Miner); err != nil {
		return fmt.Errorf(invalidMinerErrorFormat, err)
	}
	if err := validateMiningRule(market, c.Mining, false); err != nil {
		return err
	}
	if err := validatePackageRules(market, c.Packages); err != nil {
		return err
	}
	for _, name := range sortedKeys(c.Spaces) {
		space := c.Spaces[name]
		if err := validateMiningRule(market, space.Mining, false); err != nil {
			return fmt.Errorf(invalidSpaceMiningErrorFormat, name, err)
		}
		if err := validatePackageRules(market, space.Packages); err != nil {
			return fmt.Errorf(invalidSpaceMiningErrorFormat, name, err)
		}
	}
	return nil
}

func validatePackageRules(market *public.MarketplaceConfig, entries map[string]PackageConfig) error {
	for _, name := range sortedKeys(entries) {
		rule := entries[name].Mining
		if err := validateMiningRule(market, rule, false); err != nil {
			return fmt.Errorf(invalidPackageMiningErrorFormat, name, err)
		}
	}
	return nil
}
