// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// Executing somebody else's stage frame.
//
// A node runs what it was given and resolves nothing of its own (§28.3). The
// commands, the folder, the shell and the computed environment all travel in
// the assignment; the one thing the node adds is its own environment, because
// that is where the secrets a static pair refers to live and it is the whole
// reason those pairs travel unresolved.
//
// Two rules hold over every command a task starts. It runs under worker
// authority, so a nested dispat inside a build script cannot start a release
// of its own however deeply it is nested; and it inherits no composed-workspace
// context from whatever started this node, because a node serving a task is
// not taking part in the workspace that node happens to sit in.

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"

	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/dispat/services/dispat/internal/script"
	"github.com/yohimik/kit/pkg/logger"
)

// workspaceContextPrefix is what a composed run carries to the commands it
// starts. A node serving somebody else's task strips it: the checkout it
// materialized is not the workspace whose context it inherited, and a nested
// dispat that believed otherwise would be reading another machine's layout.
const workspaceContextPrefix = "DISPAT_INTERNAL_WORKSPACE_"

// taskReportTimeout bounds the one write a finished task still owes its
// orchestrator, on a context detached from the run's own. A node asked to stop
// mid-task has already had its commands killed; reporting what became of them
// is the last thing it does, and it must not be cancelled by the same signal.
const taskReportTimeout = 30 * time.Second

const (
	taskTypedExportLogCodeKey                 = "code"
	taskCommandRefusedLogField                = "commandRefused"
	taskCommandNotStartedMessage              = "the task's command did not start: the task it waited for left processes not known stopped, or its deadline passed"
	taskTypedExportLogCategoryKey             = "category"
	taskTypedExportVerificationFailureMessage = "the task's typed prior exports could not be verified"
	taskFailedSweepNoOutputs                  = 0
	taskFailedSweepOutputLogKey               = "output"
	taskFailedSweepReasonLogKey               = "reason"
	taskFailedSweepPrivateExportOmitted       = "failed sweep did not capture a private file export; the value is omitted"
	taskPrivatePathOutside                    = false
	taskPrivatePathInside                     = true
	taskPrivatePathParent                     = ".."
	taskNoTypedExportValue                    = ""
	taskRequiresStoppedProcessGroup           = true
)

// taskOutcome is what running one frame produced, in the shape a result
// message states it.
type taskOutcome struct {
	status     string
	failedPart string
	// unsettledEffects keeps the accepted physical lease when a command's
	// owned process group could not be proved stopped.
	unsettledEffects bool
	// exit is the exit status of the command that failed the frame, 0 when
	// the failure was not a command's (an input, a deadline, a refusal).
	exit    int
	reason  OutputReason
	exports []plan.Output
	// Transport exports preserve literal values unless a successful v3
	// output capture proves that one names a declared-root-relative path.
	transportExports []ExportedValue
	strayWrites      int
	outputs          *OutputManifest
	// expectedTip is the object the attempt's terminal message is written on
	// top of, empty while that is still the claim. A publication moves the
	// branch twice before its commands run, so the lease its result is pushed
	// under has to be over what the handshake left there rather than over what
	// the node claimed.
	expectedTip string
	// isAnswered says this node has already written the attempt's terminal
	// message itself, which exactly one path does: a withdrawal it
	// acknowledged. The acknowledgement is what the orchestrator is waiting
	// for, so a result pushed after it would be a second terminal message on a
	// chain that allows one.
	isAnswered bool
	// release removes the task's checkout and folder, nil when there is
	// nothing to remove or the process group was not proved stopped. The
	// caller runs it after the reply is sent, whatever the reply was.
	release func()
}

// releaseCheckout removes what the task left on disk; it is safe to call
// more than once.
func (o taskOutcome) releaseCheckout() {
	if o.release != nil {
		o.release()
	}
}

// resolveTaskDeadline bounds one attempt by the wait its assignment states.
//
// The node enforces it rather than only the orchestrator, because the two are
// different promises: the orchestrator's wait decides when it stops expecting
// an answer, and this decides when the work actually stops. A node that kept
// running past the run's own wait would be a machine holding a folder, a
// registry session and a capacity slot that the run has already written off.
// Zero seconds is an assignment that states no bound, and the caller's context
// is then the only one.
func resolveTaskDeadline(ctx context.Context, seconds int) (context.Context, context.CancelFunc) {
	return resolveTaskDeadlineFrom(ctx, seconds, time.Time{})
}

// resolveTaskDeadlineFrom counts the deadline from since, or from now where
// since is zero.
func resolveTaskDeadlineFrom(ctx context.Context, seconds int, since time.Time) (context.Context, context.CancelFunc) {
	if seconds <= 0 {
		return context.WithCancel(ctx)
	}
	if since.IsZero() {
		return context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	}
	return context.WithDeadline(ctx, since.Add(time.Duration(seconds)*time.Second))
}

// runTask materializes the task's checkouts, runs its frame and answers what
// became of it.
//
// Nothing here fails the node. A frame that could not be prepared and a frame
// whose script exited non-zero are the same thing to the run that dispatched
// it: a task that did not succeed, reported as one, on a node that carries on
// serving.
func (w *Worker) runTask(ctx context.Context, task *claimedTask, log zerolog.Logger) (outcome taskOutcome) {
	assignment := task.assignment
	task.reportPhase(release.PartInputs, false)
	if assignment.Package == nil || assignment.Frame == nil || len(assignment.Repositories) == 0 {
		if outputLog := executionLogger(log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
			outputLog.Warn("the assignment describes no frame to run",
				logger.Str("code", CodeAuthority),
				logger.Str("category", CategoryAuthority))
		}
		return taskOutcome{status: StatusFailed}
	}
	dir := w.resolveTaskFolder(assignment)
	var checkout *Checkout
	defer func() {
		_, unsettled := task.commandEndState()
		if outcome.unsettledEffects || unsettled {
			return
		}
		// The checkout and its folder are removed once the caller has sent
		// what became of the task: nothing the reply carries is read from
		// them, and the removal no longer waits in front of it.
		removing := context.WithoutCancel(ctx)
		outcome.release = sync.OnceFunc(func() {
			// A start that stopped waiting for a discard of its folder
			// leaves the folder to that discard first.
			_ = w.waitDiscarded(removing, dir)
			w.removeTaskCheckout(gitx.WithRemovalOrder(removing, gitx.RemovalAfterSlot), checkout, dir, log)
		})
		// Deferred functions run while a panic unwinds too: the task carries
		// the release to recoverTask, which answerTask never reaches then.
		task.release = outcome.release
	}()
	// The task branch fetch brought the exact source commits as direct
	// Assignment parents. Their identities were verified before the claim.
	// A claim confirmed by its pending ref may have materialized them already.
	// One made ahead that failed is made again: it may have been made under a
	// context that is not the task's, as a continuation's checkout is.
	checkout, isAhead, err := task.ahead.wait(dir)
	isAheadFailed := isAhead && err != nil
	if isAhead && err == nil {
		if outputLog := executionLogger(log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(checkoutAheadUsedMessage)
		}
	} else if isAheadFailed {
		if outputLog := executionLogger(log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(checkoutAheadFailedMessage,
				logger.Err(err))
		}
		isAhead = false
	}
	if !isAhead {
		w.discardAhead(gitx.WithRemovalOrder(ctx, gitx.RemovalBeforeRetry), task.ahead)
		if isAheadFailed {
			// It may have failed on a folder an earlier process left, whose
			// worktree record outlives the folder the discard removed.
			w.worktreePrune.expire()
		}
		if err = w.waitDiscarded(ctx, dir); err == nil {
			checkout = w.newTaskCheckout(dir, log)
			err = checkout.Materialize(ctx, assignment.Repositories)
		}
	}
	if err != nil {
		if outputLog := executionLogger(log, logger.LevelError); outputLog.IsEnabled(logger.LevelError) {
			outputLog.Error("the task's checkouts could not be materialized",
				logger.Err(err),
				logger.Str("code", CodeIntegrity),
				logger.Str("category", CategoryIntegrity))
		}
		return taskOutcome{status: StatusFailed}
	}
	owner := ownerPathOf(assignment)
	installed, proofs, reason, err := w.installTaskInputs(ctx, task.tip.OID, assignment, checkout, dir, log)
	if err != nil {
		// No command of the stage has run, and none will: a prerequisite that
		// could not be verified is a prerequisite, not a build failure (§28.5).
		if outputLog := executionLogger(log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
			outputLog.Warn("the task's inputs could not be installed",
				logger.Err(err),
				logger.Str("reason", string(reason)),
				logger.Str("code", CodeIntegrity),
				logger.Str("category", CategoryIntegrity))
		}
		return taskOutcome{status: StatusFailed, failedPart: release.PartInputs, reason: reason}
	}
	if assignment.Protocol == ChoreographyProtocolVersion {
		assignment, err = rehomeVerifiedTaskExports(assignment, checkout, proofs)
		if err != nil {
			if outputLog := executionLogger(log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
				outputLog.Warn(taskTypedExportVerificationFailureMessage,
					logger.Err(err),
					logger.Str(taskTypedExportLogCodeKey, CodeIntegrity),
					logger.Str(taskTypedExportLogCategoryKey, CategoryIntegrity))
			}
			return taskOutcome{status: StatusFailed, failedPart: release.PartInputs,
				reason: ReasonOutputIdentity}
		}
	}
	if task.isCommandRefused || task.isHeldAhead && ctx.Err() != nil {
		// No command starts: a claim held ahead of a task whose process
		// group is not known stopped, or a deadline that passed while it
		// waited for that task (§28.3).
		if outputLog := executionLogger(log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
			outputLog.Warn(taskCommandNotStartedMessage,
				logger.Bool(taskCommandRefusedLogField, task.isCommandRefused))
		}
		return taskOutcome{status: StatusFailed, failedPart: release.PartInputs}
	}
	outcome = w.runFrame(ctx, taskFrameOptions{Task: task, Assignment: assignment,
		CheckoutRoot: checkout.root, Dir: checkout.Dir(owner, assignment.Package.Dir), Log: log})
	if outcome.unsettledEffects {
		return outcome
	}
	// The command returned and its process group is stopped: a panic from
	// here on leaves nothing running in the checkout. A claim held ahead of
	// the task may now start.
	task.markProcessGroupEnded()
	w.signalCommandEnd(task)
	outcome.strayWrites = checkout.CountStrayWrites(ctx, owner, formatDeclaredPaths(assignment))
	if outcome.status != StatusSucceeded {
		if assignment.Protocol == ChoreographyProtocolVersion && assignment.Kind == KindRun &&
			outcome.status == StatusFailed && ctx.Err() == nil {
			// A sweep configured to continue can consume a failed predecessor's
			// verified partial files. Preserve the command's failed status and
			// failing part even if collecting those files also fails.
			if len(assignment.Outputs) != taskFailedSweepNoOutputs {
				captured := w.captureTaskOutputs(ctx, assignment, checkout, installed, outcome, log)
				outcome.outputs = captured.outputs
			}
			root := checkout.Dir(owner, resolveCapturePath(assignment))
			outcome.transportExports = formatFailedSweepExports(failedSweepExportOptions{
				Outputs: outcome.exports, Assignment: assignment, SourceRoot: root,
				CheckoutRoot: checkout.root, Manifest: outcome.outputs, Log: log})
		}
		return outcome
	}
	outcome = w.captureTaskOutputs(ctx, assignment, checkout, installed, outcome, log)
	if outcome.status == StatusSucceeded && outcome.outputs != nil &&
		assignment.Protocol == ChoreographyProtocolVersion {
		root := checkout.Dir(owner, resolveCapturePath(assignment))
		outcome.transportExports = formatDeclaredTaskExports(outcome.exports, assignment, root)
	}
	return outcome
}

// formatFailedSweepExports retains scalar values and only makes a private
// path portable when the failed task captured the exact declared file. A
// private checkout is removed after this function returns, so an unproven
// path into it cannot be sent as a literal export to a later task.
type failedSweepExportOptions struct {
	Outputs      []plan.Output
	Assignment   Assignment
	SourceRoot   string
	CheckoutRoot string
	Manifest     *OutputManifest
	Log          zerolog.Logger
}

func formatFailedSweepExports(opts failedSweepExportOptions) []ExportedValue {
	plain := formatExports(opts.Outputs)
	typed := formatDeclaredTaskExports(opts.Outputs, opts.Assignment, opts.SourceRoot)
	portable := make([]ExportedValue, taskFailedSweepNoOutputs, len(plain))
	for index, value := range plain {
		ref := typed[index].DeclaredPath
		if ref != nil && manifestContainsDeclaredPath(opts.Manifest, ref.Root, ref.Relative) {
			portable = append(portable, typed[index])
			continue
		}
		if privateTaskPath(value.Value, opts.CheckoutRoot) {
			if outputLog := executionLogger(opts.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
				outputLog.Warn(taskFailedSweepPrivateExportOmitted,
					logger.Str(taskFailedSweepOutputLogKey, value.Name),
					logger.Str(taskFailedSweepReasonLogKey, string(ReasonOutputIdentity)))
			}
			continue
		}
		portable = append(portable, value)
	}
	return portable
}

func privateTaskPath(value, checkoutRoot string) bool {
	if !filepath.IsAbs(value) {
		return taskPrivatePathOutside
	}
	inside := func(root, candidate string) bool {
		relative, err := filepath.Rel(root, candidate)
		return err == nil && relative != taskPrivatePathParent && !strings.HasPrefix(relative, taskPrivatePathParent+string(filepath.Separator))
	}
	if inside(filepath.Clean(checkoutRoot), filepath.Clean(value)) {
		return taskPrivatePathInside
	}
	root, err := filepath.EvalSymlinks(checkoutRoot)
	if err != nil {
		return taskPrivatePathOutside
	}
	if inside(root, filepath.Clean(value)) {
		return taskPrivatePathInside
	}
	resolved, err := filepath.EvalSymlinks(value)
	if err != nil {
		parent, parentErr := filepath.EvalSymlinks(filepath.Dir(value))
		if parentErr != nil {
			return taskPrivatePathOutside
		}
		resolved = filepath.Join(parent, filepath.Base(value))
	}
	return inside(root, resolved)
}

func formatDeclaredTaskExports(outputs []plan.Output, assignment Assignment, sourceRoot string) []ExportedValue {
	exports := formatExports(outputs)
	// Shells may report a canonical spelling of a task folder created below
	// an OS symlink (macOS /var -> /private/var). Compare existing resolved
	// paths so a symlink leaving the declared root cannot become a typed ref.
	resolvedRoot, rootErr := filepath.EvalSymlinks(sourceRoot)
	for i := range exports {
		if rootErr != nil || !filepath.IsAbs(exports[i].Value) {
			continue
		}
		resolvedValue, err := filepath.EvalSymlinks(exports[i].Value)
		if err != nil {
			continue
		}
		ref, ok := release.IdentifyDeclaredOutputPath(resolvedValue, resolvedRoot, assignment.Outputs)
		if !ok {
			continue
		}
		exports[i].Value = taskNoTypedExportValue
		exports[i].DeclaredPath = &ExportedDeclaredPath{Repository: assignment.Package.Repository,
			Package: assignment.Package.Name, Root: ref.Root, Relative: ref.Relative}
	}
	return exports
}

// formatDeclaredPaths is where one task's declared output roots sit inside
// the repository that owns the package, which is the spelling a checkout's
// own status reports them under. A build's roots are inside the package
// folder, and a sweep task's are relative to the repository root already.
func formatDeclaredPaths(assignment Assignment) []string {
	declared := make([]string, 0, len(assignment.Outputs))
	base := assignment.Package.Dir
	if assignment.Kind == KindRun {
		base = ""
	}
	for _, root := range assignment.Outputs {
		declared = append(declared, path.Join(base, path.Clean(strings.TrimSuffix(root, "/"))))
	}
	return declared
}

// The folders one attempt owns under the node's own state folder.
const (
	taskWorkDir     = "tasks"
	taskCheckoutDir = "checkout"
)

// ownerPathOf is where the repository the package belongs to sits inside the
// checkout.
func ownerPathOf(assignment Assignment) string {
	for _, repository := range assignment.Repositories {
		if repository.Name == assignment.Package.Repository {
			return repository.Path
		}
	}
	return "."
}

type taskFrameOptions struct {
	CheckoutRoot string
	Task         *claimedTask
	Assignment   Assignment
	Dir          string
	Log          zerolog.Logger
}

// runFrame runs the three sequences of one stage frame in order, each
// fail-fast, and answers at the first one that did not succeed.
//
// The exports accumulate across the three exactly as they do at home: a hook
// that exported a value before the stage's own script ran is a hook whose
// value that script reads, so the environment is rebuilt for each sequence
// from what the ones before it produced.
func (w *Worker) runFrame(ctx context.Context, opts taskFrameOptions) (outcome taskOutcome) {
	task, assignment, dir, log := opts.Task, opts.Assignment, opts.Dir, opts.Log
	task.markBetweenCommandSequences(true)
	if err := assignment.Frame.checkRuntimes(); err != nil {
		if outputLog := executionLogger(log, logger.LevelError); outputLog.IsEnabled(logger.LevelError) {
			outputLog.Error(assignmentRuntimeError,
				logger.Err(err))
		}
		return taskOutcome{status: StatusFailed, failedPart: release.PartInputs}
	}
	var group *release.GroupExecution
	lastPart := release.PartInputs
	if assignment.Frame.hasSpans() {
		// The frame owns one worker execution slot across every part, including
		// plain hook commands and members that outlive a settlement decision.
		group = release.NewGroupExecution(1)
		defer func() {
			group.Wait()
			if group.IsUnsettled() {
				if task != nil {
					w.closeCommandEnd(task, true)
				}
				outcome.status = StatusFailed
				outcome.unsettledEffects = true
				if outcome.failedPart == "" {
					outcome.failedPart = lastPart
				}
			}
		}()
	}
	mappings := workerOutputPathMappings(assignment, dir)
	// carried is everything the run had exported before this frame plus
	// everything the frame exports, which is what the scripts read; produced is
	// this frame's own, which is what travels back.
	carried := &plan.Release{Outputs: formatOutputs(assignment.Exports)}
	produced := &plan.Release{}
	stage := resolveFrameStage(assignment)
	for _, part := range []struct {
		name     string
		stage    string
		commands []string
		spans    []model.ScriptSpan
	}{
		{release.PartBefore, "before" + formatStageTitle(stage), assignment.Frame.Before, assignment.Frame.BeforeSpans},
		{release.PartCommands, stage, assignment.Frame.Commands, assignment.Frame.CommandSpans},
		{release.PartAfter, "post" + formatStageTitle(stage), assignment.Frame.After, assignment.Frame.AfterSpans},
	} {
		if group.IsUnsettled() {
			return taskOutcome{status: StatusFailed, failedPart: lastPart, unsettledEffects: true, exports: produced.Outputs}
		}
		task.reportPhase(part.name, false)
		if len(part.commands) == 0 && len(part.spans) == 0 {
			continue
		}
		lastPart = part.name
		// Cancellation reports whether commands actually started, so the
		// phase is recorded before the first process begins.
		task.reportPhase(part.name, part.name == release.PartCommands)
		runtime := assignment.Frame.Runtime
		switch part.name {
		case release.PartBefore:
			runtime = assignment.Frame.BeforeRuntime
		case release.PartAfter:
			runtime = assignment.Frame.AfterRuntime
		}
		var runner script.Runnerx = &script.ShellRunner{Shell: assignment.Shell, Log: log, RequireStoppedGroup: taskRequiresStoppedProcessGroup}
		if runtime != nil && runtime.Type == public.RuntimeDocker {
			docker := script.NewDockerRuntime(opts.CheckoutRoot, *runtime, assignment.Shell, log)
			docker.IsolateBuilder()
			runner = docker
		}
		sequence := release.Sequence{
			Runner:         runner,
			Dir:            dir,
			Stage:          part.stage,
			Commands:       part.commands,
			ScriptGroups:   part.spans,
			GroupExecution: group,
			Env:            w.formatTaskEnv(assignment, part.stage, carried, mappings...),
			Log:            log.With().Str("package", assignment.Package.Name).Str("stage", part.stage).Logger(),
			FailFast:       true,
		}
		if outputLog := executionLogger(log, logger.LevelInfo); outputLog.IsEnabled(logger.LevelInfo) {
			outputLog.Info("stage started",
				logger.Str("stage", part.stage),
				logger.Int("commands", len(part.commands)))
		}
		// The node waits on this command, so its folders are made now.
		w.makeObjectFoldersAtFirstCommand()
		exported, err := w.runClaimCommandSequence(ctx, task, sequence, assignment.Package.Name+":"+part.stage)
		release.RemapCapturedOutputs(exported, mappings)
		release.MergeOutputs(carried, exported)
		release.MergeOutputs(produced, exported)
		if group.IsUnsettled() && err == nil {
			err = script.ErrProcessGroupUnsettled
		}
		if err == nil {
			continue
		}
		if outputLog := executionLogger(log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
			outputLog.Warn("stage failed",
				logger.Err(err),
				logger.Str("stage", part.stage),
				logger.Str("part", part.name))
		}
		return taskOutcome{status: StatusFailed, failedPart: part.name, exit: resolveExitStatus(err),
			unsettledEffects: errors.Is(err, script.ErrProcessGroupUnsettled),
			exports:          produced.Outputs}
	}
	return taskOutcome{status: StatusSucceeded, exports: produced.Outputs}
}

// markBetweenCommandSequences changes the live state consulted by admission,
// without changing the sticky progress used by cancellation and recovery.
func (t *claimedTask) markBetweenCommandSequences(isBetween bool) {
	if t == nil || t.commandEnd == nil {
		return
	}
	t.slotMu.Lock()
	t.isBetweenCommandSequences = isBetween
	t.slotMu.Unlock()
}

func (w *Worker) runClaimCommandSequence(ctx context.Context, task *claimedTask, sequence release.Sequence, source string) ([]plan.Output, error) {
	if task == nil || task.commandEnd == nil {
		return sequence.RunCollectingOutputs(ctx, source)
	}
	task.markBetweenCommandSequences(false)
	defer task.markBetweenCommandSequences(true)
	_, _, isStarted := task.readProgress()
	if isStarted {
		w.notifyClaimAheadOnCommandStart()
	}
	return sequence.RunCollectingOutputs(ctx, source)
}

// resolveExitStatus is the exit status of the command behind a frame failure,
// so that the run hears "exit 1" for a script that failed and not the zero of
// a field nobody filled. A failure that was not a command's, a script the
// shell could not start or a context ended by the node, has none and reads
// as 0.
func resolveExitStatus(err error) int {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return 0
}

// resolveFrameStage is the stage the scripts of one assignment believe they
// are running.
//
// A preparation runs a package's build frame, so its scripts read
// DISPAT_STAGE=build and its hooks are beforeBuild and postBuild: the frame is
// the package's own and a script must not be able to tell whether the run that
// asked for it is releasing the package. The kind is the run's word for why it
// asked, and it stays on the assignment, the branch and the log, where it
// describes the work rather than the environment. A sweep task reads
// `run:<script>`, which is what the same script reads when a sweep runs it on
// one machine.
func resolveFrameStage(assignment Assignment) string {
	switch assignment.Kind {
	case KindPrepare:
		return KindBuild
	case KindRun:
		return KindRun + ":" + assignment.Script
	case KindStage:
		return assignment.Stage
	default:
		return assignment.Kind
	}
}

// isStageName reports whether a generic frame names a stage it can run under:
// a word of letters, which is every name a stage has.
func isStageName(stage string) bool {
	if stage == "" {
		return false
	}
	for _, r := range stage {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') {
			return false
		}
	}
	return true
}

// formatStageTitle renders a stage name as it appears inside a hook name, so
// that DISPAT_STAGE on a node carries the same word it carries at home.
func formatStageTitle(stage string) string {
	if stage == "" {
		return ""
	}
	return strings.ToUpper(stage[:1]) + stage[1:]
}

// formatTaskEnv is the environment one sequence of a task runs under.
//
// The order is what makes it dependable. The configuration's own pairs are
// expanded here, from this node's environment, and placed first, so a computed
// DISPAT_* variable always wins a name clash; then this node's authority,
// which nothing may override; then the blanking of the workspace context this
// process may have inherited from whoever started it.
func (w *Worker) formatTaskEnv(assignment Assignment, stage string, carried *plan.Release,
	mappings ...release.OutputPathMapping) []string {
	computed := append(append([]string{}, assignment.Env...), "DISPAT_STAGE="+stage)
	computed = append(computed, carried.OutputVars()...)
	computed = release.RemapOutputEnvironment(computed, mappings)
	env := release.StaticEnv(assignment.StaticEnv, computed)
	env = append(env, FormatWorkerAuthorityEnv(w.Node)...)
	return append(env, formatInheritedBlanks(os.Environ())...)
}

func workerOutputPathMappings(assignment Assignment, dir string) []release.OutputPathMapping {
	if assignment.Package == nil || assignment.Package.SourceDir == "" ||
		len(assignment.Package.OutputRoots) == 0 {
		return nil
	}
	return []release.OutputPathMapping{{SourceRoot: assignment.Package.SourceDir,
		TaskRoot: canonicalPackageDir(dir), Roots: assignment.Package.OutputRoots}}
}

// formatInheritedBlanks empties the composed-workspace variables this process
// inherited, one pair per name that is actually set.
//
// Emptying rather than removing, because a child's environment is this
// process's own plus what is appended to it: an empty value is what every
// reader of these variables treats as absent, and it is the only way to unset
// an inherited name without rebuilding the environment of a process that has
// already started.
func formatInheritedBlanks(environ []string) []string {
	var blanks []string
	for _, pair := range environ {
		name, _, _ := strings.Cut(pair, "=")
		if strings.HasPrefix(name, workspaceContextPrefix) {
			blanks = append(blanks, name+"=")
		}
	}
	return blanks
}

// clearTaskDir removes one attempt's folder, whatever became of the attempt.
func (w *Worker) clearTaskDir(dir string, log zerolog.Logger) {
	if err := os.RemoveAll(dir); err != nil {
		if outputLog := executionLogger(log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
			outputLog.Warn("a task folder was not removed",
				logger.Err(err),
				logger.Str("code", CodeTransportRetained),
				logger.Str("category", CategoryTransportCleanup))
		}
		return
	}
	if outputLog := executionLogger(log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug("task folder removed")
	}
}

// formatOutputs turns transported export values into the plan's own, which is
// the shape every rule about them is written against.
func formatOutputs(exports []ExportedValue) []plan.Output {
	outputs := make([]plan.Output, 0, len(exports))
	for _, export := range exports {
		outputs = append(outputs, plan.Output{Name: export.Name, Value: export.Value, Source: export.Source})
	}
	return outputs
}

// formatExports is formatOutputs the other way round: what a node reports back
// about the values its frame exported.
func formatExports(outputs []plan.Output) []ExportedValue {
	exports := make([]ExportedValue, 0, len(outputs))
	for _, output := range outputs {
		exports = append(exports, ExportedValue{Name: output.Name, Value: output.Value, Source: output.Source})
	}
	return exports
}
