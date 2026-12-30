package integration

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	objectWriterInProcessMessage = "git object written in process"
	objectWriterLeftToGitMessage = "transport objects are written by a git process"
	objectWriterGitCommand       = "unpack-objects"
	// objectWriterStorePattern is the question where the store keeps its
	// objects, which a run asks once, right before it writes the first one.
	objectWriterStorePattern = "*rev-parse*--git-path objects*"
	// objectWriterOfferPattern is the first node's offer of a task, armed by
	// the push of the run's graph, whose tasks no push offers before.
	objectWriterOfferPattern = "*push*dispat-task-*"
	objectWriterGraphPattern = "*push*dispat-graph-*"
	// objectWriterClaimLookupFormat is the listing of one task's branch that
	// opens the first node's decision on a claim of that task, before the
	// decision writes anything. A task's branch ends in the hex of the first
	// bytes of its id's SHA-256.
	objectWriterClaimLookupFormat = "*ls-remote --heads*refs/heads/dispat-task-*-%s"
	objectWriterTaskHashBytes     = 16
	// objectWriterFirstOnlyTask is the propagate stage of app, the one task of
	// the workspace that the first node claims for itself; it does not wait
	// for any build, so it is ready as the run starts.
	objectWriterFirstOnlyTask = "app:0:"
	// objectWriterDelegatedTask is the build of assets, the task the worker
	// claims first.
	objectWriterDelegatedTask = "assets:1:"
	objectWriterFanOutFolders = 256
	objectWriterHoldWait      = 30 * time.Second
	objectWriterHoldPoll      = 25 * time.Millisecond
	objectWriterRunWait       = 120 * time.Second
	// objectWriterGateSuffix names the file a waiting script looks for,
	// beside the log every script of the fixture appends to.
	objectWriterGateSuffix     = ".resumed"
	objectWriterStartedSuffix  = ".started"
	objectWriterJoinedMessage  = "choreographer joined run"
	objectWriterDrainMessage   = "worker could not settle its signed membership drain"
	objectWriterStoppedMessage = "worker stopped"
	// objectWriterVersionStage is a propagate stage script that holds app's
	// until the scenario lets it end, and says when it started, beside the log
	// every script of the fixture appends to. It records no run.
	objectWriterVersionStage  = "hold-app-version"
	objectWriterVersionScript = `if [ "$DISPAT_PACKAGE" = app ]; then : > "$DISPAT_IT_EXECUTION_LOG` +
		objectWriterStartedSuffix + `"; while [ ! -f "$DISPAT_IT_EXECUTION_LOG` + objectWriterGateSuffix +
		`" ]; do sleep 0.1; done; fi`
	objectWriterFinalityFailedMessage = "first-only task finality could not be persisted"
	objectWriterUnclosedMessage       = "coordination branches were not closed"
	objectWriterRetainedMessage       = "first-node run identity remains for reconciliation"
	// objectWriterClosingRefusal is the answer to a claim that reaches a first
	// node whose close could not write its stop fence.
	objectWriterClosingRefusal = "claim reached a closing first node before its stop fence was written"
	// objectWriterUnsettledResultCode is a node's report of a result it could
	// not hand over.
	objectWriterUnsettledResultCode = "E229"
	// objectWriterFailure is an object the store did not take: its kind, its
	// id and the store.
	objectWriterFailure = `writing the (blob|tree|commit) object [0-9a-f]{40} into .*objects`
	// objectWriterWorkerTask is the build of the single-package rig, which
	// only the node runs.
	objectWriterWorkerTask    = "core:1:"
	objectWriterCancelSeconds = 20
	// objectWriterPreparedMessage is the first node's debug line once a ready
	// task's preparation is durable.
	objectWriterPreparedMessage   = "a ready task's inputs were prepared before its first proposal"
	objectWriterClaimAcceptedKind = "claim-accepted"
	// objectWriterUnstoredDecisionMessage is the first node's stop on a
	// node's claim whose decision its store refused.
	objectWriterUnstoredDecisionMessage = "the decision on a node's claim could not be stored; the run stops"
	objectWriterUnsettledMessage        = "a proposal was not settled; the node submits it again"
	objectWriterUnservedMessage         = "the mailbox could not be served"
	objectWriterUnservedRepeatsMessage  = "the mailbox could not be served again for the same cause"
	objectWriterRepeatsField            = "suppressedRepeats"
	// objectWriterUnservedRepeats is how many repeats of its failed polls
	// the node logs before the scenario stops it.
	objectWriterUnservedRepeats    = 2
	objectWriterAfterRunEndMessage = "a proposal was not decided because the run has ended"
	objectWriterHeldSlotMessage    = "the node watches the leases an earlier process left held until the first node signs their end, or until the node stops"
	// The broker reports the repeated write failure before it judges the
	// receipt. The earlier claim openings and receipt queries use the same
	// Git arguments, so their order cannot identify the judgment.
	objectWriterRepeatedRefusalMessage = "the store refused the decision on a node's claim again; " +
		"the run stops if it still refuses after the span"
	objectWriterVerdictOutputFile   = "orchestrator.stdout"
	objectWriterVerdictRecoveryFile = "store-restored"
	// objectWriterRefusedMessage is the first node's warning when its store
	// refuses the decision on a node's claim the first time, and
	// objectWriterUnjudgedMessage its debug line when the lookup after a
	// lasting refusal cannot prove that nothing was decided.
	objectWriterRefusedMessage = "the store refused the decision on a node's claim; " +
		"the node submits it again, and the run stops if the store still refuses it after the span"
	objectWriterUnjudgedMessage = "a node's claim whose decision was not stored stays unsettled; the node submits it again"
	// objectWriterRefusedForField is how long the store had refused the
	// claim when the first node stopped the run, in milliseconds.
	objectWriterRefusedForField = "refused_for"
)

// objectWriterCauseObjects finds what a node leaves out of a failure's cause
// when it compares two: object ids and digests.
var objectWriterCauseObjects = regexp.MustCompile(`\b(?:[0-9a-f]{40}|[0-9a-f]{64})\b`)

// objectWriterObjectID is one object id.
var objectWriterObjectID = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// assertRefusedOnceBeforeTheStop: the first node warned once that its store
// refused the decision on the node's claim of the build, naming its store
// and the message's commit, answered that claim as unsettled until the store
// had refused it for harness.RefusedDecisionSpan, and stopped only after
// that.
func assertRefusedOnceBeforeTheStop(t *testing.T, res harness.RunResult, root string) {
	t.Helper()
	refused, unsettled, stopAt := []harness.Event{}, []int{}, -1
	var stop harness.Event
	for index, event := range executionEvents(res) {
		switch event.Str("message") {
		case objectWriterRefusedMessage:
			refused = append(refused, event)
		case objectWriterUnsettledMessage:
			unsettled = append(unsettled, index)
		case objectWriterUnstoredDecisionMessage:
			stopAt, stop = index, event
		}
	}
	require.Len(t, refused, 1, "the first refusal is warned of once\nstdout:\n%s", res.Stdout)
	assert.Equal(t, "warn", refused[0].Str("level"))
	assert.Equal(t, objectWriterWorkerTask, refused[0].Str("task"))
	assert.Contains(t, refused[0].Str("store"), root, "the warning names the store")
	assert.Regexp(t, objectWriterObjectID, refused[0].Str("object"), "the warning names the message's commit")
	require.NotEmpty(t, unsettled, "the refusals before the span are answered as unsettled\nstdout:\n%s", res.Stdout)
	assert.Less(t, unsettled[len(unsettled)-1], stopAt, "no proposal is said to be submitted again after the stop")
	refusedFor, isDuration := stop[objectWriterRefusedForField].(float64)
	require.True(t, isDuration, "the stop says how long the store refused\nstdout:\n%s", res.Stdout)
	assert.GreaterOrEqual(t, refusedFor, float64(harness.RefusedDecisionSpan.Milliseconds()),
		"the run stopped once the store had refused for the span")
}

// blockObjectStore has the object store of a Git folder refuse every object
// that is not in it yet, to any user, until the answered function runs: a
// file where a fan-out folder belongs does that also for a test that runs as
// root. The objects the store has move into a pack first, which leaves hardly
// a fan-out folder in the way.
func blockObjectStore(t *testing.T, gitDir string) func() {
	t.Helper()
	bareGit(t, gitDir, "repack", "-a", "-d", "-k", "-q")
	var files []string
	for index := range objectWriterFanOutFolders {
		path := filepath.Join(gitDir, "objects", fmt.Sprintf("%02x", index))
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if os.IsExist(err) {
			continue
		}
		require.NoError(t, err)
		require.NoError(t, file.Close())
		files = append(files, path)
	}
	return func() {
		for _, path := range files {
			require.NoError(t, os.Remove(path))
		}
	}
}

// assertNoTemporaryObjects: a write that failed left no file of its own.
func assertNoTemporaryObjects(t *testing.T, gitDir string) {
	t.Helper()
	strays, err := filepath.Glob(filepath.Join(gitDir, "objects", "*", "tmp_obj_*"))
	require.NoError(t, err)
	assert.Empty(t, strays)
}

// countObjectWrites is how one process stored its transport messages: the
// objects it wrote itself, the messages it handed to a Git process, and the
// levels of the lines that say why, with the last reason.
func countObjectWrites(res harness.RunResult) (inProcess, byGit int, reasons []string, reason string) {
	for _, event := range executionEvents(res) {
		switch event.Str("message") {
		case objectWriterInProcessMessage:
			inProcess++
		case objectWriterLeftToGitMessage:
			reasons = append(reasons, event.Str("level"))
			reason = event.Str("error")
		case "git":
			if strings.Contains(fmt.Sprint(event["args"]), objectWriterGitCommand) {
				byGit++
			}
		}
	}
	return inProcess, byGit, reasons, reason
}

// TestExecutionStoresMessagesWithoutAGitProcess: a distributed release stores
// every signed message of its run itself, on the first node and on the
// worker, and Git accepts every object of both stores and of the mailbox.
// Under a setting that says how Git stores objects, the same release leaves
// every message to Git and says why.
func TestExecutionStoresMessagesWithoutAGitProcess(t *testing.T) {
	for name, row := range map[string]struct {
		env     []string
		isByGit bool
	}{
		"by default": {},
		"with synced objects": {isByGit: true, env: []string{"GIT_CONFIG_COUNT=1",
			"GIT_CONFIG_KEY_0=core.fsync", "GIT_CONFIG_VALUE_0=loose-object"}},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newExecutionRig(t, func(cfg *models.File) {
				cfg.LogLevel = "trace"
				cfg.Scripts["build"] = models.Script{executionRecordingScript}
				cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator)
			})
			workerConfig := executionWorkerConfig(rig.mailbox)
			workerConfig.LogLevel = "trace"
			worker := rig.startWorker(workerConfig, 0, row.env...)

			res := rig.release(row.env...)
			reply := stopAll(t, []*executionWorker{worker})[0]

			require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
			assert.Equal(t, []string{"core@0.1.0"}, rig.repo.TagList())
			for role, result := range map[string]harness.RunResult{"first node": res, "worker": reply} {
				inProcess, byGit, reasons, reason := countObjectWrites(result)
				if row.isByGit {
					assert.Zero(t, inProcess, role)
					assert.Positive(t, byGit, role)
					require.Len(t, reasons, byGit, "%s: each message left to Git says why", role)
					assert.Equal(t, "debug", reasons[0], "%s: the store is left to Git", role)
					assert.NotContains(t, reasons[1:], "debug", "%s: and that is said once", role)
					assert.Contains(t, reason, "core.fsync", role)
					continue
				}
				assert.Positive(t, inProcess, role)
				assert.Zero(t, byGit, role)
				assert.Empty(t, reasons, role)
			}
			rig.repo.Git("fsck", "--strict", "--no-dangling")
			bareGit(t, rig.mailbox, "fsck", "--strict", "--no-dangling")
			caches, err := filepath.Glob(filepath.Join(worker.stateDir, executionNode, "cache", "*.git"))
			require.NoError(t, err)
			require.Len(t, caches, 1)
			bareGit(t, caches[0], "fsck", "--strict", "--no-dangling")
		})
	}
}

// TestExecutionUnstorableMessageStopsTheRun: the first node's object store
// stops accepting new objects before the first message of the run. Storing it
// fails with the object and the store it was for, and nothing is built,
// tagged or left half-written.
func TestExecutionUnstorableMessageStopsTheRun(t *testing.T) {
	rig := newExecutionRig(t, func(cfg *models.File) {
		cfg.Execution.Timeouts = &models.ExecutionTimeoutsConfig{Preflight: 10}
	})
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 0)
	gate := harness.NewGitFault(t, harness.GitFault{Pattern: objectWriterStorePattern, Nth: 1, Hold: true})
	run := rig.repo.StartReleaseEnv(rig.env(gate.Env()...), "release", "--return-endpoint", rig.returnURL)
	isHeld := assert.Eventually(t, gate.IsHeld, objectWriterHoldWait, objectWriterHoldPoll)
	gitDir := filepath.Join(rig.repo.Root, ".git")
	blockObjectStore(t, gitDir)
	gate.Resume()
	res := run.Wait()
	stopAll(t, []*executionWorker{worker})

	require.True(t, isHeld)
	require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.Regexp(t, objectWriterFailure, res.Stdout, "stderr:\n%s", res.Stderr)
	assert.Equal(t, 0, buildRuns(rig.repo), "no stage ran")
	assert.Empty(t, rig.repo.TagList(), "nothing was tagged")
	assertNoTemporaryObjects(t, gitDir)
}

// TestExecutionUnstorableClaimDecisionStopsTheRun: the first node's object
// store stops accepting new objects while it offers the first task, so the
// decision that accepts its own claim cannot be stored. The claim has no
// durable receipt, and the task it is for never starts. The node has joined
// the run by then, and the first node ends without a store to sign the run's
// end in. So the node serves until it is asked to stop, and then exits with
// the membership that no first node is left to settle.
//
// The first node's own claim and its offer of the first delegated task start
// together, and either may reach the ledger first. The claim is held before
// its decision writes anything, so that the store is blocked before it
// whichever comes first: a claim decided before the block would run its task
// and fail on the task's finality instead.
func TestExecutionUnstorableClaimDecisionStopsTheRun(t *testing.T) {
	rig := newExecutionFaultWorkspace(t)
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 0)
	gate, ownClaim := harness.NewGitFaultChain(t,
		harness.GitFault{Pattern: objectWriterOfferPattern, ArmAfter: objectWriterGraphPattern, Nth: 1, Hold: true},
		harness.GitFault{Pattern: objectWriterClaimLookup(objectWriterFirstOnlyTask),
			ArmAfter: objectWriterGraphPattern, Nth: 1, Hold: true})
	defer ownClaim.Resume()
	run := rig.repo.StartReleaseEnv(rig.env(gate.Env()...), "release", "--return-endpoint", rig.returnURL)
	isHeld := assert.Eventually(t, gate.IsHeld, objectWriterHoldWait, objectWriterHoldPoll)
	isJoined := assert.Eventually(t, func() bool {
		stdout, _ := worker.proc.CapturedOutput()
		return strings.Contains(stdout, objectWriterJoinedMessage)
	}, objectWriterHoldWait, objectWriterHoldPoll)
	gitDir := filepath.Join(rig.repo.Root, ".git")
	blockObjectStore(t, gitDir)
	ownClaim.Resume()
	gate.Resume()
	res := run.WaitFor(objectWriterRunWait)
	reply := stopAll(t, []*executionWorker{worker})[0]

	require.True(t, isHeld)
	require.True(t, isJoined, "stdout:\n%s\nstderr:\n%s", reply.Stdout, reply.Stderr)
	require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.Contains(t, res.Stdout, "has no durable receipt after persistence error")
	assert.Regexp(t, objectWriterFailure, res.Stdout)
	assert.Empty(t, rig.runs(), "no stage ran anywhere")
	assert.Empty(t, executionReleasedPackages(res), "nothing was published")
	assert.Equal(t, 1, reply.Code, "the node reports the membership it could not settle\nstdout:\n%s\nstderr:\n%s",
		reply.Stdout, reply.Stderr)
	assert.Contains(t, reply.Stdout, objectWriterDrainMessage)
	assert.Equal(t, "signal", findStopReason(reply), "the node served until it was asked to stop\nstdout:\n%s", reply.Stdout)
	assertNoTemporaryObjects(t, gitDir)
	assert.Positive(t, ownClaim.Matches(), "the first node decided its own claim after the store was blocked")
}

// TestExecutionUnstorableFinalityRefusesAClaimDuringTheClose: the first node's
// object store stops accepting new objects while the first node runs its own
// task, and a worker's claim of a delegated task waits at the first node. The
// task's finality is the first write the store refuses: the run stops, and its
// close cannot write the stop fence. The claim, let through once the close has
// begun, is refused as closing without a ledger write, so it has no receipt
// and its task never starts. The release exits 1 and keeps its lock and its
// run identity for reconciliation. The node, which joined the run, serves
// until it is asked to stop and exits with the membership no first node is
// left to settle.
func TestExecutionUnstorableFinalityRefusesAClaimDuringTheClose(t *testing.T) {
	rig := newExecutionWorkspace(t, recordingBuild, executionOneWorker, func(cfg *models.File) {
		cfg.Execution.Timeouts.Task = executionFaultTaskTimeout
		cfg.Execution.Timeouts.Cancel = 20
		cfg.Scripts[objectWriterVersionStage] = models.Script{objectWriterVersionScript}
		space := cfg.Spaces["libs"]
		space.Flow.Version = []string{objectWriterVersionStage}
		// A version script reads the versions app picks up, so app's version
		// stage would wait for its providers' publishes, after every build.
		// Providers that block their consumers let it read the planned ones
		// and start with the run, beside the worker's first claim.
		isBlocking := true
		space.IsBuildWaitingPublish = &models.StageRelation{Build: models.StageWaitBuild, IsBlocking: &isBlocking}
		cfg.Spaces["libs"] = space
	})
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 0)
	claim := harness.NewGitFault(t, harness.GitFault{Pattern: objectWriterClaimLookup(objectWriterDelegatedTask),
		ArmAfter: objectWriterGraphPattern, Nth: 1, Hold: true})
	defer claim.Resume()
	defer func() { _ = os.WriteFile(rig.builds+objectWriterGateSuffix, nil, 0o600) }()
	run := rig.repo.StartReleaseEnv(rig.env(claim.Env()...), "release", "--return-endpoint", rig.returnURL)
	isRunning := assert.Eventually(t, func() bool {
		_, err := os.Stat(rig.builds + objectWriterStartedSuffix)
		return err == nil
	}, objectWriterHoldWait, objectWriterHoldPoll)
	isHeld := assert.Eventually(t, claim.IsHeld, objectWriterHoldWait, objectWriterHoldPoll)
	isJoined := assert.Eventually(t, func() bool {
		stdout, _ := worker.proc.CapturedOutput()
		return strings.Contains(stdout, objectWriterJoinedMessage)
	}, objectWriterHoldWait, objectWriterHoldPoll)
	gitDir := filepath.Join(rig.repo.Root, ".git")
	blockObjectStore(t, gitDir)
	require.NoError(t, os.WriteFile(rig.builds+objectWriterGateSuffix, nil, 0o600))
	isClosing := assert.Eventually(t, func() bool {
		stdout, _ := run.CapturedOutput()
		return strings.Contains(stdout, objectWriterUnclosedMessage)
	}, objectWriterHoldWait, objectWriterHoldPoll)
	claim.Resume()
	res := run.WaitFor(objectWriterRunWait)
	reply := stopAll(t, []*executionWorker{worker})[0]

	require.True(t, isRunning, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	require.True(t, isHeld)
	require.True(t, isJoined, "stdout:\n%s\nstderr:\n%s", reply.Stdout, reply.Stderr)
	require.True(t, isClosing, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.Contains(t, res.Stdout, objectWriterFinalityFailedMessage)
	assert.Regexp(t, objectWriterFailure, res.Stdout)
	assert.Contains(t, res.Stdout, objectWriterClosingRefusal, "the held claim is refused as closing")
	assert.NotContains(t, res.Stdout, "has no durable receipt after persistence error",
		"no claim of the first node's own is decided after the store was blocked")
	assert.Empty(t, rig.runs(), "no stage ran anywhere")
	assert.Empty(t, executionReleasedPackages(res), "nothing was published")
	assert.True(t, remoteHoldsLock(t, rig.origin), "the release keeps its lock for reconciliation")
	assert.Contains(t, res.Stdout, objectWriterRetainedMessage)
	assert.Equal(t, 1, reply.Code, "the node reports the membership it could not settle\nstdout:\n%s\nstderr:\n%s",
		reply.Stdout, reply.Stderr)
	assert.Contains(t, reply.Stdout, objectWriterDrainMessage)
	assert.Equal(t, "signal", findStopReason(reply), "the node served until it was asked to stop\nstdout:\n%s", reply.Stdout)
	assertNoTemporaryObjects(t, gitDir)
}

// objectWriterWorkerClaim is one release of the single-package rig whose
// build only the node runs, held where the first node opens its decision on
// the node's claim of the build. The store is blocked once the build's
// preparation is durable and the node has joined, so the decision is the
// first write it refuses whichever of claim and preparation came first.
type objectWriterWorkerClaim struct {
	rig     *executionRig
	worker  *executionWorker
	run     *harness.Proc
	gitDir  string
	unblock func()
	// next is the fault chained behind the hold, when the scenario has one.
	next *harness.GitFault
}

// newObjectWriterWorkerRig is the single-package rig whose build only the
// node runs.
func newObjectWriterWorkerRig(t *testing.T) *executionRig {
	t.Helper()
	return newExecutionRig(t, func(cfg *models.File) {
		cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator)
		cfg.Scripts["build"] = models.Script{executionRecordingScript}
		cfg.Execution.Timeouts.Task = executionFaultTaskTimeout
		cfg.Execution.Timeouts.Cancel = objectWriterCancelSeconds
	})
}

// startObjectWriterWorkerClaim starts the release on a build of span, one of
// harness.RefusedDecisionSpanLDFlag and harness.ImmediateRefusedDecisionLDFlag,
// with next chained behind
// the fault that holds the listing opening the decision on the node's claim,
// blocks the first node's store once the hold is met, and lets the decision
// go on.
func startObjectWriterWorkerClaim(t *testing.T, span string, next ...harness.GitFault) objectWriterWorkerClaim {
	t.Helper()
	rig := newObjectWriterWorkerRig(t)
	rig.repo.UseBinary(harness.BuildVariant(t, span))
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 0)
	hold := harness.GitFault{Pattern: objectWriterClaimLookup(objectWriterWorkerTask),
		ArmAfter: objectWriterGraphPattern, Nth: 1, Hold: true}
	scenario := objectWriterWorkerClaim{rig: rig, worker: worker, gitDir: filepath.Join(rig.repo.Root, ".git")}
	gate := harness.NewGitFault(t, hold)
	if len(next) != 0 {
		gate, scenario.next = harness.NewGitFaultChain(t, hold, next[0])
	}
	t.Cleanup(gate.Resume)
	flags := []string{"release", "--return-endpoint", rig.returnURL, "--log-level", "debug"}
	var stdoutPath string
	if scenario.next != nil {
		stdoutPath = scenario.next.WhileOutput.File
		flags = append(flags, "--log-format", "json")
	}
	scenario.run = rig.repo.StartReleaseEnvRecordingOutput(stdoutPath, rig.env(gate.Env()...), flags...)
	isHeld := assert.Eventually(t, gate.IsHeld, objectWriterHoldWait, objectWriterHoldPoll)
	isPrepared := assert.Eventually(t, func() bool {
		stdout, _ := scenario.run.CapturedOutput()
		return strings.Contains(stdout, objectWriterPreparedMessage)
	}, objectWriterHoldWait, objectWriterHoldPoll)
	isJoined := assert.Eventually(t, func() bool {
		stdout, _ := worker.proc.CapturedOutput()
		return strings.Contains(stdout, objectWriterJoinedMessage)
	}, objectWriterHoldWait, objectWriterHoldPoll)
	stdout, _ := scenario.run.CapturedOutput()
	require.True(t, isHeld && isPrepared && isJoined, "held %t, prepared %t, joined %t\nstdout:\n%s\nGit hold:\n%s",
		isHeld, isPrepared, isJoined, stdout, gate.Record())
	scenario.unblock = blockObjectStore(t, scenario.gitDir)
	gate.Resume()
	return scenario
}

// assertWorkerClaimNeverAccepted: no stage ran, and the signed ledger holds
// no acceptance of the node's claim of the build.
func assertWorkerClaimNeverAccepted(t *testing.T, rig *executionRig) {
	t.Helper()
	assert.Empty(t, rig.runs(), "no stage ran anywhere")
	for _, event := range executionLateJoinLedgerEvents(t, rig.mailbox) {
		assert.False(t, event.Kind == objectWriterClaimAcceptedKind && event.Task == objectWriterWorkerTask,
			"the node's claim of the build was never accepted: %+v", event)
	}
}

// assertQuietUnservedMailbox: the node logs each cause its poll fails with
// at error once while it lasts, or again with the count of the repeats left
// out once a minute has passed, the repeats at debug, and how many there
// were once the cause ends. A cause is its error with object ids left out, as
// the node compares them; each is counted on its own, as the node keeps
// several apart. It answers the repeats the node counted.
func assertQuietUnservedMailbox(t *testing.T, reply harness.RunResult) int {
	t.Helper()
	cause := func(event harness.Event) string {
		return objectWriterCauseObjects.ReplaceAllString(event.Str("error"), "")
	}
	repeats, counted := map[string]int{}, 0
	for _, event := range executionEvents(reply) {
		switch event.Str("message") {
		case objectWriterUnservedMessage:
			current, isKnown := repeats[cause(event)]
			if event.Str("level") == "debug" {
				assert.True(t, isKnown, "a repeat at debug has a cause logged before\nstdout:\n%s", reply.Stdout)
				repeats[cause(event)]++
				continue
			}
			assert.Equal(t, "error", event.Str("level"))
			if isKnown {
				assert.Equal(t, float64(current), event[objectWriterRepeatsField],
					"a lasting cause is logged again with the repeats left out\nstdout:\n%s", reply.Stdout)
				counted += current
			}
			repeats[cause(event)] = 0
		case objectWriterUnservedRepeatsMessage:
			current, isKnown := repeats[cause(event)]
			assert.True(t, isKnown, "the cause that ended was logged before")
			assert.Equal(t, float64(current), event[objectWriterRepeatsField], "the count is the repeats logged at debug")
			counted += current
			delete(repeats, cause(event))
		}
	}
	for _, left := range repeats {
		assert.Zero(t, left, "the repeats of every cause were counted when the node stopped\nstdout:\n%s", reply.Stdout)
	}
	return counted
}

// countUnservedRepeats is how many failed polls a serving node has logged at
// debug as repeats of a cause.
func countUnservedRepeats(worker *executionWorker) int {
	stdout, _ := worker.proc.CapturedOutput()
	count := 0
	for _, line := range strings.Split(stdout, "\n") {
		if strings.Contains(line, objectWriterUnservedMessage) && strings.Contains(line, `"level":"debug"`) &&
			!strings.Contains(line, objectWriterUnservedRepeatsMessage) {
			count++
		}
	}
	return count
}

// TestExecutionUnstorableWorkerClaimDecisionStopsTheRun: the first node's
// object store stops accepting new objects while it decides the node's claim
// of the build, so the decision cannot be stored. Its receipt lookup proves
// that nothing was decided, and the first node ends the run as it does when
// the decision on its own claim cannot be stored: it logs the stop once with
// the task, the node and the store's reason, exits 1, publishes nothing and
// keeps the release lock and its run identity. It stops on the node's first
// submission of the claim after the store has refused it for the span: the
// first refusal is warned of and each refusal before the span answered as
// unsettled, as a refusal that may pass is. The claim was never accepted,
// so the node started no command for it. With no store to sign the run's end
// in, the node serves until it is asked to stop and exits with the membership
// no first node is left to settle, and it logs its failed polls once per
// cause rather than once per poll.
func TestExecutionUnstorableWorkerClaimDecisionStopsTheRun(t *testing.T) {
	scenario := startObjectWriterWorkerClaim(t, harness.RefusedDecisionSpanLDFlag)
	blocked := time.Now()
	res := scenario.run.WaitFor(objectWriterRunWait)
	t.Logf("the first node exited %s after its store was blocked", time.Since(blocked))
	isRepeated := assert.Eventually(t, func() bool {
		return countUnservedRepeats(scenario.worker) >= objectWriterUnservedRepeats
	}, objectWriterHoldWait, objectWriterHoldPoll, "the node repeats its failed polls before it is stopped")
	reply := stopAll(t, []*executionWorker{scenario.worker})[0]

	require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	var stops []harness.Event
	for _, event := range executionEvents(res) {
		if event.Str("message") == objectWriterUnstoredDecisionMessage {
			stops = append(stops, event)
		}
	}
	require.Len(t, stops, 1, "the stop is logged once\nstdout:\n%s", res.Stdout)
	assert.Equal(t, "error", stops[0].Str("level"))
	assert.Equal(t, objectWriterWorkerTask, stops[0].Str("task"))
	assert.Equal(t, executionNode, stops[0].Str("worker"))
	assert.Regexp(t, objectWriterFailure, stops[0].Str("error"), "the store's reason")
	assert.Contains(t, res.Stdout, "has no durable receipt after persistence error")
	assertWorkerClaimNeverAccepted(t, scenario.rig)
	assert.Empty(t, executionReleasedPackages(res), "nothing was published")
	assert.True(t, remoteHoldsLock(t, scenario.rig.origin), "the release keeps its lock for reconciliation")
	assert.Contains(t, res.Stdout, objectWriterRetainedMessage)
	assert.Equal(t, 1, reply.Code, "the node reports the membership it could not settle\nstdout:\n%s\nstderr:\n%s",
		reply.Stdout, reply.Stderr)
	assert.Contains(t, reply.Stdout, objectWriterDrainMessage)
	assert.Equal(t, "signal", findStopReason(reply), "the node served until it was asked to stop\nstdout:\n%s", reply.Stdout)
	require.True(t, isRepeated, "stdout:\n%s", reply.Stdout)
	assert.GreaterOrEqual(t, assertQuietUnservedMailbox(t, reply), objectWriterUnservedRepeats,
		"the repeats were counted when the node stopped")
	assertRefusedOnceBeforeTheStop(t, res, scenario.rig.repo.Root)
	assert.Contains(t, res.Stdout, objectWriterAfterRunEndMessage, "the answer after the stop says the run has ended")
	assertNoTemporaryObjects(t, scenario.gitDir)
}

// TestExecutionUnstorableWorkerClaimDecisionIsNeverAccepted: after the run
// stopped on the node's claim whose decision could not be stored, the store
// accepts objects again and the release runs once more from the same
// checkout. The first run left no seal, so the new one reconciles it first
// and refuses, as for any release that ended unsealed: it starts no run and no
// command and publishes nothing. The claim is still not accepted, and the
// node, started again on the same account, still holds the slot it took for
// the proposal, as no signed answer settled it.
func TestExecutionUnstorableWorkerClaimDecisionIsNeverAccepted(t *testing.T) {
	scenario := startObjectWriterWorkerClaim(t, harness.RefusedDecisionSpanLDFlag)
	first := scenario.run.WaitFor(objectWriterRunWait)
	stopAll(t, []*executionWorker{scenario.worker})
	require.Equal(t, 1, first.Code, "stdout:\n%s\nstderr:\n%s", first.Stdout, first.Stderr)
	require.Contains(t, first.Stdout, objectWriterUnstoredDecisionMessage)
	scenario.unblock()

	// The same account as the first node's, whose slot for the proposal no
	// signed answer settled.
	worker := scenario.rig.startWorker(executionWorkerConfig(scenario.rig.mailbox), 0,
		executionNodeHomeEnv(t, scenario.worker.stateDir)...)
	second := scenario.rig.release()
	// The refusal is immediate, so the node is given the time to read its
	// account before it is stopped: a signal that lands first either ends it
	// before it has said anything about the slot, or cuts the read short.
	assert.Eventually(t, func() bool {
		stdout, _ := worker.proc.CapturedOutput()
		return strings.Contains(stdout, objectWriterHeldSlotMessage)
	}, objectWriterHoldWait, objectWriterHoldPoll, "the node reports its held slot before it is stopped")
	reply := stopAll(t, []*executionWorker{worker})[0]

	require.NotEqual(t, 0, second.Code, "stdout:\n%s\nstderr:\n%s", second.Stdout, second.Stderr)
	assert.Contains(t, second.Stdout+second.Stderr, restartUnsealedRunError)
	assertWorkerClaimNeverAccepted(t, scenario.rig)
	assert.Empty(t, executionReleasedPackages(second), "nothing was published")
	for _, tag := range scenario.rig.repo.TagList() {
		assert.NotContains(t, tag, "@", "no package version was tagged")
	}
	assert.True(t, remoteHoldsLock(t, scenario.rig.origin), "the release lock stays for the operator")
	assert.Contains(t, reply.Stdout, objectWriterHeldSlotMessage, "the node's slot for the proposal stays held")
}

// TestExecutionUnstorableWorkerClaimDecisionUnknownRetries: the first node's
// store refuses the decision on the node's claim of the build twice, in a
// build whose span ends at once, and the receipt lookup that would judge the
// second refusal fails, so the outcome is
// not known. The run does not stop: the node submits the claim again, the
// store accepts objects again meanwhile, and the release completes with the
// build run once.
func TestExecutionUnstorableWorkerClaimDecisionUnknownRetries(t *testing.T) {
	verdictDir := t.TempDir()
	lookups := harness.GitFault{
		Pattern: objectWriterClaimLookup(objectWriterWorkerTask),
		WhileOutput: harness.GitFaultOutputWindow{
			File:    filepath.Join(verdictDir, objectWriterVerdictOutputFile),
			Marker:  `"message":"` + objectWriterRepeatedRefusalMessage + `"`,
			EndFile: filepath.Join(verdictDir, objectWriterVerdictRecoveryFile),
		},
	}
	scenario := startObjectWriterWorkerClaim(t, harness.ImmediateRefusedDecisionLDFlag, lookups)
	isJudged := assert.Eventually(t, func() bool {
		stdout, _ := scenario.run.CapturedOutput()
		for _, event := range harness.ParseEvents(stdout) {
			if event.Str("message") == objectWriterUnjudgedMessage &&
				strings.Contains(event.Str("error"), harness.GitFaultMarker) {
				return true
			}
		}
		return false
	}, objectWriterHoldWait, objectWriterHoldPoll)
	scenario.unblock()
	require.NoError(t, os.WriteFile(lookups.WhileOutput.EndFile, nil, 0o600))
	res := scenario.run.WaitForDiagnostic(objectWriterRunWait, func() {
		t.Logf("verdict Git lookups:\n%s", scenario.next.Record())
	})
	stopAll(t, []*executionWorker{scenario.worker})

	require.True(t, isJudged, "the decision was left unsettled after the injected lookup failure\nstdout:\n%s\nverdict Git lookups:\n%s",
		res.Stdout, scenario.next.Record())
	assert.Positive(t, scenario.next.Matches(), "the lookup that judges it was reached")
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.NotContains(t, res.Stdout, objectWriterUnstoredDecisionMessage)
	assert.Equal(t, 1, executionBuildCount(scenario.rig, "core"), "the build ran once: %v", scenario.rig.runs())
	assert.Equal(t, []string{"core@0.1.0"}, scenario.rig.repo.TagList())
}

// objectWriterClaimLookup is the pattern of the listing that opens the first
// node's decision on a claim of task.
func objectWriterClaimLookup(task string) string {
	sum := sha256.Sum256([]byte(task))
	return fmt.Sprintf(objectWriterClaimLookupFormat, hex.EncodeToString(sum[:objectWriterTaskHashBytes]))
}

// findStopReason is why a serving node says it stopped.
func findStopReason(reply harness.RunResult) string {
	for _, event := range executionEvents(reply) {
		if event.Str("message") == objectWriterStoppedMessage {
			return event.Str("reason")
		}
	}
	return ""
}

// TestExecutionUnstorableResultNeverRerunsItsCommand: a node's object store
// refuses the signed result of a command that already ran, and accepts
// objects again right after. The outcome is uncertain, so the run fails, and
// the command is not run a second time.
func TestExecutionUnstorableResultNeverRerunsItsCommand(t *testing.T) {
	skipDistributedModeOnWindows(t)
	rig := newExecutionSweepRig(t, executionRecordingScript+
		`; while [ ! -f "$DISPAT_IT_EXECUTION_LOG`+objectWriterGateSuffix+`" ]; do sleep 0.1; done`,
		func(cfg *models.File) {
			cfg.Execution.Workers = cfg.Execution.Workers[:1]
			cfg.Execution.Timeouts = &models.ExecutionTimeoutsConfig{Preflight: 15, Task: 30, Cancel: 5}
			cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker, Publish: models.RunOnlyOrchestrator}
		})
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 60)
	run := rig.repo.StartReleaseEnv(rig.env(), "run", "tests", "--since", "all", "--return-endpoint", rig.returnURL)
	isStarted := assert.Eventually(t, func() bool { return executionBuildCount(rig, "core") > 0 },
		objectWriterHoldWait, objectWriterHoldPoll)
	caches, err := filepath.Glob(filepath.Join(worker.stateDir, executionNode, "cache", "*.git"))
	require.NoError(t, err)
	require.Len(t, caches, 1)
	unblock := blockObjectStore(t, caches[0])
	require.NoError(t, os.WriteFile(rig.builds+objectWriterGateSuffix, nil, 0o600))
	isRefused := assert.Eventually(t, func() bool {
		stdout, _ := worker.proc.CapturedOutput()
		return strings.Contains(stdout, "writing the result message")
	}, objectWriterHoldWait, objectWriterHoldPoll)
	unblock()
	res := run.WaitFor(objectWriterRunWait)
	reply := stopAll(t, []*executionWorker{worker})[0]

	require.True(t, isStarted)
	require.True(t, isRefused, "stdout:\n%s\nstderr:\n%s", reply.Stdout, reply.Stderr)
	assert.Regexp(t, objectWriterFailure, reply.Stdout)
	assert.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.Equal(t, 1, executionBuildCount(rig, "core"), "an uncertain result cannot rerun a command: %v", rig.runs())
	assert.True(t, harness.IsCodePresent(executionEvents(reply), objectWriterUnsettledResultCode),
		"the node names the result it could not report\nstdout:\n%s", reply.Stdout)
	assertNoTemporaryObjects(t, caches[0])
}
