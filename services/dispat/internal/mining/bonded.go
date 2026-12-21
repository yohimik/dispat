package mining

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"time"

	"github.com/yohimik/dispat/pkg/models"
)

// The marketplace refuses bonded jobs outside these bounds: MINIMUM_STAKE_MULTIPLE, MAXIMUM_STAKE_MULTIPLE,
// MINIMUM_CHALLENGE_SECONDS and MAXIMUM_CHALLENGE_SECONDS.
const (
	minimumStakeMultiple = 3
	maximumStakeMultiple = 19
	defaultStakeMultiple = 9
	// bondedPollInterval paces the first node while a bonded payout waits for its window.
	bondedPollInterval      = 30 * time.Second
	minimumDisclosureWindow = 10 * time.Minute
	maximumDisclosureWindow = 24 * time.Hour
	minimumChallengeWindow  = time.Hour
	maximumChallengeWindow  = 72 * time.Hour
	// The payout, and so the delivery, waits for the window: the shortest one keeps runs short.
	defaultChallengeWindow = time.Hour
	// A committed miner of a bonded job has this long to disclose once admission closes; a network failure past
	// it costs stake, so it is longer than the pinned minute (DispatMarketplace allows 10 minutes to 1 day).
	bondedDisclosureWindow      = 15 * time.Minute
	defaultChallengeProbability = 0.2
	stakeMultipleError          = "bonded.stakeMultiple must be between 3 and 19"
	trioStakeMultipleError      = "bonded.stakeMultiple must be at least 5 for a three-miner quorum (verification.requiredMatches 3): a lower lock cannot pay a silent committer's charge"
	trioMatches                 = 3
	minimumTrioStakeMultiple    = 5
	challengeWindowError        = "bonded.challengeWindow must be between 1h and 72h"
	// An announced location carries the offer itself, so a juror needs nothing the client could withhold
	// except the project's public sources.
	offerLocationPrefix = "dispat-offer:"
	// The jury's price, as DispatMarketplace.jurorFee and DispatJury.JURY_SIZE set it.
	jurorFeeBasisPoints = 500
	basisPoints         = 10000
	jurySize            = 5
	// appealSize is DispatJury.APPEAL_SIZE: an appeal jury's seats and its bond in fees.
	appealSize                 = 11
	minimumJurorFeeWei         = 1e17
	unbondedChainError         = "Sonic chain does not support bonded jobs"
	disagreedBondedError       = "independent miner results disagree: the bonded job goes to the jury"
	bondedRewardErrorFormat    = "a bonded job's reward is %s, below the marketplace's 2 S floor: raise the task's reward or use fewer shards"
	bondedBudgetError          = "a bonded run budget (rewards.maximumPerRun) must cover the rewards and, per job, a challenge bond and an appeal bond (16 juror fees)"
	challengedResultError      = "the first node's re-execution differs from the paid digest: the bonded payout is challenged"
	challengeProbabilityFormat = "bonded.challengeProbability must be above %.4f (1.2/(1+stakeMultiple)) and at most 1: below it cheating pays"
	// Values: the configured probability, 2/(1+stakeMultiple).
	lowSamplingWarningFormat = "bonded.challengeProbability %.4f is below 2/(1+stakeMultiple) = %.4f: it is above the refusal floor, but a garbage quorum then breaks even with about 0.38 of the jury's seats instead of 0.5"
	// isBondedModeReleased is the one switch that refuses the open market in this build. Set it to false to ship
	// bonded mode built but refused: CheckBondedMode is the only place that reads it.
	isBondedModeReleased   = true
	bondedModeRefusedError = "openMarket is not enabled in this release: pin paid miners in minerKeys with private visibility"
)

// bondedModeOverride refuses bonded mode in a build whose linker sets it to bondedModeRefused
// (-X github.com/yohimik/dispat/services/dispat/internal/mining.bondedModeOverride=refused), so the refusal of a
// shipped-refused build can be tested without editing isBondedModeReleased. It can only refuse, never enable.
var bondedModeOverride string

const bondedModeRefused = "refused"

// minimumBondedReward is DispatMarketplace's 2 S floor for bonded jobs, where 5 % of the reward reaches the fee floor.
var minimumBondedReward = new(big.Int).Mul(big.NewInt(2), big.NewInt(1e18))

// Bonded holds the resolved open-market parameters.
type Bonded struct {
	StakeMultiple        int
	ChallengeWindow      time.Duration
	ChallengeProbability float64
}

// CheckBondedMode refuses the open market when this build ships bonded mode refused.
func CheckBondedMode() error {
	if !isBondedModeReleased || bondedModeOverride == bondedModeRefused {
		return errors.New(bondedModeRefusedError)
	}
	return nil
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
	// A quorum wallet that front-runs the client's challenge recovers one bond of its slash, which moves the
	// break-even from 1/(1+k) to about 1.2/(1+k).
	floor := 1.2 / float64(1+b.StakeMultiple)
	b.ChallengeProbability = max(defaultChallengeProbability, 2/float64(1+b.StakeMultiple))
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

// samplingWarning is the warning for a challenge probability that the configuration accepts but the economics
// review does not call safe (e4, m7): between the refusal floor 1.2/(1+k) and the default 2/(1+k) a garbage quorum
// breaks even with about 0.38 of the jury's seats instead of 0.5.
func samplingWarning(cfg *models.BondedConfig) (string, bool) {
	bonded, err := ParseBonded(cfg)
	recommended := 2 / float64(1+bonded.StakeMultiple)
	if err != nil || bonded.ChallengeProbability >= recommended {
		return "", false
	}
	return fmt.Sprintf(lowSamplingWarningFormat, bonded.ChallengeProbability, recommended), true
}

// CheckTrioStake refuses a three-miner bonded quorum below DispatMarketplace.MINIMUM_TRIO_STAKE_MULTIPLE.
func CheckTrioStake(matches, stakeMultiple int) error {
	if matches == trioMatches && stakeMultiple < minimumTrioStakeMultiple {
		return errors.New(trioStakeMultipleError)
	}
	return nil
}

// bondedChainx is what the bonded open market adds to Chainx.
type bondedChainx interface {
	AnnounceInputs(context.Context, string, string) error
	Challenge(context.Context, string) error
	// Advance makes the one permissionless step a bonded job is ready for, if any: expire or escalate an open
	// job, finalize an unchallenged one, or draw, rule, close and resolve its jury. It reports the step taken.
	Advance(context.Context, string) (string, error)
	// RememberBonded journals a bonded job this node holds stake in until the job is final.
	RememberBonded(context.Context, string, bondedRecord) error
	// UpdateBonded changes one record in place and keeps the fields other writers journaled meanwhile.
	UpdateBonded(context.Context, string, func(*bondedRecord)) error
	// BondedRecords reads them back.
	BondedRecords(context.Context) (map[string]bondedRecord, error)
	ForgetBonded(context.Context, string) error
}

// offerLocation encodes the offer as the marketplace's recipe hashes it: without its job ID.
func offerLocation(work Work) (string, error) {
	work.JobID = ""
	data, err := json.Marshal(work)
	return offerLocationPrefix + base64.RawURLEncoding.EncodeToString(data), err
}

// clientBondReserve is what a client keeps per bonded job, in its run budget and its wallet, from posting to the
// end: a challenge bond (jurySize fees) and an appeal bond (appealSize fees), 16 juror fees in all. That is its
// worst case under the R5 contracts: a challenge the first round upholds keeps at most the 5-fee bond, and its
// appeal loses the 11-fee bond when it confirms the ruling or ends without a strict majority (the first ruling
// stands). The 5-fee charge of a neutral escalation falls on the disclosing miners' stake locks, never on the
// client. A miner's wallet bonds per job are bounded by the same sum (see checkAppealReserve).
func clientBondReserve(gross *big.Int) *big.Int {
	return new(big.Int).Add(challengeBond(gross), appealBond(gross))
}

func appealBond(gross *big.Int) *big.Int {
	return new(big.Int).Mul(new(big.Int).Div(challengeBond(gross), big.NewInt(jurySize)), big.NewInt(appealSize))
}

// challengeBond is what a challenge of one job with this gross reward bonds: the first jury's fees.
func challengeBond(gross *big.Int) *big.Int {
	fee := new(big.Int).Div(new(big.Int).Mul(gross, big.NewInt(jurorFeeBasisPoints)), big.NewInt(basisPoints))
	if minimum := big.NewInt(minimumJurorFeeWei); fee.Cmp(minimum) < 0 {
		fee = minimum
	}
	return fee.Mul(fee, big.NewInt(jurySize))
}

// bondedRecord is what a node keeps of a bonded job it holds money in. A miner keeps where the jury fetches its
// offer and, once the job is challengeable, the sealed outcome it delivers only after its digest is paid; of a
// pinned job it committed to, only that outcome, until it delivered it. A client
// that challenged keeps the digest its own re-execution produced, so its duty appeals a ruling that upholds the
// paid digest against it, also after a restart.
type bondedRecord struct {
	Location   string
	Delivery   *bondedDelivery `json:",omitempty"`
	Challenged *[32]byte       `json:",omitempty"`
	// Announced marks a disputed job whose inputs this node announced to its jury, so a restart does not pay for
	// the announcement again.
	Announced bool `json:",omitempty"`
	// Mirror is the miner's source mirror that holds the job's source commit, announced with the offer.
	Mirror string `json:",omitempty"`
}

type bondedDelivery struct {
	Project, ArtifactsRepository, Ref string
	Hash                              [32]byte
	Ciphertext                        []byte
}
