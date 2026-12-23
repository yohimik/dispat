// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// A mailbox named by its path in every distribution mode, and across a first
// node's restart.
//
// Interpretation and hybrid read and write the ledger, task and slot refs of
// a path mailbox in place, as compilation does, and a first node that
// restarts reconciles its retained run through the same mailbox. These
// scenarios run what the file:// rig proves in each mode once more with the
// mailbox named by its path, and require the same outcome.

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	pathMailboxFileURLPrefix    = "file://"
	pathMailboxFileURLSpelling  = "file URL"
	pathMailboxPathSpellingName = "path"
)

// findPathMailboxSpelling is the spelling of that name.
func findPathMailboxSpelling(t *testing.T, name string) pathMailboxSpelling {
	t.Helper()
	index := slices.IndexFunc(pathMailboxSpellings, func(spelling pathMailboxSpelling) bool { return spelling.name == name })
	require.NotEqual(t, -1, index, "no mailbox spelling %q", name)
	return pathMailboxSpellings[index]
}

// resolveMailboxSpelling is the spelling a scenario asked for, or the
// file:// URL every rig names its mailbox by when it asked for none.
func resolveMailboxSpelling(spelled []pathMailboxSpelling) pathMailboxSpelling {
	if len(spelled) == 0 {
		return pathMailboxSpelling{name: pathMailboxFileURLSpelling,
			endpoint: func(mailbox string) string { return pathMailboxFileURLPrefix + mailbox }}
	}
	return spelled[0]
}

// spellRigMailbox names the mailbox of every worker link of a run's
// configuration as spelled.
func spellRigMailbox(spelled ...pathMailboxSpelling) func(*models.File) {
	spelling := resolveMailboxSpelling(spelled)
	return func(cfg *models.File) {
		for i := range cfg.Execution.Workers {
			mailbox := strings.TrimPrefix(cfg.Execution.Workers[i].Endpoint, pathMailboxFileURLPrefix)
			cfg.Execution.Workers[i].Endpoint = spelling.endpoint(mailbox)
		}
	}
}

// spellNodeMailbox names a serving node's mailbox as spelled.
func spellNodeMailbox(mailbox string, spelled ...pathMailboxSpelling) func(*models.ExecutionConfig) {
	spelling := resolveMailboxSpelling(spelled)
	return func(settings *models.ExecutionConfig) {
		settings.Endpoint = spelling.endpoint(mailbox)
	}
}

// pathMailboxRunsInMode are the release and the sweep of pathMailboxRuns,
// started in one distribution mode.
func pathMailboxRunsInMode(mode string) []pathMailboxRun {
	args := executionModeArgs(mode)
	runs := slices.Clone(pathMailboxRuns)
	for i := range runs {
		switch runs[i].name {
		case "release":
			runs[i].run = func(rig *executionRig, env []string) harness.RunResult {
				return rig.repo.CommandEnv(rig.env(env...),
					append(append([]string{"release"}, args...), "--return-endpoint", rig.returnURL)...)
			}
		case "run":
			runs[i].run = func(rig *executionRig, env []string) harness.RunResult { return rig.sweep(env, args...) }
		}
	}
	return runs
}

// TestExecutionPathMailboxRunsAsTheTransportDoesInEachMode: in
// interpretation and in hybrid, a distributed release and a distributed
// `dispat run` through a mailbox named by its path end as they end through
// the same mailbox named by a file:// URL: the same exit, placement, tags,
// ledger entries and task history, the task run on the worker, and no
// probe ref or lock left.
func TestExecutionPathMailboxRunsAsTheTransportDoesInEachMode(t *testing.T) {
	skipDistributedModeOnWindows(t)
	for _, mode := range executionModeNamesAfterCompilation {
		for _, run := range pathMailboxRunsInMode(mode) {
			t.Run(mode+"/"+run.name, func(t *testing.T) {
				outcomes := map[string]pathMailboxOutcome{}
				for _, spelling := range pathMailboxSpellings {
					outcome, _ := runPathMailbox(t, run, spelling, false)
					// The ledger is compared as a set of entries: which
					// entries a run writes is the claim, not the order two
					// independent ones landed in.
					slices.Sort(outcome.ledger)
					outcomes[spelling.name] = outcome
				}
				path, transport := outcomes[pathMailboxPathSpellingName], outcomes[pathMailboxFileURLSpelling]
				assert.Equal(t, transport, path)
				assert.Equal(t, executionNode, path.nodes["core"], "the task ran on the worker")
				assert.NotEmpty(t, path.ledger, "the ledger was written")
				assert.Empty(t, path.workers)
				assert.False(t, path.locked)
			})
		}
	}
}

// TestExecutionPathMailboxFirstNodeRestartRefusesUnsealedRelease:
// TestExecutionFirstNodeRestartRefusesUnsealedReleaseInEachMode with the
// mailbox named by its path on both nodes. The release whose first node was
// killed after the peer's claim was accepted is reconciled through the
// mailbox in place and refused, in every mode: no command starts again,
// nothing is tagged, and the lock and run locator stay.
func TestExecutionPathMailboxFirstNodeRestartRefusesUnsealedRelease(t *testing.T) {
	skipDistributedModeOnWindows(t)
	path := findPathMailboxSpelling(t, pathMailboxPathSpellingName)
	for _, mode := range executionAllModeNames {
		t.Run(mode, func(t *testing.T) {
			executionFirstNodeRestartRefusesUnsealedRelease(t, mode, path)
		})
	}
}

// TestExecutionPathMailboxFirstNodeRestartSettlesClaimedSweep:
// TestExecutionFirstNodeRestartSettlesClaimedSweepInEachMode with the
// mailbox named by its path on both nodes. In interpretation and in hybrid
// the restored first node signs Cancel through the mailbox in place, the
// peer acknowledges, the task gets its terminal decision, the command never
// runs twice and the run locator is retired.
func TestExecutionPathMailboxFirstNodeRestartSettlesClaimedSweep(t *testing.T) {
	skipDistributedModeOnWindows(t)
	path := findPathMailboxSpelling(t, pathMailboxPathSpellingName)
	for _, mode := range executionModeNamesAfterCompilation {
		t.Run(mode, func(t *testing.T) {
			choreographySweepRestoresReturnChannelForClaimedPeer(t, mode, path)
		})
	}
}

// TestExecutionPathMailboxFirstNodeRestartRetiresCompletedRelease:
// TestExecutionFirstNodeRestartRetiresCompletedReleaseInEachMode with the
// mailbox named by its path on both nodes. In interpretation and in hybrid
// a completed release whose run locator survived is verified through the
// mailbox in place and retired, with or without its exact lock on the
// remote, and nothing is built or published again.
func TestExecutionPathMailboxFirstNodeRestartRetiresCompletedRelease(t *testing.T) {
	skipDistributedModeOnWindows(t)
	path := findPathMailboxSpelling(t, pathMailboxPathSpellingName)
	for _, mode := range executionModeNamesAfterCompilation {
		t.Run(mode, func(t *testing.T) {
			choreographyReleaseReconcilesCompletedGeneration(t, mode, path)
		})
	}
}
