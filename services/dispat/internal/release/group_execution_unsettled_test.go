// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package release

import (
	"context"
	"fmt"
	"io"
	"os"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

type groupExecutionRunner func(context.Context, string, []string) error

func (run groupExecutionRunner) Run(ctx context.Context, _, command string, env []string, _, _ io.Writer) error {
	return run(ctx, command, env)
}

func TestGroupExecutionRemembersUnsettledLateMemberAfterWinner(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), groupLaneTestTimeout)
	defer cancel()
	lateStarted, releaseLate := make(chan struct{}), make(chan struct{})
	scope := NewGroupExecution(2)
	var called atomic.Bool
	runner := groupExecutionRunner(func(ctx context.Context, command string, env []string) error {
		switch command {
		case "winner":
			select {
			case <-lateStarted:
				return os.WriteFile(stageGroupOutputPath(env), []byte("WIN=kept\n"), 0o600)
			case <-ctx.Done():
				return ctx.Err()
			}
		case "late":
			close(lateStarted)
			select {
			case <-releaseLate:
				return fmt.Errorf("retained child: %w", script.ErrProcessGroupUnsettled)
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		called.Store(true)
		return nil
	})
	seq := Sequence{Runner: runner, Dir: t.TempDir(), FailFast: true, GroupExecution: scope,
		ScriptGroups: []model.ScriptSpan{{Settle: model.SettleRace, Members: []model.ScriptMember{
			{Name: "win", Commands: []string{"winner"}}, {Name: "late", Commands: []string{"late"}},
		}}}}
	outputs, err := seq.RunCollectingOutputs(ctx, "source")
	close(releaseLate)
	scope.Wait()
	require.NoError(t, err)
	require.Equal(t, []plan.Output{{Name: "WIN", Value: "kept", Source: "source"}}, outputs)
	require.True(t, scope.IsUnsettled())
	next := Sequence{Runner: runner, Dir: t.TempDir(), Commands: []string{"next"}, GroupExecution: scope}
	require.ErrorIs(t, next.Run(ctx), script.ErrProcessGroupUnsettled)
	require.False(t, called.Load())
}

func TestGroupExecutionStopsQueuedMemberOnlyForUnsettledProcess(t *testing.T) {
	for _, tc := range []struct {
		name      string
		firstErr  error
		unsettled bool
	}{
		{"running child", script.ErrProcessGroupUnsettled, true},
		{"stopped child", script.ErrProcessGroupStopped, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scope := NewGroupExecution(1)
			var nextCalled bool
			runner := groupExecutionRunner(func(_ context.Context, command string, _ []string) error {
				if command == "first" {
					return tc.firstErr
				}
				nextCalled = true
				return nil
			})
			seq := Sequence{Runner: runner, Dir: t.TempDir(), FailFast: true, GroupExecution: scope,
				ScriptGroups: []model.ScriptSpan{{Settle: model.SettleAny, Members: []model.ScriptMember{
					{Name: "first", Commands: []string{"first"}}, {Name: "next", Commands: []string{"next"}},
				}}}}
			_, err := seq.RunCollectingOutputs(t.Context(), "source")
			scope.Wait()
			require.Equal(t, tc.unsettled, scope.IsUnsettled())
			require.Equal(t, !tc.unsettled, nextCalled)
			if tc.unsettled {
				require.ErrorIs(t, err, script.ErrProcessGroupUnsettled)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestUnsettledPublishGroupStopRetainsItsPhysicalLease(t *testing.T) {
	for _, key := range []string{"beforePublish", "publish"} {
		for _, cause := range []error{script.ErrProcessGroupUnsettled, script.ErrProcessGroupStopped} {
			t.Run(key+"/"+cause.Error(), func(t *testing.T) {
				commands := []string{"winner", "unknown"}
				space := &model.Space{Name: "libs", PublishScript: []string{"publish"},
					StageScriptGroups: map[string][]model.ScriptSpan{key: {{Settle: model.SettleRace, Members: []model.ScriptMember{
						{Name: "first", Commands: commands[:1]}, {Name: "second", Commands: commands[1:]},
					}}}},
				}
				if key == "beforePublish" {
					space.BeforePublishScript = commands
				} else {
					space.PublishScript = commands
				}
				p, _ := shellPlan(t, space)
				probe := newLaneProbe()
				e := laneExecutor(probe, 2, true)
				var authorized, physicalReleased, childObserved bool
				e.Runner = groupLaneRunner(func(_ context.Context, _, command string) error {
					if command == "unknown" {
						childObserved = true
						return cause
					}
					return nil
				})
				e.BeforePublish = func(context.Context, *plan.Release, []string) error {
					authorized = true
					return nil
				}
				e.LocalTaskLifecycle = func(_ context.Context, id string) (func(context.Context, string) error, error) {
					return func(context.Context, string) error {
						if id == taskGraphID(task{pkg: "core", kind: taskPublish}) {
							physicalReleased = true
						}
						return nil
					}, nil
				}
				results, err := e.runWithCompiledGraph(t.Context(), p, nil)
				require.True(t, childObserved)
				if cause == script.ErrProcessGroupUnsettled {
					require.ErrorIs(t, err, cause)
					require.Equal(t, key == "publish", authorized)
					require.False(t, physicalReleased)
					require.Empty(t, probe.recorded)
					require.NotEqual(t, StatusPublished, results["core"].Status)
					return
				}
				require.NoError(t, err)
				require.True(t, authorized)
				require.True(t, physicalReleased)
				require.Len(t, probe.recorded, 1)
				require.Equal(t, StatusPublished, results["core"].Status)
			})
		}
	}
}
