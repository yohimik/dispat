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
	"github.com/yohimik/dispat/services/dispat/internal/mining"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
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
	command, group, words := inv.args[0], inv.args[sonicActionIndex], inv.args[sonicActionIndex+1:]
	if usage, ok := bondedUsage(command, group, words); !ok {
		return errors.New(usage)
	}
	if err := mining.CheckBondedMode(); err != nil {
		return err
	}
	if cfg == nil {
		return errors.New(missingSonicConfig)
	}
	if group == bondedDutyGroup {
		if project == nil || project.Sonic == nil {
			return errors.New(missingSonicConfig)
		}
		return mining.ServeClientDuty(ctx, project, log)
	}
	desk, err := openDesk(ctx, command, cfg, project, log)
	if err != nil {
		return err
	}
	defer desk.Close()
	log.Debug().Str("command", command).Str("group", group).Strs("words", words).Msg("bonded command")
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
		return mining.OpenMinerDesk(ctx, cfg.Miner, log)
	}
	if project == nil || project.Sonic == nil || project.Rewards == nil {
		return nil, errors.New(missingSonicConfig)
	}
	return mining.OpenProjectDesk(ctx, project, log)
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
		log.Info().Str("transaction", hash).Msg(message)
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
	event := log.Info().Str("wallet", status.Address).Str("free", sonic.FormatAmount(status.FreeWei)).Str("locked", sonic.FormatAmount(status.LockedWei)).
		Str("unbonding", sonic.FormatAmount(status.UnbondingWei)).Str("credits", sonic.FormatAmount(status.CreditWei)).Str("jurorBond", sonic.FormatAmount(status.JurorBondWei)).
		Str("seatLocked", sonic.FormatAmount(status.SeatLockedWei)).Str("unbondingDelay", (time.Duration(status.UnbondingSeconds)*time.Second).String()).
		Str("releasingBond", sonic.FormatAmount(status.ReleasingWei))
	if status.UnbondingWei.Sign() > 0 {
		event = event.Time("unbondsAt", time.Unix(int64(status.UnbondingAt), 0).UTC())
	}
	if status.ReleasingWei.Sign() > 0 {
		event = event.Time("releaseAt", time.Unix(int64(status.ReleaseAt), 0).UTC())
	}
	event.Msg("Sonic stake")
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
		log.Info().Str("job", current.JobID).Str("phase", mining.PhaseName(current.Phase)).Uint8("round", current.Round).Int("seats", current.Seats).
			Bool("voteJournaled", current.HasVote).Str("seatLock", sonic.FormatAmount(current.SeatLockWei)).Msg("open jury case")
	}
	if report.Stake.ReleasingWei.Sign() > 0 {
		log.Info().Str("releasingBond", sonic.FormatAmount(report.Stake.ReleasingWei)).Time("releaseAt", time.Unix(int64(report.Stake.ReleaseAt), 0).UTC()).
			Msg("juror bond releasing: seats of jobs created before the cut can still lock it")
	}
	warnJurorSlack(report.Stake.JurorBondWei, gross, log)
	log.Info().Str("reward", sonic.FormatAmount(gross)).Str("jurorBond", sonic.FormatAmount(report.Stake.JurorBondWei)).Str("seatLock", sonic.FormatAmount(report.SeatLockWei)).
		Uint64("tickets", report.Tickets).Str("seatLocked", sonic.FormatAmount(report.Stake.SeatLockedWei)).Int("openCases", len(report.Cases)).Int("seatsHeld", held).
		Uint64("scannedBlocks", report.ScannedBlocks).Int("seatsVoted", report.Voted).Int("seatsSeated", report.Seats).Str("turnout", turnoutMeaning).Msg("juror position")
	return nil
}

// warnJurorSlack warns a juror whose bond holds whole seat locks of the reward with less to spare than a claim
// locks at least: a seat of a smaller case then leaves a ticket's remainder that cannot claim.
func warnJurorSlack(bond, gross *big.Int, log zerolog.Logger) {
	slack, floor := mining.JurorBondSlack(bond, gross)
	if bond.Cmp(slack) == 0 || slack.Cmp(floor) >= 0 {
		return
	}
	log.Warn().Str("jurorBond", sonic.FormatAmount(bond)).Str("reward", sonic.FormatAmount(gross)).Str("slack", sonic.FormatAmount(slack)).Str("claimFloor", sonic.FormatAmount(floor)).
		Msgf(jurorSlackWarningFormat, sonic.FormatAmount(bond), sonic.FormatAmount(gross), sonic.FormatAmount(slack), sonic.FormatAmount(floor))
}

// logRelease tells a juror whose bond was cut when the cut can be released.
func logRelease(ctx context.Context, desk *mining.Desk, log zerolog.Logger) error {
	status, err := desk.StakeStatus(ctx, "")
	if err != nil {
		return err
	}
	if status.ReleasingWei.Sign() > 0 {
		log.Info().Str("releasingBond", sonic.FormatAmount(status.ReleasingWei)).Time("releaseAt", time.Unix(int64(status.ReleaseAt), 0).UTC()).
			Msg("juror bond releasing: seats of jobs created before the cut can still lock it; dispat miner juror release returns it after releaseAt")
	}
	return nil
}

// runVerify prints each deployment check and exits non-zero when one fails.
func runVerify(ctx context.Context, desk *mining.Desk, log zerolog.Logger) error {
	checks, err := desk.VerifyDeployment(ctx)
	if err != nil {
		return err
	}
	var failed []string
	for _, check := range checks {
		if !check.IsPassed {
			failed = append(failed, check.Name)
			log.Error().Str("check", check.Name).Str("expected", check.Expected).Str("found", check.Found).Bool("passed", false).Str("problem", check.Problem).Msg("deployment check")
			continue
		}
		log.Info().Str("check", check.Name).Str("expected", check.Expected).Str("found", check.Found).Bool("passed", true).Msg("deployment check")
	}
	note, err := sonic.NoteTreasury(checks)
	if err != nil {
		return err
	}
	if note.IsShown {
		log.Info().Str("treasury", note.Treasury.Hex()).Bool("buildTreasury", note.IsBuildTreasury).Msg(note.Message())
	}
	if len(failed) > 0 {
		return fmt.Errorf(deploymentFailedFormat, len(failed), len(checks), strings.Join(failed, ", "))
	}
	log.Info().Int("checks", len(checks)).Msg("the bonded market's deployment matches this build")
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
	log.Info().Str("seatLock", sonic.FormatAmount(report.SeatLockWei)).Uint64("tickets", report.Tickets).Uint64("otherTickets", report.Other).
		Uint64("frozenBlock", report.FrozenBlock).Uint64("agedBlock", report.AgedBlock).
		Uint64("largestWallet", report.Largest).Int("wallets", report.Wallets).Int("seatsVoted", report.Voted).
		Int("seatsSeated", report.Seats).Str("turnout", turnoutMeaning).Str("verdict", verdict).Msg("juror pool")
	if check == nil && report.Seats == 0 {
		log.Warn().Msg("no jury has sat yet: the pool's online share is assumed, not measured")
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
			log.Info().Interface("tickets", tickets).Int("seats", len(tickets)).Msg("jury seats claimed")
		}
		return err
	case caseNext:
		step, err := desk.Next(ctx, id)
		if err != nil {
			return err
		}
		if step == "" {
			log.Info().Msg("no step of this bonded job is due now")
			return nil
		}
		log.Info().Str("step", step).Msg("bonded job moved on")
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
	event := log.Info().Str("status", report.Job.Status).Str("gross", sonic.FormatAmount(report.Job.RewardWei)).Bool("bonded", report.Job.Bonded).
		Hex("paid", report.Job.Result[:]).Uint64("head", report.Head).Str("next", report.Next)
	if report.ChallengeEnd != 0 {
		event = event.Time("challengeEnd", unix(report.ChallengeEnd))
	}
	if report.HasCase {
		event = event.Str("phase", mining.PhaseName(sonic.CasePhase(report.Case.Phase))).Uint8("round", report.Case.Round).Uint64("seedBlock", report.Round.DrawBlock).
			Int("seats", len(report.Seats)).Bool("unseated", report.Round.IsUnseated).Str("fee", sonic.FormatAmount(report.Case.Fee)).Hex("verdict", report.Case.Verdict[:])
		for name, at := range map[string]uint64{"claimEnd": report.Round.ClaimEnd, "commitEnd": report.Round.CommitEnd, "revealEnd": report.Round.RevealEnd, "appealEnd": report.Case.AppealEnd} {
			if at != 0 {
				event = event.Time(name, unix(at))
			}
		}
	}
	event.Msg("bonded job")
	seats, err := desk.SeatOutcomes(ctx, report)
	if err != nil {
		return err
	}
	for _, seat := range seats {
		log.Info().Uint8("round", seat.Round).Str("juror", seat.Juror).Str("vote", seat.Vote).Str("outcome", seat.Outcome).
			Bool("decidingRound", seat.IsDecidingSeat).Msg("jury seat")
	}
	return nil
}
