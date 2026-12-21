//go:build !tinygo

package mining

import (
	"context"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
)

const (
	// appealWindow is DispatJury.APPEAL_SECONDS: an appeal may follow a first-round ruling for a day after its reveals.
	appealWindow = 24 * time.Hour
	// Values: the job, the time the duty runs to at least, the job.
	openCaseDutyFormat = "bonded job %s has an open jury case: keep `dispat marketplace duty` running from this project with the same signer until at least %s, and then until `dispat marketplace case status %s` shows the job final: it records the seed, appeals a ruling that upholds what this project challenged and collects what the case returns"
	// Values: the job, the end of its challenge window, the job.
	challengeableDutyFormat = "bonded job %s can still be challenged: keep `dispat marketplace duty` running from this project with the same signer until at least %s, a day longer once anyone challenges it, and then until `dispat marketplace case status %s` shows the job final: it finalizes the payout, serves a case and collects what it returns"
)

// pendingDuty is a bonded job this signer opened that still needs its client duty: a case is open on it, or its
// payout can still be challenged.
type pendingDuty struct {
	Job     string
	Until   uint64
	HasCase bool
}

// reportPendingDuties warns, for every journaled bonded job that still needs the client duty, what must keep
// running and until when: whoever challenges, a client whose duty stopped cannot record a seed, appeal or collect.
func (market *marketplace) reportPendingDuties(ctx context.Context, log zerolog.Logger) {
	duties, err := market.pendingDuties(ctx)
	if err != nil {
		log.Warn().Err(err).Msg("bonded jobs that still need `dispat marketplace duty` not read: run it until `dispat marketplace jobs` shows them final")
		return
	}
	for _, duty := range duties {
		format := challengeableDutyFormat
		if duty.HasCase {
			format = openCaseDutyFormat
		}
		log.Warn().Str("job", duty.Job).Str("until", formatTime(duty.Until)).Msgf(format, duty.Job, formatTime(duty.Until), duty.Job)
	}
}

func (market *marketplace) pendingDuties(ctx context.Context) ([]pendingDuty, error) {
	ids, err := market.client.OpenedJobs(ctx)
	if err != nil {
		return nil, err
	}
	var duties []pendingDuty
	for _, raw := range ids {
		id := common.Hash(raw).Hex()
		job, err := market.client.Job(ctx, id)
		if err != nil {
			return nil, err
		}
		if !job.Bonded || !isBondedPending(job.Status) {
			continue
		}
		duty, err := market.pendingDuty(ctx, job)
		if err != nil {
			return nil, err
		}
		duties = append(duties, duty)
	}
	return duties, nil
}

func (market *marketplace) pendingDuty(ctx context.Context, job sonic.Job) (pendingDuty, error) {
	hash := common.HexToHash(job.ID)
	if job.Status != jobStatusDisputed {
		end, err := market.client.ChallengeEnd(ctx, hash)
		return pendingDuty{Job: job.ID, Until: end}, err
	}
	current, err := market.client.Case(ctx, hash)
	if err != nil {
		return pendingDuty{}, err
	}
	round, err := market.client.JuryRound(ctx, hash, current.Round)
	if err != nil {
		return pendingDuty{}, err
	}
	return pendingDuty{Job: job.ID, Until: caseDutyEnd(current, round), HasCase: true}, nil
}

// caseDutyEnd is the latest deadline the case holds now: the round's seed deadline, a day after the challenge or
// appeal that opened it, its reveal end and, after a first round's reveals, the appeal window. Later rounds can
// move it on; the warning says so.
func caseDutyEnd(current sonic.Case, round sonic.JuryRound) uint64 {
	end := max(round.SeedDeadline, round.RevealEnd, current.AppealEnd)
	if current.Round == 0 && round.RevealEnd != 0 {
		end = max(end, round.RevealEnd+uint64(appealWindow/time.Second))
	}
	return end
}
