// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

//go:build unix

package app

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/kit/pkg/clock"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

func groupRunnerFixture(t *testing.T) (*App, string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	owner := filepath.Join(root, "source")
	dir := filepath.Join(owner, "pkg")
	require.NoError(t, os.MkdirAll(dir, 0700))
	workspace := &config.Workspace{ControlRoot: root, Repositories: []config.Repository{
		{Name: config.ControlRepository, Root: root, ConfigPath: filepath.Join(root, "dispat.json"),
			Config: &config.File{Shell: []string{"unused-control-shell", "-c"}}, Control: true, Entry: true},
		{Name: "source", Root: owner, ConfigPath: filepath.Join(owner, "dispat.json"),
			Config: &config.File{Shell: []string{"sh", "-eu", "-c"}}, Imported: true},
	}}
	app := New(Settings{Clock: clock.System{}, Root: root, Config: workspace.Repositories[0].Config,
		Workspace: workspace, Log: zerolog.Nop()})
	return app, dir
}

func TestScriptGroupWorkspaceRunnerPreservesPinsAndOwnerShell(t *testing.T) {
	a, dir := groupRunnerFixture(t)
	pins := newWorkspacePins(a)
	pins.values = map[string]string{"PACKAGE_LIB": "known"}
	host := pins.runner(a.packageRunner())
	var output bytes.Buffer
	err := host.Run(t.Context(), dir,
		`printf '%s:%s:%s:%s' "$PWD" "$DISPAT_INTERNAL_WORKSPACE_ROOT" "$DISPAT_OUTPUT_PACKAGE_LIB" "$DISPAT_ARTIFACT_PACKAGE_LIB"`,
		nil, &output, &output)
	require.NoError(t, err, output.String())
	require.Equal(t, dir+":"+a.root+":known:known", output.String())
}

func TestScriptGroupDockerUsesLiveRootAndStageRuntime(t *testing.T) {
	a, dir := groupRunnerFixture(t)
	// A local stand-in records Docker's argument vector. The real client
	// is unavailable on PATH and no daemon is contacted.
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv(script.DockerImageEnv, "")
	require.NoError(t, os.WriteFile(filepath.Join(bin, "docker"), []byte(`#!/bin/sh
if [ "$1" = run ]; then printf '%s\n' "$@" > ./arguments; fi
`), 0700))
	pin := "example.invalid/sample@sha256:" + strings.Repeat("a", 64)
	space := &model.Space{Runtime: &public.Runtime{Type: public.RuntimeOS},
		Runtimes: &public.Runtimes{Stages: map[string]public.Runtime{"syncLock": {Type: public.RuntimeDocker, Image: pin}}}}
	host := a.packageRunner()
	for _, candidate := range []script.Runnerx{host, newWorkspacePins(a).runner(host)} {
		runner := a.stageRunner(space, "syncLock", candidate)
		require.NoError(t, runner.Run(t.Context(), dir, "refresh", nil, io.Discard, io.Discard))
		path := filepath.Join(dir, "arguments")
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		require.NoError(t, os.Remove(path))
		require.Contains(t, string(data), "type=bind,src="+a.root+",dst="+a.root+"\n")
		require.Contains(t, string(data), "--workdir\n"+dir+"\n")
		require.Contains(t, string(data), "--entrypoint\n"+a.cfg.Shell[0]+"\n"+pin+"\n-c\nrefresh\n")
	}
}

func TestScriptGroupStandaloneRunnerUsesLivePackageDirectory(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	a := runApp(root)
	dir := filepath.Join(root, "pkg")
	require.NoError(t, os.Mkdir(dir, 0700))
	var output bytes.Buffer
	err = a.packageRunner().Run(t.Context(), dir, "pwd -P", nil, &output, &output)
	require.NoError(t, err, output.String())
	require.Equal(t, dir+"\n", output.String())
}
