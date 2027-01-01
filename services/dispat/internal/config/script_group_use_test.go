// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScriptGroupUnusedMembersMayDifferBetweenPackages(t *testing.T) {
	root := writeRawFile(t, `{
	  "scripts":{"build":"make","checks":{"group":["unit","test:Lint"]}},
	  "spaces":{"libs":{"path":"pkgs","flow":{"build":"build"}}},
	  "packages":{"core":{"scripts":{"UNIT":"unit"}},"api":{"scripts":{"test:lint":"lint"}}}
	}`, "pkgs/core", "pkgs/api", "pkgs/other")
	pkgs, err := discoverPackages(t, root)
	require.NoError(t, err)
	require.Len(t, pkgs, 3)
	require.NoError(t, CheckStageGraphs(pkgs))
	for _, pkg := range pkgs {
		require.Equal(t, []string{"make"}, pkg.Space.BuildScript)
		require.Equal(t, []string{"unit", "test:Lint"}, pkg.Space.ScriptGroups["checks"].Members)
		require.Nil(t, pkg.Space.StageScriptGroups)
	}
}

func TestScriptGroupMissingMemberStillRejectedWhereUsed(t *testing.T) {
	for _, test := range []struct{ name, field string }{
		{"stage", `"flow":{"build":"checks"}`},
		{"hook", `"flow":{"build":"build","postBuild":"CHECKS"}`},
		{"syncLock", `"flow":{"build":"build"},"autoVersion":{"syncLock":"checks"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := writeRawFile(t, `{
			  "scripts":{"build":"make","checks":{"group":["unit","build"]}},
			  "spaces":{"libs":{"path":"pkgs",`+test.field+`}},
			  "packages":{"core":{"scripts":{"unit":"unit"}}}
			}`, "pkgs/core", "pkgs/other")
			_, err := discoverPackages(t, root)
			require.ErrorContains(t, err, `package "other"`)
			require.ErrorContains(t, err, `scripts.checks.group references unknown script "unit"`)
		})
	}
}

func TestScriptGroupUnusedDeclarationsStillRequireNamedMembers(t *testing.T) {
	path := writeConfigFile(t, "dispat.json", `{
	  "scripts":{"build":"make","checks":{"group":["unit",""]}},
	  "spaces":{"libs":{"path":"pkgs","flow":{"build":"build"}}}
	}`)
	_, err := Load(path, nil)
	require.ErrorContains(t, err, "empty script reference")
}
