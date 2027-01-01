// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package models

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTypedInlineFlowWriterRejectsOnlyInvalidNewFields(t *testing.T) {
	members := []string{"unit:one", "lint"}
	for _, tc := range []struct {
		name, key, diagnostic string
		stage                 StageConfig
		build                 []string
	}{
		{name: "both object commands", key: "build", stage: StageConfig{Group: members, Script: []string{"old"}}, diagnostic: "script or group"},
		{name: "both typed commands", key: "build", stage: StageConfig{Group: members}, build: []string{"old"}, diagnostic: "script or group"},
		{name: "explicit empty replacement conflict", key: "build", stage: StageConfig{Group: members}, build: []string{}, diagnostic: "script or group"},
		{name: "mode without group", key: "build", stage: StageConfig{Settle: "race", Script: []string{"old"}}, diagnostic: "unknown key"},
		{name: "login placement", key: "login", stage: StageConfig{Group: members, After: []string{"test"}}, diagnostic: "login"},
		{name: "login label", key: "login", stage: StageConfig{Group: members, Label: "Registry"}, diagnostic: "login"},
		{name: "invalid mode", key: "build", stage: StageConfig{Group: members, Settle: "illegal"}, diagnostic: "all, any or race"},
		{name: "fresh key", key: "checks", stage: StageConfig{Group: members}, diagnostic: "inline"},
		{name: "hook key", key: "beforeX", stage: StageConfig{Group: members}, diagnostic: "inline"},
		{name: "empty members", key: "test", stage: StageConfig{Group: []string{}}, diagnostic: "at least two"},
		{name: "folded duplicate member", key: "test", stage: StageConfig{Group: []string{"unit", "UNIT"}}, diagnostic: "repeated member"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow := SpaceFlowConfig{Build: tc.build, Stages: map[string]StageConfig{tc.key: tc.stage}}
			_, err := json.Marshal(flow)
			require.ErrorContains(t, err, tc.diagnostic)
			_, err = flow.MarshalYAML()
			require.ErrorContains(t, err, tc.diagnostic)
		})
	}
}

func TestTypedInlineFlowWriterKeepsLegalStageAndLogin(t *testing.T) {
	flow := SpaceFlowConfig{Stages: map[string]StageConfig{
		"propagate": {Group: []string{"unit:one", "lint"}, Settle: "all", Label: "Version", Before: []string{}},
		"login":     {Group: []string{"lint", "unit:one"}, Settle: "race"},
		"checks":    {Script: []string{"ordinary"}},
	}}
	want := `{"propagate":{"group":["unit:one","lint"],"settle":"all","label":"Version","before":[]},
		"login":{"group":["lint","unit:one"],"settle":"race"},"checks":["ordinary"]}`
	encoded, err := json.Marshal(flow)
	require.NoError(t, err)
	require.JSONEq(t, want, string(encoded))
	canonical, err := flow.MarshalYAML()
	require.NoError(t, err)
	encoded, err = json.Marshal(canonical)
	require.NoError(t, err)
	require.JSONEq(t, want, string(encoded))

	var decoded SpaceFlowConfig
	require.NoError(t, json.Unmarshal(encoded, &decoded))
	require.Equal(t, flow.Stages["propagate"], decoded.Stages["propagate"])
	require.Equal(t, flow.Stages["login"], decoded.Stages["login"])
}

func TestTypedInlineFlowWriterKeepsFoldedBuiltInKey(t *testing.T) {
	flow := SpaceFlowConfig{Stages: map[string]StageConfig{
		"LoGiN": {Group: []string{"a", "b"}, Settle: "all"},
	}}
	data, err := json.Marshal(flow)
	require.NoError(t, err)
	require.JSONEq(t, `{"login":{"group":["a","b"],"settle":"all"}}`, string(data))
	flow.Stages["login"] = StageConfig{Group: []string{"d", "e"}}
	_, err = json.Marshal(flow)
	require.ErrorContains(t, err, "written twice")
}
