// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package models

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScriptGroupSettleRoundTripsInEveryDocument(t *testing.T) {
	const entries = `{
	  "default":{"group":["unit","test:Lint"]},
	  "all":{"group":["unit","test:Lint"],"settle":"all"},
	  "first":{"group":["unit","test:Lint"],"settle":"any"},
	  "finish":{"group":["unit","test:Lint"],"settle":"race"}
	}`
	for _, document := range []any{&File{}, &SpaceConfig{}, &SpaceFile{}, &PackageConfig{}} {
		require.NoError(t, json.Unmarshal([]byte(`{"scripts":`+entries+`}`), document))
		data, err := json.Marshal(document)
		require.NoError(t, err)
		var rendered map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(data, &rendered))
		require.JSONEq(t, entries, string(rendered["scripts"]), "%T", document)
	}
}

func TestScriptGroupSettleRejectsInvalidModesAndStageGroups(t *testing.T) {
	for _, mode := range []string{`""`, `"first"`, `"Any"`, `"all "`, `true`, `1`, `["race"]`, `{}`} {
		var document File
		err := json.Unmarshal([]byte(`{"scripts":{"check":{"group":["a","b"],"settle":`+mode+`}}}`), &document)
		require.ErrorContains(t, err, "scripts.check.settle", mode)
		require.ErrorContains(t, err, "all, any", mode)
	}
	var document File
	require.NoError(t, json.Unmarshal([]byte(`{"scripts":{"check":{"group":["a","b"],"settle":null}}}`), &document))
	require.Empty(t, document.ScriptGroups["check"].Settle)
	err := json.Unmarshal([]byte(`{"scripts":{"check":{"group":["a","b"],"settle":"any","SETTLE":"race"}}}`), &document)
	require.ErrorContains(t, err, "one name written twice")
	err = json.Unmarshal([]byte(`{"flow":{"check":{"group":["alpha","beta"],"settle":"any"}}}`), &document)
	require.ErrorContains(t, err, `unknown key "settle"`)
}
