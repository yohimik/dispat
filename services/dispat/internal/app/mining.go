// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"errors"
	"slices"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/mining"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/kit/pkg/logger"
)

// mine returns the captured environment only for an authorized local fallback.
func (a *App) mine(ctx context.Context, session *mining.Session, pl *plan.Plan, rel *plan.Release,
	selection runtimeSelection, commands, workspace []string, args ...string) (bool, []string, error) {
	space := rel.Pkg.Space
	if session == nil || space.RunOnly.ResolveBuild() == public.RunOnlyOrchestrator {
		return false, nil, nil
	}
	name := selection.script
	if selection.stage != "" {
		name = selection.stage
	}
	policy := config.ResolveMining(space.Mining, name, selection.stage != "")
	if !session.IsRequired(policy) {
		return false, nil, nil
	}
	if len(args) > 0 {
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
	t := mining.Task{Name: rel.Pkg.Name + ":" + name, Commands: commands, Dir: rel.Pkg.Dir, Rule: *policy, Runtime: selection.resolve()}
	if a.workspace != nil {
		if err := checkMiningClosure(pl, rel); err != nil {
			return true, nil, err
		}
		t.Repository, t.RepoRoot = rel.Pkg.Repository, rel.Pkg.RepoRoot
	}
	if selection.script != "" {
		t.RepositoryOutputs, _ = a.cfg.FindRunOutputs(selection.script)
	}
	if selection.producesOutputs || selection.script == "build" {
		t.Outputs = space.BuildOutputs
	}
	stage := selection.stage
	if selection.script != "" {
		stage = "run:" + selection.script
	}
	t.Listings = release.MiningListings(pl, rel, stage, workspace)
	err := session.Execute(ctx, t)
	if session.IsLocalFallback(*policy, err) {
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
