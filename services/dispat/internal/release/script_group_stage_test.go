// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package release

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

func loadStageGroupSpace(t *testing.T, document string) *model.Space {
	t.Helper()
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "pkgs", "core"), 0o755))
	file := filepath.Join(root, "dispat.json")
	require.NoError(t, os.WriteFile(file, []byte(document), 0o600))
	cfg, err := config.Load(file, nil)
	require.NoError(t, err)
	packages, _, _, err := config.DiscoverPackages(cfg, root)
	require.NoError(t, err)
	require.Len(t, packages, 1)
	return packages[0].Space
}

const stageGroupConfig = `{
  "scripts":{
    "prepare":"prepare","finish":"finish","before":"before","post":"post","publish":"publish","failed":"failed",
    "checks":{"group":["zeta","alpha"]},
    "zeta":["zeta","zeta-tail"],"alpha":["alpha","alpha-tail"]
  },
  "spaces":{"libs":{"path":"pkgs","flow":{
    "beforeBuild":"before","build":["prepare","checks","finish"],"postBuild":"post","publish":"publish","onFail":"failed"
  }}}
}`

type stageGroupRunner struct {
	first       string
	failure     string
	lateFailure bool
	arrived     chan struct{}
	released    chan struct{}
	firstTail   chan struct{}

	mu     sync.Mutex
	events []string
	envs   map[string][]string
}

func stageGroupOutputPath(env []string) string {
	for _, pair := range env {
		if path, ok := strings.CutPrefix(pair, "DISPAT_ARTIFACT="); ok {
			return path
		}
	}
	return ""
}

func (r *stageGroupRunner) Run(ctx context.Context, dir, command string, env []string, _, _ io.Writer) error {
	r.mu.Lock()
	r.events = append(r.events, command)
	r.envs[command] = slices.Clone(env)
	r.mu.Unlock()
	if command == "failed" && r.failure != "" {
		close(r.released)
	}
	if r.firstTail != nil && command == r.first+"-tail" {
		defer close(r.firstTail)
	}
	if command == "prepare" {
		if err := os.WriteFile(filepath.Join(dir, "prepared.txt"), []byte("before group"), 0o600); err != nil {
			return err
		}
		output := "PREPARED=" + filepath.Join(dir, "prepared.txt") + "\n"
		return os.WriteFile(stageGroupOutputPath(env), []byte(output), 0o600)
	}
	if command != "zeta" && command != "alpha" {
		return nil
	}
	// The first member to write must see the peer already inside its command.
	if command == r.first {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-r.arrived:
		}
	} else {
		close(r.arrived)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-r.released:
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "prepared.txt"))
	if err != nil || string(data) != "before group" {
		return errors.New("member did not receive prepared input")
	}
	if r.failure != "" {
		if err := os.WriteFile(filepath.Join(dir, "settled.txt"), []byte(command), 0o600); err != nil {
			return err
		}
	}
	lines := strings.ToUpper(command) + "=yes\nSHARED=" + command + "\n"
	if err := os.WriteFile(stageGroupOutputPath(env), []byte(lines), 0o600); err != nil {
		return err
	}
	if command == r.failure {
		return errors.New(command + " failed")
	}
	if r.lateFailure && command != r.first {
		return errors.New(command + " failed late")
	}
	return nil
}

func TestGroupedBuildJoinsMembersAndFoldsExportsInDeclarationOrder(t *testing.T) {
	for _, first := range []string{"zeta", "alpha"} {
		for _, outcome := range []string{"pass", "fail", "both-fail"} {
			run := func(t *testing.T) {
				var failure string
				if outcome != "pass" {
					failure = first
				}
				p, dir := shellPlan(t, loadStageGroupSpace(t, stageGroupConfig))
				runner := &stageGroupRunner{first: first, failure: failure, lateFailure: outcome == "both-fail", arrived: make(chan struct{}),
					released: make(chan struct{}), envs: make(map[string][]string)}
				executor := newExecutor(execSpec{Build: 2, Publish: 1})
				executor.Runner = runner
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				defer cancel()
				var result *Result
				if failure == "" {
					result = runStageGroupWithPeerHeld(ctx, t, executor, p, runner)
				} else {
					result = executor.Run(ctx, p)["core"]
				}
				require.NoError(t, ctx.Err())
				require.GreaterOrEqual(t, len(runner.events), 2)
				require.Equal(t, []string{"before", "prepare"}, runner.events[:2])
				require.NotEmpty(t, stageGroupOutputPath(runner.envs["zeta"]))
				require.NotEmpty(t, stageGroupOutputPath(runner.envs["alpha"]))
				require.NotEqual(t, stageGroupOutputPath(runner.envs["zeta"]), stageGroupOutputPath(runner.envs["alpha"]))
				for _, member := range []string{"zeta", "alpha"} {
					require.Contains(t, runner.envs[member], "DISPAT_STAGE=build")
					require.Contains(t, runner.envs[member], "DISPAT_ARTIFACT_PREPARED="+filepath.Join(dir, "prepared.txt"))
					require.Contains(t, runner.envs[member], "DISPAT_ARTIFACTS=PREPARED")
					require.Equal(t, member != failure && !runner.lateFailure, slices.Contains(runner.events, member+"-tail"))
				}
				hook := "post"
				if failure != "" {
					hook = "failed"
					require.Equal(t, StatusFailed, result.Status)
					require.Equal(t, "build", result.FailedStage)
					require.ErrorContains(t, result.Err, first+" failed")
					require.NotContains(t, result.Err.Error(), "failed late")
					data, err := os.ReadFile(filepath.Join(dir, "settled.txt"))
					require.NoError(t, err)
					require.Equal(t, map[string]string{"zeta": "alpha", "alpha": "zeta"}[first], string(data))
					if !runner.lateFailure {
						late := "zeta-tail"
						if first == "zeta" {
							late = "alpha-tail"
						}
						require.Less(t, slices.Index(runner.events, "failed"), slices.Index(runner.events, late))
					}
					require.NotContains(t, runner.events, "finish")
					require.NotContains(t, runner.events, "post")
					require.NotContains(t, runner.events, "publish")
				} else {
					require.Equal(t, StatusPublished, result.Status, "%v", result.Err)
					require.Equal(t, []string{"finish", "post", "publish"}, runner.events[len(runner.events)-3:])
				}
				require.Contains(t, runner.envs[hook], "DISPAT_OUTPUT_SOURCE_SHARED=core:build")
				if failure == "" {
					require.Contains(t, runner.envs[hook], "DISPAT_ARTIFACT_SHARED=alpha")
					require.Contains(t, runner.envs[hook], "DISPAT_OUTPUT_ZETA=yes")
					require.Contains(t, runner.envs[hook], "DISPAT_OUTPUT_ALPHA=yes")
					require.Contains(t, runner.envs["publish"], "DISPAT_ARTIFACT_SHARED=alpha")
					shared, found := p.Releases["core"].Output("SHARED")
					require.True(t, found)
					require.Equal(t, "alpha", shared)
				} else {
					require.Contains(t, runner.envs[hook], "DISPAT_ARTIFACT_SHARED="+first)
					require.Equal(t, first == "zeta", slices.Contains(runner.envs[hook], "DISPAT_OUTPUT_ZETA=yes"))
					require.Equal(t, first == "alpha", slices.Contains(runner.envs[hook], "DISPAT_OUTPUT_ALPHA=yes"))
				}
			}
			t.Run(first+"-first/"+outcome, func(t *testing.T) {
				if outcome == "pass" {
					synctest.Test(t, run)
				} else {
					run(t)
				}
			})
		}
	}
}

// The two members enter together, but the peer waits until the first member
// has run its tail and its output has been collected. In the alpha-first
// case, a completion-order fold now picks zeta, while a declaration-order
// fold picks alpha.
func runStageGroupWithPeerHeld(ctx context.Context, t *testing.T, executor *Executor, p *plan.Plan, runner *stageGroupRunner) *Result {
	t.Helper()
	runner.firstTail = make(chan struct{})
	done := make(chan *Result, 1)
	go func() { done <- executor.Run(ctx, p)["core"] }()
	select {
	case <-runner.firstTail:
	case <-ctx.Done():
		close(runner.released)
		result := <-done
		t.Fatalf("first member did not finish its tail: %v", ctx.Err())
		return result
	}
	synctest.Wait()
	peer := "zeta"
	if runner.first == "zeta" {
		peer = "alpha"
	}
	runner.mu.Lock()
	firstPath := stageGroupOutputPath(runner.envs[runner.first])
	peerPath := stageGroupOutputPath(runner.envs[peer])
	peerTail := slices.Contains(runner.events, peer+"-tail")
	runner.mu.Unlock()
	_, firstCapture := os.Stat(firstPath)
	_, peerCapture := os.Stat(peerPath)
	close(runner.released)
	result := <-done
	require.NotEmpty(t, firstPath)
	require.NotEmpty(t, peerPath)
	require.ErrorIs(t, firstCapture, os.ErrNotExist, "first member's capture must have completed")
	require.NoError(t, peerCapture, "the peer must still own its open sequence")
	require.False(t, peerTail, "the peer must still be held before its tail")
	return result
}

type stageGroupCommandRecorder struct {
	mu       sync.Mutex
	commands []string
	dirs     map[string]string
}

func (r *stageGroupCommandRecorder) Run(_ context.Context, dir, command string, _ []string, _, _ io.Writer) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.commands = append(r.commands, command)
	r.dirs[command] = dir
	if command == "first" {
		return errors.New("boom")
	}
	return nil
}

func TestStageHooksAndSyncLockFinishRemainingGroupMembers(t *testing.T) {
	for _, trial := range []struct {
		name, settings string
		want           []string
		status         Status
	}{
		{"gating", `"flow":{"build":"build","beforeBuild":["checks","outside"]}`,
			[]string{"first", "second", "second-tail"}, StatusFailed},
		{"syncLock", `"autoVersion":{"manifests":"none","syncLock":["checks","outside"]},"flow":{"build":"build"}`,
			[]string{"first", "second", "second-tail"}, StatusFailed},
		{"warn only", `"flow":{"build":"build","publish":"publish","postPublish":["checks","outside"]}`,
			[]string{"build", "publish", "first", "second", "second-tail", "outside"}, StatusPublished},
	} {
		t.Run(trial.name, func(t *testing.T) {
			space := loadStageGroupSpace(t, `{"scripts":{
				"checks":{"group":["bad","good"]},"bad":["first","skipped"],"good":["second","second-tail"],
				"build":"build","publish":"publish","outside":"outside"
			},"spaces":{"libs":{"path":"pkgs",`+trial.settings+`}}}`)
			p, dir := shellPlan(t, space)
			runner := &stageGroupCommandRecorder{dirs: make(map[string]string)}
			executor := newExecutor(execSpec{Build: 2, Publish: 2})
			executor.Runner = runner
			result := executor.Run(t.Context(), p)["core"]
			require.Equal(t, trial.status, result.Status, "%v", result.Err)
			require.ElementsMatch(t, trial.want, runner.commands)
			require.Less(t, slices.Index(runner.commands, "second"), slices.Index(runner.commands, "second-tail"))
			require.Equal(t, dir, runner.dirs["first"])
			require.Equal(t, dir, runner.dirs["second"])
			require.Equal(t, runner.dirs["second"], runner.dirs["second-tail"])
			for _, ordinary := range []string{"build", "publish", "outside"} {
				if slices.Contains(trial.want, ordinary) {
					require.Equal(t, dir, runner.dirs[ordinary])
				}
			}
		})
	}
}

func TestPlanDigestDistinguishesGroupedStageFromSameCommandsInSequence(t *testing.T) {
	grouped := loadStageGroupSpace(t, stageGroupConfig)
	flat := loadStageGroupSpace(t, strings.Replace(stageGroupConfig,
		`"checks":{"group":["zeta","alpha"]}`,
		`"checks":["zeta","zeta-tail","alpha","alpha-tail"]`, 1))
	require.Equal(t, flat.BuildScript, grouped.BuildScript)
	plans := mkPlan(planSpec{Names: []string{"core"}})
	digest := func(space *model.Space) string {
		plans.Releases["core"].Pkg.Space = space
		sum, err := plans.CalculateDigest(plan.DigestInput{})
		require.NoError(t, err)
		return sum
	}
	require.NotEqual(t, digest(flat), digest(grouped))
}
