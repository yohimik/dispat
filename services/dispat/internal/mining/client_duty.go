//go:build !tinygo

package mining

import (
	"context"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
)

// ServeClientDuty keeps every job this project signer opened moving until it is final, whoever acts on it: it
// draws the seed of a case on its job (and schedules a new seed block once one lapsed) within the blockhash
// horizon, seats, rules, closes and resolves, finalizes a payout after its window, refunds the escrow an ended job
// leaves, and appeals a ruling that upholds a digest its own challenge disputed. Its state is the signer's journal,
// so a restart resumes every job.
func ServeClientDuty(ctx context.Context, cfg *models.MarketplaceConfig, log zerolog.Logger) error {
	if err := CheckBondedMode(); err != nil {
		return err
	}
	chain, err := OpenChain(ctx, cfg, log)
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
		case <-time.After(paced(dutyInterval)):
		}
	}
}

func isBondedPending(status string) bool {
	return status == jobStatusChallengeable || status == jobStatusDisputed || status == jobStatusSilenced
}

// sweepClient makes one pass over the journaled jobs.
func (market *marketplace) sweepClient(ctx context.Context, log zerolog.Logger) {
	records, err := market.BondedRecords()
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
			if err := market.ForgetBonded(id); err != nil {
				jobLog.Warn().Err(err).Msg("challenged bonded job record not removed")
			}
		}
	}
	ids, err := market.client.OpenedJobs()
	if err != nil {
		log.Warn().Err(err).Msg("journaled Sonic jobs not read")
		return
	}
	for _, raw := range ids {
		id := common.Hash(raw).Hex()
		jobLog := log.With().Str("job", id).Logger()
		job, err := market.client.Job(ctx, id)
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

// appealUpheld appeals a first-round ruling that upholds the paid digest against the digest this client's own
// re-execution produced (zero for a challenge sent by hand without one, which disputes the paid digest as such): without the client's appeal a third of the tickets would let garbage stand far more often.
// The chain refuses a second appeal, and the duty reads the case before each attempt.
func (market *marketplace) appealUpheld(ctx context.Context, job sonic.Job, own [32]byte, log zerolog.Logger) {
	id := common.HexToHash(job.ID)
	current, err := market.client.Case(ctx, id)
	if err != nil {
		log.Warn().Err(err).Msg("case of a challenged bonded job not read")
		return
	}
	isUpheld := current.FirstVerdict == current.Paid && current.Paid != own
	if sonic.CasePhase(current.Phase) != sonic.CaseRuled || current.Round != 0 || !isUpheld || unixNow() >= current.AppealEnd {
		return
	}
	if _, err := market.client.Appeal(market.budget(ctx, job), id); err != nil {
		log.Error().Err(err).Msg("ruling that upholds a digest this client's re-execution disputes not appealed")
		return
	}
	log.Warn().Msg("appealed a ruling that upholds a digest this client's re-execution disputes")
}
