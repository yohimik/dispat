// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func TestNamedFlowGroupCompilesLikeOrdinaryStages(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "packages", "core"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "packages", "core", "package.json"),
		[]byte(`{"name":"core","version":"0.0.0"}`), 0o644))
	fixtureGit(t, root, "init", "-q")
	fixtureGit(t, root, "config", "user.name", "Test")
	fixtureGit(t, root, "config", "user.email", "test@example.com")
	fixtureGit(t, root, "add", "-A")
	fixtureGit(t, root, "commit", "-qm", "fix(core): first")
	const configSource = `{
		"scripts":{"build":"echo build","alpha":"echo alpha","beta":"echo beta","publish":"echo publish"},
		"runOnly":["choreographer","orchestrator"],
		"buildOutputs":["dist"],
		"spaces":{"libs":{"path":"packages","flow":{
			"build":"build","publish":"publish",%s
		}}}
	}`
	compile := func(flow string) *release.CompiledTaskGraph {
		t.Helper()
		path := filepath.Join(root, "dispat.json")
		require.NoError(t, os.WriteFile(path, []byte(fmt.Sprintf(configSource, flow)), 0o644))
		loaded, err := config.Load(path, nil)
		require.NoError(t, err)
		app := newTestApp(root, loaded, zerolog.Nop())
		selected, err := app.selectedPlan(t.Context(), ReleaseOptions{})
		require.NoError(t, err)
		compiled, err := (&release.Executor{}).CompileTaskGraph(selected)
		require.NoError(t, err)
		return compiled
	}
	ordinary := compile(`"alpha":{"script":"alpha","before":"build","parallel":"beta"},
		"beta":{"script":"beta","before":"build"}`)
	grouped := compile(`"alpha":"alpha","beta":"beta",
		"checks":{"group":["alpha","beta"],"before":"build"}`)
	require.Equal(t, ordinary.TaskShapes(), grouped.TaskShapes())
	ordinaryReservations := ordinary.ReservationStages()
	groupedReservations := grouped.ReservationStages()
	require.Len(t, groupedReservations, len(ordinaryReservations))
	var stages []string
	for index, reservation := range groupedReservations {
		plainReservation := ordinaryReservations[index]
		require.Equal(t, plainReservation.TaskID, reservation.TaskID)
		require.Equal(t, plainReservation.Release.Pkg.Name, reservation.Release.Pkg.Name)
		require.Equal(t, plainReservation.Release.Pkg.Dir, reservation.Release.Pkg.Dir)

		// The exported descriptor compares placement and input semantics.
		// Compiling its frame below exercises the unexported callback.
		plainDescriptor, err := json.Marshal(plainReservation.Descriptor)
		require.NoError(t, err)
		groupDescriptor, err := json.Marshal(reservation.Descriptor)
		require.NoError(t, err)
		require.Equal(t, plainDescriptor, groupDescriptor)

		plain, err := ordinary.CompileFrameTemplate(reservation.TaskID)
		require.NoError(t, err)
		group, err := grouped.CompileFrameTemplate(reservation.TaskID)
		require.NoError(t, err)
		require.Equal(t, plain.TaskID, group.TaskID)
		require.Equal(t, plain.Stage, group.Stage)
		require.Equal(t, plain.Frame, group.Frame)
		require.Equal(t, plain.StaticEnv, group.StaticEnv)
		require.Equal(t, plain.Dir, group.Dir)
		stages = append(stages, group.Stage)
		if group.Stage == "alpha" || group.Stage == "beta" {
			require.Equal(t, release.InputsProviderOutputs, group.Descriptor.Inputs, "pre-build checks use provider inputs")
			require.NotContains(t, group.Descriptor.OwnOutputStages, "build")
			require.Equal(t, []string{"echo " + group.Stage}, group.Frame.Commands)
		}
	}
	require.ElementsMatch(t, []string{"build", "alpha", "beta"}, stages)
}
