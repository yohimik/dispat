// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package models

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScriptGroupKeysExcludeStagePlacement(t *testing.T) {
	for _, key := range []string{"before", "AFTER", "parallel", "label"} {
		var cfg File
		err := json.Unmarshal([]byte(`{"scripts":{"checks":{"group":["unit","lint"],"`+key+`":"build"}}}`), &cfg)
		require.ErrorContains(t, err, `unknown key "`+key+`"`)
		require.ErrorContains(t, err, "group and settle")
	}
	var flow SpaceFlowConfig
	require.NoError(t, json.Unmarshal([]byte(`{"test":{"group":["unit","lint"],"label":"checks",
		"before":"publish","after":"build","parallel":"audit","settle":"race"}}`), &flow))
	check := flow.Stages["test"]
	require.Equal(t, "checks", check.Label)
	require.Equal(t, []string{"publish"}, check.Before)
	require.Equal(t, []string{"build"}, check.After)
	require.Equal(t, []string{"audit"}, check.Parallel)
	require.Equal(t, "race", check.Settle)
}
