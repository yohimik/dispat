//go:build !tinygo

package mining

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/pkg/models"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

// Refusals of the bonded commands. Each names the state that refuses the step and what changes it.
const (
	// Values: the amount asked, the wallet balance.
	depositBalanceFormat = "stake deposit of %s needs that much in the wallet, which holds %s"
	// Values: the amount asked, the free stake, the locked stake, the juror bond.
	withdrawFreeFormat = "stake request-withdraw of %s exceeds the free stake %s: locked stake (%s) returns when its bonded jobs end, and a juror bond (%s) returns with dispat miner juror unbond, then juror release after the release delay"
	// Values: the unbonding amount, its UTC time.
	immatureWithdrawalFormat = "stake withdraw has nothing to pay yet: %s unbonds at %s"
	nothingToWithdrawError   = "stake withdraw has nothing to pay: request-withdraw free stake first and wait for the unbonding delay"
	// Values: the minimum bond.
	jurorBondMinimumFormat = "juror bond must be at least %s"
	// Values: the bond asked, the increase beyond the releasing bond it takes back, the free stake.
	jurorBondFreeFormat  = "juror bond of %s needs %s of free stake beyond the releasing bond it takes back, and the free stake is %s: deposit first"
	unchangedBondError   = "juror bond already has that value"
	noReleasingBondError = "juror release has nothing to release: a lower bond or juror unbond starts a release"
	// Values: the releasing bond.
	releaseReservedFormat = "juror release of %s waits: open bonded jobs reserve all of the pool's lockable juror bond, and a release never takes the pool below their reservations; it goes once one of them ends"
	// Values: the releasing bond, the UTC time it can be released.
	releaseNotDueFormat = "juror release of %s is due at %s: until then seats of jobs created before the cut can still lock it"
	// Values: the releasing bond, the seat locks.
	releaseLockedFormat = "juror release of %s waits for seats that lock %s: their cases must end first"
	noJurorBondError    = "juror unbond has no bond to return"
	// Values: the job, its status, the statuses the step needs.
	jobStatusFormat = "job %s is %s; this step needs it %s"
	// Values: the job, the end of the challenge window.
	challengeWindowClosedFormat = "the challenge window of job %s closed at %s"
	challengeWindowOpenFormat   = "the challenge window of job %s is open until %s: finalize after it"
	// Values: the job, the phase, the phase the step needs.
	casePhaseFormat = "the case of job %s is %s; this step needs it %s"
	// Values: the seed block, the latest block.
	seedBlockFormat = "the seed block %d is not mined yet (latest %d): draw after it"
	// Values: the job, the deadline.
	notBeforeFormat   = "the case of job %s waits until %s for this step"
	notAfterFormat    = "the case of job %s closed this step at %s"
	appealBarredError = "the appellant cannot sit on its appeal, nor can a ticket that sat in the first round (DispatJury)"
	noTicketsError    = "this juror holds no ticket for the case: its bond before the job was created is below one seat lock, or every ticket of an appeal sat in the first round"
	noSeatError       = "this wallet holds no seat in the current round"
	noVoteError       = "the commit window is open: pass the digest your re-execution produced, or no-inputs"
	// Values: the job.
	noJournaledVoteFormat = "no vote of this signer is journaled for job %s: it committed none from this machine"
	notEscalatableError   = "escalate needs an open bonded job whose disclosed digests disagree past the disclosure deadline"
	// Values: the job, its expiry.
	jobExpiryFormat = "job %s expires at %s"
	// Values: the job.
	firstRoundJurorFormat = "this wallet sat in the first round of job %s and cannot appeal it"
	// Values: the raw digest.
	invalidDigestFormat = "digest %q must be 32 bytes of hex or no-inputs"
	// NoInputsVote is the vote word for a juror that found no offer hashing to the recipe.
	NoInputsVote   = "no-inputs"
	utcTimeLayout  = time.RFC3339
	nothingDueStep = ""
)

// Desk carries out the bonded commands a person types, with the signer of the miner or of the project. Every
// step first checks the state that would make the contract refuse it, so a refusal names its reason and costs
// no gas.
type Desk struct {
	market *marketplace
}

// OpenMinerDesk signs with the miner's key; the miner's bonds are bounded per job by one challenge and one appeal.
func OpenMinerDesk(ctx context.Context, cfg *models.MinerConfig, log zerolog.Logger, factories ...marketapi.Factoryx) (*Desk, error) {
	if err := CheckBondedMode(); err != nil {
		return nil, err
	}
	chain, err := MinerChain(ctx, cfg, log, factories...)
	if err != nil {
		return nil, err
	}
	return &Desk{market: chain.(*marketplace)}, nil
}

// OpenProjectDesk signs with the project's key; its bonds count against rewards.maximumPerRun of the job's run,
// like its rewards.
func OpenProjectDesk(ctx context.Context, cfg *models.MarketplaceConfig, log zerolog.Logger, factories ...marketapi.Factoryx) (*Desk, error) {
	if err := CheckBondedMode(); err != nil {
		return nil, err
	}
	chain, err := OpenChain(ctx, cfg, log, factories...)
	if err != nil {
		return nil, err
	}
	return &Desk{market: chain.(*marketplace)}, nil
}

func (d *Desk) Close() { d.market.Close() }

func formatTime(unix uint64) string { return time.Unix(int64(unix), 0).UTC().Format(utcTimeLayout) }

func (d *Desk) DepositStake(ctx context.Context, wei *big.Int) (string, error) {
	if err := d.market.client.CheckDeployment(ctx); err != nil {
		return "", err
	}
	balance, err := d.market.client.Balance(ctx)
	if err != nil {
		return "", err
	}
	if wei.Cmp(balance) > 0 {
		return "", fmt.Errorf(depositBalanceFormat, formatAmount(wei), formatAmount(balance))
	}
	return d.market.client.DepositStake(ctx, wei)
}

func (d *Desk) StakeStatus(ctx context.Context, wallet string) (marketapi.StakeView, error) {
	return d.market.client.StakeStatus(ctx, wallet)
}

func (d *Desk) RequestStakeWithdrawal(ctx context.Context, wei *big.Int) (string, error) {
	status, err := d.StakeStatus(ctx, "")
	if err != nil {
		return "", err
	}
	if wei.Cmp(status.FreeWei) > 0 {
		return "", fmt.Errorf(withdrawFreeFormat, formatAmount(wei), formatAmount(status.FreeWei), formatAmount(status.LockedWei), formatAmount(status.JurorBondWei))
	}
	return d.market.client.RequestStakeWithdrawal(ctx, wei)
}

// WithdrawStake pays matured unbonding stake and every credited fee, bounty and returned bond.
func (d *Desk) WithdrawStake(ctx context.Context, recipient string) (string, error) {
	status, err := d.StakeStatus(ctx, "")
	if err != nil {
		return "", err
	}
	isMatured := status.UnbondingWei.Sign() > 0 && unixNow() >= status.UnbondingAt
	if !isMatured && status.CreditWei.Sign() == 0 {
		if status.UnbondingWei.Sign() > 0 {
			return "", fmt.Errorf(immatureWithdrawalFormat, formatAmount(status.UnbondingWei), formatTime(status.UnbondingAt))
		}
		return "", errors.New(nothingToWithdrawError)
	}
	return d.market.client.WithdrawStake(ctx, recipient)
}

// SetJurorBond moves stake between free stake and the juror bond; a case counts the bond as it stood before its
// job was created.
func (d *Desk) SetJurorBond(ctx context.Context, wei *big.Int) (string, error) {
	status, err := d.StakeStatus(ctx, "")
	if err != nil {
		return "", err
	}
	switch {
	case wei.Cmp(status.JurorBondWei) == 0:
		return "", errors.New(unchangedBondError)
	case wei.Sign() > 0 && wei.Cmp(status.MinimumJurorWei) < 0:
		return "", fmt.Errorf(jurorBondMinimumFormat, formatAmount(status.MinimumJurorWei))
	}
	// A rise takes the releasing bond back first; a cut starts a release and never needs free stake.
	increase := new(big.Int).Sub(wei, status.JurorBondWei)
	if increase.Sign() > 0 {
		if err := d.market.client.CheckDeployment(ctx); err != nil {
			return "", err
		}
	}
	if increase.Sub(increase, status.ReleasingWei).Cmp(status.FreeWei) > 0 {
		return "", fmt.Errorf(jurorBondFreeFormat, formatAmount(wei), formatAmount(increase), formatAmount(status.FreeWei))
	}
	return d.market.client.SetJurorBond(ctx, wei)
}

// ReleaseJurorBond returns a cut juror bond to free stake once its release delay has passed and no seat locks it.
func (d *Desk) ReleaseJurorBond(ctx context.Context) (string, error) {
	status, err := d.StakeStatus(ctx, "")
	if err != nil {
		return "", err
	}
	if status.ReleasingWei.Sign() == 0 {
		return "", errors.New(noReleasingBondError)
	}
	if unixNow() < status.ReleaseAt {
		return "", fmt.Errorf(releaseNotDueFormat, formatAmount(status.ReleasingWei), formatTime(status.ReleaseAt))
	}
	if new(big.Int).Add(status.JurorBondWei, status.ReleasingWei).Cmp(status.SeatLockedWei) <= 0 {
		return "", fmt.Errorf(releaseLockedFormat, formatAmount(status.ReleasingWei), formatAmount(status.SeatLockedWei))
	}
	releasable, err := d.market.client.ReleasableBond(ctx)
	if err != nil {
		return "", err
	}
	if releasable.Sign() == 0 {
		return "", fmt.Errorf(releaseReservedFormat, formatAmount(status.ReleasingWei))
	}
	return d.market.client.ReleaseJurorBond(ctx)
}

// Unbond returns the whole juror bond to free stake.
func (d *Desk) Unbond(ctx context.Context) (string, error) {
	status, err := d.StakeStatus(ctx, "")
	if err != nil {
		return "", err
	}
	if status.JurorBondWei.Sign() == 0 {
		return "", errors.New(noJurorBondError)
	}
	return d.SetJurorBond(ctx, new(big.Int))
}

// VerifyDeployment reads every deployment check of the configured bonded market.
func (d *Desk) VerifyDeployment(ctx context.Context) ([]marketapi.DeploymentCheck, error) {
	return d.market.client.VerifyDeployment(ctx)
}

// Pool measures the juror pool for a reward: for a job created now, or with a job ID for that job, outside its
// client and miners.
func (d *Desk) Pool(ctx context.Context, gross *big.Int, id string) (PoolReport, error) {
	if id == "" {
		signer, err := d.market.client.Address()
		if err != nil {
			return PoolReport{}, err
		}
		return d.market.pool(ctx, gross, 0, signer)
	}
	r, err := d.Case(ctx, id)
	if err != nil {
		return PoolReport{}, err
	}
	created, err := d.market.client.CreatedBlock(ctx, r.hash())
	if err != nil {
		return PoolReport{}, err
	}
	return d.market.pool(ctx, r.Job.RewardWei, created, r.Job.Client)
}

// JurorBondSlack is what a juror bond holds beyond whole seat locks of a reward, and the least such slack worth
// holding: DispatJury.claimSeat locks what is free down to the absence charge (three fees), so after a smaller case's seat locked part of
// a ticket, the rest claims again only when the slack covers the floor. Slack below it is worthless.
func JurorBondSlack(bond, gross *big.Int) (slack, floor *big.Int) {
	lock := seatLock(gross)
	floor = new(big.Int).Mul(new(big.Int).Div(lock, big.NewInt(jurorLockMultiple)), big.NewInt(seatClaimFloorFeeCount))
	return new(big.Int).Mod(bond, lock), floor
}

// JurorCase is one open case and the seats this wallet holds in its current round.
type JurorCase struct {
	JobID       string
	Phase       marketapi.CasePhase
	Round       uint8
	Seats       int
	HasVote     bool
	SeatLockWei *big.Int
}

// JurorReport is a juror's position: its stake, the tickets its bond buys at a reward's seat lock, its open cases
// and the turnout of past juries.
type JurorReport struct {
	Stake         marketapi.StakeView
	SeatLockWei   *big.Int
	Tickets       uint64
	Cases         []JurorCase
	Seats, Voted  int
	ScannedBlocks uint64
}

// Juror reports the signer's juror position for a reward. Open cases are read from the seeds of the latest
// blocks allowed by the selected profile and from the journaled votes.
func (d *Desk) Juror(ctx context.Context, gross *big.Int) (JurorReport, error) {
	client := d.market.client
	stake, err := client.StakeStatus(ctx, "")
	if err != nil {
		return JurorReport{}, err
	}
	lookback := d.market.MiningTiming().DutyLookbackBlocks
	report := JurorReport{Stake: stake, SeatLockWei: seatLock(gross), ScannedBlocks: lookback}
	if tickets := new(big.Int).Div(stake.JurorBondWei, report.SeatLockWei); tickets.IsUint64() {
		report.Tickets = tickets.Uint64()
	}
	head, err := client.Head(ctx)
	if err != nil {
		return JurorReport{}, err
	}
	seeded, err := client.SeededCases(ctx, head-min(head, lookback), head)
	if err != nil {
		return JurorReport{}, err
	}
	votes, err := client.PendingVotes(ctx)
	if err != nil {
		return JurorReport{}, err
	}
	ids := map[string]bool{}
	for _, round := range seeded {
		ids[round.JobID] = false
	}
	for _, vote := range votes {
		ids[vote.JobID] = true
	}
	wallet, err := client.Address()
	if err != nil {
		return JurorReport{}, err
	}
	for id, hasVote := range ids {
		current, err := client.Case(ctx, id)
		if err != nil {
			return JurorReport{}, err
		}
		if phase := current.Phase; phase == marketapi.CaseFinal || phase == marketapi.CaseNone {
			continue
		}
		seats, err := client.Seats(ctx, id, current.Round)
		if err != nil {
			return JurorReport{}, err
		}
		held := 0
		for _, seat := range seats {
			if strings.EqualFold(seat, wallet) {
				held++
			}
		}
		report.Cases = append(report.Cases, JurorCase{JobID: id, Phase: current.Phase, Round: current.Round, Seats: held, HasVote: hasVote,
			SeatLockWei: new(big.Int).Mul(current.Fee, big.NewInt(jurorLockMultiple))})
	}
	slices.SortFunc(report.Cases, func(a, b JurorCase) int { return strings.Compare(a.JobID, b.JobID) })
	turnout, err := client.Turnout(ctx)
	if err != nil {
		return JurorReport{}, err
	}
	report.Seats, report.Voted = finalTurnout(turnout, unixNow())
	return report, nil
}

// CaseReport is a bonded job and, once disputed, its case: what a person needs to decide the next step.
type CaseReport struct {
	Job          marketapi.JobView
	ChallengeEnd uint64
	HasCase      bool
	Case         marketapi.CaseView
	Round        marketapi.RoundView
	Seats        []string
	Head         uint64
	// Next is the permissionless step due now, if any: what the next command would send.
	Next string
}

// PhaseName names a case phase for people.
func PhaseName(phase marketapi.CasePhase) string {
	names := [...]string{"none", "seeding", "claiming", "voting", "ruled", "final"}
	if int(phase) < len(names) {
		return names[phase]
	}
	return "unknown"
}

func (d *Desk) Case(ctx context.Context, id string) (CaseReport, error) {
	client := d.market.client
	job, err := client.Job(ctx, id)
	if err != nil {
		return CaseReport{}, err
	}
	report := CaseReport{Job: job}
	hash := job.ID
	if report.ChallengeEnd, err = client.ChallengeEnd(ctx, hash); err != nil {
		return CaseReport{}, err
	}
	if report.Head, err = client.Head(ctx); err != nil {
		return CaseReport{}, err
	}
	if report.Case, err = client.Case(ctx, hash); err != nil {
		return CaseReport{}, err
	}
	report.HasCase = report.Case.Phase != marketapi.CaseNone
	if report.HasCase {
		if report.Round, err = client.JuryRound(ctx, hash, report.Case.Round); err != nil {
			return CaseReport{}, err
		}
		if report.Seats, err = client.Seats(ctx, hash, report.Case.Round); err != nil {
			return CaseReport{}, err
		}
	}
	report.Next = report.dueWithSeedLookup(unixNow(), d.market.MiningTiming().SeedLookupBlocks)
	return report, nil
}

// due names the permissionless step the chain accepts at the given time, as Advance would send it.
func (r CaseReport) due(at uint64) string {
	return r.dueWithSeedLookup(at, legacyMiningTiming.SeedLookupBlocks)
}

func (r CaseReport) dueWithSeedLookup(at, lookupBlocks uint64) string {
	switch r.Job.Status {
	case jobStatusOpen:
		if at >= r.Job.ExpiresAt {
			return "expire"
		}
	case jobStatusChallengeable, jobStatusSilenced:
		if r.ChallengeEnd != 0 && at >= r.ChallengeEnd {
			return "finalize"
		}
	case jobStatusDisputed:
		return r.dueInCase(at, lookupBlocks)
	}
	return nothingDueStep
}

func (r CaseReport) dueInCase(at, lookupBlocks uint64) string {
	switch r.Case.Phase {
	case marketapi.CaseSeeding:
		if step := seedStepWithin(r.Head, at, r.Round, lookupBlocks); step != nothingDueStep {
			return step
		}
	case marketapi.CaseClaiming:
		if at >= r.Round.ClaimEnd {
			return "seat"
		}
	case marketapi.CaseVoting:
		if at >= r.Round.RevealEnd {
			return "rule"
		}
	case marketapi.CaseRuled:
		if at >= r.Case.AppealEnd {
			return "close"
		}
	case marketapi.CaseFinal:
		if at >= r.Case.AppealEnd {
			return "resolve"
		}
	}
	return nothingDueStep
}

func requireStatus(job marketapi.JobView, statuses ...string) error {
	if slices.Contains(statuses, job.Status) {
		return nil
	}
	return fmt.Errorf(jobStatusFormat, job.ID, job.Status, strings.Join(statuses, " or "))
}

func requirePhase(r CaseReport, phase marketapi.CasePhase) error {
	if err := requireStatus(r.Job, jobStatusDisputed); err != nil {
		return err
	}
	if r.Case.Phase != phase {
		return fmt.Errorf(casePhaseFormat, r.Job.ID, PhaseName(r.Case.Phase), PhaseName(phase))
	}
	return nil
}

func notBefore(r CaseReport, deadline uint64) error {
	if unixNow() < deadline {
		return fmt.Errorf(notBeforeFormat, r.Job.ID, formatTime(deadline))
	}
	return nil
}

func notAfter(r CaseReport, deadline uint64) error {
	if unixNow() >= deadline {
		return fmt.Errorf(notAfterFormat, r.Job.ID, formatTime(deadline))
	}
	return nil
}

func (r CaseReport) hash() string { return r.Job.ID }

// Challenge bonds the first jury's fees against the paid digest inside the challenge window. A project keeps an
// appeal bond besides it and journals the challenge first, with the digest its own run produced when given, so
// its duty appeals a ruling that upholds the paid digest.
func (d *Desk) Challenge(ctx context.Context, id, digest string) (string, error) {
	r, err := d.Case(ctx, id)
	if err != nil {
		return "", err
	}
	if err := requireStatus(r.Job, jobStatusChallengeable, jobStatusSilenced); err != nil {
		return "", err
	}
	if unixNow() >= r.ChallengeEnd {
		return "", fmt.Errorf(challengeWindowClosedFormat, r.Job.ID, formatTime(r.ChallengeEnd))
	}
	var own [32]byte
	if digest != "" {
		if own, err = parseVote(digest); err != nil {
			return "", err
		}
	}
	if d.market.rewardBudget != nil {
		records, err := d.market.BondedRecords(ctx)
		if err != nil {
			return "", err
		}
		if _, isJournaled := records[r.Job.ID]; !isJournaled {
			if err := d.market.RememberBonded(ctx, r.Job.ID, bondedRecord{Challenged: (*[32]byte)(&own)}); err != nil {
				return "", err
			}
		}
	}
	return d.market.challenge(ctx, r.Job.ID)
}

func (d *Desk) Finalize(ctx context.Context, id string) (string, error) {
	r, err := d.Case(ctx, id)
	if err != nil {
		return "", err
	}
	if err := requireStatus(r.Job, jobStatusChallengeable, jobStatusSilenced); err != nil {
		return "", err
	}
	if unixNow() < r.ChallengeEnd {
		return "", fmt.Errorf(challengeWindowOpenFormat, r.Job.ID, formatTime(r.ChallengeEnd))
	}
	return d.market.client.Finalize(d.market.budget(ctx, r.Job), r.hash())
}

// Escalate sends an open job whose disclosed digests disagree to the jury; the contract decides whether they do.
func (d *Desk) Escalate(ctx context.Context, id string) (string, error) {
	r, err := d.Case(ctx, id)
	if err != nil {
		return "", err
	}
	if err := requireStatus(r.Job, jobStatusOpen); err != nil {
		return "", err
	}
	hash, err := d.market.client.Escalate(d.market.budget(ctx, r.Job), r.hash())
	if err != nil {
		return "", errors.Join(errors.New(notEscalatableError), err)
	}
	return hash, nil
}

func (d *Desk) Expire(ctx context.Context, id string) (string, error) {
	r, err := d.Case(ctx, id)
	if err != nil {
		return "", err
	}
	if err := requireStatus(r.Job, jobStatusOpen); err != nil {
		return "", err
	}
	if unixNow() < r.Job.ExpiresAt {
		return "", fmt.Errorf(jobExpiryFormat, r.Job.ID, formatTime(r.Job.ExpiresAt))
	}
	return d.market.client.Expire(d.market.budget(ctx, r.Job), r.hash())
}

// Draw records the seed of the current round once its seed block is mined; past the blockhash horizon the same
// call schedules a new seed block.
func (d *Desk) Draw(ctx context.Context, id string) (string, error) {
	r, err := d.Case(ctx, id)
	if err != nil {
		return "", err
	}
	if err := requirePhase(r, marketapi.CaseSeeding); err != nil {
		return "", err
	}
	if seedStepWithin(r.Head, unixNow(), r.Round, d.market.MiningTiming().SeedLookupBlocks) == nothingDueStep {
		return "", fmt.Errorf(seedBlockFormat, r.Round.DrawBlock, r.Head)
	}
	return d.market.client.Draw(d.market.budget(ctx, r.Job), r.hash())
}

// ClaimSeats claims the signer's lowest tickets of the current round, at most the jury's size, and reports the
// tickets seated. A ticket that lower keys already beat is skipped.
func (d *Desk) ClaimSeats(ctx context.Context, id string, log zerolog.Logger) ([]uint64, error) {
	r, err := d.Case(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := requirePhase(r, marketapi.CaseClaiming); err != nil {
		return nil, err
	}
	if err := notAfter(r, r.Round.ClaimEnd); err != nil {
		return nil, err
	}
	wallet, err := d.market.client.Address()
	if err != nil {
		return nil, err
	}
	if d.market.isAppealBarred(r.Case, wallet) {
		return nil, errors.New(appealBarredError)
	}
	seats := jurySize
	if r.Case.Round == 1 {
		seats = appealSize
	}
	ctx = d.market.budget(ctx, r.Job)
	tickets, err := d.market.client.BestTickets(ctx, r.hash(), r.Case.Round, new(big.Int).Mul(r.Case.Fee, big.NewInt(jurorLockMultiple)), seats)
	if err != nil {
		return nil, err
	}
	if len(tickets) == 0 {
		return nil, errors.New(noTicketsError)
	}
	var claimed []uint64
	var failure error
	for _, ticket := range tickets {
		if _, err := d.market.client.ClaimSeat(ctx, r.hash(), ticket); err != nil {
			log.Debug().Err(err).Uint64("ticket", ticket).Msg("ticket not seated")
			failure = err
			continue
		}
		claimed = append(claimed, ticket)
	}
	if len(claimed) == 0 {
		return nil, failure
	}
	return claimed, nil
}

func (d *Desk) Seat(ctx context.Context, id string) (string, error) {
	r, err := d.Case(ctx, id)
	if err != nil {
		return "", err
	}
	if err := requirePhase(r, marketapi.CaseClaiming); err != nil {
		return "", err
	}
	if err := notBefore(r, r.Round.ClaimEnd); err != nil {
		return "", err
	}
	return d.market.client.SeatJury(d.market.budget(ctx, r.Job), r.hash())
}

// Vote commits the given digest while commits are open and reveals the journaled vote once they have closed. The
// salt is journaled before the commitment is signed, so a repeated or restarted vote reveals the same digest.
func (d *Desk) Vote(ctx context.Context, id, digest string) (string, error) {
	r, err := d.Case(ctx, id)
	if err != nil {
		return "", err
	}
	if err := requirePhase(r, marketapi.CaseVoting); err != nil {
		return "", err
	}
	wallet, err := d.market.client.Address()
	if err != nil {
		return "", err
	}
	if !slices.ContainsFunc(r.Seats, func(seat string) bool { return strings.EqualFold(seat, wallet) }) {
		return "", errors.New(noSeatError)
	}
	ctx = d.market.budget(ctx, r.Job)
	if unixNow() < r.Round.CommitEnd {
		if digest == "" {
			return "", errors.New(noVoteError)
		}
		value, err := parseVote(digest)
		if err != nil {
			return "", err
		}
		return d.market.client.CommitVote(ctx, r.hash(), r.Case.Round, value)
	}
	if err := notAfter(r, r.Round.RevealEnd); err != nil {
		return "", err
	}
	votes, err := d.market.client.PendingVotes(ctx)
	if err != nil {
		return "", err
	}
	if !slices.ContainsFunc(votes, func(vote marketapi.VoteRecord) bool { return vote.JobID == r.hash() && vote.Round == r.Case.Round }) {
		return "", fmt.Errorf(noJournaledVoteFormat, r.Job.ID)
	}
	return d.market.client.RevealVote(ctx, r.hash())
}

func parseVote(raw string) ([32]byte, error) {
	if raw == NoInputsVote {
		return noInputsDigest, nil
	}
	value := strings.TrimPrefix(raw, "0x")
	digest, err := parseWireDigest(value)
	if err != nil {
		return [32]byte{}, fmt.Errorf(invalidDigestFormat, raw)
	}
	return digest, nil
}

func (d *Desk) Rule(ctx context.Context, id string) (string, error) {
	r, err := d.Case(ctx, id)
	if err != nil {
		return "", err
	}
	if err := requirePhase(r, marketapi.CaseVoting); err != nil {
		return "", err
	}
	if err := notBefore(r, r.Round.RevealEnd); err != nil {
		return "", err
	}
	return d.market.client.Rule(d.market.budget(ctx, r.Job), r.hash())
}

// Appeal bonds the appeal jury's fees against a first-round ruling.
func (d *Desk) Appeal(ctx context.Context, id string) (string, error) {
	r, err := d.Case(ctx, id)
	if err != nil {
		return "", err
	}
	if err := requirePhase(r, marketapi.CaseRuled); err != nil {
		return "", err
	}
	if err := notAfter(r, r.Case.AppealEnd); err != nil {
		return "", err
	}
	wallet, err := d.market.client.Address()
	if err != nil {
		return "", err
	}
	if slices.ContainsFunc(r.Seats, func(seat string) bool { return strings.EqualFold(seat, wallet) }) {
		return "", fmt.Errorf(firstRoundJurorFormat, r.Job.ID)
	}
	return d.market.client.Appeal(d.market.budget(ctx, r.Job), r.hash())
}

func (d *Desk) CloseCase(ctx context.Context, id string) (string, error) {
	r, err := d.Case(ctx, id)
	if err != nil {
		return "", err
	}
	if err := requirePhase(r, marketapi.CaseRuled); err != nil {
		return "", err
	}
	if err := notBefore(r, r.Case.AppealEnd); err != nil {
		return "", err
	}
	return d.market.client.CloseCase(d.market.budget(ctx, r.Job), r.hash())
}

// Resolve pays the final verdict out of the job.
func (d *Desk) Resolve(ctx context.Context, id string) (string, error) {
	r, err := d.Case(ctx, id)
	if err != nil {
		return "", err
	}
	if err := requirePhase(r, marketapi.CaseFinal); err != nil {
		return "", err
	}
	if err := notBefore(r, r.Case.AppealEnd); err != nil {
		return "", err
	}
	return d.market.client.Resolve(d.market.budget(ctx, r.Job), r.hash())
}

// Next sends whichever permissionless step is due, as the duty loops do, and reports it, or none.
func (d *Desk) Next(ctx context.Context, id string) (string, error) {
	r, err := d.Case(ctx, id)
	if err != nil {
		return "", err
	}
	return d.market.Advance(ctx, r.Job.ID)
}
