// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package release

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/model"
)

type scriptCapacityRunner struct {
	entered chan string
	unblock chan struct{}
	active  atomic.Int32
}

func (r *scriptCapacityRunner) Run(ctx context.Context, _, command string, _ []string, _, _ io.Writer) error {
	switch command {
	case "zeta":
		return errors.New("zeta failed")
	case "alpha", "failed":
		r.active.Add(1)
		defer r.active.Add(-1)
		r.entered <- command
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-r.unblock:
		}
	}
	return nil
}

func TestGroupedBuildKeepsOneSlotWhileDraining(t *testing.T) {
	p, _ := shellPlan(t, loadStageGroupSpace(t, stageGroupConfig))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	runner := &scriptCapacityRunner{entered: make(chan string, 2), unblock: make(chan struct{})}
	executor := newExecutor(execSpec{Build: 1, Publish: 1})
	executor.Runner = runner
	done := make(chan map[string]*Result, 1)
	go func() { done <- executor.Run(ctx, p) }()
	var first string
	select {
	case first = <-runner.entered:
	case <-ctx.Done():
		t.Fatalf("neither queued member nor outcome hook started: %v", ctx.Err())
	}
	var concurrent string
	select {
	case concurrent = <-runner.entered:
	case <-time.After(100 * time.Millisecond):
	}
	active := runner.active.Load()
	close(runner.unblock)
	result := <-done
	require.NoError(t, ctx.Err())
	require.Empty(t, concurrent, "%q and %q ran on the same single slot", first, concurrent)
	require.EqualValues(t, 1, active)
	require.Len(t, runner.entered, 1, "the other command must run after the slot is available")
	require.Equal(t, StatusFailed, result["core"].Status)
	require.ErrorContains(t, result["core"].Err, "zeta failed")
}

type discardGroupRunner struct {
	commands []string
	dirs     map[string]string
}

func (r *discardGroupRunner) Run(_ context.Context, dir, command string, env []string, _, _ io.Writer) error {
	r.commands = append(r.commands, command)
	r.dirs[command] = dir
	if command == "bad-export" {
		return os.WriteFile(stageGroupOutputPath(env), []byte("malformed\n"), 0o600)
	}
	return nil
}

func TestRunDiscardingOutputsKeepsGroupBoundaries(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "sub")
	require.NoError(t, os.Mkdir(dir, 0o700))
	runner := &discardGroupRunner{dirs: make(map[string]string)}
	seq := Sequence{
		Runner: runner, Dir: dir, Stage: "syncLock", FailFast: true,
		Commands: []string{"bad-export", "other", "after"},
		ScriptGroups: []model.ScriptSpan{
			{Members: []model.ScriptMember{
				{Name: "bad", Commands: []string{"bad-export"}},
				{Name: "good", Commands: []string{"other"}},
			}},
			{Commands: []string{"after"}},
		},
	}
	require.NoError(t, seq.RunDiscardingOutputs(t.Context(), "syncLock"))
	require.Equal(t, []string{"bad-export", "other", "after"}, runner.commands)
	require.Equal(t, dir, runner.dirs["after"])
	for _, name := range []string{"bad-export", "other"} {
		require.Equal(t, dir, runner.dirs[name])
	}
}

func TestGroupedPublishEntersSharedLaneWithoutPreparingWrites(t *testing.T) {
	space := &model.Space{}
	p, _ := shellPlan(t, space)
	descriptor := Stage{Name: "publish", IsAuthorized: true}
	frame := stage{commands: []string{"registry", "mirror"}}
	tc := &taskCtx{run: &run{}, rel: p.Releases["core"], stage: descriptor}
	require.Equal(t, laneShared, tc.resolvePreparingMode(frame).mode)

	space.StageScriptGroups = map[string][]model.ScriptSpan{
		"publish": {{Members: []model.ScriptMember{
			{Name: "registry", Commands: []string{"registry"}},
			{Name: "mirror", Commands: []string{"mirror"}},
		}}},
	}
	require.Equal(t, laneShared, tc.resolvePreparingMode(frame).mode)
}
