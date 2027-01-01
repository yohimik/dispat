// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"context"
	"testing"
	"testing/synctest"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/config"
)

func TestRootGroupUsesTheConfiguredLocalCapacity(t *testing.T) {
	const (
		oneSlot  = 1
		twoSlots = 2
	)
	for _, tc := range []struct {
		name      string
		stage     string
		build     int
		execution *public.ExecutionConfig
		repoBuild int
		want      int
	}{
		{name: "explicit local cap", stage: "beforeAll", build: twoSlots,
			execution: &public.ExecutionConfig{Concurrency: public.Int(oneSlot)}, want: oneSlot},
		{name: "imported hook uses the entry's local cap", stage: "beforeAll", build: twoSlots,
			execution: &public.ExecutionConfig{Concurrency: public.Int(oneSlot)}, repoBuild: twoSlots, want: oneSlot},
		{name: "imported hook uses the entry's lower build budget", stage: "beforeAll", build: oneSlot,
			repoBuild: twoSlots, want: oneSlot},
		{name: "imported distributed hook exempts the entry's node cap", stage: "beforeAll", build: twoSlots,
			execution: &public.ExecutionConfig{Concurrency: public.Int(oneSlot), Workers: []public.ExecutionWorkerConfig{{}}},
			repoBuild: oneSlot, want: twoSlots},
		{name: "record hook uses the same local cap", stage: "beforeCommit", build: twoSlots,
			execution: &public.ExecutionConfig{Concurrency: public.Int(oneSlot)}, want: oneSlot},
		{name: "lower build budget", stage: "beforeAll", build: oneSlot,
			execution: &public.ExecutionConfig{Concurrency: public.Int(twoSlots)}, want: oneSlot},
		{name: "no execution settings", stage: "beforeAll", build: twoSlots, want: twoSlots},
		{name: "execution cap omitted", stage: "beforeAll", build: twoSlots,
			execution: &public.ExecutionConfig{}, want: twoSlots},
		{name: "distributed node cap does not limit the root hook", stage: "beforeAll", build: twoSlots,
			execution: &public.ExecutionConfig{Concurrency: public.Int(oneSlot), Workers: []public.ExecutionWorkerConfig{{}}}, want: twoSlots},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				const first, second = "first", "second"
				cfg := &config.File{BuildConcurrency: tc.build, Execution: tc.execution,
					Scripts:      map[string]config.Script{first: {first}, second: {second}},
					ScriptGroups: map[string]public.ScriptGroupConfig{"checks": {Members: []string{first, second}}},
				}
				entered := make(chan string, twoSlots)
				release := make(chan struct{})
				runner := rootGroupCommand(func(_ context.Context, command string) error {
					entered <- command
					<-release
					return nil
				})
				root := t.TempDir()
				hooks := &runHooks{cfg: cfg, root: root, runner: runner, log: zerolog.Nop()}
				if tc.repoBuild != 0 {
					const repoName = "imported"
					nodeConfig := &config.File{BuildConcurrency: cfg.BuildConcurrency, Execution: cfg.Execution}
					cfg.BuildConcurrency, cfg.Execution = tc.repoBuild, nil
					a := &App{cfg: nodeConfig, workspace: &config.Workspace{ControlRoot: root,
						Repositories: []config.Repository{{Name: repoName, Root: root, Config: cfg, Imported: true}},
					}}
					hooks = a.newWorkspaceRecorder().byName[repoName].hooks
					hooks.runner = runner
				}
				done := make(chan error, 1)
				go func() {
					if tc.stage == "beforeAll" {
						done <- hooks.runGating(t.Context(), tc.stage, []string{"checks"})
						return
					}
					hooks.run(t.Context(), tc.stage, []string{"checks"})
					done <- nil
				}()
				synctest.Wait()
				beforeRelease := len(entered)
				close(release)
				require.NoError(t, <-done)
				require.Equal(t, tc.want, beforeRelease)
				require.Len(t, entered, twoSlots)
				actual := []string{<-entered, <-entered}
				if tc.want == oneSlot {
					require.Equal(t, []string{first, second}, actual)
				} else {
					require.ElementsMatch(t, []string{first, second}, actual)
				}
			})
		})
	}
}
