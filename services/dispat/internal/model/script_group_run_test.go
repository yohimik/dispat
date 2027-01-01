// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package model

import (
	"testing"

	"github.com/stretchr/testify/require"
	public "github.com/yohimik/dispat/pkg/models"
)

func TestRunScriptGroupSkipsOnlyMissingMembers(t *testing.T) {
	space := &Space{
		Scripts: map[string]public.Script{"UNIT": {"prepare", "check"}, "lint": {"scan"}},
		ScriptGroups: map[string]public.ScriptGroupConfig{
			"Checks": {Members: []string{"test:Lint", "Unit", "absent", "Lint"}},
			"none":   {Members: []string{"a", "b"}},
			"nested": {Members: []string{"unit", "checks"}},
		},
	}
	got, err := space.RunScriptGroup("CHECKS")
	require.NoError(t, err)
	require.Equal(t, []ScriptMember{
		{Name: "Unit", Commands: []string{"prepare", "check"}},
		{Name: "Lint", Commands: []string{"scan"}},
	}, got)
	require.Nil(t, space.ScriptGroup("checks"), "non-run callers require a complete group")
	got, err = space.RunScriptGroup("none")
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Empty(t, got)
	got, err = space.RunScriptGroup("UNIT")
	require.NoError(t, err)
	require.Nil(t, got)
	got, err = space.RunScriptGroup("NESTED")
	require.ErrorContains(t, err, `scripts.nested.group: "checks" is not an ordinary script`)
	require.Nil(t, got)
}
