// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package models

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScriptGroupOnlyDocumentsKeepTheirDeclarations(t *testing.T) {
	// Neither leaf needs to be declared in this layer. In particular a nil
	// command map must not hide a group when the document is written out.
	const entries = `{"Checks":{"group":["unit","test:Lint"]}}`
	for _, document := range []any{&File{}, &SpaceConfig{}, &SpaceFile{}, &PackageConfig{}} {
		require.NoError(t, json.Unmarshal([]byte(`{"scripts":`+entries+`,"buildOutputs":[]}`), document))
		data, err := json.Marshal(document)
		require.NoError(t, err)
		var rendered map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(data, &rendered))
		require.JSONEq(t, entries, string(rendered["scripts"]), "%T", document)
		require.JSONEq(t, "[]", string(rendered["buildOutputs"]))
		require.NotContains(t, rendered, "buildArtifacts")
	}
}
