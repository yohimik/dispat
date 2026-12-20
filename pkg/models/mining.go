package models

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"
)

const (
	sonicDecimals      = 18
	invalidSonicAmount = "expected a nonnegative amount in S with at most 18 fractional digits"
	invalidDuration    = "expected a positive duration of whole hours, minutes and seconds such as 90s, 5m or 1h30m, got %q"
)

var sonicAmountPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]{1,18})? S$`)

// durationPattern admits only the units the configuration documents, each
// with a whole unsigned number: Go's own grammar also takes signs,
// fractions and sub-second units, which a stated timeout never needs.
var durationPattern = regexp.MustCompile(`^(?:[0-9]+[hms])+$`)

func ParseSonicAmount(amount string) (*big.Int, error) {
	if len(amount) > 82 || !sonicAmountPattern.MatchString(amount) {
		return nil, fmt.Errorf(invalidSonicAmount)
	}
	whole, part, _ := strings.Cut(strings.TrimSuffix(amount, " S"), ".")
	value, ok := new(big.Int).SetString(whole+part+strings.Repeat("0", sonicDecimals-len(part)), 10)
	if !ok || value.BitLen() > 256 {
		return nil, fmt.Errorf(invalidSonicAmount)
	}
	return value, nil
}

// IsZeroDuration reports a duration written in the documented grammar whose
// every component is zero, such as 0s, which a setting treats like a number 0.
func IsZeroDuration(value string) bool {
	return durationPattern.MatchString(value) && strings.Trim(value, "0hms") == ""
}

// ParseTaskDuration reads a positive duration such as 90s, 5m or 1h30m. It
// sets no ceiling of its own: each setting bounds its value where it is read.
func ParseTaskDuration(value string) (time.Duration, error) {
	if !durationPattern.MatchString(value) {
		return 0, fmt.Errorf(invalidDuration, value)
	}
	duration, err := time.ParseDuration(value)
	if err != nil || duration <= 0 || duration%time.Second != 0 {
		return 0, fmt.Errorf(invalidDuration, value)
	}
	return duration, nil
}

// SonicConfig is one Sonic network, written flat, or a set of named networks, written as Networks with Network
// naming the entry used by default. The loader replaces the named form with the selected entry, so the rest of
// dispat only ever reads the flat fields.
type SonicConfig struct {
	ChainID     uint64 `json:"chainId,omitempty"`
	RPCEnv      string `json:"rpcEnv,omitempty"`
	SignerEnv   string `json:"signerEnv,omitempty"`
	Marketplace string `json:"marketplace,omitempty"`
	// Network names the entry of Networks a command uses unless its --network flag selects another.
	Network string `json:"network,omitempty"`
	// Networks are the named networks, each stating every flat field. The names are local labels: they never
	// enter what is signed or sent.
	Networks map[string]SonicConfig `json:"networks,omitempty"`
}

// IsNamed reports the named form: a network name or a networks map instead of the flat fields.
func (c SonicConfig) IsNamed() bool { return c.Network != "" || len(c.Networks) > 0 }

// IsFlatFormWritten reports whether any field of the flat form is written.
func (c SonicConfig) IsFlatFormWritten() bool {
	return c.ChainID != 0 || c.RPCEnv != "" || c.SignerEnv != "" || c.Marketplace != ""
}

// SonicNetworkSelection is the network one sonic block resolved to for one invocation.
type SonicNetworkSelection struct {
	// Block is where the block is written: execution.decentralized.sonic or miner.sonic.
	Block string
	// Name is the selected entry of a named block; empty for the flat form.
	Name string
	// ConfiguredName is the block's own network, which the --network flag replaced when IsOverridden.
	ConfiguredName string
	IsOverridden   bool
	ChainID        uint64
	Marketplace    string
}

// IsNamed reports a block written in the named form.
func (s SonicNetworkSelection) IsNamed() bool { return s.Name != "" }

type RewardConfig struct {
	PerTask           string `json:"perTask,omitempty"`
	MaximumPerRun     string `json:"maximumPerRun,omitempty"`
	MaximumGasPerRun  string `json:"maximumGasPerRun,omitempty"`
	MaximumCommission string `json:"maximumCommission,omitempty"`
}

// MiningSource pins the repository authorized by the first node, including
// the result destination. Linked packages cannot override this mapping.
type MiningSource struct {
	URL                 string `json:"url"`
	Visibility          string `json:"visibility,omitempty"`
	ArtifactsRepository string `json:"artifactsRepository,omitempty"`
	ArtifactsVisibility string `json:"artifactsVisibility,omitempty"`
}
type MarketplaceConfig struct {
	Repositories        map[string]MiningSource `json:"repositories,omitempty"`
	IdentityKeyEnv      string                  `json:"identityKeyEnv,omitempty"`
	ArtifactsVisibility string                  `json:"artifactsVisibility,omitempty"`
	MinerKeys           map[string]string       `json:"minerKeys,omitempty"`
	ArtifactsRepository string                  `json:"artifactsRepository,omitempty"`
	Enabled             bool                    `json:"enabled,omitempty"`
	Visibility          string                  `json:"visibility,omitempty"`
	Releases            bool                    `json:"releases,omitempty"`
	// OpenMarket admits paid work to miners the project has not pinned, as bonded jobs: miners lock stake, a
	// challenge window follows each payout and a staked jury rules on disputes. It needs public visibility.
	OpenMarket    bool                 `json:"openMarket,omitempty"`
	Bonded        *BondedConfig        `json:"bonded,omitempty"`
	Tasks         bool                 `json:"tasks,omitempty"`
	Participate   *bool                `json:"participate,omitempty"`
	MinReputation *int                 `json:"minReputation,omitempty"`
	Scheduling    *Scheduling          `json:"scheduling,omitempty"`
	Verification  *Verification        `json:"verification,omitempty"`
	Rewards       *RewardConfig        `json:"rewards,omitempty"`
	Sonic         *SonicConfig         `json:"sonic,omitempty"`
	Pools         map[string]MinerPool `json:"pools,omitempty"`
}

// BondedConfig tunes the open market. Every field is optional.
type BondedConfig struct {
	// StakeMultiple is how many times its own share a miner locks, 3 to 19; 9 by default.
	StakeMultiple int `json:"stakeMultiple,omitempty"`
	// ChallengeWindow is how long a payout can be challenged, 1h to 72h; 1h by default.
	ChallengeWindow string `json:"challengeWindow,omitempty"`
	// ChallengeProbability is the share of payouts the first node re-executes: max(0.2, 2/(1+stakeMultiple)) by
	// default, at most 1, and refused at or below 1.2/(1+stakeMultiple).
	ChallengeProbability string `json:"challengeProbability,omitempty"`
	// AllowShallowPool offers bonded jobs on a juror pool of 32 to 63 dependable tickets, not 64; it relaxes
	// nothing else: an unseatable jury leaves whatever digest was paid in force.
	AllowShallowPool bool `json:"allowShallowPool,omitempty"`
}

type MinerPool struct {
	Visibility           string   `json:"visibility,omitempty"`
	MinReputation        *int     `json:"minReputation,omitempty"`
	Platforms            []string `json:"platforms,omitempty"`
	MinimumCPU           string   `json:"minimumCPU,omitempty"`
	MinimumMemory        string   `json:"minimumMemory,omitempty"`
	MinimumCompletedJobs int      `json:"minimumCompletedJobs,omitempty"`
	AllowedMiners        []string `json:"allowedMiners,omitempty"`
}

type Scheduling struct {
	Strategy                 string `json:"strategy,omitempty"`
	MaxConcurrentMiners      int    `json:"maxConcurrentMiners,omitempty"`
	MaxConcurrentAssignments int    `json:"maxConcurrentAssignments,omitempty"`
	Fallback                 string `json:"fallback,omitempty"`
}

type Verification struct {
	Mode            string `json:"mode,omitempty"`
	RequiredMatches int    `json:"requiredMatches,omitempty"`
	MaximumMiners   int    `json:"maximumMiners,omitempty"`
}

type Mining struct {
	Enabled       *bool             `json:"enabled,omitempty"`
	Placement     string            `json:"placement,omitempty"`
	Pool          string            `json:"pool,omitempty"`
	Miners        []string          `json:"miners,omitempty"`
	Reward        string            `json:"reward,omitempty"`
	Timeout       string            `json:"timeout,omitempty"`
	MinReputation *int              `json:"minReputation,omitempty"`
	Verification  string            `json:"verification,omitempty"`
	Shards        *Shards           `json:"shards,omitempty"`
	Stages        map[string]Mining `json:"stages,omitempty"`
	Scripts       map[string]Mining `json:"scripts,omitempty"`
}

type Shards struct {
	Count int `json:"count,omitempty"`
}

type MinerConfig struct {
	Name           string             `json:"name,omitempty"`
	IdentityKeyEnv string             `json:"identityKeyEnv,omitempty"`
	SignerEnv      string             `json:"signerEnv,omitempty"`
	PayoutWallet   string             `json:"payoutWallet,omitempty"`
	Sonic          *SonicConfig       `json:"sonic,omitempty"`
	Repositories   *MinerRepositories `json:"repositories,omitempty"`
	Concurrency    int                `json:"concurrency,omitempty"`
	MaxTryDuration string             `json:"maxTryDuration,omitempty"`
	Resources      *MinerResources    `json:"resources,omitempty"`
	Isolation      *MinerIsolation    `json:"isolation,omitempty"`
	Economics      *MinerEconomics    `json:"economics,omitempty"`
	// Juror opts the miner into jury duty for bonded jobs; it stakes and opts in on chain separately.
	Juror bool `json:"juror,omitempty"`
	// JuryReexecutions is how many juror re-executions run at once beside the duty loop; 1 by default.
	JuryReexecutions int `json:"juryReexecutions,omitempty"`
	// SourceMirror is an HTTPS Git repository the miner pushes each bonded job's source commit to, and announces to
	// the job's jury when it is disputed, so a client that withholds its repository cannot keep the jury from it.
	SourceMirror string `json:"sourceMirror,omitempty"`
}

type MinerRepositories struct {
	AllowPublic bool              `json:"allowPublic,omitempty"`
	Include     []MinerRepository `json:"include,omitempty"`
}

type MinerRepository struct {
	ProjectKey          string `json:"projectKey,omitempty"`
	URL                 string `json:"url,omitempty"`
	ArtifactsRepository string `json:"artifactsRepository,omitempty"`
	AllowUnpaid         *bool  `json:"allowUnpaid,omitempty"`
	MinimumReward       string `json:"minimumReward,omitempty"`
	MaxTryDuration      string `json:"maxTryDuration,omitempty"`
}

type MinerResources struct {
	CPU     string `json:"cpu,omitempty"`
	Memory  string `json:"memory,omitempty"`
	Storage string `json:"storage,omitempty"`
}

type MinerIsolation struct {
	Runtime string `json:"runtime,omitempty"`
	Network string `json:"network,omitempty"`
	CPU     string `json:"cpu,omitempty"`
	Memory  string `json:"memory,omitempty"`
}

type MinerEconomics struct {
	StandardRewardFrom       string `json:"standardRewardFrom,omitempty"`
	MediumRewardFrom         string `json:"mediumRewardFrom,omitempty"`
	HighRewardFrom           string `json:"highRewardFrom,omitempty"`
	MinimumReward            string `json:"minimumReward,omitempty"`
	MinimumRewardPerHour     string `json:"minimumRewardPerHour,omitempty"`
	MaximumGasPerAttempt     string `json:"maximumGasPerAttempt,omitempty"`
	MinimumProjectReputation *int   `json:"minimumProjectReputation,omitempty"`
	AllowUnpaid              bool   `json:"allowUnpaid,omitempty"`
	// AllowShallowJuryPool accepts bonded jobs on a juror pool of 32 to 63 dependable tickets, not 64; nothing else.
	AllowShallowJuryPool bool `json:"allowShallowJuryPool,omitempty"`
	// MaximumBondedReward is the largest reward of a bonded job the miner takes; empty takes any.
	MaximumBondedReward string `json:"maximumBondedReward,omitempty"`
	// MaximumStakeMultiple is the largest stake multiple of a bonded job the miner locks; zero takes any.
	MaximumStakeMultiple int `json:"maximumStakeMultiple,omitempty"`
	// ClientExposureMultiple is how many times the rewards of the bonded jobs the miner took from one client in the
	// last 40 days the juror pool's dependable bond must hold; zero means 32.
	ClientExposureMultiple int `json:"clientExposureMultiple,omitempty"`
}
