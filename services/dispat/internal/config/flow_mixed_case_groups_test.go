// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package config

import (
	"testing"

	"github.com/stretchr/testify/require"

	public "github.com/yohimik/dispat/pkg/models"
)

func TestMixedCaseBuiltInFlowGroups(t *testing.T) {
	entry := public.StageConfig{Group: []string{"A", "B"}, Settle: public.SettleRace, Label: "Stage label"}
	flow := &SpaceFlowConfig{Stages: map[string]public.StageConfig{
		"SiGn": entry, "BuIlD": entry, "TeSt": entry, "PuBlIsH": entry,
		"AnNoUnCe": entry, "PrOpAgAtE": entry,
		"LoGiN": {Group: entry.Group, Settle: entry.Settle},
	}}
	require.NoError(t, flow.ValidateStageGroups())
	sc := SpaceConfig{Flow: flow}
	scope := scriptScope{}
	scope.Scripts = map[string]public.Script{"a": {"one"}, "b": {"two"}}
	spans := scope.stageScriptGroups(sc)
	graph, diagnostics, err := resolveStageGraph(sc)
	require.NoError(t, err)
	require.Empty(t, diagnostics)
	version := resolveVersionStage(sc).String()
	for _, name := range []string{"sign", "build", "test", "publish", "announce", "login", version} {
		require.Len(t, spans[name], 1, name)
		require.Equal(t, entry.Settle, spans[name][0].Settle, name)
		if name != "login" {
			graphName := name
			if graphName == public.FlowStagePropagate {
				graphName = public.FlowStageVersion
			}
			require.True(t, graph.IsNode(graphName), name)
			require.Equal(t, entry.Label, resolveStageLabels(sc)[name], name)
		}
	}
	require.Equal(t, []string{"one", "two"}, scope.flowCommands(flow, "login", nil))
	require.Empty(t, userStageNames(flow))
	require.Equal(t, public.FlowStagePropagate, version)
	require.True(t, hasStageObject(flow, "propagate"))
	require.False(t, hasStageObject(mergeFlow(flow, &SpaceFlowConfig{Login: []string{"a"}}), "login"))
	require.ErrorContains(t, refuseSynonymKeys("", nil, nil, &SpaceFlowConfig{
		Stages: map[string]public.StageConfig{"VeRsIoN": entry, "PrOpAgAtE": entry},
	}), "mutually exclusive")
}
