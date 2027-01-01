// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/yohimik/kit/pkg/logger"
	"golang.org/x/sync/semaphore"

	"github.com/yohimik/dispat/services/dispat/internal/groupwork"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

const (
	groupStagePrefix       = "run:"
	groupMemberFinished    = "script group member finished"
	groupEarlierFailures   = "script group passed after earlier failures"
	groupFailureFormat     = "%s: %w"
	groupMemberLateFailure = "script group member failed after settlement"
	groupCleanupFailure    = "could not remove mined script group artifacts"
	groupMemberField       = "member"
	groupPackageField      = "package"
	groupStageField        = "stage"
)

func effectiveScriptSettle(override, configured string) string {
	if override != "" {
		return override
	}
	if configured != "" {
		return configured
	}
	return model.SettleAll
}

func (w *scriptWork) scriptGroupSettle(rel *plan.Release) string {
	return effectiveScriptSettle(w.settle, rel.Pkg.Space.ScriptGroupSettle(w.name))
}

// Each local terminal result arrives separately. Recorded batch ordering for
// delegated work is handled by the coordinator before it releases the result.
func groupResolved(mode string, passed bool, remaining int) bool {
	if remaining == 0 || mode == model.SettleRace {
		return true
	}
	if mode == model.SettleAny {
		return passed
	}
	return !passed
}

func (w *scriptWork) hasLocalGroups() bool {
	for _, rel := range w.covered {
		if members, _ := rel.Pkg.Space.RunScriptGroup(w.name); len(members) != 0 {
			return true
		}
	}
	return false
}

// A package observer never holds a command slot. A selected group that
// settles early still has a producer and queued or running members.
type localScriptGroups struct {
	work    *scriptWork
	limit   int
	permits *semaphore.Weighted
	drain   sync.WaitGroup
}

func newLocalScriptGroups(work *scriptWork, budget int) *localScriptGroups {
	limit := max(sweepSerialBudget, budget)
	// Queue siblings behind our own live commands before starting a bounded
	// wait for capacity held by a different process. Late members keep their
	// weight until the durable lease is settled.
	if settings := work.app.cfg.Execution; settings != nil && settings.Concurrency != nil && !settings.IsDistributed() {
		limit = min(limit, settings.ResolveConcurrency())
	}
	return &localScriptGroups{work: work, limit: limit, permits: semaphore.NewWeighted(int64(limit))}
}

// Resolve groups before ordinary scripts. Only a package with at least one
// selected member counts as reached, including when a provider blocks it.
func (s *sweep) resolveLocalScript(ctx context.Context, pkg string) (task, error) {
	rel := s.covered[pkg]
	work := s.groups.work
	members, err := rel.Pkg.Space.RunScriptGroup(work.name)
	if err != nil {
		return nil, err
	}
	if len(members) > 0 {
		work.mergeProviderOutputs(rel)
		return func(ctx context.Context) error {
			return s.runLocalScript(ctx, pkg, nil)
		}, nil
	}
	ordinary, err := work.resolve(ctx, rel)
	if ordinary == nil || err != nil {
		return nil, err
	}
	return func(ctx context.Context) error {
		return s.runLocalScript(ctx, pkg, ordinary)
	}, nil
}

func (s *sweep) runLocalScript(ctx context.Context, pkg string, ordinary task) error {
	g := s.groups
	rel := s.covered[pkg]
	weight := int64(min(g.limit, max(sweepSerialBudget, rel.Pkg.BuildWeight)))
	members, err := rel.Pkg.Space.RunScriptGroup(g.work.name)
	if err != nil {
		return err
	}
	if len(members) == 0 {
		if err := g.permits.Acquire(ctx, weight); err != nil {
			return err
		}
		defer g.permits.Release(weight)
		run, err := s.withLocalSlot(ctx, pkg, g.work.stage(), ordinary)
		if err != nil {
			return err
		}
		return run(ctx)
	}

	mined, err := g.work.minedOutputs(ctx, rel, members)
	if err != nil {
		return err
	}
	// The working directory stays live. Only the inputs to each command's
	// environment are frozen before the group can publish exports.
	frozen := *rel
	frozen.Outputs = slices.Clone(rel.Outputs)
	group := &localScriptGroup{
		sweep: s, mined: mined, weight: weight,
		frozen: &frozen, members: members, envs: make([][]string, len(members)),
		finished: make(chan localScriptResult, len(members)),
	}
	for i, m := range members {
		group.envs[i] = release.CommandEnv(g.work.pl, pkg, groupStagePrefix+m.Name, g.work.wsVars)
	}
	g.drain.Add(1)
	go group.dispatch(ctx)
	return group.settle(ctx, rel)
}

type localScriptGroup struct {
	sweep    *sweep
	mined    *groupwork.MinedOutputs
	weight   int64
	frozen   *plan.Release
	members  []model.ScriptMember
	envs     [][]string
	finished chan localScriptResult
}

type localScriptResult struct {
	index     int
	minedRoot string
	outputs   []plan.Output
	err       error
}

// Admission is in declaration order, even when only one slot is available.
// Neither admission nor draining depends on the package's return value.
func (g *localScriptGroup) dispatch(ctx context.Context) {
	budget := g.sweep.groups
	defer budget.drain.Done()
	for i, m := range g.members {
		result := localScriptResult{index: i}
		if err := budget.permits.Acquire(ctx, g.weight); err != nil {
			result.err = err
			g.finished <- result
			continue
		}
		leased, err := g.sweep.withLocalSlot(ctx, g.frozen.Pkg.Name, groupStagePrefix+m.Name, func(ctx context.Context) error {
			return g.execute(ctx, &result)
		})
		if err != nil {
			result.err = err
			g.finished <- result
			budget.permits.Release(g.weight)
			continue
		}
		budget.drain.Add(1)
		go func() {
			defer budget.drain.Done()
			defer budget.permits.Release(g.weight)
			result.err = leased(ctx)
			g.finished <- result
		}()
	}
}

func (g *localScriptGroup) execute(ctx context.Context, result *localScriptResult) error {
	work := g.sweep.groups.work
	member := g.members[result.index]
	pkg := g.frozen.Pkg
	stage := groupStagePrefix + member.Name
	env := g.envs[result.index]
	if g.mined != nil {
		// Only a paid task returns artifacts to a private destination. An
		// authorized local fallback runs here, just like a local member.
		root, err := g.mined.Destination()
		if err != nil {
			return err
		}
		handled, fallback, err := work.mineGroupMember(ctx, g.frozen, member, root)
		if handled {
			result.minedRoot = root
			return err
		}
		if fallback != nil {
			env = fallback
		}
	}
	selection := runtimeSelection{runtime: pkg.Space.Runtime, overrides: pkg.Space.Runtimes, script: member.Name, override: work.runtime}
	runner := work.app.selectRunner(selection, work.runner)
	log := work.app.log.With().Str(groupPackageField, pkg.Name).Str(groupStageField, stage).Logger()
	seq := release.Sequence{Runner: runner, Dir: pkg.Dir, Stage: stage,
		Commands: script.AppendArgsToLast(member.Commands, work.args),
		Log:      log, Env: env, FailFast: true}
	outputs, err := seq.RunCollectingOutputs(ctx, pkg.Name+choreographyTaskPartSeparatorText+stage)
	result.outputs = outputs
	return err
}

func (g *localScriptGroup) settle(ctx context.Context, rel *plan.Release) error {
	mode := g.sweep.groups.work.scriptGroupSettle(rel)
	results := make([]localScriptResult, len(g.members))
	var failures []error
	log := logbridge.FromZerolog(g.sweep.app.log)
	remaining := len(results)
	for remaining > 0 {
		result := <-g.finished
		remaining--
		passed := result.err == nil
		if mode == model.SettleAny && !passed {
			// Failed competitors contribute no exports or paid artifacts.
			// Local file writes are visible regardless of the result.
			if failures == nil {
				failures = make([]error, len(g.members))
			}
			failures[result.index] = fmt.Errorf(groupFailureFormat, g.members[result.index].Name, result.err)
		} else if passed || g.sweep.onError == OnErrorContinue {
			results[result.index] = result
		}
		if passed {
			log.Info(groupMemberFinished,
				logger.Str(groupMemberField, g.members[result.index].Name),
				logger.Str(groupPackageField, rel.Pkg.Name))
		}
		if !groupResolved(mode, passed, remaining) {
			continue
		}
		if failures != nil {
			if passed {
				log.Warn(groupEarlierFailures, logger.Str(groupPackageField, rel.Pkg.Name), logger.Err(errors.Join(failures...)))
			} else {
				result.err = errors.Join(failures...)
			}
		}
		err := g.publishMined(ctx, results)
		if err == nil {
			for _, admitted := range results {
				release.MergeOutputs(rel, admitted.outputs)
			}
		}
		g.sweep.groups.drain.Add(1)
		go g.finish(remaining)
		return errors.Join(result.err, err)
	}
	return nil
}

func (g *localScriptGroup) publishMined(ctx context.Context, results []localScriptResult) error {
	if g.mined == nil {
		return nil
	}
	var roots []string
	for _, admitted := range results {
		if admitted.minedRoot != "" {
			roots = append(roots, admitted.minedRoot)
		}
	}
	if len(roots) == 0 {
		return nil
	}
	return g.mined.Publish(ctx, roots)
}

func (g *localScriptGroup) finish(remaining int) {
	defer g.sweep.groups.drain.Done()
	log := logbridge.FromZerolog(g.sweep.app.log)
	for range remaining {
		result := <-g.finished
		if result.err != nil {
			log.Warn(groupMemberLateFailure,
				logger.Str(groupPackageField, g.frozen.Pkg.Name),
				logger.Str(groupMemberField, g.members[result.index].Name),
				logger.Err(result.err))
		}
	}
	if g.mined != nil {
		if err := g.mined.Close(); err != nil {
			log.Warn(groupCleanupFailure, logger.Err(err))
		}
	}
}
