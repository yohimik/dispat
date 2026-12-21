//go:build !tinygo

package mining

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
)

const (
	// Values: the reward, the bond reserve, what the run budget has left, the wallet balance.
	postingReserveFormat = "a bonded job of %s is posted only with %s more for a challenge and an appeal of it: rewards.maximumPerRun has %s left for this run and the wallet holds %s"
	// Values: the challenge bond, the appeal bond, what the run budget has left, the wallet balance.
	challengeReserveFormat = "a challenge bonds %s and keeps %s for an appeal of a ruling that upholds the paid digest: rewards.maximumPerRun has %s left for this run and the wallet holds %s"
	invalidOfferError      = "announced bonded offer does not hash to the job's recipe"
	// Value: the decoding error.
	invalidExposureLedgerFormat = "the miner's journal of bonded jobs per client is invalid: %w"
	// A pool check asks for this many dependable seat-equivalents outside the parties, none above a tenth of them.
	minimumPoolTickets = 64
	// blockhashHorizonBlocks is how far back the EVM serves a block hash: a later draw reschedules the seed.
	blockhashHorizonBlocks = 256
	seedDrawStep           = "draw"
	seedRescheduleStep     = "reschedule"
	seedLapseStep          = "lapse"
	// Values: the reserve, the bonded jobs it covers, the wallet balance.
	appealReserveFormat = "a bonded miner keeps an appeal bond per open bonded job in its wallet, %s for %d jobs with this one; it holds %s"
	// Below this many tickets no override offers or accepts a bonded job.
	hardPoolTickets    = 32
	maximumWalletShare = 10
	// Bond that is not dependable (it arrived shortly before the job or left since, and may return only to claim
	// a seat) may be at most a quarter of the dependable tickets: a hostile share of the seated pool then stays
	// at or below 1/5, under the 0.34 break-even of a false challenge at 70 % honest turnout.
	positionedShareDenominator = 4
	// dependableBondAge is how old bond must be at a job's creation to count as dependable. Three days exceed the
	// longest challenge window (72 h), so no bond placed after a job was disclosed is dependable for a job created
	// within its window; with the 21-day unbonding, bond positioned for one job is held at least 24 days. Longer
	// ages slow new jurors; three days keep a new juror dependable well inside one unbonding period.
	dependableBondAge = 72 * time.Hour
	// Values: dependable tickets, the aged block, the other tickets, the largest wallet, the seat lock, voted and
	// seated seats of past juries.
	shallowPoolFormat = "the juror pool for this job holds %d dependable seat-equivalents outside its parties (bonded since block %d, at its creation and now) and %d more that are not, the largest wallet %d, at a %s seat lock; past juries had %d of %d seated seats reveal a vote (seats, not tickets claimed): a bonded job needs 64 dependable, the rest at most a quarter of them, no wallet above a tenth and 9/10 of seats voting (allowShallowPool lowers only the 64, to 32)"
	// seatClaimFloorFeeCount is DispatJury.ABSENCE_MULTIPLE: a claim locks what is free down to this many juror
	// fees, the absence charge, so every seat can pay it.
	seatClaimFloorFeeCount = 3
	// Past juries must have voted at least this share of their seats.
	turnoutNumerator   = 9
	turnoutDenominator = 10
)

// announcedOffer decodes an announced offer and accepts it only when it hashes to the job's recipe.
func announcedOffer(location string, job sonic.Job) (Work, error) {
	encoded, ok := strings.CutPrefix(location, offerLocationPrefix)
	if !ok {
		return Work{}, errors.New(invalidOfferError)
	}
	data, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return Work{}, errors.New(invalidOfferError)
	}
	var work Work
	if json.Unmarshal(data, &work) != nil || work.JobID != "" {
		return Work{}, errors.New(invalidOfferError)
	}
	work.JobID = job.ID
	spec, err := jobSpec(work)
	if err != nil || common.Hash(spec.Recipe).Hex() != job.Recipe || common.Hash(spec.Policy).Hex() != job.Policy {
		return Work{}, errors.New(invalidOfferError)
	}
	return work, nil
}

func (market *marketplace) AnnounceInputs(ctx context.Context, id, location string) error {
	job, err := market.client.Job(ctx, id)
	if err != nil {
		return err
	}
	_, err = market.client.AnnounceInputs(market.budget(ctx, job), common.HexToHash(id), location)
	return err
}

// Challenge bonds the first jury's fees; the bond is charged to the run budget like a reward. A client keeps an
// appeal bond besides it, in its wallet and in the run budget, so it can appeal a ruling that upholds the paid
// digest against its own re-execution.
func (market *marketplace) Challenge(ctx context.Context, id string) error {
	_, err := market.challenge(ctx, id)
	return err
}

func (market *marketplace) challenge(ctx context.Context, id string) (string, error) {
	job, err := market.client.Job(ctx, id)
	if err != nil {
		return "", err
	}
	if market.rewardBudget != nil {
		if err := market.checkChallengeReserve(ctx, job); err != nil {
			return "", err
		}
	}
	return market.client.Challenge(market.budget(ctx, job), common.HexToHash(id))
}

// checkPostingReserve refuses to post a bonded job unless the run budget and the wallet cover its reward and the
// client's bond reserve for it, so every job posted can still be challenged and appealed.
func (market *marketplace) checkPostingReserve(ctx context.Context, spec sonic.JobSpec) error {
	reserve := clientBondReserve(spec.Reward)
	need := new(big.Int).Add(spec.Reward, reserve)
	spent, err := market.client.RewardSpent(common.Hash(spec.Run).Hex())
	if err != nil {
		return err
	}
	left := new(big.Int).Sub(market.rewardBudget, spent)
	balance, err := market.client.Balance(ctx)
	if err != nil {
		return err
	}
	if left.Cmp(need) < 0 || balance.Cmp(need) < 0 {
		return fmt.Errorf(postingReserveFormat, sonic.FormatAmount(spec.Reward), sonic.FormatAmount(reserve), sonic.FormatAmount(left), sonic.FormatAmount(balance))
	}
	return nil
}

// checkChallengeReserve refuses a client's challenge unless both the run budget and the wallet cover the
// challenge bond and an appeal bond.
func (market *marketplace) checkChallengeReserve(ctx context.Context, job sonic.Job) error {
	need := clientBondReserve(job.RewardWei)
	spent, err := market.client.RewardSpent(job.Run)
	if err != nil {
		return err
	}
	left := new(big.Int).Sub(market.rewardBudget, spent)
	balance, err := market.client.Balance(ctx)
	if err != nil {
		return err
	}
	if left.Cmp(need) < 0 || balance.Cmp(need) < 0 {
		return fmt.Errorf(challengeReserveFormat, sonic.FormatAmount(challengeBond(job.RewardWei)), sonic.FormatAmount(appealBond(job.RewardWei)), sonic.FormatAmount(left), sonic.FormatAmount(balance))
	}
	return nil
}

func (market *marketplace) Advance(ctx context.Context, id string) (string, error) {
	job, err := market.client.Job(ctx, id)
	if err != nil {
		return "", err
	}
	ctx = market.budget(ctx, job)
	hash := common.HexToHash(id)
	now := uint64(time.Now().Unix())
	switch job.Status {
	case jobStatusOpen:
		if now >= job.ExpiresAt {
			_, err = market.client.Expire(ctx, hash)
			return "expire", err
		}
		if !job.Bonded {
			return "", nil
		}
		// Estimation refuses an escalation that is not ready, so a failed attempt signs nothing.
		if _, err = market.client.Escalate(ctx, hash); err == nil {
			return "escalate", nil
		}
		return "", nil
	case jobStatusChallengeable, jobStatusSilenced:
		end, err := market.client.ChallengeEnd(ctx, hash)
		if err != nil || now < end {
			return "", err
		}
		_, err = market.client.Finalize(ctx, hash)
		return "finalize", err
	case jobStatusDisputed:
		return market.advanceCase(ctx, hash, now)
	}
	return "", nil
}

// seedStep names what DispatJury.draw does now: past the round's seed deadline it lapses the round, past the
// hash horizon it reschedules the seed block, after the seed block it records the seed; before, nothing is due.
func seedStep(head, now uint64, r sonic.JuryRound) string {
	switch {
	case now >= r.SeedDeadline:
		return seedLapseStep
	case head <= r.DrawBlock:
		return nothingDueStep
	case head >= r.DrawBlock+blockhashHorizonBlocks:
		return seedRescheduleStep
	}
	return seedDrawStep
}

func (market *marketplace) advanceCase(ctx context.Context, hash common.Hash, now uint64) (string, error) {
	current, err := market.client.Case(ctx, hash)
	if err != nil {
		return "", err
	}
	r, err := market.client.JuryRound(ctx, hash, current.Round)
	if err != nil {
		return "", err
	}
	switch sonic.CasePhase(current.Phase) {
	case sonic.CaseSeeding:
		head, err := market.client.Head(ctx)
		if err != nil {
			return "", err
		}
		step := seedStep(head, now, r)
		if step == nothingDueStep {
			return step, nil
		}
		if _, err = market.client.Draw(ctx, hash); err != nil || step != seedDrawStep {
			return step, err
		}
		// A draw mined past the hash horizon only schedules a new seed block; the next pass draws again.
		after, err := market.client.JuryRound(ctx, hash, current.Round)
		if err == nil && after.Reschedules > r.Reschedules {
			return seedRescheduleStep, nil
		}
		return step, err
	case sonic.CaseClaiming:
		if now < r.ClaimEnd {
			return "", nil
		}
		_, err = market.client.SeatJury(ctx, hash)
		return "seat", err
	case sonic.CaseVoting:
		if now < r.RevealEnd {
			return "", nil
		}
		_, err = market.client.Rule(ctx, hash)
		return "rule", err
	case sonic.CaseRuled:
		if now < current.AppealEnd {
			return "", nil
		}
		_, err = market.client.CloseCase(ctx, hash)
		return "close", err
	case sonic.CaseFinal:
		if now < current.AppealEnd {
			return "", nil
		}
		_, err = market.client.Resolve(ctx, hash)
		return "resolve", err
	}
	return "", nil
}

func (market *marketplace) RememberBonded(ctx context.Context, id string, record bondedRecord) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	return market.client.RememberBonded(ctx, common.HexToHash(id), data)
}

// UpdateBonded changes a journaled bonded record in place under the journal lock and keeps its other fields.
func (market *marketplace) UpdateBonded(ctx context.Context, id string, update func(*bondedRecord)) error {
	return market.client.UpdateBonded(ctx, common.HexToHash(id), func(data json.RawMessage) (json.RawMessage, error) {
		var record bondedRecord
		if data != nil {
			if err := json.Unmarshal(data, &record); err != nil {
				return nil, err
			}
		}
		update(&record)
		return json.Marshal(record)
	})
}

func (market *marketplace) BondedRecords(ctx context.Context) (map[string]bondedRecord, error) {
	jobs, err := market.client.BondedJobs(ctx)
	if err != nil {
		return nil, err
	}
	records := make(map[string]bondedRecord, len(jobs))
	for id, data := range jobs {
		var record bondedRecord
		if err := json.Unmarshal(data, &record); err != nil {
			return nil, err
		}
		records[common.Hash(id).Hex()] = record
	}
	return records, nil
}

func (market *marketplace) ForgetBonded(ctx context.Context, id string) error {
	return market.client.ForgetBonded(ctx, common.HexToHash(id))
}

func (market *marketplace) exposureEntries(ctx context.Context) ([]exposureEntry, error) {
	data, err := market.client.ExposureLedger(ctx)
	if err != nil || data == nil {
		return nil, err
	}
	var entries []exposureEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf(invalidExposureLedgerFormat, err)
	}
	return entries, nil
}

func (market *marketplace) saveExposure(ctx context.Context, entries []exposureEntry) error {
	data, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	return market.client.SaveExposureLedger(ctx, data)
}

func (market *marketplace) head(ctx context.Context) (uint64, error) { return market.client.Head(ctx) }

func (market *marketplace) blockTime(ctx context.Context, block uint64) (uint64, error) {
	return market.client.BlockTime(ctx, block)
}

// PoolReport is the juror pool that would judge a job, measured for one reward in tickets (bond / seat lock per
// wallet, the unit seats follow) outside the job's parties, at the job's creation block: every round of its case
// seats from bond as it stood before that block.
type PoolReport struct {
	SeatLockWei *big.Int
	// FrozenBlock is the job's creation block, or the next block for a job not yet created; AgedBlock is the last
	// block at least dependableBondAge older.
	FrozenBlock, AgedBlock uint64
	// Tickets counts dependable bond only: bonded at AgedBlock and at FrozenBlock and still bonded now. Other counts
	// the rest of the frozen snapshot: bond that arrived shortly before the job or has left since, and may return
	// to claim. Largest is the largest wallet's snapshot.
	Tickets, Other, Largest uint64
	Wallets                 int
	// Capacity is DispatJury.admit's measure at FrozenBlock. IsNew marks a job not yet created: the client funds it in
	// full when it opens it, so it is reserved then or refused (ShallowPool).
	Capacity sonic.PoolCapacity
	IsNew    bool
	// Seats and Voted sum the latest seated jury rounds: seats that revealed a vote among seats seated. Tickets that
	// won and were never claimed are not recorded on chain.
	Seats, Voted int
}

// IsDeep reports a pool that can seat a fair jury: at least minimumPoolTickets dependable tickets, the rest of
// the snapshot no more than a quarter of them, no wallet above a tenth of them, and 9/10 of past seats voting.
func (p PoolReport) IsDeep() bool {
	return p.Tickets >= minimumPoolTickets && p.isFair()
}

// isFair holds the conditions no override relaxes: concentration, positioned bond and turnout. The tenth per wallet
// also seats every appeal: an appeal bars only the appellant and the tickets that sat in the first round
// (DispatJury.claimSeat), so at least 32 - 3 - 5 = 24 fresh dependable tickets remain for its 11 seats.
func (p PoolReport) isFair() bool {
	return p.Largest*maximumWalletShare <= p.Tickets && p.Other*positionedShareDenominator <= p.Tickets && p.IsTurnedOut()
}

// IsTurnedOut reports past juries voting 9/10 of their seats, or no jury having sat yet.
func (p PoolReport) IsTurnedOut() bool {
	return p.Seats == 0 || p.Voted*turnoutDenominator >= p.Seats*turnoutNumerator
}

// Check refuses a new job the chain's pool gate would refuse, then a pool that is not deep; allowShallow lowers
// only the ticket count, to hardPoolTickets.
func (p PoolReport) Check(allowShallow bool) error {
	if p.IsNew {
		if err := p.Capacity.Check(); err != nil {
			return err
		}
	}
	if p.IsDeep() || allowShallow && p.Tickets >= hardPoolTickets && p.isFair() {
		return nil
	}
	return fmt.Errorf(shallowPoolFormat, p.Tickets, p.AgedBlock, p.Other, p.Largest, sonic.FormatAmount(p.SeatLockWei), p.Voted, p.Seats)
}

// DependableWei is the dependable bond in whole seat locks: bond that holds no ticket seats nobody.
func (p PoolReport) DependableWei() *big.Int {
	return new(big.Int).Mul(new(big.Int).SetUint64(p.Tickets), p.SeatLockWei)
}

func seatLock(gross *big.Int) *big.Int {
	return new(big.Int).Mul(new(big.Int).Div(challengeBond(gross), big.NewInt(jurySize)), big.NewInt(jurorLockMultiple))
}

// pool measures the juror pool that judges a job created at the given block; zero means a job not yet created.
func (market *marketplace) pool(ctx context.Context, gross *big.Int, created uint64, parties ...string) (PoolReport, error) {
	client := market.client
	bonds, err := client.JurorPool(ctx)
	if err != nil {
		return PoolReport{}, err
	}
	head, err := client.Head(ctx)
	if err != nil {
		return PoolReport{}, err
	}
	report := PoolReport{SeatLockWei: seatLock(gross), FrozenBlock: created, IsNew: created == 0 || created > head}
	frozenTime := unixNow()
	if report.IsNew {
		report.FrozenBlock = head + 1
	} else if frozenTime, err = client.BlockTime(ctx, created); err != nil {
		return PoolReport{}, err
	}
	if report.AgedBlock, err = client.BlockAt(ctx, frozenTime-min(frozenTime, uint64(dependableBondAge/time.Second)), report.FrozenBlock-1); err != nil {
		return PoolReport{}, err
	}
	for wallet, live := range bonds {
		if slices.ContainsFunc(parties, func(party string) bool { return strings.EqualFold(party, wallet) }) {
			continue
		}
		// A new job snapshots the bond the pool just read up to the head: a wallet that left has none to read. A
		// created job still seats a departed wallet's bond from before its creation, so it reads every wallet.
		if report.IsNew && live.Sign() == 0 {
			continue
		}
		snapshot, err := client.BondBefore(ctx, wallet, report.FrozenBlock)
		if err != nil {
			return PoolReport{}, err
		}
		aged, err := client.BondBefore(ctx, wallet, report.AgedBlock+1)
		if err != nil {
			return PoolReport{}, err
		}
		if !report.IsNew {
			// A cut after the job's creation stays lockable by its seats until the job has ended.
			if live, err = client.LockableBond(ctx, wallet); err != nil {
				return PoolReport{}, err
			}
		}
		dependable := minimum(snapshot, aged, live)
		all, held := new(big.Int).Div(snapshot, report.SeatLockWei), new(big.Int).Div(dependable, report.SeatLockWei)
		if !all.IsUint64() || all.Sign() == 0 {
			continue
		}
		report.Wallets++
		report.Tickets += held.Uint64()
		report.Other += all.Uint64() - held.Uint64()
		report.Largest = max(report.Largest, all.Uint64())
	}
	if report.IsNew {
		if report.Capacity, err = market.capacity(ctx, gross, report.FrozenBlock, parties); err != nil {
			return PoolReport{}, err
		}
	}
	turnout, err := client.Turnout(ctx)
	if err != nil {
		return PoolReport{}, err
	}
	report.Seats, report.Voted = finalTurnout(turnout, unixNow())
	return report, nil
}

// capacity is what DispatJury.admit measures for a job of this reward created at the block: the client is the first
// party, or the signer.
func (market *marketplace) capacity(ctx context.Context, gross *big.Int, block uint64, parties []string) (sonic.PoolCapacity, error) {
	client := ""
	if len(parties) > 0 {
		client = parties[0]
	}
	fee := new(big.Int).Div(challengeBond(gross), big.NewInt(jurySize))
	return market.client.PoolCapacity(ctx, sonic.CapacityRequest{Client: client, FeeWei: fee, CreatedBlock: block})
}

// finalTurnout sums the seats and the revealed seats of the rounds whose reveal window has ended. A round whose
// jurors may still reveal has no final turnout: counting it would read every jury mid-vote as absent and refuse
// every bonded job while any case is open.
func finalTurnout(rounds []sonic.RoundTurnout, now uint64) (seats, voted int) {
	for _, round := range rounds {
		if now < round.RevealEnd {
			continue
		}
		seats, voted = seats+round.Seats, voted+round.Voted
	}
	return seats, voted
}

func minimum(values ...*big.Int) *big.Int {
	least := values[0]
	for _, value := range values[1:] {
		if value.Cmp(least) < 0 {
			least = value
		}
	}
	return least
}

// checkPool refuses a bonded job whose juror pool cannot seat a fair jury for this reward (PoolReport.IsDeep).
// allowShallow takes the risk down to hardPoolTickets and says so; below that nothing is offered.
func (market *marketplace) checkPool(ctx context.Context, gross *big.Int, created uint64, allowShallow bool, log zerolog.Logger, parties ...string) (PoolReport, error) {
	report, err := market.pool(ctx, gross, created, parties...)
	if err != nil {
		return PoolReport{}, err
	}
	if err := report.Check(allowShallow); err != nil {
		return PoolReport{}, err
	}
	if !report.IsDeep() {
		log.Warn().Err(report.Check(false)).Msg("bonded job on a shallow juror pool: an unseated jury upholds the paid digest and a small cartel holds many seats")
		return report, nil
	}
	if report.Seats == 0 {
		log.Warn().Uint64("tickets", report.Tickets).Msg("no jury has sat yet: the pool's online share is assumed, not measured")
	}
	return report, nil
}

// checkAppealReserve refuses a bonded job unless the miner's wallet holds an appeal bond (11 juror fees) for it and
// for every bonded job it still holds stake in, so it can appeal a false conviction or challenge a wrong discloser in
// each of them within the window. That is a miner's worst wallet case per job under the R5 contracts: its daemon
// sends one of the two, never both (a silent committer that challenges did not commit the paid digest, so it has
// no conviction to appeal), and a hung or confirming appeal loses the 11 fees. What a job charges its stake (a
// neutral escalation's 5 fees shared among the disclosers, a silence, a conviction) comes out of the stake it
// locked at commit, which the contract caps each charge at.
func (market *marketplace) checkAppealReserve(ctx context.Context, gross *big.Int) error {
	balance, err := market.client.Balance(ctx)
	if err != nil {
		return err
	}
	reserve := appealBond(gross)
	records, err := market.BondedRecords(ctx)
	if err != nil {
		return err
	}
	for id := range records {
		job, err := market.client.Job(ctx, id)
		if errors.Is(err, sonic.ErrUnknownJob) {
			continue
		}
		if err != nil {
			return err
		}
		reserve.Add(reserve, appealBond(job.RewardWei))
	}
	if balance.Cmp(reserve) < 0 {
		return fmt.Errorf(appealReserveFormat, sonic.FormatAmount(reserve), len(records)+1, sonic.FormatAmount(balance))
	}
	return nil
}
