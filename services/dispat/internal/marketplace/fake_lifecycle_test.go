// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package marketplace_test

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

func (memory *memoryMarketplace) Case(ctx context.Context, ref marketplace.CaseRef) (marketplace.JuryCase, error) {
	if err := memory.CheckDeployment(ctx, ref.Deployment); err != nil {
		return marketplace.JuryCase{}, err
	}
	current, ok := memory.cases[ref]
	if !ok {
		return marketplace.JuryCase{}, errUnknown
	}
	current.Round.Roster = slices.Clone(current.Round.Roster)
	return current, nil
}

func (memory *memoryMarketplace) IsEligible(ctx context.Context, request marketplace.SeatRequest) (bool, error) {
	current, err := memory.Case(ctx, request.Case)
	if err != nil {
		return false, err
	}
	return request.Juror.Deployment == memory.deployment && request.Juror.Token != "" &&
		current.Round.Number == request.Round && current.Round.Phase == marketplace.JuryVoting, nil
}

func (memory *memoryMarketplace) Challenge(ctx context.Context, request marketplace.ChallengeRequest) (marketplace.OpenedCase, error) {
	ref := marketplace.CaseRef{Deployment: memory.deployment, Token: "case/" + request.Intent.Token}
	result, err := memory.apply(ctx, request.Intent, request, func() error {
		job, err := memory.Inspect(ctx, request.Job)
		if err != nil {
			return err
		}
		if job.Spec.Mode != marketplace.Bonded || job.Phase != marketplace.JobOpen || request.Challenger.Deployment != memory.deployment {
			return errPhase
		}
		memory.cases[ref] = marketplace.JuryCase{Ref: ref, Job: job.Ref, Round: marketplace.JuryRound{
			Number: 1, Phase: marketplace.JuryAwaitingDraw, Deadline: job.Spec.ExpiresAt,
		}}
		memory.votes[ref] = make(map[marketplace.AccountRef]marketplace.Digest)
		job.Phase = marketplace.JobDisputed
		memory.jobs[job.Ref] = job
		return nil
	})
	return marketplace.OpenedCase{Case: ref, Evidence: result}, err
}

type juryStep struct {
	request marketplace.JuryIntent
	from    marketplace.JuryPhase
	to      marketplace.JuryPhase
}

func (memory *memoryMarketplace) stepJury(ctx context.Context, step juryStep) (marketplace.Evidence, error) {
	return memory.apply(ctx, step.request.Intent, step, func() error {
		current, err := memory.Case(ctx, step.request.Case)
		if err != nil {
			return err
		}
		if current.Round.Number != step.request.Round || current.Round.Phase != step.from {
			return errPhase
		}
		if step.to == marketplace.JuryResolved && len(memory.votes[current.Ref]) == 0 {
			return errPhase
		}
		current.Round.Phase = step.to
		if step.to == marketplace.JuryAwaitingDraw {
			current.Round.Number++
			current.Round.Roster = nil
			clear(memory.votes[current.Ref])
		}
		memory.cases[current.Ref] = current
		return nil
	})
}

func (memory *memoryMarketplace) Appeal(ctx context.Context, request marketplace.JuryIntent) (marketplace.Evidence, error) {
	return memory.stepJury(ctx, juryStep{request: request, from: marketplace.JuryResolved, to: marketplace.JuryAwaitingDraw})
}

func (memory *memoryMarketplace) Draw(ctx context.Context, request marketplace.JuryIntent) (marketplace.Evidence, error) {
	return memory.stepJury(ctx, juryStep{request: request, from: marketplace.JuryAwaitingDraw, to: marketplace.JuryVoting})
}

func (memory *memoryMarketplace) ClaimSeat(ctx context.Context, request marketplace.SeatRequest) (marketplace.Evidence, error) {
	return memory.apply(ctx, request.Intent, request, func() error {
		eligible, err := memory.IsEligible(ctx, request)
		if err != nil {
			return err
		}
		current := memory.cases[request.Case]
		if !eligible || slices.Contains(current.Round.Roster, request.Juror) {
			return errPhase
		}
		current.Round.Roster = append(current.Round.Roster, request.Juror)
		memory.cases[request.Case] = current
		return nil
	})
}

func (memory *memoryMarketplace) Vote(ctx context.Context, request marketplace.VoteRequest) (marketplace.Evidence, error) {
	return memory.apply(ctx, request.Intent, request, func() error {
		eligible, err := memory.IsEligible(ctx, request.SeatRequest)
		if err != nil {
			return err
		}
		current := memory.cases[request.Case]
		if !eligible || !slices.Contains(current.Round.Roster, request.Juror) {
			return errPhase
		}
		if _, exists := memory.votes[request.Case][request.Juror]; exists {
			return errPhase
		}
		memory.votes[request.Case][request.Juror] = request.Digest
		return nil
	})
}

func (memory *memoryMarketplace) Resolve(ctx context.Context, request marketplace.JuryIntent) (marketplace.Evidence, error) {
	return memory.stepJury(ctx, juryStep{request: request, from: marketplace.JuryVoting, to: marketplace.JuryResolved})
}

func (memory *memoryMarketplace) Settlement(ctx context.Context, ref marketplace.JobRef) (marketplace.Settlement, error) {
	job, err := memory.Inspect(ctx, ref)
	if err != nil {
		return marketplace.Settlement{}, err
	}
	snapshot, ok := memory.settled[ref]
	if !ok {
		return marketplace.Settlement{Job: ref, Phase: job.Phase, Anchor: memory.anchor}, nil
	}
	snapshot.Payments = slices.Clone(snapshot.Payments)
	return snapshot, nil
}

func (memory *memoryMarketplace) Accept(ctx context.Context, request marketplace.AcceptRequest) (marketplace.Evidence, error) {
	return memory.apply(ctx, request.Intent, request, func() error {
		job, err := memory.Inspect(ctx, request.Job)
		if err != nil {
			return err
		}
		if job.Phase != marketplace.JobOpen {
			return errPhase
		}
		for _, assignment := range memory.assignments {
			if assignment.Job == job.Ref && assignment.ResultDisclosed && memory.results[assignment.Generation] == request.Outcome {
				job.Phase = marketplace.JobSettled
				memory.jobs[job.Ref] = job
				memory.settled[job.Ref] = marketplace.Settlement{Job: job.Ref, Phase: job.Phase, Outcome: request.Outcome, Anchor: memory.anchor,
					Payments: []marketplace.RankedPayment{{Recipient: assignment.Worker, Amount: job.AmountFunded, Rank: 1}}}
				memory.events = append(memory.events, marketplace.Event{Job: job.Ref, Phase: job.Phase})
				return nil
			}
		}
		return errPhase
	})
}

type phaseChange struct {
	request marketplace.JobIntent
	phase   marketplace.JobPhase
}

func (memory *memoryMarketplace) close(ctx context.Context, change phaseChange) (marketplace.Evidence, error) {
	return memory.apply(ctx, change.request.Intent, change, func() error {
		job, err := memory.Inspect(ctx, change.request.Job)
		if err != nil {
			return err
		}
		if job.Phase != marketplace.JobOpen && job.Phase != marketplace.JobFunding {
			return errPhase
		}
		job.Phase = change.phase
		memory.jobs[job.Ref] = job
		memory.events = append(memory.events, marketplace.Event{Job: job.Ref, Phase: job.Phase})
		return nil
	})
}

func (memory *memoryMarketplace) Expire(ctx context.Context, request marketplace.JobIntent) (marketplace.Evidence, error) {
	return memory.close(ctx, phaseChange{request: request, phase: marketplace.JobExpired})
}

func (memory *memoryMarketplace) Cancel(ctx context.Context, request marketplace.JobIntent) (marketplace.Evidence, error) {
	return memory.close(ctx, phaseChange{request: request, phase: marketplace.JobCancelled})
}

func (memory *memoryMarketplace) Dispute(ctx context.Context, request marketplace.DisputeRequest) (marketplace.Evidence, error) {
	return memory.apply(ctx, request.Intent, request, func() error {
		settlement, err := memory.Settlement(ctx, request.Job)
		if err != nil {
			return err
		}
		if settlement.Phase != marketplace.JobSettled || settlement.Payments[0].Recipient != request.Worker {
			return errPhase
		}
		job := memory.jobs[request.Job]
		job.Phase = marketplace.JobDisputed
		memory.jobs[job.Ref] = job
		settlement.Phase = job.Phase
		memory.settled[job.Ref] = settlement
		return nil
	})
}

type pageBounds struct {
	start, end int
	next       marketplace.CursorRef
}

func (memory *memoryMarketplace) bounds(ctx context.Context, request marketplace.PageRequest, size int, stream string) (pageBounds, error) {
	if err := memory.CheckDeployment(ctx, request.Deployment); err != nil {
		return pageBounds{}, err
	}
	if request.Limit <= 0 || (request.Anchor != (marketplace.AnchorRef{}) && request.Anchor != memory.anchor) {
		return pageBounds{}, errHistory
	}
	start := 0
	prefix := memory.anchor.Token + "/" + stream + "/"
	if request.After != (marketplace.CursorRef{}) {
		encoded, matches := strings.CutPrefix(request.After.Token, prefix)
		offset, err := strconv.Atoi(encoded)
		if request.Anchor != memory.anchor || request.After.Deployment != memory.deployment || !matches || err != nil || offset <= 0 || offset >= size {
			return pageBounds{}, errHistory
		}
		start = offset
	}
	end := start + min(request.Limit, size-start)
	var next marketplace.CursorRef
	if end < size {
		next = marketplace.CursorRef{Deployment: memory.deployment, Token: fmt.Sprintf("%s%d", prefix, end)}
	}
	return pageBounds{start: start, end: end, next: next}, nil
}

func (memory *memoryMarketplace) Jobs(ctx context.Context, request marketplace.PageRequest) (marketplace.JobPage, error) {
	page, err := memory.bounds(ctx, request, len(memory.opened), "jobs")
	if err != nil {
		return marketplace.JobPage{}, err
	}
	result := marketplace.JobPage{Next: page.next, Snapshot: marketplace.Snapshot{Anchor: memory.anchor, IsHistoryComplete: memory.isHistoryComplete}}
	for _, ref := range memory.opened[page.start:page.end] {
		result.Jobs = append(result.Jobs, snapshotJob(memory.jobs[ref]))
	}
	return result, nil
}

func (memory *memoryMarketplace) Events(ctx context.Context, request marketplace.PageRequest) (marketplace.EventPage, error) {
	page, err := memory.bounds(ctx, request, len(memory.events), "events")
	if err != nil {
		return marketplace.EventPage{}, err
	}
	return marketplace.EventPage{Next: page.next, Snapshot: marketplace.Snapshot{Anchor: memory.anchor, IsHistoryComplete: memory.isHistoryComplete},
		Events: slices.Clone(memory.events[page.start:page.end])}, nil
}

func (memory *memoryMarketplace) Operation(ctx context.Context, operation marketplace.OperationRef) (marketplace.Evidence, error) {
	if err := memory.CheckDeployment(ctx, operation.Deployment); err != nil {
		return marketplace.Evidence{}, err
	}
	found, ok := memory.effects[marketplace.IntentRef(operation)]
	if !ok {
		return marketplace.Evidence{}, errUnknown
	}
	return found.result, nil
}

func (memory *memoryMarketplace) ReadFunds(ctx context.Context, request marketplace.FundsRequest) (marketplace.FundsSnapshot, error) {
	ledger, err := memory.fundsFor(ctx, request.Account)
	if err != nil {
		return marketplace.FundsSnapshot{}, err
	}
	anchor := memory.fundsAnchor()
	if request.Anchor != (marketplace.AnchorRef{}) && request.Anchor != anchor {
		return marketplace.FundsSnapshot{}, errHistory
	}
	snapshot := marketplace.FundsSnapshot(ledger)
	snapshot.Anchor = anchor
	return snapshot, nil
}

type movement string

const (
	stakeDeposit   movement = "deposit"
	bondSet        movement = "bond"
	creditWithdraw movement = "withdraw"
)

type moneyMovement struct {
	request marketplace.TransferRequest
	kind    movement
}

func (memory *memoryMarketplace) moveFunds(ctx context.Context, transfer moneyMovement) (marketplace.Evidence, error) {
	return memory.apply(ctx, transfer.request.Intent, transfer, func() error {
		key := marketplace.AssetAccount{Account: transfer.request.Account, Asset: transfer.request.Amount.Asset()}
		ledger, err := memory.fundsFor(ctx, key)
		if err != nil {
			return err
		}
		switch transfer.kind {
		case stakeDeposit:
			err = ledger.deposit(transfer.request.Amount)
		case bondSet:
			err = ledger.setBond(transfer.request.Amount)
		case creditWithdraw:
			err = ledger.withdrawEscrow(transfer.request.Amount)
		}
		if err != nil {
			return err
		}
		memory.saveFunds(key, ledger)
		return nil
	})
}

func (memory *memoryMarketplace) DepositStake(ctx context.Context, request marketplace.TransferRequest) (marketplace.Evidence, error) {
	return memory.moveFunds(ctx, moneyMovement{request: request, kind: stakeDeposit})
}

func (memory *memoryMarketplace) SetBond(ctx context.Context, request marketplace.TransferRequest) (marketplace.Evidence, error) {
	return memory.moveFunds(ctx, moneyMovement{request: request, kind: bondSet})
}

func (memory *memoryMarketplace) Withdraw(ctx context.Context, request marketplace.TransferRequest) (marketplace.Evidence, error) {
	return memory.moveFunds(ctx, moneyMovement{request: request, kind: creditWithdraw})
}

func (memory *memoryMarketplace) Refund(ctx context.Context, request marketplace.RefundRequest) (marketplace.Evidence, error) {
	return memory.apply(ctx, request.Intent, request, func() error {
		job, err := memory.Inspect(ctx, request.Job)
		if err != nil {
			return err
		}
		if job.Sponsor != request.Sponsor || (job.Phase != marketplace.JobCancelled && job.Phase != marketplace.JobExpired) ||
			job.AmountFunded.BaseUnits() == "0" {
			return errPhase
		}
		key := marketplace.AssetAccount{Account: request.Sponsor, Asset: request.Asset}
		ledger, err := memory.fundsFor(ctx, key)
		if err != nil {
			return err
		}
		ledger.EscrowCredit, err = ledger.EscrowCredit.Add(job.AmountFunded)
		if err != nil {
			return err
		}
		job.AmountFunded, err = marketplace.NewAmount(request.Asset, "0")
		if err != nil {
			return err
		}
		memory.saveFunds(key, ledger)
		memory.jobs[job.Ref] = job
		return nil
	})
}
