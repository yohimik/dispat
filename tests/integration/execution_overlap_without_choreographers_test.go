// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, overlapping publications: execution.overlapPublications relaxes
// the publication lane of a distributed run. A release with no choreographers
// has no such lane, so the setting changes nothing there and says so.

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const publishOverlapLocalNoEffectMessage = "execution.overlapPublications has no effect without choreographers: " +
	"a local release has no publication lane to relax"

// TestExecutionOverlapSettingIsANoOpWithoutChoreographers: the §28.7
// workspace with execution.overlapPublications on and no workers releases
// locally. It logs that the setting has no effect, publishes and tags every
// package once, and still publishes app only after both of its providers.
func TestExecutionOverlapSettingIsANoOpWithoutChoreographers(t *testing.T) {
	rig := newPublishOverlapRig(t, func(repo *harness.Repo) string {
		return timedPublish(repo, "true")
	}, func(cfg *models.File) {
		cfg.Execution.Workers = nil
		cfg.RunOnly = nil
		cfg.LogLevel = "debug"
	})

	res := rig.repo.CommandEnv(rig.env(), "release")

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	_, isLogged := executionLine(res, publishOverlapLocalNoEffectMessage)
	require.True(t, isLogged, "stdout:\n%s", res.Stdout)
	_, isDistributed := executionLine(res, "distributed run started")
	require.False(t, isDistributed, "no choreographer took part")
	publications := rig.repo.Timeline("publications.log")
	require.Len(t, publications, len(executionWorkspacePackages), "every package published once")
	for _, name := range executionWorkspacePackages {
		require.True(t, rig.repo.IsTagged(name+"@0.1.0"), "%s is recorded", name)
	}
	harness.AssertSequential(t, harness.Find(t, publications, "ui"), harness.Find(t, publications, "app"))
	harness.AssertSequential(t, harness.Find(t, publications, "docs"), harness.Find(t, publications, "app"))
}
