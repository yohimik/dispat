//go:build !tinygo

package mining

import (
	"context"
	"errors"
	"time"

	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/pkg/models"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

// ServeClientDuty keeps every job this project signer opened moving until it is final, whoever acts on it: it
// draws the seed of a case on its job (and schedules a new seed block once one lapsed) within the blockhash
// horizon, seats, rules, closes and resolves, finalizes a payout after its window, refunds the escrow an ended job
// leaves, and appeals a ruling that upholds a digest its own challenge disputed. Its state is the signer's journal,
// so a restart resumes every job.
func ServeClientDuty(ctx context.Context, cfg *models.MarketplaceConfig, log zerolog.Logger, factories ...marketapi.Factoryx) error {
	if err := CheckBondedMode(); err != nil {
		return err
	}
	if cfg != nil && cfg.Sonic != nil {
		if err := checkJournal(ctx, *cfg.Sonic, log, factories...); err != nil {
			return err
		}
	}
	chain, err := OpenChain(ctx, cfg, log, factories...)
	if err != nil {
		return err
	}
	defer chain.Close()
	market := chain.(*marketplace)
	log.Info().Msg("serving the client duty of the bonded jobs this signer opened")
	for {
		market.sweepClient(ctx, log)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(paced(market.MiningTiming().DutyInterval)):
		}
	}
}

func isBondedPending(status string) bool {
	return status == jobStatusChallengeable || status == jobStatusDisputed || status == jobStatusSilenced
}

// sweepClient makes one pass over the journaled jobs.
func (market *marketplace) sweepClient(ctx context.Context, log zerolog.Logger) {
	records, err := market.BondedRecords(ctx)
	if err != nil {
		log.Warn().Err(err).Msg("journaled bonded challenges not read")
	}
	for id, record := range records {
		if record.Challenged == nil {
			continue
		}
		jobLog := log.With().Str("job", id).Logger()
		job, err := market.client.Job(ctx, id)
		if err != nil {
			jobLog.Warn().Err(err).Msg("challenged bonded job not read")
			continue
		}
		if job.Status == jobStatusDisputed {
			market.appealUpheld(ctx, job, *record.Challenged, jobLog)
			continue
		}
		if !isBondedPending(job.Status) {
			if err := market.ForgetBonded(ctx, id); err != nil {
				jobLog.Warn().Err(err).Msg("challenged bonded job record not removed")
			}
		}
	}
	ids, err := market.client.OpenedJobs(ctx)
	if err != nil {
		log.Warn().Err(err).Msg("journaled Sonic jobs not read")
		return
	}
	for _, raw := range ids {
		id := raw
		jobLog := log.With().Str("job", id).Logger()
		job, err := market.client.Job(ctx, id)
		if err != nil && !errors.Is(err, marketapi.ErrUnknownJob) {
			jobLog.Warn().Err(err).Msg("opened Sonic job not read")
			continue
		}
		if err == nil && (job.Status == jobStatusSilenced || job.Status == jobStatusDisputed) {
			market.refundSilenced(ctx, job, jobLog)
		}
		if err == nil && isBondedPending(job.Status) {
			step, err := market.Advance(ctx, id)
			if err != nil {
				jobLog.Warn().Err(err).Str("step", step).Msg("bonded job step not confirmed")
				continue
			}
			if step != "" {
				jobLog.Info().Str("step", step).Msg("moved a bonded job on")
			}
			continue
		}
		released, err := market.Release(ctx, id, false)
		if err != nil {
			jobLog.Warn().Err(err).Msg("ended Sonic job not settled")
			continue
		}
		if released {
			jobLog.Info().Str("status", job.Status).Msg("Sonic job final, escrow settled")
		}
	}
}

// refundSilenced gives the sponsors of a job the silence rule ended their deposit back at once; the disclosers'
// compensation waits for the window and the next passes finalize it. A silenced job can be disputed before the
// next pass, by the silent miner's challenge, and its escrow stays cancelled: a disputed job is tried too, and the
// chain's refusal to estimate the refund of an escrow that is not cancelled means there is nothing to take yet.
func (market *marketplace) refundSilenced(ctx context.Context, job marketapi.JobView, log zerolog.Logger) {
	refunded, err := market.refundDeposit(market.client.WithBudget(ctx, job.Run, market.rewardBudget), job.ID)
	if errors.Is(err, marketapi.ErrRejectedEstimate) && job.Status == jobStatusDisputed {
		log.Trace().Msg("disputed bonded job's escrow not cancelled, nothing to refund")
		return
	}
	if err != nil {
		log.Warn().Err(err).Msg("silenced bonded job's deposit not refunded")
		return
	}
	if refunded {
		log.Info().Msg("refunded the deposit of a silenced bonded job")
	}
}

// appealUpheld appeals a first-round ruling that upholds the paid digest against the digest this client's own
// re-execution produced (zero for a challenge sent by hand without one, which disputes the paid digest as such): without the client's appeal a third of the tickets would let garbage stand far more often.
// The chain refuses a second appeal, and the duty reads the case before each attempt.
func (market *marketplace) appealUpheld(ctx context.Context, job marketapi.JobView, own [32]byte, log zerolog.Logger) {
	id := job.ID
	current, err := market.client.Case(ctx, id)
	if err != nil {
		log.Warn().Err(err).Msg("case of a challenged bonded job not read")
		return
	}
	isUpheld := current.FirstVerdict == current.Paid && current.Paid != own
	if current.Phase != marketapi.CaseRuled || current.Round != 0 || !isUpheld || unixNow() >= current.AppealEnd {
		return
	}
	if _, err := market.client.Appeal(market.budget(ctx, job), id); err != nil {
		log.Error().Err(err).Msg("ruling that upholds a digest this client's re-execution disputes not appealed")
		return
	}
	log.Warn().Msg("appealed a ruling that upholds a digest this client's re-execution disputes")
}
