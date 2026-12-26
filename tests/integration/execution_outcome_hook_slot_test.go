//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
)

func TestExecutionDelegatedBuildFailureReservesAnOutcomeHookSlot(t *testing.T) {
	const (
		capacity           = 1
		firstNode          = "first-outcome"
		packageName        = "core"
		failureHook        = "onfail"
		outcomeTask        = "outcome:core:onFail"
		unrelatedEntryName = "unrelated-entry"
	)
	firstHome := t.TempDir()
	journal := newLeaseHandoverJournalIn(firstHome, firstNode)
	if runtime.GOOS == "darwin" {
		journal.dir = filepath.Join(firstHome, "Library", "Application Support", "dispat", "node-state", filepath.Base(journal.dir))
	}
	// Reserve and release use the summary and the exact lease. The old
	// reuse check walked every entry and failed on this unrelated one.
	leaseDirectory := filepath.Join(journal.dir, "leases")
	entry := shellQuote(filepath.Join(leaseDirectory, unrelatedEntryName))
	recordedLease := filepath.Join(t.TempDir(), "outcome-lease.json")
	captureLease := "cat " + shellQuote(leaseDirectory) + "/*.json > " + shellQuote(recordedLease)
	rig := newExecutionRig(t, func(cfg *models.File) {
		cfg.Execution.Name = firstNode
		cfg.Execution.Concurrency = models.Int(capacity)
		cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyBoth)
		cfg.Scripts["build"] = models.Script{executionRecordingScript + " && : > " + entry + " && exit 4"}
		cfg.Scripts[failureHook] = models.Script{"test -f " + entry + " && rm " + entry + " && " +
			executionOnFailScript + " && " + captureLease}
		space := cfg.Spaces["libs"]
		space.Flow.OnFail = []string{failureHook}
		cfg.Spaces["libs"] = space
	})
	rig.firstHome = firstHome
	workers := rig.startWorkers([]string{executionNode}, capacity)
	defer stopAll(t, workers)

	result := rig.release()

	require.Equal(t, 1, result.Code, "stdout:\n%s\nstderr:\n%s", result.Stdout, result.Stderr)
	require.Equal(t, executionNode, rig.nodesByPackage()[packageName])
	require.Contains(t, executionFailedErrors(result)[packageName], "failed: exit status 4")
	require.Equal(t, executionOrchestratorLabel, executionProbeValue(t, rig, failureHook, packageName),
		"the first node runs the outcome hook after the delegated build fails")
	document, err := os.ReadFile(recordedLease)
	require.NoError(t, err)
	require.NotEmpty(t, document, "the outcome hook observed a lease while it was running")
	var lease struct {
		Intent struct {
			Task   string
			Weight int
		}
	}
	require.NoError(t, json.Unmarshal(document, &lease))
	require.Equal(t, outcomeTask, lease.Intent.Task)
	require.Equal(t, capacity, lease.Intent.Weight)
	sample, exists := journal.read(t)
	require.True(t, exists)
	require.Zero(t, sample.Used, "the outcome hook releases its slot")
	require.Zero(t, sample.Leases)
}
