// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const executionRuntimeProtocolTaskCount = 2

// TestExecutionRuntimeFramePreviousReleaseNodeNeverRunsItOnTheHost: a node of
// a release that predates script runtimes decodes a frame without refusing
// its runtime, so it would run a containerised task on its own host. Such a
// node refuses the run that carries the frame before any task starts, and
// the orchestrator names the protocol. It needs the earlier binary in
// DISPAT_IT_PREVIOUS_BINARY.
func TestExecutionRuntimeFramePreviousReleaseNodeNeverRunsItOnTheHost(t *testing.T) {
	previous := executionClaimBindingPreviousBinary(t)
	names := packageNames(executionRuntimeProtocolTaskCount, "lib")
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	cfg := libsConfig(echoBuild, executionRuntimeProtocolTaskCount)
	cfg.Scripts["tests"] = models.Script{`echo "host $DISPAT_PACKAGE" >> "$` + executionBuildLogEnv + `"`}
	cfg.Runtime = &models.Runtime{Type: models.RuntimeDocker, Image: "node:24@sha256:" + strings.Repeat("a", 64)}
	cfg.Execution = &models.ExecutionConfig{SecretEnv: executionSecretEnv,
		Timeouts: &models.ExecutionTimeoutsConfig{Preflight: 20}}
	cfg.Execution.Workers = append(cfg.Execution.Workers,
		models.ExecutionWorkerConfig{Name: executionNode, Endpoint: "file://" + mailbox})
	executionSweepPinnedToWorkers(&cfg)
	seedIndependentPackages(repo, names)
	repo.WriteFile(".gitignore", "/coverage/\n")
	repo.WriteConfigModel(cfg)
	repo.Commit("chore: configure a containerised sweep")
	rig := newExecutionRigOver(t, repo, mailbox)
	node := executionWorkerConfig(rig.mailbox, func(settings *models.ExecutionConfig) {
		settings.Name = executionNode
		settings.Concurrency = models.Int(1)
	})
	worker := startWorkerBin(t, rig, previous, node)
	home := t.TempDir()
	res := rig.sweep([]string{"HOME=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, "config")},
		"--distribution-mode", "compilation")
	stopAll(t, []*executionWorker{worker})
	require.NotEqual(t, 0, res.Code)
	require.Contains(t, res.Stdout+res.Stderr, executionClaimBindingProtocolText)
	ran, _ := os.ReadFile(rig.builds)
	require.NotContains(t, string(ran), "host", "no task ran on the earlier node's host")
}
