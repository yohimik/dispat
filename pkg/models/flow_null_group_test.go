// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package models

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGroupNullFieldsAreAbsent(t *testing.T) {
	var flow SpaceFlowConfig
	require.NoError(t, json.Unmarshal([]byte(`{"login":{"group":["a","b"],"Settle":null,"label":null,"before":null,"after":null,"parallel":null,"script":null},"build":{"group":["b","a"],"settle":null}}`), &flow))
	for _, name := range []string{"build", "login"} {
		require.Empty(t, flow.Stages[name].Settle)
	}
	entry, err := NormalizeScriptEntry(map[string]any{"group": []string{"a", "b"}, "settle": nil}, "scripts.check", readFlowList)
	require.NoError(t, err)
	require.NotNil(t, entry.Group)
	require.Empty(t, entry.Group.Settle)
}

func TestLoginGroupPrefersCommandConflictDiagnostic(t *testing.T) {
	var flow SpaceFlowConfig
	require.ErrorContains(t, json.Unmarshal([]byte(`{"login":{"group":["a","b"],"script":"c","label":"Login"}}`), &flow), "script or group")
	require.ErrorContains(t, json.Unmarshal([]byte(`{"login":{"group":["a","b"],"script":null,"label":"Login"}}`), &flow), "login group accepts only group and settle")
}
