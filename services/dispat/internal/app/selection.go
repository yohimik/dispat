// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/yohimik/dispat/services/dispat/internal/filter"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/kit/pkg/logger"
)

// The one selection path. Every command that can be pointed at a subset of the
// monorepo — run, preview, the step commands, compute — builds a workspace
// here and hands it to the filter package, so a --package term, a --space term
// and the folder the command was invoked from mean the same thing everywhere.

// planWorkspace assembles the resolution input from a computed plan: the
// packages in dependency order, so a narrowed selection still comes out in the
// order the commands schedule things in.
func (a *App) planWorkspace(pl *plan.Plan) filter.Workspace {
	pkgs := make([]*model.Package, 0, len(pl.Order))
	for _, name := range pl.Order {
		if rel := pl.Releases[name]; rel != nil {
			pkgs = append(pkgs, rel.Pkg)
		}
	}
	return filter.Workspace{Packages: pkgs, Spaces: a.spacePaths(), Groups: a.groupNames(), Root: a.root}
}

// discoveredWorkspace is the same for the one selecting command with no plan
// behind it: compute reads manifests, not history.
func (a *App) discoveredWorkspace(pkgs []*model.Package) filter.Workspace {
	return filter.Workspace{Packages: pkgs, Spaces: a.spacePaths(), Groups: a.groupNames(), Root: a.root}
}

// spacePaths maps every configured space onto its folders. A standalone
// package has no entry here by construction — it belongs to no space, which
// is what makes --package the only way to name one.
func (a *App) spacePaths() map[string][]string {
	paths := make(map[string][]string, len(a.cfg.Spaces))
	// A composed workspace roots every repository at an absolute path while
	// --root stays as the user spelled it, `.` by default; Rel cannot relate
	// a relative path to an absolute one, so both sides are made absolute.
	base := absDir(a.root)
	add := func(root, name string, configured []string) {
		key := name
		for existing := range paths {
			if strings.EqualFold(existing, name) {
				key = existing
				break
			}
		}
		for _, path := range configured {
			absolute := absDir(filepath.Join(root, filepath.FromSlash(path)))
			rel, err := filepath.Rel(base, absolute)
			if err != nil {
				logbridge.FromZerolog(a.log).Warn("space folder cannot be named from the workspace root, so --space does not reach it",
					logger.Err(err),
					logger.Str("space", name),
					logger.Str("path", absolute),
					logger.Str("root", base),
				)
				continue
			}
			paths[key] = append(paths[key], filepath.ToSlash(rel))
		}
	}
	if a.workspace == nil {
		for name, sc := range a.cfg.Spaces {
			add(a.root, name, sc.Path)
		}
		return paths
	}
	for _, repo := range a.workspace.Repositories {
		if !repo.Control && !repo.Imported {
			continue
		}
		for name, sc := range repo.Config.Spaces {
			add(repo.Root, name, sc.Path)
		}
	}
	return paths
}

// groupNames lists the declared versioning groups. A space that versions as a
// group is not here — nothing declares it, its packages simply carry its name
// — and the filter reads the groups off the packages as well, so a term
// reaches both kinds and a declared group nobody joined is still recognised
// well enough to be told it holds nothing.
func (a *App) groupNames() []string {
	var names []string
	add := func(name string) {
		for _, existing := range names {
			if strings.EqualFold(existing, name) {
				return
			}
		}
		names = append(names, name)
	}
	if a.workspace == nil {
		for name := range a.cfg.VersionGroups {
			add(name)
		}
		return names
	}
	for _, repo := range a.workspace.Repositories {
		if !repo.Control && !repo.Imported {
			continue
		}
		for name := range repo.Config.VersionGroups {
			add(name)
		}
	}
	return names
}

// narrow applies one release's selection to the computed plan and reports what
// that cost. An inactive filter — no terms, and an invocation folder that
// stands for none — returns immediately, so a whole-monorepo release pays
// nothing for the feature and its output is unchanged.
//
// The findings are logged here and the decision left to the caller: both are
// warnings, and --strict is what turns them into a refusal.
func (a *App) narrow(pl *plan.Plan, f filter.Filter) (plan.Narrowing, error) {
	sel, err := a.selectPackages(a.planWorkspace(pl), f)
	if err != nil {
		logbridge.FromZerolog(a.log).Error("cannot narrow the release",
			logger.Err(err),
		)
		return plan.Narrowing{}, err
	}
	if !sel.IsActive() {
		return plan.Narrowing{}, nil
	}
	n := pl.Narrow(sel.Names)
	logbridge.FromZerolog(a.log).Info("release narrowed to the selection",
		logger.Str("selection", sel.Description),
		logger.Strs("releasing", n.Release),
	)
	if log := appLogAt(a.log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
		for _, w := range n.Withheld {
			log.Trace("plan: narrowing withheld a package",
				logger.Str("package", w.Pkg),
				logger.Strs("waitingFor", w.Waiting),
			)
		}
		for _, g := range n.Split {
			log.Trace("plan: narrowing split a group",
				logger.Str("group", g.Name),
				logger.Strs("releasing", g.Releasing),
				logger.Strs("leftBehind", g.LeftBehind),
			)
		}
	}
	// A selected none package vanishes from the narrowed plan by design;
	// saying why beats a silent drop when someone names one directly.
	for _, name := range sel.Names {
		if rel := pl.Releases[name]; rel != nil && !rel.IsReleasable() {
			logbridge.FromZerolog(a.log).Info("package has versioning \"none\" and is never released",
				logger.Str("package", name),
			)
		}
	}
	for _, w := range n.Withheld {
		logbridge.FromZerolog(a.log).Warn("selected package cannot be released before its providers, leaving it for the next run",
			logger.Str("code", plan.CodeSelectionWithheld),
			logger.Str("package", w.Pkg),
			logger.Strs("waitingFor", w.Waiting),
		)
	}
	for _, g := range n.Split {
		logbridge.FromZerolog(a.log).Warn("selection releases part of a versioning group; the rest catches up on the next run",
			logger.Str("code", plan.CodeSelectionSplit),
			logger.Str("group", g.Name),
			logger.Strs("releasing", g.Releasing),
			logger.Strs("leftBehind", g.LeftBehind),
		)
	}
	return n, nil
}

// WindowOptions is the selection every package-covering command shares: a
// window decides which packages are on the table, the filter narrows it, and
// --consumers expands the result downstream.
type WindowOptions struct {
	// Filter narrows the command to named packages, spaces or versioning
	// groups (--package, --space, --group), or to the package or space folder
	// it was invoked from. It only ever narrows.
	Filter filter.Filter
	// Since replaces the "changed since the last release" window with "what
	// the commits since this git revision address" (rev..HEAD, so a branch base
	// counts only this branch's own commits). Selection follows the planner's
	// scope semantics: a commit's written scopes are authoritative, and only
	// scopeless units fall back to the files the commit changed (§6.2):
	//
	//	HEAD~1        what the last commit addressed (per-commit CI)
	//	origin/main   what this branch addressed (PR pipelines)
	//	core@1.2.0    everything since a release tag
	//	all           every package, changed or not (SinceAll)
	//
	// SinceAll is the one way to switch the changed-package window off
	// entirely, which is what makes `--since all --package core` cover core
	// whether or not it changed.
	Since string
	// Consumers additionally selects every package that transitively depends on
	// a selected one. A window covers only what the commits address, so without
	// this flag nothing reaches the downstream packages a provider change
	// affects; with it, a consumer pulled in brings its own consumers, all the
	// way down the graph. The expansion happens after the filter, on purpose:
	// `--package core --consumers` is a request for core's dependents, and
	// re-filtering them away would make the pair a no-op.
	Consumers bool
}

// coveredPackages is the whole selection rule, in one place: a window decides
// which packages are on the table — the packages --since addresses, every
// package for --since all, the release window otherwise — the filter narrows
// that window, and --consumers then expands the result downstream. The result
// comes back in the plan's dependency order, which is the order every sweep
// schedules in.
//
// A selection the window empties is an honest no-op, not an error; only a term
// that matches no package at all is one. An explicitly named package the window
// left out is said out loud, because "I asked for core and nothing happened"
// deserves a reason.
func (a *App) coveredPackages(ctx context.Context, pl *plan.Plan, opts WindowOptions) ([]string, error) {
	_, covered, err := a.coveredSelection(ctx, pl, opts)
	return covered, err
}

// coveredSelection is coveredPackages together with the filter's resolved
// Result, for the one caller that must know whether the packages were named or
// merely fell inside the window: `dispat run` treats the two differently when
// none of them resolves the script.
func (a *App) coveredSelection(ctx context.Context, pl *plan.Plan, opts WindowOptions) (filter.Result, []string, error) {
	sel, err := a.selectPackages(a.planWorkspace(pl), opts.Filter)
	if err != nil {
		return filter.Result{}, nil, err
	}
	window, err := a.windowPackages(ctx, pl, opts)
	if err != nil {
		return filter.Result{}, nil, err
	}
	covered := sel.Keep(window)
	a.reportOutsideWindow(sel, covered)
	if opts.Consumers {
		covered = withConsumers(pl, covered)
	}
	return sel, covered, nil
}

// windowPackages resolves the window alone: the packages --since addresses,
// or the release window when no revision was named — plus every changed
// versioning-none package, which runs scripts without ever releasing.
func (a *App) windowPackages(ctx context.Context, pl *plan.Plan, opts WindowOptions) ([]string, error) {
	if opts.Since != "" {
		return a.sincePackages(ctx, pl, opts.Since)
	}
	var window []string
	for _, name := range pl.Order {
		rel := pl.Releases[name]
		if rel == nil || !rel.IsInScriptWindow() {
			continue
		}
		if !rel.IsReleasing() {
			if log := appLogAt(a.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
				log.Debug("changed package joins the window without releasing (versioning: none)",
					logger.Str("package", name),
				)
			}
		}
		window = append(window, name)
	}
	return window, nil
}

// reportOutsideWindow says out loud which explicitly named packages the window
// left out, because "I asked for core and nothing happened" deserves a reason.
func (a *App) reportOutsideWindow(sel filter.Result, covered []string) {
	a.reportUncovered(sel, covered, "package is outside the window, nothing to do")
}

// reportUncovered is the same sentence for either half of the window: the
// complement leaves a named package out for the opposite reason, and "I asked
// for core and nothing happened" deserves an answer there too.
func (a *App) reportUncovered(sel filter.Result, covered []string, msg string) {
	if !sel.IsActive() {
		return
	}
	kept := make(map[string]bool, len(covered))
	for _, name := range covered {
		kept[name] = true
	}
	for _, name := range sel.Names {
		if !kept[name] {
			logbridge.FromZerolog(a.log).Info(msg,
				logger.Str("package", name),
			)
		}
	}
}

// withConsumers expands a selection with every package that transitively
// depends on a selected one, returning the union in the plan's dependency
// order. The whole declared graph is walked — not just edges among the
// already-selected — so a consumer pulled in brings its own consumers too.
func withConsumers(pl *plan.Plan, selected []string) []string {
	consumers := make(map[string][]string) // provider -> direct consumers
	for _, name := range pl.Order {
		for _, prov := range pl.Providers[name] {
			consumers[prov] = append(consumers[prov], name)
		}
	}
	in := make(map[string]bool, len(selected))
	queue := append([]string(nil), selected...)
	for _, name := range selected {
		in[name] = true
	}
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		for _, c := range consumers[name] {
			if !in[c] {
				in[c] = true
				queue = append(queue, c)
			}
		}
	}
	out := make([]string, 0, len(in))
	for _, name := range pl.Order {
		if in[name] {
			out = append(out, name)
		}
	}
	return out
}

// ChangedSelection answers `if --changed`: the same window, filter and
// consumer expansion every sweeping command selects with, composed in the one
// order that lets --consumers speak. A sweep expands after narrowing, because
// there --consumers asks for the selection's dependents; a gate that narrowed
// first would find --consumers unable to ever flip its answer, since expanding
// a selection never empties it and never fills an empty one. So the gate
// expands the window first, and the filter then asks whether the selection is
// among what the changes reach: `if --changed -p web --consumers` holds when
// web, or anything web transitively consumes, changed. The condition is simply
// "is the result non-empty".
//
// The plan is the quiet step-command plan: diagnostics logged, no graph, a
// fatal plan refused — a gate may run many times in one pipeline, and it asks
// a question rather than printing a report.
func (a *App) ChangedSelection(ctx context.Context, opts WindowOptions) ([]string, error) {
	pl, err := a.stepPlan(ctx)
	if err != nil {
		return nil, err
	}
	return a.changedSelection(ctx, pl, opts)
}

// changedSelection is ChangedSelection over a plan already computed, which is
// also the half that can be asked about without a repository.
func (a *App) changedSelection(ctx context.Context, pl *plan.Plan, opts WindowOptions) ([]string, error) {
	sel, window, err := a.expandedWindow(ctx, pl, opts)
	if err != nil {
		return nil, err
	}
	covered := sel.Keep(window)
	a.reportOutsideWindow(sel, covered)
	return covered, nil
}

// expandedWindow is what both halves are built from: the filter resolved, and
// the window the flags describe with --consumers already applied. Sharing it is
// what makes the two selections a partition rather than two answers that
// happen to agree.
func (a *App) expandedWindow(ctx context.Context, pl *plan.Plan, opts WindowOptions) (filter.Result, []string, error) {
	sel, err := a.selectPackages(a.planWorkspace(pl), opts.Filter)
	if err != nil {
		return filter.Result{}, nil, err
	}
	window, err := a.windowPackages(ctx, pl, opts)
	if err != nil {
		return filter.Result{}, nil, err
	}
	if opts.Consumers {
		window = withConsumers(pl, window)
	}
	return sel, window, nil
}

// UnchangedSelection is ChangedSelection's complement: the packages the window
// leaves out, narrowed by the same filter, in the same plan order. It answers
// `dispat for --unchanged`, whose whole point is the half a sweep never
// reaches — the packages nothing addressed, which is where a coverage report,
// a staleness check or a nightly rebuild belongs.
//
// The complement is taken over the *expanded* window, so --consumers moves a
// package out of this list exactly when it would have moved it into the changed
// one: the two selections partition the plan whatever the flags say, and a
// package can never be in both or in neither.
func (a *App) UnchangedSelection(ctx context.Context, opts WindowOptions) ([]string, error) {
	pl, err := a.stepPlan(ctx)
	if err != nil {
		return nil, err
	}
	return a.unchangedSelection(ctx, pl, opts)
}

// unchangedSelection is UnchangedSelection over a plan already computed.
func (a *App) unchangedSelection(ctx context.Context, pl *plan.Plan, opts WindowOptions) ([]string, error) {
	sel, window, err := a.expandedWindow(ctx, pl, opts)
	if err != nil {
		return nil, err
	}
	inWindow := make(map[string]bool, len(window))
	for _, name := range window {
		inWindow[name] = true
	}
	rest := make([]string, 0, len(pl.Order))
	for _, name := range pl.Order {
		if pl.Releases[name] != nil && !inWindow[name] {
			rest = append(rest, name)
		}
	}
	covered := sel.Keep(rest)
	a.reportUncovered(sel, covered, "package is inside the window, nothing to do")
	return covered, nil
}

// sincePackages resolves --since onto package names: every package for
// SinceAll, otherwise the packages the commits in rev..HEAD address under the
// planner's own scope semantics — a written scope-set is authoritative, and
// only scopeless units fall back to the commit's changed files (§6.2).
func (a *App) sincePackages(ctx context.Context, pl *plan.Plan, rev string) ([]string, error) {
	if rev == SinceAll {
		return append([]string(nil), pl.Order...), nil
	}
	opts, err := a.plannerInputs(ctx)
	if err != nil {
		return nil, err
	}
	selected, err := plan.PackagesChangedSince(ctx, a.git, opts, rev)
	if err != nil {
		return nil, fmt.Errorf("resolving --since %q: %w", rev, err)
	}
	return selected, nil
}

// plannerInputs are the inputs the plan in hand was computed from, assembled
// here only when no plan has been computed yet.
func (a *App) plannerInputs(ctx context.Context) (plan.Options, error) {
	if a.plannedOptions.Packages != nil {
		return a.plannedOptions, nil
	}
	return a.planOptions(ctx)
}

// selectPackages resolves one command's filter against the workspace. The
// error is returned rather than logged: each command has its own headline for
// "cannot do the thing".
func (a *App) selectPackages(ws filter.Workspace, f filter.Filter) (filter.Result, error) {
	res, err := filter.Resolve(f, ws)
	if err != nil {
		return filter.Result{}, err
	}
	if res.IsActive() {
		if log := appLogAt(a.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug("selection narrowed",
				logger.Str("selection", res.Description),
				logger.Strs("packages", res.Names),
			)
		}
	}
	return res, nil
}
