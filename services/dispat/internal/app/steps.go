package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/dispat/services/dispat/internal/script"
	"github.com/yohimik/kit/pkg/logger"
)

// The standalone step commands — changelog, autoversion, autowriter, commit,
// github — expose the release pipeline's native steps to custom flows, so a
// stage script can run a step at the moment the flow needs it (a changelog
// written before the release commit lands inside the tagged tree) and the
// release stage later finds the work done and skips it.
//
// They cover packages the same way `dispat run` does and sweep them the same
// way, which is what makes one selection rule serve every command in the
// program. What they add is the rule below: a step acts on a package the plan
// is releasing, and a package a wider window pulled in with nothing pending is
// a no-op rather than a failure.

// stepPlan computes the quiet plan the step commands run against: diagnostics
// printed, no graph (a stage-script invocation must not spam the full plan),
// and a fatal plan refused exactly like every other command.
func (a *App) stepPlan(ctx context.Context) (*plan.Plan, error) {
	pl, err := a.plan(ctx)
	if err != nil {
		return nil, err
	}
	a.printDiagnostics(pl)
	if pl.IsFatal() {
		logbridge.FromZerolog(a.log).Error("refusing to run: the repository cannot produce a correct plan")
		return nil, fmt.Errorf("no correct plan exists")
	}
	return pl, nil
}

// sweepStep runs one step command's sweep and maps it onto the command's
// error. Unlike `dispat run`, a sweep in which no package had anything to do is
// not a mistake here: a custom flow calls these on every release, and a run
// where the selected packages turn out to have nothing pending is the ordinary
// case, so failing it would break the flow over a quiet day.
func (a *App) sweepStep(ctx context.Context, pl *plan.Plan, covered []string,
	work packageWork, onError, headline string) (sweepReport, error) {
	rep, drainErr := a.runSweep(ctx, pl, covered, work, sweepOptions{OnError: onError})
	a.logStepSummary(work.stage(), headline, rep)
	if drainErr != nil {
		logbridge.FromZerolog(a.log).Warn(headline+" interrupted",
			logger.Err(drainErr),
		)
		return rep, drainErr
	}
	if rep.Failed > 0 {
		return rep, fmt.Errorf("%s failed for %d package(s): %w", headline, rep.Failed, errPackagesFailed)
	}
	return rep, nil
}

// errPackagesFailed marks a step sweep that ran to its end with failed
// packages, as against one that was interrupted or never started; it is the
// only failure a record command's --ignore-errors forgives.
var errPackagesFailed = errors.New("package work failed")

// logStepSummary closes a step sweep. A failure raises it to a warning that
// names every package left failed or skipped, because those are the records
// an operator repairs later, and the per-package errors may be far above.
func (a *App) logStepSummary(stage, headline string, rep sweepReport) {
	if rep.Failed == 0 {
		logbridge.FromZerolog(a.log).Info(headline+" finished",
			logger.Str("stage", stage),
			logger.Int("ran", rep.Ran),
			logger.Int("failed", rep.Failed),
			logger.Int("skipped", rep.Skipped),
		)
		return
	}
	fields := []logger.Field{
		logger.Str("stage", stage),
		logger.Int("ran", rep.Ran),
		logger.Int("failed", rep.Failed),
		logger.Int("skipped", rep.Skipped),
		logger.Strs("failedPackages", rep.FailedPackages),
	}
	if len(rep.SkippedBy) > 0 {
		fields = append(fields, logger.Strs("skippedPackages", slices.Sorted(maps.Keys(rep.SkippedBy))))
	}
	logbridge.FromZerolog(a.log).Warn(headline+" finished with failures", fields...)
}

// forgiveRecordFailures applies a record command's --ignore-errors. A
// changelog entry or a GitHub release that could not be written must not turn
// a package that already published into a failed one, which would skip every
// consumer of a release that is out: the failure has been logged with its
// diagnostic and named in the summary, and a later `--since all` writes what
// is missing. A sweep that was interrupted, or a command refused before it
// wrote anything, is not such a failure and still fails.
func (a *App) forgiveRecordFailures(err error, isIgnoringErrors bool, headline string) error {
	if !isIgnoringErrors || !errors.Is(err, errPackagesFailed) {
		return err
	}
	logbridge.FromZerolog(a.log).Info(headline + ": exiting 0 under --ignore-errors; --ignore-errors=false fails the command instead")
	return nil
}

// Only the standalone step selects a stage runtime. Replay uses the original
// host runner. Every member sees the same lock file as an ordinary command.
func (a *App) syncLockSequence(pkg *model.Package, host script.Runnerx, isStandalone bool) release.Sequence {
	if isStandalone {
		host = a.stageRunner(pkg.Space, public.FlowStageSyncLock, host)
	}
	seq := release.Sequence{
		Runner: host, Dir: pkg.Dir, Stage: public.FlowStageSyncLock, FailFast: true,
		Commands:     pkg.Space.AutoVersion.SyncLock,
		ScriptGroups: pkg.Space.StageScriptGroups[public.FlowStageSyncLock],
	}
	if len(seq.ScriptGroups) > 0 {
		seq.GroupExecution = release.NewGroupExecution(pkg.Space.AutoVersion.SyncLockConcurrency)
	}
	return seq
}

// syncLock runs the named packages in order. A package's group members use
// its syncLock capacity and finish before the next package starts. The caller
// decides which packages need it; a space without these scripts is skipped.
func (a *App) syncLock(ctx context.Context, pl *plan.Plan, pkgs []string) error {
	if len(pkgs) == 0 {
		if log := appLogAt(a.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug("syncLock: nothing was rewritten, nothing to regenerate")
		}
		return nil
	}
	wsVars := release.WorkspaceEnv(pl, a.log)
	runner := a.packageRunner()
	for _, name := range pkgs {
		if err := ctx.Err(); err != nil {
			return err
		}
		rel := pl.Releases[name]
		av := rel.Pkg.Space.AutoVersion
		if av == nil || len(av.SyncLock) == 0 {
			continue
		}
		log := a.log.With().Str("package", name).Str("stage", "syncLock").Logger()
		seq := a.syncLockSequence(rel.Pkg, runner, true)
		seq.Env = release.CommandEnv(pl, name, public.FlowStageSyncLock, wsVars)
		seq.Log = log
		if err := runSyncLockSequence(ctx, seq, name+":syncLock"); err != nil {
			logbridge.FromZerolog(log).Error("syncLock failed",
				logger.Err(err),
			)
			return err
		}
		logbridge.FromZerolog(log).Info("syncLock succeeded")
	}
	return nil
}

func runSyncLockSequence(ctx context.Context, seq release.Sequence, source string) error {
	defer seq.GroupExecution.Wait()
	err := seq.RunDiscardingOutputs(ctx, source)
	seq.GroupExecution.Wait()
	if seq.GroupExecution.IsUnsettled() {
		return errors.Join(err, script.ErrProcessGroupUnsettled)
	}
	return err
}

// releasing reports whether the plan is releasing this package, saying so when
// it is not. Only --since and --consumers can put a package with nothing
// pending in front of a step command; the default window is the releasing
// packages themselves.
func (a *App) releasing(rel *plan.Release) bool {
	if rel.IsReleasing() {
		return true
	}
	logbridge.FromZerolog(a.log).Info("package is not releasing, nothing to do",
		logger.Str("package", rel.Pkg.Name),
	)
	return false
}
