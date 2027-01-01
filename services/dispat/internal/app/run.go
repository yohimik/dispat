package app

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	public "github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/filter"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/mining"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/dispat/services/dispat/internal/script"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
	"github.com/yohimik/kit/pkg/logger"
)

// Run script error policies: what a failing package does to its dependents
// (the --on-error flag every sweeping command takes).
const (
	// OnErrorSkip (default) skips the changed dependents of a failed package
	// — transitively, exactly like a release skips consumers of a failed
	// provider. Independent packages always keep running.
	OnErrorSkip = "skip"
	// OnErrorContinue still runs the dependents; the command's exit code
	// reports the failure either way.
	OnErrorContinue = "continue"
)

// IsValidOnError reports whether the value is a known error policy.
func IsValidOnError(v string) bool { return v == OnErrorSkip || v == OnErrorContinue }

// SinceAll is the reserved --since value selecting every package, changed or
// not — "do this everywhere".
const SinceAll = "all"

// RunOptions selects what RunScript runs over, beyond the script name.
type RunOptions struct {
	Runtime string
	// Settle overrides the configured rule for selected script groups only.
	Settle string
	// DistributionMode selects compiled templates or independent interpretation.
	// Empty preserves compilation for direct App callers.
	DistributionMode public.DistributionMode
	ReturnEndpoint   string
	ReturnListen     string
	// OnError is the failure policy for the failed package's dependents:
	// OnErrorSkip (the default when empty) or OnErrorContinue.
	OnError string
	// IgnoreOrder makes packages independent after selection.
	IgnoreOrder bool
	// Window is which packages the run covers: the release window or --since,
	// narrowed by the filter, expanded by --consumers.
	Window WindowOptions
	// Args are the arguments typed after `--`, appended to whatever command
	// each covered package resolves the name to. Every covered package gets
	// them, which is the point: `dispat run test -- --watch` is one intent
	// about the whole selection, not about whichever package happens to run
	// first.
	Args []string
}

// RunScript computes the plan and executes the named script inside each
// changed package that resolves it, with the package's full DISPAT_*
// environment. Unless IgnoreOrder is set, a package's script starts only
// after every changed provider's has finished, and independent packages run
// concurrently within the build concurrency budget.
//
// A package resolves the name through its own scripts, then its space's, then
// the top level's, so where a name is defined is what a run covers: a
// top-level script reaches every changed package, a space's reaches that
// space's, and a package's reaches that package alone. A covered package that
// resolves nothing completes as a no-op. A name nothing defines is an error,
// and so is an explicit selection — a --package, --space or --group term, or
// the package or space folder the command was invoked from — in which no
// package resolves it, because running nothing against what the user named is
// how a typo hides. A selection the window assembled on its own that resolves
// nothing completes as a reported no-op instead: the window claims only that
// packages changed, not that the script reaches them. opts decides which
// packages the run covers (see RunOptions); any failure makes the whole
// command fail.
func (a *App) RunScript(ctx context.Context, name string, opts RunOptions) (runErr error) {
	if err := a.checkDistributionMode(opts.DistributionMode); err != nil {
		return err
	}
	if err := a.checkReturnAddress(opts.ReturnEndpoint, opts.ReturnListen); err != nil {
		return err
	}
	if err := a.checkMarketplaceJournal(ctx, false); err != nil {
		return err
	}
	if !a.scriptDefinedAnywhere(name) {
		return a.unknownRunScript(name)
	}
	if err := a.reconcilePriorFirstRun(ctx); err != nil {
		return a.reportSweepRefusal(err)
	}
	if err := a.prepareExplicitLocalSlots(ctx); err != nil {
		return a.reportSweepRefusal(execution.NewDiagnostic(
			execution.CodeConfiguration, execution.CategoryConfiguration, executionConfigurationCauseErrorFormat, err))
	}

	// Who may start a sweep that reaches other machines, and whether it could
	// be coordinated at all: the refusals a release is held to, asked before
	// anything is planned. The run's return identity is refused, if at all,
	// once the plan is computed and before anything leaves this machine. A
	// sweep with no worker links asks nothing and is named nothing, which
	// keeps it the run it always was.
	identity := preparedFirstRunIdentity()
	var dispatchAhead *firstRunDispatchAhead
	if a.cfg.Execution.IsDistributed() {
		if err := a.checkExecutionEntry(ctx, runSweep); err != nil {
			return err
		}
		a.startExecutionRun()
		// The identity is made durable while the sources are captured and
		// the plan is computed: both stay on this machine, and nothing binds
		// the return listener, reads the journal or reaches another machine
		// before identity.await.
		identity = a.prepareFirstRunIdentityAhead(ctx, opts.ReturnEndpoint, opts.ReturnListen)
		defer func() {
			if err := identity.await(); err != nil {
				if !identity.isReported {
					runErr = errors.Join(runErr, a.reportSweepRefusal(err))
				}
				return
			}
			safe := a.coordinatorCloseErr == nil &&
				(a.coordinator == nil || a.isCoordinatorClosed) &&
				(!a.choreographyRetained || a.choreographyBound)
			inert, inertErr := a.isUnboundChoreographyInert()
			if inertErr != nil {
				runErr = errors.Join(runErr, inertErr)
			} else if inert {
				safe = firstRunSafeRetirementState
			}
			if finishErr := a.finishFirstRunIdentity(safe); finishErr != nil {
				a.logError(sweepIdentityRetainedLogText, finishErr)
				runErr = errors.Join(runErr, finishErr)
			}
		}()
		// The mailboxes are described and the return listener is started
		// while the plan is computed; the listener binds only once the
		// identity is durable and is closed before it is retired.
		dispatchAhead = a.prepareFirstRunDispatchAhead(ctx, a.newFirstRunDispatchAheadRequest(opts, identity))
		defer a.closeFirstRunDispatchAhead(dispatchAhead)
	}
	beforePlanning, err := a.capturePrePlanningSources(ctx)
	if err != nil {
		return a.reportSweepRefusal(err)
	}
	if beforePlanning != nil {
		defer beforePlanning.Close()
	}
	planningRefs, err := a.capturePlanningRefs(ctx, nil)
	if err != nil {
		return a.reportSweepRefusal(err)
	}
	var pl *plan.Plan
	if beforePlanning != nil {
		private, materializeErr := a.openPinnedPlanning(ctx, beforePlanning, planningRefs)
		if materializeErr != nil {
			return a.reportSweepRefusal(materializeErr)
		}
		pl, err = a.planFromMaterialization(ctx, private, nil)
		err = errors.Join(err, private.close())
	} else {
		pl, err = a.computePlan(ctx)
	}
	if err != nil {
		return err
	}
	if pl.IsFatal() {
		logbridge.FromZerolog(a.log).Error("refusing to run: the repository cannot produce a correct plan")
		return errors.New("no correct plan exists")
	}
	if err := identity.await(); err != nil {
		identity.isReported = true
		return a.reportSweepRefusal(err)
	}
	var sinceAnchor *execution.PinnedSinceAnchor
	if a.cfg.Execution.IsDistributed() {
		sinceAnchor, err = a.pinSweepSince(ctx, opts.Window.Since)
		if err != nil {
			return a.reportSweepRefusal(err)
		}
		if sinceAnchor != nil {
			opts.Window.Since = sinceAnchor.OID
		}
	}
	sel, covered, err := a.coveredSelection(ctx, pl, opts.Window)
	if err != nil {
		logbridge.FromZerolog(a.log).Error("cannot run the script",
			logger.Err(err),
		)
		return err
	}

	session := mining.NewSession(a.root, a.cfg.Execution, a.log, false, sonic.MarketplaceFactory{})
	defer session.Close()
	work := &scriptWork{session: session, settle: opts.Settle,
		app: a, pl: scriptSweepPlan(pl, opts.IgnoreOrder), name: name, args: opts.Args, onError: opts.OnError,
		miningPlan: scriptMiningPlan(pl, opts.IgnoreOrder, a.workspace != nil),
		// The workspace listing depends only on the plan, so it is built once
		// here and shared by every package's environment.
		wsVars: release.WorkspaceEnv(pl, a.log),
		runner: a.packageRunner(), runtime: opts.Runtime,
		covered: coveredReleases(pl, covered),
	}
	if err := work.checkRunScriptGroups(covered); err != nil {
		return err
	}
	if err := a.checkSweepPlacements(work, covered); err != nil {
		return err
	}
	var pinnedSources *execution.PinnedRunSources
	var pinnedInputs *execution.PinnedRunInputs
	if a.cfg.Execution.IsDistributed() {
		if err := a.recordFixedPlan(ctx, pl, ReleaseOptions{}, opts.DistributionMode); err != nil {
			return err
		}
		if err := a.finishPlanningRefs(ctx, planningRefs); err != nil {
			return a.reportSweepRefusal(err)
		}
		var rootRepository string
		pinnedSources, rootRepository, err = a.capturePinnedRunSources(ctx, pl, beforePlanning)
		if err != nil {
			return a.reportSweepRefusal(err)
		}
		defer pinnedSources.Close()
		if !samePinnedPlanningSources(beforePlanning, pinnedSources) {
			return a.reportSweepRefusal(fmt.Errorf(
				sweepPlanningBytesChangedErrorText))
		}
		selection, options, err := a.pinnedSweepDocuments(name, opts, covered)
		if err != nil {
			return a.reportSweepRefusal(err)
		}
		configFiles, err := a.pinnedConfigFiles()
		if err != nil {
			return a.reportSweepRefusal(err)
		}
		invocation, err := a.pinnedInvocation()
		if err != nil {
			return a.reportSweepRefusal(err)
		}
		pinnedInputs = &execution.PinnedRunInputs{
			Repositories: pinnedSources.Repositories, RepositoryCoordinates: a.pinnedRepositoryCoordinates(),
			ConfigFiles: configFiles, NativeRefs: a.pinnedNativeRefs, SinceAnchor: sinceAnchor,
			Invocation: invocation,
			Selection:  selection, Options: options, RootRepository: rootRepository,
		}
	}
	var returnChannel *runReturnChannel
	if dispatchAhead != nil {
		channel, takeErr := dispatchAhead.take()
		if takeErr != nil {
			return a.reportSweepRefusal(takeErr)
		}
		returnChannel = channel
	}
	if returnChannel != nil {
		defer func() {
			if closeErr := returnChannel.close(); closeErr != nil {
				logbridge.FromZerolog(a.log).Warn(returnChannelCloseFailureLogText,
					logger.Err(closeErr),
				)
			}
		}()
	}
	// With worker links the pool is opened here, and the coordinator owns
	// every ref the sweep creates until the deferred close deletes them.
	coordinator, err := a.openSweepDispatch(ctx, sweepDispatchRequest{
		work: work, mode: effectiveDistributionMode(opts.DistributionMode),
		onError: opts.OnError,
		covered: covered, returnChannel: returnChannel,
		pinnedSources: pinnedSources, pinnedInputs: pinnedInputs,
	})
	if coordinator != nil {
		defer a.closeCoordinator(ctx, coordinator)
	}
	if err != nil {
		return err
	}
	dispatchCtx := ctx
	sweepPolicy := newSweepPolicy(opts.OnError, coordinator, work.broker)
	var stopCompiledPicker func() error
	if sweepPolicy.SignedObservers {
		if _, startErr := work.broker.StartExecution(ctx); startErr != nil {
			return a.reportSweepRefusal(startErr)
		}
		pickerCtx, stopPicker, pickerErr := a.startCompiledLocalPicker(ctx, compiledLocalPickerOptions{
			Coordinator: coordinator, Broker: work.broker, Held: a.holdSweepPlan(work, covered, opts.OnError)})
		if pickerErr != nil {
			return a.reportSweepRefusal(pickerErr)
		}
		ctx = pickerCtx
		stopCompiledPicker = stopPicker
		defer func() {
			if stopCompiledPicker != nil {
				stopErr := stopCompiledPicker()
				if stopErr != nil {
					logbridge.FromZerolog(a.log).Error(sweepPickerUnsettledLogText,
						logger.Err(stopErr),
					)
				}
			}
		}()
	}
	started := time.Now()
	if coordinator != nil && a.choreographyBound {
		sweepPolicy.TaskOutcomeSettled = work.settleSweepTask
		sweepPolicy.TaskBlocked = work.blockSweepTask
	}
	if !a.cfg.Execution.IsDistributed() && a.localNodeSlots != nil {
		sweepPolicy.LocalSlots = a.localNodeSlots
		sweepPolicy.LocalRun = a.localSlotRunID
		sweepPolicy.SlotWait = config.ResolveExecutionDurations(a.cfg.Execution).Task
	}
	work.signedGroupState = &signedGroupState{signedGroupCtx: ctx}
	rep, drainErr := a.runSweep(ctx, work.pl, covered, work, sweepPolicy)
	work.signedGroupDrain.Wait()
	if work.signedGroupErr != nil {
		drainErr = errors.Join(drainErr, work.signedGroupErr)
	}
	if stopCompiledPicker != nil {
		drainErr = errors.Join(drainErr, stopCompiledPicker())
		stopCompiledPicker = nil
	}
	mergeCtx := ctx
	if drainErr == nil {
		mergeCtx = dispatchCtx
	}
	mergeErr := a.finishSweepDispatch(mergeCtx, coordinator, pl, rep, started)

	logbridge.FromZerolog(a.log).Info("run finished",
		logger.Str("script", name),
		logger.Int("ran", rep.Ran),
		logger.Int("failed", rep.Failed),
		logger.Int("skipped", rep.Skipped),
	)
	if drainErr != nil {
		logbridge.FromZerolog(a.log).Warn("run interrupted",
			logger.Err(drainErr),
		)
		return drainErr
	}
	// A selection that is empty to begin with is a clean no-op: nothing
	// changed, and a run over no packages has nothing to say.
	if len(covered) > 0 && rep.Resolved == 0 {
		if err := a.reportNothingResolved(name, sel, covered); err != nil {
			return err
		}
	}
	if rep.Failed > 0 {
		return fmt.Errorf("%d run script(s) failed", rep.Failed)
	}
	return mergeErr
}

// reportNothingResolved decides what a sweep that resolved the script in no
// covered package means. The script exists somewhere — the typo guard said so
// — but not where this run looked. A selection the user spelled out, with a
// --package, --space or --group term or by invoking the command from a
// package or space folder, is a claim that the script reaches those packages,
// and running nothing against that claim is how a typo hides — so it errors.
// A selection the window assembled on its own claims nothing: a changed
// window that happens to hold only packages outside the script's reach is an
// honest no-op, said out loud at info so a green sweep still explains itself.
func (a *App) reportNothingResolved(name string, sel filter.Result, covered []string) error {
	if sel.IsActive() {
		err := fmt.Errorf("no selected package defines script %q (selected: %s)",
			name, strings.Join(covered, ", "))
		logbridge.FromZerolog(a.log).Error("nothing to run",
			logger.Err(err),
		)
		return err
	}
	logbridge.FromZerolog(a.log).Info("script resolves in no covered package, nothing to do",
		logger.Str("script", name),
		logger.Strs("covered", covered),
	)
	return nil
}

func (a *App) unknownRunScript(name string) error {
	msg := fmt.Sprintf("no script %q is defined at the top level, in a space or in a package", name)
	if note, ok := lookupNote(name); ok {
		msg = note
	}
	err := errors.New(msg)
	logbridge.FromZerolog(a.log).Error("unknown run script",
		logger.Err(err),
	)
	return err
}

// scriptDefinedAnywhere reports whether any level of the configuration binds
// the name to a command. It is the typo guard, and it runs before the plan so
// a misspelling costs nothing: a name that exists somewhere may still turn out
// to reach none of the packages a run selects, which the run itself reports.
// The three cheap levels are asked first; only a name none of them knows is
// worth a package discovery, which is the one place a script defined solely in
// a package folder's own config file can be seen.
func (a *App) scriptDefinedAnywhere(name string) bool {
	configs := []*config.File{a.cfg}
	if a.workspace != nil {
		configs = configs[:0]
		for _, repo := range a.workspace.Repositories {
			if repo.Control || repo.Imported {
				configs = append(configs, repo.Config)
			}
		}
	}
	for _, cfg := range configs {
		if _, ok := cfg.Script(name); ok {
			return true
		}
		for _, sc := range cfg.Spaces {
			if _, ok := sc.Script(name); ok {
				return true
			}
		}
		for _, po := range cfg.Packages {
			if _, _, ok := public.FoldLookup(po.ScriptGroups, name); ok {
				return true
			}
			if _, _, ok := public.FoldLookup(po.Scripts, name); ok {
				return true
			}
		}
	}
	if a.workspace != nil {
		if spaces, err := config.ResolvedWorkspaceSpaceConfigs(a.workspace); err == nil {
			for _, sc := range spaces {
				if _, ok := sc.Script(name); ok {
					return true
				}
			}
		}
		pkgs, err := a.packages()
		if err != nil {
			return false
		}
		for _, p := range pkgs {
			if _, ok := p.Space.Script(name); ok {
				return true
			}
		}
		return false
	}
	// The two levels only the filesystem knows come last, cheapest first: a
	// space folder's own config file defines its scripts whether or not the
	// space discovered a single package, which the package walk below — the
	// one place a script defined solely in a package folder's file can be
	// seen — cannot answer for an empty space.
	if spaces, err := config.ResolvedSpaceConfigs(a.cfg, a.root); err == nil {
		for _, sc := range spaces {
			if _, ok := sc.Script(name); ok {
				return true
			}
		}
	}
	pkgs, err := a.packages()
	if err != nil {
		return false
	}
	for _, p := range pkgs {
		if _, ok := p.Space.Script(name); ok {
			return true
		}
	}
	return false
}

// scriptSweepPlan projects only the edges that order packages, carry
// exports and propagate failures. Selection and the plan digest use the
// original graph on every node. The snapshot retains its repository inputs.
func scriptSweepPlan(pl *plan.Plan, ignoreOrder bool) *plan.Plan {
	if !ignoreOrder {
		return pl
	}
	independent := *pl
	independent.Providers = nil
	return &independent
}

// Mining must still check the entire original repository closure. In a
// workspace its output checks cannot read another package's live exports
// once that package can run concurrently.
func scriptMiningPlan(pl *plan.Plan, ignoreOrder, workspace bool) *plan.Plan {
	if ignoreOrder && workspace {
		return freezeChoreographySweepPlan(pl)
	}
	return pl
}

// scriptWork is `dispat run`'s share of a sweep: one shell command per
// package, in the package's folder, with the release environment the pipeline's
// own stages see.
type scriptWork struct {
	settle  string
	session *mining.Session
	runtime string
	app     *App
	pl      *plan.Plan
	name    string
	args    []string // what followed `--`, appended to every package's command
	onError string   // the selected provider-failure policy for carried partial outputs
	wsVars  []string // the shared workspace listing, built once per run
	runner  script.Runnerx
	covered map[string]*plan.Release
	// miningPlan retains the provider graph even in an independent sweep.
	miningPlan *plan.Plan
	// coordinator places every package's task on the pool when the sweep has
	// worker links, and is nil for a sweep that runs everything here.
	coordinator *execution.Coordinator
	broker      *execution.FirstNodeBroker
	// roots are the folders the entry configuration declares the script
	// writes, which a task placed on another machine carries back.
	roots []string
	// tasks are the sweep's fixed reservation tasks once a pool is opened.
	tasks []execution.ReservationTask
	*signedGroupState
}

// The dispatch owns one drain for all signed siblings. Planning copies of
// scriptWork carry no locks and are made before this state is installed.
type signedGroupState struct {
	signedGroupDrain      sync.WaitGroup
	signedGroupCtx        context.Context
	signedGroupMu         sync.Mutex
	signedGroupErr        error
	signedGroupUnresolved map[string]error
}

func (w *scriptWork) stage() string { return "run:" + w.name }

// mergeProviderOutputs carries exports even through a package with no task.
func (w *scriptWork) mergeProviderOutputs(rel *plan.Release) {
	pkg := rel.Pkg.Name
	// Before anything of this package runs: the run-command counterpart of
	// the pipeline's per-package accumulation, transitive by construction
	// (each provider carried its own providers' exports before exporting).
	// Providers merge in name order, so a name two of them export resolves
	// deterministically; the package's own later export overrides either.
	provs := append([]string(nil), w.pl.Providers[pkg]...)
	sort.Strings(provs)
	for _, prov := range provs {
		// Only a provider the run actually covered has outputs worth carrying.
		if pr, ok := w.covered[prov]; ok {
			release.MergeOutputs(rel, pr.Outputs)
		}
	}
}

func (w *scriptWork) resolve(_ context.Context, rel *plan.Release) (task, error) {
	w.mergeProviderOutputs(rel)
	pkg := rel.Pkg.Name
	// Local groups bind their own admission and drain in resolveLocalScript.
	// A signed group runs only its individual member frames.
	if w.broker != nil {
		members, err := rel.Pkg.Space.RunScriptGroup(w.name)
		if err != nil {
			return nil, err
		}
		if len(members) != 0 {
			return func(ctx context.Context) error {
				return w.runSignedScriptGroup(ctx, rel, members)
			}, nil
		}
	}
	_, cmds, ok := public.FoldLookup(rel.Pkg.Space.Scripts, w.name)
	if !ok {
		if log := appLogAt(w.app.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(fmt.Sprintf("package does not define script %q, skipping", w.name),
				logger.Str("package", pkg),
				logger.Str("space", rel.Pkg.Space.Name),
			)
		}
		return nil, nil
	}
	return func(ctx context.Context) error {
		log := w.app.log.With().Str("package", pkg).Str("stage", w.stage()).Logger()
		logbridge.FromZerolog(log).Info("run script started")
		selection := runtimeSelection{runtime: rel.Pkg.Space.Runtime, overrides: rel.Pkg.Space.Runtimes, script: w.name, override: w.runtime}
		runner := w.app.selectRunner(selection, w.runner)
		seq := release.Sequence{Runner: runner, Dir: rel.Pkg.Dir, Stage: w.stage(),
			Commands: script.AppendArgsToLast(cmds, w.args),
			Log:      log, FailFast: true}
		handled, fallback, err := w.app.mine(ctx, w.session, w.miningPlan, rel, selection, cmds, w.wsVars, w.args...)
		if handled {
			return err
		}
		if fallback != nil {
			seq.Env = fallback
			return seq.RunMergingOutputs(ctx, rel)
		}
		if w.coordinator == nil {
			seq.Env = release.CommandEnv(w.pl, pkg, w.stage(), w.wsVars)
			return seq.RunMergingOutputs(ctx, rel)
		}
		return w.placeTask(ctx, rel, seq)
	}, nil
}

// placeTask runs one package's task wherever the sweep's pool places it, and
// merges what it exported onto the release exactly as the sequence run here
// merges it, so a consumer reads its providers' exports whichever machine
// produced them.
//
// The environment travels in its two halves, as a stage frame's does: the
// DISPAT_* pairs computed from the plan as they are, and the configuration's
// own pairs unresolved, so a value naming a secret is expanded on the node
// that runs the commands and never enters a mailbox (§28.3).
func (w *scriptWork) placeTask(ctx context.Context, rel *plan.Release, seq release.Sequence) error {
	pkg := rel.Pkg.Name
	outcome, err := w.coordinator.Sweep(ctx, execution.SweepTask{
		Request: release.StageRequest{
			Release:   rel,
			Stage:     w.stage(),
			Frame:     release.StageFrame{Commands: seq.Commands},
			Env:       release.ComputedCommandEnv(w.pl, pkg, w.stage(), w.wsVars),
			StaticEnv: rel.Pkg.Space.Env,
			Dir:       rel.Pkg.Dir,
		},
		Script:          w.name,
		Roots:           w.roots,
		ContinueOnError: w.onError == OnErrorContinue,
	})
	release.MergeOutputs(rel, outcome.Exports)
	return err
}

// newSweepPolicy is the drain policy of a sweep. A sweep whose packages are
// tasks of a signed graph, which peers claim and the first node's picker
// claims through the broker, observes every package: the broker alone spends
// the root budget on accepted claims, and a claim outside a budgeted window
// would otherwise never be settled.
func newSweepPolicy(onError string, coordinator *execution.Coordinator, broker *execution.FirstNodeBroker) sweepOptions {
	isSignedGraph := coordinator != nil && broker != nil && coordinator.GraphRootOID != choreographyAbsentIdentityText
	return sweepOptions{OnError: onError, SignedObservers: isSignedGraph, IsLongestChainFirst: !isSignedGraph}
}

// checkMarketplaceJournal stops a run or release whose marketplace jobs the signer's Sonic journal would refuse,
// before it takes a lock, writes a ref, logs that it started or announces anything: a refused command has done
// nothing. The check only reads the journal.
func (a *App) checkMarketplaceJournal(ctx context.Context, isRelease bool) error {
	return mining.NewSession(a.root, a.cfg.Execution, a.log, isRelease, sonic.MarketplaceFactory{}).CheckJournal(ctx)
}
