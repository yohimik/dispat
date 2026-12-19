package mining

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/yohimik/dispat/pkg/models"
)

// The marketplace refuses bonded jobs outside these bounds: MINIMUM_STAKE_MULTIPLE, MAXIMUM_STAKE_MULTIPLE,
// MINIMUM_CHALLENGE_SECONDS and MAXIMUM_CHALLENGE_SECONDS.
const (
	minimumStakeMultiple        = 3
	maximumStakeMultiple        = 19
	defaultStakeMultiple        = 9
	minimumChallengeWindow      = time.Hour
	maximumChallengeWindow      = 72 * time.Hour
	defaultChallengeWindow      = 6 * time.Hour
	defaultChallengeProbability = 0.2
	stakeMultipleError          = "bonded.stakeMultiple must be between 3 and 19"
	challengeWindowError        = "bonded.challengeWindow must be between 1h and 72h"
	challengeProbabilityFormat  = "bonded.challengeProbability must be a number from %.4f (1/(1+stakeMultiple)) to 1: below it cheating pays"
)

// Bonded holds the resolved open-market parameters.
type Bonded struct {
	StakeMultiple        int
	ChallengeWindow      time.Duration
	ChallengeProbability float64
}

// ParseBonded applies the defaults (the probability defaults to max(0.2, 2/(1+stakeMultiple))) and refuses a sampling rate at which a garbage quorum profits: with
// probability q the client re-executes, and the quorum loses stakeMultiple times its share when caught, so
// cheating is unprofitable only while q > 1/(1+stakeMultiple).
func ParseBonded(cfg *models.BondedConfig) (Bonded, error) {
	b := Bonded{StakeMultiple: defaultStakeMultiple, ChallengeWindow: defaultChallengeWindow}
	if cfg == nil {
		cfg = &models.BondedConfig{}
	}
	if cfg.StakeMultiple != 0 {
		b.StakeMultiple = cfg.StakeMultiple
	}
	if b.StakeMultiple < minimumStakeMultiple || b.StakeMultiple > maximumStakeMultiple {
		return b, errors.New(stakeMultipleError)
	}
	if cfg.ChallengeWindow != "" {
		window, err := models.ParseTaskDuration(cfg.ChallengeWindow)
		if err != nil || window < minimumChallengeWindow || window > maximumChallengeWindow {
			return b, errors.New(challengeWindowError)
		}
		b.ChallengeWindow = window
	}
	floor := 1 / float64(1+b.StakeMultiple)
	b.ChallengeProbability = max(defaultChallengeProbability, 2*floor)
	if cfg.ChallengeProbability != "" {
		q, err := strconv.ParseFloat(cfg.ChallengeProbability, 64)
		if err != nil || q != q || q > 1 {
			return b, fmt.Errorf(challengeProbabilityFormat, floor)
		}
		b.ChallengeProbability = q
	}
	if b.ChallengeProbability <= floor {
		return b, fmt.Errorf(challengeProbabilityFormat, floor)
	}
	return b, nil
}
