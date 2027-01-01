package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/graph"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/kit/pkg/logger"
)

// The package sweep: the one graph-ordered execution every command that covers
// a set of packages shares. It decides who runs, in what order, under which
// concurrency budget, and what a failure does to the dependents; the command
// supplies only what running means for one package.
//
// `dispat run` was the first of these and is still the shape of it — a script
// per package, providers first, independent packages together — but nothing in
// here knows about scripts. That is what lets `dispat autowriter` and the step
// commands ride the same rails, and what makes the next such command one small
// file rather than a copy of this one.

// task is one package's resolved work, ready to be run. A nil task means the
// package has nothing to do: a no-op, not a failure.
type task func(ctx context.Context) error

// packageWork is one command's per-package work inside a sweep.
//
// It comes in two phases because the sweep has to know a package had something
// to do even when the cascade skips it before it ever runs. resolve answers
// that question — and is where a work reports the packages it passes over, in
// its own words — while the task it returns is the work itself.
type packageWork interface {
	// stage is the value of the `stage` field on every event the sweep logs
	// about this work: "run:lint", "changelog", "autowriter".
	stage() string
	// resolve prepares one package's work. A nil task means the package has
	// nothing to do; an error fails that package alone, exactly as a failing
	// task does.
	resolve(ctx context.Context, rel *plan.Release) (task, error)
}

// sweepOptions is how a command parameterises the sweep.
type sweepOptions struct {
	// OnError is the failure policy for a failed package's dependents:
	// OnErrorSkip (the default when empty) or OnErrorContinue.
	OnError string
	// Budget is how many packages may run at once. Zero takes the configured
	// build concurrency, which is what the graph-shaped commands want; 1 is a
	// serial sweep, which is what the commands writing one shared resource —
	// the git index, a lock file — need.
	Budget int
	// LocalSlots applies only to an explicitly capacity-limited, no-link
	// command run. Distributed tasks use the signed broker and node slots.
	LocalSlots *execution.NodeSlotAuthority
	LocalRun   string
	SlotWait   time.Duration
	// TaskOutcomeSettled is the first-node v3 finality gate for a command
	// whose signed Result was admitted by the coordinator. It runs after the
	// command returns but before this package discharges its dependency edge.
	TaskOutcomeSettled func(context.Context, string, release.PackageOutcome) error
	// TaskBlocked persists a no-claim skip before its successor edges fire.
	TaskBlocked func(context.Context, string, string) error
	// SignedObservers marks a sweep whose tasks peers claim from the signed
	// task graph. Each package's task then only observes its task ref, and
	// the first-node broker charges the root budget, package weights and
	// node capacity from accepted claim to terminal. Bounding the observers
	// by that budget as well would leave a claimed result outside the
	// observed packages without the terminal that frees its node.
	SignedObservers bool
	// IsLongestChainFirst starts the package with the longest chain of
	// covered consumers first when more are ready than there are slots.
	// Only `dispat run` asks for it: the step commands print what they wrote
	// as each package finishes, and that listing keeps the order it had.
	IsLongestChainFirst bool
}

// sweepReport is what one sweep did, in counts. Resolved is independent of the
// other three: it records how many covered packages had something to do at all,
// which is what tells a sweep that covered only packages with nothing to do
// apart from one that genuinely did nothing. SkippedBy names, for every package
// the cascade skipped, the provider that blocked it, which is what a sweep's
// distributed summary lists beside the tasks that ran. FailedPackages names the
// packages that failed, sorted, so a summary can say what is left to repair.
type sweepReport struct {
	Ran, Failed, Skipped, Resolved int
	SkippedBy                      map[string]string
	FailedPackages                 []string
}

// outcome is one package's terminal state within a sweep, and the provider
// that blocked it when the cascade skipped it.
type outcome struct {
	failed, skipped, ran, defined bool
	blockedBy                     string
}

// sweep is the state of one sweep: the plan, the covered packages, the
// per-package outcomes (mu guards results; everything else is read-only once
// built) and the work being swept.
type sweep struct {
	app                *App
	pl                 *plan.Plan
	work               packageWork
	onError            string
	covered            map[string]*plan.Release
	results            map[string]*outcome
	mu                 sync.Mutex
	groups             *localScriptGroups
	localSlots         *execution.NodeSlotAuthority
	localRun           string
	slotWait           time.Duration
	taskOutcomeSettled func(context.Context, string, release.PackageOutcome) error
	taskBlocked        func(context.Context, string, string) error
	stopSettlement     func(error)
	settlementErr      error
}

// runSweep executes work over the covered packages, honouring the dependency
// graph: a package starts only after every covered provider has finished, and
// independent packages run concurrently within the budget.
//
// The returned error is the scheduler's alone — an interruption, or a graph
// that can never drain. A package's own failure is in the report, because what
// a failed or a wholly unresolved sweep means is the command's call: `dispat
// run` treats "nothing resolved" as the typo it usually is, while a step
// command over packages that turn out not to be releasing is an honest no-op.
func (a *App) runSweep(ctx context.Context, pl *plan.Plan, covered []string,
	work packageWork, opts sweepOptions) (sweepReport, error) {
	onError := opts.OnError
	if onError == "" {
		onError = OnErrorSkip
	}
	s := &sweep{
		app: a, pl: pl, work: work, onError: onError,
		covered:    coveredReleases(pl, covered),
		results:    make(map[string]*outcome, len(covered)),
		localSlots: opts.LocalSlots, localRun: opts.LocalRun, slotWait: opts.SlotWait,
		taskOutcomeSettled: opts.TaskOutcomeSettled,
		taskBlocked:        opts.TaskBlocked,
	}
	if s.taskOutcomeSettled != nil || s.taskBlocked != nil {
		var stop context.CancelCauseFunc
		ctx, stop = context.WithCancelCause(ctx)
		defer stop(nil)
		s.stopSettlement = stop
	}

	// The task graph: one node per covered package, edges from every covered
	// provider — the same shape the release executor schedules, at package
	// rather than stage granularity.
	sched := graph.NewScheduler[string]()
	for _, pkg := range covered {
		sched.Add(pkg)
	}
	// covered, not the map: its plan order keeps the scheduler's insertion
	// order — and with it the launch order — deterministic.
	for _, pkg := range covered {
		for _, prov := range pl.Providers[pkg] {
			if _, ok := s.covered[prov]; ok {
				sched.AddEdge(prov, pkg)
			}
		}
	}
	budget := opts.Budget
	if budget == 0 {
		// A work that must not run two packages at once says so itself, so no
		// caller can lose that by forgetting to ask for it.
		budget = budgetFor(work)
	}
	if budget == 0 {
		budget = a.cfg.BuildConcurrency
	}
	weight := func(pkg string) int {
		// The weight of a name the plan does not carry is one slot rather
		// than a panic in a scheduler goroutine: every name here comes from
		// the plan, and a sweep is the wrong place to discover it did not.
		rel := pl.Releases[pkg]
		if rel == nil || rel.Pkg == nil {
			return 1
		}
		return rel.Pkg.BuildWeight
	}
	if opts.SignedObservers {
		// The release executor accounts its signed-graph observers the same
		// way: one unit each, bounded by the finite graph, while the broker
		// alone spends the budget on accepted claims.
		budget = max(sched.Len(), sweepSignedObserverMinimumBudget)
		weight = func(string) int { return sweepSignedObserverWeight }
	}
	if opts.IsLongestChainFirst && budget > sweepSerialBudget && !opts.SignedObservers {
		// The package with the longest chain of covered consumers behind it
		// starts first: started last, that chain would run alone after every
		// shorter one has finished, while slots stand idle. With one slot no
		// order is shorter than another, so a serial sweep keeps its order,
		// and signed observers all start at once.
		sched.StartLongestPathFirst()
		if log := appLogAt(a.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(sweepLongestChainFirstLogText,
				logger.Str("stage", work.stage()),
				logger.Int(sweepBudgetLogKey, budget),
			)
		}
	}
	// Keep the scheduler's package admission order.
	// Within this window the actual command budget also counts siblings
	// that still run after their package has discharged its edges.
	if scripts, ok := work.(*scriptWork); ok && scripts.coordinator == nil && !opts.SignedObservers && scripts.hasLocalGroups() {
		s.groups = newLocalScriptGroups(scripts, budget)
	}
	// One class, one budget: a sweep reuses the executor's pump, build weights
	// included, so a heavyweight package occupies the slots it is worth here
	// too.
	drainErr := graph.Drain(ctx, sched,
		func(string) struct{} { return struct{}{} },
		func(struct{}) int { return budget },
		weight,
		func(pkg string) { s.execute(ctx, pkg) })

	if s.groups != nil {
		s.groups.drain.Wait()
	}
	if s.settlementErr != nil {
		return s.report(), s.settlementErr
	}
	return s.report(), drainErr
}

// serialWork marks the works that must not run two packages at once. The git
// index is one file and a repository has one HEAD, so anything committing,
// tagging or pushing is serial by nature; everything else writes only inside
// the package folder it was handed and rides the build budget.
type serialWork interface{ serial() bool }

// budgetFor asks the work whether it is one of those, answering 0 — "no
// opinion, take the configured budget" — when it is not.
func budgetFor(work packageWork) int {
	if s, ok := work.(serialWork); ok && s.serial() {
		return 1
	}
	return 0
}

// coveredReleases indexes the covered packages by name, which is how both the
// sweep and the works that carry data between packages ask "is this provider
// one of ours?" without walking the slice every time.
// A name the plan does not carry is left out rather than stored as a nil
// release: the callers ask this index whether a provider is one of theirs, and
// a present key holding nothing answers yes to a question it cannot support.
func coveredReleases(pl *plan.Plan, covered []string) map[string]*plan.Release {
	rels := make(map[string]*plan.Release, len(covered))
	for _, pkg := range covered {
		if rel := pl.Releases[pkg]; rel != nil {
			rels[pkg] = rel
		}
	}
	return rels
}

// report tallies the outcomes once the drain is over, when nothing else holds
// the mutex any more.
func (s *sweep) report() sweepReport {
	var rep sweepReport
	for pkg, res := range s.results {
		if res.skipped {
			rep.recordSkip(pkg, res.blockedBy)
		}
		if res.defined {
			rep.Resolved++
		}
		switch {
		case res.failed:
			rep.Failed++
			rep.FailedPackages = append(rep.FailedPackages, pkg)
		case res.skipped:
			rep.Skipped++
		case res.ran:
			rep.Ran++
		}
	}
	slices.Sort(rep.FailedPackages)
	return rep
}

// recordSkip names the provider that blocked one skipped package. The map is
// made on the first skip, so a sweep that skipped nothing reports nothing.
func (r *sweepReport) recordSkip(pkg, blockedBy string) {
	if r.SkippedBy == nil {
		r.SkippedBy = map[string]string{}
	}
	r.SkippedBy[pkg] = blockedBy
}

// blocker returns — with mu held by the caller — the first provider whose work
// failed or was skipped, or "".
func (s *sweep) blocker(pkg string) string {
	for _, prov := range s.pl.Providers[pkg] {
		if r, ok := s.results[prov]; ok && (r.failed || r.skipped) {
			return prov
		}
	}
	return ""
}

// execute takes one package through the sweep: resolve, cascade, run.
func (s *sweep) execute(ctx context.Context, pkg string) {
	res := &outcome{}
	defer func() {
		s.mu.Lock()
		s.results[pkg] = res
		s.mu.Unlock()
	}()

	log := s.app.log.With().Str("package", pkg).Str("stage", s.work.stage()).Logger()
	// A package handed out a moment before the interrupt has nothing to do
	// with it any more. The scheduler has already stopped launching; this
	// stops the one in flight from resolving and running, the same check the
	// release executor makes at the top of its own task.
	if ctx.Err() != nil {
		if log := appLogAt(log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug("run cancelled: package not started")
		}
		return
	}
	// What this package would do is asked before the cascade runs, so a package
	// skipped for a failed provider still counts as one the sweep reached.
	var t task
	var err error
	if s.groups != nil {
		t, err = s.resolveLocalScript(ctx, pkg)
	} else {
		t, err = s.work.resolve(ctx, s.covered[pkg])
	}
	if err != nil {
		res.failed = true
		logAppError(log, "package failed", err)
		return
	}
	res.defined = t != nil

	if s.onError == OnErrorSkip {
		// Providers finished before this package was handed out, so their
		// outcomes are final; a skipped provider cascades the skip.
		s.mu.Lock()
		blocker := s.blocker(pkg)
		s.mu.Unlock()
		if blocker != "" {
			if t != nil && s.taskBlocked != nil {
				settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), release.RecordTimeout)
				settleErr := s.taskBlocked(settleCtx, pkg, blocker)
				cancel()
				if settleErr != nil {
					s.recordSettlementError(pkg, settleErr)
					res.failed = sweepTaskFailedState
					return
				}
			}
			res.skipped, res.blockedBy = true, blocker
			logbridge.FromZerolog(log).Warn("package skipped: a dependency failed or was skipped",
				logger.Str("blockedBy", blocker),
			)
			return
		}
	}

	if t == nil {
		return // the work said its piece while resolving
	}
	var runErr error
	if s.groups != nil {
		runErr = t(ctx)
	} else {
		leased, slotErr := s.withLocalSlot(ctx, pkg, s.work.stage(), t)
		if slotErr != nil {
			res.failed = sweepTaskFailedState
			logAppError(log, sweepCapacityUnavailableLogText, slotErr)
			return
		}
		runErr = leased(ctx)
	}
	if s.taskOutcomeSettled != nil {
		status := release.PackageOutcome(choreographyAbsentIdentityText)
		if runErr != nil {
			status = release.OutcomeFailed
		}
		settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), release.RecordTimeout)
		settleErr := s.taskOutcomeSettled(settleCtx, pkg, status)
		cancel()
		if settleErr != nil {
			s.recordSettlementError(pkg, settleErr)
		}
		runErr = errors.Join(runErr, settleErr)
	}
	if err := runErr; err != nil {
		res.failed = true
		// A failure that names itself says so on the line: a script that
		// exited non-zero carries nothing and is logged as it always was, and
		// a task a node could not run carries its code, its class and the node.
		logAppError(log, "package failed", err)
		return
	}
	res.ran = true
}

// withLocalSlot acquires before launch. The returned task owns the lease
// through the command and its terminal journal write.
func (s *sweep) withLocalSlot(ctx context.Context, pkg, stage string, t task) (task, error) {
	if s.localSlots == nil {
		return t, nil
	}
	key := pkg + choreographyTaskPartSeparatorText + stage
	slot, err := waitLocalSweepSlot(ctx, s.localSlots, execution.NodeSlotIntent{
		Run: s.localRun, Task: key, Attempt: choreographyInitialAttemptCount,
		Weight: s.pl.Releases[pkg].Pkg.BuildWeight,
	}, s.slotWait)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context) error {
		runErr := t(ctx)
		status := choreographySucceededOutcomeName
		if runErr != nil {
			status = choreographyFailedOutcomeName
		}
		settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), compiledSweepSettlementTimeoutSeconds*time.Second)
		defer cancel()
		settleErr := s.localSlots.ReleaseLocalSettled(settleCtx, slot.ID,
			execution.NodeSlotLocalCompletion{Run: s.localRun,
				Task: key, Attempt: choreographyInitialAttemptCount, Status: status})
		return errors.Join(runErr, settleErr)
	}, nil
}

func (s *sweep) recordSettlementError(pkg string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.settlementErr == nil {
		s.settlementErr = fmt.Errorf(sweepTaskSettlementErrorFormat, pkg, err)
		s.stopSettlement(s.settlementErr)
	}
}
