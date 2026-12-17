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
	"sort"
	"strings"
	"sync"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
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
	a.log.Trace().Str("package", rel.Pkg.Name).Msg("the release lock is still held")
	return nil
}

// refusePublication writes the refusal where it is decided and hands it back
// with the code and the §28.9 class on it.
func (a *App) refusePublication(rel *plan.Release, err error) error {
	refusal := execution.NewIdentifiedDiagnostic(
		execution.Identity{Run: a.runID, Task: rel.Pkg.Name + ":publish"},
		codeLockLost, execution.CategoryNativeRecordingOrLock, "%w", err)
	event := a.logError(refusal).Str("package", rel.Pkg.Name)
	if errors.Is(err, release.ErrLockLost) {
		// The lock on the remote is another run's now, or nobody's: the one
		// remedy that must not be given is the one for a stranded lock.
		event = event.Str("remedy", release.LockLostRemedy)
	}
	event.Msg("publication not authorized")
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
}

// newRelevantInputs opens the check over one run's plan.
func (a *App) newRelevantInputs(pl *plan.Plan, fleet *workspaceRecorder,
	coordinator *execution.Coordinator) *relevantInputs {
	return &relevantInputs{app: a, plan: pl, fleet: fleet, coordinator: coordinator,
		checked: make(map[string]string)}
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
		r.app.log.Trace().Str("package", rel.Pkg.Name).
			Msg("the repository is still at the planned head, so no input can have changed")
		return nil
	}
	changed, err := r.resolveChangedInputs(ctx, git, root, rel, head)
	if err != nil {
		return r.refuse(rel, err)
	}
	if len(changed) == compiledRelevantNoPaths {
		r.app.log.Debug().Str("package", rel.Pkg.Name).Str("head", head).
			Msg("the repository moved, and nothing this package was built from moved with it")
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
// change tracked or untracked input bytes without moving HEAD.
func (r *relevantInputs) checkCompiledRelevantInputs(ctx context.Context, check compiledRelevantInputCheck) error {
	git, root, rel := check.Git, check.Root, check.Release
	kept := r.resolveKeptFolders(root, rel, check.Running)
	var captured string
	err := r.checkCompiledRelevantInputsWithCapture(ctx, compiledRelevantInputCaptureCheck{
		Git: git, Root: root, Release: rel,
		Capture: func(ctx context.Context, name, repository string) (string, error) {
			current, err := r.captureKeeping(ctx, name, repository, kept)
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

// resolveKeptFolders is, for each package in running, the folder its
// command may write and the state that folder had when the command started:
// the capture its own check accepted right before it. A package with no
// accepted capture keeps nothing, so its folder is read as it is.
func (r *relevantInputs) resolveKeptFolders(root string, rel *plan.Release,
	running []string) []execution.KeptFolder {
	folders := r.resolveOverlappingFolders(root, rel, running)
	r.mu.Lock()
	defer r.mu.Unlock()
	kept := make([]execution.KeptFolder, compiledRelevantNoPaths, len(folders))
	for _, folder := range folders {
		if snapshot, isChecked := r.checked[folder.name]; isChecked {
			kept = append(kept, execution.KeptFolder{Path: folder.path, Snapshot: snapshot})
		}
	}
	if len(kept) != compiledRelevantNoPaths {
		r.app.log.Debug().Str("package", rel.Pkg.Name).Strs("running", running).
			Msg(overlappedKeptFoldersLogText)
	}
	return kept
}

// captureKeeping captures the owner's current state, with every kept folder
// as its snapshot holds it.
func (r *relevantInputs) captureKeeping(ctx context.Context, name, repository string,
	kept []execution.KeptFolder) (string, error) {
	if len(kept) == compiledRelevantNoPaths {
		return r.coordinator.CaptureCurrentPreparedSnapshot(ctx, name, repository)
	}
	return r.coordinator.CaptureCurrentPreparedSnapshotKeeping(ctx, name, repository, kept)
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
	pathspecs := r.formatRelevantPathspecs(root, rel)
	if len(pathspecs) == compiledRelevantNoPaths {
		return nil
	}
	changed, err := git.ChangedPathsBetween(ctx, baseline, current, pathspecs)
	if err != nil {
		return r.refuse(rel, err)
	}
	changed, err = r.filterAdmittedOutputChanges(ctx, compiledOutputChangeFilter{
		Git: git, Root: root, Release: rel, CurrentSnapshot: current, Changed: changed})
	if err != nil {
		return r.refuse(rel, err)
	}
	changed, err = r.filterFolderTransitionChanges(ctx, folderTransitionChangeFilter{
		Git: git, Release: rel, Baseline: baseline, Current: current, Changed: changed})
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
			r.app.log.Trace().Str("package", name).Str("stage", check.Stage).
				Msg(nativeFramePublishedSkipLogText)
			continue
		}
		if check.IsSettled != nil && check.IsSettled(name) {
			r.app.log.Trace().Str("package", name).Str("stage", check.Stage).
				Msg(nativeFrameSettledSkipLogText)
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
	pathspecs := r.formatRelevantPathspecs(root, rel)
	if len(pathspecs) == compiledRelevantNoPaths {
		return nil, nil
	}
	changed, err := git.ChangedPathsBetween(ctx, baseline, head, pathspecs)
	if err != nil {
		return nil, err
	}
	return changed, nil
}

// formatRelevantPathspecs is what the comparison looks at: the folders of this
// package and of every package its build could have read, minus the changelog
// file each of them writes.
//
// The exclusions are the point of the whole check being narrow. A release
// writes a changelog into the folder of every package it publishes, so a
// second package of the same repository would find its provider's folder
// changed by the act of releasing it, and every run of more than one package
// would withhold its own publications.
func (r *relevantInputs) formatRelevantPathspecs(root string, rel *plan.Release) []string {
	var folders, exclusions []string
	for _, name := range r.resolveRelevantPackages(rel) {
		relevant := r.plan.Releases[name]
		if relevant == nil || relevant.Pkg.Repository != rel.Pkg.Repository {
			// A provider in another repository is guarded by that
			// repository's own lock and its own planned head, and a diff of
			// this repository could say nothing about it.
			continue
		}
		folder := relativeRepositoryPath(root, relevant.Pkg.Dir)
		folders = append(folders, folder)
		if !relevant.Pkg.Changelog.Enabled {
			continue
		}
		exclusions = append(exclusions, ":(exclude)"+path.Join(folder, resolveChangelogFile(relevant)))
	}
	if r.coordinator != nil && r.coordinator.GraphRootOID != compiledRelevantNoIdentity && r.fleet == nil {
		// A shared include (commonly a workspace lockfile) is captured by
		// every build even when it lies outside every package folder.
		folders = append(folders, r.app.cfg.Commit.Include...)
	}
	if len(folders) == compiledRelevantNoPaths {
		return nil
	}
	sort.Strings(folders)
	sort.Strings(exclusions)
	return append(folders, exclusions...)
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
	r.app.logError(refusal).Str("package", rel.Pkg.Name).Msg("publication withheld")
	return refusal
}

const (
	overlappedInputChangedErrorFormat = "%d file(s) this package's build read changed while its publication command " +
		"overlapped the publication commands of %s (%s): the package is published and recorded, but what it " +
		"published may not be what its build described"
	overlappedInputUnverifiedErrorFormat = "the relevant inputs could not be read again after the publication " +
		"command overlapped the publication commands of %s: %w"
	overlappedNoCheckLogText     = "no pre-publication capture to compare after the overlapped publication command"
	overlappedKeptFoldersLogText = "the folders of the publication commands running beside this check are " +
		"compared as they were when each command started"
	overlappedInputChangedLogText = "relevant input changed while the publication command ran"
)

// recheckAfterCommand asks, once a publication command that overlapped
// others of its owner has ended, whether anything this package was built from
// changed while it ran (§28.6).
//
// It is narrower than the check before the command in one way, on purpose:
// the folders of this package and of the packages whose commands overlapped
// it are left out, because a publication command may write its own package,
// and a change there cannot be told apart from that. Like every other check,
// it reads what one of the run's own writers of a package folder wrote there
// (a restoration, the sign or version frame of a member of the package's
// version group) as that writer's, wherever the write lands. What is left is a write
// no overlapping command was trusted to make, such as one into a provider's
// folder or a shared include. The lane is held exclusively again, so no
// command of the owner runs while the worktree is captured.
func (r *relevantInputs) recheckAfterCommand(ctx context.Context, rel *plan.Release, overlapped []string) error {
	r.mu.Lock()
	before, isChecked := r.checked[rel.Pkg.Name]
	r.mu.Unlock()
	if !isChecked || r.coordinator == nil {
		r.app.log.Debug().Str("package", rel.Pkg.Name).Msg(overlappedNoCheckLogText)
		return nil
	}
	git, root := r.resolveOwner(rel)
	if git == nil {
		return nil
	}
	pathspecs := r.formatRelevantPathspecs(root, rel)
	if len(pathspecs) == compiledRelevantNoPaths {
		return nil
	}
	names := strings.Join(overlapped, compiledRelevantPathListSeparator)
	after, err := r.coordinator.CaptureCurrentPreparedSnapshot(ctx, rel.Pkg.Name, rel.Pkg.Repository)
	if err != nil {
		return r.reportInputChanged(rel, fmt.Errorf(overlappedInputUnverifiedErrorFormat, names, err))
	}
	changed, err := git.ChangedPathsBetween(ctx, before, after, pathspecs)
	if err != nil {
		return r.reportInputChanged(rel, fmt.Errorf(overlappedInputUnverifiedErrorFormat, names, err))
	}
	changed = r.excludeOverlappingFolders(root, rel, overlapped, changed)
	changed, err = r.filterFolderTransitionChanges(ctx, folderTransitionChangeFilter{
		Git: git, Release: rel, Baseline: before, Current: after, Changed: changed})
	if err != nil {
		return r.reportInputChanged(rel, fmt.Errorf(overlappedInputUnverifiedErrorFormat, names, err))
	}
	if len(changed) == compiledRelevantNoPaths {
		return nil
	}
	return r.reportInputChanged(rel, fmt.Errorf(overlappedInputChangedErrorFormat,
		len(changed), names, strings.Join(changed, compiledRelevantPathListSeparator)))
}

// overlappingFolder is the folder of a package whose publication command
// overlapped another's, relative to the owner's root.
type overlappingFolder struct {
	name string
	path string
}

// resolveOverlappingFolders is the one definition, for both revalidations of
// §28.6, of what a publication command is trusted to write: the folder of
// each named package that publishes into rel's repository. The check before
// a command reads those folders as they were when each command started; the
// revalidation after it leaves them out, with rel's own folder.
func (r *relevantInputs) resolveOverlappingFolders(root string, rel *plan.Release,
	names []string) []overlappingFolder {
	folders := make([]overlappingFolder, compiledRelevantNoPaths, len(names))
	for _, name := range names {
		other := r.plan.Releases[name]
		if other == nil || other.Pkg == nil || other.Pkg.Repository != rel.Pkg.Repository {
			continue
		}
		folders = append(folders, overlappingFolder{name: name, path: relativeRepositoryPath(root, other.Pkg.Dir)})
	}
	return folders
}

// excludeOverlappingFolders drops the changed paths under the folder of rel or
// of a package whose command overlapped it.
func (r *relevantInputs) excludeOverlappingFolders(root string, rel *plan.Release,
	overlapped []string, changed []string) []string {
	folders := []string{relativeRepositoryPath(root, rel.Pkg.Dir)}
	for _, folder := range r.resolveOverlappingFolders(root, rel, overlapped) {
		folders = append(folders, folder.path)
	}
	kept := make([]string, compiledRelevantNoPaths, len(changed))
	for _, changedPath := range changed {
		if !isUnderAnyFolder(changedPath, folders) {
			kept = append(kept, changedPath)
		}
	}
	return kept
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
	r.app.logError(changed).Str("package", rel.Pkg.Name).Msg(overlappedInputChangedLogText)
	return changed
}
