// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package models

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScriptGroupDeclarationsRoundTrip(t *testing.T) {
	const entries = `{
		"checks":{"group":["test:unit","Lint"],"settle":"all"},
		"Test:Unit":["prepare","check"],
		"lint":"lint command",
		"ordinary":["test:unit","Lint"]
	}`
	for _, declaration := range []any{&File{}, &SpaceConfig{}, &SpaceFile{}, &PackageConfig{}} {
		require.NoError(t, json.Unmarshal([]byte(`{"scripts":`+entries+`}`), declaration), "%T", declaration)
		rendered, err := json.Marshal(declaration)
		require.NoError(t, err)
		var object map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(rendered, &object))
		require.JSONEq(t, entries, string(object["scripts"]), "%T", declaration)
		require.NotContains(t, string(rendered), "ScriptGroups")
		require.NotContains(t, string(rendered), "Origin")
	}
}

func TestScriptGroupOrderedReferences(t *testing.T) {
	var file File
	require.NoError(t, json.Unmarshal([]byte(`{"scripts":{
		"lint":"lint command","unit":["prepare","check"],"ordinary":["unit","lint"],
		"checks":{"GROUP":["UNIT","Lint"]}
	}}`), &file))
	require.Equal(t, []string{"unit", "lint", "prepare", "check", "lint command", "lint command"},
		file.Commands([]string{"ordinary", "CHECKS", "lint"}))
}

func TestScriptGroupShapeDiagnostics(t *testing.T) {
	for _, test := range []struct{ name, object, reason string }{
		{"scalar", `{"group":"unit"}`, "wants an array of script names"},
		{"empty", `{"group":[]}`, "at least two distinct script names"},
		{"singleton", `{"group":["unit"]}`, "at least two distinct script names"},
		{"number", `{"group":["unit",1]}`, "group[1]: wants a script name"},
		{"duplicate", `{"group":["unit","unit"]}`, `repeated member "unit"`},
		{"folded member", `{"group":["unit","UNIT"]}`, `repeated member "UNIT"`},
		{"folded key", `{"group":["a","b"],"GROUP":["a","b"]}`, "one name written twice"},
		{"unsupported field", `{"group":["a","b"],"script":null}`, `unknown key "script"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			var file File
			err := json.Unmarshal([]byte(`{"scripts":{"checks":`+test.object+`}}`), &file)
			require.ErrorContains(t, err, test.reason)
			require.ErrorContains(t, err, "checks")
		})
	}
}

func TestScriptGroupArtifactAliasesKeepTheirAuthoredKeys(t *testing.T) {
	const scripts = `"scripts":{"checks":{"group":["unit","lint"]},"unit":"test","lint":"check"}`
	for _, declaration := range []string{
		`"runArtifacts":{"Checks":["coverage"]}`,
		`"runOutputs":{"Checks":["coverage"]}`,
		`"runArtifacts":{"Checks":["coverage"]},"runOutputs":{"Checks":["coverage"]}`,
	} {
		var file File
		require.NoError(t, json.Unmarshal([]byte(`{`+scripts+`,`+declaration+`}`), &file))
		roots, found := file.FindRunOutputs("CHECKS")
		require.True(t, found)
		require.Equal(t, []string{"coverage"}, roots)
		rendered, err := json.Marshal(file)
		require.NoError(t, err)
		var object map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(rendered, &object))
		require.JSONEq(t, `{"checks":{"group":["unit","lint"]},"unit":"test","lint":"check"}`, string(object["scripts"]))
		var want map[string]json.RawMessage
		require.NoError(t, json.Unmarshal([]byte(`{`+declaration+`}`), &want))
		for _, key := range []string{"runArtifacts", "runOutputs"} {
			if value, ok := want[key]; ok {
				require.JSONEq(t, string(value), string(object[key]))
			} else {
				require.NotContains(t, object, key)
			}
		}
		file.RunArtifacts = map[string][]string{"Checks": {"coverage"}}
		file.RunOutputs = map[string][]string{"Checks": {"dist"}}
		_, err = json.Marshal(file)
		require.ErrorContains(t, err, "runArtifacts and runOutputs")
	}
	var conflict File
	err := json.Unmarshal([]byte(`{`+scripts+`,"runArtifacts":{"Checks":[]},"runOutputs":{}}`), &conflict)
	require.ErrorContains(t, err, "runArtifacts and runOutputs")
}

func TestScriptGroupBuildArtifactChecksSurviveRoundTrip(t *testing.T) {
	const document = `{"scripts":{"checks":{"group":["a","b"]}},"buildArtifacts":[],"buildOutputs":[]}`
	for _, declaration := range []any{&File{}, &SpaceConfig{}, &SpaceFile{}, &PackageConfig{}} {
		require.NoError(t, json.Unmarshal([]byte(document), declaration))
		rendered, err := json.Marshal(declaration)
		require.NoError(t, err)
		var object map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(rendered, &object))
		require.JSONEq(t, "[]", string(object["buildArtifacts"]))
		require.JSONEq(t, "[]", string(object["buildOutputs"]))
		err = json.Unmarshal([]byte(`{"scripts":{"checks":{"group":["a","b"]}},"buildOutputs":["dist"]}`), declaration)
		require.ErrorContains(t, err, "buildArtifacts and buildOutputs")
	}
}
