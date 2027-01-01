// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package config

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/model"
)

func TestScriptGroupSpansUseEffectiveStageAndHookNames(t *testing.T) {
	const document = `{
	  "scripts":{"unit":"root unit","lint":["prep","lint"],"checks":{"group":["Unit","LINT"]}},
	  "run":{"postAll":["unit","Checks","lint"]},
	  "spaces":{"libs":{"path":"pkgs","scripts":{"UNIT":"override"},
	    "flow":{
	      "build":"unit","codeScan":{"script":["unit","checks","lint"]},
	      "beforeCodeScan":"CHECKS","postCodeScan":"Checks",
	      "propagate":"checks","beforeVersion":"checks","postPropagate":"checks",
	      "onFail":"checks","onSkip":"checks","login":"checks"
	    },"autoVersion":{"syncLock":"checks"}
	  }}
	}`
	root := writeRawFile(t, document, "pkgs/core")
	file, err := Load(filepath.Join(root, "dispat.json"), nil)
	require.NoError(t, err)
	members := func(unit string) []model.ScriptMember {
		return []model.ScriptMember{
			{Name: "Unit", Commands: []string{unit}},
			{Name: "LINT", Commands: []string{"prep", "lint"}},
		}
	}
	mixed := func(unit string) []model.ScriptSpan {
		return []model.ScriptSpan{
			{Commands: []string{unit}}, {Members: members(unit)}, {Commands: []string{"prep", "lint"}},
		}
	}
	require.Equal(t, mixed("root unit"), ScriptSpans(file, file.Run.PostAll))
	require.Nil(t, ScriptSpans(file, []string{"unit", "lint"}))
	pkgs, _, _, err := DiscoverPackages(file, root)
	require.NoError(t, err)
	space := coreOf(t, pkgs)
	require.Equal(t, members("override"), space.ScriptGroup("ChecKs"))
	require.Nil(t, space.ScriptGroup("UNIT"))
	want := map[string][]model.ScriptSpan{"codeScan": mixed("override")}
	for _, key := range []string{
		"beforeCodeScan", "postCodeScan", "propagate", "beforePropagate", "postPropagate",
		"onFail", "onSkip", "login", "syncLock",
	} {
		want[key] = []model.ScriptSpan{{Members: members("override")}}
	}
	require.Equal(t, want, space.StageScriptGroups)
}
