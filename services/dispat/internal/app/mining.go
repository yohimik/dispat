// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"errors"
	"fmt"
	"slices"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/mining"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/kit/pkg/logger"
)

func (a *App) bindReleaseMining(executor *release.Executor, session *mining.Session, pl *plan.Plan) {
	if session == nil {
		return
	}
	// A locally placed frame must pass the same check whether a worker
	// hands it back or this run has no coordinator.
	executor.CheckMineStage = func(rel *plan.Release, stage release.Stage) error {
		return a.refuseBondedStageGroup(session, rel, stage)
	}
	executor.MineStage = func(ctx context.Context, rel *plan.Release, stage release.Stage, commands, workspace []string) (bool, []string, error) {
		selection := minedStageRuntime(rel.Pkg.Space, stage)
		return a.mine(ctx, session, pl, rel, selection, commands, workspace)
	}
	executor.PrepareMinedStage = func(request release.MinedStageRequest) *release.MinedStagePlan {
		rel, stage := request.Release, request.Stage
		space := rel.Pkg.Space
		rule := config.ResolveMining(space.Mining, stage.Name, true)
		if space.RunOnly.ResolveBuild() == public.RunOnlyOrchestrator || !session.IsRequired(rule) {
			return nil
		}
		frame := selectGroupedMinedFrame(space, stage, request.Frame)
		if frame == nil {
			return nil
		}
		return &release.MinedStagePlan{
			IsBeforeMined: len(frame.Before)+len(frame.BeforeSpans) != 0,
			IsAfterMined:  len(frame.After)+len(frame.AfterSpans) != 0,
			Run: func(ctx context.Context) error {
				handled, _, err := a.mineInvocation(ctx, miningInvocation{session: session, plan: pl, release: rel,
					selection: minedStageRuntime(space, stage), frame: frame, workspace: request.WorkspaceVars})
				if !handled {
					return errors.New(groupedStageDispatchError)
				}
				return err
			},
		}
	}
}

const groupedStageDispatchError = "grouped release frame was not dispatched to a miner"

func minedStageRuntime(space *model.Space, stage release.Stage) runtimeSelection {
	return runtimeSelection{runtime: space.Runtime, overrides: space.Runtimes,
		stage: stage.Name, producesOutputs: stage.IsProducingOutputs}
}

// selectGroupedMinedFrame keeps hooks that need another runtime on the first
// node. A group that remains in the frame selects the signed stage offer.
func selectGroupedMinedFrame(space *model.Space, stage release.Stage, frame release.StageFrame) *release.StageFrame {
	if len(frame.BeforeSpans)+len(frame.CommandSpans)+len(frame.AfterSpans) == 0 {
		return nil
	}
	selection := minedStageRuntime(space, stage)
	main := selection.resolve()
	sharesImage := func(name string) bool {
		hookSelection := selection
		hookSelection.stage = name
		hook := hookSelection.resolve()
		return main != nil && hook != nil && main.Type == public.RuntimeDocker && hook.Type == public.RuntimeDocker &&
			main.Build == nil && hook.Build == nil && main.Image != "" && main.Image == hook.Image
	}
	if !sharesImage("before" + stage.Title) {
		frame.Before, frame.BeforeSpans = nil, nil
	}
	if !sharesImage("post" + stage.Title) {
		frame.After, frame.AfterSpans = nil, nil
	}
	if len(frame.BeforeSpans)+len(frame.CommandSpans)+len(frame.AfterSpans) == 0 {
		return nil
	}
	return &frame
}

func (a *App) checkReleaseMiningPlan(session *mining.Session, pl *plan.Plan) error {
	if session == nil || a.cfg.Execution.IsDistributed() {
		// A distributed release's compiled reservations execute build frames
		// independently of this node's mining callback.
		return nil
	}
	for _, stage := range release.PlannedMiningStages(pl) {
		if err := a.refuseBondedStageGroup(session, stage.Release, stage.Descriptor); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) refuseBondedStageGroup(session *mining.Session, rel *plan.Release, stage release.Stage) error {
	space := rel.Pkg.Space
	if space.RunOnly.ResolveBuild() != public.RunOnlyBoth {
		return nil
	}
	frame := stage.RenderFrame(space)
	if len(frame.BeforeSpans)+len(frame.CommandSpans)+len(frame.AfterSpans) == 0 {
		return nil
	}
	rule := config.ResolveMining(space.Mining, stage.Name, true)
	var repository, repositoryRoot string
	if a.workspace != nil {
		repository, repositoryRoot = rel.Pkg.Repository, rel.Pkg.RepoRoot
	}
	if !session.IsBondedReleaseStage(rule, repository, repositoryRoot) {
		return nil
	}
	return fmt.Errorf("a script group cannot be placed on bonded mining in this version (package %q, stage %q). Use an ordered array or choose a non-bonded placement",
		rel.Pkg.Name, stage.Name)
}

// mine returns the captured environment only for an authorized local fallback.
func (a *App) mine(ctx context.Context, session *mining.Session, pl *plan.Plan, rel *plan.Release,
	selection runtimeSelection, commands, workspace []string, args ...string) (bool, []string, error) {
	return a.mineInvocation(ctx, miningInvocation{session: session, plan: pl, release: rel, selection: selection,
		commands: commands, workspace: workspace, args: args})
}

type miningInvocation struct {
	session    *mining.Session
	plan       *plan.Plan
	release    *plan.Release
	selection  runtimeSelection
	commands   []string
	frame      *release.StageFrame
	workspace  []string
	args       []string
	groupName  string
	memberRoot string
}

func (a *App) mineInvocation(ctx context.Context, invocation miningInvocation) (bool, []string, error) {
	session, pl, rel, selection := invocation.session, invocation.plan, invocation.release, invocation.selection
	space := rel.Pkg.Space
	if session == nil || space.RunOnly.ResolveBuild() == public.RunOnlyOrchestrator {
		return false, nil, nil
	}
	name := selection.script
	if selection.stage != "" {
		name = selection.stage
	}
	policyName := name
	if invocation.groupName != "" {
		policyName = invocation.groupName
	}
	policy := config.ResolveMining(space.Mining, policyName, selection.stage != "")
	if !session.IsRequired(policy) {
		return false, nil, nil
	}
	if len(invocation.args) > 0 {
		return true, nil, errors.New("miner tasks cannot include unpublished command line arguments")
	}
	if policy == nil {
		policy = &public.Mining{}
	}
	if selection.override == public.RuntimeOS {
		return true, nil, errors.New("OS override cannot authorize a remote miner")
	}
	if len(rel.Outputs) > 0 || len(space.Env) > 0 || space.RunOnly.ResolveBuild() == public.RunOnlyChoreographer {
		return true, nil, errors.New("cannot establish a self-contained mining input from linked sources, inherited artifact values, configured environment or a pinned choreographer")
	}
	source := rel
	if invocation.groupName != "" {
		var err error
		source, err = a.minedGroupSource(invocation)
		if err != nil {
			return true, nil, err
		}
	}
	t := mining.Task{Name: rel.Pkg.Name + ":" + name, Commands: invocation.commands, Frame: invocation.frame, Dir: source.Pkg.Dir,
		Rule: *policy, Runtime: selection.resolve(), InstallRoot: invocation.memberRoot}
	if a.workspace != nil {
		if err := checkMiningClosure(pl, source); err != nil {
			return true, nil, err
		}
		t.Repository, t.RepoRoot = source.Pkg.Repository, source.Pkg.RepoRoot
	}
	if selection.script != "" {
		var hasRoots bool
		t.RepositoryOutputs, hasRoots = a.cfg.FindRunOutputs(policyName)
		if !hasRoots && policyName != name {
			t.RepositoryOutputs, _ = a.cfg.FindRunOutputs(name)
		}
	}
	if selection.producesOutputs || selection.script == "build" {
		t.Outputs = space.BuildOutputs
	}
	stage := selection.stage
	if selection.script != "" {
		stage = "run:" + selection.script
	}
	t.Listings = release.MiningListings(pl, rel, stage, invocation.workspace)
	err := session.Execute(ctx, t)
	if invocation.frame == nil && session.IsLocalFallback(*policy, err) {
		logbridge.FromZerolog(a.log).Warn("no eligible miner claimed the assignment, falling back to the configured local runtime",
			logger.Str("task", t.Name),
		)
		// Capture the output file in the usual local sequence. The empty
		// output index is runtime metadata and is never part of the offer.
		fallback := append(slices.Clone(t.Listings), rel.OutputVars()...)
		return false, fallback, nil
	}
	return true, nil, err
}

// A miner currently checks out one pinned Git tree. Prove the whole source
// closure belongs to that tree before creating a public or private offer.
func checkMiningClosure(pl *plan.Plan, rel *plan.Release) error {
	owner := rel.Pkg
	if owner.Repository == "" || owner.RepoRoot == "" {
		return errors.New("unknown mining repository owner")
	}
	pending := []string{owner.Name}
	seen := map[string]bool{}
	for len(pending) > 0 {
		i := len(pending) - 1
		name := pending[i]
		pending = pending[:i]
		if seen[name] {
			continue
		}
		seen[name] = true
		entry := pl.Releases[name]
		if entry == nil || entry.Pkg == nil || entry.Pkg.Repository != owner.Repository || entry.Pkg.RepoRoot != owner.RepoRoot || len(entry.Outputs) > 0 {
			return errors.New("cannot disclose a task with unknown or external repository inputs")
		}
		pending = append(pending, pl.Providers[name]...)
	}
	return nil
}
