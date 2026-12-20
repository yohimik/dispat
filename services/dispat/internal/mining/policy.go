package mining

import (
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
)

const (
	unconfiguredPrivateRepositoryError = "private task requires an explicitly configured repository"
	unpaidAssignmentError              = "miner does not accept unpaid assignments"
	uncoveredPartitionError            = "group reward must cover this partition"
	attemptGasBudgetError              = "estimated gas exceeds the miner attempt budget"
	uncoveredGasError                  = "successful payout cannot cover estimated gas"
	excessiveTimeoutFormat             = "task timeout %ds exceeds miner maximum %s"
	belowMinimumRewardError            = "lowest ranked payout after gas is below minimum reward"
	hourlyRewardUnitError              = "minimum hourly reward requires S/h units"
	belowHourlyRateError               = "lowest ranked hourly payout after gas is below the required rate"
)

const (
	maximumReputationPoints = 100
	standardClientPoints    = 10
	mediumClientPoints      = 30
	highClientPoints        = 60
	startingClientPoints    = 1
	defaultStandardReward   = "10 S"
	defaultMediumReward     = "100 S"
	defaultHighReward       = "1000 S"
	zeroReward              = "0 S"
	defaultTryDuration      = time.Hour
	perHourSuffix           = "/h"
	invalidPolicyError      = "miner policy has invalid task duration, verification or reputation requirements"
	insufficientClientScore = "client reputation %d is below the required %d"
	insufficientMinerScore  = "miner reputation %d is below the required %d"
	disputingClientError    = "client filed %d disputes over %d paid tasks, above the %d%% a miner accepts"
	// A dispute moves no money but costs the miner points, so serve only clients that rarely file one.
	maximumClientDisputePercent = 10
	percentScale                = 100
	invalidThresholdsError      = "miner reward thresholds must be strictly increasing positive S amounts"
)

func SplitReward(gross *big.Int, winners int) (fee *big.Int, shares []*big.Int, err error) {
	quote, err := sonic.Estimate(gross, winners)
	return quote.CommissionWei, quote.RankedWei, err
}

func Eligible(config *models.MinerConfig, repo models.MinerRepository, job Offer) error {
	if config == nil || job.TimeoutSeconds <= 0 || job.Matches < 1 || job.MaximumMiners < job.Matches || job.MaximumMiners > 3 || job.Matches == 1 && job.MaximumMiners != 1 {
		return errors.New(invalidPolicyError)
	}
	// A build that ships the open market refused takes no new bonded job, as it opens none.
	if job.IsBonded {
		if err := CheckBondedMode(); err != nil {
			return err
		}
	}
	if job.IsPrivate && repo.URL == "" {
		return errors.New(unconfiguredPrivateRepositoryError)
	}
	if err := checkDuration(config.MaxTryDuration, repo.MaxTryDuration, job.TimeoutSeconds); err != nil {
		return err
	}
	var policy models.MinerEconomics
	if config.Economics != nil {
		policy = *config.Economics
	}
	if repo.AllowUnpaid != nil {
		policy.AllowUnpaid = *repo.AllowUnpaid
	}
	reward, err := models.ParseSonicAmount(job.Reward)
	if err != nil {
		return err
	}
	if job.IsBonded {
		if err := checkBondedCaps(config, job, reward); err != nil {
			return err
		}
	}
	if reward.Sign() == 0 && !policy.AllowUnpaid {
		return errors.New(unpaidAssignmentError)
	}
	group, err := parseOrDefault(job.GroupReward, job.Reward)
	if err != nil || group.Cmp(reward) < 0 {
		return errors.New(uncoveredPartitionError)
	}
	if err = checkScores(policy, repo, job, group); err != nil {
		return err
	}
	gas, err := parseOrDefault(job.EstimatedGas, zeroReward)
	if err != nil {
		return err
	}
	if gas.Sign() > 0 {
		maximum, err := models.ParseSonicAmount(policy.MaximumGasPerAttempt)
		if err != nil || gas.Cmp(maximum) > 0 {
			return errors.New(attemptGasBudgetError)
		}
	}
	if reward.Sign() == 0 {
		return nil
	}
	payout, err := sonic.MinimumShare(reward, job.MaximumMiners)
	if err != nil {
		return err
	}
	payout.Sub(payout, gas)
	if payout.Sign() <= 0 {
		return errors.New(uncoveredGasError)
	}
	return checkPayout(policy, repo, payout, job.TimeoutSeconds)
}

// checkBondedCaps refuses a bonded job above the miner's reward or stake multiple cap.
func checkBondedCaps(config *models.MinerConfig, job Offer, reward *big.Int) error {
	caps, err := parseBondedCaps(config.Economics)
	if err != nil {
		return err
	}
	return caps.check(job, reward)
}

func checkDuration(machine, repo string, seconds int) error {
	limit := defaultTryDuration
	var err error
	if machine != "" {
		limit, err = models.ParseTaskDuration(machine)
		if err != nil {
			return err
		}
	}
	if repo != "" {
		d, err := models.ParseTaskDuration(repo)
		if err != nil {
			return err
		}
		limit = min(limit, d)
	}
	if int64(seconds) > int64(limit/time.Second) {
		return fmt.Errorf(excessiveTimeoutFormat, seconds, limit)
	}
	return nil
}

func checkScores(policy models.MinerEconomics, repo models.MinerRepository, job Offer, group *big.Int) error {
	for _, score := range []int{job.ClientScore, job.MinerScore, job.MinimumReputation} {
		if score < 0 || score > maximumReputationPoints {
			return errors.New(invalidPolicyError)
		}
	}
	if job.MinerScore < job.MinimumReputation {
		return fmt.Errorf(insufficientMinerScore, job.MinerScore, job.MinimumReputation)
	}
	required, err := minimumClientScore(policy, group)
	if err != nil {
		return err
	}
	// Reputation gates no money in a bonded job, where escrow, stake and the jury answer for each side: a new
	// project starts at zero points and is served unless the miner asks for points itself.
	if group.Sign() == 0 && repo.URL != "" || job.IsBonded || isNamedProject(repo) {
		required = 0
	}
	if policy.MinimumProjectReputation != nil {
		minimum := *policy.MinimumProjectReputation
		if minimum < 0 || minimum > maximumReputationPoints {
			return errors.New(invalidPolicyError)
		}
		// An explicit floor replaces the reward tiers: it is how a miner serves a project with no paid history
		// yet, whose score can only grow from work some miner accepts first.
		required = minimum
	}
	if job.ClientScore < required {
		return fmt.Errorf(insufficientClientScore, job.ClientScore, required)
	}
	if job.ClientDisputes*percentScale > job.ClientCompletedTasks*maximumClientDisputePercent {
		return fmt.Errorf(disputingClientError, job.ClientDisputes, job.ClientCompletedTasks, maximumClientDisputePercent)
	}
	return nil
}

// isNamedProject reports whether the miner's own configuration names the project by its URL and signing key: the
// miner made the trust decision itself, so the default client-score tiers do not apply to it.
func isNamedProject(repo models.MinerRepository) bool {
	return repo.URL != "" && repo.ProjectKey != ""
}

func minimumClientScore(policy models.MinerEconomics, group *big.Int) (int, error) {
	standard, err := parseOrDefault(policy.StandardRewardFrom, defaultStandardReward)
	if err != nil {
		return 0, err
	}
	medium, err := parseOrDefault(policy.MediumRewardFrom, defaultMediumReward)
	if err != nil {
		return 0, err
	}
	high, err := parseOrDefault(policy.HighRewardFrom, defaultHighReward)
	if err != nil {
		return 0, err
	}
	if standard.Sign() <= 0 || medium.Cmp(standard) <= 0 || high.Cmp(medium) <= 0 {
		return 0, errors.New(invalidThresholdsError)
	}
	switch {
	case group.Cmp(high) >= 0:
		return highClientPoints, nil
	case group.Cmp(medium) >= 0:
		return mediumClientPoints, nil
	case group.Cmp(standard) >= 0:
		return standardClientPoints, nil
	default:
		return startingClientPoints, nil
	}
}

func checkPayout(policy models.MinerEconomics, repo models.MinerRepository, payout *big.Int, seconds int) error {
	for _, floor := range []string{policy.MinimumReward, repo.MinimumReward} {
		value, err := parseOrDefault(floor, zeroReward)
		if err != nil {
			return err
		}
		if payout.Cmp(value) < 0 {
			return errors.New(belowMinimumRewardError)
		}
	}
	if policy.MinimumRewardPerHour == "" {
		return nil
	}
	hourly, ok := strings.CutSuffix(policy.MinimumRewardPerHour, perHourSuffix)
	if !ok {
		return errors.New(hourlyRewardUnitError)
	}
	value, err := models.ParseSonicAmount(hourly)
	if err != nil {
		return err
	}
	target := value.Mul(value, big.NewInt(int64(seconds)))
	scaled := new(big.Int).Mul(payout, big.NewInt(int64(time.Hour/time.Second)))
	if scaled.Cmp(target) < 0 {
		return errors.New(belowHourlyRateError)
	}
	return nil
}

func parseOrDefault(raw, fallback string) (*big.Int, error) {
	if raw == "" {
		raw = fallback
	}
	return models.ParseSonicAmount(raw)
}
