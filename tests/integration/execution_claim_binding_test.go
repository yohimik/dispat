// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, claim admission (SPEC §28.3): under bootstrap protocol 5 the first
// node admits a proposal bound to an earlier ledger position when nothing the
// claim depends on changed, so nodes that read one feed position are not
// refused for each other's claims.

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	executionClaimBindingTaskCount = 12
	// executionClaimBindingExtraProposals bounds the refused proposals of a
	// twelve-task run on two one-slot nodes: under the earlier rule every
	// ledger write fenced the other node's proposal (2.2 to 2.4 proposals
	// per claim); under protocol 5 only a collision on the same task or its
	// preparation refuses one.
	executionClaimBindingExtraProposals = 4
	executionClaimBindingLaterHead      = "claim admitted at a later ledger head"
	// executionClaimBindingContinuationAdmitted is the first node's line for
	// a continuation, which is always admitted at its package settlement
	// transaction's tip, a later head than the one its node read.
	executionClaimBindingContinuationAdmitted = "continuation admitted at the package settlement transaction's tip"
	executionClaimBindingPreviousEnv          = "DISPAT_IT_PREVIOUS_BINARY"
	// executionClaimBindingPreviousSkip is why a mixed-version scenario
	// skips: it is run by hand, and CI names no earlier binary by design.
	executionClaimBindingPreviousSkip = "run by hand: set " + executionClaimBindingPreviousEnv +
		" to an earlier dispat release binary (CI does not set it)"
	executionClaimBindingWindowsSkip    = "the durable distributed node-slot backend is unavailable on Windows"
	executionClaimBindingProtocolText   = "does not implement coordination protocol 5"
	executionClaimBindingUnreadableText = "bootstrap is not authentic"
)

// executionClaimBindingRig is a compilation sweep of independent tasks on
// two one-slot worker nodes, with debug logs on every process.
type executionClaimBindingRig struct {
	rig   *executionRig
	nodes []*executionWorker
	env   []string
}

func newExecutionClaimBindingRig(t *testing.T, workerBin string) executionClaimBindingRig {
	t.Helper()
	names := packageNames(executionClaimBindingTaskCount, "lib")
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	cfg := libsConfig(echoBuild, executionClaimBindingTaskCount)
	cfg.Scripts["tests"] = models.Script{"true"}
	cfg.LogLevel = "debug"
	cfg.Execution = &models.ExecutionConfig{SecretEnv: executionSecretEnv,
		Timeouts: &models.ExecutionTimeoutsConfig{Preflight: 20}}
	workers := []string{executionNode, executionSecondNode}
	for _, name := range workers {
		cfg.Execution.Workers = append(cfg.Execution.Workers,
			models.ExecutionWorkerConfig{Name: name, Endpoint: "file://" + mailbox})
	}
	executionSweepPinnedToWorkers(&cfg)
	seedIndependentPackages(repo, names)
	repo.WriteFile(".gitignore", "/coverage/\n")
	repo.WriteConfigModel(cfg)
	repo.Commit("chore: configure the claim admission sweep")
	rig := newExecutionRigOver(t, repo, mailbox)
	home := t.TempDir()
	env := []string{"HOME=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, "config")}
	nodes := make([]*executionWorker, 0, len(workers))
	for _, name := range workers {
		node := executionWorkerConfig(rig.mailbox, func(settings *models.ExecutionConfig) {
			settings.Name = name
			settings.Concurrency = models.Int(1)
		})
		node.LogLevel = "debug"
		if workerBin == "" {
			nodes = append(nodes, rig.startWorker(node, 0))
			continue
		}
		nodes = append(nodes, startWorkerBin(t, rig, workerBin, node))
	}
	return executionClaimBindingRig{rig: rig, nodes: nodes, env: env}
}

// startWorkerBin starts a serving node from another dispat binary.
func startWorkerBin(t *testing.T, rig *executionRig, bin string, cfg models.File) *executionWorker {
	t.Helper()
	root := writeNodeConfig(t, cfg)
	state := t.TempDir()
	env := append([]string{executionSecretEnv + "=" + executionSecret,
		executionBuildLogEnv + "=" + rig.builds}, executionNodeHomeEnv(t, state)...)
	proc := rig.repo.StartCommandBinEnv(bin, env, "choreographer", "--root", root, "--state-dir", state,
		"--idle-timeout", "60")
	return &executionWorker{t: t, proc: proc, stateDir: state, root: root}
}

const executionHeldAheadClaimProposedMessage = `"message":"claim proposed ahead of the node's running task"`

// executionLoggedClaimProposals counts the claim proposals every node logged.
func executionLoggedClaimProposals(replies []harness.RunResult) int {
	proposals := 0
	for _, reply := range replies {
		log := reply.Stdout + reply.Stderr
		proposals += strings.Count(log, pinnedClaimProposedMessage)
		proposals += strings.Count(log, executionHeldAheadClaimProposedMessage)
	}
	return proposals
}

// TestExecutionClaimBindingAdmitsTwoNodesFromOneFeedPosition: on two
// one-slot nodes a twelve-task compilation sweep needs at most four refused
// proposals in all, counted from the nodes' own proposal logs against the
// signed ledger's claims, and the first node admits at least one claim at a
// later ledger head than the one its node read: an ordinary proposal, or a
// continuation, which is admitted at its settlement transaction's tip.
func TestExecutionClaimBindingAdmitsTwoNodesFromOneFeedPosition(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip(executionClaimBindingWindowsSkip)
	}
	run := newExecutionClaimBindingRig(t, "")
	res := run.rig.sweep(run.env, "--distribution-mode", "compilation")
	replies := stopAll(t, run.nodes)
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	counts, _ := pinnedLedgerCounts(t, run.rig.mailbox)
	proposals := executionLoggedClaimProposals(replies)
	log := res.Stdout + res.Stderr
	laterHead := strings.Count(log, executionClaimBindingLaterHead)
	continuations := strings.Count(log, executionClaimBindingContinuationAdmitted)
	t.Logf("%d proposals for %d claims; %d admitted at a later head, %d continuations", proposals,
		counts[pickupFailoverClaimKind], laterHead, continuations)
	require.Equal(t, executionClaimBindingTaskCount, counts[pickupFailoverClaimKind])
	require.GreaterOrEqual(t, proposals+continuations, counts[pickupFailoverClaimKind],
		"every claim was proposed, in the ordinary way or as an admitted continuation")
	// How many proposals collide, and whether one lands at a later head,
	// depends on how the two nodes' proposals interleave.
	timing := harness.TimingBounds(t)
	require.LessOrEqual(timing, proposals, counts[pickupFailoverClaimKind]+executionClaimBindingExtraProposals)
	require.Positive(timing, laterHead+continuations)
}

// TestExecutionClaimBindingReconcilesALedgerWithLaterHeadClaims: a sealed
// run whose ledger holds claims admitted at a later head than they were bound
// to is replayed and retired by the next command in the same checkout, which
// then runs its own work.
func TestExecutionClaimBindingReconcilesALedgerWithLaterHeadClaims(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip(executionClaimBindingWindowsSkip)
	}
	run := newExecutionClaimBindingRig(t, "")
	first := run.rig.sweep(run.env, "--distribution-mode", "compilation")
	require.Equal(t, 0, first.Code, "stdout:\n%s\nstderr:\n%s", first.Stdout, first.Stderr)
	require.Positive(t, strings.Count(first.Stdout+first.Stderr, executionClaimBindingLaterHead),
		"the ledger holds a claim admitted at a later head")
	base := filepath.Join(run.rig.repo.Root, ".git", "dispat", "return-runs")
	entries, err := os.ReadDir(base)
	require.NoError(t, err)
	prior := ""
	for _, entry := range entries {
		if entry.IsDir() && len(entry.Name()) == 32 {
			prior = entry.Name()
		}
	}
	require.NotEmpty(t, prior)
	require.NoError(t, os.WriteFile(filepath.Join(base, "active-run"), []byte(prior), 0o600))
	second := run.rig.sweep(run.env, "--distribution-mode", "compilation")
	stopAll(t, run.nodes)
	require.Equal(t, 0, second.Code, "stdout:\n%s\nstderr:\n%s", second.Stdout, second.Stderr)
	_, err = os.Stat(filepath.Join(base, "active-run"))
	require.ErrorIs(t, err, os.ErrNotExist, "the earlier run was retired")
}

// executionClaimBindingPreviousBinary is the earlier dispat binary a
// mixed-version scenario runs, named by DISPAT_IT_PREVIOUS_BINARY. These
// scenarios are run by hand; where the variable is unset, as in CI, they skip.
func executionClaimBindingPreviousBinary(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip(executionClaimBindingWindowsSkip)
	}
	previous := os.Getenv(executionClaimBindingPreviousEnv)
	if previous == "" {
		t.Skip(executionClaimBindingPreviousSkip)
	}
	return previous
}

// TestExecutionClaimBindingPreviousReleaseNodeRefusesTheRun: a node of a
// release that does not implement protocol 5 refuses the run before any
// task runs, and the orchestrator's preflight refusal names the protocol.
// It needs the earlier binary in DISPAT_IT_PREVIOUS_BINARY.
func TestExecutionClaimBindingPreviousReleaseNodeRefusesTheRun(t *testing.T) {
	previous := executionClaimBindingPreviousBinary(t)
	run := newExecutionClaimBindingRig(t, previous)
	res := run.rig.sweep(run.env, "--distribution-mode", "compilation")
	stopAll(t, run.nodes)
	require.NotEqual(t, 0, res.Code)
	require.Contains(t, res.Stdout+res.Stderr, executionClaimBindingProtocolText)
	builds, _ := os.ReadFile(run.rig.builds)
	require.Empty(t, strings.TrimSpace(string(builds)), "no task ran")
}

// TestExecutionClaimBindingPreviousReleaseRefusesToRetireTheRun: a release
// that does not implement protocol 5 does not replay a sealed protocol 5 run
// left in the checkout: it refuses the retained bootstrap before it starts
// any work, and the run stays for the release that started it. It needs the
// earlier binary in DISPAT_IT_PREVIOUS_BINARY.
func TestExecutionClaimBindingPreviousReleaseRefusesToRetireTheRun(t *testing.T) {
	previous := executionClaimBindingPreviousBinary(t)
	run := newExecutionClaimBindingRig(t, "")
	first := run.rig.sweep(run.env, "--distribution-mode", "compilation")
	stopAll(t, run.nodes)
	require.Equal(t, 0, first.Code, "stdout:\n%s\nstderr:\n%s", first.Stdout, first.Stderr)
	base := filepath.Join(run.rig.repo.Root, ".git", "dispat", "return-runs")
	entries, err := os.ReadDir(base)
	require.NoError(t, err)
	prior := ""
	for _, entry := range entries {
		if entry.IsDir() && len(entry.Name()) == 32 {
			prior = entry.Name()
		}
	}
	require.NotEmpty(t, prior)
	require.NoError(t, os.WriteFile(filepath.Join(base, "active-run"), []byte(prior), 0o600))
	before, _ := os.ReadFile(run.rig.builds)
	second := run.rig.repo.CommandBinEnv(previous, run.rig.env(run.env...), "run", "tests", "--since", "all",
		"--return-endpoint", run.rig.returnURL, "--distribution-mode", "compilation")
	require.NotEqual(t, 0, second.Code)
	require.Contains(t, second.Stdout+second.Stderr, executionClaimBindingUnreadableText)
	after, _ := os.ReadFile(run.rig.builds)
	require.Equal(t, string(before), string(after), "no task ran")
	_, err = os.Stat(filepath.Join(base, "active-run"))
	require.NoError(t, err, "the run is left for the release that started it")
}

// TestExecutionClaimBindingNodeServesAPreviousReleaseRun: this release's
// nodes serve a run an earlier release orchestrates, which signs an earlier
// protocol: every task is claimed once and the run succeeds. It needs the
// earlier binary in DISPAT_IT_PREVIOUS_BINARY.
func TestExecutionClaimBindingNodeServesAPreviousReleaseRun(t *testing.T) {
	previous := executionClaimBindingPreviousBinary(t)
	run := newExecutionClaimBindingRig(t, "")
	res := run.rig.repo.CommandBinEnv(previous, run.rig.env(run.env...), "run", "tests", "--since", "all",
		"--return-endpoint", run.rig.returnURL, "--distribution-mode", "compilation")
	stopAll(t, run.nodes)
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	counts, _ := pinnedLedgerCounts(t, run.rig.mailbox)
	require.Equal(t, executionClaimBindingTaskCount, counts[pickupFailoverClaimKind])
	require.NotContains(t, res.Stdout+res.Stderr, executionClaimBindingLaterHead)
}
