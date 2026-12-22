package integration

import (
	"fmt"
	"os"
	"path/filepath"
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
	objectWriterOfferPattern  = "*push*dispat-task-*"
	objectWriterGraphPattern  = "*push*dispat-graph-*"
	objectWriterFanOutFolders = 256
	objectWriterHoldWait      = 30 * time.Second
	objectWriterHoldPoll      = 25 * time.Millisecond
	objectWriterRunWait       = 120 * time.Second
	// objectWriterGateSuffix names the file a waiting script looks for,
	// beside the log every script of the fixture appends to.
	objectWriterGateSuffix     = ".resumed"
	objectWriterJoinedMessage  = "choreographer joined run"
	objectWriterDrainMessage   = "worker could not settle its signed membership drain"
	objectWriterStoppedMessage = "worker stopped"
	// objectWriterUnsettledResultCode is a node's report of a result it could
	// not hand over.
	objectWriterUnsettledResultCode = "E229"
	// objectWriterFailure is an object the store did not take: its kind, its
	// id and the store.
	objectWriterFailure = `writing the (blob|tree|commit) object [0-9a-f]{40} into .*objects`
)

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
func TestExecutionUnstorableClaimDecisionStopsTheRun(t *testing.T) {
	rig := newExecutionFaultWorkspace(t)
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 0)
	gate := harness.NewGitFault(t, harness.GitFault{Pattern: objectWriterOfferPattern,
		ArmAfter: objectWriterGraphPattern, Nth: 1, Hold: true})
	run := rig.repo.StartReleaseEnv(rig.env(gate.Env()...), "release", "--return-endpoint", rig.returnURL)
	isHeld := assert.Eventually(t, gate.IsHeld, objectWriterHoldWait, objectWriterHoldPoll)
	isJoined := assert.Eventually(t, func() bool {
		stdout, _ := worker.proc.CapturedOutput()
		return strings.Contains(stdout, objectWriterJoinedMessage)
	}, objectWriterHoldWait, objectWriterHoldPoll)
	gitDir := filepath.Join(rig.repo.Root, ".git")
	blockObjectStore(t, gitDir)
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
