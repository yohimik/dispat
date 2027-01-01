// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/config"
)

func TestExecScriptGroupSettleFallbackUsesWholeBinding(t *testing.T) {
	const document = `{
	  "scripts":{"left":"bad","right":"good","probe":{"group":["left","right"],"settle":"any"}},
	  "spaces":{"libs":{"path":"packages","flow":{},"packages":{
	    "core":{"scripts":{"probe":"ordinary"}},
	    "api":{"scripts":{"probe":{"group":["left","right"]}}}
	  }}}
	}`
	var cfg config.File
	require.NoError(t, json.Unmarshal([]byte(document), &cfg))
	a := execRepo(t, &cfg)
	for _, tc := range []struct {
		from Location
		want []string
		code int
	}{
		{LocationSpace("libs"), []string{"bad", "good"}, 0},
		{LocationPackage("core"), []string{"ordinary"}, 9},
		{LocationPackage("api"), []string{"bad", "good"}, 7},
	} {
		f := &fakeRunner{outcomes: map[string]error{"bad": exitErr(t, 7), "ordinary": exitErr(t, 9)}}
		got, err := a.Exec(t.Context(), ExecOptions{
			Script: "probe", Subject: tc.from, Fallback: true, Dir: a.root, Runner: f,
		})
		require.NoError(t, err)
		require.Equal(t, tc.want, f.ran)
		require.Equal(t, tc.code, got)
	}
}

func TestScriptGroupSettleSurvivesComputeWrite(t *testing.T) {
	const document = `scripts:
  first: "do first"
  second: "do second"
  checks: {group: [second, first], settle: race}
  more: {group: [first, second]}
spaces:
  libs:
    path: packages
    flow: {build: checks}
`
	root := t.TempDir()
	path := filepath.Join(root, "dispat.yaml")
	require.NoError(t, os.WriteFile(path, []byte(document), 0600))
	seedManifest(t, root, "packages/core/package.json", `{"name":"core"}`)
	seedManifest(t, root, "packages/web/package.json", `{"name":"web","dependencies":{"core":"^1"}}`)
	cfg, err := config.Load(path, nil)
	require.NoError(t, err)
	a := newTestApp(root, cfg, zerolog.Nop())
	var out bytes.Buffer
	_, err = a.Compute(t.Context(), path, ComputeOptions{Write: true, Out: &out})
	require.NoError(t, err)
	changed, err := config.Load(path, nil)
	require.NoError(t, err)
	require.NotEmpty(t, changed.Dependencies)
	require.Equal(t, cfg.ScriptGroups, changed.ScriptGroups)
	require.Equal(t, "race", changed.ScriptGroups["checks"].Settle)
	require.Equal(t, []string{"second", "first"}, changed.ScriptGroups["checks"].Members)
	require.Empty(t, changed.ScriptGroups["more"].Settle)
}
