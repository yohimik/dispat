//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, claim admission (SPEC §28.3), the node's side: a node that held a
// slot for a proposal and stopped before it read the answer settles that slot,
// when it starts again, from the run's signed ledger alone. A refusal that is
// not stale is on the ledger before the answer is sent, so the node finds it,
// though no event the proposal depends on followed its bound position. Its own
// admitted claim keeps its slot.
//
// The node is frozen rather than killed while its answer is decided: a dead
// node's closed connection cancels the request, and with it the decision's
// push. A frozen node keeps the request open, so the decision is written and
// answered, and the node is then killed before it reads the answer.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	// claimSettlementBuildSeconds keeps the admitted build running while the
	// second proposal is decided and the processes are killed.
	claimSettlementBuildSeconds = 10
	claimSettlementWait         = 60 * time.Second
	claimSettlementPoll         = 50 * time.Millisecond
	claimSettlementRefusedKind  = "claim-refused"
	claimSettlementAcceptedKind = "claim-accepted"
	claimSettlementFrameKind    = "frame-ready"
	claimSettlementLeaseDir     = "leases"
	claimSettlementStarted      = `"message":"worker started"`
	// Every event of a task is pushed with its task ref first and the ledger
	// after it; no other push starts that way.
	claimSettlementTaskEventPush = "*--no-follow-tags --force-with-lease=refs/heads/dispat-task-*:[0-9a-f]* " +
		"--force-with-lease=refs/heads/dispat-ledger-*"
)

// claimSettlementScript records the build and keeps it running.
var claimSettlementScript = fmt.Sprintf(`printf '%%s %%s %%s\n' "${DISPAT_EXECUTION_NODE:-orchestrator}" `+
	`"$DISPAT_PACKAGE" "$DISPAT_STAGE" >> "$DISPAT_IT_EXECUTION_LOG" && sleep %d`, claimSettlementBuildSeconds)

// claimSettlementLease is the part of a node-slot lease document this test
// reads.
type claimSettlementLease struct {
	ID     string `json:"id"`
	Intent struct {
		Task string `json:"task"`
	} `json:"intent"`
}

// claimSettlementLeases are the leases a node's account holds, by task.
func claimSettlementLeases(t *testing.T, node *executionWorker) map[string]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(node.stateDir, "home", "config", "dispat", heldCapacityNodeStateDir, "*",
		claimSettlementLeaseDir, "*.json"))
	require.NoError(t, err)
	leases := map[string]string{}
	for _, file := range files {
		content, err := os.ReadFile(file)
		require.NoError(t, err)
		var lease claimSettlementLease
		require.NoError(t, json.Unmarshal(content, &lease), "%s", content)
		leases[lease.Intent.Task] = lease.ID
	}
	return leases
}

// claimSettlementRig is a sweep of independent packages whose builds run
// only on the one node.
func claimSettlementRig(t *testing.T, packages, budget int) *executionRig {
	t.Helper()
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	cfg := libsConfig(echoBuild, budget)
	cfg.Scripts["tests"] = models.Script{claimSettlementScript}
	cfg.Execution = &models.ExecutionConfig{SecretEnv: executionSecretEnv,
		Workers:  []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
		Timeouts: &models.ExecutionTimeoutsConfig{Preflight: 30}}
	executionSweepPinnedToWorkers(&cfg)
	seedIndependentPackages(repo, packageNames(packages, "lib"))
	repo.WriteFile(".gitignore", "/coverage/\n")
	repo.WriteConfigModel(cfg)
	repo.Commit("chore: configure the claim settlement sweep")
	return newExecutionRigOver(t, repo, mailbox)
}

// startClaimSettlementSweep starts the sweep with the push of the given
// ordinal among its task events held.
func startClaimSettlementSweep(t *testing.T, rig *executionRig, heldTaskEvent int) (*harness.Proc, *harness.GitFault) {
	t.Helper()
	fault := harness.NewGitFault(t, harness.GitFault{Pattern: claimSettlementTaskEventPush,
		Nth: heldTaskEvent, Hold: true})
	sweep := rig.repo.StartCommandEnv(rig.env(fault.Env()...), "run", "tests", "--since", "all",
		"--return-endpoint", rig.returnURL)
	require.Eventually(t, fault.IsHeld, claimSettlementWait, claimSettlementPoll,
		"the sweep never reached its task event %d", heldTaskEvent)
	return sweep, fault
}

// claimSettlementEvent waits for the first ledger event of a kind.
func claimSettlementEvent(t *testing.T, rig *executionRig, kind string) executionLateJoinLedgerEvent {
	t.Helper()
	var found executionLateJoinLedgerEvent
	require.Eventually(t, func() bool {
		_, events := pinnedLedgerCounts(t, rig.mailbox)
		for _, event := range events {
			if event.Kind == kind {
				found = event
				return true
			}
		}
		return false
	}, claimSettlementWait, claimSettlementPoll, "no %s event reached the ledger", kind)
	return found
}

// claimSettlementKill ends a process outright, frozen or not.
func claimSettlementKill(proc *harness.Proc) {
	proc.Signal(syscall.SIGKILL)
	_ = proc.Wait()
}

// restartClaimSettlementNode starts a killed node again over its state and
// returns the leases it holds once its retained slots are recovered, which
// is before it reports itself started.
func restartClaimSettlementNode(t *testing.T, rig *executionRig, node *executionWorker) map[string]string {
	t.Helper()
	restarted := node.restart(t, rig.repo, 0, executionBuildLogEnv+"="+rig.builds)
	require.Eventually(t, func() bool {
		stdout, _ := restarted.proc.CapturedOutput()
		return strings.Contains(stdout, claimSettlementStarted)
	}, claimSettlementWait, claimSettlementPoll, "the restarted node never started serving")
	leases := claimSettlementLeases(t, node)
	stopAll(t, []*executionWorker{restarted})
	return leases
}

// TestExecutionClaimRefusalEventSettlesARestartedNodesSlot: a two-slot node
// proposes both tasks of a sweep whose run budget is one. The first is
// admitted; the second is refused for the budget, and the node is frozen
// while the orchestrator writes that refusal and killed once it is on the
// ledger. Started again over its state, the node frees the refused
// proposal's slot by the refusal event, though no event the proposal depends
// on followed its bound position, and keeps the admitted claim's slot.
func TestExecutionClaimRefusalEventSettlesARestartedNodesSlot(t *testing.T) {
	skipDistributedModeOnWindows(t)
	const (
		tasks     = 2
		budget    = 1
		nodeSlots = 2
		// The two frames, the first proposal's claim, then the second
		// proposal's refusal: neither proposal precedes its frame, and the
		// claim precedes the refusal it causes, so the ordinal is fixed.
		refusalTaskEvent = 4
	)
	rig := claimSettlementRig(t, tasks, budget)
	node := rig.startWorkers([]string{executionNode}, nodeSlots)[0]
	sweep, fault := startClaimSettlementSweep(t, rig, refusalTaskEvent)
	counts, _ := pinnedLedgerCounts(t, rig.mailbox)
	require.Equal(t, tasks, counts[claimSettlementFrameKind], "both frames precede the held push")
	require.Equal(t, 1, counts[claimSettlementAcceptedKind], "one claim is admitted before the held push")
	require.Zero(t, counts[claimSettlementRefusedKind], "the held push is the refusal")
	node.proc.Signal(syscall.SIGSTOP)
	leases := claimSettlementLeases(t, node)
	require.Len(t, leases, tasks, "the node holds a slot for each proposal: %v", leases)
	fault.Resume()
	refusal := claimSettlementEvent(t, rig, claimSettlementRefusedKind)
	claimSettlementKill(node.proc)
	claimSettlementKill(sweep)
	require.Equal(t, executionNode, refusal.Node)
	require.Contains(t, leases, refusal.Task)

	after := restartClaimSettlementNode(t, rig, node)
	require.NotContains(t, after, refusal.Task, "the refusal event settles the refused proposal's slot")
	require.Len(t, after, tasks-1, "the admitted claim keeps its slot: %v", after)
}
