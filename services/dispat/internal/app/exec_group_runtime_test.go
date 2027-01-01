// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

func TestExecScriptGroupUsesMemberRuntimesThroughDrain(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv(script.DockerImageEnv, "")
	require.NoError(t, os.WriteFile(filepath.Join(bin, "docker"), []byte(`#!/bin/sh
if [ "$1" = run ]; then printf '%s\n' "$@" >> ./arguments; fi
`), 0700))
	first := "example.invalid/first@sha256:" + strings.Repeat("a", 64)
	last := "example.invalid/last@sha256:" + strings.Repeat("b", 64)
	group := "example.invalid/group@sha256:" + strings.Repeat("c", 64)
	var cfg config.File
	require.NoError(t, json.Unmarshal([]byte(`{"scripts":{
		"first":"echo first", "local":"echo local > host", "last":"echo last",
		"join":{"group":["first","local","last"],"settle":"race"}
	}}`), &cfg))
	cfg.Runtime = &public.Runtime{Type: public.RuntimeOS}
	cfg.Runtimes = &public.Runtimes{Scripts: map[string]public.Runtime{
		"FIRST": {Type: public.RuntimeDocker, Image: first}, "last": {Type: public.RuntimeDocker, Image: last},
		"join": {Type: public.RuntimeDocker, Image: group},
	}}
	app := execRepo(t, &cfg)
	code, err := app.Exec(t.Context(), ExecOptions{Dir: app.root, Script: "join"})
	require.NoError(t, err)
	require.Zero(t, code)
	got, err := os.ReadFile(filepath.Join(app.root, "arguments"))
	require.NoError(t, err)
	require.Contains(t, string(got), first+"\n-c\necho first\n")
	require.Contains(t, string(got), last+"\n-c\necho last\n")
	require.NotContains(t, string(got), group)
	require.NotContains(t, string(got), "echo local")
	require.FileExists(t, filepath.Join(app.root, "host"))
}

func TestExecScriptGroupContinuesAfterMemberRuntimeRefusal(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv(script.DockerImageEnv, "")
	require.NoError(t, os.WriteFile(filepath.Join(bin, "docker"), []byte(`#!/bin/sh
echo attempted > "${0%/*}/preflight"
exit 9
`), 0700))
	var cfg config.File
	require.NoError(t, json.Unmarshal([]byte(`{"scripts":{
		"first":"echo invalid > wrong", "local":"echo local > host",
		"join":{"group":["first","local"],"settle":"any"}
	}}`), &cfg))
	cfg.Runtime = &public.Runtime{Type: public.RuntimeOS}
	cfg.Runtimes = &public.Runtimes{Scripts: map[string]public.Runtime{
		"first": {Type: public.RuntimeDocker, Image: "example.invalid/first@sha256:" + strings.Repeat("a", 64)},
	}}
	app := execRepo(t, &cfg)
	code, err := app.Exec(t.Context(), ExecOptions{Dir: app.root, Script: "join"})
	require.NoError(t, err)
	require.Zero(t, code)
	require.FileExists(t, filepath.Join(bin, "preflight"))
	require.NoFileExists(t, filepath.Join(app.root, "wrong"))
	require.FileExists(t, filepath.Join(app.root, "host"))
}
