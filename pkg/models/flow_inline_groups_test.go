// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package models

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestInlineFlowGroupRoundTripsBuiltInEntries(t *testing.T) {
	const document = `{
	  "sign":{"group":["unit:one","integration"]},
	  "propagate":{"group":["unit:one","integration"],"settle":"all","label":"Version"},
	  "build":{"group":["unit:one","integration"]},
	  "test":{"group":["integration","unit:one"],"settle":"race","label":"Verify","after":["build"],"parallel":["lint"]},
	  "publish":{"group":["unit:one","integration"]},
	  "announce":{"group":["unit:one","integration"]},
	  "login":{"group":["unit:one","integration"],"settle":"any"},
	  "checks":{"group":["unit","lint"]}
	}`
	var flow SpaceFlowConfig
	require.NoError(t, json.Unmarshal([]byte(document), &flow))
	encoded, err := json.Marshal(flow)
	require.NoError(t, err)
	require.JSONEq(t, document, string(encoded))
	var decoded SpaceFlowConfig
	require.NoError(t, json.Unmarshal(encoded, &decoded))
	require.Equal(t, flow, decoded)
}

func TestInlineFlowGroupKeepsExistingCommandRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, input, diagnostic string
	}{
		{"both command forms", `{"test":{"group":["a","b"],"script":"c"}}`, "script or group"},
		{"mode without group", `{"test":{"script":"c","settle":"all"}}`, "unknown key"},
		{"login label", `{"login":{"group":["a","b"],"label":"Login"}}`, "login"},
		{"login before", `{"login":{"group":["a","b"],"before":"publish"}}`, "login"},
		{"login after", `{"login":{"group":["a","b"],"after":"build"}}`, "login"},
		{"login parallel", `{"login":{"group":["a","b"],"parallel":"build"}}`, "login"},
		{"hook", `{"beforeX":{"group":["a","b"]}}`, "cannot name a stage group"},
		{"renamed", `{"tests":{"group":["a","b"]}}`, "use flow.test"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var flow SpaceFlowConfig
			require.ErrorContains(t, json.Unmarshal([]byte(tc.input), &flow), tc.diagnostic)
		})
	}
}
