// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !tinygo

package sonic

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/ethereum/go-ethereum/common"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

func (client *runtimeClient) OpenJob(ctx context.Context, spec marketplace.JobCommitment) (string, string, error) {
	id, transaction, err := client.Client.OpenJob(ctx, JobSpec{
		Run: spec.Run, Task: spec.Task, Recipe: spec.Recipe, Policy: spec.Policy, Partition: spec.Partition, Attempt: spec.Attempt,
		Timeout: spec.Timeout, ExpiresAt: spec.ExpiresAt, MinimumReputation: spec.MinimumReputation, Matches: spec.Matches,
		MaximumMiners: spec.MaximumMiners, Reward: spec.Reward, Bonded: spec.Bonded, StakeMultiple: spec.StakeMultiple,
		ChallengeWindow: spec.ChallengeWindow, DisclosureWindow: spec.DisclosureWindow,
	})
	return id, transaction, classifyRuntimeError(err)
}

func (client *runtimeClient) Job(ctx context.Context, id string) (marketplace.JobView, error) {
	view, err := client.Client.Job(ctx, id)
	if err != nil {
		return marketplace.JobView{}, classifyRuntimeError(err)
	}
	return marketplace.JobView{
		ID: view.ID, Client: view.Client, Recipe: view.Recipe, Policy: view.Policy, Run: view.Run, Task: view.Task, Status: view.Status,
		Result: view.Result, RewardWei: view.RewardWei, TimeoutSeconds: view.TimeoutSeconds, ExpiresAt: view.ExpiresAt, Partition: view.Partition,
		MinimumReputation: view.MinimumReputation, Matches: view.Matches, MaximumMiners: view.MaximumMiners, Attempt: view.Attempt,
		Bonded: view.Bonded, StakeMultiple: view.StakeMultiple, ChallengeWindowSeconds: view.ChallengeWindowSeconds,
	}, nil
}

func (client *runtimeClient) Assignment(ctx context.Context, id, miner string) (marketplace.AssignmentView, error) {
	hash, err := parseHash(id)
	if err != nil {
		return marketplace.AssignmentView{}, err
	}
	view, err := client.Client.Assignment(ctx, hash, miner)
	if err != nil {
		return marketplace.AssignmentView{}, err
	}
	var phase marketplace.AssignmentPhase
	switch AssignmentPhase(view.Phase) {
	case PhaseMissing:
		phase = marketplace.PhaseMissing
	case PhaseReserved:
		phase = marketplace.PhaseReserved
	case PhaseExecuting:
		phase = marketplace.PhaseExecuting
	case PhaseCommitted:
		phase = marketplace.PhaseCommitted
	case PhaseRevealed:
		phase = marketplace.PhaseRevealed
	case PhaseTimedOut:
		phase = marketplace.PhaseTimedOut
	case PhaseFailed:
		phase = marketplace.PhaseFailed
	default:
		return marketplace.AssignmentView{}, fmt.Errorf("unknown Sonic assignment phase %d", view.Phase)
	}
	return marketplace.AssignmentView{Phase: phase, Deadline: view.Deadline, Commitment: view.Commitment, Digest: view.Digest}, nil
}

func (client *runtimeClient) Case(ctx context.Context, id string) (marketplace.CaseView, error) {
	hash, err := parseHash(id)
	if err != nil {
		return marketplace.CaseView{}, err
	}
	view, err := client.Client.Case(ctx, hash)
	if err != nil {
		return marketplace.CaseView{}, err
	}
	var phase marketplace.CasePhase
	switch CasePhase(view.Phase) {
	case CaseNone:
		phase = marketplace.CaseNone
	case CaseSeeding:
		phase = marketplace.CaseSeeding
	case CaseClaiming:
		phase = marketplace.CaseClaiming
	case CaseVoting:
		phase = marketplace.CaseVoting
	case CaseRuled:
		phase = marketplace.CaseRuled
	case CaseFinal:
		phase = marketplace.CaseFinal
	default:
		return marketplace.CaseView{}, fmt.Errorf("unknown Sonic case phase %d", view.Phase)
	}
	return marketplace.CaseView{Phase: phase, Round: view.Round, HasMajority: view.HasMajority,
		IsUpheld: view.IsUpheld, IsSettled: view.IsSettled, FirstHasMajority: view.FirstHasMajority, FirstIsUpheld: view.FirstIsUpheld,
		CreatedBlock: view.CreatedBlock, AppealEnd: view.AppealEnd, VotingSeconds: view.VotingSeconds, Fee: view.Fee,
		Paid: view.Paid, Verdict: view.Verdict, FirstVerdict: view.FirstVerdict, Appellant: view.Appellant.Hex()}, nil
}

func (client *runtimeClient) JuryRound(ctx context.Context, id string, round uint8) (marketplace.RoundView, error) {
	hash, err := parseHash(id)
	if err != nil {
		return marketplace.RoundView{}, err
	}
	view, err := client.Client.JuryRound(ctx, hash, round)
	if err != nil {
		return marketplace.RoundView{}, err
	}
	return marketplace.RoundView{HasSeed: view.Seed != ([32]byte{}), DrawBlock: view.DrawBlock,
		SeedDeadline: view.SeedDeadline, ClaimEnd: view.ClaimEnd, CommitEnd: view.CommitEnd, RevealEnd: view.RevealEnd,
		Reschedules: view.Reschedules, IsUnseated: view.IsUnseated, IsLapsed: view.IsLapsed}, nil
}

func (client *runtimeClient) Account(ctx context.Context, wallet string) (marketplace.AccountView, error) {
	view, err := client.Client.Account(ctx, wallet)
	return marketplace.AccountView(view), err
}

func (client *runtimeClient) StakeStatus(ctx context.Context, wallet string) (marketplace.StakeView, error) {
	view, err := client.Client.StakeStatus(ctx, wallet)
	return marketplace.StakeView(view), err
}

func (client *runtimeClient) PoolCapacity(ctx context.Context, request marketplace.CapacityRequest) (marketplace.PoolCapacity, error) {
	view, err := client.Client.PoolCapacity(ctx, CapacityRequest(request))
	return marketplace.PoolCapacity(view), err
}

func (client *runtimeClient) VerifyDeployment(ctx context.Context) ([]marketplace.DeploymentCheck, error) {
	checks, err := client.Client.VerifyDeployment(ctx)
	if checks == nil {
		return nil, err
	}
	out := make([]marketplace.DeploymentCheck, len(checks))
	for i, check := range checks {
		out[i] = marketplace.DeploymentCheck(check)
	}
	return out, err
}

func (client *runtimeClient) CommitResult(ctx context.Context, result marketplace.PendingResult) (string, error) {
	hash, err := parseHash(result.JobID)
	if err != nil {
		return "", err
	}
	return classifyRuntimeEffect(client.Client.CommitResult(ctx, Result{JobID: hash, Digest: result.Digest, Salt: result.Salt}))
}

func (client *runtimeClient) Reveal(ctx context.Context, result marketplace.PendingResult) (string, error) {
	hash, err := parseHash(result.JobID)
	if err != nil {
		return "", err
	}
	return classifyRuntimeEffect(client.Client.Reveal(ctx, Result{JobID: hash, Digest: result.Digest, Salt: result.Salt}))
}

func (client *runtimeClient) OpenedJobs(ctx context.Context) ([]string, error) {
	jobs, err := client.Client.OpenedJobs(ctx)
	return jobIDTokens(jobs), err
}

func (client *runtimeClient) PendingReveals(ctx context.Context) ([]marketplace.PendingResult, error) {
	records, err := client.Client.PendingReveals(ctx)
	if records == nil {
		return nil, err
	}
	out := make([]marketplace.PendingResult, len(records))
	for i, record := range records {
		out[i] = marketplace.PendingResult{JobID: common.Hash(record.JobID).Hex(), Digest: record.Digest, Salt: record.Salt}
	}
	return out, err
}

func (client *runtimeClient) PendingVotes(ctx context.Context) ([]marketplace.VoteRecord, error) {
	records, err := client.Client.PendingVotes(ctx)
	if records == nil {
		return nil, err
	}
	out := make([]marketplace.VoteRecord, len(records))
	for i, record := range records {
		out[i] = marketplace.VoteRecord{JobID: common.Hash(record.JobID).Hex(), Round: record.Round, Digest: record.Digest}
	}
	return out, err
}

func (client *runtimeClient) BondedJobs(ctx context.Context) (map[string]json.RawMessage, error) {
	jobs, err := client.Client.BondedJobs(ctx)
	if jobs == nil {
		return nil, err
	}
	out := make(map[string]json.RawMessage, len(jobs))
	for id, record := range jobs {
		out[common.Hash(id).Hex()] = record
	}
	return out, err
}

func (client *runtimeClient) DutyState(ctx context.Context) (marketplace.DutyProgress, error) {
	state, err := client.Client.DutyState(ctx)
	return marketplace.DutyProgress{Next: state.Next, Cases: jobIDTokens(state.Cases)}, err
}

func (client *runtimeClient) SaveDutyState(ctx context.Context, state marketplace.DutyProgress) error {
	var hashes [][32]byte
	for _, id := range state.Cases {
		hash, err := parseHash(id)
		if err != nil {
			return err
		}
		hashes = append(hashes, hash)
	}
	return client.Client.SaveDutyState(ctx, DutyState{Next: state.Next, Cases: hashes})
}

func (client *runtimeClient) SeededCases(ctx context.Context, from, to uint64) ([]marketplace.ObservedRound, error) {
	rounds, err := client.Client.SeededCases(ctx, from, to)
	return observedRounds(rounds), err
}

func (client *runtimeClient) OpenedCases(ctx context.Context, from, to uint64) ([]marketplace.ObservedRound, error) {
	rounds, err := client.Client.OpenedCases(ctx, from, to)
	return observedRounds(rounds), err
}

func (client *runtimeClient) Turnout(ctx context.Context) ([]marketplace.RoundTurnout, error) {
	rounds, err := client.Client.Turnout(ctx)
	if rounds == nil {
		return nil, err
	}
	out := make([]marketplace.RoundTurnout, len(rounds))
	for i, round := range rounds {
		out[i] = marketplace.RoundTurnout{JobID: common.Hash(round.JobID).Hex(), Round: round.Round, Seats: round.Seats, Voted: round.Voted, RevealEnd: round.RevealEnd}
	}
	return out, err
}

func jobIDTokens(ids [][32]byte) []string {
	if ids == nil {
		return nil
	}
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = common.Hash(id).Hex()
	}
	return out
}

func observedRounds(rounds []Seeded) []marketplace.ObservedRound {
	if rounds == nil {
		return nil
	}
	out := make([]marketplace.ObservedRound, len(rounds))
	for i, round := range rounds {
		out[i] = marketplace.ObservedRound{JobID: common.Hash(round.JobID).Hex(), Round: round.Round}
	}
	return out
}

// IsRuntimeBuildTreasuryPaid checks the deployment report using the configured Sonic treasury identity.
func IsRuntimeBuildTreasuryPaid(checks []marketplace.DeploymentCheck) bool {
	legacyChecks := make([]DeploymentCheck, len(checks))
	for i, check := range checks {
		legacyChecks[i] = DeploymentCheck(check)
	}
	return IsBuildTreasuryPaid(legacyChecks)
}
