// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

func TestExecutionPreparedBuildListsReleasingProvider(t *testing.T) {
	rig := newExecutionPrepareWorkspace(t, func(_ *harness.Repo, cfg *models.File) {
		cfg.Execution.Workers = cfg.Execution.Workers[:1]
		cfg.Dependencies = append(cfg.Dependencies, models.DependencyConfig{Consumer: "assets", Provider: "solo"})
		cfg.Scripts["build"] = models.Script{executionPrepareBuild,
			`printf 'probe-listing %s <%s>|<%s>\n' "$DISPAT_PACKAGE" "$DISPAT_UPDATED_PACKAGES" "$DISPAT_DEPENDENCIES" >> "$DISPAT_IT_EXECUTION_LOG"`}
		cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator)
	})
	rig.commitTo("release the consumer and the upstream provider", "ui", "solo")
	require.ElementsMatch(t, []string{"ui", "solo"}, executionPlannedPackages(t, rig))
	workers := rig.startWorkers([]string{executionNode}, 1)
	defer stopAll(t, workers)
	res := rig.repo.CommandEnv(rig.env(), "release", "--return-endpoint", rig.returnURL,
		"--distribution-mode", string(models.DistributionModeCompilation))
	require.Equal(t, 0, res.Code, "%s\n%s", res.Stdout, res.Stderr)
	require.Equal(t, []string{"assets:" + executionPrepareKind}, executionPrepareTasks(t, rig.mailbox))
	require.True(t, rig.repo.IsTagged("solo@1.1.0"))
	require.False(t, rig.repo.IsTagged("assets@1.1.0"))
	require.Contains(t, readFileString(t, rig.builds), "probe-listing assets <SOLO>|<solo: 1.0.0 -> 1.1.0>\n")
}

const fx17WriteOutput = `test -f "$DISPAT_OUTPUT" && printf 'FX17_PROBE=true\n' >> "$DISPAT_OUTPUT"`

func TestStandaloneAutoversionSyncLockReceivesOutputFile(t *testing.T) {
	r := harness.New(t)
	cfg := libsConfig(echoBuild, 1)
	cfg.Scripts["regen"] = models.Script{fx17WriteOutput}
	cfg.Spaces["libs"] = models.SpaceConfig{
		Path: models.PathList{"packages"}, Flow: buildPublish(),
		AutoVersion: &models.AutoVersionConfig{Manifests: "none", SyncLock: []string{"regen"}},
	}
	r.WriteConfigModel(cfg)
	seedManifest(r, "packages", "core")
	r.Commit("feat(core): bootstrap")
	res := r.Command("autoversion")
	require.Equal(t, 0, res.Code, "%s\n%s", res.Stdout, res.Stderr)
	require.Contains(t, res.Stdout, "syncLock succeeded")
}

func TestReleaseClosingSyncLockReceivesOutputFile(t *testing.T) {
	r := harness.New(t)
	cfg := harness.BaseFile(1)
	cfg.Scripts = map[string]models.Script{
		"build":   {`if [ "$DISPAT_PACKAGE" = util ]; then exit 1; fi`},
		"publish": {"echo publishing"},
		"regen":   {fx17WriteOutput, sharedLockRegenerator},
	}
	cfg.Spaces = map[string]models.SpaceConfig{
		"libs": {Path: models.PathList{"packages"}, Flow: buildPublish(),
			AutoVersion: &models.AutoVersionConfig{SyncLock: []string{"regen"}}},
	}
	cfg.Commit = &models.CommitConfig{Enabled: models.Bool(true), Include: []string{"lock.txt"}}
	r.WriteConfigModel(cfg)
	seedManifest(r, "packages", "core")
	seedManifest(r, "packages", "util")
	r.WriteFile("lock.txt", "packages/core 0.0.0\npackages/util 0.0.0\n")
	r.Commit("feat(core,util): bootstrap")
	res := r.Release()
	require.Equal(t, 1, res.Code, "%s\n%s", res.Stdout, res.Stderr)
	require.True(t, r.IsTagged("core@0.1.0"))
	require.False(t, r.IsTagged("util@0.1.0"))
	require.Contains(t, res.Stdout, "syncLock re-run for the shared include paths")
	require.Equal(t, "packages/core 0.1.0\npackages/util 0.0.0", strings.TrimSpace(r.Git("show", "HEAD:lock.txt")))
}
