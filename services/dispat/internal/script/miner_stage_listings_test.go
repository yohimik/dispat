// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package script

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMinerStageListingsDeriveHookNamesAndRejectTaskOverrides(t *testing.T) {
	base, err := NewMinerListings([]string{"DISPAT_PACKAGE=fixture", "DISPAT_STAGE=compileDocs"})
	require.NoError(t, err)
	for _, row := range []struct {
		phase MinerStagePhase
		stage string
	}{
		{phase: MinerStageBefore, stage: "beforeCompileDocs"},
		{phase: MinerStageCommand, stage: "compileDocs"},
		{phase: MinerStageAfter, stage: "postCompileDocs"},
	} {
		view, stage, err := base.ForStagePhase(row.phase)
		require.NoError(t, err)
		require.Equal(t, row.stage, stage)
		runner := &DockerRuntime{minerListings: view}
		env, err := runner.environment(nil)
		require.NoError(t, err)
		require.Equal(t, []dockerVariable{{name: "DISPAT_PACKAGE", value: "fixture"},
			{name: "DISPAT_STAGE", value: row.stage}}, env.file)
		_, err = runner.environment([]string{"DISPAT_STAGE=override"})
		require.ErrorContains(t, err, "task environment cannot override the signed mining listing DISPAT_STAGE")
	}
	require.Equal(t, "compileDocs", base.entries[1].value)
	_, _, err = base.ForStagePhase(MinerStagePhase(100))
	require.Error(t, err)
	missing, err := NewMinerListings([]string{"DISPAT_PACKAGE=fixture"})
	require.NoError(t, err)
	_, _, err = missing.ForStagePhase(MinerStageBefore)
	require.Error(t, err)
}
