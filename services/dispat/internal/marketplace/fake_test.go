// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package marketplace_test

import (
	"context"
	"errors"
	"reflect"
	"slices"

	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

var (
	errUnknown = errors.New("unknown fixture reference")
	errIntent  = errors.New("fixture intent was reused with a different request")
	errPhase   = errors.New("fixture effect is unavailable in this phase")
	errHistory = errors.New("fixture history anchor or cursor is stale")
)

type memoryEffect struct {
	request any
	result  marketplace.Evidence
}

type memoryMarketplace struct {
	deployment        marketplace.DeploymentRef
	anchor            marketplace.AnchorRef
	jobs              map[marketplace.JobRef]marketplace.Job
	opened            []marketplace.JobRef
	effects           map[marketplace.IntentRef]memoryEffect
	assignments       map[marketplace.GenerationRef]marketplace.Assignment
	results           map[marketplace.GenerationRef]marketplace.Digest
	cases             map[marketplace.CaseRef]marketplace.JuryCase
	votes             map[marketplace.CaseRef]map[marketplace.AccountRef]marketplace.Digest
	settled           map[marketplace.JobRef]marketplace.Settlement
	funds             map[marketplace.AssetAccount]fixtureFunds
	fundsRevision     uint64
	events            []marketplace.Event
	isHistoryComplete bool
}

var (
	_ marketplace.Postingx    = (*memoryMarketplace)(nil)
	_ marketplace.Assignmentx = (*memoryMarketplace)(nil)
	_ marketplace.Juryx       = (*memoryMarketplace)(nil)
	_ marketplace.Settlementx = (*memoryMarketplace)(nil)
	_ marketplace.Discoveryx  = (*memoryMarketplace)(nil)
	_ marketplace.Fundsx      = (*memoryMarketplace)(nil)
)

func newMemoryMarketplace(deployment marketplace.DeploymentRef) *memoryMarketplace {
	return &memoryMarketplace{
		deployment:  deployment,
		anchor:      marketplace.AnchorRef{Deployment: deployment, Token: "checkpoint@starting-view"},
		jobs:        make(map[marketplace.JobRef]marketplace.Job),
		effects:     make(map[marketplace.IntentRef]memoryEffect),
		assignments: make(map[marketplace.GenerationRef]marketplace.Assignment),
		results:     make(map[marketplace.GenerationRef]marketplace.Digest),
		cases:       make(map[marketplace.CaseRef]marketplace.JuryCase),
		votes:       make(map[marketplace.CaseRef]map[marketplace.AccountRef]marketplace.Digest),
		settled:     make(map[marketplace.JobRef]marketplace.Settlement),
		funds:       make(map[marketplace.AssetAccount]fixtureFunds),
	}
}

func (memory *memoryMarketplace) CheckDeployment(ctx context.Context, deployment marketplace.DeploymentRef) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if deployment != memory.deployment {
		return errUnknown
	}
	return nil
}

// apply records refused attempts as evidence, and ensures retransmission of
// the same accepted intent can never apply its effect again in the fixture.
func (memory *memoryMarketplace) apply(ctx context.Context, intent marketplace.IntentRef, request any, effect func() error) (marketplace.Evidence, error) {
	if err := memory.CheckDeployment(ctx, intent.Deployment); err != nil {
		return marketplace.Evidence{}, err
	}
	if intent.Token == "" {
		return marketplace.Evidence{}, errUnknown
	}
	if earlier, ok := memory.effects[intent]; ok {
		if !reflect.DeepEqual(earlier.request, request) {
			return marketplace.Evidence{}, errIntent
		}
		return earlier.result, nil
	}
	result := marketplace.Evidence{
		Operation: marketplace.OperationRef{Deployment: memory.deployment, Token: intent.Token},
		Anchor:    memory.anchor, Stage: marketplace.OperationCommitted,
	}
	if err := effect(); err != nil {
		result.Stage = marketplace.OperationRefused
		result.Refusal = marketplace.Refusal{Code: "fixture-refusal", Message: err.Error()}
	}
	memory.effects[intent] = memoryEffect{request: request, result: result}
	return result, nil
}

func (memory *memoryMarketplace) Open(ctx context.Context, request marketplace.OpenRequest) (marketplace.PostedJob, error) {
	request.Spec.EligibleWorkers = slices.Clone(request.Spec.EligibleWorkers)
	ref := marketplace.JobRef{Deployment: memory.deployment, Token: "draft/" + request.Intent.Token}
	operation, err := memory.apply(ctx, request.Intent, request, func() error {
		if request.Sponsor.Deployment != memory.deployment || request.Spec.Reward.Asset().Network != memory.deployment.Network {
			return errUnknown
		}
		zero, err := marketplace.NewAmount(request.Spec.Reward.Asset(), "0")
		if err != nil {
			return err
		}
		memory.jobs[ref] = marketplace.Job{Ref: ref, Sponsor: request.Sponsor, Spec: request.Spec, Phase: marketplace.JobFunding, AmountFunded: zero}
		memory.opened = append(memory.opened, ref)
		memory.events = append(memory.events, marketplace.Event{Job: ref, Phase: marketplace.JobFunding})
		return nil
	})
	return marketplace.PostedJob{Job: ref, Evidence: operation}, err
}

func (memory *memoryMarketplace) Fund(ctx context.Context, request marketplace.FundRequest) (marketplace.Evidence, error) {
	return memory.apply(ctx, request.Intent, request, func() error {
		job, err := memory.Inspect(ctx, request.Job)
		if err != nil {
			return err
		}
		if job.Sponsor != request.Sponsor || job.Phase != marketplace.JobFunding {
			return errPhase
		}
		funded, err := job.AmountFunded.Add(request.Amount)
		if err != nil {
			return err
		}
		comparison, err := funded.Compare(job.Spec.Reward)
		if err != nil {
			return err
		}
		if comparison > 0 {
			return errPhase
		}
		if err := memory.debitFunding(request); err != nil {
			return err
		}
		job.AmountFunded = funded
		if comparison == 0 {
			job.Phase = marketplace.JobOpen
		}
		memory.jobs[job.Ref] = job
		memory.events = append(memory.events, marketplace.Event{Job: job.Ref, Phase: job.Phase})
		return nil
	})
}

func (memory *memoryMarketplace) Inspect(ctx context.Context, ref marketplace.JobRef) (marketplace.Job, error) {
	if err := memory.CheckDeployment(ctx, ref.Deployment); err != nil {
		return marketplace.Job{}, err
	}
	job, ok := memory.jobs[ref]
	if !ok {
		return marketplace.Job{}, errUnknown
	}
	return snapshotJob(job), nil
}

func snapshotJob(job marketplace.Job) marketplace.Job {
	job.Spec.EligibleWorkers = slices.Clone(job.Spec.EligibleWorkers)
	return job
}

func (memory *memoryMarketplace) Assignment(ctx context.Context, ref marketplace.GenerationRef) (marketplace.Assignment, error) {
	if err := memory.CheckDeployment(ctx, ref.Deployment); err != nil {
		return marketplace.Assignment{}, err
	}
	a, ok := memory.assignments[ref]
	if !ok {
		return marketplace.Assignment{}, errUnknown
	}
	return a, nil
}

func (memory *memoryMarketplace) Claim(ctx context.Context, request marketplace.ClaimRequest) (marketplace.ClaimedAssignment, error) {
	ref := marketplace.GenerationRef{Deployment: memory.deployment, Token: "generation/" + request.Intent.Token}
	operation, err := memory.apply(ctx, request.Intent, request, func() error {
		job, err := memory.Inspect(ctx, request.Job)
		if err != nil {
			return err
		}
		if request.Worker.Deployment != memory.deployment || job.Phase != marketplace.JobOpen {
			return errPhase
		}
		memory.assignments[ref] = marketplace.Assignment{Job: job.Ref, Generation: ref, Worker: request.Worker, Deadline: job.Spec.ExpiresAt}
		return nil
	})
	return marketplace.ClaimedAssignment{Generation: ref, Evidence: operation}, err
}

func (memory *memoryMarketplace) Activate(ctx context.Context, request marketplace.AssignmentIntent) (marketplace.Evidence, error) {
	type activation struct{ marketplace.AssignmentIntent }
	result, err := memory.apply(ctx, request.Intent, activation{request}, func() error {
		a, err := memory.Assignment(ctx, request.Generation)
		if err != nil {
			return err
		}
		if a.Activation.Stage != "" {
			return errPhase
		}
		return nil
	})
	if err == nil && result.Stage == marketplace.OperationCommitted && memory.assignments[request.Generation].Activation.Stage == "" {
		result = memory.recordActivation(request.Generation, result, marketplace.OperationSubmitted)
	}
	return result, err
}

func (memory *memoryMarketplace) recordActivation(ref marketplace.GenerationRef, evidence marketplace.Evidence, stage marketplace.OperationStage) marketplace.Evidence {
	evidence.Stage = stage
	a := memory.assignments[ref]
	a.Activation = evidence
	memory.assignments[ref] = a
	intent := marketplace.IntentRef(evidence.Operation)
	effect := memory.effects[intent]
	effect.result = evidence
	memory.effects[intent] = effect
	return evidence
}

func (memory *memoryMarketplace) Commit(ctx context.Context, request marketplace.ResultRequest) (marketplace.Evidence, error) {
	type commitment struct{ marketplace.ResultRequest }
	return memory.apply(ctx, request.Intent, commitment{request}, func() error {
		a, err := memory.Assignment(ctx, request.Generation)
		if err != nil {
			return err
		}
		if a.Activation.Stage != marketplace.OperationCommitted {
			return errPhase
		}
		memory.results[a.Generation] = request.Digest
		return nil
	})
}

func (memory *memoryMarketplace) Reveal(ctx context.Context, request marketplace.ResultRequest) (marketplace.Evidence, error) {
	type disclosure struct{ marketplace.ResultRequest }
	return memory.apply(ctx, request.Intent, disclosure{request}, func() error {
		a, err := memory.Assignment(ctx, request.Generation)
		if err != nil {
			return err
		}
		if digest, exists := memory.results[a.Generation]; !exists || digest != request.Digest {
			return errPhase
		}
		a.ResultDisclosed = true
		memory.assignments[a.Generation] = a
		return nil
	})
}

func (memory *memoryMarketplace) Timeout(ctx context.Context, request marketplace.AssignmentIntent) (marketplace.Evidence, error) {
	type timeout struct{ marketplace.AssignmentIntent }
	return memory.apply(ctx, request.Intent, timeout{request}, func() error {
		a, err := memory.Assignment(ctx, request.Generation)
		if err != nil {
			return err
		}
		if a.ResultDisclosed {
			return errPhase
		}
		delete(memory.assignments, a.Generation)
		return nil
	})
}
