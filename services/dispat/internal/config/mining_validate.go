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

const (
	maxReputation        = 100
	maxReplicas          = 3
	commissionFloor      = 35
	commissionCeiling    = 100
	visibilityPrivate    = "private"
	visibilityPublic     = "public"
	verificationSingle   = "single"
	verificationQuorum   = "quorum"
	marketLabel          = "execution.decentralized"
	invalidMiningCount   = "%s must be a positive whole number"
	invalidMinerKey      = "%s must be a canonical base64url Ed25519 public key"
	invalidMarketAddress = "%s requires a nonzero 20-byte Ethereum address"
	invalidCommission    = "execution.decentralized.rewards.maximumCommission must be between 35% and 100%"
	invalidVerification  = "verification requires single with one miner or quorum with two or three matching miners and at most three miners"
	invalidBudget        = "paid work requires Sonic and a maximumPerRun budget covering the gross reward"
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
	if signer == "" {
		signer = c.SignerEnv
	}
	if c.ChainID == 0 || !envname.IsValid(c.RPCEnv) || (active || signer != "") && !envname.IsValid(signer) || c.SignerEnv != "" && !envname.IsValid(c.SignerEnv) {
		return errors.New("Sonic requires a positive chainId and valid RPC and signer environment variable names")
	}
	if err := validateMiningAddress("sonic.marketplace", c.Marketplace); err != nil {
		return err
	}
	if !active && gas == "" {
		return nil
	}
	amount, err := public.ParseSonicAmount(gas)
	if err != nil || amount.Sign() <= 0 {
		return errors.New("Sonic requires a positive gas budget in S")
	}
	return nil
}

func validateReputation(value *int) error {
	if value != nil && (*value < 0 || *value > maxReputation) {
		return errors.New("reputation must be between 0 and 100")
	}
	return nil
}

func validateVisibility(value string) error {
	if value != "" && value != visibilityPrivate && value != visibilityPublic {
		return errors.New("visibility must be private or public")
	}
	return nil
}

func validateOperatorList(market *public.MarketplaceConfig, names []string) error {
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		folded := strings.ToLower(name)
		if !isExecutionNodeName(name) || seen[folded] {
			return errors.New("miner names must be distinct execution node names")
		}
		if market != nil && market.MinerKeys[name] == "" {
			return fmt.Errorf("miner %q requires a matching entry in execution.decentralized.minerKeys", name)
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
		return errors.New("private pool assignments cannot be exposed in a public Git project")
	}
	if err := validateReputation(pool.MinReputation); err != nil {
		return err
	}
	if pool.MinimumCompletedJobs < 0 {
		return errors.New("minimumCompletedJobs cannot be negative")
	}
	if pool.MinimumCPU != "" {
		if _, err := public.ParseCPUPercent(pool.MinimumCPU); err != nil {
			return fmt.Errorf("minimumCPU: %w", err)
		}
	}
	if pool.MinimumMemory != "" {
		if _, err := public.ParseBytes(pool.MinimumMemory); err != nil {
			return fmt.Errorf("minimumMemory: %w", err)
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
	if err := validateVisibility(c.ResultVisibility); err != nil {
		return err
	}
	if c.ResultRepository != "" {
		if err := mining.ValidateURL(c.ResultRepository); err != nil {
			return fmt.Errorf("resultRepository: %w", err)
		}
	}
	if c.Visibility == visibilityPublic && (c.ResultVisibility == visibilityPrivate || c.ResultRepository != "" && c.ResultVisibility != visibilityPublic) {
		return errors.New("public assignments cannot expose a private or unverified result repository")
	}
	if c.ResultVisibility == visibilityPublic && c.Visibility != visibilityPublic {
		return errors.New("private or unverified inputs cannot use a public result repository")
	}
	for _, name := range sortedKeys(c.Repositories) {
		repo := c.Repositories[name]
		if err := mining.ValidateURL(repo.URL); err != nil {
			return fmt.Errorf("decentralized.repositories[%q]: %w", name, err)
		}
		if err := validateMarket(&public.MarketplaceConfig{Visibility: repo.Visibility, ResultVisibility: repo.ResultVisibility, ResultRepository: repo.ResultRepository}); err != nil {
			return fmt.Errorf("decentralized.repositories[%q]: %w", name, err)
		}
	}
	if c.IdentityKeyEnv != "" && !envname.IsValid(c.IdentityKeyEnv) {
		return errors.New("identityKeyEnv must name an environment variable")
	}
	keys := make(map[string]bool, len(c.MinerKeys))
	for _, name := range sortedKeys(c.MinerKeys) {
		key := c.MinerKeys[name]
		if !isExecutionNodeName(name) || keys[key] {
			return errors.New("minerKeys requires distinct identities under valid miner names")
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
			return errors.New("scheduling.strategy must be balanced")
		}
		if s.Fallback != "" && s.Fallback != "local" && s.Fallback != "fail" {
			return errors.New("scheduling.fallback must be local or fail")
		}
	}
	if err := validateVerification(c.Verification); err != nil {
		return err
	}
	if c.Scheduling != nil && c.Verification != nil {
		for _, limit := range []int{c.Scheduling.MaxConcurrentAssignments, c.Scheduling.MaxConcurrentMiners} {
			if limit > 0 && limit < c.Verification.MaximumMiners {
				return errors.New("scheduling capacity cannot admit the verification policy")
			}
		}
	}
	for _, name := range sortedKeys(c.Pools) {
		if !isExecutionNodeName(name) {
			return errors.New("invalid execution pool name")
		}
		if err := validatePool(c, c.Pools[name]); err != nil {
			return fmt.Errorf("pools[%q]: %w", name, err)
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
			return fmt.Errorf("rewards.perTask: %w", err)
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
		return errors.New("mining.placement must be local, miner or preferMiner")
	}
	if rule.Verification != "" && rule.Verification != verificationSingle && rule.Verification != verificationQuorum {
		return errors.New(invalidVerification)
	}
	if rule.Pool != "" && market != nil {
		if _, ok := market.Pools[rule.Pool]; !ok {
			return fmt.Errorf("mining.pool %q is undefined", rule.Pool)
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
			return fmt.Errorf("mining.timeout: %w", err)
		}
	}
	if err := validateTaskReward(market, rule.Reward); err != nil {
		return fmt.Errorf("mining.reward: %w", err)
	}
	if rule.Shards != nil && (rule.Shards.Count <= 0 || rule.Shards.Count > mining.MaxShards) {
		return errors.New("mining.shards.count exceeds the permitted range")
	}
	if task && (len(rule.Stages) > 0 || len(rule.Scripts) > 0) {
		return errors.New("nested mining stages or scripts are not supported")
	}
	for _, rules := range []map[string]public.Mining{rule.Stages, rule.Scripts} {
		for _, name := range sortedKeys(rules) {
			variant := rules[name]
			if err := validateMiningRule(market, &variant, true); err != nil {
				return fmt.Errorf("mining[%q]: %w", name, err)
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
		return errors.New("miner.name must be an execution node name")
	}
	for _, name := range []string{c.IdentityKeyEnv, c.SignerEnv} {
		if name != "" && !envname.IsValid(name) {
			return errors.New("miner identity and signer settings must name environment variables")
		}
	}
	if c.PayoutWallet != "" {
		if err := validateMiningAddress("payoutWallet", c.PayoutWallet); err != nil {
			return err
		}
	}
	if c.MaxTryDuration != "" {
		if _, err := public.ParseTaskDuration(c.MaxTryDuration); err != nil {
			return fmt.Errorf("maxTryDuration: %w", err)
		}
	}
	if err := mining.ValidateLimits(c); err != nil {
		return err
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
				return errors.New("minimumRewardPerHour requires S/h units")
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
				return errors.New("miner repository appears more than once")
			}
			seen[repo.URL] = true
			if err := validateRepositoryRule(repo); err != nil {
				return fmt.Errorf("repositories.include[%d]: %w", i, err)
			}
		}
	}
	return nil
}

func validateRepositoryRule(repo public.MinerRepository) error {
	if err := mining.ValidateURL(repo.URL); err != nil {
		return err
	}
	if repo.ResultRepository != "" {
		if err := mining.ValidateURL(repo.ResultRepository); err != nil {
			return fmt.Errorf("resultRepository: %w", err)
		}
	}
	if repo.ProjectKey != "" {
		if err := validateMinerKey("projectKey", repo.ProjectKey); err != nil {
			return err
		}
	}
	if repo.MaxTryDuration != "" {
		if _, err := public.ParseTaskDuration(repo.MaxTryDuration); err != nil {
			return fmt.Errorf("maxTryDuration: %w", err)
		}
	}
	return validateAmounts(repo.MinimumReward)
}

func validateMining(c *File) error {
	market := marketFor(c)
	// Both transports currently own the full inventory. Do not let two
	// independent admission protocols authorize the same task.
	if c.Execution.IsDistributed() && market != nil && market.Enabled && (market.Tasks || market.Releases) {
		return errors.New("cannot combine execution.choreographers with active decentralized task or release mining")
	}
	if err := validateMarket(market); err != nil {
		return fmt.Errorf("%s: %w", marketLabel, err)
	}
	if err := validateMiner(c.Miner); err != nil {
		return fmt.Errorf("miner: %w", err)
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
			return fmt.Errorf("spaces[%q]: %w", name, err)
		}
		if err := validatePackageRules(market, space.Packages); err != nil {
			return fmt.Errorf("spaces[%q]: %w", name, err)
		}
	}
	return nil
}

func validatePackageRules(market *public.MarketplaceConfig, entries map[string]PackageConfig) error {
	for _, name := range sortedKeys(entries) {
		rule := entries[name].Mining
		if err := validateMiningRule(market, rule, false); err != nil {
			return fmt.Errorf("packages[%q]: %w", name, err)
		}
	}
	return nil
}
