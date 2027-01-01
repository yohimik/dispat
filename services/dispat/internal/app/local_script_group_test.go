// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	public "github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

type localGroupRunner func(context.Context, string, string, []string) error

func (r localGroupRunner) Run(ctx context.Context, dir, command string, env []string, _, _ io.Writer) error {
	return r(ctx, dir, command, env)
}

func localGroupFixture(t *testing.T, runner localGroupRunner) *scriptWork {
	t.Helper()
	root := t.TempDir()
	pl := runPlan(root, []string{"a", "b"}, map[string][]string{"b": {"a"}})
	for _, rel := range pl.Releases {
		require.NoError(t, os.MkdirAll(rel.Pkg.Dir, 0700))
	}
	pl.Releases["a"].Pkg.Space = &model.Space{Name: "libs",
		Scripts:      map[string]public.Script{"first": {"prepare", "one"}, "second": {"two"}},
		ScriptGroups: map[string]public.ScriptGroupConfig{"lint": {Members: []string{"first", "second"}}}}
	return &scriptWork{app: runApp(root), pl: pl, miningPlan: pl, name: "lint", args: []string{"--watch"},
		runner: runner, covered: pl.Releases, onError: OnErrorContinue}
}

func localGroupWrite(env []string, value string) error {
	for _, pair := range env {
		if path, ok := strings.CutPrefix(pair, "DISPAT_OUTPUT="); ok {
			return os.WriteFile(path, []byte("DISPAT_OUTPUT_CHOICE="+value+"\n"), 0600)
		}
	}
	return errors.New("missing output file")
}

func TestLocalScriptGroupEarlyFailureSettlesExportsButKeepsLiveFiles(t *testing.T) {
	memberStarted, consumerRan := make(chan struct{}), make(chan struct{})
	var lateDir string
	runner := localGroupRunner(func(ctx context.Context, dir, command string, env []string) error {
		switch command {
		case "prepare":
			return nil
		case "one --watch":
			select {
			case <-memberStarted:
			case <-ctx.Done():
				return ctx.Err()
			}
			assert.NoError(t, os.WriteFile(filepath.Join(dir, "partial"), []byte("ready"), 0600))
			assert.NoError(t, localGroupWrite(env, "partial"))
			return errors.New("first failed")
		case "two --watch":
			lateDir = dir
			assert.NoError(t, os.WriteFile(filepath.Join(dir, "late"), []byte("early write"), 0600))
			close(memberStarted)
			select {
			case <-consumerRan:
			case <-ctx.Done():
				return ctx.Err()
			}
			assert.NoError(t, os.WriteFile(filepath.Join(dir, "late"), []byte("after consumer"), 0600))
			assert.NoError(t, localGroupWrite(env, "late"))
			return errors.New("late failure")
		case "run lint --watch":
			assert.FileExists(t, filepath.Join(dir, "../a/partial"))
			assert.FileExists(t, filepath.Join(dir, "../a/late"))
			close(consumerRan)
			return nil
		}
		return errors.New("unexpected command " + command)
	})
	work := localGroupFixture(t, runner)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	report, err := work.app.runSweep(ctx, work.pl, work.pl.Order, work, sweepOptions{Budget: 2, OnError: OnErrorContinue})
	require.NoError(t, err)
	require.Equal(t, 1, report.Failed)
	require.Equal(t, 1, report.Ran)
	require.Equal(t, work.covered["a"].Pkg.Dir, lateDir)
	data, err := os.ReadFile(filepath.Join(lateDir, "late"))
	require.NoError(t, err)
	require.Equal(t, "after consumer", string(data))
	for _, rel := range work.covered {
		require.Equal(t, []plan.Output{{Name: "CHOICE", Value: "partial", Source: "a:run:first"}}, rel.Outputs)
	}
}

func TestLocalScriptGroupChargesEachMemberAndDrainsQueuedWork(t *testing.T) {
	for _, fail := range []bool{false, true} {
		var mu sync.Mutex
		var calls []string
		work := localGroupFixture(t, func(_ context.Context, dir, command string, env []string) error {
			mu.Lock()
			defer mu.Unlock()
			calls = append(calls, command)
			if command == "prepare" && fail {
				return errors.New("stop this member")
			}
			if command == "two --watch" {
				requirePath := filepath.Join(dir, "late")
				assert.NoError(t, os.WriteFile(requirePath, []byte("two"), 0600))
			}
			return localGroupWrite(env, command)
		})
		rel := work.covered["a"]
		rel.Pkg.BuildWeight = 2
		report, err := work.app.runSweep(t.Context(), work.pl, []string{"a"}, work, sweepOptions{Budget: 2})
		require.NoError(t, err)
		require.Equal(t, 1, report.Resolved)
		if fail {
			require.Equal(t, 1, report.Failed)
			require.Equal(t, []string{"prepare", "two --watch"}, calls)
			require.FileExists(t, filepath.Join(rel.Pkg.Dir, "late"))
			require.Empty(t, rel.Outputs)
		} else {
			require.Equal(t, 1, report.Ran)
			require.Equal(t, []string{"prepare", "one --watch", "two --watch"}, calls)
			require.FileExists(t, filepath.Join(rel.Pkg.Dir, "late"))
			require.Equal(t, []plan.Output{{Name: "CHOICE", Value: "two --watch", Source: "a:run:second"}}, rel.Outputs)
		}
	}
}

func TestLocalScriptGroupPathsUseTheLivePackage(t *testing.T) {
	var live string
	work := localGroupFixture(t, func(_ context.Context, dir, command string, env []string) error {
		artifact := filepath.Join(dir, "artifact")
		assert.Equal(t, live, artifact)
		assert.Contains(t, env, "DISPAT_ARTIFACT_PATH="+artifact)
		assert.Contains(t, env, "DISPAT_OUTPUT_PATH="+artifact)
		assert.Contains(t, env, "DISPAT_OUTPUT_LITERAL=prefix:"+live)
		if command == "prepare" {
			return nil
		}
		return localGroupWrite(env, artifact)
	})
	rel := work.covered["a"]
	live = filepath.Join(rel.Pkg.Dir, "artifact")
	rel.Outputs = []plan.Output{{Name: "PATH", Value: live}, {Name: "LITERAL", Value: "prefix:" + live}}
	rep, err := work.app.runSweep(t.Context(), work.pl, []string{"a"}, work, sweepOptions{Budget: 1})
	require.NoError(t, err)
	require.Equal(t, 1, rep.Ran)
	require.Len(t, rel.Outputs, 3)
	require.Equal(t, plan.Output{Name: "CHOICE", Value: live, Source: "a:run:second"}, rel.Outputs[2])
}
