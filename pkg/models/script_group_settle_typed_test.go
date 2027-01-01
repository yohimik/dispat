// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package models

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScriptGroupSettleTypedSerialization(t *testing.T) {
	group := ScriptGroupConfig{Members: []string{"a", "b"}}
	data, err := json.Marshal(group)
	require.NoError(t, err)
	require.JSONEq(t, `{"Members":["a","b"],"Origin":""}`, string(data))
	group.Settle = "first"
	_, err = json.Marshal(File{ScriptGroups: map[string]ScriptGroupConfig{"checks": group}})
	require.ErrorContains(t, err, "scripts.checks.settle")
}
