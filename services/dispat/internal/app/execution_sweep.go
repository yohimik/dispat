// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

// A `dispat run` sweep executed on worker nodes (CCME §28.10).
//
// A sweep with worker links runs the way a distributed release runs its task
// graph, minus everything a release is for. The refusals are the same and come
// first: a worker may not start one, and a lock bypass beside worker links is
// refused. The plan is fixed and named, every link is probed, and each
// package's task goes through the coordinator, placed by the package's own
// `runOnly` as its build would be. What a sweep does not do is take a release
// lock: it records nothing and authorizes no effect a lock would have to
// fence, so its messages are bound to a generation drawn from its own run
// identity, and a release of the same repositories may run beside it.
//
// With no worker links every function here returns before it does anything,
// and the sweep is the one `dispat run` has always run: the same events, no
// lock, no mailbox and no summary.

import (
	"context"
	"sort"
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/kit/pkg/logger"
)

// checkSweepPlacements refuses a sweep that names a task only a worker may run
// while this invocation has no worker link to run it on.
//
// It is the release's own refusal asked of a sweep: a package whose `runOnly`
// pins its build to a worker is a package whose work must not run on the
// machine the run was started on, and a sweep's task is that work. A package
// the script does not reach has nothing to place and is passed over.
func (a *App) checkSweepPlacements(work *scriptWork, covered []string) error {
	if a.cfg.Execution.IsDistributed() {
		return nil
	}
	for _, rel := range work.resolveReachedReleases(covered) {
		space := rel.Pkg.Space
		placement := execution.ResolveStagePlacement(execution.StageBuild,
			space.RunOnly.ResolveBuild(), len(space.LoginScript) > 0)
		if !placement.IsDelegable() {
			continue
		}
		err := execution.NewDiagnostic(execution.CodeConfiguration, execution.CategoryConfiguration,
			"%s states runOnly %q for its build stage and this invocation has no worker link: "+
				"its %s task may only run on a worker, and there is none to run it on",
			rel.Pkg.Name, space.RunOnly.ResolveBuild(), work.stage())
		a.logError("cannot run the script", err, logger.Str("script", work.name))
		return err
	}
	return nil
}

// resolveReachedReleases is every covered package the swept script reaches, in
// the plan's order: the packages that would have a task at all.
func (w *scriptWork) resolveReachedReleases(covered []string) []*plan.Release {
	reached := make([]*plan.Release, 0, len(covered))
	for _, name := range covered {
		rel := w.covered[name]
		if rel == nil {
			continue
		}
		if _, isDefined := rel.Pkg.Space.Script(w.name); !isDefined {
			continue
		}
		reached = append(reached, rel)
	}
	return reached
}

// openSweepDispatch fixes the plan, probes every link and opens the pool a
// sweep with worker links places its tasks on, and answers nil for a sweep
// that has none.
//
// The coordinator is answered even when the probe refused the pool, because it
// already owns the probe branches it created and the caller's deferred close
// is what deletes them.
type sweepDispatchRequest struct {
	work          *scriptWork
	mode          string
	onError       string
	covered       []string
	returnChannel *runReturnChannel
	pinnedSources *execution.PinnedRunSources
	pinnedInputs  *execution.PinnedRunInputs
}

func (a *App) openSweepDispatch(ctx context.Context, request sweepDispatchRequest) (*execution.Coordinator, error) {
	if !a.cfg.Execution.IsDistributed() {
		return nil, nil
	}
	work, covered, returnChannel := request.work, request.covered, request.returnChannel
	pins := a.newRuntimePins()
	if err := pins.sweep(ctx, work, covered); err != nil {
		return nil, a.reportSweepRefusal(err)
	}
	if request.pinnedInputs != nil && len(pins.images) > 0 {
		request.pinnedInputs.DockerImages = pins.images
	}
	work.roots, _ = a.cfg.FindRunOutputs(work.name)
	// The probe and the reserved task refs name the same fixed sweep. Build the
	// task list once, before preflight, and reuse it for initialization.
	var tasks []execution.ReservationTask
	for _, rel := range work.resolveReachedReleases(covered) {
		space := rel.Pkg.Space
		tasks = append(tasks, execution.ReservationTask{
			Task: rel.Pkg.Name + choreographyTaskPartSeparatorText + execution.KindRun, Kind: execution.KindRun,
			Platforms: space.BuildPlatforms,
			Placement: execution.ResolveStagePlacement(execution.StageBuild,
				space.RunOnly.ResolveBuild(), len(space.LoginScript) > choreographyNoEntriesCount),
		})
	}
	if len(tasks) == choreographyNoEntriesCount {
		return nil, nil
	}
	work.tasks = tasks
	graphDigest, err := execution.DigestSweepTasks(a.planDigest, work.name, tasks)
	if err != nil {
		return nil, a.reportSweepRefusal(err)
	}
	// A sweep takes no lock, so its links reach the release remote as it was
	// resolved when the sweep started.
	coordinator, err := a.newCoordinator(ctx, execution.FormatSweepGeneration(a.runID), nil, a.coordination)
	if err != nil {
		return nil, a.reportSweepRefusal(err)
	}
	if err := setChoreographyCoordinatorMode(coordinator, request.mode, a.cfg.Execution); err != nil {
		return coordinator, a.reportSweepRefusal(err)
	}
	coordinator.PinnedInputs = request.pinnedInputs
	_, _, _, completeGraphDigest, err := a.sweepChoreographyInventory(sweepChoreographyInventoryOptions{
		Coordinator:         coordinator,
		Work:                work,
		Covered:             covered,
		Tasks:               tasks,
		OnError:             request.onError,
		SemanticGraphDigest: graphDigest,
	})
	if err != nil {
		return coordinator, a.reportSweepRefusal(err)
	}
	coordinator.GraphDigest = completeGraphDigest
	if returnChannel == nil {
		return coordinator, a.reportSweepRefusal(execution.NewDiagnostic(
			execution.CodeConfiguration, execution.CategoryConfiguration,
			sweepMissingReturnChannelErrorText))
	}
	coordinator.ReturnEndpoint = returnChannel.endpoint
	coordinator.ReturnCertSHA256 = returnChannel.certPin
	coordinator.PinnedSources = request.pinnedSources
	if err := a.prepareRunChoreographyBootstrap(ctx, coordinator); err != nil {
		return coordinator, a.reportSweepRefusal(err)
	}
	if err := a.bindProbeReturnHandler(coordinator, returnChannel); err != nil {
		return coordinator, a.reportSweepRefusal(err)
	}
	coordinator.ReserveChoreographyTasksAhead(a.sweepReservationDrafts(coordinator, work, covered))
	if err := coordinator.Preflight(ctx, work.resolvePlatforms(covered)); err != nil {
		return coordinator, a.reportSweepRefusal(err)
	}
	if err := a.openDispatch(ctx, coordinator, work.pl); err != nil {
		return coordinator, a.reportSweepRefusal(err)
	}
	if len(covered) > choreographyNoEntriesCount {
		specs, budgets, err := sweepChoreographySpecs(sweepChoreographySpecOptions{
			Plan:          work.pl,
			Covered:       covered,
			Tasks:         tasks,
			Roster:        coordinator.ChoreographyNodes(),
			BuildCapacity: a.cfg.BuildConcurrency,
		})
		if err != nil {
			return coordinator, a.reportSweepRefusal(err)
		}
		applyChoreographyRetrySafety(specs, coordinator.JoinPolicy.RetryAfterUncertainAttempt)
		applyChoreographyAttemptLimit(specs, coordinator.JoinPolicy)
		bindNewRunInputIdentity(coordinator, specs)
		if err := bindHybridTaskPolicy(coordinator, specs, graphDigest); err != nil {
			return coordinator, a.reportSweepRefusal(err)
		}
		templates, err := compileSweepChoreographyTemplates(coordinator, work, specs)
		if err != nil {
			return coordinator, a.reportSweepRefusal(err)
		}
		onError := request.onError
		if onError == choreographyAbsentIdentityText {
			onError = OnErrorSkip
		}
		policies := sweepChoreographyPackagePolicies(work.pl, covered, onError)
		binding := execution.ChoreographyRunBinding{Run: coordinator.Run,
			Generation: coordinator.Generation, PlanDigest: coordinator.PlanDigest}
		digest, err := execution.DigestChoreographyLogicalGraph(execution.ChoreographyLogicalGraphInventory{
			Binding: binding, AlgorithmVersion: coordinator.AlgorithmVersion,
			SemanticGraphDigest: graphDigest, Tasks: specs,
			Templates: templates, PackagePolicies: policies})
		if err != nil {
			return coordinator, a.reportSweepRefusal(err)
		}
		if digest != coordinator.GraphDigest {
			return coordinator, a.reportSweepRefusal(execution.NewDiagnostic(
				execution.CodeIntegrity, execution.CategoryIntegrity,
				sweepDescriptorMismatchErrorText))
		}
		policy, err := newSweepOutcomeEvaluator(work.pl, covered, onError)
		if err != nil {
			return coordinator, a.reportSweepRefusal(err)
		}
		broker, err := a.initializeAndBindChoreography(ctx, choreographyBindOptions{
			Coordinator: coordinator, ReturnChannel: returnChannel,
			Tasks: specs, Templates: templates, PackagePolicies: policies,
			SemanticGraphDigest: graphDigest, Budgets: budgets,
			OutcomePolicy: policy,
			ResolveBindingsFactory: func(persist *execution.GitChoreographyPersist,
				ledgerRootOID string) (func(context.Context, string, string) (execution.ChoreographyTaskBindings, error), error) {
				return a.newSweepChoreographyBindingCache(sweepChoreographyBindingCacheOptions{
					Coordinator: coordinator, Work: work, Tasks: specs,
					Persist: persist, LedgerRootOID: ledgerRootOID})
			},
		})
		if err != nil {
			return coordinator, a.reportSweepRefusal(err)
		}
		work.broker = broker
	}
	work.coordinator = coordinator
	// Read from the entry configuration alone, as §28.10 requires: an imported
	// or linked repository's own declaration is validated where its file is
	// read and never consulted.
	return coordinator, nil
}

// resolvePlatforms is what every task of the sweep requires of the node that
// would run it, and where the sweep is allowed to place it: the package's own
// `buildPlatforms` and `runOnly`, read as its build would read them.
func (w *scriptWork) resolvePlatforms(covered []string) []execution.PackagePlatforms {
	reached := w.resolveReachedReleases(covered)
	wanted := make([]execution.PackagePlatforms, 0, len(reached))
	for _, rel := range reached {
		space := rel.Pkg.Space
		wanted = append(wanted, execution.PackagePlatforms{
			Package:   rel.Pkg.Name,
			Platforms: space.BuildPlatforms,
			Placement: execution.ResolveStagePlacement(execution.StageBuild,
				space.RunOnly.ResolveBuild(), len(space.LoginScript) > 0),
		})
	}
	return wanted
}

// reportSweepRefusal writes a sweep's preflight refusal where it is decided,
// with the code, the class and the work it is about already on it.
func (a *App) reportSweepRefusal(err error) error {
	a.logError("cannot dispatch this sweep", err)
	return err
}

// finishSweepDispatch merges what the delegated tasks carried back, once every
// task has answered, and prints the distributed summary. It does nothing for a
// sweep that delegated nothing.
//
// An interrupted sweep merges nothing: the operator asked it to stop, and a
// root assembled from whichever tasks happened to answer before the interrupt
// is a root nobody asked for.
func (a *App) finishSweepDispatch(ctx context.Context, coordinator *execution.Coordinator,
	pl *plan.Plan, rep sweepReport, started time.Time) error {
	if coordinator == nil {
		return nil
	}
	var mergeErr error
	if ctx.Err() == nil {
		mergeErr = coordinator.MergeSweepOutputs(ctx)
		if mergeErr != nil {
			a.logError("run artifacts could not be merged", mergeErr)
		}
	} else {
		logbridge.FromZerolog(a.log).Warn("run outputs not merged: the sweep was interrupted",
			logger.Str("run", a.runID),
		)
	}
	execution.RunSummary{
		Run:              a.runID,
		Local:            a.sender.Node,
		Order:            pl.Order,
		Tasks:            a.formatSegmentedTasks(coordinator),
		Blocked:          formatSkippedTasks(rep.SkippedBy),
		Wall:             time.Since(started),
		Invocations:      coordinator.GitInvocations(),
		DistributionMode: coordinator.Mode,
	}.Summarize(a.log)
	return mergeErr
}

// formatSkippedTasks are the packages the sweep's cascade skipped, each with
// the provider that blocked it, in name order: the summary puts them in the
// plan's order itself.
func formatSkippedTasks(skippedBy map[string]string) []execution.BlockedTask {
	names := make([]string, 0, len(skippedBy))
	for name := range skippedBy {
		names = append(names, name)
	}
	sort.Strings(names)
	blocked := make([]execution.BlockedTask, 0, len(names))
	for _, name := range names {
		blocked = append(blocked, execution.BlockedTask{Package: name, Reason: skippedBy[name]})
	}
	return blocked
}
