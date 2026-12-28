//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// A claim held ahead (SPEC §28.3): in a compilation run, a node whose one
// slot is busy proposes one claim more while its command runs, on that
// command's lease weight, and starts the claimed task once the command has
// ended. The scenarios read the node's durable slot journal under its own
// lock while the run goes (execution_lease_handover_test.go), and log each
// command's start and end, so the order shows that no two commands ever ran
// at once. The durable node-slot backend needs a Unix system.

import (
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	claimAheadTaskCount          = 4
	claimAheadRunBudget          = 2
	claimAheadTaskTimeoutSeconds = 30
	claimAheadRunWait            = 90 * time.Second
	claimAheadGateSuffix         = ".continue"
	claimAheadGateMode           = 0o600
	claimAheadStartScript        = `printf '%s %s\n' start "$DISPAT_PACKAGE" >> "$DISPAT_IT_EXECUTION_LOG" && `
	claimAheadEndScript          = `printf '%s %s %s\n' ran "$DISPAT_PACKAGE" "$(pwd)" >> "$DISPAT_IT_EXECUTION_LOG"`
	claimAheadSpanScript         = claimAheadStartScript + claimAheadEndScript
	// Keep the predecessor running until the test observes the grant.
	claimAheadHeldScript       = claimAheadStartScript + `while [ ! -f "${DISPAT_IT_EXECUTION_LOG}` + claimAheadGateSuffix + `" ]; do sleep 0.02; done && ` + claimAheadEndScript
	claimAheadFailingScript    = claimAheadHeldScript + ` && test "$DISPAT_PACKAGE" != ` + claimAheadFailingPackage
	claimAheadFailingPackage   = "wide1"
	claimAheadProposedMessage  = "claim proposed ahead of the node's running task"
	claimAheadGrantedMessage   = "claim held ahead granted; its command starts when the running task's command ends"
	claimAheadStartedMessage   = "the running task's command ended; the claim held ahead starts"
	claimAheadAdmittedMessage  = "claim admitted ahead of the node's running task; counted apart until the node's next release"
	claimAheadTaskField        = "task"
	claimAheadPredecessorField = "aheadOf"
)

// newClaimAheadRig is claimAheadTaskCount independent packages, all placed
// on the one worker node.
func newClaimAheadRig(t *testing.T, script string) *executionRig {
	t.Helper()
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	wide := packageNames(claimAheadTaskCount, "wide")
	// The run's budget is two, so that the claim held ahead fits it: the node
	// has one slot.
	cfg := libsConfig(echoBuild, claimAheadRunBudget)
	cfg.Scripts["tests"] = models.Script{script}
	cfg.LogLevel = "debug"
	cfg.Execution = &models.ExecutionConfig{SecretEnv: executionSecretEnv,
		Workers:  []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
		Timeouts: &models.ExecutionTimeoutsConfig{Preflight: 30, Task: claimAheadTaskTimeoutSeconds, Cancel: 3}}
	executionSweepPinnedToWorkers(&cfg)
	for _, name := range wide {
		repo.SeedPackage("packages", name)
	}
	repo.WriteFile(".gitignore", "/coverage/\n")
	repo.WriteConfigModel(cfg)
	repo.Commit("feat(" + strings.Join(wide, ",") + "): bootstrap the independent packages")
	return newExecutionRigOver(t, repo, mailbox)
}

func startClaimAheadSweep(rig *executionRig) *harness.Proc {
	return rig.repo.StartReleaseEnv(rig.env(), "run", "tests", "--since", "all",
		"--return-endpoint", rig.returnURL, "--distribution-mode", "compilation")
}

func releaseClaimAheadGate(rig *executionRig) {
	rig.t.Helper()
	require.NoError(rig.t, os.WriteFile(rig.builds+claimAheadGateSuffix, nil, claimAheadGateMode))
}

func claimAheadPackage(t *testing.T, taskID string) string {
	t.Helper()
	name, hasRunSuffix := strings.CutSuffix(taskID, leaseHandoverTaskSuffix)
	require.True(t, hasRunSuffix, "the grant must name a sweep task: %q", taskID)
	require.NotEmpty(t, name, "the grant must name its package")
	return name
}

func waitForClaimAheadGrant(rig *executionRig, node *executionWorker, first *harness.Proc) harness.Event {
	t := rig.t
	t.Helper()
	deadline := time.NewTimer(settlementTransactionWait)
	defer deadline.Stop()
	poll := time.NewTicker(settlementTransactionPoll)
	defer poll.Stop()
	for {
		stdout, stderr := node.proc.CapturedOutput()
		running := claimAheadRunning(t, rig)
		for _, event := range harness.ParseEvents(stdout + "\n" + stderr) {
			if event.Str("message") == claimAheadGrantedMessage && len(running) > 0 {
				predecessor := claimAheadPackage(t, event.Str(claimAheadPredecessorField))
				require.Equal(t, []string{predecessor}, running, "only the predecessor runs before the gate opens")
				return event
			}
		}
		select {
		case <-deadline.C:
			releaseClaimAheadGate(rig)
			node.proc.KillForDiagnostic(claimAheadRunWait)
			result := first.KillForDiagnostic(claimAheadRunWait)
			t.Fatalf("no claim was granted ahead of a gated command\nworker stdout:\n%s\nworker stderr:\n%s\nfirst node stderr:\n%s", stdout, stderr, result.Stderr)
		case <-poll.C:
		}
	}
}

func sweepWithClaimAheadGrant(rig *executionRig, node *executionWorker) harness.RunResult {
	rig.t.Helper()
	defer releaseClaimAheadGate(rig)
	first := startClaimAheadSweep(rig)
	waitForClaimAheadGrant(rig, node, first)
	releaseClaimAheadGate(rig)
	return first.WaitFor(claimAheadRunWait)
}

// claimAheadSpans reads the commands' start and end lines in the order they
// happened and requires each command to end before the next one starts. It
// answers the packages whose command started, in order.
func claimAheadSpans(t *testing.T, rig *executionRig) []string {
	t.Helper()
	content, err := os.ReadFile(rig.builds)
	require.NoError(t, err)
	var started []string
	seen := map[string]bool{}
	running := ""
	for _, line := range strings.Split(strings.TrimSpace(string(content)), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case leaseHandoverSpanStart:
			require.Empty(t, running, "a command starts only after the last one ended:\n%s", content)
			running = fields[1]
			require.NotContains(t, seen, running, "each package runs once")
			seen[running] = true
			started = append(started, running)
		case leaseHandoverSpanEnd:
			require.Equal(t, running, fields[1], "the command that started ends next:\n%s", content)
			running = ""
		}
	}
	return started
}

// TestExecutionClaimAheadStartsTheNextTaskOnAOneSlotNode: a node of one
// slot running independent tasks proposes the next one while a command runs,
// is granted it beyond its capacity, counted apart by the first node, and
// starts it only once that command has ended. Its journal never counts more
// than its one slot, every task is claimed and run once, and no two commands
// ever run at once.
func TestExecutionClaimAheadStartsTheNextTaskOnAOneSlotNode(t *testing.T) {
	rig := newClaimAheadRig(t, claimAheadHeldScript)
	node := rig.startWorker(leaseHandoverNodeConfig(rig), 0)
	journal := newLeaseHandoverJournal(node, executionNode)
	sampler := startLeaseHandoverSampler(t, journal)
	res := sweepWithClaimAheadGrant(rig, node)
	samples := sampler.finish()
	reply := stopAll(t, []*executionWorker{node})[0]
	log := reply.Stdout + reply.Stderr
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s\nnode:\n%s", res.Stdout, res.Stderr, log)
	for _, sample := range samples {
		sample.requireConsistent(t)
		require.LessOrEqual(t, sample.Used, 1, "%+v", sample)
	}
	proposed := strings.Count(log, claimAheadProposedMessage)
	granted := strings.Count(log, claimAheadGrantedMessage)
	started := strings.Count(log, claimAheadStartedMessage)
	admitted := strings.Count(res.Stdout+res.Stderr, claimAheadAdmittedMessage)
	t.Logf("%d samples; %d claims proposed ahead, %d granted, %d started, %d admitted by the first node",
		len(samples), proposed, granted, started, admitted)
	require.Equal(t, granted, started, "every granted claim held ahead starts:\n%s", log)
	require.LessOrEqual(t, granted, proposed)
	require.LessOrEqual(t, granted, claimAheadTaskCount-1, "the first task is never held ahead")
	require.Positive(t, granted, "a claim is held ahead of a running command:\n%s", log)
	require.Positive(t, admitted, "the first node admits a claim beyond its capacity")
	require.Equal(t, claimAheadTaskCount, len(claimAheadSpans(t, rig)), "every task ran once")
	counts, _ := pinnedLedgerCounts(t, rig.mailbox)
	require.Equal(t, claimAheadTaskCount, counts[pickupFailoverClaimKind], "every task is claimed once")
	final, ok := journal.read(t)
	require.True(t, ok)
	require.Equal(t, leaseHandoverSample{Version: 1, Capacity: 1}, final, "every lease settled")
}

// TestExecutionClaimAheadIsProposedOnlyInCompilation: interpretation and
// hybrid runs sign no claims ahead, and a node proposes none in them.
func TestExecutionClaimAheadIsProposedOnlyInCompilation(t *testing.T) {
	for _, mode := range []string{"interpretation", hybridDistributionModeName} {
		t.Run(mode, func(t *testing.T) {
			rig := newClaimAheadRig(t, claimAheadSpanScript)
			node := rig.startWorker(leaseHandoverNodeConfig(rig), 0)
			res := rig.sweep(nil, "--distribution-mode", mode)
			reply := stopAll(t, []*executionWorker{node})[0]
			log := reply.Stdout + reply.Stderr
			require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s\nnode:\n%s", res.Stdout, res.Stderr, log)
			require.NotContains(t, log, claimAheadProposedMessage)
			require.NotContains(t, res.Stdout+res.Stderr, claimAheadAdmittedMessage)
			require.Equal(t, claimAheadTaskCount, len(claimAheadSpans(t, rig)), "every task ran once")
		})
	}
}

// TestExecutionClaimAheadOfAFailingCommandRunsNoCommandBesideIt: one task's
// command fails while a claim may be held ahead of it. The run fails, no
// command runs beside another, none runs twice, and the node's journal never
// counts more than its one slot and holds no lease at the end.
func TestExecutionClaimAheadOfAFailingCommandRunsNoCommandBesideIt(t *testing.T) {
	rig := newClaimAheadRig(t, claimAheadFailingScript)
	node := rig.startWorker(leaseHandoverNodeConfig(rig), 0)
	journal := newLeaseHandoverJournal(node, executionNode)
	sampler := startLeaseHandoverSampler(t, journal)
	res := sweepWithClaimAheadGrant(rig, node)
	samples := sampler.finish()
	reply := stopAll(t, []*executionWorker{node})[0]
	log := reply.Stdout + reply.Stderr
	require.NotEqual(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s\nnode:\n%s", res.Stdout, res.Stderr, log)
	for _, sample := range samples {
		sample.requireConsistent(t)
		require.LessOrEqual(t, sample.Used, 1, "%+v", sample)
	}
	started := claimAheadSpans(t, rig)
	require.Contains(t, started, claimAheadFailingPackage)
	require.Equal(t, strings.Count(log, claimAheadGrantedMessage), strings.Count(log, claimAheadStartedMessage),
		"every granted claim held ahead is started or reported, none is left:\n%s", log)
	final, ok := journal.read(t)
	require.True(t, ok)
	require.Equal(t, leaseHandoverSample{Version: 1, Capacity: 1}, final, "every lease settled")
}

// TestExecutionClaimAheadOfAKilledNodeNeverStartsAfterItsRestart: the node
// is killed while it holds a granted claim ahead of its running command, and
// served again on the same journal. The claimed task's pending ref was never
// created, so the restarted node never starts its command: no command of it
// runs, none runs twice, and the restarted node recovers the hand-over and
// counts the shared weight once, whatever the first node decides of the two
// attempts whose node died.
func TestExecutionClaimAheadOfAKilledNodeNeverStartsAfterItsRestart(t *testing.T) {
	rig := newClaimAheadRig(t, claimAheadHeldScript)
	defer releaseClaimAheadGate(rig)
	cfg := leaseHandoverNodeConfig(rig)
	state := t.TempDir()
	home := executionNodeHomeEnv(t, state)
	journal := newLeaseHandoverJournalIn(state+"/home", executionNode)
	node := rig.startWorker(cfg, 0, home...)
	first := startClaimAheadSweep(rig)
	grant := waitForClaimAheadGrant(rig, node, first)
	ahead := claimAheadPackage(t, grant.Str(claimAheadTaskField))
	predecessor := claimAheadPackage(t, grant.Str(claimAheadPredecessorField))
	require.Equal(t, []string{predecessor}, claimAheadStarts(t, rig), "only the predecessor started before the kill")
	sample, ok := journal.read(t)
	require.True(t, ok)
	sample.requireConsistent(t)
	require.Equal(t, 1, sample.Used, "%+v", sample)
	require.Equal(t, 1, sample.Handovers, "%+v", sample)
	node.proc.Signal(syscall.SIGKILL)
	// The command may outlive the killed node and keep its output open.
	releaseClaimAheadGate(rig)
	node.proc.Wait()
	restarted := rig.startWorker(cfg, 0, home...)
	res := first.WaitFor(claimAheadRunWait)
	t.Logf("run exit %d", res.Code)
	reply := stopAll(t, []*executionWorker{restarted})[0]
	// The killed command may have been stopped with its node before it
	// logged its end, so only the starts are read here.
	started := claimAheadStarts(t, rig)
	seen := map[string]bool{}
	for _, name := range started {
		require.False(t, seen[name], "%s ran twice: %v\n%s", name, started, reply.Stdout)
		seen[name] = true
	}
	require.NotContains(t, started, ahead, "the claim held ahead of the killed node never started")
	// Both leases stay held, their shared weight counted once, until the
	// first node signs their attempts' end, as for any node killed while its
	// command ran (a node keeps capacity after a killed run); the restarted
	// node recovers the hand-over and never counts the slot twice.
	require.Contains(t, reply.Stdout+reply.Stderr, leaseHandoverRecoveredMessage)
	sample, ok = journal.read(t)
	require.True(t, ok)
	sample.requireConsistent(t)
	require.LessOrEqual(t, sample.Used, 1, "%+v", sample)
	require.LessOrEqual(t, sample.Handovers, 1, "%+v", sample)
}

// claimAheadRunning is the packages whose command logged its start and not
// yet its end.
func claimAheadRunning(t *testing.T, rig *executionRig) []string {
	t.Helper()
	content, err := os.ReadFile(rig.builds)
	if os.IsNotExist(err) {
		return nil
	}
	require.NoError(t, err)
	running := map[string]bool{}
	for _, line := range strings.Split(string(content), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		running[fields[1]] = fields[0] == leaseHandoverSpanStart
	}
	var names []string
	for name, isRunning := range running {
		if isRunning {
			names = append(names, name)
		}
	}
	return names
}

// claimAheadStarts is the packages whose command logged its start, in order.
func claimAheadStarts(t *testing.T, rig *executionRig) []string {
	t.Helper()
	content, err := os.ReadFile(rig.builds)
	require.NoError(t, err)
	var started []string
	for _, line := range strings.Split(string(content), "\n") {
		if fields := strings.Fields(line); len(fields) >= 2 && fields[0] == leaseHandoverSpanStart {
			started = append(started, fields[1])
		}
	}
	return started
}
