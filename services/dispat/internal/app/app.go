// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

// Package app is the application: it plans and releases the monorepo. The two
// operations a user can ask for — see the plan, run the plan — are methods on
// App, callable with nothing but a configuration and a logger, so the cli
// package stays a thin command-line controller (flags in, exit code out) and
// any other front end could drive the same struct.
package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/pkg/ccme"
	"github.com/yohimik/dispat/pkg/scanner"
	"github.com/yohimik/kit/pkg/clock"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/globx"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/kit/pkg/logger"
)

// App holds everything one run needs: the monorepo root, its validated
// configuration, the logger the run reports through, the git client and the
// manifest scanner (swappable in tests).
type App struct {
	legacyRuntimeWarning, osRuntimeWarning sync.Once
	root                                   string
	cfg                                    *config.File
	log                                    zerolog.Logger
	git                                    *gitx.LocalGitx
	scan                                   scanner.Scannerx
	// clk is the clock the composition root made: every wait, deadline and
	// stamp the App hands to the packages it builds is measured on it.
	clk clock.Schedulerx
	// workspace is nil for legacy single-repository behavior. In polyrepo
	// mode it is the immutable ownership map shared by every command.
	workspace *config.Workspace
	// configSourceRoot confines all configuration references for a private
	// planner to its immutable materialization. Ordinary Apps leave it empty.
	configSourceRoot string

	// sender is who this process is when it takes part in distributed
	// execution, and the zero sender when it does not. It is resolved once,
	// here, so that every event this run sends is named by the same decision
	// the run logger was named by.
	sender release.Sender

	// The discovered workspace, remembered for the run. Discovery walks the
	// filesystem and is repeatable rather than cheap, and one invocation asks
	// for it several times over: exec's subjects, a step's tag mask, and the
	// plan itself. See discovery and packages.
	discoveryOnce sync.Once
	discovered    workspaceDiscovery
	pkgsOnce      sync.Once
	pkgs          []*model.Package
	pkgsErr       error

	// The spaces as they effectively are — the root file's entries with each
	// space folder's own config file merged over them — remembered for the
	// same reason as pkgs: one exec invocation can ask for a space's scripts
	// and its env separately. See spaces.
	spacesOnce sync.Once
	spaceCfgs  []spaceOwner
	spacesErr  error

	// ignoreTags are tag names masked from baseline resolution when this
	// invocation is a step command wired to a running release; see stepenv.go.
	ignoreTags             []string
	ignoreTagsByRepository map[string][]string

	// receipts are the publication receipts a single history settled under its
	// lock and writes while it runs; nil when it pushes no records.
	receipts *receiptLedger

	// releaseLock is the remote release lock this run acquired for a single
	// history, nil in a composed workspace (where the recorder holds one per
	// repository) and nil under a bypass. It is kept because ownership is a
	// question a distributed run asks again later, not only once.
	releaseLock              *release.Lock
	publicationExclusionOnce sync.Once
	publicationExclusionErr  error
	// ownership is the gate every new effect of this release passes: each
	// publication, local or delegated, and each assignment of a distributed
	// run. It is opened once the locks are held and is nil for a run that
	// holds none, which then asks nothing (CCME §28.6).
	ownership *execution.OwnershipGate
	// coordination is the remote a worker link with no endpoint reaches, as
	// resolved when a run that dispatches started: the release remote's name
	// and push URL. It is empty when every link states an endpoint.
	coordination coordinationRemote
	// coordinator is this run's distributed execution, kept so that the
	// closing summary can ask it what every task came to. It is nil for every
	// run that delegates nothing, and the summary then prints nothing.
	coordinator *execution.Coordinator
	// returnJournal owns the protected first-node TLS identity and the active
	// run locator before a distributed release can push its first lock.
	returnJournal        *firstRunJournal
	localNodeSlots       *execution.NodeSlotAuthority
	localTaskLeases      sync.Map
	localSlotRunID       string
	choreographyRetained bool
	choreographyBound    bool
	// choreographySegments is each task's hybrid partition, for the summary.
	choreographySegments map[string]string
	coordinatorCloseErr  error
	// isCoordinatorClosed records that the coordinator's refs were closed, so
	// the deferred close that guards every early return of a run does nothing
	// once the closing phase has closed them before the locks went back.
	isCoordinatorClosed bool

	// runID names this run when it spreads over several machines, and is
	// empty for every run that does not: it is generated once, before the
	// plan is fixed, so that the line naming the plan can also name the run
	// every assignment of it will carry.
	runID string
	// planDigest is the name of the plan this run fixed, remembered by the
	// one place that computes it so that the coordinator can state it in
	// every assignment without digesting the plan a second time.
	planDigest string
	// plannedHeads are the repository heads the fixed plan was computed
	// against, keyed by repository identity and by the empty name for a single
	// history. Every prepared input state a node builds from descends from
	// exactly these commits (§28.3), so they are read once, where the digest
	// reads them, rather than asked of git again later.
	plannedHeads map[string]string
	// pinnedNativeRefs is the exact tag inventory bracketed around planning
	// when remote workers must recompute that plan from pinned inputs.
	pinnedNativeRefs   []execution.PinnedNativeRef
	planningInvocation PlanningConfigInvocation
	planningRemotes    map[string]planningRemoteCoordinate

	// owedAtHead are the pairs E201 refuses in the plan this invocation
	// selected: a provider it would release at the baseline commit of a
	// consumer it still owes. Written by selectedPlan, read by releaseBlocked.
	owedAtHead []plan.OwedPair

	// plannedOptions are the planner inputs the last plan was computed from,
	// kept for the consumers that need the input rather than the result: a
	// distributed run digests the plan together with what it was planned
	// from (§28.3), and --since asks the planner which packages a range
	// addresses. Assembling those inputs a second time would resolve every
	// source repository's record target again. Written by plan alone, which
	// is the only place a plan is computed.
	plannedOptions plan.Options
}

// workspaceDiscovery is the workspace as it lies on disk, before any
// dependency declaration is judged.
type workspaceDiscovery struct {
	packages []*model.Package
	declared []config.DeclaredDependency
	excluded []config.ExcludedDir
	err      error
}

// discovery walks the workspace once per App. Discovery is deterministic and
// side-effect free, so remembering its answer changes nothing about what a
// caller sees; it only stops the same walk being paid for two and three
// times in one invocation.
func (a *App) discovery() workspaceDiscovery {
	a.discoveryOnce.Do(func() {
		d := &a.discovered
		d.packages, d.declared, d.excluded, d.err = config.DiscoverWorkspacePackagesWithin(a.cfg, a.root, a.workspace, a.configSourceRoot)
	})
	return a.discovered
}

// forgetDiscovery drops the remembered walk once compute has rewritten the
// files it was read from, so a later caller on this App reads them as they
// now are, the way alignDeclaredList keeps a.cfg in step with disk.
func (a *App) forgetDiscovery() {
	a.discoveryOnce, a.discovered = sync.Once{}, workspaceDiscovery{}
	a.pkgsOnce, a.pkgs, a.pkgsErr = sync.Once{}, nil, nil
}

// packages is the discovered workspace. A single history answers with every
// package on disk whatever its dependency declarations say; a composed
// workspace also refuses invalid declarations, as config.DiscoverWorkspace
// does.
func (a *App) packages() ([]*model.Package, error) {
	a.pkgsOnce.Do(func() {
		found := a.discovery()
		a.pkgs, a.pkgsErr = found.packages, found.err
		if a.workspace == nil || found.err != nil {
			return
		}
		if _, _, err := config.ValidatePlanDependencies(found.packages, found.declared, a.workspace); err != nil {
			a.pkgs, a.pkgsErr = nil, err
		}
	})
	return a.pkgs, a.pkgsErr
}

// errAppWithoutClock is New's refusal of a nil clock. It panics at once
// rather than at the first wait, which may be far into a run.
var errAppWithoutClock = errors.New("app: the app has no clock: give New one")

// Settings is what New assembles an App from: the clock it measures its time
// on, the repository root and configuration, the composed repository
// ownership map (nil for one monorepo), and the logger.
type Settings struct {
	Clock     clock.Schedulerx
	Root      string
	Config    *config.File
	Workspace *config.Workspace
	Log       zerolog.Logger
}

// New assembles an App from settings. A nil settings.Clock panics with
// errAppWithoutClock.
func New(settings Settings) *App {
	clk, root, cfg, workspace, log := settings.Clock, settings.Root, settings.Config, settings.Workspace, settings.Log
	if clk == nil {
		panic(errAppWithoutClock)
	}
	git := &gitx.LocalGitx{Dir: root, Log: log}
	if cfg.Commit != nil {
		// The configured identity covers every commit and annotated tag the
		// run creates, so CI needs no `git config` step.
		git.Name, git.Email = cfg.Commit.Name, cfg.Commit.Email
	}
	return &App{clk: clk, root: root, cfg: cfg, workspace: workspace, log: log, git: git, scan: scanner.New(),
		sender: execution.ResolveSender(cfg.Execution, false, os.Environ())}
}

// Status computes the plan and reports it — diagnostics, then the full graph
// with versions and channel transitions — without executing, tagging or
// writing anything. It takes the release's own options because it is that
// release seen in advance: the same selection, narrowed the same way, so what
// the graph shows is what `dispat release` with those flags would do.
//
// It returns an error only when no correct plan exists (a repository-scoped
// failure), when a linked fleet checkout is behind the branches release would
// compare it with, when --strict refuses the selection, or when
// --require-release finds nothing to release. A unit-scoped finding is reported and tolerated:
// seeing the plan is the point of the operation, and the plan it printed is the
// one a release would use.
func (a *App) Status(ctx context.Context, opts ReleaseOptions) error {
	if err := a.checkDistributionMode(opts.DistributionMode); err != nil {
		return err
	}
	if err := a.refuseStaleFleet(ctx); err != nil {
		return err
	}
	pl, err := a.selectedPlan(ctx, opts)
	if err != nil {
		return err
	}
	a.previewRuntimes(pl)
	if a.cfg.Execution != nil {
		logbridge.FromZerolog(a.log).Info(configuredExecutionLogMessage,
			logger.Bool(configuredExecutionRunOnLogField, a.cfg.Execution.IsRunOnRequested()),
		)
	}
	if blocked := a.releaseBlocked(pl); blocked != "" {
		if pl.IsFatal() {
			// No correct plan exists: the one case status itself fails on.
			logbridge.FromZerolog(a.log).Error("refusing to release",
				logger.Str("reason", blocked),
			)
			return errors.New(blocked)
		}
		// A release would refuse, but showing the plan is this command's job
		// and the plan shown is correct — so status reports the refusal at
		// warning level and still exits 0.
		logbridge.FromZerolog(a.log).Warn("a release would be refused",
			logger.Str("reason", blocked),
		)
	}
	return nil
}

// computePlan discovers the workspace, computes the release plan and reports
// it (diagnostics, then the graph). It is the whole plan, unnarrowed: `dispat
// run` selects its own packages afterwards and never releases any of them, so
// the graph it prints is the repository's. The commands that do release one
// take selectedPlan below.
func (a *App) computePlan(ctx context.Context) (*plan.Plan, error) {
	pl, err := a.plan(ctx)
	if err != nil {
		return nil, err
	}
	a.printDiagnostics(pl)
	a.printGraph(pl)
	return pl, nil
}

// ErrNothingToRelease is the --require-release refusal: the plan is correct
// and it releases nothing. It is exported so the cli can give it an exit code
// of its own — a pipeline gating on `dispat status --require-release` needs
// "nothing to do" told apart from "something is wrong".
var ErrNothingToRelease = errors.New("the plan releases nothing and --require-release is set")

// selectedPlan is computePlan for the two commands that release the plan
// rather than read it: the plan is narrowed to the invocation's selection
// between the diagnostics and the graph, so the graph printed is the run the
// operator is about to get.
//
// The order matters at the end too. A --strict refusal comes after the graph,
// never instead of it: "this selection cannot be released cleanly" is only
// actionable next to the plan that says why.
func (a *App) selectedPlan(ctx context.Context, opts ReleaseOptions) (*plan.Plan, error) {
	pl, err := a.plan(ctx)
	if err != nil {
		return nil, err
	}
	a.printDiagnostics(pl)
	narrowing, err := a.narrow(pl, opts.Filter)
	if err != nil {
		return nil, err
	}
	a.printGraph(pl)
	// The pairs §19.3 refuses are read off the narrowed plan, because the
	// selection is what decides whether a consumer releases after its provider.
	if err := a.reportOwedAtHead(ctx, pl); err != nil {
		return nil, err
	}
	if opts.Strict && !narrowing.IsClean() {
		err := errors.New("the selection cannot be released as it stands and --strict is set")
		logbridge.FromZerolog(a.log).Error("refusing to release",
			logger.Err(err),
		)
		return nil, err
	}
	// The same placement, for the same reason: --require-release is a refusal
	// about the plan, and it belongs after the plan that explains it. A fatal
	// plan is left alone so releaseBlocked keeps the truer message — "no correct
	// plan exists" outranks "nothing to release", and a fatal plan exits 1
	// where this refusal exits 3.
	if opts.RequireRelease && !pl.IsFatal() && len(pl.Releasing()) == 0 {
		logbridge.FromZerolog(a.log).Error("refusing to release",
			logger.Err(ErrNothingToRelease),
		)
		return nil, ErrNothingToRelease
	}
	if !pl.IsFatal() {
		if err := release.ValidateExecutionGraph(pl); err != nil {
			a.logError("refusing unrealizable execution plan", err)
			return nil, err
		}
	}
	// The plan both commands work from is settled here, selection included, so
	// this is where a distributed run fixes it and says which one it is. With
	// no worker links nothing is computed and nothing is written.
	if err := a.recordFixedPlan(ctx, pl, opts, opts.DistributionMode); err != nil {
		return nil, err
	}
	return pl, nil
}

// checkGit verifies the two prerequisites every command dies without — the
// git executable and the repository — before any real work, so a missing
// prerequisite reads as one clear error instead of a raw git failure halfway
// through planning. The .git entry may be a directory or, for worktrees and
// submodules, a file; existing is all that is checked.
func (a *App) checkGit() error {
	if _, err := exec.LookPath("git"); err != nil {
		return errors.New("git executable not found in PATH (dispat shells out to git)")
	}
	if _, err := os.Stat(filepath.Join(a.root, ".git")); err != nil {
		return fmt.Errorf("%s is not a git repository root (no .git); the dispat config belongs at the repository root", a.root)
	}
	return nil
}

// planOptions discovers the workspace and assembles the planner inputs — for
// Compute, and for every other plan-package entry point that needs the same
// workspace view (PackagesChangedSince).
func (a *App) planOptions(ctx context.Context) (plan.Options, error) {
	if err := ctx.Err(); err != nil {
		return plan.Options{}, err
	}
	found := a.discovery()
	err := found.err
	var deps, inactiveExternal []model.Dependency
	if err == nil {
		deps, inactiveExternal, err = config.ValidatePlanDependencies(found.packages, found.declared, a.workspace)
	}
	if err == nil {
		// Every package's stage graph has to be realisable before any command
		// runs, whether or not the package is in the plan (§13.11).
		err = config.CheckStageGraphs(found.packages)
	}
	if err != nil {
		a.logError("package discovery failed", err)
		return plan.Options{}, err
	}
	pkgs, excluded := found.packages, found.excluded
	if a.workspace != nil {
		// Resolving record targets writes into the packages, and packages()
		// hands out the discovered ones unresolved.
		pkgs = clonePackages(pkgs)
		if err := a.resolveRepositoryRecords(ctx, pkgs); err != nil {
			logbridge.FromZerolog(a.log).Error("repository record targets could not be resolved",
				logger.Err(err),
			)
			return plan.Options{}, err
		}
	}
	a.logWorkspace(pkgs, deps, excluded)
	opts := plan.Options{
		Packages:                     pkgs,
		Dependencies:                 deps,
		InactiveExternalDependencies: inactiveExternal,
		Initials:                     a.initialVersions(pkgs),
		Root:                         a.root,
		NonPackageScopes:             a.cfg.NonPackageScopes,
		ParserConfig:                 a.cfg.ResolvedParser,
		Log:                          a.log,
		IgnoredTags:                  a.ignoreTags,
		IgnoredTagsByRepository:      a.ignoreTagsByRepository,
	}
	if a.workspace != nil {
		opts.LinkEvidence = a.workspace.IsLinked()
		opts.Repositories = make(map[string]plan.RepositoryHistory, len(a.workspace.Repositories))
		for _, repository := range a.workspace.Repositories {
			repositoryGit := &gitx.LocalGitx{Dir: repository.Root, Name: a.git.Name, Email: a.git.Email, Log: a.log}
			opts.Repositories[repository.Name] = plan.RepositoryHistory{
				Name: repository.Name, Root: repository.Root, Path: repository.GitlinkPath, Git: repositoryGit,
				ParserConfig: repository.Config.ResolvedParser, NonPackageScopes: repository.Config.NonPackageScopes,
				Control: repository.Control, Linker: repository.Linker, Links: repository.Links,
			}
		}
		for _, baseline := range a.cfg.RepositoryBaselines {
			opts.RepositoryBaselines = append(opts.RepositoryBaselines, plan.RepositoryBaseline{
				Consumer: baseline.Consumer, ReleaseTag: baseline.ReleaseTag,
				Repository: baseline.Repository, Revision: baseline.Revision,
			})
		}
	}
	return opts, nil
}

// clonePackages copies each package so that writes into a copy leave the
// original as discovery returned it.
func clonePackages(pkgs []*model.Package) []*model.Package {
	clones := make([]*model.Package, len(pkgs))
	for i, p := range pkgs {
		clone := *p
		clones[i] = &clone
	}
	return clones
}

// logWorkspace records what discovery resolved, for the questions a layered
// configuration makes hard to answer from the file alone: which space each
// package landed in and how it versions there, which folder it is scoped to,
// and where its dependency edges came from.
//
// None of it is an event the user asked about, so nothing here is louder than
// debug. The per-edge lines are trace, because a large workspace has many
// more edges than packages and the interesting one is usually a single edge
// somebody is looking for.
func (a *App) logWorkspace(pkgs []*model.Package, deps []model.Dependency, excluded []config.ExcludedDir) {
	log := appLogAt(a.log, logger.LevelDebug)
	if log.IsEnabled(logger.LevelDebug) {
		// The folders .dispatexclude dropped, said out loud: an excluded folder
		// is otherwise mentioned nowhere, and "why is my package missing" is the
		// question this line exists for.
		for _, e := range excluded {
			log.Debug("package folder excluded by "+config.DispatexcludeName,
				logger.Str("space", e.Space),
				logger.Str("folder", e.Name),
			)
		}
		names := make([]string, 0, len(a.cfg.Spaces))
		for name := range a.cfg.Spaces {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			sc := a.cfg.Spaces[name]
			fields := []logger.Field{logger.Str("space", name), logger.Strs("paths", sc.Path)}
			if sc.Versioning != "" {
				fields = append(fields, logger.Str("versioning", sc.Versioning))
			}
			log.Debug("space resolved", fields...)
		}
		for _, p := range pkgs {
			fields := []logger.Field{logger.Str("package", p.Name), logger.Str("scope", p.ScopeDir())}
			if s := p.Space; s != nil {
				// The versioning group rather than the space name: they are the
				// same thing until configuration joins spaces together, and when
				// they differ the group is the one that decides the version.
				fields = append(fields, logger.Str("space", s.Name), logger.Str("versioning", string(s.Versioning)))
				if g := p.VersionGroupName(); g != "" && g != s.Name {
					fields = append(fields, logger.Str("versionGroup", g))
				}
				// The other two axes, named only where they are not the default,
				// so the ordinary group's line stays the line it always was.
				if s.CounterSharing.IsIndependent() {
					fields = append(fields, logger.Str("counter", string(s.CounterSharing)))
				}
				if s.ChannelSharing.IsIndependent() {
					fields = append(fields, logger.Str("channels", string(s.ChannelSharing)))
				}
				// What the package's build is declared to produce and where it may
				// run, named only when something declared them, so the line a
				// workspace without them writes is the line it always wrote. It is
				// the one place a reader can check what the ladder resolved to
				// without starting a release.
				if len(s.BuildOutputs) > 0 {
					fields = append(fields, logger.Strs("buildArtifacts", s.BuildOutputs))
				}
				if len(s.BuildPlatforms) > 0 {
					fields = append(fields, logger.Strs("buildPlatforms", s.BuildPlatforms))
				}
				// What the package's space imposes on the consumers of its
				// packages, named only where it is not the relation every space
				// has by default, so the line a workspace that never states the
				// key writes is the line it always wrote.
				if relation := s.ProviderRelation; !relation.IsDefault() {
					fields = append(fields, logger.Str("providerRelation", string(relation.Build)),
						logger.Bool("providerBlocking", relation.IsBlocking))
				}
				// Where the package's two delegable stages may be placed, on the
				// same terms: named only when a level stated it, and as the pair
				// it resolved to rather than as the shape the file wrote, since
				// what a reader is checking is what the ladder came to.
				if s.RunOnly != nil {
					fields = append(fields, logger.Strs("runOnly", []string{s.RunOnly.ResolveBuild(), s.RunOnly.ResolvePublish()}))
				}
			}
			if len(p.Ignore) > 0 {
				fields = append(fields, logger.Int("ignoreLevels", len(p.Ignore)))
			}
			log.Debug("package resolved", fields...)
		}
		if len(deps) == 0 {
			return
		}
		if log.IsEnabled(logger.LevelTrace) {
			for _, d := range deps {
				log.Trace("dependency edge",
					logger.Str("consumer", d.Consumer),
					logger.Str("provider", d.Provider),
					logger.Str("kind", string(d.Kind)),
				)
			}
		}
	}
}

// plan discovers the workspace and computes the release plan without
// reporting it — for the commands whose output is not the graph (`test`,
// `preview`), which print the diagnostics alone.
func (a *App) plan(ctx context.Context) (*plan.Plan, error) {
	// A fresh live plan must never inherit a prior private snapshot's HEAD.
	// planFromMaterialization installs its own exact heads after this pass.
	a.plannedHeads = nil
	if err := a.checkGit(); err != nil {
		logbridge.FromZerolog(a.log).Error("git prerequisites missing",
			logger.Err(err),
		)
		return nil, err
	}
	opts, err := a.planOptions(ctx)
	if err != nil {
		return nil, err
	}
	a.plannedOptions = opts
	// Capture workload counts only when they will be logged. Large fleets can
	// then distinguish repeated history reads from graph work without paying
	// for diagnostic counters during ordinary releases.
	work := appLogAt(a.log, logger.LevelDebug)
	var started time.Time
	if work.IsEnabled(logger.LevelDebug) {
		opts.HistoryStats = &plan.HistoryStats{}
		started = time.Now()
	}
	pl, err := plan.Compute(ctx, a.git, opts)
	if s := opts.HistoryStats; s != nil && work.IsEnabled(logger.LevelDebug) {
		work.Debug("planning workload",
			logger.Duration("elapsed", time.Since(started)),
			logger.Err(err),
			logger.Int64("tagInventories", s.TagInventories.Load()),
			logger.Int64("commitWindows", s.CommitWindows.Load()),
			logger.Int64("uniqueCommits", s.UniqueCommits.Load()),
			logger.Int64("canonicalBytes", s.CanonicalBytes.Load()),
			logger.Int64("windowCommitRefs", s.WindowCommitRefs.Load()),
			logger.Int64("ancestryLookups", s.AncestryLookups.Load()),
			logger.Int64("controlSnapshotRuns", s.ControlSnapshotRuns.Load()),
			logger.Int64("persistentLinkNodes", s.PersistentLinkNodes.Load()),
			logger.Int64("reachabilityEdges", s.ReachabilityEdges.Load()),
			logger.Int64("channelFrontierEntries", s.ChannelFrontierEntries.Load()),
			logger.Int64("linkReads", s.LinkReads.Load()),
		)
	}
	if err != nil {
		logbridge.FromZerolog(a.log).Error("planning failed",
			logger.Err(err),
		)
		return nil, err
	}
	return pl, nil
}

// releaseBlocked reports why the run must not release, or "" when it may.
//
// Three rules. A *repository-scoped* error (a tag that cannot be read, a
// version that goes backwards, a dependency cycle) means no correct plan
// exists, so no partial release may be emitted and no configuration may say
// otherwise (§16). A provider released at the baseline commit of a consumer it
// still owes, without that consumer after it, would leave two releases on one
// commit that nothing can order afterwards, so the run is refused whatever
// the configuration says (E201, §19.3). Everything else is an authoring
// mistake whose blast radius is the offending unit, and whether that stops the
// run is a judgement about which failure is worse: releasing without a
// package whose scope was mistyped, or not releasing at all. `commitErrors` is
// where a repository states its answer.
func (a *App) releaseBlocked(pl *plan.Plan) string {
	if pl.IsFatal() {
		return "the repository cannot produce a correct plan (§16 repository-scoped error)"
	}
	if len(a.owedAtHead) > 0 {
		return "a provider would be released at the baseline commit of a consumer it still owes (E201)"
	}
	if a.cfg.CommitErrors == config.CommitErrorsError && pl.IsInvalid() {
		return `a commit message has errors and commitErrors is "error"`
	}
	return ""
}

// initialVersions maps the configured initials onto discovered package names.
// Matching is case-insensitive, like every other name in the configuration;
// keys that match no discovered package are warned about and ignored. Each
// folded name is one package: discovery refuses two packages differing only
// in case before any entry is read.
func (a *App) initialVersions(pkgs []*model.Package) map[string]ccme.Version {
	if a.workspace != nil {
		return a.workspaceInitialVersions(pkgs)
	}
	if len(a.cfg.InitialVersions) == 0 {
		return nil
	}
	byLower := make(map[string]string, len(pkgs)) // lowercase -> real name
	for _, p := range pkgs {
		byLower[globx.Fold(p.Name)] = p.Name
	}
	out := make(map[string]ccme.Version, len(a.cfg.InitialVersions))
	var unmatched []string
	for key, v := range a.cfg.InitialVersions {
		if real, ok := byLower[globx.Fold(key)]; ok {
			out[real] = v
		} else {
			unmatched = append(unmatched, key)
		}
	}
	// Sorted, so the warnings do not follow the map's iteration order.
	sort.Strings(unmatched)
	for _, key := range unmatched {
		logbridge.FromZerolog(a.log).Warn("initials entry matches no discovered package, ignoring",
			logger.Str("package", key),
		)
	}
	return out
}
