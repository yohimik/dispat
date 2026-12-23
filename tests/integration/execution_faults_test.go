// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57: the git invocations a distributed run is made of, failed one at a
// time, on whichever of the two machines issues them.
//
// The per-feature scenarios fault the calls their own claim is about. These
// two tables sweep what is left: the calls that prepare an input state, reserve
// task refs, activate an assignment, read what came back and tidy up. They were found
// by running one distributed release at trace level on both sides and reading
// the invocations off the log, so the rows are the shapes the code really
// issues rather than the shapes it looks as though it might.
//
// A definite failure before authorization stops the work with the integrity
// code and no publication. An ambiguous task-and-ledger push retains its run
// and lock for exact reconciliation. A failed transport read after Result
// creation recovers without repeating the worker effect.
//
// The assertions are codes, exit statuses and git state. No row reads a git
// message: the stand-in reports failures in this suite's own words, which is
// what keeps the tables independent of the git and the operating system they
// run against.

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

// executionFaultTaskTimeout bounds one task in these fixtures. It is short
// because two of the rows below are about a message that never arrives: the
// run has to wait that bound out before it can report anything, and the
// default is an hour.
const executionFaultTaskTimeout = 25

// A worker that cannot read any canonical task ref can only retire through
// signed Drain and the run's finite admission window, not a task timeout.
const executionFaultUnclaimedAdmissionSeconds = 8

const executionFaultNoClaimExpiredEventKind = "no-claim-expired"
const executionFaultNoClaimSettledEventKind = "no-claim-package-settled"

// newExecutionFaultWorkspace is the fixture the fault tables are driven
// through: the four-package workspace, one node, every build pinned to it.
//
// One node rather than two, because half of these rows count invocations: the
// preflight of a second node would put another probe between the run's start
// and the first call a row is about.
func newExecutionFaultWorkspace(t *testing.T) *executionRig {
	t.Helper()
	return newExecutionWorkspace(t, recordingBuild, executionOneWorker, func(cfg *models.File) {
		cfg.Execution.Timeouts.Task = executionFaultTaskTimeout
		cfg.Execution.Timeouts.Cancel = 20
	})
}

// One package makes Result creation refer to the sole delegated build, so a
// later read failure can be checked against that build's single effect.
func newExecutionFaultSinglePackage(t *testing.T) *executionRig {
	t.Helper()
	return newExecutionRig(t, func(cfg *models.File) {
		cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator)
		cfg.Scripts["build"] = models.Script{executionRecordingScript}
		cfg.Execution.Timeouts.Task = executionFaultTaskTimeout
		cfg.Execution.Timeouts.Cancel = 20
	})
}

// newExecutionFaultPreparation is the same fixture with a provider this run
// does not release, for the rows about the branch a preparation travels on.
func newExecutionFaultPreparation(t *testing.T) *executionRig {
	t.Helper()
	rig := newExecutionPrepareWorkspace(t, func(_ *harness.Repo, cfg *models.File) {
		cfg.Execution.Workers = cfg.Execution.Workers[:1]
		cfg.Execution.Timeouts.Admission = executionFaultUnclaimedAdmissionSeconds
		cfg.Execution.Timeouts.Task = executionFaultTaskTimeout
		cfg.Execution.Timeouts.Cancel = 20
		cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker, Publish: models.RunOnlyBoth}
	})
	rig.commitTo("the page and the manual use the new asset", "docs", "ui")
	return rig
}

// newExecutionFaultOutputs is the fixture whose packages declare build
// outputs, for the rows about the calls only a capture makes. Its outputs are
// captured by Git's processes, so those calls are made.
func newExecutionFaultOutputs(t *testing.T) *executionRig {
	t.Helper()
	return newExecutionGitCapturedOutputs(t, executionOneWorker, func(cfg *models.File) {
		cfg.Execution.Timeouts.Task = executionFaultTaskTimeout
		cfg.Execution.Timeouts.Cancel = 20
	})
}

// executionGitFault is one row of either table: which invocation fails, which
// of the matching ones, and what the run is then obliged to do.
type executionGitFault struct {
	// pattern selects the invocation by its arguments.
	pattern string
	// nth is the matching invocation this row fails, and isOnward extends it
	// to every later one. A row about a call that is retried fails exactly one
	// of them; a row about a call the run depends on fails it for good.
	nth      int
	isOnward bool
	// isAfter fails the process only after the real command has supplied its
	// bytes. For a reader a read opens for itself, a clean exit is part of
	// accepting what it read; the store's shared reader outlives its reads,
	// and its answers are accepted on their framing, exact id, size bound and
	// signature alone. A clean exit of the shared reader is therefore not part
	// of accepting a shared read, and the spec asks for none: it requires each
	// object to be verified as read, not that the reader that served it ends
	// well.
	isAfter bool
	// code is the exit status the release must report, which is the whole
	// difference between the halves of each table.
	code int
	// diagnostic is the code the refusal carries: the configuration code for
	// a pool that could not be reached at all, and the integrity code for a
	// task that could not be prepared, offered or executed.
	diagnostic string
	// errorText identifies an early refusal before a task status exists.
	errorText string
	// isBeforeStages expects input capture to fail before any release effect.
	isBeforeStages bool
	// isRetained expects the transport-cleanup warning rather than a failure.
	isRetained bool
	// noClaim expects signed terminal refusal when no task ref could be read.
	noClaim bool
	// unknownOutcome retains coordination identity when the Git client cannot
	// prove whether an atomic task-and-ledger push was accepted remotely.
	unknownOutcome bool
	// newRig is the fixture this row needs, for the calls a workspace only
	// makes when it prepares a provider or captures a declared output.
	newRig func(*testing.T) *executionRig
	// armAfter names the invocation after which the row's ordinal starts to
	// count, for a call whose earlier matches vary with timing.
	armAfter string
	// isReaderRequest fails one request of the store's object reader, the
	// first one asked after armAfter, instead of a whole invocation: the
	// first node keeps one reader open across the run, so a read made after
	// the Result arrives starts no process a pattern could name.
	isReaderRequest bool
}

// executionResultArrivalPattern is the first node's pack index of the objects
// a worker's Result brings.
const executionResultArrivalPattern = "*index-pack --stdin*"

// TestExecutionOrchestratorGitFaults: the orchestrator's own git failing
// around the mailbox, in the three ways that matter.
//
// A read that can never succeed refuses the release before a stage runs.
// Definitive input and assignment preparation failures refuse the package
// without publication. An uncertain atomic push retains its exact refs and
// lock. A transport read that fails once after Result creation costs a retry;
// the worker's effect is not rerun and the release still completes.
func TestExecutionOrchestratorGitFaults(t *testing.T) {
	for name, row := range map[string]executionGitFault{
		"no message can be resolved at all": {
			pattern: "*show-ref --verify --hash -- refs/dispat-transport/*", nth: 1, isOnward: true,
			code: 1, diagnostic: executionRefusalCode,
		},
		"no transport object stream can be opened": {
			pattern: "*cat-file --batch", nth: 1, isOnward: true,
			code: 1, errorText: "execution: planning snapshot parents of", isBeforeStages: true,
		},
		"no transport object stream exits cleanly": {
			pattern: "*cat-file --batch", nth: 1, isOnward: true, isAfter: true,
			code: 1, errorText: "execution: planning snapshot parents of", isBeforeStages: true,
		},
		"the input state cannot be committed": {
			pattern: "*commit-tree*dispat transport snapshot*", nth: 1, isOnward: true,
			code: 1, errorText: "the release has no authenticated planning-source snapshot",
		},
		"the assignment cannot be described": {
			// The probe of preflight wrote the first one, so the second is the
			// first assignment this run dispatches work with.
			pattern: "*dispat transport assignment unpack-objects*", nth: 2, isOnward: true,
			code: 1, diagnostic: executionIntegrityCode,
		},
		"the assignment cannot be offered": {
			pattern: "*push*--force-with-lease=refs/heads/dispat-task-*:[0-9a-f]*",
			nth:     1, isOnward: true,
			code: 1, unknownOutcome: true,
		},
		"the accepted claim cannot be committed": {
			pattern: "*dispat transport choreography-claim unpack-objects*",
			nth:     1, isOnward: true,
			code: 1, errorText: "has no durable receipt after persistence error",
		},
		"a preparation cannot be offered": {
			pattern: "*push*--force-with-lease=refs/heads/dispat-task-*:[0-9a-f]*",
			nth:     1, isOnward: true,
			code: 1, unknownOutcome: true, newRig: newExecutionFaultPreparation,
		},
		"a transport reader after Result creation exits unsuccessfully once": {
			isReaderRequest: true, isAfter: true,
			armAfter: executionResultArrivalPattern,
			newRig:   newExecutionFaultSinglePackage,
		},
		"a transport read after Result creation fails once": {
			// Other transport objects can be read concurrently with the Result.
			// Arming here proves a later retry, not a specific blob read.
			isReaderRequest: true,
			armAfter:        executionResultArrivalPattern,
			newRig:          newExecutionFaultSinglePackage,
		},
	} {
		t.Run(name, func(t *testing.T) {
			rig := row.rig(t)
			worker := rig.startWorker(executionWorkerConfig(rig.mailbox,
				func(settings *models.ExecutionConfig) { settings.Concurrency = models.Int(4) }), 0)
			fault := executionFaultOf(t, row)

			res := rig.repo.StartReleaseEnv(rig.env(fault.Env()...), "release",
				"--return-endpoint", rig.returnURL).WaitForDiagnostic(90*time.Second, func() {
				t.Logf("first-node Git fault signed ledger: %+v", executionLateJoinLedgerEvents(t, rig.mailbox))
			})
			reply := stopAll(t, []*executionWorker{worker})[0]

			require.Equal(t, row.code, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
			assert.Positive(t, fault.Matches(), "the fault reached the invocation it names")
			if row.unknownOutcome {
				assert.True(t, harness.IsCodePresent(executionEvents(res), executionRetainedCode),
					"an unknown task-and-ledger push retains its run for exact reconciliation\nstdout:\n%s", res.Stdout)
				assert.True(t, remoteHoldsLock(t, rig.origin), "the unresolved run keeps its owned release lock")
				assert.NotEmpty(t, executionProtocolRefs(t, rig.mailbox, "dispat-task-"),
					"canonical task refs remain inspectable")
				assert.NotEmpty(t, executionProtocolRefs(t, rig.mailbox, "dispat-ledger-"),
					"the signed ledger remains inspectable")
				assert.Empty(t, executionReleasedPackages(res), "no package was published")
				return
			}
			assert.Equal(t, 0, reply.Code, "the node carried on serving")
			if row.code == 0 {
				assert.Positive(t, fault.Matches(), "the one-shot fault reached a post-Result read\nstdout:\n%s", res.Stdout)
				assert.Equal(t, 1, executionBuildCount(rig, "core"),
					"the post-Result read failure recovers without repeating the worker effect: %v", rig.runs())
				assert.NotEmpty(t, rig.repo.TagList(), "a call that is retried costs a tick and nothing else")
				assert.NotEmpty(t, executionProtocolRefs(t, rig.mailbox, "dispat-ledger-"),
					"the completed run retains its signed ledger for recovery")
				return
			}
			if row.diagnostic != "" {
				assert.True(t, harness.IsCodePresent(executionEvents(res), row.diagnostic),
					"the run is refused with %s\nstdout:\n%s", row.diagnostic, res.Stdout)
			}
			if row.errorText != "" {
				assert.Contains(t, res.Stdout, row.errorText)
			}
			assert.Empty(t, executionReleasedPackages(res), "nothing was published")
			if row.diagnostic == executionRefusalCode || row.isBeforeStages {
				assert.Empty(t, rig.runs(), "and no stage of the release ran anywhere")
			}
			if row.isBeforeStages {
				assert.False(t, remoteHoldsLock(t, rig.origin), "the refused planning capture released its lock")
			}
		})
	}
}

// rig is the fixture one row runs against, which is the four-package
// workspace unless the row asked for another.
func (f executionGitFault) rig(t *testing.T) *executionRig {
	t.Helper()
	if f.newRig != nil {
		return f.newRig(t)
	}
	return newExecutionFaultWorkspace(t)
}

// executionReleasedPackages are the packages a run published, read off the
// summary lines rather than off a tag list: a fixture whose packages carry a
// baseline tag already has tags before the run starts.
func executionReleasedPackages(res harness.RunResult) []string {
	var published []string
	for _, event := range executionEvents(res) {
		if event.Str("message") == "summary" && event.Str("status") == "published" {
			published = append(published, event.Package())
		}
	}
	return published
}

// TestExecutionWorkerTransportGitFaults: a node's own git failing around the
// task it was given, past the calls its poll loop and its checkout are made of.
//
// The halves are the same two obligations seen from the other machine. An
// assigned input that could not be fetched and a package folder that could not
// be resolved are work that never started,
// so the run is told and the package fails; the administrative record of a
// checkout that could not be tidied away is disk rather than correctness, so
// the release is still a release. Either way the node stays up: a failure of
// one task is not a failure of the machine.
func TestExecutionWorkerTransportGitFaults(t *testing.T) {
	for name, row := range map[string]executionGitFault{
		"the assignment input cannot be fetched": {
			pattern: "*fetch*dispat-task-*", nth: 1, isOnward: true, code: 1, noClaim: true,
			newRig: func(t *testing.T) *executionRig {
				return newExecutionPushOutcomeRig(t, func(cfg *models.File) {
					cfg.Execution.Timeouts.Task = executionFaultUnclaimedAdmissionSeconds
					cfg.Execution.Timeouts.Admission = executionFaultUnclaimedAdmissionSeconds
				})
			},
		},
		"the package folder cannot be resolved": {
			pattern: "*rev-parse --verify --end-of-options*", nth: 1, isOnward: true, code: 1,
			newRig: newExecutionFaultOutputs,
		},
		"a transport object cannot be read once": {
			pattern: "*cat-file --batch", nth: 1,
		},
		"the checkout records cannot be pruned": {
			pattern: "*worktree prune*", nth: 1, isOnward: true, isRetained: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			rig := row.rig(t)
			fault := harness.NewGitFault(t, harness.GitFault{
				Pattern: row.pattern, Nth: row.nth, Onward: row.isOnward})
			worker := rig.startWorker(executionWorkerConfig(rig.mailbox,
				func(settings *models.ExecutionConfig) { settings.Concurrency = models.Int(4) }),
				0, fault.Env()...)

			res := rig.release()
			reply := stopAll(t, []*executionWorker{worker})[0]

			require.Equal(t, row.code, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
			assert.Positive(t, fault.Matches(), "the fault reached the invocation it names")
			assert.Equal(t, 0, reply.Code, "the node carried on serving after its git failed")
			if row.code == 0 && !row.isRetained {
				assert.NotEmpty(t, rig.repo.TagList(),
					"a read the node makes again costs a tick and nothing else")
				assert.NotEmpty(t, executionProtocolRefs(t, rig.mailbox, "dispat-ledger-"),
					"the completed run retains its signed ledger for recovery")
				return
			}
			if row.isRetained {
				assert.True(t, harness.IsCodePresent(executionEvents(reply), executionRetainedCode),
					"the node reported what it could not tidy away\nstdout:\n%s", reply.Stdout)
				assert.NotEmpty(t, rig.repo.TagList(), "and the release is still a release")
				return
			}
			if row.noClaim {
				var expired, settled bool
				for _, event := range executionLateJoinLedgerEvents(t, rig.mailbox) {
					if event.Kind == executionFaultNoClaimExpiredEventKind {
						expired = true
						assert.Empty(t, event.PackageOutcome, "task refusal precedes package settlement")
					}
					if event.Kind == executionFaultNoClaimSettledEventKind && expired {
						settled = true
					}
				}
				assert.True(t, expired && settled,
					"unreadable canonical task refs end with a signed no-claim and package settlement")
				assert.Empty(t, executionReleasedPackages(res), "nothing was published")
				return
			}
			assert.True(t, harness.IsCodePresent(executionEvents(res), executionIntegrityCode),
				"the affected package is refused with the integrity code\nstdout:\n%s", res.Stdout)
			assert.Empty(t, executionReleasedPackages(res), "nothing was published")
			assert.NotEmpty(t, executionProtocolRefs(t, rig.mailbox, "dispat-ledger-"),
				"the failed run retains its signed ledger for recovery")
		})
	}
}

// executionFault is what a row's assertions need of its stand-in: the
// environment that puts it in front of Git, and whether it was reached.
type executionFault interface {
	Env() []string
	Matches() int
}

// executionFaultOf is the stand-in a row describes: a whole invocation failed
// by the harness, or one request of an object reader.
func executionFaultOf(t *testing.T, row executionGitFault) executionFault {
	t.Helper()
	if row.isReaderRequest {
		return newExecutionReaderRequestFault(t, row.armAfter, row.isAfter)
	}
	return harness.NewGitFault(t, harness.GitFault{
		Pattern: row.pattern, Nth: row.nth, Onward: row.isOnward,
		ArmAfter: row.armAfter, After: row.isAfter})
}

// executionReaderRequests selects the object reader request a stand-in fails.
// Nothing is selected before an invocation matching arm started. When
// subject is set, only a request for a commit whose subject line is subject is
// selected, and when afterSubject is set too, only once a request for a commit
// with that subject was seen after the arm. The first request so selected is
// failed: with isAfter it is answered first and the reader then exits
// unsuccessfully, which is a reader that ends badly after supplying its bytes;
// without it the reader ends before answering. next is the environment of a
// harness fault the stand-in is put in front of.
type executionReaderRequests struct {
	arm          string
	isAfter      bool
	subject      string
	afterSubject string
	next         []string
}

// executionReaderRequestFault serves every `cat-file --batch` session request
// by request. It is how a request of the reader a store keeps open across a
// run is failed alone, the other requests of that reader answered by git.
type executionReaderRequestFault struct {
	env    []string
	marker string
}

func newExecutionReaderRequestFault(t *testing.T, arm string, isAfter bool) *executionReaderRequestFault {
	t.Helper()
	return newExecutionReaderRequestsFault(t, executionReaderRequests{arm: arm, isAfter: isAfter})
}

func newExecutionReaderRequestsFault(t *testing.T, requests executionReaderRequests) *executionReaderRequestFault {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the Git protocol fixture uses a POSIX shell")
	}
	gitPath, err := exec.LookPath("git")
	require.NoError(t, err)
	path, rest := os.Getenv("PATH"), []string(nil)
	if len(requests.next) > 0 {
		var isPath bool
		path, isPath = strings.CutPrefix(requests.next[0], "PATH=")
		require.True(t, isPath, "the environment starts with its PATH")
		next, _, _ := strings.Cut(path, string(os.PathListSeparator))
		gitPath, rest = filepath.Join(next, "git"), requests.next[1:]
	}
	shim := t.TempDir()
	marker := filepath.Join(shim, "matched")
	script := `#!/bin/sh
subject_of() {
  [ "$("$DISPAT_IT_REQUEST_GIT" -C "$repository" cat-file -t "$1" 2>/dev/null)" = commit ] || return 0
  GIT_NO_REPLACE_OBJECTS=1 "$DISPAT_IT_REQUEST_GIT" -C "$repository" cat-file commit "$1" | sed -n '/^$/{n;p;q;}'
}
case "$*" in
$DISPAT_IT_REQUEST_ARM)
  : > "$DISPAT_IT_REQUEST_ARMED"
  exec "$DISPAT_IT_REQUEST_GIT" "$@";;
*cat-file\ --batch)
  previous=
  repository=.
  for argument do
    if [ "$previous" = -C ]; then repository=$argument; fi
    previous=$argument
  done
  while IFS= read -r oid; do
    selected=0
    if [ -f "$DISPAT_IT_REQUEST_ARMED" ] && [ ! -d "$DISPAT_IT_REQUEST_FAILED" ]; then
      selected=1
      if [ -n "$DISPAT_IT_REQUEST_SUBJECT$DISPAT_IT_REQUEST_AFTER_SUBJECT" ]; then
        subject=$(subject_of "$oid")
        if [ -n "$DISPAT_IT_REQUEST_AFTER_SUBJECT" ] && [ ! -f "$DISPAT_IT_REQUEST_SEEN" ]; then
          selected=0
          [ "$subject" = "$DISPAT_IT_REQUEST_AFTER_SUBJECT" ] && : > "$DISPAT_IT_REQUEST_SEEN"
        elif [ -n "$DISPAT_IT_REQUEST_SUBJECT" ] && [ "$subject" != "$DISPAT_IT_REQUEST_SUBJECT" ]; then
          selected=0
        fi
      fi
    fi
    if [ "$selected" -eq 1 ] && mkdir "$DISPAT_IT_REQUEST_FAILED" 2>/dev/null; then
      printf hit >> "$DISPAT_IT_REQUEST_MARKER"
      if [ "$DISPAT_IT_REQUEST_AFTER" = 1 ]; then
        printf '%s\n' "$oid" | "$DISPAT_IT_REQUEST_GIT" "$@"
      fi
      exit 1
    fi
    printf '%s\n' "$oid" | "$DISPAT_IT_REQUEST_GIT" "$@" || exit "$?"
  done
  exit 0;;
esac
exec "$DISPAT_IT_REQUEST_GIT" "$@"
`
	require.NoError(t, os.WriteFile(filepath.Join(shim, "git"), []byte(script), 0o755))
	after := "0"
	if requests.isAfter {
		after = "1"
	}
	return &executionReaderRequestFault{env: append([]string{
		"PATH=" + shim + string(os.PathListSeparator) + path,
		"DISPAT_IT_REQUEST_GIT=" + gitPath, "DISPAT_IT_REQUEST_ARM=" + requests.arm,
		"DISPAT_IT_REQUEST_ARMED=" + filepath.Join(shim, "armed"),
		"DISPAT_IT_REQUEST_FAILED=" + filepath.Join(shim, "failed"),
		"DISPAT_IT_REQUEST_SEEN=" + filepath.Join(shim, "seen"),
		"DISPAT_IT_REQUEST_MARKER=" + marker, "DISPAT_IT_REQUEST_AFTER=" + after,
		"DISPAT_IT_REQUEST_SUBJECT=" + requests.subject,
		"DISPAT_IT_REQUEST_AFTER_SUBJECT=" + requests.afterSubject,
	}, rest...), marker: marker}
}

func (f *executionReaderRequestFault) Env() []string { return f.env }

// Matches is one once a request was failed, which happens at most once.
func (f *executionReaderRequestFault) Matches() int {
	if _, err := os.Stat(f.marker); err != nil {
		return 0
	}
	return 1
}
