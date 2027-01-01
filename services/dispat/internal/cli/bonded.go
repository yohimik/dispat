//go:build !tinygo

package cli

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/rs/zerolog"
	public "github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"github.com/yohimik/dispat/services/dispat/internal/mining"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
	"github.com/yohimik/kit/pkg/logger"
)

// The bonded open market's commands: `dispat miner stake|juror|pool|case ...` and
// `dispat marketplace stake|pool|case|duty ...`.
const (
	bondedStakeGroup  = "stake"
	bondedJurorGroup  = "juror"
	bondedPoolGroup   = "pool"
	bondedCaseGroup   = "case"
	bondedDutyGroup   = "duty"
	bondedVerifyGroup = "verify-deployment"
	jurorRelease      = "release"
	stakeDeposit      = "deposit"
	stakeRequest      = "request-withdraw"
	stakeWithdraw     = "withdraw"
	bondedStatus      = "status"
	jurorBond         = "bond"
	jurorUnbond       = "unbond"
	caseChallenge     = "challenge"
	caseEscalate      = "escalate"
	caseFinalize      = "finalize"
	caseExpire        = "expire"
	caseDraw          = "draw"
	caseClaimSeat     = "claim-seat"
	caseSeat          = "seat"
	caseVote          = "vote"
	caseRule          = "rule"
	caseAppeal        = "appeal"
	caseClose         = "close"
	caseResolve       = "resolve"
	caseNext          = "next"
	minerStakeUsage   = "usage: dispat miner stake deposit <amount> | request-withdraw <amount> | withdraw [recipient] | status [wallet]"
	projectStakeUsage = "usage: dispat marketplace stake withdraw [recipient] | status [wallet]"
	minerJurorUsage   = "usage: dispat miner juror bond <amount> | unbond | release | status [--reward <amount>]"
	verifyUsage       = "usage: dispat %s verify-deployment"
	// Values: the failed count, all checks, the failed checks' names.
	deploymentFailedFormat = "the bonded market's deployment fails %d of %d checks (%s): do not stake into it or post bonded jobs on it"
	poolUsage              = "usage: dispat %s pool [jobId] [--reward <amount>]"
	minerCaseUsage         = "usage: dispat miner case challenge <jobId> [digest], vote <jobId> [digest|no-inputs], or status|escalate|finalize|expire|draw|claim-seat|seat|rule|appeal|close|resolve|next <jobId>"
	projectCaseUsage       = "usage: dispat marketplace case challenge <jobId> [digest], or status|escalate|finalize|expire|draw|seat|rule|appeal|close|resolve|next <jobId>"
	projectDutyUsage       = "usage: dispat marketplace duty"
	missingRewardText      = "--reward needs a positive amount with its unit, for example '10 S'"
	// Values: the bond, the reward, the slack, the claim floor.
	jurorSlackWarningFormat = "juror bond %s holds whole seat locks of a %s job with %s to spare, below the %s a seat claims at least: once a smaller case's seat locks part of a ticket, the rest of it cannot claim; keep at least the claim floor above a multiple of the seat lock"
	// The turnout the chain records: it says nothing of tickets that won and were never claimed.
	turnoutMeaning = "seats that revealed a vote among seats seated in the latest juries; how many winning tickets were never claimed is not recorded and is assumed"
)

// defaultBondedReward is DispatMarketplace's 2 S floor: the smallest seat lock, used when no reward is named.
var defaultBondedReward = new(big.Int).Mul(big.NewInt(2), big.NewInt(1e18))

func isBondedGroup(command, group string) bool {
	switch group {
	case bondedPoolGroup, bondedCaseGroup, bondedVerifyGroup:
		return true
	case bondedStakeGroup:
		return true
	case bondedJurorGroup:
		return command == sonicMinerCommand
	case bondedDutyGroup:
		return command == sonicMarketplaceCommand
	}
	return false
}

// bondedUsage checks the words after the group and returns the usage the command refuses with.
func bondedUsage(command, group string, words []string) (string, bool) {
	action, rest := "", 0
	if len(words) > 0 {
		action, rest = words[0], len(words)-1
	}
	switch group {
	case bondedStakeGroup:
		if command == sonicMarketplaceCommand {
			// A project holds no stake, only the bonds and bounties its challenges earned back.
			return projectStakeUsage, (action == stakeWithdraw || action == bondedStatus) && rest <= 1
		}
		ok := (action == stakeDeposit || action == stakeRequest) && rest == 1 || (action == stakeWithdraw || action == bondedStatus) && rest <= 1
		return minerStakeUsage, ok
	case bondedJurorGroup:
		ok := action == jurorBond && rest == 1 || (action == jurorUnbond || action == jurorRelease || action == bondedStatus) && rest == 0
		return minerJurorUsage, ok
	case bondedPoolGroup:
		return fmt.Sprintf(poolUsage, command), len(words) <= 1
	case bondedDutyGroup:
		return projectDutyUsage, len(words) == 0
	case bondedVerifyGroup:
		return fmt.Sprintf(verifyUsage, command), len(words) == 0
	}
	usage := projectCaseUsage
	if command == sonicMinerCommand {
		usage = minerCaseUsage
	}
	switch action {
	case caseChallenge:
		return usage, rest == 1 || rest == 2
	case bondedStatus, caseEscalate, caseFinalize, caseExpire, caseDraw, caseSeat, caseRule, caseAppeal, caseClose, caseResolve, caseNext:
		return usage, rest == 1
	case caseClaimSeat:
		return usage, rest == 1 && command == sonicMinerCommand
	case caseVote:
		return usage, (rest == 1 || rest == 2) && command == sonicMinerCommand
	}
	return usage, false
}

// runBonded refuses a malformed command line and a build that ships bonded mode refused before it reads the
// configuration or the chain.
func runBonded(ctx context.Context, inv sonicInvocation, cfg *config.File, project *public.MarketplaceConfig, log zerolog.Logger) error {
	return runBondedWithVerifier(ctx, inv, cfg, project, log, sonic.MarketplaceFactory{})
}

// The extra capability is recognized only by the two existing read-only
// verification commands. All other operations retain their released factories.
func runBondedWithVerifier(ctx context.Context, inv sonicInvocation, cfg *config.File, project *public.MarketplaceConfig, log zerolog.Logger, factory marketplace.Factoryx) error {
	command, group, words := inv.args[0], inv.args[sonicActionIndex], inv.args[sonicActionIndex+1:]
	if usage, ok := bondedUsage(command, group, words); !ok {
		return errors.New(usage)
	}
	if err := mining.CheckBondedMode(); err != nil {
		return err
	}
	if group == bondedVerifyGroup {
		if verifier, ok := factory.(marketplace.VersionedDeploymentVerifierx); ok {
			return runVerifyChecks(ctx, verifier.VerifyVersionedDeployment, log)
		}
	}
	if cfg == nil {
		return errors.New(missingSonicConfig)
	}
	if group == bondedDutyGroup {
		if project == nil || project.Sonic == nil {
			return errors.New(missingSonicConfig)
		}
		return mining.ServeClientDuty(ctx, project, log, sonic.MarketplaceFactory{})
	}
	desk, err := openDesk(ctx, command, cfg, project, log)
	if err != nil {
		return err
	}
	defer desk.Close()
	if bridge := logbridge.FromZerolog(log); bridge.IsEnabled(logger.LevelDebug) {
		bridge.Debug("bonded command",
			logger.Str("command", command),
			logger.Str("group", group),
			logger.Strs("words", words),
		)
	}
	switch group {
	case bondedStakeGroup:
		return runStake(ctx, desk, words, log)
	case bondedJurorGroup:
		return runJuror(ctx, desk, words, inv.reward, log)
	case bondedPoolGroup:
		return runPool(ctx, desk, poolRequest{command: command, words: words, reward: inv.reward}, cfg, project, log)
	case bondedVerifyGroup:
		return runVerify(ctx, desk, log)
	}
	return runCase(ctx, desk, words, log)
}

func openDesk(ctx context.Context, command string, cfg *config.File, project *public.MarketplaceConfig, log zerolog.Logger) (*mining.Desk, error) {
	if command == sonicMinerCommand {
		if cfg.Miner == nil || cfg.Miner.Sonic == nil {
			return nil, errors.New(missingSonicConfig)
		}
		return mining.OpenMinerDesk(ctx, cfg.Miner, log, sonic.MarketplaceFactory{})
	}
	if project == nil || project.Sonic == nil || project.Rewards == nil {
		return nil, errors.New(missingSonicConfig)
	}
	return mining.OpenProjectDesk(ctx, project, log, sonic.MarketplaceFactory{})
}

func parsePositiveAmount(raw string) (*big.Int, error) {
	amount, err := public.ParseSonicAmount(raw)
	if err != nil {
		return nil, err
	}
	if amount.Sign() <= 0 {
		return nil, errors.New(missingRewardText)
	}
	return amount, nil
}

func logSent(log zerolog.Logger, hash string, err error, message string) error {
	if err == nil {
		logbridge.FromZerolog(log).Info(message,
			logger.Str("transaction", hash),
		)
	}
	return err
}

func runStake(ctx context.Context, desk *mining.Desk, words []string, log zerolog.Logger) error {
	var value string
	if len(words) == 2 {
		value = words[1]
	}
	switch words[0] {
	case stakeDeposit, stakeRequest:
		amount, err := parsePositiveAmount(value)
		if err != nil {
			return err
		}
		if words[0] == stakeDeposit {
			hash, err := desk.DepositStake(ctx, amount)
			return logSent(log.With().Str("amount", sonic.FormatAmount(amount)).Logger(), hash, err, "stake deposited")
		}
		hash, err := desk.RequestStakeWithdrawal(ctx, amount)
		return logSent(log.With().Str("amount", sonic.FormatAmount(amount)).Logger(), hash, err, "stake withdrawal requested: it unbonds after the delay")
	case stakeWithdraw:
		hash, err := desk.WithdrawStake(ctx, value)
		return logSent(log, hash, err, "matured stake and credits withdrawn")
	}
	status, err := desk.StakeStatus(ctx, value)
	if err != nil {
		return err
	}
	fields := []logger.Field{
		logger.Str("wallet", status.Address),
		logger.Str("free", sonic.FormatAmount(status.FreeWei)),
		logger.Str("locked", sonic.FormatAmount(status.LockedWei)),
		logger.Str("unbonding", sonic.FormatAmount(status.UnbondingWei)),
		logger.Str("credits", sonic.FormatAmount(status.CreditWei)),
		logger.Str("jurorBond", sonic.FormatAmount(status.JurorBondWei)),
		logger.Str("seatLocked", sonic.FormatAmount(status.SeatLockedWei)),
		logger.Str("unbondingDelay", (time.Duration(status.UnbondingSeconds) * time.Second).String()),
		logger.Str("releasingBond", sonic.FormatAmount(status.ReleasingWei)),
	}
	if status.UnbondingWei.Sign() > 0 {
		fields = append(fields, logger.Time("unbondsAt", time.Unix(int64(status.UnbondingAt), 0).UTC()))
	}
	if status.ReleasingWei.Sign() > 0 {
		fields = append(fields, logger.Time("releaseAt", time.Unix(int64(status.ReleaseAt), 0).UTC()))
	}
	logbridge.FromZerolog(log).Info("Sonic stake", fields...)
	return nil
}

func bondedReward(raw string, fallback string) (*big.Int, error) {
	if raw == "" {
		raw = fallback
	}
	if raw == "" {
		return new(big.Int).Set(defaultBondedReward), nil
	}
	return parsePositiveAmount(raw)
}

func runJuror(ctx context.Context, desk *mining.Desk, words []string, reward string, log zerolog.Logger) error {
	switch words[0] {
	case jurorBond:
		amount, err := parsePositiveAmount(words[1])
		if err != nil {
			return err
		}
		gross, err := bondedReward(reward, "")
		if err != nil {
			return err
		}
		hash, err := desk.SetJurorBond(ctx, amount)
		if err := logSent(log.With().Str("bond", sonic.FormatAmount(amount)).Logger(), hash, err, "juror bond set: cases of jobs created from the next block count it"); err != nil {
			return err
		}
		warnJurorSlack(amount, gross, log)
		return logRelease(ctx, desk, log)
	case jurorUnbond:
		hash, err := desk.Unbond(ctx)
		if err := logSent(log, hash, err, "juror bond cut to zero: new jobs no longer count it"); err != nil {
			return err
		}
		return logRelease(ctx, desk, log)
	case jurorRelease:
		hash, err := desk.ReleaseJurorBond(ctx)
		return logSent(log, hash, err, "released juror bond returned to free stake")
	}
	gross, err := bondedReward(reward, "")
	if err != nil {
		return err
	}
	report, err := desk.Juror(ctx, gross)
	if err != nil {
		return err
	}
	held := 0
	for _, current := range report.Cases {
		held += current.Seats
		logbridge.FromZerolog(log).Info("open jury case",
			logger.Str("job", current.JobID),
			logger.Str("phase", mining.PhaseName(current.Phase)),
			logger.Uint64("round", uint64(current.Round)),
			logger.Int("seats", current.Seats),
			logger.Bool("voteJournaled", current.HasVote),
			logger.Str("seatLock", sonic.FormatAmount(current.SeatLockWei)),
		)
	}
	if report.Stake.ReleasingWei.Sign() > 0 {
		logbridge.FromZerolog(log).Info("juror bond releasing: seats of jobs created before the cut can still lock it",
			logger.Str("releasingBond", sonic.FormatAmount(report.Stake.ReleasingWei)),
			logger.Time("releaseAt", time.Unix(int64(report.Stake.ReleaseAt), 0).UTC()),
		)
	}
	warnJurorSlack(report.Stake.JurorBondWei, gross, log)
	logbridge.FromZerolog(log).Info("juror position",
		logger.Str("reward", sonic.FormatAmount(gross)),
		logger.Str("jurorBond", sonic.FormatAmount(report.Stake.JurorBondWei)),
		logger.Str("seatLock", sonic.FormatAmount(report.SeatLockWei)),
		logger.Uint64("tickets", report.Tickets),
		logger.Str("seatLocked", sonic.FormatAmount(report.Stake.SeatLockedWei)),
		logger.Int("openCases", len(report.Cases)),
		logger.Int("seatsHeld", held),
		logger.Uint64("scannedBlocks", report.ScannedBlocks),
		logger.Int("seatsVoted", report.Voted),
		logger.Int("seatsSeated", report.Seats),
		logger.Str("turnout", turnoutMeaning),
	)
	return nil
}

// warnJurorSlack warns a juror whose bond holds whole seat locks of the reward with less to spare than a claim
// locks at least: a seat of a smaller case then leaves a ticket's remainder that cannot claim.
func warnJurorSlack(bond, gross *big.Int, log zerolog.Logger) {
	slack, floor := mining.JurorBondSlack(bond, gross)
	if bond.Cmp(slack) == 0 || slack.Cmp(floor) >= 0 {
		return
	}
	if bridge := logbridge.FromZerolog(log); bridge.IsEnabled(logger.LevelWarn) {
		bridge.Warn(fmt.Sprintf(jurorSlackWarningFormat, sonic.FormatAmount(bond), sonic.FormatAmount(gross), sonic.FormatAmount(slack), sonic.FormatAmount(floor)),
			logger.Str("jurorBond", sonic.FormatAmount(bond)),
			logger.Str("reward", sonic.FormatAmount(gross)),
			logger.Str("slack", sonic.FormatAmount(slack)),
			logger.Str("claimFloor", sonic.FormatAmount(floor)),
		)
	}
}

// logRelease tells a juror whose bond was cut when the cut can be released.
func logRelease(ctx context.Context, desk *mining.Desk, log zerolog.Logger) error {
	status, err := desk.StakeStatus(ctx, "")
	if err != nil {
		return err
	}
	if status.ReleasingWei.Sign() > 0 {
		logbridge.FromZerolog(log).Info("juror bond releasing: seats of jobs created before the cut can still lock it; dispat miner juror release returns it after releaseAt",
			logger.Str("releasingBond", sonic.FormatAmount(status.ReleasingWei)),
			logger.Time("releaseAt", time.Unix(int64(status.ReleaseAt), 0).UTC()),
		)
	}
	return nil
}

// runVerify prints each deployment check and exits non-zero when one fails.
func runVerify(ctx context.Context, desk *mining.Desk, log zerolog.Logger) error {
	return runVerifyChecks(ctx, desk.VerifyDeployment, log)
}

func runVerifyChecks(ctx context.Context, verify func(context.Context) ([]marketplace.DeploymentCheck, error), log zerolog.Logger) error {
	checks, err := verify(ctx)
	if err != nil {
		return err
	}
	var failed []string
	for _, check := range checks {
		if !check.IsPassed {
			failed = append(failed, check.Name)
			logbridge.FromZerolog(log).Error("deployment check",
				logger.Str("check", check.Name),
				logger.Str("expected", check.Expected),
				logger.Str("found", check.Found),
				logger.Bool("passed", false),
				logger.Str("problem", check.Problem),
			)
			continue
		}
		logbridge.FromZerolog(log).Info("deployment check",
			logger.Str("check", check.Name),
			logger.Str("expected", check.Expected),
			logger.Str("found", check.Found),
			logger.Bool("passed", true),
		)
	}
	if sonic.IsRuntimeBuildTreasuryPaid(checks) {
		logbridge.FromZerolog(log).Info(sonic.BuildTreasuryPaidMessage)
	}
	if len(failed) > 0 {
		return fmt.Errorf(deploymentFailedFormat, len(failed), len(checks), strings.Join(failed, ", "))
	}
	logbridge.FromZerolog(log).Info("the bonded market's deployment matches this build",
		logger.Int("checks", len(checks)),
	)
	return nil
}

// poolRequest is a pool command line: for a job created now at a reward, or for a given job.
type poolRequest struct {
	command, reward string
	words           []string
}

func runPool(ctx context.Context, desk *mining.Desk, request poolRequest, cfg *config.File, project *public.MarketplaceConfig, log zerolog.Logger) error {
	var fallback, job string
	allowShallow := false
	if request.command == sonicMarketplaceCommand {
		fallback = project.Rewards.PerTask
		allowShallow = project.Bonded != nil && project.Bonded.AllowShallowPool
	} else if cfg.Miner.Economics != nil {
		allowShallow = cfg.Miner.Economics.AllowShallowJuryPool
	}
	if len(request.words) == 1 {
		job = request.words[0]
	}
	gross, err := bondedReward(request.reward, fallback)
	if err != nil {
		return err
	}
	report, err := desk.Pool(ctx, gross, job)
	if err != nil {
		return err
	}
	check := report.Check(allowShallow)
	verdict := "deep"
	switch {
	case check != nil:
		verdict = "refused"
	case !report.IsDeep():
		verdict = "shallow, accepted by allowShallowPool"
	}
	logbridge.FromZerolog(log).Info("juror pool",
		logger.Str("seatLock", sonic.FormatAmount(report.SeatLockWei)),
		logger.Uint64("tickets", report.Tickets),
		logger.Uint64("otherTickets", report.Other),
		logger.Uint64("frozenBlock", report.FrozenBlock),
		logger.Uint64("agedBlock", report.AgedBlock),
		logger.Uint64("largestWallet", report.Largest),
		logger.Int("wallets", report.Wallets),
		logger.Int("seatsVoted", report.Voted),
		logger.Int("seatsSeated", report.Seats),
		logger.Str("turnout", turnoutMeaning),
		logger.Str("verdict", verdict),
	)
	if check == nil && report.Seats == 0 {
		logbridge.FromZerolog(log).Warn("no jury has sat yet: the pool's online share is assumed, not measured")
	}
	return check
}

func runCase(ctx context.Context, desk *mining.Desk, words []string, log zerolog.Logger) error {
	action, id := words[0], words[1]
	log = log.With().Str("job", id).Logger()
	var hash string
	var err error
	switch action {
	case bondedStatus:
		return logCase(ctx, desk, id, log)
	case caseClaimSeat:
		tickets, err := desk.ClaimSeats(ctx, id, log)
		if err == nil {
			logbridge.FromZerolog(log).Info("jury seats claimed",
				logger.Any("tickets", tickets),
				logger.Int("seats", len(tickets)),
			)
		}
		return err
	case caseNext:
		step, err := desk.Next(ctx, id)
		if err != nil {
			return err
		}
		if step == "" {
			logbridge.FromZerolog(log).Info("no step of this bonded job is due now")
			return nil
		}
		logbridge.FromZerolog(log).Info("bonded job moved on",
			logger.Str("step", step),
		)
		return nil
	case caseVote:
		var digest string
		if len(words) == 3 {
			digest = words[2]
		}
		hash, err = desk.Vote(ctx, id, digest)
		if digest == "" {
			return logSent(log, hash, err, "journaled juror vote revealed")
		}
		return logSent(log, hash, err, "juror vote committed; its salt is journaled for the reveal")
	case caseChallenge:
		var digest string
		if len(words) == 3 {
			digest = words[2]
		}
		hash, err = desk.Challenge(ctx, id, digest)
	case caseEscalate:
		hash, err = desk.Escalate(ctx, id)
	case caseFinalize:
		hash, err = desk.Finalize(ctx, id)
	case caseExpire:
		hash, err = desk.Expire(ctx, id)
	case caseDraw:
		hash, err = desk.Draw(ctx, id)
	case caseSeat:
		hash, err = desk.Seat(ctx, id)
	case caseRule:
		hash, err = desk.Rule(ctx, id)
	case caseAppeal:
		hash, err = desk.Appeal(ctx, id)
	case caseClose:
		hash, err = desk.CloseCase(ctx, id)
	case caseResolve:
		hash, err = desk.Resolve(ctx, id)
	}
	return logSent(log.With().Str("step", action).Logger(), hash, err, "bonded job step confirmed")
}

func logCase(ctx context.Context, desk *mining.Desk, id string, log zerolog.Logger) error {
	report, err := desk.Case(ctx, id)
	if err != nil {
		return err
	}
	unix := func(at uint64) time.Time { return time.Unix(int64(at), 0).UTC() }
	fields := []logger.Field{
		logger.Str("status", report.Job.Status),
		logger.Str("gross", sonic.FormatAmount(report.Job.RewardWei)),
		logger.Bool("bonded", report.Job.Bonded),
		logger.Hex("paid", report.Job.Result[:]),
		logger.Uint64("head", report.Head),
		logger.Str("next", report.Next),
	}
	if report.ChallengeEnd != 0 {
		fields = append(fields, logger.Time("challengeEnd", unix(report.ChallengeEnd)))
	}
	if report.HasCase {
		fields = append(fields,
			logger.Str("phase", mining.PhaseName(report.Case.Phase)),
			logger.Uint64("round", uint64(report.Case.Round)),
			logger.Uint64("seedBlock", report.Round.DrawBlock),
			logger.Int("seats", len(report.Seats)),
			logger.Bool("unseated", report.Round.IsUnseated),
			logger.Str("fee", sonic.FormatAmount(report.Case.Fee)),
			logger.Hex("verdict", report.Case.Verdict[:]),
		)
		for name, at := range map[string]uint64{"claimEnd": report.Round.ClaimEnd, "commitEnd": report.Round.CommitEnd, "revealEnd": report.Round.RevealEnd, "appealEnd": report.Case.AppealEnd} {
			if at != 0 {
				fields = append(fields, logger.Time(name, unix(at)))
			}
		}
	}
	logbridge.FromZerolog(log).Info("bonded job", fields...)
	seats, err := desk.SeatOutcomes(ctx, report)
	if err != nil {
		return err
	}
	for _, seat := range seats {
		logbridge.FromZerolog(log).Info("jury seat",
			logger.Uint64("round", uint64(seat.Round)),
			logger.Str("juror", seat.Juror),
			logger.Str("vote", seat.Vote),
			logger.Str("outcome", seat.Outcome),
			logger.Bool("decidingRound", seat.IsDecidingSeat),
		)
	}
	return nil
}
