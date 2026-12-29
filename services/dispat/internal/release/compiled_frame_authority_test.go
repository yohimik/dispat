// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

func TestCompiledFrameRejectsUnrecognizedTaskAndProviderState(t *testing.T) {
	p := mkPlan(planSpec{Names: []string{"core", "app"}, Deps: map[string][]string{"app": {"core"}}})
	compiled, err := newExecutor(execSpec{}).CompileTaskGraph(p)
	require.NoError(t, err)
	build := task{pkg: "app", kind: taskBuild}
	buildID := taskGraphID(build)
	predecessors := make(map[string][]plan.Output)
	for _, before := range compiled.plans["app"].predecessors(build) {
		predecessors[taskGraphID(before)] = nil
	}
	for _, tc := range []struct {
		name      string
		outcome   PackageOutcome
		wantEnv   string
		wantError string
	}{
		{name: "live", outcome: OutcomePublished, wantEnv: "DISPAT_UPDATED_PACKAGES=CORE"},
		{name: "skipped", outcome: OutcomeSkipped, wantEnv: "DISPAT_UPDATED_PACKAGES="},
		{name: "record-blocked", outcome: OutcomeRecordBlocked, wantEnv: "DISPAT_UPDATED_PACKAGES="},
		{name: "unrecognized", outcome: PackageOutcome("unrecognized"), wantError: `invalid provider outcome "unrecognized"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := compiled.PrepareTaskFrame(buildID, TaskFrameState{
				PredecessorOutputs: predecessors,
				ProviderOutcomes:   map[string]PackageOutcome{"core": tc.outcome},
			})
			if tc.wantError != "" {
				require.ErrorContains(t, err, tc.wantError)
				require.Nil(t, got.Release)
				return
			}
			require.NoError(t, err)
			require.Equal(t, buildID, got.TaskID)
			require.Contains(t, got.Env, tc.wantEnv)
		})
	}

	var absent *CompiledTaskGraph
	for _, tc := range []struct {
		name   string
		graph  *CompiledTaskGraph
		taskID string
		want   string
	}{
		{"absent graph", absent, buildID, "no compiled task graph"},
		{"unknown task", compiled, "missing-task", `unknown executable task "missing-task"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.graph.PrepareTaskFrame(tc.taskID, TaskFrameState{PredecessorOutputs: predecessors})
			require.ErrorContains(t, err, tc.want)
			require.Nil(t, got.Release)
			outputs, err := tc.graph.AccumulateTaskOutputs(tc.taskID, predecessors, []plan.Output{{Name: "OUTPUT", Value: "new"}})
			require.ErrorContains(t, err, tc.want)
			require.Empty(t, outputs)
		})
	}
}

func TestPreparedProviderWithoutExecutionAuthorityStopsItsConsumer(t *testing.T) {
	p := mkPublishOrderPlan(models.StageWaitBuild, models.StageWaitBuild)
	runner, tagger := &fakeRunner{}, &fakeTagger{}
	e := newExecutor(execSpec{Runner: runner, Tagger: tagger, Build: 1, Publish: 1})
	compiled, err := e.CompileTaskGraph(p)
	require.NoError(t, err)
	appBuild := taskGraphID(task{pkg: "app", kind: taskBuild})
	spec := PreparedTaskSpec{TaskID: "ui:prepare", Package: "ui", Release: p.Releases["ui"],
		ConsumerTaskIDs: []string{appBuild}, Weight: 1, Placement: PlacementByBuild}
	require.NoError(t, compiled.IncludePreparedTasks([]PreparedTaskSpec{spec}))

	results, err := e.RunCompiled(t.Context(), p, compiled)
	require.ErrorContains(t, err, "prepared task ui:prepare has no execution authority")
	require.Equal(t, -1, runner.indexOf("build app"))
	require.Equal(t, -1, runner.indexOf("publish app"))
	require.NotEqual(t, StatusPublished, results["app"].Status)

	// The same graph starts the consumer once its prepared provider succeeds.
	runner, tagger = &fakeRunner{}, &fakeTagger{}
	e.Runner, e.Tagger = runner, tagger
	var got PreparedTaskSpec
	e.PreparedTask = func(_ context.Context, prepared PreparedTaskSpec) error {
		got = prepared
		return nil
	}
	results, err = e.RunCompiled(t.Context(), p, compiled)
	require.NoError(t, err)
	require.Equal(t, spec, got)
	require.Equal(t, StatusPublished, results["app"].Status)
	require.NotEqual(t, -1, runner.indexOf("build app"))
}

func TestPreparedProviderRegistrationRejectsInvalidAndDuplicateSpecsAtomically(t *testing.T) {
	p := mkPublishOrderPlan(models.StageWaitBuild, models.StageWaitBuild)
	e := newExecutor(execSpec{})
	compiled, err := e.CompileTaskGraph(p)
	require.NoError(t, err)
	before := compiled.Digest()
	spec := PreparedTaskSpec{TaskID: "ui:prepare", Package: "ui", Release: p.Releases["ui"],
		ConsumerTaskIDs: []string{taskGraphID(task{pkg: "app", kind: taskBuild})},
		Weight:          1, Placement: PlacementByBuild}
	invalid := spec
	invalid.Weight = 0

	require.ErrorContains(t, compiled.IncludePreparedTasks([]PreparedTaskSpec{invalid}), "invalid")
	require.ErrorContains(t, compiled.IncludePreparedTasks([]PreparedTaskSpec{spec, spec}), "duplicate")
	require.Empty(t, compiled.PreparedTaskSpecs())
	require.Equal(t, before, compiled.Digest())
	require.NoError(t, compiled.IncludePreparedTasks([]PreparedTaskSpec{spec}))
	require.Equal(t, []PreparedTaskSpec{spec}, compiled.PreparedTaskSpecs())
	require.NotEqual(t, before, compiled.Digest())
	require.Error(t, compiled.IncludePreparedTasks([]PreparedTaskSpec{spec}), "a signed graph does not accept another augmentation")
	require.Equal(t, []PreparedTaskSpec{spec}, compiled.PreparedTaskSpecs())
}
