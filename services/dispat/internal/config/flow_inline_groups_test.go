// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package config

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/pelletier/go-toml/v2"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/yohimik/dispat/services/dispat/internal/model"
)

func TestInlineFlowGroupsResolvePackageMembersAndKeepStage(t *testing.T) {
	const document = `{
	  "scripts":{"unit:one":"root","integration":"integration","setup":"setup"},
	  "flow":{"login":["setup"]},
	  "spaces":{"libs":{"path":"pkgs","scripts":{"UNIT:ONE":"local"},
	    "flow":{"sign":{"group":["unit:one","integration"]},
	      "test":{"group":["unit:one","integration"],"settle":"race","label":"Verify"},
	      "publish":{"group":["unit:one","integration"]},
	      "announce":{"group":["unit:one","integration"]},
	      "login":{"group":["unit:one","integration"],"settle":"any"},
	      "beforeTest":"setup","postTest":"setup"}}}
	}`
	root := writeRawFile(t, document, "pkgs/core")
	file, err := Load(filepath.Join(root, "dispat.json"), nil)
	require.NoError(t, err)
	pkgs, _, _, err := DiscoverPackages(file, root)
	require.NoError(t, err)
	require.NoError(t, CheckStageGraphs(pkgs))
	space := coreOf(t, pkgs)
	members := []model.ScriptMember{
		{Name: "unit:one", Commands: []string{"local"}},
		{Name: "integration", Commands: []string{"integration"}},
	}
	require.Equal(t, []model.ScriptSpan{{Members: members, Settle: "race"}}, space.StageScriptGroups["test"])
	require.Equal(t, []model.ScriptSpan{{Members: members, Settle: "any"}}, space.StageScriptGroups["login"])
	require.False(t, space.StageGraph.IsNode("login"))
	require.Empty(t, space.UserStages)
	for _, stage := range []string{"sign", "test", "publish", "announce"} {
		require.True(t, space.StageGraph.IsNode(stage))
	}
	for _, stage := range []string{"sign", "publish", "announce"} {
		require.Equal(t, []model.ScriptSpan{{Members: members}}, space.StageScriptGroups[stage])
	}
	require.Equal(t, []string{"local", "integration"}, space.LoginScript)
}

func TestInlineLoginMergeReplacesWholeEntry(t *testing.T) {
	var list, inline SpaceFlowConfig
	require.NoError(t, json.Unmarshal([]byte(`{"login":["setup"]}`), &list))
	require.NoError(t, json.Unmarshal([]byte(`{"login":{"group":["unit","lint"],"settle":"all"}}`), &inline))

	merged := mergeFlow(&inline, &list)
	require.Equal(t, []string{"setup"}, merged.Login)
	require.NotContains(t, merged.Stages, "login")
	merged = mergeFlow(&list, &inline)
	require.Nil(t, merged.Login)
	require.Equal(t, inline.Stages["login"], merged.Stages["login"])

	for _, flow := range []*SpaceFlowConfig{&list, &inline} {
		require.ErrorContains(t, validatePackageLayer("package", PackageConfig{Flow: flow}), "cannot be overridden per package")
	}
}

func TestInlineFlowCanonicalWriterInYAMLAndTOML(t *testing.T) {
	const document = `{"propagate":{"group":["unit:one","lint"],"settle":"all","label":"Version"},
		"login":{"group":["lint","unit:one"],"settle":"race"}}`
	var flow SpaceFlowConfig
	require.NoError(t, json.Unmarshal([]byte(document), &flow))
	canonical, err := flow.MarshalYAML()
	require.NoError(t, err)
	for _, format := range []struct {
		name      string
		marshal   func(any) ([]byte, error)
		unmarshal func([]byte, any) error
	}{
		{"yaml", yaml.Marshal, yaml.Unmarshal},
		{"toml", toml.Marshal, toml.Unmarshal},
	} {
		t.Run(format.name, func(t *testing.T) {
			data, err := format.marshal(canonical)
			require.NoError(t, err)
			var decoded map[string]any
			require.NoError(t, format.unmarshal(data, &decoded))
			wire, err := json.Marshal(decoded)
			require.NoError(t, err)
			require.JSONEq(t, document, string(wire))
			var roundTrip SpaceFlowConfig
			require.NoError(t, json.Unmarshal(wire, &roundTrip))
			require.Equal(t, flow, roundTrip)
		})
	}
}
