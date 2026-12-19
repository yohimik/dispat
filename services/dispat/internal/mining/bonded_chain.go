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
	invalidOfferError = "announced bonded offer does not hash to the job's recipe"
	// A pool check asks for this many seat-equivalents outside the parties, none above a tenth of them.
	minimumPoolTickets = 64
	// Values: the reserve, the bonded jobs it covers, the wallet balance.
	appealReserveFormat = "a bonded miner keeps an appeal bond per open bonded job in its wallet, %s for %d jobs with this one; it holds %s"
	// Below this many tickets no override offers or accepts a bonded job.
	hardPoolTickets = 32
	// At least 4/5 of the bond outside the parties must be usable as tickets.
	usableShareNumerator   = 4
	usableShareDenominator = 5
	maximumWalletShare     = 10
	// Values: seat-equivalents, the largest wallet's, the seat lock, voted and seated seats of past juries.
	shallowPoolFormat = "the juror pool holds %d seat-equivalents outside the job's parties, the largest wallet %d, at a %s seat lock, and past juries voted %d of %d seats: a bonded job needs 64 holding 4/5 of the bond, none above a tenth and 9/10 of seats voting (allowShallowPool takes the risk down to 32)"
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

// Challenge bonds the first jury's fees; the bond is charged to the run budget like a reward.
func (market *marketplace) Challenge(ctx context.Context, id string) error {
	job, err := market.client.Job(ctx, id)
	if err != nil {
		return err
	}
	_, err = market.client.Challenge(market.budget(ctx, job), common.HexToHash(id))
	return err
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
		if err != nil || head <= r.DrawBlock {
			return "", err
		}
		_, err = market.client.Draw(ctx, hash)
		return "draw", err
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

func (market *marketplace) RememberBonded(id string, record bondedRecord) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	return market.client.RememberBonded(common.HexToHash(id), data)
}

func (market *marketplace) BondedRecords() (map[string]bondedRecord, error) {
	jobs, err := market.client.BondedJobs()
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

func (market *marketplace) ForgetBonded(id string) error {
	return market.client.ForgetBonded(common.HexToHash(id))
}

// checkPool refuses a bonded job whose juror pool cannot seat a fair jury for this reward, measured in tickets
// (bond / seat lock per wallet, the unit seats follow) outside the job's parties: at least minimumPoolTickets, at
// least 80 % of all bond outside the parties usable as tickets (bond below a seat lock cannot sit), and no wallet
// above a tenth. allowShallow takes the risk down to hardPoolTickets and says so; below that nothing is offered.
// Participation in past cases is not measured yet: the check warns that it assumes it.
func (market *marketplace) checkPool(ctx context.Context, gross *big.Int, allowShallow bool, log zerolog.Logger, parties ...string) error {
	bonds, err := market.client.JurorPool(ctx)
	if err != nil {
		return err
	}
	lock := new(big.Int).Mul(new(big.Int).Div(challengeBond(gross), big.NewInt(jurySize)), big.NewInt(jurorLockMultiple))
	var total, largest uint64
	bonded := new(big.Int)
	for wallet, bond := range bonds {
		if slices.ContainsFunc(parties, func(party string) bool { return strings.EqualFold(party, wallet) }) {
			continue
		}
		bonded.Add(bonded, bond)
		tickets := new(big.Int).Div(bond, lock)
		if !tickets.IsUint64() {
			continue
		}
		total += tickets.Uint64()
		largest = max(largest, tickets.Uint64())
	}
	turnout, err := market.client.Turnout(ctx)
	if err != nil {
		return err
	}
	var seats, voted int
	for _, round := range turnout {
		seats, voted = seats+round.Seats, voted+round.Voted
	}
	isTurnedOut := seats == 0 || voted*turnoutDenominator >= seats*turnoutNumerator
	reachable := new(big.Int).Div(bonded, lock)
	isUsable := new(big.Int).Mul(new(big.Int).SetUint64(total), big.NewInt(usableShareDenominator)).Cmp(new(big.Int).Mul(reachable, big.NewInt(usableShareNumerator))) >= 0
	if total >= minimumPoolTickets && isUsable && largest*maximumWalletShare <= total && isTurnedOut {
		if seats == 0 {
			log.Warn().Uint64("tickets", total).Msg("no jury has sat yet: the pool's online share is assumed, not measured")
		}
		return nil
	}
	err = fmt.Errorf(shallowPoolFormat, total, largest, sonic.FormatAmount(lock), voted, seats)
	if !allowShallow || total < hardPoolTickets {
		return err
	}
	log.Warn().Err(err).Msg("bonded job on a shallow juror pool: an unseated jury upholds the paid digest and a small cartel holds many seats")
	return nil
}

// checkAppealReserve refuses a bonded job unless the miner's wallet holds an appeal bond (11 juror fees) for it and
// for every bonded job it still holds stake in, so it can appeal a false conviction or challenge a wrong discloser in
// each of them within the window.
func (market *marketplace) checkAppealReserve(ctx context.Context, gross *big.Int) error {
	balance, err := market.client.Balance(ctx)
	if err != nil {
		return err
	}
	reserve := appealBond(gross)
	records, err := market.BondedRecords()
	if err != nil {
		return err
	}
	for id := range records {
		job, err := market.client.Job(ctx, id)
		if err != nil {
			continue
		}
		reserve.Add(reserve, appealBond(job.RewardWei))
	}
	if balance.Cmp(reserve) < 0 {
		return fmt.Errorf(appealReserveFormat, sonic.FormatAmount(reserve), len(records)+1, sonic.FormatAmount(balance))
	}
	return nil
}

func appealBond(gross *big.Int) *big.Int {
	return new(big.Int).Mul(new(big.Int).Div(challengeBond(gross), big.NewInt(jurySize)), big.NewInt(appealSize))
}
