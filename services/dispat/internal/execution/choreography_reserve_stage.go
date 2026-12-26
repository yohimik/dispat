// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"fmt"
	"sync"

	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	choreographyStageMissingIdentity      = ""
	choreographyStageNoWeight             = 0
	choreographyStageMinimumWeight        = 1
	choreographyStageUsed                 = true
	choreographyStageClosed               = true
	choreographyStageInvalidRequestError  = "execution: invalid compiled choreography reservation"
	choreographyStageMissingWeightError   = "execution: compiled task has no signed placement weight"
	choreographyStageIdentityChangedError = "execution: reserved choreography stage identity changed"
)

type choreographyStageReservation struct {
	c      *Coordinator
	task   string
	stage  string
	pkg    string
	mu     sync.Mutex
	used   bool
	closed bool
}

// ReserveStage checks a compiled task against the signed task graph before
// the release executor counts the package task in flight or runs its
// admission/prelude hooks. It takes no node slot: the node that claims the
// task reserves its own. Prepared providers are graph predecessors and must
// already be settled.
func (c *Coordinator) ReserveStage(ctx context.Context,
	request release.StageReservationRequest) (release.StageReservationx, error) {
	if c == nil || c.choreographyBroker == nil {
		return nil, nil
	}
	if request.TaskID == choreographyStageMissingIdentity || request.Release == nil || request.Release.Pkg == nil ||
		request.Release.Pkg.Space == nil || request.Descriptor.Placement != release.PlacementByBuild {
		return nil, fmt.Errorf(choreographyStageInvalidRequestError)
	}
	c.choreographyBroker.mu.Lock()
	task := c.choreographyBroker.tasks[request.TaskID]
	weight := choreographyStageNoWeight
	if task != nil {
		weight = task.spec.Weight
	}
	c.choreographyBroker.mu.Unlock()
	if weight < choreographyStageMinimumWeight {
		return nil, fmt.Errorf(choreographyStageMissingWeightError)
	}
	// Every compiled task already has a node-neutral canonical ref. The
	// Executor observes exact finality; peers reserve their own durable
	// physical capacity and select among all indexed-ready tasks.
	return &choreographyStageReservation{c: c, task: request.TaskID,
		stage: request.Descriptor.Name, pkg: request.Release.Pkg.Name}, nil
}

func (r *choreographyStageReservation) Stage(ctx context.Context,
	request release.StageRequest, _ release.LocalFrame,
	_ func(context.Context) error) (release.StageOutcome, error) {
	r.mu.Lock()
	if r.closed || r.used || request.TaskID != r.task || request.Stage != r.stage ||
		request.Release == nil || request.Release.Pkg == nil || request.Release.Pkg.Name != r.pkg {
		r.mu.Unlock()
		return release.StageOutcome{}, fmt.Errorf(choreographyStageIdentityChangedError)
	}
	r.used = choreographyStageUsed
	r.mu.Unlock()
	return r.c.waitCompiledStage(ctx, r.task, request)
}

func (r *choreographyStageReservation) Close() error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	r.closed = choreographyStageClosed
	r.mu.Unlock()
	return nil
}
