// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

// What a release checks in the moment between a package's beforePublish hook
// and its publish command (CCME §27.2, §28.6).
//
// The check exists because that moment is the last one in which a publication
// can still be withheld for free, and because everything it rests on was
// established earlier. The lock was taken before the plan was fixed; the
// artefact was built from a working tree that has since been written to by
// every version stage of the run and by every record of the packages that
// published before this one. So three questions are asked again here, in the
// order of what they cost and of what they mean.
//
// Does this run still own the repository it is about to publish into? A run
// that lost its lock may start no new effect, whatever it was allowed to do a
// minute ago, and that holds for every release that took a lock, local or
// distributed. Is the fleet still the fleet the plan was computed over, which
// is the check a composed workspace has always made. And, for a run that
// delegates work, has anything this package's artefact was built from changed
// since the build consumed it?
//
// The last one is the one worth stating precisely, because it has to be
// narrow. A release moves the repository constantly and almost none of it is
// relevant: an earlier package's changelog, an unrelated folder's version
// edit, a tag. What withholds a publication is a change under this package's
// own folder or under the folders of the packages its artefact was built
// against, and the changelog files of exactly those packages are excluded
// because writing them is what a release does on its way past.
//
// With no worker links the relevant-input check is not composed, and a run
// that also holds no lock and composes no fleet gets no callback at all.

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/kit/pkg/logger"
)

// codeLockLost is the code dispat already reports a lost or unusable release
// lock under. It is the execution profile's own spelling of it, so that the
// code a publication is withheld with and the code a run refuses a new
// assignment with cannot drift apart.
const codeLockLost = execution.CodeLockLost

// defaultChangelogFile is the changelog a package writes when it enables the
// record without naming a file, which is the name the recorder itself falls
// back to.
const defaultChangelogFile = "CHANGELOG.md"

const nativeFramePublishedSkipLogText = "the build of a package whose publication command started is not checked " +
	"again after a native frame"

// The fields of the trace lines of the check after a native frame.
const (
	nativeFrameCheckPackageLogKey = "package"
	nativeFrameCheckStageLogKey   = "stage"
)

const nativeFrameSettledSkipLogText = "the build of a package whose outcome settled is not checked again after a " +
	"native frame"

const compiledRelevantInputChangedErrorFormat = "%d file(s) this package's build read changed after it was built (%s): the artefact does not describe the repository any more, so the publication is withheld and a new plan is required"

const (
	compiledRelevantNoIdentity        = ""
	compiledRelevantNoPaths           = 0
	compiledRelevantPathListSeparator = ", "
	compiledRelevantPackageSelected   = true
	compiledOutputRootPathSeparator   = "/"
	compiledOutputRootWildcardMarkers = "*?["
	compiledOutputRootWholeRepository = "."
	compiledOutputRootNoInclude       = ""
	compiledOutputRootExactMatch      = true
	compiledOutputRootNoMatch         = false
)

// composePrePublishCheck is the callback the executor runs after a package's
// beforePublish hook and immediately before its publish command.
//
// Every run that holds a lock asks first whether it still does, through the
// run's one ownership gate, local or distributed: the lock was taken before
// the plan was fixed, and a publication is a new effect started on the
// strength of that check. A composed workspace then makes the revalidation it
// has always made, and a run with worker links adds the relevant-input check a
// distributed publication needs. The checks run on both paths of a distributed
// run: a publication this run kept and one it delegated are authorized by the
// same sentence, so the two cannot come to different answers about the same
// release. A run that holds no lock, composes nothing and delegates nothing
// gets no callback at all, which is what it always got. inputs is the
// relevant-input check the caller holds, so the revalidation after an
// overlapped publication command compares with the capture this check took.
func (a *App) composePrePublishCheck(fleet *workspaceRecorder,
	inputs *relevantInputs) func(context.Context, *plan.Release, []string) error {
	verifyFleet := resolveFleetPublishCheck(fleet)
	if a.ownership == nil && verifyFleet == nil && inputs == nil {
		return nil
	}
	return func(ctx context.Context, rel *plan.Release, running []string) error {
		if err := a.checkLockOwnership(ctx, rel); err != nil {
			return err
		}
		if verifyFleet != nil {
			if err := verifyFleet(ctx, rel); err != nil {
				return err
			}
		}
		if inputs == nil {
			return nil
		}
		return inputs.checkRelevantInputs(ctx, rel, running)
	}
}

// resolveFleetPublishCheck is the revalidation a composed workspace has always
// made here: the publish branch is where the plan expects it, and the fleet
// snapshot is still the one the plan was computed over.
func resolveFleetPublishCheck(fleet *workspaceRecorder) func(context.Context, *plan.Release) error {
	if fleet == nil {
		return nil
	}
	return func(ctx context.Context, rel *plan.Release) error {
		if err := fleet.verifyPublishBranch(ctx, rel); err != nil {
			return err
		}
		return fleet.verifySnapshot(ctx, rel)
	}
}

// checkLockOwnership refuses publication if any repository in this run's
// complete lock set is no longer owned.
//
// It asks the run's own gate, which a distributed run's coordinator borrows
// for its assignments and authorizations too. A loss here therefore halts
// every other attempt in flight, including work in another repository of the
// same fleet. A run that holds no lock has no gate and is not asked. A caller
// that was interrupted gets its context's error rather than a refusal: an
// interrupted lookup is not a lost lock.
func (a *App) checkLockOwnership(ctx context.Context, rel *plan.Release) error {
	if a.ownership == nil {
		return nil
	}
	if err := a.ownership.Check(ctx); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return a.refusePublication(rel, err)
	}
	if log := appLogAt(a.log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
		log.Trace("the release lock is still held",
			logger.Str("package", rel.Pkg.Name),
		)
	}
	return nil
}

// refusePublication writes the refusal where it is decided and hands it back
// with the code and the §28.9 class on it.
func (a *App) refusePublication(rel *plan.Release, err error) error {
	refusal := execution.NewIdentifiedDiagnostic(
		execution.Identity{Run: a.runID, Task: rel.Pkg.Name + ":publish"},
		codeLockLost, execution.CategoryNativeRecordingOrLock, "%w", err)
	fields := append(appErrorFields(refusal), logger.Str("package", rel.Pkg.Name))
	if errors.Is(err, release.ErrLockLost) {
		// The lock on the remote is another run's now, or nobody's: the one
		// remedy that must not be given is the one for a stranded lock.
		fields = append(fields, logger.Str("remedy", release.LockLostRemedy))
	}
	logbridge.FromZerolog(a.log).Error("publication not authorized", fields...)
	return refusal
}

// relevantInputs answers, for one package, whether anything its artefact was
// built from has changed since the build consumed it.
//
// It is a small type rather than a closure over six values because the
// question has two halves that are computed at different times: which packages
// are relevant to one package is a property of the plan and is the same every
// time it is asked, while what the repository holds is a property of this
// moment. The first half is memoised, the second never is.
type relevantInputs struct {
	app         *App
	plan        *plan.Plan
	fleet       *workspaceRecorder
	coordinator *execution.Coordinator
	// checked is the worktree state each package's last pre-publication
	// check captured and accepted, which the revalidation after an
	// overlapped command compares with. Written by concurrent checks.
	mu      sync.Mutex
	checked map[string]string
	// restorations is the registration of each restoration of a package's
	// folder in progress, by package.
	restorations map[string]execution.FolderRegistrationID
	// windowChanges is, by an ended publication command's two captures and
	// its folder, the paths of the folder where they differ.
	windowChanges map[string][]string
	// heldFolders is, by repository, the folder each of its packages holds.
	heldFolders map[string]map[string]execution.HeldFolder
}

// newRelevantInputs opens the check over one run's plan.
func (a *App) newRelevantInputs(pl *plan.Plan, fleet *workspaceRecorder,
	coordinator *execution.Coordinator) *relevantInputs {
	return &relevantInputs{app: a, plan: pl, fleet: fleet, coordinator: coordinator,
		checked: make(map[string]string), restorations: make(map[string]execution.FolderRegistrationID),
		windowChanges: make(map[string][]string)}
}

// checkRelevantInputs withholds a publication whose relevant inputs moved
// after the build that produced the artefact.
//
// The cheap answer comes first and is the ordinary one: a repository still at
// the head the plan was computed against has had nothing committed to it at
// all, so there is nothing to compare. Only a repository that has moved is
// compared, and then only over the folders that matter.
//
// running names the packages of the owner whose publication commands run
// while this check does (§28.6). Each of their folders is compared as it was
// when that command started, so what the command writes there is not read,
// while every change made there before it started still is.
func (r *relevantInputs) checkRelevantInputs(ctx context.Context, rel *plan.Release, running []string) error {
	git, root := r.resolveOwner(rel)
	if git == nil {
		return nil
	}
	if r.coordinator != nil && r.coordinator.GraphRootOID != compiledRelevantNoIdentity {
		return r.checkCompiledRelevantInputs(ctx, compiledRelevantInputCheck{
			Git: git, Root: root, Release: rel, Running: running})
	}
	head, err := git.HeadSHA(ctx)
	if err != nil {
		return r.refuse(rel, fmt.Errorf("reading the head of %s: %w", rel.Pkg.Repository, err))
	}
	planned := r.app.plannedHeads[rel.Pkg.Repository]
	if head == planned {
		if log := appLogAt(r.app.log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
			log.Trace("the repository is still at the planned head, so no input can have changed",
				logger.Str("package", rel.Pkg.Name),
			)
		}
		return nil
	}
	changed, err := r.resolveChangedInputs(ctx, git, root, rel, head)
	if err != nil {
		return r.refuse(rel, err)
	}
	if len(changed) == compiledRelevantNoPaths {
		if log := appLogAt(r.app.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug("the repository moved, and nothing this package was built from moved with it",
				logger.Str("package", rel.Pkg.Name),
				logger.Str("head", head),
			)
		}
		return nil
	}
	if r.coordinator != nil && r.coordinator.GraphRootOID != compiledRelevantNoIdentity {
		oldPreparedOID := r.coordinator.PreparedSnapshot(rel.Pkg.Name)
		if oldPreparedOID != compiledRelevantNoIdentity {
			if err := r.coordinator.InvalidatePackagePreparedInput(ctx,
				execution.ChoreographyPreparedInputChange{Repository: rel.Pkg.Repository,
					Package: rel.Pkg.Name, OldPreparedOID: oldPreparedOID, NewPreparedOID: head}); err != nil {
				return r.refuse(rel, err)
			}
		}
	}
	return r.refuse(rel, fmt.Errorf(
		compiledRelevantInputChangedErrorFormat,
		len(changed), strings.Join(changed, compiledRelevantPathListSeparator)))
}

// checkCompiledRelevantInputs compares the accepted build's prepared tree to
// the current captured worktree. Native version and syncLock scripts can
// change tracked or untracked input bytes without moving HEAD. The folders of
// the publication commands running meanwhile are captured as their commands'
// checks read them, and the window of each command decides what of them is
// the command's (see execution_folder_writes.go).
func (r *relevantInputs) checkCompiledRelevantInputs(ctx context.Context, check compiledRelevantInputCheck) error {
	git, root, rel := check.Git, check.Root, check.Release
	if len(check.Running) != compiledRelevantNoPaths {
		if log := appLogAt(r.app.log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
			log.Trace(overlappedRunningLogText,
				logger.Str("package", rel.Pkg.Name),
				logger.Strs("running", check.Running),
			)
		}
	}
	var captured string
	err := r.checkCompiledRelevantInputsWithCapture(ctx, compiledRelevantInputCaptureCheck{
		Git: git, Root: root, Release: rel,
		Capture: func(ctx context.Context, name, repository string) (string, error) {
			current, err := r.coordinator.CaptureCurrentPreparedSnapshot(ctx, name, repository)
			captured = current
			return current, err
		}})
	if err == nil && captured != compiledRelevantNoIdentity {
		r.mu.Lock()
		r.checked[rel.Pkg.Name] = captured
		r.mu.Unlock()
	}
	return err
}

// compiledRelevantInputCheck is one revalidation before a publication
// command: the owner's repository and root, the release, and the packages
// whose commands run meanwhile.
type compiledRelevantInputCheck struct {
	Git     *gitx.LocalGitx
	Root    string
	Release *plan.Release
	Running []string
}

type compiledRelevantInputCaptureCheck struct {
	Git     *gitx.LocalGitx
	Root    string
	Release *plan.Release
	Capture func(context.Context, string, string) (string, error)
}

func (r *relevantInputs) checkCompiledRelevantInputsWithCapture(ctx context.Context,
	check compiledRelevantInputCaptureCheck) error {
	git, root, rel, capture := check.Git, check.Root, check.Release, check.Capture
	baseline, accepted, err := r.coordinator.AcceptedPreparedSnapshot(ctx,
		rel.Pkg.Repository, rel.Pkg.Name)
	if err != nil {
		return r.refuse(rel, err)
	}
	if !accepted {
		baseline = r.app.plannedHeads[rel.Pkg.Repository]
	}
	current, err := capture(ctx,
		rel.Pkg.Name, rel.Pkg.Repository)
	if err != nil {
		return r.refuse(rel, err)
	}
	paths := r.resolveRelevantPaths(root, rel)
	changed, err := r.resolveRelevantChanges(ctx, git, baseline, current, paths, compiledRelevantRecordsLeftOut)
	if err != nil {
		return r.refuse(rel, err)
	}
	if len(changed) == compiledRelevantNoPaths {
		return nil
	}
	changed, err = r.filterTrustedFolderWrites(ctx, trustedFolderWriteCheck{Git: git, Release: rel,
		Baseline: baseline, ReadAt: r.coordinator.CaptureSequence(baseline), Current: current,
		Folders: paths.folders, Excluded: paths.records, Changed: changed})
	if err != nil {
		return r.refuse(rel, err)
	}
	changed, err = r.filterAdmittedOutputChanges(ctx, compiledOutputChangeFilter{
		Git: git, Root: root, Release: rel, CurrentSnapshot: current, Changed: changed})
	if err != nil {
		return r.refuse(rel, err)
	}
	if len(changed) == compiledRelevantNoPaths {
		return nil
	}
	if accepted {
		if err := r.coordinator.InvalidatePackagePreparedInput(ctx,
			execution.ChoreographyPreparedInputChange{Repository: rel.Pkg.Repository,
				Package: rel.Pkg.Name, OldPreparedOID: baseline, NewPreparedOID: current}); err != nil {
			return r.refuse(rel, err)
		}
	}
	return r.refuse(rel, fmt.Errorf(
		compiledRelevantInputChangedErrorFormat,
		len(changed), strings.Join(changed, compiledRelevantPathListSeparator)))
}

type compiledOutputChangeFilter struct {
	Git             *gitx.LocalGitx
	Root            string
	Release         *plan.Release
	CurrentSnapshot string
	Changed         []string
}

type compiledAdmittedOutputRoot struct {
	packageName string
	root        string
	repoPath    string
}

// filterAdmittedOutputChanges removes only the exact installed tree of a
// verified signed Result. Merely declaring a generated path is insufficient:
// native writes and hooks that change its bytes still reach the input fence.
func (r *relevantInputs) filterAdmittedOutputChanges(ctx context.Context,
	check compiledOutputChangeFilter) ([]string, error) {
	if len(check.Changed) == compiledRelevantNoPaths {
		return check.Changed, nil
	}
	var roots []compiledAdmittedOutputRoot
	for _, name := range r.resolveRelevantPackages(check.Release) {
		relevant := r.plan.Releases[name]
		if relevant == nil || relevant.Pkg.Repository != check.Release.Pkg.Repository {
			continue
		}
		folder := relativeRepositoryPath(check.Root, relevant.Pkg.Dir)
		for _, root := range relevant.Pkg.Space.BuildOutputs {
			repoPath := path.Join(folder, root)
			if r.sharedIncludeOverlapsOutputRoot(repoPath) {
				continue
			}
			roots = append(roots, compiledAdmittedOutputRoot{
				packageName: name, root: root, repoPath: repoPath})
		}
	}
	checked := make(map[string]bool, len(roots))
	matching := make(map[string]bool, len(roots))
	relevantChanges := make([]string, compiledRelevantNoPaths, len(check.Changed))
	for _, changed := range check.Changed {
		installed := compiledOutputRootNoMatch
		for _, root := range roots {
			if changed != root.repoPath && !strings.HasPrefix(changed,
				root.repoPath+compiledOutputRootPathSeparator) {
				continue
			}
			if !checked[root.repoPath] {
				var err error
				matching[root.repoPath], err = r.coordinator.IsCurrentAdmittedOutputRoot(ctx,
					execution.AdmittedOutputRootCheck{Package: root.packageName, Root: root.root,
						RepositoryPath: root.repoPath, CurrentSnapshot: check.CurrentSnapshot,
						CurrentRepository: check.Git})
				if err != nil {
					return nil, err
				}
				checked[root.repoPath] = compiledOutputRootExactMatch
			}
			if matching[root.repoPath] {
				installed = compiledOutputRootExactMatch
				break
			}
		}
		if !installed {
			relevantChanges = append(relevantChanges, changed)
		}
	}
	return relevantChanges, nil
}

func (r *relevantInputs) sharedIncludeOverlapsOutputRoot(root string) bool {
	for _, include := range r.app.cfg.Commit.Include {
		if include == compiledOutputRootNoInclude {
			continue
		}
		include = path.Clean(include)
		if include == compiledOutputRootWholeRepository ||
			strings.ContainsAny(include, compiledOutputRootWildcardMarkers) ||
			include == root || strings.HasPrefix(include, root+compiledOutputRootPathSeparator) ||
			strings.HasPrefix(root, include+compiledOutputRootPathSeparator) {
			return compiledOutputRootExactMatch
		}
	}
	return compiledOutputRootNoMatch
}

// afterNativeFrame runs before a native writer releases its repository lane.
// It checks every earlier accepted build in that repository, including shared
// include paths which may sit outside all package folders, that a later
// effect of the run still uses: the build of a package whose publication
// command started is not checked again, because that command runs or has run
// and its record is not withheld for a later write (§28.3), so a change there
// could only stop the run for nothing; the revalidation after an overlapped
// command reports a write during it (§28.6). Nor is the build of a package
// that failed or was skipped, which has no publication or record left to
// withhold; a consumer that still publishes compares that package's folder
// as one of its own inputs.
func (r *relevantInputs) afterNativeFrame(ctx context.Context, check release.NativeFrameCheck) error {
	for _, rel := range r.resolveNativeFrameChecks(check) {
		_, accepted, err := r.coordinator.AcceptedPreparedSnapshot(ctx,
			rel.Pkg.Repository, rel.Pkg.Name)
		if err != nil {
			return r.refuse(rel, err)
		}
		if !accepted {
			continue
		}
		git, root := r.resolveOwner(rel)
		if git == nil {
			continue
		}
		if err := r.checkCompiledRelevantInputsWithCapture(ctx, compiledRelevantInputCaptureCheck{
			Git: git, Root: root, Release: rel,
			Capture: r.coordinator.CaptureCurrentPreparedSnapshotGuarded}); err != nil {
			return err
		}
	}
	return nil
}

// resolveNativeFrameChecks is the packages, in plan order, whose accepted
// builds the check after a native frame compares: those of the writer's
// repository whose publication command has not started and whose outcome has
// not settled.
func (r *relevantInputs) resolveNativeFrameChecks(check release.NativeFrameCheck) []*plan.Release {
	writerRelease := r.plan.Releases[check.Writer]
	if writerRelease == nil || writerRelease.Pkg == nil {
		return nil
	}
	var checked []*plan.Release
	for _, name := range r.plan.Order {
		rel := r.plan.Releases[name]
		if rel == nil || rel.Pkg == nil || rel.Pkg.Repository != writerRelease.Pkg.Repository {
			continue
		}
		if check.IsPublicationStarted != nil && check.IsPublicationStarted(name) {
			if log := appLogAt(r.app.log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
				log.Trace(nativeFramePublishedSkipLogText,
					logger.Str(nativeFrameCheckPackageLogKey, name),
					logger.Str(nativeFrameCheckStageLogKey, check.Stage),
				)
			}
			continue
		}
		if check.IsSettled != nil && check.IsSettled(name) {
			if log := appLogAt(r.app.log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
				log.Trace(nativeFrameSettledSkipLogText,
					logger.Str(nativeFrameCheckPackageLogKey, name),
					logger.Str(nativeFrameCheckStageLogKey, check.Stage),
				)
			}
			continue
		}
		checked = append(checked, rel)
	}
	return checked
}

// resolveChangedInputs is the comparison itself: what differs, between the
// state the build consumed and the repository as it is now, under the folders
// of the packages this one was built against.
//
// The baseline is the exact state the build was dispatched from where there is
// one. A build the run placed on this machine read the working tree itself and
// left no such object, and a package with no build task consumed nothing, so
// both fall back to the head the plan was computed against: comparing against
// the plan is stricter than comparing against the build and can only withhold
// a publication that the narrower question would also have looked at.
func (r *relevantInputs) resolveChangedInputs(ctx context.Context, git *gitx.LocalGitx,
	root string, rel *plan.Release, head string) ([]string, error) {
	baseline := r.coordinator.PreparedSnapshot(rel.Pkg.Name)
	if baseline == compiledRelevantNoIdentity {
		baseline = r.app.plannedHeads[rel.Pkg.Repository]
	}
	return r.resolveRelevantChanges(ctx, git, baseline, head, r.resolveRelevantPaths(root, rel),
		compiledRelevantRecordsLeftOut)
}

// relevantPaths is what a check of one package's relevant inputs compares:
// the folders of the packages its build could have read, the record files
// those packages write, the shared includes every build captures, and the
// folder of every package of its repository, which says who holds a changed
// path.
type relevantPaths struct {
	folders  []string
	records  []string
	includes []string
	holders  []relevantHolder
}

// relevantHolder is the folder one package of the checked package's
// repository holds, and whether that package is in the checked package's
// relevantPackages set.
type relevantHolder struct {
	held       execution.HeldFolder
	isRelevant bool
}

// The two ways a check treats record files: left out before a publication,
// where a provider's record lands after its consumers' builds read its
// folder, and compared after an overlapped command, where none lands between
// the revalidation before the command and the one after it (§28.6).
const (
	compiledRelevantRecordsLeftOut  = false
	compiledRelevantRecordsCompared = true
)

// How deep a folder holding a changed path lies: no folder at all, the
// repository root, and otherwise the length of its path, which is longer for
// the deeper of two folders that both hold the path.
const (
	relevantNoHolderDepth = -1
	relevantRootDepth     = 0
)

// resolveRelevantPaths is rel's relevant paths, in the owner's spelling.
func (r *relevantInputs) resolveRelevantPaths(root string, rel *plan.Release) relevantPaths {
	var paths relevantPaths
	relevant := make(map[string]bool)
	for _, name := range r.resolveRelevantPackages(rel) {
		relevant[name] = compiledRelevantPackageSelected
	}
	// A provider in another repository is guarded by that repository's own
	// lock and its own planned head, and a diff of this repository could say
	// nothing about it.
	for name, held := range r.resolveHeldFolders(root, rel.Pkg.Repository) {
		paths.holders = append(paths.holders, relevantHolder{held: held, isRelevant: relevant[name]})
		if !relevant[name] {
			continue
		}
		folder := held.Folder
		paths.folders = append(paths.folders, folder)
		if other := r.plan.Releases[name]; other.Pkg.Changelog.Enabled {
			paths.records = append(paths.records, path.Join(folder, resolveChangelogFile(other)))
		}
	}
	if r.coordinator != nil && r.coordinator.GraphRootOID != compiledRelevantNoIdentity && r.fleet == nil {
		// A shared include (commonly a workspace lockfile) is captured by
		// every build even when it lies outside every package folder.
		paths.includes = append(paths.includes, r.app.cfg.Commit.Include...)
	}
	sort.Strings(paths.folders)
	sort.Strings(paths.records)
	return paths
}

// resolveRelevantChanges is the paths under paths that differ between two
// states of the owner, with the record files left out or compared, less the
// ones another package holds (see isComparedChange).
func (r *relevantInputs) resolveRelevantChanges(ctx context.Context, git *gitx.LocalGitx, from, to string,
	paths relevantPaths, isRecordCompared bool) ([]string, error) {
	pathspecs := paths.formatPathspecs(isRecordCompared)
	if len(pathspecs) == compiledRelevantNoPaths {
		return nil, nil
	}
	changed, err := git.ChangedPathsBetween(ctx, from, to, pathspecs)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(changed, func(changedPath string) bool {
		return !paths.isComparedChange(changedPath)
	}), nil
}

// isComparedChange reports whether a changed path is a relevant input
// (§28.6): one the package with the deepest folder holding it is relevant,
// one no package holds, which is a shared file, or one an include names, by
// itself or by a folder of it, inside the folder of the package that holds
// it, a shared input declared there (the workspace lockfile of a repository
// whose root is a package). A path an include reaches only through a folder
// holding package folders, such as the folder they share or the root, or a
// relevant folder reaches only because another package lies inside it, is
// that other package's: its record and its version frame write there after
// this package's build read it, and it is no input of this package.
func (p relevantPaths) isComparedChange(changedPath string) bool {
	held, isRelevant := relevantNoHolderDepth, true
	for _, holder := range p.holders {
		if !holder.held.IsHolding(changedPath) {
			continue
		}
		// Packages that share a folder hold it together: the path is
		// compared where one of them is relevant.
		isRelevant = (held != relevantNoHolderDepth && isRelevant) || holder.isRelevant
		held = resolveFolderDepth(holder.held.Folder)
	}
	if isRelevant {
		return true
	}
	for _, include := range p.includes {
		folder, isLiteral := formatPreparationInclude(include)
		if !isLiteral || folder == preparationRootFolderPath {
			// A pattern, like the root, holds every package folder.
			continue
		}
		if resolveFolderDepth(folder) > held && isUnderAnyFolder(changedPath, []string{folder}) {
			return true
		}
	}
	return false
}

// resolveHeldFolders is the folder each package of repository in the plan
// holds, by package, read from the plan once per repository.
func (r *relevantInputs) resolveHeldFolders(root, repository string) map[string]execution.HeldFolder {
	r.mu.Lock()
	defer r.mu.Unlock()
	if held, isResolved := r.heldFolders[repository]; isResolved {
		return held
	}
	folders := make(map[string]string)
	for name, other := range r.plan.Releases {
		if other != nil && other.Pkg != nil && other.Pkg.Repository == repository {
			folders[name] = relativeRepositoryPath(root, other.Pkg.Dir)
		}
	}
	held := execution.ResolveHeldFolders(folders)
	if r.heldFolders == nil {
		r.heldFolders = make(map[string]map[string]execution.HeldFolder)
	}
	r.heldFolders[repository] = held
	return held
}

// resolveFolderDepth is how deep a repository folder lies (see
// relevantNoHolderDepth).
func resolveFolderDepth(folder string) int {
	if folder == compiledOutputRootWholeRepository || folder == preparationRootFolderPath {
		return relevantRootDepth
	}
	return len(folder)
}

// formatPathspecs is the pathspecs of a comparison over paths, with the
// record files left out or compared.
//
// Leaving them out before a publication is the point of the check being
// narrow. A release writes a changelog into the folder of every package it
// publishes, so a second package of the same repository would find its
// provider's folder changed by the act of releasing it, and every run of more
// than one package would withhold its own publications.
func (p relevantPaths) formatPathspecs(isRecordCompared bool) []string {
	folders := append(slices.Clone(p.folders), p.includes...)
	if len(folders) == compiledRelevantNoPaths {
		return nil
	}
	sort.Strings(folders)
	if isRecordCompared {
		return folders
	}
	for _, record := range p.records {
		folders = append(folders, ":(exclude)"+record)
	}
	return folders
}

// resolveChangelogFile is the file one package's changelog record writes, in
// the spelling the recorder itself resolves it to.
func resolveChangelogFile(rel *plan.Release) string {
	if rel.Pkg.Changelog.File == compiledRelevantNoIdentity {
		return defaultChangelogFile
	}
	return filepath.ToSlash(rel.Pkg.Changelog.File)
}

// resolveRelevantPackages is this package and every package its build could
// have read: its transitive providers, and the members of its version group.
//
// The version group is in because a group releases as one version: a change
// inside a sibling's folder is a change to what this package's own manifest
// says about the release, whether or not the graph makes the sibling a
// provider.
func (r *relevantInputs) resolveRelevantPackages(rel *plan.Release) []string {
	relevant := map[string]bool{rel.Pkg.Name: compiledRelevantPackageSelected}
	collectProviderClosure(r.plan, rel.Pkg.Name, relevant)
	group := rel.Pkg.VersionGroupIdentity()
	for name, other := range r.plan.Releases {
		if group != compiledRelevantNoIdentity && other.Pkg.VersionGroupIdentity() == group {
			relevant[name] = compiledRelevantPackageSelected
		}
	}
	names := make([]string, compiledRelevantNoPaths, len(relevant))
	for name := range relevant {
		names = append(names, name)
	}
	return names
}

// resolveOwner opens the repository one package publishes into, and the folder
// its paths are relative to.
func (r *relevantInputs) resolveOwner(rel *plan.Release) (*gitx.LocalGitx, string) {
	if r.fleet == nil {
		return r.app.git, r.app.root
	}
	owner := r.fleet.byName[rel.Pkg.Repository]
	if owner == nil {
		return nil, compiledRelevantNoIdentity
	}
	return owner.git, owner.repo.Root
}

// refuse is the one diagnostic a withheld publication produces: the integrity
// code, the §28.9 class, and the package it is about.
func (r *relevantInputs) refuse(rel *plan.Release, err error) error {
	refusal := execution.NewIdentifiedDiagnostic(
		execution.Identity{Run: r.app.runID, Task: rel.Pkg.Name + ":publish"},
		execution.CodeIntegrity, execution.CategoryIntegrity, "%w", err)
	r.app.logError("publication withheld", refusal, logger.Str("package", rel.Pkg.Name))
	return refusal
}

const (
	overlappedInputChangedErrorFormat = "%d file(s) this package's build read changed while its publication command " +
		"overlapped the publication commands of %s (%s): the package is published and recorded, but what it " +
		"published may not be what its build described"
	overlappedInputUnverifiedErrorFormat = "the relevant inputs could not be read again after the publication " +
		"command overlapped the publication commands of %s: %w"
	overlappedNoCheckLogText = "no pre-publication capture to compare after the overlapped publication command"
	overlappedRunningLogText = "the folders of the publication commands running beside this check are read " +
		"under their windows"
	overlappedInputChangedLogText = "relevant input changed while the publication command ran"
)

// recheckAfterCommand asks, once a publication command that overlapped
// others of its owner has ended, whether anything this package was built from
// changed while it ran (§28.6).
//
// It compares every relevant input with what this package's revalidation
// before the command read, the record files included, since no record lands
// between the two. The folders of this package and of the packages whose
// commands overlapped it are compared too, each under its command's window:
// what a command wrote in its own folder while it ran is its own, and
// anything else written there, before that command's revalidation or after
// it ended, is not. Like every other check, it reads what one of the run's
// own registered writers of a package folder (a restoration, the native step
// of a sign or version frame of a member of the package's version group)
// wrote there as that writer's. The lane is held exclusively again, so no
// command of the owner runs while the worktree is captured.
func (r *relevantInputs) recheckAfterCommand(ctx context.Context, rel *plan.Release, overlapped []string) error {
	r.mu.Lock()
	before, isChecked := r.checked[rel.Pkg.Name]
	r.mu.Unlock()
	if !isChecked || r.coordinator == nil {
		if log := appLogAt(r.app.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(overlappedNoCheckLogText,
				logger.Str("package", rel.Pkg.Name),
			)
		}
		return nil
	}
	git, root := r.resolveOwner(rel)
	if git == nil {
		return nil
	}
	paths := r.resolveRelevantPaths(root, rel)
	if len(paths.formatPathspecs(compiledRelevantRecordsCompared)) == compiledRelevantNoPaths {
		return nil
	}
	names := strings.Join(overlapped, compiledRelevantPathListSeparator)
	after, err := r.coordinator.CaptureCurrentPreparedSnapshot(ctx, rel.Pkg.Name, rel.Pkg.Repository)
	if err != nil {
		return r.reportInputChanged(rel, fmt.Errorf(overlappedInputUnverifiedErrorFormat, names, err))
	}
	changed, err := r.resolveRelevantChanges(ctx, git, before, after, paths, compiledRelevantRecordsCompared)
	if err != nil {
		return r.reportInputChanged(rel, fmt.Errorf(overlappedInputUnverifiedErrorFormat, names, err))
	}
	changed, err = r.filterTrustedFolderWrites(ctx, trustedFolderWriteCheck{Git: git, Release: rel,
		Baseline: before, ReadAt: r.coordinator.CaptureSequence(before), Current: after,
		Folders: paths.folders, Changed: changed})
	if err != nil {
		return r.reportInputChanged(rel, fmt.Errorf(overlappedInputUnverifiedErrorFormat, names, err))
	}
	if len(changed) == compiledRelevantNoPaths {
		return nil
	}
	return r.reportInputChanged(rel, fmt.Errorf(overlappedInputChangedErrorFormat,
		len(changed), names, strings.Join(changed, compiledRelevantPathListSeparator)))
}

// isUnderAnyFolder reports whether a repository path lies in one of folders.
func isUnderAnyFolder(repositoryPath string, folders []string) bool {
	for _, folder := range folders {
		if folder == compiledOutputRootWholeRepository || repositoryPath == folder ||
			strings.HasPrefix(repositoryPath, folder+compiledOutputRootPathSeparator) {
			return true
		}
	}
	return false
}

// reportInputChanged is the one diagnostic of an overlapped publication whose
// inputs moved: the io-integrity class, under its own code because the
// publication happened, unlike the withheld one of refuse.
func (r *relevantInputs) reportInputChanged(rel *plan.Release, err error) error {
	changed := execution.NewIdentifiedDiagnostic(
		execution.Identity{Run: r.app.runID, Task: rel.Pkg.Name + ":publish"},
		execution.CodePublicationInputChanged, execution.CategoryIntegrity, "%w", err)
	r.app.logError(overlappedInputChangedLogText, changed, logger.Str("package", rel.Pkg.Name))
	return changed
}
