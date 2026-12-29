package config

import (
	"errors"
	"fmt"
	"maps"
	"strings"

	public "github.com/yohimik/dispat/pkg/models"
	lib "github.com/yohimik/kit/pkg/config"
)

// sonicConfigFields reads a sonic block: the flat fields of one network, or the named networks and the name of
// the default one. Validation refuses a block that writes both forms.
func sonicConfigFields(dst *public.SonicConfig) fields {
	table := sonicNetworkFields(dst)
	table["network"] = str(&dst.Network)
	table["networks"] = objMap(&dst.Networks, sonicNetworkFields)
	return table
}

// sonicNetworkFields reads one network: the flat block or one entry of networks, which cannot nest further.
func sonicNetworkFields(dst *public.SonicConfig) fields {
	return fields{
		"chainid":     chainID(&dst.ChainID),
		"rpcenv":      str(&dst.RPCEnv),
		"signerenv":   str(&dst.SignerEnv),
		"marketplace": str(&dst.Marketplace),
	}
}
func rewardConfigFields(dst *public.RewardConfig) fields {
	return fields{
		"pertask":           str(&dst.PerTask),
		"maximumperrun":     str(&dst.MaximumPerRun),
		"maximumgasperrun":  str(&dst.MaximumGasPerRun),
		"maximumcommission": str(&dst.MaximumCommission),
	}
}
func miningSourceFields(dst *public.MiningSource) fields {
	return fields{"url": str(&dst.URL), "visibility": str(&dst.Visibility), "artifactsrepository": str(&dst.ArtifactsRepository), "artifactsvisibility": str(&dst.ArtifactsVisibility)}
}
func marketplaceConfigFields(dst *public.MarketplaceConfig) fields {
	sonic, chain := chainSelectors(&dst.Sonic)
	return fields{
		"identitykeyenv":      str(&dst.IdentityKeyEnv),
		"repositories":        objMap(&dst.Repositories, miningSourceFields),
		"artifactsvisibility": str(&dst.ArtifactsVisibility),
		"minerkeys":           strMap(&dst.MinerKeys),
		"artifactsrepository": str(&dst.ArtifactsRepository),
		"enabled":             flag(&dst.Enabled),
		"visibility":          str(&dst.Visibility),
		"releases":            flag(&dst.Releases),
		"openmarket":          flag(&dst.OpenMarket),
		"bonded":              obj(&dst.Bonded, bondedConfigFields),
		"tasks":               flag(&dst.Tasks),
		"participate":         flagPtr(&dst.Participate),
		"minreputation":       numPtr(&dst.MinReputation),
		"scheduling":          obj(&dst.Scheduling, schedulingFields),
		"verification":        obj(&dst.Verification, verificationFields),
		"rewards":             obj(&dst.Rewards, rewardConfigFields),
		"sonic":               sonic,
		"chain":               chain,
		"pools":               objMap(&dst.Pools, minerPoolFields),
	}
}
func minerPoolFields(dst *public.MinerPool) fields {
	return fields{
		"visibility":           str(&dst.Visibility),
		"minreputation":        numPtr(&dst.MinReputation),
		"platforms":            strs(&dst.Platforms),
		"minimumcpu":           str(&dst.MinimumCPU),
		"minimummemory":        str(&dst.MinimumMemory),
		"minimumcompletedjobs": num(&dst.MinimumCompletedJobs),
		"allowedminers":        strs(&dst.AllowedMiners),
	}
}
func schedulingFields(dst *public.Scheduling) fields {
	return fields{
		"strategy":                 str(&dst.Strategy),
		"maxconcurrentminers":      positiveMiningCount(&dst.MaxConcurrentMiners),
		"maxconcurrentassignments": positiveMiningCount(&dst.MaxConcurrentAssignments),
		"fallback":                 str(&dst.Fallback),
	}
}
func verificationFields(dst *public.Verification) fields {
	return fields{
		"mode":            str(&dst.Mode),
		"requiredmatches": positiveMiningCount(&dst.RequiredMatches),
		"maximumminers":   positiveMiningCount(&dst.MaximumMiners),
	}
}
func miningFields(dst *public.Mining) fields {
	return fields{
		"enabled":       flagPtr(&dst.Enabled),
		"placement":     str(&dst.Placement),
		"pool":          str(&dst.Pool),
		"miners":        strs(&dst.Miners),
		"reward":        str(&dst.Reward),
		"timeout":       str(&dst.Timeout),
		"minreputation": numPtr(&dst.MinReputation),
		"verification":  str(&dst.Verification),
		"shards":        obj(&dst.Shards, shardsFields),
		"stages":        objMap(&dst.Stages, miningFields),
		"scripts":       objMap(&dst.Scripts, miningFields),
	}
}
func shardsFields(dst *public.Shards) fields {
	return fields{
		"count": positiveMiningCount(&dst.Count),
	}
}
func minerConfigFields(dst *public.MinerConfig) fields {
	sonic, chain := chainSelectors(&dst.Sonic)
	return fields{
		"name":             str(&dst.Name),
		"identitykeyenv":   str(&dst.IdentityKeyEnv),
		"signerenv":        str(&dst.SignerEnv),
		"payoutwallet":     str(&dst.PayoutWallet),
		"sonic":            sonic,
		"chain":            chain,
		"repositories":     obj(&dst.Repositories, minerRepositoriesFields),
		"concurrency":      positiveMiningCount(&dst.Concurrency),
		"maxtryduration":   str(&dst.MaxTryDuration),
		"resources":        obj(&dst.Resources, minerResourcesFields),
		"isolation":        obj(&dst.Isolation, minerIsolationFields),
		"economics":        obj(&dst.Economics, minerEconomicsFields),
		"juror":            flag(&dst.Juror),
		"juryreexecutions": positiveMiningCount(&dst.JuryReexecutions),
		"sourcemirror":     str(&dst.SourceMirror),
	}
}
func bondedConfigFields(dst *public.BondedConfig) fields {
	return fields{
		"stakemultiple":        num(&dst.StakeMultiple),
		"challengewindow":      str(&dst.ChallengeWindow),
		"challengeprobability": str(&dst.ChallengeProbability),
		"allowshallowpool":     flag(&dst.AllowShallowPool),
	}
}
func minerRepositoriesFields(dst *public.MinerRepositories) fields {
	return fields{
		"allowpublic": flag(&dst.AllowPublic),
		"include":     objList(&dst.Include, minerRepositoryFields),
	}
}
func minerRepositoryFields(dst *public.MinerRepository) fields {
	return fields{"projectkey": str(&dst.ProjectKey),
		"url":                 str(&dst.URL),
		"artifactsrepository": str(&dst.ArtifactsRepository),
		"allowunpaid":         flagPtr(&dst.AllowUnpaid),
		"minimumreward":       str(&dst.MinimumReward),
		"maxtryduration":      str(&dst.MaxTryDuration),
	}
}
func minerResourcesFields(dst *public.MinerResources) fields {
	return fields{
		"cpu":     str(&dst.CPU),
		"memory":  str(&dst.Memory),
		"storage": str(&dst.Storage),
	}
}
func minerIsolationFields(dst *public.MinerIsolation) fields {
	return fields{
		"runtime": str(&dst.Runtime),
		"network": str(&dst.Network),
		"cpu":     str(&dst.CPU),
		"memory":  str(&dst.Memory),
	}
}
func minerEconomicsFields(dst *public.MinerEconomics) fields {
	return fields{
		"standardrewardfrom":       str(&dst.StandardRewardFrom),
		"mediumrewardfrom":         str(&dst.MediumRewardFrom),
		"highrewardfrom":           str(&dst.HighRewardFrom),
		"minimumreward":            str(&dst.MinimumReward),
		"minimumrewardperhour":     str(&dst.MinimumRewardPerHour),
		"maximumgasperattempt":     str(&dst.MaximumGasPerAttempt),
		"minimumprojectreputation": numPtr(&dst.MinimumProjectReputation),
		"allowunpaid":              flag(&dst.AllowUnpaid),
		"allowshallowjurypool":     flag(&dst.AllowShallowJuryPool),
		"maximumbondedreward":      str(&dst.MaximumBondedReward),
		"maximumstakemultiple":     num(&dst.MaximumStakeMultiple),
		"clientexposuremultiple":   num(&dst.ClientExposureMultiple),
	}
}

func chainID(dst *uint64) setter {
	return func(val any, at string) error {
		id, err := weakInt(val, at)
		if err != nil || id <= 0 {
			return fmt.Errorf("%s must be a positive chain id", at)
		}
		*dst = uint64(id)
		return nil
	}
}

func mergeMining(base, over *public.Mining) *public.Mining {
	if over == nil {
		return base
	}
	if base == nil {
		return over
	}
	out := *base
	if over.Enabled != nil {
		out.Enabled = over.Enabled
	}
	if over.Placement != "" {
		out.Placement = over.Placement
	}
	if over.Pool != "" {
		out.Pool = over.Pool
	}
	if over.Miners != nil {
		out.Miners = over.Miners
	}
	if over.Reward != "" {
		out.Reward = over.Reward
	}
	if over.Timeout != "" {
		out.Timeout = over.Timeout
	}
	if over.MinReputation != nil {
		out.MinReputation = over.MinReputation
	}
	if over.Verification != "" {
		out.Verification = over.Verification
	}
	if over.Shards != nil {
		out.Shards = over.Shards
	}
	out.Scripts = mergeTaskRules(base.Scripts, over.Scripts)
	out.Stages = mergeTaskRules(base.Stages, over.Stages)
	return &out
}

func mergeTaskRules(base, over map[string]public.Mining) map[string]public.Mining {
	if len(over) == 0 {
		return base
	}
	result := make(map[string]public.Mining, len(base)+len(over))
	maps.Copy(result, base)
	for name, rule := range over {
		canonical, inherited, ok := public.FoldLookup(base, name)
		if !ok {
			canonical = name
		}
		result[canonical] = *mergeMining(&inherited, &rule)
	}
	return result
}

// ResolveMining applies the named task after the effective package policy.
func ResolveMining(base *public.Mining, name string, stage bool) *public.Mining {
	if base == nil {
		return nil
	}
	overrides := base.Scripts
	if stage {
		overrides = base.Stages
	}
	if _, rule, ok := public.FoldLookup(overrides, name); ok {
		return mergeMining(base, &rule)
	}
	return base
}

// renamedMiningKeyErrorFormat names the key that replaced an unknown one. Builds before the release named the
// artifacts repository's keys after results; their configurations would otherwise be told only of a newer schema.
const renamedMiningKeyErrorFormat = "%w; it is now %s"

var renamedMiningKeys = map[string]string{
	"resultrepository": "artifactsRepository",
	"resultvisibility": "artifactsVisibility",
}

// renamedMiningKey is the new name of the unknown key err reports, or "" when the key was never renamed.
func renamedMiningKey(err error) string {
	var unknown *lib.UnknownKeyError
	if !errors.As(err, &unknown) {
		return ""
	}
	return renamedMiningKeys[strings.ToLower(unknown.Key()[strings.LastIndex(unknown.Key(), keyDelim)+1:])]
}
