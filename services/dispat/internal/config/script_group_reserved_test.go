// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScriptGroupNamesIncludeStagesAndHooks(t *testing.T) {
	const document = `{
	  "scripts": {
	    "test:unit":"unit", "test:integration":"integration",
	    "test":{"group":["test:unit","test:integration"]},
	    "build":{"group":["test:integration","test:unit"]},
	    "version":{"group":["test:unit","test:integration"]},
	    "publish":{"group":["test:integration","test:unit"]},
	    "beforeTest":{"group":["test:unit","test:integration"]},
	    "postTest":{"group":["test:integration","test:unit"]}
	  },
	  "spaces":{"libs":{"path":"pkgs","flow":{
	    "version":"version","build":"build","test":"test","beforeTest":"beforeTest",
	    "postTest":"postTest","publish":"publish"
	  }}}
	}`
	pkgs, err := discoverPackages(t, writeRawFile(t, document, "pkgs/core"))
	require.NoError(t, err)
	require.NoError(t, CheckStageGraphs(pkgs))
	space := coreOf(t, pkgs)
	forward := []string{"unit", "integration"}
	reverse := []string{"integration", "unit"}
	require.Equal(t, forward, space.VersionScript)
	require.Equal(t, reverse, space.BuildScript)
	require.Equal(t, forward, space.TestScript)
	require.Equal(t, forward, space.BeforeTestScript)
	require.Equal(t, reverse, space.PostTestScript)
	require.Equal(t, reverse, space.PublishScript)
	commands, found := space.Script("TeSt")
	require.True(t, found)
	require.Equal(t, forward, []string(commands))
}
