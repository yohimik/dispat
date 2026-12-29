// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"time"

	"github.com/yohimik/dispat/pkg/ccme"

	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/kit/pkg/logger"
)

// printDiagnostics reports everything the planner observed. Warnings never
// block a release, but several of them — W193, W194, W202 and W208 — are
// non-suppressible precisely because they explain a release outcome that a
// reader of the commit log alone cannot account for (§16), so they must reach
// the operator rather than sit unread on the plan.
//
// parser.quiet (or --quiet-parser) hides the commit-message parser's own
// findings, for a repository whose history predates the convention. It hides
// lines and nothing else: every diagnostic is still counted, the summary says
// how many went unprinted, and what a hidden error does to the run is
// unchanged — the §16 codes above belong to the planner, not the parser, so
// they cannot be hidden at all.
func (a *App) printDiagnostics(pl *plan.Plan) {
	quiet := a.cfg.Parser != nil && a.cfg.Parser.Quiet
	var repositoryQuiet map[string]bool
	if a.workspace != nil {
		repositoryQuiet = make(map[string]bool, len(a.workspace.Repositories))
		for _, repository := range a.workspace.Repositories {
			if repository.Config != nil && repository.Config.Parser != nil {
				repositoryQuiet[repository.Name] = repository.Config.Parser.Quiet
			}
		}
	}
	warnings, errors, hidden := 0, 0, 0
	for _, d := range pl.Diagnostics {
		if d.Level == plan.LevelError {
			errors++
		} else {
			warnings++
		}
		// Suppressed lines do not need any log fields.
		suppressParser := quiet
		if sourceQuiet, ok := repositoryQuiet[d.Repository]; ok {
			suppressParser = sourceQuiet
		}
		if suppressParser && ccme.IsDiagnosticCode(d.Code) {
			hidden++
			continue
		}
		level := logger.LevelWarn
		if d.Level == plan.LevelError {
			level = logger.LevelError
		}
		fields := []logger.Field{logger.Str("code", d.Code)}
		if d.Code == plan.CodeStageWorkspaceCycle {
			fields = append(fields, logger.Str("category", "execution-configuration"))
		}
		if d.Repository != "" {
			fields = append(fields, logger.Str("repository", d.Repository))
		}
		if d.Pkg != "" {
			fields = append(fields, logger.Str("package", d.Pkg))
		}
		if d.Commit != "" {
			fields = append(fields, logger.Str("commit", shortCommit(d.Commit)))
		}
		logbridge.FromZerolog(a.log).Log(level, d.Message, fields...)
	}
	if warnings+errors > 0 {
		fields := []logger.Field{logger.Int("warnings", warnings), logger.Int("errors", errors)}
		if hidden > 0 {
			fields = append(fields, logger.Int("hidden", hidden))
		}
		logbridge.FromZerolog(a.log).Info("plan diagnostics", fields...)
	}
}

func shortCommit(c string) string {
	if len(c) > 12 {
		return c[:12]
	}
	return c
}

// printGraph prints the whole project graph in dependency order, highlighting
// released packages with their version and channel transitions.
//
// The order is the topological one, which is also the publish order of §19.2:
// §13.10 requires the plan to be emitted in it, so that the order packages will
// actually be published in is visible before the run rather than inferred
// afterwards.
func (a *App) printGraph(pl *plan.Plan) {
	releasing, held, deselected, scriptOnly := 0, 0, 0, 0
	for _, name := range pl.Order {
		rel := pl.Releases[name]
		fields := []logger.Field{logger.Str("package", name), logger.Str("space", rel.Pkg.Space.Name)}
		if provs := pl.Providers[name]; len(provs) > 0 {
			fields = append(fields, logger.Strs("dependsOn", provs))
		}
		if !rel.IsChanged() {
			fields = append(fields, logger.Str("version", rel.Previous().String()), logger.Str("channel", rel.Channel))
			logbridge.FromZerolog(a.log).Info("unchanged", fields...)
			continue
		}
		// Before the version fields attach: a none package has no version to
		// show and no hold to explain, only the scripts it exists to run.
		if !rel.IsReleasable() {
			scriptOnly++
			fields = append(fields, logger.Int("ownCommits", len(rel.NotesUnits())))
			logbridge.FromZerolog(a.log).Info("∅ script-only (versioning: none)", fields...)
			continue
		}

		if rel.FromInitials {
			fields = append(fields, logger.Bool("baselineFromInitials", true))
		}
		// §13.10: where the channel differs from the baseline's, the plan MUST
		// show both — the transition a reader needs to see is "beta -> stable",
		// not the word "stable" alone.
		// NotesUnits, not Units: ownCommits answers "what does this release
		// add", which is the changeset the entry will render — on a prerelease
		// train Units spans every prerelease since the stable baseline.
		fields = append(fields, logger.Str("bump", rel.Bump.String()), logger.Str("version", rel.Previous().String()+" -> "+rel.Next.String()), logger.Str("channel", rel.ChannelTransition()), logger.Str("reason", rel.Reason()), logger.Int("ownCommits", len(rel.NotesUnits())), logger.Strs("dueToProviders", rel.DueTo))
		// §13.10 requires the plan to mark its corrected and suppressed
		// entries. Both are invisible in the numbers above: a restated record
		// looks like an ordinary one, and a suppressed entry looks like a
		// commit that never happened.
		if n := len(rel.Corrects); n > 0 {
			fields = append(fields, logger.Int("corrected", n))
		}
		if n := len(rel.SuppressedNotes); n > 0 {
			fields = append(fields, logger.Int("suppressedNotes", n))
		}

		switch {
		case rel.Held:
			held++
			logbridge.FromZerolog(a.log).Info("‖ held (Release-As: none)", fields...)
		case len(rel.WaitingFor) > 0:
			// Selected and not going: the graph is the place that has to say
			// so, because the version beside it is one this run will not write.
			deselected++
			fields = append(fields, logger.Strs("waitingFor", rel.WaitingFor))
			logbridge.FromZerolog(a.log).Info("⊘ withheld until its providers release", fields...)
		case rel.Deselected:
			deselected++
			logbridge.FromZerolog(a.log).Info("⊝ not selected", fields...)
		case rel.CatchUp:
			releasing++
			logbridge.FromZerolog(a.log).Info("↻ catch-up", fields...)
		case rel.ChannelOnly:
			releasing++
			logbridge.FromZerolog(a.log).Info("◈ channel-only", fields...)
		default:
			releasing++
			logbridge.FromZerolog(a.log).Info("● changed", fields...)
		}
	}
	fields := []logger.Field{
		logger.Int("packages", len(pl.Order)),
		logger.Int("releasing", releasing),
		logger.Int("held", held),
	}
	if deselected > 0 {
		// Only when a selection was in force, so an unfiltered run's summary
		// line reads exactly as it always has.
		fields = append(fields, logger.Int("deselected", deselected))
	}
	if scriptOnly > 0 {
		// Same restraint: only a workspace that has none packages sees the
		// count at all.
		fields = append(fields, logger.Int("scriptOnly", scriptOnly))
	}
	logbridge.FromZerolog(a.log).Info("release plan ready", fields...)
}

// summarize prints one line per processed package plus totals, and returns
// how many packages failed and how many post-publish steps went wrong.
//
// The two counts are separate because they mean different things. A failed
// package did not release and the next run owes it one. A package with
// criticals *did* release: what is missing is part of its record, which no
// re-run will go back and write.
func (a *App) summarize(pl *plan.Plan, results map[string]*release.Result, took time.Duration) (failed, critical int) {
	published, skipped, cancelled := 0, 0, 0
	for _, name := range pl.Order {
		res, ok := results[name]
		if !ok {
			continue
		}
		critical += len(res.Critical)
		var fields []logger.Field
		var level logger.Level
		switch res.Status {
		case release.StatusPublished:
			published++
			// Published, but with something missing from its record: an error
			// line, because a released package nobody tagged is not news to
			// bury in the middle of a green summary.
			if len(res.Critical) > 0 {
				level = logger.LevelError
				fields = append(fields, logger.Errs("critical", res.Critical))
			} else {
				level = logger.LevelInfo
			}
			fields = append(fields, logger.Str("tag", pl.Releases[name].TagName()))
		case release.StatusFailed:
			failed++
			level = logger.LevelError
			fields = append(fields, logger.Err(res.Err), logger.Str("failedStage", res.FailedStage))
			if res.FailedStageLabel != "" {
				fields = append(fields, logger.Str("failedStageLabel", res.FailedStageLabel))
			}
		case release.StatusCancelled:
			// Interrupted, not failed: the next run owes it the same release.
			cancelled++
			level = logger.LevelWarn
		default:
			skipped++
			level = logger.LevelWarn
			if res.Blocked {
				// Planned, not attempted. Non-suppressible (§16).
				fields = append(fields, logger.Str("code", plan.CodeBlocked), logger.Str("blockedBy", res.BlockedBy))
			}
		}
		fields = append(fields, logger.Str("package", name), logger.Str("status", res.Status.String()), logger.Str("version", res.From.String()+" -> "+res.To.String()), logger.Str("channel", res.Channel), logger.Duration("took", res.Duration))
		logbridge.FromZerolog(a.log).Log(level, "summary", fields...)
	}
	// A deselected package is not unchanged — it has a version waiting for the
	// next run — so it is counted on its own and taken out of that total.
	// Narrow only ever touches releasing packages, so it can never overlap the
	// held ones. A changed none package is not unchanged either: it ran no
	// release, but calling it unchanged forever would misstate what it did.
	left := pl.Deselected()
	scriptOnly := 0
	for _, name := range pl.Order {
		if rel := pl.Releases[name]; rel != nil && !rel.IsReleasable() && rel.IsChanged() && !rel.Deselected {
			scriptOnly++
		}
	}
	fields := []logger.Field{
		logger.Int("published", published),
		logger.Int("failed", failed),
		logger.Int("skipped", skipped),
		logger.Int("cancelled", cancelled),
		logger.Int("held", len(pl.Held())),
	}
	if critical > 0 {
		// Only when there are any: a "critical: 0" on every healthy run trains
		// the eye to skip the field on the one run that carries it.
		fields = append(fields, logger.Int("critical", critical))
	}
	if len(left) > 0 {
		fields = append(fields, logger.Int("deselected", len(left)))
	}
	if scriptOnly > 0 {
		fields = append(fields, logger.Int("scriptOnly", scriptOnly))
	}
	fields = append(fields, logger.Int("unchanged", len(pl.Order)-len(results)-len(pl.Held())-len(left)-scriptOnly), logger.Duration("took", took))
	logbridge.FromZerolog(a.log).Info("done", fields...)
	return failed, critical
}
