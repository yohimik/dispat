// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package model

import (
	"testing"

	"github.com/stretchr/testify/require"

	public "github.com/yohimik/dispat/pkg/models"
)

func TestScriptGroupSettleMatchesEffectiveBindingByName(t *testing.T) {
	space := &Space{
		Scripts: map[string]public.Script{"a": {"start"}, "b": {"check"}},
		ScriptGroups: map[string]public.ScriptGroupConfig{
			"Checks":  {Members: []string{"a", "b"}, Settle: SettleRace},
			"default": {Members: []string{"a", "b"}},
		},
	}
	require.Equal(t, "race", space.ScriptGroupSettle("cHeCkS"))
	for _, name := range []string{"a", "missing", "default"} {
		require.Empty(t, space.ScriptGroupSettle(name))
	}
	for _, mode := range []string{"all", "any", "race"} {
		require.True(t, IsValidSettle(mode))
	}
	for _, mode := range []string{"", "ALL", "first"} {
		require.False(t, IsValidSettle(mode))
	}
}
