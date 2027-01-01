// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package models

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestInlineGroupsKeepReservedHookKeys(t *testing.T) {
	for _, trial := range []struct {
		key, reason string
	}{
		{"beforeAll", "reserved"},
		{"beforeCustom", "cannot name a stage group"},
	} {
		t.Run(trial.key, func(t *testing.T) {
			var flow SpaceFlowConfig
			document := `{"` + trial.key + `":{"group":["unit","test"]}}`
			require.ErrorContains(t, json.Unmarshal([]byte(document), &flow), trial.reason)
		})
	}
}
