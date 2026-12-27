// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

const (
	graphRecoveryCore    = "core"
	graphRecoveryAlpha   = "alpha:prepare"
	graphRecoveryZeta    = "zeta:prepare"
	graphRecoveryMissing = "missing:build"
)

func TestPreparedGraphRejectsBrokenEdgesWithoutChangingTheCompiledScheduler(t *testing.T) {
	_, selected, graph := choreographySpecsErrorsFixture(t, "")
	var build, publish string
	for _, shape := range graph.TaskShapes() {
		switch shape.Kind {
		case execution.KindBuild:
			build = shape.ID
		case execution.KindPublish:
			publish = shape.ID
		}
	}
	require.NotEmpty(t, build)
	require.NotEmpty(t, publish)
	digest, shapes := graph.Digest(), graph.TaskShapes()
	core := selected.Releases[graphRecoveryCore].Pkg
	alphaPackage, zetaPackage := *core, *core
	alphaPackage.Name, zetaPackage.Name = "alpha", "zeta"
	alpha := execution.ChoreographyPreparedTask{
		ReservationTask: execution.ReservationTask{Task: graphRecoveryAlpha, Kind: execution.KindPrepare},
		Package:         alphaPackage.Name, Release: &plan.Release{Pkg: &alphaPackage}, Weight: alphaPackage.BuildWeight,
		Consumers: []execution.ChoreographyPreparedConsumer{{Task: publish}, {Package: graphRecoveryCore, Stage: "build"}, {Task: build}},
	}
	zeta := execution.ChoreographyPreparedTask{
		ReservationTask: execution.ReservationTask{Task: graphRecoveryZeta, Kind: execution.KindPrepare},
		Package:         zetaPackage.Name, Release: &plan.Release{Pkg: &zetaPackage}, Weight: zetaPackage.BuildWeight,
		Consumers: []execution.ChoreographyPreparedConsumer{{Task: graphRecoveryAlpha}},
	}
	for _, tc := range []struct {
		name, want string
		change     func(*execution.ChoreographyPreparedTask)
	}{
		{"duplicate compiled task", fmt.Sprintf(choreographyRepeatedPreparedTaskErrorFormat, build),
			func(p *execution.ChoreographyPreparedTask) { p.Task = build }},
		{"unresolved consumer", fmt.Sprintf(choreographyMissingPreparedConsumerErrorFormat, graphRecoveryAlpha),
			func(p *execution.ChoreographyPreparedTask) {
				p.Consumers = []execution.ChoreographyPreparedConsumer{{Task: graphRecoveryMissing}}
			}},
		{"self edge", fmt.Sprintf(choreographyMissingPreparedConsumerErrorFormat, graphRecoveryAlpha),
			func(p *execution.ChoreographyPreparedTask) {
				p.Consumers = []execution.ChoreographyPreparedConsumer{{Task: graphRecoveryAlpha}}
			}},
		{"provider weight drift", fmt.Sprintf(choreographyInvalidPreparedProviderErrorFormat, graphRecoveryAlpha),
			func(p *execution.ChoreographyPreparedTask) { p.Weight++ }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := alpha
			tc.change(&bad)
			require.EqualError(t, includeDiscoveredPreparedReleaseGraph(graph, []execution.ChoreographyPreparedTask{zeta, bad}), tc.want)
			require.Equal(t, digest, graph.Digest())
			require.Equal(t, shapes, graph.TaskShapes())
			require.Empty(t, graph.PreparedTaskSpecs())
		})
	}

	prepared := []execution.ChoreographyPreparedTask{zeta, alpha}
	edges, err := resolvePreparedGraphEdges(graph, prepared)
	require.NoError(t, err)
	wantConsumers := []string{build, publish}
	slices.Sort(wantConsumers)
	require.Equal(t, []preparedGraphEdge{{graphRecoveryAlpha, wantConsumers[0]}, {graphRecoveryAlpha, wantConsumers[1]},
		{graphRecoveryZeta, graphRecoveryAlpha}}, edges)
	require.NoError(t, includeDiscoveredPreparedReleaseGraph(graph, prepared))
	require.NotEqual(t, digest, graph.Digest())
	require.Len(t, graph.PreparedTaskSpecs(), 2)
	require.Equal(t, wantConsumers, graph.PreparedTaskSpecs()[0].ConsumerTaskIDs)
	for _, shape := range graph.TaskShapes() {
		if shape.ID == build || shape.ID == publish {
			require.Contains(t, shape.Predecessors, graphRecoveryAlpha)
		}
	}
}

func TestPreparedGraphDiscoveryRecoversAfterRemovingAProviderCycle(t *testing.T) {
	a, selected, graph := choreographySpecsErrorsFixture(t, "")
	const asset = "asset"
	pkg := *selected.Releases[graphRecoveryCore].Pkg
	space := *pkg.Space
	pkg.Name, pkg.Space = asset, &space
	space.BuildOutputs = []string{"dist"}
	selected.Releases[asset] = &plan.Release{Pkg: &pkg}
	selected.Order = append([]string{asset}, selected.Order...)
	selected.Providers = map[string][]string{graphRecoveryCore: {asset}, asset: {asset}}
	digest := graph.Digest()

	require.EqualError(t, a.includePreparedReleaseGraph(selected, nil), choreographyMissingPreparedCompilerErrorText)
	err := a.includePreparedReleaseGraph(selected, graph)
	require.ErrorContains(t, err, asset)
	require.ErrorContains(t, err, "cycle")
	require.Equal(t, digest, graph.Digest())
	require.Empty(t, graph.PreparedTaskSpecs())

	delete(selected.Providers, asset)
	require.NoError(t, a.includePreparedReleaseGraph(selected, graph))
	require.NotEqual(t, digest, graph.Digest())
	require.Len(t, graph.PreparedTaskSpecs(), 1)
	require.Equal(t, asset+":prepare", graph.PreparedTaskSpecs()[0].TaskID)
}

func TestReleaseTemplateCompilationRequiresAnExecutableFrameForDelegatedTasks(t *testing.T) {
	a, selected, graph := choreographySpecsErrorsFixture(t, "")
	specs, err := releaseChoreographySpecs(selected, graph, choreographySpecsErrorsRoster(choreographySpecsErrorsCapacity))
	require.NoError(t, err)
	index := slices.IndexFunc(specs, func(s execution.ChoreographyTaskSpec) bool { return s.Kind == execution.KindBuild && !s.Virtual })
	require.NotEqual(t, -1, index)
	build := specs[index]
	options := releaseChoreographyTemplateOptions{Compiled: graph, Tasks: []execution.ChoreographyTaskSpec{build},
		Sources: a.resolveInputSources(selected), Shell: a.resolveShell, TaskTimeout: time.Minute}
	for _, tc := range []struct {
		name, want string
		change     func(*releaseChoreographyTemplateOptions)
	}{
		{"graph missing", choreographyMissingReleaseTemplateGraphErrorText,
			func(o *releaseChoreographyTemplateOptions) { o.Compiled = nil }},
		{"frame missing", "compiled task \"" + graphRecoveryMissing + "\" has no executable template",
			func(o *releaseChoreographyTemplateOptions) { o.Tasks[0].Task = graphRecoveryMissing }},
		{"sources missing", "stage request or dispatch sources are absent",
			func(o *releaseChoreographyTemplateOptions) { o.Sources = nil }},
		{"local digest identity incomplete", "task, kind or positive weight",
			func(o *releaseChoreographyTemplateOptions) {
				o.Tasks[0].HybridSegment = execution.HybridInterpretedSegmentName
				o.Tasks[0].Weight = 0
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fault := options
			fault.Tasks = slices.Clone(fault.Tasks)
			tc.change(&fault)
			templates, err := compileReleaseChoreographyTemplatesWithInputs(fault)
			require.ErrorContains(t, err, tc.want)
			require.Nil(t, templates)
			require.Empty(t, fault.Tasks[0].TemplateDigest)
		})
	}
	templates, err := compileReleaseChoreographyTemplates(nil, graph, options.Tasks)
	require.EqualError(t, err, choreographyIncompleteReleaseTemplateCompilerErrorText)
	require.Nil(t, templates)

	templates, err = compileReleaseChoreographyTemplatesWithInputs(options)
	require.NoError(t, err)
	require.Len(t, templates, 1)
	require.Equal(t, build.Task, templates[0].Task)
	require.Equal(t, []string{"true"}, templates[0].Frame.Commands)
	digest, err := execution.DigestChoreographyCompiledTemplate(templates[0])
	require.NoError(t, err)
	require.Equal(t, digest, options.Tasks[0].TemplateDigest)
}

func TestSweepTemplateCompilationKeepsThePinnedScriptAndInputs(t *testing.T) {
	a, selected, _ := choreographySpecsErrorsFixture(t, "")
	const task = "core:run"
	const argument = "--verify"
	work := &scriptWork{app: a, pl: selected, name: "build", args: []string{argument}, roots: []string{"dist"}}
	options := sweepChoreographyTemplateOptions{Work: work,
		Tasks:   []execution.ChoreographyTaskSpec{{Task: task, Package: graphRecoveryCore, Kind: execution.KindRun, Weight: 1}},
		Sources: a.resolveInputSources(selected), Shell: a.resolveShell, TaskTimeout: time.Minute}
	for _, tc := range []struct {
		name, want string
		change     func(*sweepChoreographyTemplateOptions)
	}{
		{"missing plan", choreographyIncompleteSweepTemplateCompilerErrorText,
			func(o *sweepChoreographyTemplateOptions) { o.Work.pl = nil }},
		{"missing package", fmt.Sprintf(choreographyMissingSweepTaskPolicyErrorFormat, task),
			func(o *sweepChoreographyTemplateOptions) { o.Tasks[0].Package = "foreign" }},
		{"missing script", fmt.Sprintf(choreographyMissingSweepTaskScriptErrorFormat, task),
			func(o *sweepChoreographyTemplateOptions) { o.Work.name = "unknown" }},
		{"missing inputs", "stage request or dispatch sources are absent",
			func(o *sweepChoreographyTemplateOptions) { o.Sources = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fault, changedWork := options, *work
			fault.Work = &changedWork
			fault.Tasks = slices.Clone(fault.Tasks)
			tc.change(&fault)
			templates, err := compileSweepChoreographyTemplatesWithInputs(fault)
			require.ErrorContains(t, err, tc.want)
			require.Nil(t, templates)
			require.Empty(t, fault.Tasks[0].TemplateDigest)
		})
	}
	templates, err := compileSweepChoreographyTemplates(nil, work, options.Tasks)
	require.EqualError(t, err, choreographyIncompleteSweepTemplateCompilerErrorText)
	require.Nil(t, templates)
	templates, err = compileSweepChoreographyTemplatesWithInputs(options)
	require.NoError(t, err)
	require.Len(t, templates, 1)
	require.Equal(t, work.name, templates[0].Script)
	require.Equal(t, graphRecoveryCore, templates[0].Package.Name)
	require.Equal(t, []string{"dist"}, templates[0].Outputs)
	require.Len(t, templates[0].Frame.Commands, 1)
	require.Contains(t, templates[0].Frame.Commands[0], argument)
	digest, err := execution.DigestChoreographyCompiledTemplate(templates[0])
	require.NoError(t, err)
	require.Equal(t, digest, options.Tasks[0].TemplateDigest)
}
