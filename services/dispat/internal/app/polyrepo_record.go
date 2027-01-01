package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/changelog"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/globx"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/kit/pkg/logger"
)

// repositoryRecord owns one repository's mutable release state. The mutex
// protects complete commit/tag transactions, not the package dependency graph.
type repositoryRecord struct {
	repo   *config.Repository
	git    *gitx.LocalGitx
	hooks  *runHooks
	branch string
	// checkedBranch is the branch whose remote tip was compared with this
	// checkout before the plan: the one checked out, and empty when HEAD is
	// detached or the remote was not verified. The branch a release commit is
	// pushed to is compared again only when it is another one.
	checkedBranch string
	// fleet is what a linked fleet adds: the branch a detached link checkout
	// is compared against and the entry a stale one is refreshed from. Zero
	// outside a linked fleet.
	fleet linkCheckout
	mu    sync.Mutex
	// expectedHead advances only after an owned commit or an explicit nested
	// step export. Unrelated Git mutations must not change a planned release.
	expectedHead string
	snapshot     *repositoryRefGuard
	publishGate  chan struct{}

	includeReady    bool
	includeInput    []string
	includeResolved []string
	includeRoots    []string
}

func (r *repositoryRecord) remote() string {
	return commitRemote(r.repo.Commit)
}

// workspaceRecorder records each package before its consumers may publish.
// A source's native records precede its optional control gitlink checkpoint.
type workspaceRecorder struct {
	app      *App
	byName   map[string]*repositoryRecord
	ordered  []*repositoryRecord
	gh       *ghDispatch
	snapshot *workspaceSnapshotGuard
	pins     *workspacePins
	// linkPlan is each releasing package's foreign history inputs, which are
	// the repositories its release has to record fleet links for. Empty for
	// a workspace with centrally owned configuration.
	linkPlan map[string][]string
	// routes memoises each release's settlement route tree. Packages publish
	// concurrently, so the map is guarded; it is emptied when a new plan
	// arrives and goes with the recorder at the end of the run.
	routesMu sync.Mutex
	routes   map[*plan.Release]*settlePlan
	// held are the repository locks this run acquired, in acquisition order.
	// They are recorded rather than recomputed because a lock is proof of one
	// acquisition: the object it carries is what a later ownership check and
	// the run's ownership generation are both taken from.
	held []heldLock
	// receipts are the publication receipts this run holds, per repository.
	receipts fleetReceipts
}

func (a *App) newWorkspaceRecorder() *workspaceRecorder {
	w := &workspaceRecorder{app: a, byName: make(map[string]*repositoryRecord), pins: newWorkspacePins(a)}
	for i := range a.workspace.Repositories {
		repo := &a.workspace.Repositories[i]
		log := a.log.With().Str("repository", repo.Name).Logger()
		g := &gitx.LocalGitx{Dir: repo.Root, Log: log, LinkPaths: linkPathsOf(repo)}
		if repo.Commit != nil {
			g.Name, g.Email = repo.Commit.Name, repo.Commit.Email
		}
		r := &repositoryRecord{repo: repo, git: g, publishGate: make(chan struct{}, 1),
			hooks: &runHooks{cfg: repo.Config, nodeConfig: a.cfg, root: repo.Root, log: log,
				runner: w.pins.runner(a.packageRunner())}}
		r.fleet = a.linkCheckoutOf(repo)
		w.byName[repo.Name] = r
		w.ordered = append(w.ordered, r)
	}
	sort.Slice(w.ordered, func(i, j int) bool { return w.ordered[i].repo.Name < w.ordered[j].repo.Name })
	return w
}

// heldLock is one repository's acquired remote lock, with the position it was
// taken at. The index is carried rather than recomputed so the release log can
// be read against the acquisition log without counting lines.
type heldLock struct {
	repository *repositoryRecord
	lock       *release.Lock
	order      int
}

// acquire takes every participating repository's remote release lock before
// the run plans anything, and returns the function that gives them back.
//
// The order is the repositories' exact `.gitmodules` identities sorted by
// name, with the reserved control identity holding no special position: two
// runs of the same fleet therefore contend in the same order and cannot
// deadlock against each other. Cleanup runs in reverse, so a failure partway
// down the list unwinds exactly what it took. A repository this run excluded
// is not in w.ordered at all and is never locked.
func (w *workspaceRecorder) acquire(ctx context.Context) (func() error, error) {
	var held []heldLock
	unlock := func() error {
		return cleanUpFleetLocks(ctx, held).err
	}
	w.reportLockBypass()
	for i, r := range w.ordered {
		if isBypassed, _ := w.lockBypass(r); isBypassed {
			continue
		}
		order := len(held)
		if log := appLogAt(r.git.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug("acquiring repository release lock",
				logger.Int("order", order),
			)
		}
		lockRemote, resolveErr := lockDestination(ctx, r.git, r.remote(), r.git.Log)
		if resolveErr != nil {
			cleanup := cleanUpFleetLocks(ctx, held)
			err := config.WithDiagnostic("E336", errors.Join(fmt.Errorf(
				"E336: repository %s: resolve release-lock push destination: %w", r.repo.Name, resolveErr), cleanup.err))
			fields := []logger.Field{
				logger.Err(err),
				logger.Str("code", "E336"),
				logger.Str("repository", r.repo.Name),
				logger.Int("order", order),
				logger.Str("tag", release.LockTagName),
				logger.Str("remote", gitx.RedactURL(r.remote())),
			}
			logbridge.FromZerolog(w.app.log).Error("unable to create the fleet release lock tag", cleanup.describe(fields)...)
			return nil, err
		}
		lock := release.NewLock(w.app.clk, release.LockSettings{Git: r.git, Remote: lockRemote, Log: r.git.Log, Run: w.app.runID})
		if w.app.returnJournal != nil {
			lock.OnPrepared = func(_ context.Context, prepared release.PreparedLockIdentity) error {
				return w.app.returnJournal.recordPreparedLock(r.repo.Name, prepared)
			}
		}
		releaseMutation, err := r.git.AcquireMutation(ctx)
		if err == nil {
			err = lock.Acquire(ctx)
			releaseMutation()
		}
		if err != nil {
			return nil, w.refuseHeldLocks(ctx, lockRefusal{
				refused: r, remote: lockRemote, order: order, cleanup: cleanUpFleetLocks(ctx, held), err: err, later: w.ordered[i+1:],
			})
		}
		held = append(held, heldLock{repository: r, lock: lock, order: order})
	}
	// Kept for the distributed run that asks later whether it still owns every
	// repository it took (CCME §28.6) and names that ownership in what it
	// dispatches. Only a complete acquisition is recorded. Cleanup reads the
	// local slice, so it can also unwind a partial acquisition.
	w.held = held
	if log := appLogAt(w.app.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
		log.Debug("fleet release locks acquired",
			logger.Int("repositories", len(w.ordered)),
			logger.Int("locks", len(held)),
			logger.Strs("order", w.repositoryNames()),
		)
	}
	return unlock, nil
}

// fleetLockCleanup reports full cleanup operations, each of which can fail
// in the local repository even after its remote lock was returned.
type fleetLockCleanup struct {
	succeeded int
	failed    []string
	err       error
}

func (c fleetLockCleanup) describe(fields []logger.Field) []logger.Field {
	return append(fields, logger.Int("cleanupSucceeded", c.succeeded), logger.Strs("cleanupFailedRepositories", c.failed))
}

func cleanUpFleetLocks(ctx context.Context, held []heldLock) fleetLockCleanup {
	var result fleetLockCleanup
	var cleanupErrs []error
	for i := len(held) - 1; i >= 0; i-- {
		owned := held[i]
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		err := cleanUpFleetLock(cleanupCtx, owned)
		cancel()
		if err == nil {
			result.succeeded++
			continue
		}
		name := owned.repository.repo.Name
		result.failed = append(result.failed, name)
		cleanupErrs = append(cleanupErrs, fmt.Errorf("repository %s: %w", name, err))
	}
	result.err = config.WithDiagnostic("E336", errors.Join(cleanupErrs...))
	return result
}

func cleanUpFleetLock(ctx context.Context, owned heldLock) error {
	releaseMutation, err := owned.repository.git.AcquireMutation(ctx)
	if err != nil {
		logbridge.FromZerolog(owned.repository.git.Log).Error("unable to acquire local mutation lock for fleet lock cleanup",
			logger.Err(err),
			logger.Str("code", "E336"),
			logger.Int("order", owned.order),
			logger.Str("remedy", release.LockRemedy),
		)
		return fmt.Errorf("acquiring local mutation lock for release-lock cleanup: %w", err)
	}
	defer releaseMutation()
	if log := appLogAt(owned.repository.git.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
		log.Debug("releasing repository release lock",
			logger.Int("order", owned.order),
		)
	}
	return owned.lock.Release(ctx)
}

// fleetLockRemedy is LockRemedy for a refusal that may name several
// repositories, each holding the tag on its own remote.
const fleetLockRemedy = "another release may hold them; if you are sure nothing else is releasing, " +
	"delete the tag on each listed remote (git push <remote> --delete " + release.LockTagName + ") and run again"

// fleetLockProbeTimeout bounds the one read of each later repository's lock
// after an acquisition was refused.
const fleetLockProbeTimeout = 10 * time.Second

// lockRefusal records the refused repository and its destination, the
// cleanup of earlier repositories and the repositories it never reached.
type lockRefusal struct {
	refused *repositoryRecord
	remote  string
	order   int
	cleanup fleetLockCleanup
	err     error
	later   []*repositoryRecord
}

// refuseHeldLocks reports a failed acquisition in one line. It probes for
// confirmed locks at the refused repository and those it never reached,
// and reports any cleanup failures for the earlier repositories separately.
// Probes use one bounded ls-remote each. A failed probe is logged at debug.
func (w *workspaceRecorder) refuseHeldLocks(ctx context.Context, refusal lockRefusal) error {
	var holders, remotes []string
	for _, r := range append([]*repositoryRecord{refusal.refused}, refusal.later...) {
		if isBypassed, _ := w.lockBypass(r); isBypassed {
			continue
		}
		remote := refusal.remote
		if r != refusal.refused || remote == "" {
			var err error
			if remote, err = lockDestination(ctx, r.git, r.remote(), r.git.Log); err != nil {
				if log := appLogAt(r.git.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
					log.Debug("release lock not read after a refused acquisition",
						logger.Err(err),
					)
				}
				continue
			}
		}
		probeCtx, cancel := context.WithTimeout(ctx, fleetLockProbeTimeout)
		object, err := r.git.RemoteTagObject(probeCtx, remote, release.LockTagName)
		cancel()
		if err != nil {
			if log := appLogAt(r.git.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
				log.Debug("release lock not read after a refused acquisition",
					logger.Err(err),
				)
			}
			continue
		}
		if object != "" {
			holders = append(holders, r.repo.Name)
			remotes = append(remotes, gitx.RedactURL(remote))
		}
	}
	err := fmt.Errorf("E336: repository %s: acquiring fleet release lock: %w", refusal.refused.repo.Name, refusal.err)
	if len(holders) > 0 {
		err = fmt.Errorf("E336: a release lock is held in repositories %s: repository %s: acquiring fleet release lock: %w",
			strings.Join(holders, ", "), refusal.refused.repo.Name, refusal.err)
	}
	err = config.WithDiagnostic("E336", errors.Join(err, refusal.cleanup.err))
	fields := []logger.Field{
		logger.Err(err),
		logger.Str("code", "E336"),
		logger.Str("repository", refusal.refused.repo.Name),
		logger.Int("order", refusal.order),
		logger.Str("tag", release.LockTagName),
		logger.Str("remote", gitx.RedactURL(refusal.remote)),
		logger.Strs("repositories", holders),
		logger.Strs("remotes", remotes),
		logger.Str("remedy", fleetLockRemedy),
	}
	logbridge.FromZerolog(w.app.log).Error("fleet release lock acquisition failed", refusal.cleanup.describe(fields)...)
	return err
}

// reportLockBypass writes the run's one W331 line naming every repository
// that releases without its lock, and, in an orchestrated fleet, the one line
// naming the sources whose own bypass setting was ignored.
func (w *workspaceRecorder) reportLockBypass() {
	var bypassedRepositories, ignoredRepositories []string
	isByConfig := false
	for _, r := range w.ordered {
		if isBypassed, isStated := w.lockBypass(r); isBypassed {
			bypassedRepositories = append(bypassedRepositories, r.repo.Name)
			isByConfig = isByConfig || isStated
		}
		if w.app.isLockBypassIgnored(r.repo) {
			ignoredRepositories = append(ignoredRepositories, r.repo.Name)
		}
	}
	if len(bypassedRepositories) > 0 {
		warnLockDisabled(w.app.log, bypassedRepositories, isByConfig)
	}
	if len(ignoredRepositories) > 0 {
		warnLockBypassIgnored(w.app.log, ignoredRepositories)
	}
}

// lockBypass decides whether one repository releases without its remote lock,
// and whether a configuration said so. The rule is the run's rather than the
// acquisition's, and is stated once in lockBypassOf: this run refuses to
// dispatch work to other machines under exactly the bypass this reports.
func (w *workspaceRecorder) lockBypass(r *repositoryRecord) (isBypassed, isByConfig bool) {
	return w.app.lockBypassOf(r.repo)
}

// repositoryNames lists the participating repositories in lock order.
func (w *workspaceRecorder) repositoryNames() []string {
	names := make([]string, 0, len(w.ordered))
	for _, r := range w.ordered {
		names = append(names, r.repo.Name)
	}
	return names
}

func (w *workspaceRecorder) selectedRepositories(pl *plan.Plan) map[string]bool {
	selected := make(map[string]bool)
	for _, rel := range pl.Releasing() {
		selected[rel.Pkg.Repository] = true
		if rel.Pkg.Repository != config.ControlRepository {
			if control := w.byName[config.ControlRepository]; control != nil && control.repo.Commit.IsEnabled() {
				selected[config.ControlRepository] = true
			}
		}
		// A repository this release settles a fleet link in commits and
		// pushes exactly as the control repository of an orchestrated fleet
		// does, so it is verified with the same checks.
		for _, name := range w.routeRepositories(rel) {
			selected[name] = true
		}
	}
	return selected
}

// routeRepositories names the repositories one release records fleet links
// in, its own included. A route that cannot be planned answers nothing here;
// settling reports it, once, where it happens.
func (w *workspaceRecorder) routeRepositories(rel *plan.Release) []string {
	route, err := w.planLinks(rel)
	if err != nil || route == nil {
		return nil
	}
	return route.order
}

// verifyParticipants proves, before anything is planned, that every
// participating repository that pushes can reach its remote and is not behind
// the branch it has checked out.
//
// It is the check a single history makes before its plan (checkNotBehind),
// made of every repository whose tags the plan is about to read: a checkout
// that has fallen behind produces a plan that is wrong rather than one that
// fails, because it recomputes versions somebody else already published.
// Which repositories a release selects is not known yet, so every participant
// that pushes with `commit.verify` on is asked. The branch a selected
// repository's release commit is pushed to is settled after the plan, by
// verifyPushBranches, and read from the remote only when it is another branch.
//
// Every stale repository and every check that could not be made are named in
// one error, because the remedy for a linked fleet refreshes all of them at
// once and one run should name everything that stops it.
func (w *workspaceRecorder) verifyParticipants(ctx context.Context) error {
	stale, unverified := w.staleParticipants(ctx)
	return joinStale(stale, unverified...)
}

// verifyPushBranches settles the push branch of every repository this plan
// selects: the repositories that release, and the ones a release records a
// fleet link or a checkpoint in.
func (w *workspaceRecorder) verifyPushBranches(ctx context.Context, pl *plan.Plan) error {
	selected := w.selectedRepositories(pl)
	for _, r := range w.ordered {
		if !selected[r.repo.Name] || !r.repo.Commit.IsPushEnabled() {
			continue
		}
		if err := verifyPushBranch(ctx, r); err != nil {
			return err
		}
	}
	return nil
}

// verifyPlannedHeads proves that the history planner read the same repository
// snapshot composition accepted. This closes the interval between CLI config
// composition and Release acquiring its fleet locks. Empty composition heads
// retain compatibility with manually assembled Workspace values in tests and
// direct internal callers.
func (w *workspaceRecorder) verifyPlannedHeads(pl *plan.Plan) error {
	if pl == nil {
		return config.WithDiagnostic(config.DiagnosticRepositoryInvalid,
			fmt.Errorf("E330: release plan has no repository head snapshot"))
	}
	for _, record := range w.ordered {
		planned := pl.RepositoryHeads[record.repo.Name]
		accepted := record.repo.CompositionHead
		if accepted != "" && planned != accepted {
			return config.WithDiagnostic(config.DiagnosticRepositoryInvalid, fmt.Errorf(
				"E330: repository %s moved after workspace composition: accepted %s, planner read %s",
				record.repo.Name, accepted, planned))
		}
		if accepted == "" {
			accepted = planned
		}
		record.expectedHead = accepted
	}
	return nil
}

// verifySelected makes both checks, in order, for the selected repositories
// that push. It is what a standalone commit step asks, where no plan came
// between the two.
func (w *workspaceRecorder) verifySelected(ctx context.Context, selected map[string]bool) error {
	for _, r := range w.ordered {
		if !selected[r.repo.Name] || !r.repo.Commit.IsPushEnabled() {
			continue
		}
		if r.repo.Commit.IsVerifyEnabled() {
			if err := verifyRemoteState(ctx, r); err != nil {
				return err
			}
		}
		if err := verifyPushBranch(ctx, r); err != nil {
			return err
		}
	}
	return nil
}

// verifyRemoteState proves one repository's remote reachable and its checkout
// not behind the branch it has checked out, and records that branch as
// compared.
//
// A detached checkout has no branch to compare, and is not refused for it: a
// detached repository may still push an immutable tag, and the branch check
// becomes mandatory only if the run creates a commit, whose branch
// verifyPushBranch settles. A detached link checkout of a linked fleet is the
// exception: it is compared with the branch the fleet states for it, because
// its pin is advisory and a stale one plans versions already published.
func verifyRemoteState(ctx context.Context, r *repositoryRecord) error {
	if err := r.git.VerifyRemote(ctx, r.remote()); err != nil {
		return fmt.Errorf("repository %s: %w", r.repo.Name, err)
	}
	branch, err := r.git.CurrentBranch(ctx)
	if err != nil {
		return fmt.Errorf("repository %s: %w", r.repo.Name, err)
	}
	if branch == "" {
		branch = r.fleet.branch
	}
	r.checkedBranch = branch
	if branch == "" {
		return nil
	}
	return checkRepositoryNotBehind(ctx, r, branch)
}

// verifyPushBranch settles the branch one repository's release commit is
// pushed to: `commit.branch` when it states one, the checked-out branch
// otherwise, and E337 when git would not accept the name. With `commit.verify`
// on, that branch is compared with the remote only when it is not the branch
// verifyRemoteState already compared, so no branch is read twice.
func verifyPushBranch(ctx context.Context, r *repositoryRecord) error {
	branch := r.repo.Commit.Branch
	if branch == "" {
		current, err := r.git.CurrentBranch(ctx)
		if err != nil {
			return fmt.Errorf("repository %s: %w", r.repo.Name, err)
		}
		branch = current
	}
	if branch != "" {
		if err := gitx.ValidRefName("refs/heads/" + branch); err != nil {
			return config.WithDiagnostic("E337", fmt.Errorf("E337: repository %s: %w", r.repo.Name, err))
		}
	}
	r.branch = branch
	if !r.repo.Commit.IsVerifyEnabled() || branch == "" || branch == r.checkedBranch {
		return nil
	}
	return checkRepositoryNotBehind(ctx, r, branch)
}

// checkRepositoryNotBehind refuses a checkout the remote's tip of branch holds
// commits of that this checkout does not.
func checkRepositoryNotBehind(ctx context.Context, r *repositoryRecord, branch string) error {
	behind, err := r.git.BehindRemote(ctx, r.remote(), branch)
	if err != nil {
		return fmt.Errorf("repository %s: %w", r.repo.Name, err)
	}
	if behind {
		return &behindRemoteError{repository: r.repo.Name, branch: branch, entryRoot: r.fleet.entryRoot}
	}
	return nil
}

func requireReleaseCommitBranch(ctx context.Context, r *repositoryRecord, dirs []string) error {
	if !r.repo.Commit.IsPushEnabled() || r.branch != "" {
		return nil
	}
	dirty, err := r.git.DirtyPaths(ctx, dirs)
	if err != nil {
		return err
	}
	if len(dirty) > 0 {
		return config.WithDiagnostic("E337", fmt.Errorf("E337: repository %s is detached; set commit.branch before creating and pushing a release commit", r.repo.Name))
	}
	// Keep the empty branch for a clean checkout so PushRelease pushes only
	// the immutable release tag from detached HEAD.
	return nil
}

// verifyPublishBranch runs after the package's beforePublish hook and before
// its publish command. A detached checkout may push a tag at its existing
// commit, but publication must not begin when recording the result would need
// a new branch commit with no explicit destination.
func (w *workspaceRecorder) verifyPublishBranch(ctx context.Context, rel *plan.Release) error {
	source := w.byName[rel.Pkg.Repository]
	if source == nil {
		return fmt.Errorf("missing repository owner for %s", rel.Pkg.Name)
	}
	source.mu.Lock()
	defer source.mu.Unlock()

	sourceCommit, err := w.releaseCommitNeeded(ctx, source, rel)
	if err != nil {
		return err
	}
	if sourceCommit && source.repo.Commit.IsPushEnabled() && source.branch == "" {
		return config.WithDiagnostic("E337", fmt.Errorf("E337: repository %s is detached; set commit.branch before publishing a release that needs a source commit", source.repo.Name))
	}
	if source.repo.Control || w.app.workspace.IsLinked() {
		// A choreographed fleet writes no checkpoint after the record. What
		// its release needs from other repositories is settled before
		// publication, and reports its own E337 there.
		return nil
	}
	control := w.byName[config.ControlRepository]
	if control == nil || !control.repo.Commit.IsPushEnabled() || control.branch != "" {
		return nil
	}
	control.mu.Lock()
	defer control.mu.Unlock()

	checkpoint, err := checkpointNeeded(ctx, control, source, rel, sourceCommit)
	if err != nil {
		return err
	}
	if checkpoint {
		return config.WithDiagnostic("E337", fmt.Errorf("E337: repository %s is detached; set commit.branch before publishing a release that needs a control checkpoint", control.repo.Name))
	}
	return nil
}

// checkpointNeeded answers whether recording rel moves the control gitlink of
// its source: always when the source writes a release commit, and otherwise
// when the control repository pins another revision than the one the tag
// will name.
func checkpointNeeded(ctx context.Context, control, source *repositoryRecord, rel *plan.Release, sourceCommit bool) (bool, error) {
	if sourceCommit {
		return true, nil
	}
	pin := rel.ExportedCommit()
	if pin == "" {
		var err error
		if pin, err = source.git.HeadSHA(ctx); err != nil {
			return false, err
		}
	}
	return controlSourceDiffers(ctx, control, source, pin)
}

func (w *workspaceRecorder) releaseCommitNeeded(ctx context.Context, r *repositoryRecord, rel *plan.Release) (bool, error) {
	if !r.repo.Commit.IsEnabled() || rel.ExportedCommit() != "" {
		return false, nil
	}
	dirs, err := w.includeDirs(r, []string{rel.Pkg.Dir})
	if err != nil {
		return false, err
	}
	if rel.Pkg.Changelog.Enabled {
		return true, nil
	}
	dirty, err := r.git.DirtyPaths(ctx, dirs)
	return len(dirty) > 0, err
}

func (w *workspaceRecorder) prepare(ctx context.Context, pl *plan.Plan) error {
	protected := make(map[string][]string)
	selected := w.selectedRepositories(pl)
	env := release.WorkspaceEnv(pl, w.app.log)
	for _, rel := range pl.Releasing() {
		r := w.byName[rel.Pkg.Repository]
		if r == nil {
			return fmt.Errorf("missing repository owner for %s", rel.Pkg.Name)
		}
		if err := validateRecordPath(r, rel); err != nil {
			return err
		}
		if r.repo.Commit.IsEnabled() || rel.Pkg.Space.RevertOnFail {
			protected[r.repo.Name] = append(protected[r.repo.Name], rel.Pkg.Dir)
		}
	}
	for _, r := range w.ordered {
		if r.expectedHead == "" {
			r.expectedHead = pl.RepositoryHeads[r.repo.Name]
		}
		if err := r.verifyExpectedHead(ctx); err != nil {
			return err
		}
		if !selected[r.repo.Name] {
			continue
		}
		if log := appLogAt(r.git.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug("preparing repository release records",
				logger.Str("revision", r.expectedHead),
				logger.Bool("commit", r.repo.Commit.IsEnabled()),
				logger.Bool("push", r.repo.Commit.IsPushEnabled()),
			)
		}
		r.hooks.env = env
		if err := r.checkBranchAllowed(ctx); err != nil {
			return fmt.Errorf("repository %s: %w", r.repo.Name, err)
		}
		dirs := protected[r.repo.Name]
		if r.repo.Commit.IsEnabled() && len(dirs) > 0 {
			var err error
			dirs, err = w.includeDirs(r, dirs)
			if err != nil {
				return err
			}
		}
		if len(dirs) == 0 {
			continue
		}
		dirty, err := r.git.DirtyPaths(ctx, dirs)
		if err != nil {
			return err
		}
		if len(dirty) > 0 {
			return fmt.Errorf("repository %s release paths have pre-existing local changes (%s); commit, stash, or move them before releasing", r.repo.Name, strings.Join(dirty, ", "))
		}
	}
	return nil
}

// checkBranchAllowed is run.allowBranch for one repository of a fleet. A
// checkout on a branch is judged by that branch, as a single repository is.
// A fleet checks its links and sources out detached, so a detached checkout
// is judged by its commit.branch, the branch its release is pushed to, and
// refused only when it names none.
func (r *repositoryRecord) checkBranchAllowed(ctx context.Context) error {
	patterns := r.repo.Config.Run.AllowBranch
	if len(patterns) == 0 {
		return nil
	}
	branch, err := r.git.CurrentBranch(ctx)
	if err != nil {
		return err
	}
	allowed := strings.Join(patterns, ", ")
	if branch == "" && r.repo.Commit != nil {
		branch = r.repo.Commit.Branch
		if branch != "" {
			if log := appLogAt(r.git.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
				log.Debug("judging a detached checkout's branch guard by its commit.branch",
					logger.Str("branch", branch),
				)
			}
		}
	}
	if branch == "" {
		return fmt.Errorf("HEAD is detached, no commit.branch names the branch it releases to, and run.allowBranch is set; set commit.branch or check out an allowed branch (%s)", allowed)
	}
	for _, pattern := range patterns {
		if globx.IsMatch(pattern, branch) {
			return nil
		}
	}
	return fmt.Errorf("branch %q is not allowed to release (run.allowBranch: %s)", branch, allowed)
}

func (w *workspaceRecorder) includeDirs(r *repositoryRecord, dirs []string) ([]string, error) {
	if r.repo.Commit == nil || len(r.repo.Commit.Include) == 0 {
		return dirs, nil
	}
	if !r.includeReady || !slices.Equal(r.includeInput, r.repo.Commit.Include) {
		r.includeReady = false
		r.includeInput = append(r.includeInput[:0], r.repo.Commit.Include...)
		r.includeResolved = r.includeResolved[:0]
		r.includeRoots = r.includeRoots[:0]
		for _, repository := range w.ordered {
			root, err := resolveWritePath(repository.repo.Root)
			if err != nil {
				return nil, err
			}
			r.includeRoots = append(r.includeRoots, root)
		}
		for _, path := range r.repo.Commit.Include {
			resolved, err := w.validateInclude(r, path)
			if err != nil {
				return nil, err
			}
			r.includeResolved = append(r.includeResolved, resolved)
		}
		r.includeReady = true
	}
	// The repository-overlap scan above is cached, but a symlink can be
	// replaced after preflight. Resolve every configured path again immediately
	// before staging and refuse if its ownership changed.
	for i, repository := range w.ordered {
		root, err := resolveWritePath(repository.repo.Root)
		if err != nil {
			return nil, err
		}
		if root != r.includeRoots[i] {
			return nil, fmt.Errorf("repository %s root changed its resolved location after preflight", repository.repo.Name)
		}
	}
	for i, path := range r.repo.Commit.Include {
		abs := filepath.Join(r.repo.Root, filepath.FromSlash(path))
		resolved, err := resolveWritePath(abs)
		if err != nil {
			return nil, err
		}
		if resolved != r.includeResolved[i] {
			return nil, fmt.Errorf("repository %s commit.include path %q changed its resolved owner after preflight", r.repo.Name, path)
		}
	}
	owner := &App{clk: w.app.clk, root: r.repo.Root, log: r.git.Log}
	return owner.appendIncludeDirs(dirs, r.repo.Commit.Include), nil
}

func (w *workspaceRecorder) validateInclude(r *repositoryRecord, path string) (string, error) {
	abs := filepath.Join(r.repo.Root, filepath.FromSlash(path))
	resolved, err := resolveWritePath(abs)
	if err != nil {
		return "", err
	}
	ownerRoot, err := resolveWritePath(r.repo.Root)
	if err != nil {
		return "", err
	}
	if filepath.IsAbs(path) || !pathWithin(ownerRoot, resolved) {
		return "", fmt.Errorf("repository %s commit.include path %q escapes its owner", r.repo.Name, path)
	}
	for _, other := range w.ordered {
		if other == r {
			continue
		}
		otherRoot, err := resolveWritePath(other.repo.Root)
		if err != nil {
			return "", err
		}
		// A repository that contains this one does not own a path already
		// inside it: the control checkout of an orchestrated fleet holds every
		// source, and a choreographed peer sits inside whatever linked it.
		if pathWithin(otherRoot, ownerRoot) {
			continue
		}
		if pathWithin(resolved, otherRoot) || pathWithin(otherRoot, resolved) {
			return "", fmt.Errorf("repository %s commit.include path %q spans repository %s", r.repo.Name, path, other.repo.Name)
		}
	}
	return resolved, nil
}

// Resolve existing ancestors as well as existing files: generated output may
// not exist yet, but a symlink in its parent path still defines its owner.
func resolveWritePath(path string) (string, error) {
	current := filepath.Clean(path)
	var suffix []string
	for {
		resolved, err := filepath.EvalSymlinks(current)
		if err == nil {
			for i := len(suffix) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, suffix[i])
			}
			return resolved, nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", err
		}
		suffix = append(suffix, filepath.Base(current))
		current = parent
	}
}

func validateRecordPath(r *repositoryRecord, rel *plan.Release) error {
	if !rel.Pkg.Changelog.Enabled {
		return nil
	}
	file := rel.Pkg.Changelog.File
	if file == "" {
		file = "CHANGELOG.md"
	}
	path, err := resolveWritePath(filepath.Join(rel.Pkg.Dir, filepath.FromSlash(file)))
	if err != nil {
		return fmt.Errorf("repository %s package %s changelog path %q: %w", r.repo.Name, rel.Pkg.Name, file, err)
	}
	ownerRoot, err := resolveWritePath(r.repo.Root)
	if err != nil {
		return fmt.Errorf("repository %s root %q: %w", r.repo.Name, r.repo.Root, err)
	}
	if filepath.IsAbs(file) || !pathWithin(ownerRoot, path) {
		return fmt.Errorf("repository %s package %s changelog path %q escapes its owner", r.repo.Name, rel.Pkg.Name, file)
	}
	return nil
}

func pathWithin(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (w *workspaceRecorder) Record(ctx context.Context, rel *plan.Release) error {
	return w.record(ctx, ctx, rel)
}

// RecordAfterPublish keeps native release records durable after interruption,
// while source and control hooks remain observers of the still-live run.
func (w *workspaceRecorder) RecordAfterPublish(recordCtx, observerCtx context.Context, rel *plan.Release) error {
	return w.record(recordCtx, observerCtx, rel)
}

func (w *workspaceRecorder) record(recordCtx, observerCtx context.Context, rel *plan.Release) error {
	r := w.byName[rel.Pkg.Repository]
	if r == nil {
		return fmt.Errorf("no repository owner for package %s", rel.Pkg.Name)
	}
	ctx, cancel := context.WithTimeout(recordCtx, release.RecordTimeout)
	defer cancel()
	hooks, stopHooks := newRecordHooks(ctx, observerCtx)
	defer stopHooks()
	r.mu.Lock()
	defer r.mu.Unlock()
	if log := appLogAt(r.git.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
		log.Debug("recording source release",
			logger.Str("package", rel.Pkg.Name),
			logger.Str("tag", rel.TagName()),
		)
	}
	if err := validateRecordPath(r, rel); err != nil {
		return err
	}
	var failures []error
	if err := (&changelog.Dispatcher{Log: r.git.Log, Now: w.app.clk.Now}).Record(ctx, rel); err != nil {
		logbridge.FromZerolog(r.git.Log).Warn("source changelog record failed; the release tag decides the run outcome",
			logger.Err(err),
			logger.Str("package", rel.Pkg.Name),
		)
		failures = append(failures, err)
	}
	var pin string
	isCommitAttempted := r.repo.Commit.IsEnabled() && rel.ExportedCommit() == ""
	if isCommitAttempted {
		var err error
		pin, err = w.commitWithHooks(ctx, hooks, r, []string{rel.Pkg.Dir}, rel, rel.TagName())
		if err != nil {
			return fmt.Errorf("repository %s source release commit failed; no release tag or control checkpoint was written: %w", r.repo.Name, errors.Join(append(failures, err)...))
		}
	}
	// A changelog failure remains reportable after the source record. A
	// failed required source commit above cannot supply a valid release tag.
	pinned, err := w.tagSource(ctx, r, rel, pin)
	if err != nil {
		failures = append(failures, err)
		return fmt.Errorf("repository %s tag %s: %w", r.repo.Name, rel.TagName(), errors.Join(failures...))
	}
	// postCommit observes the release commit and its tag, as in a single
	// history, so it waits for the tag.
	if isCommitAttempted {
		hooks.run(r.hooks, "postCommit", r.repo.Config.Run.PostCommit)
	}
	r.admitRecordedRelease(pinned)
	// A repository with release commits disabled and push on pushes its tags
	// alone, as a single history does (CCME §27.7: a tag not durably pushed is
	// E335). The push hooks bracket the push of a release commit only, as
	// they do in a single history.
	isBranchPush := r.repo.Commit.IsPushEnabled()
	if isBranchPush || r.repo.Commit.IsTagPushEnabled() {
		if isBranchPush {
			hooks.run(r.hooks, "beforePush", r.repo.Config.Run.BeforePush)
		}
		tags := []string{rel.TagName()}
		var moving []string
		for _, alias := range rel.AliasTags() {
			if alias.Force {
				moving = append(moving, alias.Name)
			} else {
				tags = append(tags, alias.Name)
			}
		}
		// The lock is held across the verification and the push and released
		// before the afterPush hook, which is a user script. An inner
		// function rather than unlock calls on each path: this runs inside a
		// release, and a panic that left the repository held would make every
		// later transaction of this process in it wait for a release nobody
		// will make.
		err := func() error {
			unlock, err := gitx.AcquireMutations(ctx, r.git)
			if err != nil {
				return err
			}
			defer unlock()
			if err := verifyPinnedSource(ctx, r, pinned, rel.TagName()); err != nil {
				return err
			}
			return w.pushRecord(ctx, r, tags, moving)
		}()
		if err != nil {
			return fmt.Errorf("repository %s tag %s: source push failed; repair source records before advancing the control gitlink: %w", r.repo.Name, rel.TagName(), errors.Join(append(failures, err)...))
		}
		if isBranchPush {
			hooks.run(r.hooks, "afterPush", r.repo.Config.Run.AfterPush)
		}
		logbridge.FromZerolog(r.git.Log).Info("pushed source release records",
			logger.Str("tag", rel.TagName()),
		)
	}
	if !r.repo.Control && len(failures) == 0 {
		if err := w.checkpointWithHooks(ctx, hooks, r, pinned, rel.TagName()); err != nil {
			failures = append(failures, err)
		}
	}
	if w.gh != nil {
		if err := w.gh.Record(ctx, pinned); err != nil {
			failures = append(failures, err)
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("repository %s tag %s: %w", r.repo.Name, rel.TagName(), errors.Join(failures...))
	}
	logbridge.FromZerolog(r.git.Log).Info("source release recorded",
		logger.Str("package", rel.Pkg.Name),
		logger.Str("tag", rel.TagName()),
	)
	return nil
}

func (w *workspaceRecorder) commit(ctx context.Context, r *repositoryRecord, dirs []string, rel *plan.Release, tag string) (string, error) {
	hooks := recordHooks{ctx: ctx, observer: ctx}
	pin, err := w.commitWithHooks(ctx, hooks, r, dirs, rel, tag)
	if err != nil {
		return "", err
	}
	hooks.run(r.hooks, "postCommit", r.repo.Config.Run.PostCommit)
	return pin, nil
}

// commitWithHooks makes one release commit between beforeCommit and
// afterCommit. postCommit is the caller's, because it follows the tag.
func (w *workspaceRecorder) commitWithHooks(ctx context.Context, hooks recordHooks, r *repositoryRecord, dirs []string, rel *plan.Release, tag string) (string, error) {
	hooks.run(r.hooks, "beforeCommit", r.repo.Config.Run.BeforeCommit)
	msg := renderCommitMessage(r.repo.Commit.MessageFormat, []string{rel.Pkg.Name}, []string{tag})
	var committed bool
	var pin string
	// The lock covers the head check, the commit and the pin that records it,
	// and is released before the afterCommit hook and the caller's
	// postCommit, which are user scripts. An inner function rather than an unlock on each path: a
	// panic between the two would hold the repository for the life of the
	// process and every later transaction of it there would wait for it.
	err := func() error {
		unlock, err := gitx.AcquireMutations(ctx, r.git)
		if err != nil {
			return err
		}
		defer unlock()
		if err := r.verifyExpectedHead(ctx); err != nil {
			return err
		}
		dirs, err = w.includeDirs(r, dirs)
		if err != nil {
			return err
		}
		if err := requireReleaseCommitBranch(ctx, r, dirs); err != nil {
			return err
		}
		if committed, err = r.git.CommitDirs(ctx, dirs, msg); err != nil {
			return err
		}
		if pin, err = r.git.HeadSHA(ctx); err != nil {
			return err
		}
		r.expectedHead = pin
		return w.pins.remember(r.repo.Name, rel, pin)
	}()
	if err != nil {
		return "", err
	}
	if committed {
		logbridge.FromZerolog(r.git.Log).Info("created release commit",
			logger.Str("commitMessage", msg),
		)
	}
	hooks.run(r.hooks, "afterCommit", r.repo.Config.Run.AfterCommit)
	return pin, nil
}

func (w *workspaceRecorder) tagSource(ctx context.Context, source *repositoryRecord, rel *plan.Release, pin string) (*plan.Release, error) {
	unlock, err := gitx.AcquireMutations(ctx, source.git)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if pin == "" {
		target := rel.ExportedCommit()
		if target == "" {
			if err := source.verifyExpectedHead(ctx); err != nil {
				return nil, err
			}
			target = "HEAD"
		}
		pin, err = source.git.ResolveCommit(ctx, target)
		if err != nil {
			return nil, err
		}
	}
	pinned := pinnedRelease(rel, pin)
	if err := verifyRepositoryPin(ctx, source, pin); err != nil {
		return nil, err
	}
	source.expectedHead = pin
	if err := w.pins.remember(source.repo.Name, rel, pin); err != nil {
		return nil, err
	}
	if log := appLogAt(source.git.Log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
		log.Trace("source release revision verified",
			logger.Str("revision", pin),
			logger.Str("tag", rel.TagName()),
		)
	}
	if err := w.prepareHeldReceipt(ctx, source, rel.TagName(), pin); err != nil {
		return nil, err
	}
	if err := release.CreateReleaseTag(ctx, source.git, pinned, false, source.git.Log); err != nil {
		return nil, err
	}
	if err := verifyPinnedSource(ctx, source, pinned, rel.TagName()); err != nil {
		return nil, err
	}
	return pinned, nil
}

func pinnedRelease(rel *plan.Release, pin string) *plan.Release {
	pinned := *rel
	pinned.Outputs = append([]plan.Output(nil), rel.Outputs...)
	release.MergeOutputs(&pinned, []plan.Output{{
		Name: plan.PackageCommitExportPrefix + plan.EnvKey(rel.Pkg.Name), Value: pin, Source: "dispat:source-record",
	}})
	return &pinned
}

func verifyRepositoryPin(ctx context.Context, repository *repositoryRecord, pin string) error {
	head, err := repository.git.HeadSHA(ctx)
	if err != nil {
		return err
	}
	if head != pin {
		return fmt.Errorf("repository %s HEAD moved from recorded source revision %s to %s", repository.repo.Name, pin, head)
	}
	return nil
}

func (r *repositoryRecord) verifyExpectedHead(ctx context.Context) error {
	if r.expectedHead == "" {
		return nil
	}
	if err := verifyRepositoryPin(ctx, r, r.expectedHead); err != nil {
		return config.WithDiagnostic(config.DiagnosticRepositoryInvalid, fmt.Errorf("E330: repository changed after planning; re-plan before writing release records: %w", err))
	}
	return nil
}

func verifyPinnedSource(ctx context.Context, source *repositoryRecord, rel *plan.Release, tag string) error {
	pin := rel.ExportedCommit()
	if err := verifyRepositoryPin(ctx, source, pin); err != nil {
		return err
	}
	if tag == "" {
		return nil
	}
	tagPin, err := source.git.ResolveCommit(ctx, "refs/tags/"+tag)
	if err != nil {
		return err
	}
	if tagPin != pin {
		return fmt.Errorf("repository %s tag %s moved from recorded source revision %s to %s", source.repo.Name, tag, pin, tagPin)
	}
	return nil
}

func (w *workspaceRecorder) checkpoint(ctx context.Context, source *repositoryRecord, rel *plan.Release, tag string) error {
	return w.checkpointWithHooks(ctx, recordHooks{ctx: ctx, observer: ctx}, source, rel, tag)
}

func (w *workspaceRecorder) checkpointWithHooks(ctx context.Context, hooks recordHooks, source *repositoryRecord, rel *plan.Release, tag string) error {
	control := w.byName[config.ControlRepository]
	if control == nil || !control.repo.Commit.IsEnabled() {
		return nil
	}
	control.mu.Lock()
	defer control.mu.Unlock()
	pin := rel.ExportedCommit()
	controlPin, err := w.commitCheckpoint(ctx, hooks, control, source, rel, tag)
	if err == nil && controlPin != "" && control.repo.Commit.IsPushEnabled() {
		hooks.run(control.hooks, "beforePush", control.repo.Config.Run.BeforePush)
		err = pushCheckpoint(ctx, checkpointPush{source: source, control: control, rel: rel, tag: tag,
			controlPin: controlPin})
		if err == nil {
			hooks.run(control.hooks, "afterPush", control.repo.Config.Run.AfterPush)
		}
	}
	if err != nil {
		record := "revision " + pin
		if tag != "" {
			record = "tag " + tag + " at " + pin
		}
		return fmt.Errorf("control checkpoint failed after source %s recorded %s; preserve the source record and explicitly repair its control gitlink before retrying: %w", source.repo.Name, record, err)
	}
	return nil
}

// checkpointPush is one control checkpoint on its way to the remote: the
// source it records, the control repository it is committed in, the release,
// its tag and the checkpoint commit.
type checkpointPush struct {
	source, control *repositoryRecord
	rel             *plan.Release
	tag             string
	controlPin      string
}

// pushCheckpoint verifies, with both repositories held, that the source record
// and the checkpoint are still the ones this run wrote and the source record
// is on its remote, then pushes the checkpoint. The repositories are given
// back through defer: a panic in here must not leave them held, or the lock
// cleanup at the end of the run could never take them.
func pushCheckpoint(ctx context.Context, push checkpointPush) error {
	unlock, err := gitx.AcquireMutations(ctx, push.source.git, push.control.git)
	if err != nil {
		return err
	}
	defer unlock()
	if err := verifyPinnedSource(ctx, push.source, push.rel, push.tag); err != nil {
		return err
	}
	if err := verifyRemoteSource(ctx, push.source, push.tag, push.rel.ExportedCommit()); err != nil {
		return err
	}
	if err := verifyRepositoryPin(ctx, push.control, push.controlPin); err != nil {
		return err
	}
	return push.control.git.PushRelease(ctx, push.control.remote(), push.control.branch, nil, nil)
}

func (w *workspaceRecorder) commitCheckpoint(ctx context.Context, hooks recordHooks, control, source *repositoryRecord, rel *plan.Release, tag string) (string, error) {
	// read verifies both repositories and answers whether the gitlink moves.
	// It runs with both held, first to decide whether a checkpoint is
	// attempted at all, which is what the commit hooks bracket, and again
	// after a beforeCommit hook, which runs with neither held and may move
	// either.
	read := func() (bool, error) {
		if err := control.verifyExpectedHead(ctx); err != nil {
			return false, err
		}
		if err := verifyPinnedSource(ctx, source, rel, tag); err != nil {
			return false, err
		}
		return controlSourceDiffers(ctx, control, source, rel.ExportedCommit())
	}
	unlock, err := gitx.AcquireMutations(ctx, source.git, control.git)
	if err != nil {
		return "", err
	}
	defer func() { unlock() }()
	needed, err := read()
	if err != nil {
		return "", err
	}
	if !needed {
		if log := appLogAt(control.git.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug("control gitlink already names the recorded source revision; no checkpoint attempted",
				logger.Str("repository", source.repo.Name),
				logger.Str("revision", rel.ExportedCommit()),
			)
		}
		return "", nil
	}
	if beforeCommit := control.repo.Config.Run.BeforeCommit; len(beforeCommit) > 0 {
		unlock()
		hooks.run(control.hooks, "beforeCommit", beforeCommit)
		if unlock, err = gitx.AcquireMutations(ctx, source.git, control.git); err != nil {
			unlock = func() {}
			return "", err
		}
		if needed, err = read(); err != nil {
			return "", err
		}
	}
	if !needed {
		if log := appLogAt(control.git.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug("control gitlink already names the recorded source revision; no checkpoint needed",
				logger.Str("repository", source.repo.Name),
				logger.Str("revision", rel.ExportedCommit()),
			)
		}
		unlock()
		hooks.run(control.hooks, "afterCommit", control.repo.Config.Run.AfterCommit)
		hooks.run(control.hooks, "postCommit", control.repo.Config.Run.PostCommit)
		return "", nil
	}
	if control.repo.Commit.IsPushEnabled() && control.branch == "" {
		return "", config.WithDiagnostic("E337", fmt.Errorf("E337: repository %s is detached; set commit.branch before creating and pushing a control checkpoint", control.repo.Name))
	}
	if control.repo.Commit.IsPushEnabled() {
		if err := verifyRemoteSource(ctx, source, tag, rel.ExportedCommit()); err != nil {
			return "", fmt.Errorf("control checkpoint cannot be pushed for source %s: %w", source.repo.Name, err)
		}
	}
	var tags []string
	if tag != "" {
		tags = []string{tag}
	}
	msg := renderCommitMessage(control.repo.Commit.MessageFormat, []string{rel.Pkg.Name}, tags)
	gitlinkPath, err := controlGitlinkPath(control, source)
	if err != nil {
		return "", err
	}
	committed, err := control.git.CommitDirs(ctx, []string{filepath.Join(control.repo.Root, gitlinkPath)}, msg)
	if err != nil {
		return "", err
	}
	controlPin, err := control.git.HeadSHA(ctx)
	if err != nil {
		return "", err
	}
	control.expectedHead = controlPin
	if committed {
		logbridge.FromZerolog(control.git.Log).Info("created release commit",
			logger.Str("commitMessage", msg),
		)
	}
	// Hooks observe the commit and must never run while the repository is held.
	unlock()
	hooks.run(control.hooks, "afterCommit", control.repo.Config.Run.AfterCommit)
	hooks.run(control.hooks, "postCommit", control.repo.Config.Run.PostCommit)
	if !committed {
		return "", nil
	}
	return controlPin, nil
}

func verifyRemoteSource(ctx context.Context, source *repositoryRecord, tag, pin string) error {
	if tag != "" {
		return source.git.VerifyRemoteRelease(ctx, source.remote(), tag, pin)
	}
	if source.branch == "" {
		return fmt.Errorf("source revision %s has no verified remote tag or branch", pin)
	}
	return source.git.VerifyRemoteBranch(ctx, source.remote(), source.branch, pin)
}

func controlSourceDiffers(ctx context.Context, control, source *repositoryRecord, pin string) (bool, error) {
	path, err := controlGitlinkPath(control, source)
	if err != nil {
		return false, err
	}
	current, err := control.git.GitlinkCommit(ctx, "HEAD", filepath.ToSlash(path))
	if err != nil {
		return false, err
	}
	return current != pin, nil
}

func controlGitlinkPath(control, source *repositoryRecord) (string, error) {
	path := filepath.Clean(filepath.FromSlash(source.repo.GitlinkPath))
	if path == "." || path == ".." || filepath.IsAbs(path) || strings.HasPrefix(path, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("source repository %s has no valid gitlink path in control repository %s", source.repo.Name, control.repo.Root)
	}
	return path, nil
}

// RevertDir restores a folder through the repository that owns it.
//
// Ownership is the deepest participating root containing the folder, because
// every composed fleet nests: an orchestrated source sits inside the control
// checkout, and a choreographed peer sits inside the checkout of whatever
// linked it. Reverting through a container would run `git checkout` in a
// repository whose history those files do not belong to, which restores
// nothing and, for a fleet with no control repository, used to dereference a
// repository that does not exist.
func (w *workspaceRecorder) RevertDir(ctx context.Context, dir string) error {
	r := w.owner(dir)
	if r == nil {
		return fmt.Errorf("no participating repository owns %s", dir)
	}
	return r.revertDir(ctx, dir)
}

// owner answers the deepest participating repository containing dir, or nil
// when the path belongs to none of them.
func (w *workspaceRecorder) owner(dir string) *repositoryRecord {
	var best *repositoryRecord
	for _, r := range w.ordered {
		if !pathWithin(r.repo.Root, dir) {
			continue
		}
		if best == nil || len(r.repo.Root) > len(best.repo.Root) {
			best = r
		}
	}
	return best
}

func (r *repositoryRecord) revertDir(ctx context.Context, dir string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	unlock, err := gitx.AcquireMutations(ctx, r.git)
	if err != nil {
		return err
	}
	defer unlock()
	if err := r.verifyExpectedHead(ctx); err != nil {
		return err
	}
	return r.git.RevertDir(ctx, dir)
}
