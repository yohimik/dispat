// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// The orchestrator's side of one dispatched build.
//
// A build leaves as a signed assignment carrying exact source and predecessor
// commits, then returns a signed result bound to that assignment. V2 task
// branches are node-neutral. One watcher per endpoint polls only active task
// refs, while workers poll their own fixed dispatch slots.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	buildNoInitialSourcesCount                = 0
	buildMinimumLocalConcurrency              = 1
	buildNoRepositoryName                     = ""
	buildNoPackageName                        = ""
	buildNoTaskID                             = ""
	buildNoCanonicalEndpoint                  = ""
	buildNoCapturedRepositoriesCount          = 0
	buildNoPackageDirectory                   = ""
	buildCompiledStageMissingTaskReason       = "execution: compiled choreography stage has no canonical task ID"
	buildCompiledStageMissingReservationError = "execution: compiled choreography stage %s requires a pre-admission reservation"
	buildDispatchNodesLogKey                  = "nodes"
	buildDispatchConcurrencyLogKey            = "concurrency"
	buildNoPackageSourcesCount                = 0
	buildFirstSourceIndex                     = 0
	buildRevertStageName                      = "revert"
	buildMissingPackageRepositoryError        = "the package's input closure does not name the repository %q it belongs to"
	buildOutputAdmissionRejected              = true
	nodeScriptFailedErrorFormat               = "the node %s reported that a command of the %s frame failed%s"
	nodeScriptExitStatusFormat                = ": exit status %d"
	nodeScriptFailedLogText                   = "the node reported a failed script; the package fails as it would here"
	nodeScriptPartLogField                    = "part"
	nodeScriptExitLogField                    = "exit"
)

// Dispatch is what a coordinator needs of the run before it places any work:
// how much this node keeps for itself, which repositories a package's input
// closure consists of, which shell its commands run through, and how one of
// those repositories is opened.
//
// They are functions rather than values because each of them is a question
// about one package or one folder, and the answers belong to the code that
// composed the workspace. Handing the coordinator the workspace itself would
// be handing the transport a planner.
type Dispatch struct {
	// Concurrency bounds the frames this node keeps for itself: the version
	// and syncLock stages the guard brackets.
	Concurrency int
	// Sources answers the repositories one package's input closure needs, the
	// root first, each with the planned head its snapshot descends from.
	Sources func(packageName string) []Source
	// InitialSources and OutputRoots freeze source entries beneath declared
	// output roots before any stage can write or admit an output set.
	InitialSources      []Source
	OutputRoots         map[string][]string
	PackageOutputRoots  map[string][]string
	PackageRepositories map[string]string
	// Shell is the interpreter the commands of a folder run through, which in
	// a composed workspace is the configuration that owns that folder.
	Shell func(dir string) []string
	// OpenRepository opens the plumbing of one repository's working tree, so
	// that a snapshot is written into the object store it came from.
	OpenRepository func(dir string) *gitx.LocalGitx
	// Inputs answers the provider output sets one package's build consumes:
	// its transitive provider closure over every dependency kind, in
	// dependency order, restricted to the packages that declare build outputs.
	// A build-only edge outside the propagation kinds still supplies bytes, so
	// the closure is the graph's rather than the release rules'.
	Inputs func(packageName string) []InputPackage
	// Prepare describes the build frame of one provider this run does not
	// release, so that its declared outputs can be produced without a release
	// being invented for it (§28.5). It answers the frame as a node receives
	// it.
	Prepare func(packageName string) (*PreparedProvider, error)
	// Store is the object store of assignments and worker results. Source and
	// local result commits are imported here before their carrier is signed.
	Store *gitx.LocalGitx
}

// InputPackage is one provider a consumer's build may need bytes from: which
// package it is, and where its folder sits in the checkout a node
// materializes, relative to the run's own anchor.
type InputPackage struct {
	Package string
	Path    string
	// IsPrepared says this run releases no version of the provider, so nothing
	// in the task graph builds it: its declared outputs exist only because the
	// run builds it on purpose before the first consumer that reads them
	// (§28.5).
	IsPrepared bool
}

// Start gives the coordinator what it needs to place work and begins watching
// the endpoints for what comes back.
//
// It is separate from Preflight because the two answer different questions: a
// pool that cannot be assembled is a refusal before anything happens, and a
// run that has passed that check is one that now owns goroutines. Close stops
// them.
func (c *Coordinator) Start(ctx context.Context, dispatch Dispatch) error {
	c.dispatch = dispatch
	if c.PinnedSources != nil {
		c.snapshots = c.PinnedSources.snapshots
	} else {
		c.snapshots = newSnapshots()
	}
	if c.PinnedSources == nil && len(dispatch.InitialSources) > buildNoInitialSourcesCount {
		if err := c.snapshots.captureBaselines(ctx, baselineCapture{sources: dispatch.InitialSources,
			roots: dispatch.OutputRoots, open: dispatch.OpenRepository, log: c.Log}); err != nil {
			c.snapshots.closeBaselines()
			return NewDiagnostic(CodeIntegrity, CategoryIntegrity,
				"execution input baseline could not be captured: %w", err)
		}
	}
	c.outputs = newOutputRegistry()
	c.sweepOutputs = newSweepOutputs()
	// A cancelled run merges nothing, so its stager stages nothing more.
	c.sweepStaging = newSweepStager(c, ctx)
	c.preparations = map[string]*preparation{}
	c.local = make(chan struct{}, max(dispatch.Concurrency, buildMinimumLocalConcurrency))
	c.Log.Debug().Int(buildDispatchNodesLogKey, len(c.Links)).Int(buildDispatchConcurrencyLogKey, max(dispatch.Concurrency, buildMinimumLocalConcurrency)).
		Str("run", c.Run).Msg("dispatch opened")
	return nil
}

// Guard brackets a frame this node keeps for itself.
//
// Before the frame runs, its package's declared roots are restored once from
// the pinned source while holding the exclusive snapshot guard. Then the
// shared side prevents a dispatch from capturing a partial preparation write.
// A local slot also bounds the orchestrator's simultaneous preparing frames.
func (c *Coordinator) Guard(ctx context.Context, stage, packageName string) (func(), error) {
	select {
	case c.local <- struct{}{}:
	case <-ctx.Done():
		return nil, fmt.Errorf("waiting for a local slot to run the %s stage: %w", stage, ctx.Err())
	}
	repository := c.dispatch.PackageRepositories[packageName]
	if repository == buildNoRepositoryName && c.dispatch.Sources != nil {
		if sources := c.dispatch.Sources(packageName); len(sources) > buildNoPackageSourcesCount {
			repository = sources[buildFirstSourceIndex].Dir
		}
	}
	var nativeLane *sync.Mutex
	if repository != buildNoRepositoryName {
		value, _ := c.nativeWriterLanes.LoadOrStore(repository, &sync.Mutex{})
		nativeLane = value.(*sync.Mutex)
		nativeLane.Lock()
	}
	if packageName != buildNoPackageName && stage != buildRevertStageName {
		c.guard.Lock()
		err := c.cleanPreparationRoots(ctx, packageName)
		c.guard.Unlock()
		if err != nil {
			if nativeLane != nil {
				nativeLane.Unlock()
			}
			<-c.local
			return nil, err
		}
	}
	c.guard.RLock()
	c.Log.Trace().Str("stage", stage).Str("run", c.Run).Msg("stage holds the shared snapshot guard")
	return func() {
		c.guard.RUnlock()
		if nativeLane != nil {
			nativeLane.Unlock()
		}
		<-c.local
	}, nil
}

func (c *Coordinator) cleanPreparationRoots(ctx context.Context, packageName string) error {
	roots := c.dispatch.PackageOutputRoots[packageName]
	if len(roots) == 0 {
		return nil
	}
	for _, source := range c.dispatch.Sources(packageName) {
		if source.Name == c.dispatch.PackageRepositories[packageName] {
			return c.snapshots.cleanPackageRoots(ctx, packageRootState{name: packageName,
				source: source, roots: roots, git: c.dispatch.OpenRepository(source.Dir), log: c.Log})
		}
	}
	return fmt.Errorf("execution: source repository of %s is absent from its input closure", packageName)
}

// Stage runs the one frame of a delegable stage that stays on this machine:
// the publication, against this checkout, after the package's admitted
// outputs are installed into it. Every other stage frame is a task of the
// signed task graph that an admitted node claims, so a request for one that
// reaches Stage has no reservation and is refused.
//
// A stage reading its providers' outputs is refused before anything runs
// when a provider this run does not release has no prepared outputs.
func (c *Coordinator) Stage(ctx context.Context, request release.StageRequest,
	here release.LocalFrame, _ func(context.Context) error) (release.StageOutcome, error) {
	descriptor := request.Descriptor
	if request.TaskID == buildNoTaskID {
		return release.StageOutcome{FailedPart: release.PartInputs},
			fmt.Errorf(buildCompiledStageMissingTaskReason)
	}
	task := request.TaskID
	if !descriptor.IsPreparing {
		if err := c.refreshPreparedOutputRoots(ctx, request); err != nil {
			return release.StageOutcome{FailedPart: release.PartInputs}, err
		}
	}
	if descriptor.Inputs == release.InputsProviderOutputs {
		if err := c.requirePreparedProviderOutputs(task, request); err != nil {
			return release.StageOutcome{FailedPart: release.PartInputs}, err
		}
	}
	space := request.Release.Pkg.Space
	if descriptor.Placement == release.PlacementByPublish || request.Stage == StagePublish {
		if len(space.BuildOutputs) > 0 {
			if err := c.prepareLocalPublishInputs(ctx, request); err != nil {
				return release.StageOutcome{FailedPart: release.PartInputs}, err
			}
		}
		return c.publishHere(ctx, here)
	}
	return release.StageOutcome{}, fmt.Errorf(buildCompiledStageMissingReservationError, task)
}

func (c *Coordinator) refreshPreparedOutputRoots(ctx context.Context, request release.StageRequest) error {
	name := request.Release.Pkg.Name
	roots := c.dispatch.PackageOutputRoots[name]
	if len(roots) == 0 {
		return nil
	}
	c.guard.Lock()
	defer c.guard.Unlock()
	for _, source := range c.dispatch.Sources(name) {
		if source.Name == request.Release.Pkg.Repository {
			request := packageRootState{name: name, source: source, roots: roots,
				git: c.dispatch.OpenRepository(source.Dir), log: c.Log}
			if err := c.snapshots.cleanPackageRoots(ctx, request); err != nil {
				return err
			}
			return c.snapshots.refreshPackageRoots(ctx, request)
		}
	}
	return fmt.Errorf("execution: source repository of %s is absent from its input closure", name)
}

// resolveStageKind is the assignment kind a stage's frame travels under. The
// build and the publish keep the kinds every worker has always served; any
// other stage travels under the generic kind, which names the stage in the
// assignment itself.
func resolveStageKind(descriptor release.Stage) string {
	switch descriptor.Name {
	case StageBuild:
		return KindBuild
	case StagePublish:
		return KindPublish
	default:
		return KindStage
	}
}

// maxPlacementAttempts bounds how often one task is offered again after an
// assignment nobody claimed was revoked.
//
// It is small and it exists so that a pool with no capacity fails a task
// instead of offering it for ever: three attempts is enough for a node that
// was busy with another run's work to become free, and a fourth would be this
// run deciding that waiting is always better than saying so.
const maxPlacementAttempts = 3

// placeTask takes a node slot, runs one attempt on it and offers the task
// again when the assignment was revoked before anybody claimed it.
//
// The loop is what separates queue time from run time. An assignment that sat
// in a mailbox behind another run's work performed nothing and holds nothing,
// so revoking it costs the run a branch and nothing else; placing the task
// again is then an ordinary placement, on whichever compatible node is free by
// then, including the one that was busy. A task that runs out of attempts
// fails saying what was actually wrong, which is that the pool had no capacity
// for it rather than that anything about the package is broken.
func (c *Coordinator) placeTask(ctx context.Context, task string, placement Placement,
	platforms []string, preferred string,
	attemptOnce func(context.Context, *Lease, int) (release.StageOutcome, error)) (release.StageOutcome, error) {
	// Every attempt of this task runs under a context a lost lock can end, so
	// that a loss noticed by any other task of the run reaches this one too.
	ctx, settled := c.watchOwnership(ctx)
	defer func() {
		if c.choreographyBroker != nil {
			if value, ok := c.choreographyPending.Load(task); ok {
				pending := value.(*choreographyPendingDecision)
				pending.mu.Lock()
				pending.watchSettled = settled
				pending.mu.Unlock()
				return
			}
		}
		settled()
	}()
	for attempt := 1; ; attempt++ {
		lease, err := c.Pool.AcquireNear(ctx, platforms, placement, preferred)
		if err != nil {
			return release.StageOutcome{}, c.refuseTask(task, "", attempt, err)
		}
		outcome, err := attemptOnce(ctx, lease, attempt)
		if !isPlacedAgain(err) {
			c.rememberPlacedTask(task, lease, attempt, placedOutcome{exports: len(outcome.Exports), err: err})
			return outcome, err
		}
		if attempt >= maxPlacementAttempts {
			return outcome, c.refuseTask(task, "", attempt, formatPlacementExhausted(err, c.Timeouts.Task, attempt))
		}
		c.Log.Warn().Str("run", c.Run).Str("task", task).Str("worker", lease.Node).
			Int("attempt", attempt).Str("code", CodeIntegrity).Str("category", CategoryIntegrity).
			Msg("the queued assignment was revoked and the task is placed again")
	}
}

// isPlacedAgain reports whether an attempt ended without placing anything, so
// that the task is offered again: an assignment nobody claimed and that was
// revoked, or one the mailbox never took.
func isPlacedAgain(err error) bool {
	return errors.Is(err, errQueueExpired) || errors.Is(err, errOfferNotLanded)
}

// formatPlacementExhausted is why a task that was offered again as often as it
// may be is refused: a pool with no capacity for it, or a mailbox that would
// not take its assignment, which are different things for an operator to go
// and look at.
func formatPlacementExhausted(last error, wait time.Duration, attempts int) error {
	if errors.Is(last, errOfferNotLanded) {
		return fmt.Errorf("the mailbox did not take the assignment on any of %d attempts: %w", attempts, last)
	}
	return fmt.Errorf("no node claimed this task within %s on any of %d attempts: the pool had no capacity for it",
		wait, attempts)
}

// placedOutcome is what one placed attempt ended with, as the summary records
// it: how many values its scripts exported, and the failure it reported.
type placedOutcome struct {
	exports int
	err     error
}

// rememberPlacedTask records what one placed task came to, for the summary
// §28.9 requires: the work, where it ran, and the four outcomes told apart.
func (c *Coordinator) rememberPlacedTask(task string, lease *Lease, attempt int, placed placedOutcome) {
	packageName, stage := splitTaskName(task)
	if c.choreographyBroker != nil {
		if value, ok := c.choreographySummary.Load(task); ok {
			identity := value.(choreographyTaskSummary)
			packageName, stage = identity.Package, identity.Stage
		}
	}
	computation, publication := c.resolveTaskOutcome(task, stage, placed.err)
	c.rememberTaskOutcome(TaskRecord{
		Package: packageName, Stage: stage, Task: task, Node: lease.Node, Attempt: attempt,
		Computation: computation, Outputs: OutputsNone, Publication: publication,
		Recording: RecordingNone, Exports: placed.exports,
	})
}

// splitTaskName is the package and the stage a task name is made of. A name
// with no separator is its own package and no stage, which nothing this run
// dispatches produces and which is still not worth a panic.
func splitTaskName(task string) (packageName, stage string) {
	for index := len(task) - 1; index >= 0; index-- {
		if task[index] == ':' {
			return task[:index], task[index+1:]
		}
	}
	return task, ""
}

// preparedFrame is what a node needs before one frame can be offered to it:
// the package's folder in its checkout, the prepared input state of every
// repository it reads, and the output sets to install.
type preparedFrame struct {
	dir          string
	repositories []AssignmentRepository
	inputs       []AssignmentInput
}

// prepareFrame captures the package's input state, offers it to the node's
// mailbox and resolves the output sets the stage reads. The input state of a
// frame that produces outputs is remembered as the package's consumed
// snapshot, which is what a publication is revalidated against.
func (c *Coordinator) prepareFrame(ctx context.Context, node string,
	request release.StageRequest) (preparedFrame, error) {
	frame := preparedFrame{}
	sources := c.dispatch.Sources(request.Release.Pkg.Name)
	dir, err := resolvePackageDir(sources, request)
	if err != nil {
		return frame, err
	}
	frame.dir = dir
	commits, err := c.captureInputs(ctx, sources)
	if err != nil {
		return frame, err
	}
	if request.Descriptor.IsProducingOutputs {
		c.rememberConsumedSnapshot(request.Release.Pkg.Name, request.Release.Pkg.Repository, sources, commits)
	}
	if frame.repositories, err = c.carrySourceInputs(ctx, sources, commits); err != nil {
		return frame, err
	}
	switch request.Descriptor.Inputs {
	case release.InputsOwnOutputs:
		frame.inputs, err = c.resolvePublishInputs(ctx, node, request, sources, dir)
	case release.InputsProviderOutputs:
		frame.inputs, err = c.resolveTaskInputs(ctx, node, request.Release.Pkg.Name)
	}
	return frame, err
}

// carrySourceInputs imports exact source snapshots into the mailbox store.
// The Assignment commit transports them as direct secondary parents; no
// snapshot branch is created after task initialization.
func (c *Coordinator) carrySourceInputs(ctx context.Context,
	sources []Source, commits []string) ([]AssignmentRepository, error) {
	repositories := make([]AssignmentRepository, 0, len(sources))
	for index, source := range sources {
		if err := c.dispatch.Store.ImportCommitFrom(ctx, source.Dir, commits[index]); err != nil {
			return nil, fmt.Errorf("execution: importing the input state of %s: %w", source.Name, err)
		}
		repositories = append(repositories, AssignmentRepository{
			Name: source.Name, Path: source.Path, Snapshot: commits[index], PlannedHead: source.Head,
		})
	}
	return repositories, nil
}

// errOfferNotLanded is an assignment the mailbox provably did not take: a
// lease or a server rule refused the create, or it had no known outcome and
// the revocation found no branch. Nothing was placed, so the caller offers
// the task again under a new attempt, exactly as it does after errQueueExpired.
var errOfferNotLanded = errors.New("execution: the assignment never reached the mailbox")

// readTaskOutcome turns one accepted result into what the executor does with
// it: the exports to merge, the stray writes to report, and the failure to
// fail the package with.
func (c *Coordinator) readTaskOutcome(ctx context.Context, task string, attempt int,
	outcome release.StageOutcome, result Result, commit, branch string,
	request release.StageRequest) (release.StageOutcome, error) {
	if err := rehomeChoreographyExports(choreographyExportRehomeOptions{Result: &result,
		Repository: request.Release.Pkg.Repository, Package: request.Release.Pkg.Name,
		SourceRoot: request.Release.Pkg.Dir, Roots: request.Release.Pkg.Space.BuildOutputs}); err != nil {
		outcome.FailedPart = release.PartOutputs
		outcome.OutputAdmissionRejected = buildOutputAdmissionRejected
		return outcome, err
	}
	outcome, err := c.readReportedOutcome(task, attempt, outcome, result)
	if err != nil {
		return outcome, err
	}
	if !request.Descriptor.IsProducingOutputs {
		c.reportTaskFinished(task, result, outcome)
		return outcome, nil
	}
	if err := c.admitOutputs(ctx, task, producedOutputs{
		node: result.Node, store: c.dispatch.Store,
		commit: commit, manifest: result.Outputs, attempt: attempt,
	}, request); err != nil {
		// A build whose outputs cannot be used is a build that did not
		// satisfy its consumers, so the package fails here rather than
		// somewhere downstream with a puzzle about missing files. A cancelled
		// admission is marked as well: the mark is what the signed settlement
		// tells consumers, and nobody has verified this set.
		outcome.FailedPart = release.PartOutputs
		outcome.OutputAdmissionRejected = buildOutputAdmissionRejected
		return outcome, err
	}
	c.reportTaskFinished(task, result, outcome)
	return outcome, nil
}

// readReportedOutcome is what every accepted result says about itself,
// whatever kind of work it answered: the exports it produced, the tracked
// files it wrote where nobody expected them, and the failure it reports.
//
// It is separate from the admission because only one kind of task produces an
// output set. A publication consumes the bytes a build already produced and
// describes none of its own, so running it through the admission would be
// asking a publisher for a second, later version of a set this run has already
// admitted, and refusing the publication for not having one.
func (c *Coordinator) readReportedOutcome(task string, attempt int, outcome release.StageOutcome,
	result Result) (release.StageOutcome, error) {
	outcome.Exports = formatOutputs(result.Exports)
	outcome.FailedPart = result.FailedPart
	if result.StrayWrites > 0 {
		c.Log.Warn().Str("run", c.Run).Str("task", task).Str("worker", result.Node).
			Int("files", result.StrayWrites).Str("code", CodeTransportRetained).
			Str("category", CategoryTransportCleanup).
			Msg("the task wrote tracked files outside what it declared, and they are not admitted")
	}
	if isScriptFailure(result) {
		c.Log.Debug().Str(ChoreographyRunLogField, c.Run).Str(ChoreographyTaskLogField, task).
			Str(ChoreographyWorkerLogField, result.Node).Int(ChoreographyAttemptLogField, attempt).
			Str(nodeScriptPartLogField, result.FailedPart).Int(nodeScriptExitLogField, result.Exit).
			Msg(nodeScriptFailedLogText)
		return outcome, fmt.Errorf(nodeScriptFailedErrorFormat, result.Node, result.Kind,
			formatScriptExitStatus(result.Exit))
	}
	if result.Status != StatusSucceeded {
		return outcome, c.refuseTask(task, result.Node, attempt, fmt.Errorf(
			"the node reported the %s frame as %s%s%s",
			result.Kind, result.Status, formatFailedPart(result), formatExitStatus(result.Exit)))
	}
	return outcome, nil
}

// isScriptFailure reports whether a node reports that a command or hook of
// the frame failed. That is the package's own failure, which a frame run here
// reports with no profile code (§19.3), not a fault of the data the frame was
// given or produced (§28.9 io-integrity): the node ran what it was given.
func isScriptFailure(result Result) bool {
	if result.Status != StatusFailed {
		return false
	}
	switch result.FailedPart {
	case release.PartBefore, release.PartCommands, release.PartAfter:
		return true
	}
	return false
}

// formatScriptExitStatus is the exit status of the failed command in the words
// a frame run here reports it in, and nothing where the node reported none.
func formatScriptExitStatus(exit int) string {
	if exit == 0 {
		return ""
	}
	return fmt.Sprintf(nodeScriptExitStatusFormat, exit)
}

// formatExitStatus names the exit status a node reported for the command that
// failed its frame, and says nothing for a failure that was not a command's,
// which a node reports as 0.
func formatExitStatus(exit int) string {
	if exit == 0 {
		return ""
	}
	return fmt.Sprintf(" (exit %d)", exit)
}

// reportTaskFinished is the one line a finished task produces: what it was,
// where it ran and what it produced.
func (c *Coordinator) reportTaskFinished(task string, result Result, outcome release.StageOutcome) {
	c.Log.Info().Str("run", c.Run).Str("task", task).Str("worker", result.Node).
		Str("status", result.Status).Int("exports", len(outcome.Exports)).
		Str("os", result.Platform.OS).Str("arch", result.Platform.Arch).Msg("task finished")
}

// formatFailedPart names the rule a task broke when it failed at something
// that was not a command: the word the node reported, and nothing it read.
func formatFailedPart(result Result) string {
	if result.Reason == "" {
		return ""
	}
	return " (" + result.Reason + ")"
}

// refuseTask is the failure one dispatched task reports, with the work it is
// about already named on it.
func (c *Coordinator) refuseTask(task, node string, attempt int, err error) error {
	return NewIdentifiedDiagnostic(Identity{Run: c.Run, Worker: node, Task: task, Attempt: attempt},
		CodeIntegrity, CategoryIntegrity, "%s could not be executed: %w", task, err)
}

// captureInputs takes one prepared state per repository of the package's input
// closure, under the exclusive side of the guard.
//
// The guard is exclusive here and shared by the frames that write: no version
// or syncLock frame may be halfway through a manifest or a lock file while a
// tree is being hashed, or the node would build from a file nobody ever had.
// Nothing is pushed under it, because a guard held across a network call would
// serialise the whole run on the slowest remote.
func (c *Coordinator) captureInputs(ctx context.Context, sources []Source) ([]string, error) {
	if len(sources) == 0 {
		return nil, fmt.Errorf("the package's input closure names no repository, so there is nothing to build it from")
	}
	c.guard.Lock()
	defer c.guard.Unlock()
	captured := make([]string, buildNoCapturedRepositoriesCount, len(sources))
	for _, source := range sources {
		commit, err := c.captureKeepingRunningFolders(ctx, source, folderWriteNoExceptedPackage)
		if err != nil {
			return nil, err
		}
		captured = append(captured, commit)
	}
	return captured, nil
}

// endpointOf is where one node reads its work, as the configuration named it.
func (c *Coordinator) endpointOf(node string) string {
	if node == c.Local.Name && c.CanonicalEndpoint != buildNoCanonicalEndpoint {
		return c.CanonicalEndpoint
	}
	for _, link := range c.Links {
		if link.Name == node {
			return link.Endpoint
		}
	}
	return buildNoCanonicalEndpoint
}

// resolvePackageDir is where the package's commands run inside the checkout a
// node materializes: its folder relative to the repository that owns it.
const packageDirOutsideSourceErrorFormat = "the package folder %s is not inside its repository %s: %w"
const packageDirEscapesSourceError = "path escapes repository"

func resolvePackageDir(sources []Source, request release.StageRequest) (string, error) {
	for _, source := range sources {
		if source.Name != request.Release.Pkg.Repository {
			continue
		}
		absoluteSource, err := filepath.Abs(source.Dir)
		if err != nil {
			return buildNoPackageDirectory, fmt.Errorf(packageDirOutsideSourceErrorFormat, request.Dir, source.Dir, err)
		}
		absoluteTask, err := filepath.Abs(request.Dir)
		if err != nil {
			return buildNoPackageDirectory, fmt.Errorf(packageDirOutsideSourceErrorFormat, request.Dir, source.Dir, err)
		}
		relative, err := filepath.Rel(absoluteSource, absoluteTask)
		if err == nil && !filepath.IsLocal(relative) {
			err = errors.New(packageDirEscapesSourceError)
		}
		if err != nil {
			return buildNoPackageDirectory, fmt.Errorf(packageDirOutsideSourceErrorFormat, request.Dir, source.Dir, err)
		}
		return filepath.ToSlash(relative), nil
	}
	return buildNoPackageDirectory, fmt.Errorf(buildMissingPackageRepositoryError,
		request.Release.Pkg.Repository)
}

// formatAssignment is the document one build task travels as.
func (c *Coordinator) formatAssignment(node, kind, task string, attempt int, dir string,
	repositories []AssignmentRepository, inputs []AssignmentInput,
	request release.StageRequest) *Assignment {
	branch := FormatBranch(node, kind, time.Now())
	return &Assignment{
		Header:       c.formatOrchestratorHeader(kind, task, attempt, node, branch),
		Repositories: repositories,
		Package: &AssignmentPackage{
			Name:        request.Release.Pkg.Name,
			Version:     request.Release.Next.String(),
			Repository:  request.Release.Pkg.Repository,
			Dir:         dir,
			SourceDir:   canonicalPackageDir(request.Release.Pkg.Dir),
			OutputRoots: request.Release.Pkg.Space.BuildOutputs,
		},
		Frame:           assignmentFrame(request, ""),
		Env:             request.Env,
		StaticEnv:       request.StaticEnv,
		Stage:           resolveAssignmentStage(kind, request),
		Exports:         formatExports(request.Release.Outputs),
		Shell:           c.dispatch.Shell(request.Dir),
		Platforms:       request.Release.Pkg.Space.BuildPlatforms,
		Inputs:          inputs,
		Outputs:         resolveDeclaredOutputs(request),
		Permits:         AssignmentPermits{},
		DeadlineSeconds: resolveTaskDeadlineSeconds(c.Timeouts.Task),
		Limits:          c.Limits,
	}
}

func canonicalPackageDir(dir string) string {
	resolved, err := filepath.EvalSymlinks(dir)
	if err == nil {
		return resolved
	}
	return filepath.Clean(dir)
}

// resolveAssignmentStage is the stage an assignment of the generic kind names,
// and nothing for every other kind, whose kind already says what it runs.
func resolveAssignmentStage(kind string, request release.StageRequest) string {
	if kind != KindStage {
		return ""
	}
	return request.Stage
}

// resolveDeclaredOutputs is what a task is expected to produce: a build's
// declared roots, and nothing at all for a publication or a stage that
// produces no output set, which consume the bytes a build already produced
// and capture none of their own. A node asked for them would be describing a
// second, later version of an output set this run has already admitted.
func resolveDeclaredOutputs(request release.StageRequest) []string {
	if !request.Descriptor.IsProducingOutputs {
		return nil
	}
	return request.Release.Pkg.Space.BuildOutputs
}

// resolveTaskDeadlineSeconds is the bound every node holds one attempt to,
// stated in the assignment so that the two parties hold the same number.
//
// Every kind carries it, and that is the point. The orchestrator's wait
// decides when it stops expecting an answer; this decides when the work
// actually stops. A node that kept running past the run's own wait would be a
// machine holding a folder, a registry session and a capacity slot for a run
// that has already written the attempt off, and a run whose network went away
// cannot end anything at all: the only party that can is the one the work is
// on (§28.6).
func resolveTaskDeadlineSeconds(wait time.Duration) int {
	return int(wait / time.Second)
}

// watcher reads what one node wrote onto a branch of this run on its
// endpoint: the claim of a preflight probe the node took on.
type watcher struct {
	coordinator *Coordinator
	link        Link
	mailbox     *GitMailbox
}

// attemptState is one assignment this run offered, as a reply to it is held
// against it.
type attemptState struct {
	offered    string
	assignment *Assignment
}

// taskReply is one accepted message of an attempt together with the object it
// was read at.
//
// The object id travels beside the document rather than inside it because it
// is not the node's to state: what a result is read at is what the
// orchestrator fetched and proved to be on the branch, and a set of outputs
// admitted at an object a node named would be a set admitted at whatever that
// node pointed to.
//
// The kind distinguishes a claim, which starts the task clock, from its result.
type taskReply struct {
	kind   MessageKind
	result Result
	tip    ChainTip
	commit string
}

// readClaim verifies one claim and answers the reason it is not this
// attempt's. Nothing of its contents is used: what the claim says is that the
// work has started, and the object it was read at is what the run remembers.
func (w *watcher) readClaim(ctx context.Context, tip ChainTip, waiting *attemptState) RejectReason {
	document, err := w.mailbox.Read(ctx, tip, w.coordinator.Limits.MaxManifestBytes)
	if err != nil {
		if reason := RejectionReason(err); reason != "" {
			return reason
		}
		return ReasonUnreadable
	}
	var claim Claim
	if err := json.Unmarshal(document, &claim); err != nil {
		return ReasonUnreadable
	}
	offered := waiting.assignment.Header
	// A claim speaks the protocol of the assignment it answers: a run of a
	// distribution mode writes its probe's claim at the choreography
	// protocol, which the legacy version would refuse.
	if reason := CheckHeaderVersion(HeaderVersionCheck{Header: claim.Header,
		Binding: Binding{Node: w.link.Name, Branch: tip.Branch}, Now: time.Now(),
		Version: offered.Protocol}); reason != "" {
		return reason
	}
	if !IsTransitionLegal(tip.Previous, MessageClaim, PartyWorker) ||
		claim.Assignment != waiting.offered || tip.PreviousOID != waiting.offered ||
		claim.Kind != offered.Kind ||
		claim.Run != offered.Run || claim.Task != offered.Task ||
		claim.Attempt != offered.Attempt || claim.Generation != offered.Generation ||
		claim.PlanDigest != offered.PlanDigest {
		return ReasonReplay
	}
	return ""
}

// reportRejectedReply writes the one line a refused reply produces: the branch,
// the object and the reason, and never what the message said.
func (w *watcher) reportRejectedReply(tip ChainTip, reason RejectReason) {
	w.coordinator.Log.Warn().Str("worker", w.link.Name).Str("branch", tip.Branch).
		Str("commit", tip.OID).Str("reason", string(reason)).Str("code", CodeAuthority).
		Str("category", CategoryAuthority).Msg("result rejected")
}
