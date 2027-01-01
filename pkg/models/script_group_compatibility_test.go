// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package models

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScriptGroupReaderPreservesOrdinaryJSON(t *testing.T) {
	// Compare with the released map value, including nil versus empty and
	// malformed sequences where the Script decoder reports the failed index.
	for _, raw := range []string{
		`{}`, `null`, `{"a":null,"b":[]}`, `{"a":"sh -c 'a,b'","A":["C","D"]}`,
		`{"bad":1}`, `{"bad":["OK",2]}`, `{"bad":{"run":"echo"}}`, `{"bad":1,"bad":"echo"}`,
	} {
		var want map[string]Script
		original := json.Unmarshal([]byte(raw), &want)
		var file File
		err := json.Unmarshal([]byte(`{"SCRIPTS":`+raw+`,"stray":false}`), &file)
		if original != nil {
			require.EqualError(t, err, original.Error(), raw)
			continue
		}
		require.NoError(t, err, raw)
		require.Equal(t, want, file.Scripts, raw)
		require.Nil(t, file.ScriptGroups)
	}
}

func TestScriptGroupReaderReplacesOneDeclarationAtATime(t *testing.T) {
	var file File
	for _, document := range []string{
		`{"scripts":{"checks":{"group":["unit","lint"]},"unit":"echo","lint":"exit 0"}}`,
		`{"Scripts":{"checks":"shell text"}}`,
	} {
		require.NoError(t, json.Unmarshal([]byte(document), &file))
	}
	require.Empty(t, file.ScriptGroups)
	require.Equal(t, map[string]Script{"checks": {"shell text"}, "unit": {"echo"}, "lint": {"exit 0"}}, file.Scripts)
	require.NoError(t, json.Unmarshal([]byte(`{"scripts":{"checks":{"group":["lint","unit"]}}}`), &file))
	require.NotContains(t, file.Scripts, "checks")
	require.Equal(t, []string{"exit 0", "echo"}, file.Commands([]string{"checks"}))
	require.NoError(t, json.Unmarshal([]byte(`{"scripts":null}`), &file))
	require.Nil(t, file.Scripts)
	require.Nil(t, file.ScriptGroups)
}
