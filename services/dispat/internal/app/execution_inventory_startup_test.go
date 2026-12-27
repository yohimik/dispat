// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"slices"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	inventoryStartupCore      = "core"
	inventoryStartupSweepTask = "core:run"
	inventoryStartupVirtual   = "helper"
	inventoryStartupOutside   = "unselected"
)

func inventoryStartupCoordinator() *execution.Coordinator {
	return &execution.Coordinator{
		Run: execution.FormatRunID(), Generation: "fixture-generation", PlanDigest: "fixture-plan",
		Local: execution.LocalNode{Name: "first", Capacity: 2},
		Mode:  string(execution.DistributionCompilation), AlgorithmVersion: execution.ChoreographyGraphAlgorithmVersion,
		Timeouts: execution.Timeouts{Task: time.Minute},
	}
}

func TestReleaseInventoryRemainsEmptyUntilItsPackageAndFrameCanBeResolved(t *testing.T) {
	a, selected, graph := choreographySpecsErrorsFixture(t, "")
	c := inventoryStartupCoordinator()
	for _, tc := range []struct {
		name, want string
		change     func(*App, *execution.Coordinator, **plan.Plan)
	}{
		{"missing first-node capacity", choreographyIncompleteReleaseInventoryErrorText,
			func(_ *App, c *execution.Coordinator, _ **plan.Plan) { c.Local.Capacity = 0 }},
		{"package has no build policy", "has no release policy",
			func(_ *App, _ *execution.Coordinator, pl **plan.Plan) { *pl = choreographySpecsErrorsWithoutSpace(*pl) }},
		{"hybrid inventory lacks its selected source description", "pinned",
			func(_ *App, c *execution.Coordinator, _ **plan.Plan) { c.Mode = hybridModeName }},
		{"source root no longer contains the frame", "has no executable template",
			func(a *App, _ *execution.Coordinator, _ **plan.Plan) { a.root = t.TempDir() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			oldRoot := a.root
			defer func() { a.root = oldRoot }()
			coordinator := inventoryStartupCoordinator()
			faultPlan := selected
			tc.change(a, coordinator, &faultPlan)
			specs, templates, policies, digest, err := a.releaseChoreographyInventory(coordinator, faultPlan, graph)
			require.ErrorContains(t, err, tc.want)
			require.Empty(t, specs)
			require.Empty(t, templates)
			require.Empty(t, policies)
			require.Empty(t, digest)
		})
	}
	specs, templates, policies, digest, err := a.releaseChoreographyInventory(c, selected, graph)
	require.NoError(t, err)
	require.Len(t, specs, len(graph.TaskShapes()))
	require.NotEmpty(t, digest)
	require.Len(t, policies, 1)
	require.Equal(t, inventoryStartupCore, policies[0].Package)
	build := slices.IndexFunc(templates, func(template execution.ChoreographyCompiledTemplate) bool {
		return template.Kind == execution.KindBuild
	})
	require.NotEqual(t, -1, build)
	require.Equal(t, inventoryStartupCore, templates[build].Package.Name)
	require.Equal(t, []string{"true"}, templates[build].Frame.Commands)
	require.Equal(t, "packages/core", templates[build].Package.Dir)
}

func TestSweepInventoryRetainsVirtualGatesAndOnlyCompilesReachedScripts(t *testing.T) {
	a, selected, _ := choreographySpecsErrorsFixture(t, "")
	c := inventoryStartupCoordinator()
	selected.Releases[inventoryStartupVirtual] = &plan.Release{
		Pkg: &model.Package{Name: inventoryStartupVirtual, Space: &model.Space{}},
	}
	selected.Providers = map[string][]string{inventoryStartupCore: {inventoryStartupOutside, inventoryStartupVirtual}}
	covered := []string{inventoryStartupVirtual, inventoryStartupCore}
	work := &scriptWork{app: a, pl: selected, name: "build", covered: selected.Releases}
	tasks := []execution.ReservationTask{{Task: inventoryStartupSweepTask, Kind: execution.KindRun, Placement: execution.PlacementAnyNode}}
	opts := sweepChoreographyInventoryOptions{Coordinator: c, Work: work,
		Covered: covered, Tasks: tasks, OnError: OnErrorContinue, SemanticGraphDigest: "sweep-graph"}
	require.Equal(t, []*plan.Release{selected.Releases[inventoryStartupCore]},
		work.resolveReachedReleases(append(slices.Clone(covered), inventoryStartupOutside)))

	for _, tc := range []struct {
		name, want string
		change     func(*sweepChoreographyInventoryOptions)
	}{
		{"no work plan", choreographyIncompleteSweepInventoryErrorText,
			func(o *sweepChoreographyInventoryOptions) { o.Work.pl = nil }},
		{"duplicate reached task", choreographyInvalidSweepTaskErrorText,
			func(o *sweepChoreographyInventoryOptions) { o.Tasks = append(o.Tasks, o.Tasks[0]) }},
		{"selection points to a missing package", choreographyInvalidCoveredPackageErrorText,
			func(o *sweepChoreographyInventoryOptions) { o.Covered = append(o.Covered, inventoryStartupOutside) }},
		{"missing hybrid source policy", "pinned",
			func(o *sweepChoreographyInventoryOptions) { o.Coordinator.Mode = hybridModeName }},
		{"selected script was removed", "has no declared script",
			func(o *sweepChoreographyInventoryOptions) { o.Work.name = "not-a-script" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fault, faultWork := opts, *work
			fault.Work = &faultWork
			fault.Coordinator = inventoryStartupCoordinator()
			fault.Tasks, fault.Covered = slices.Clone(opts.Tasks), slices.Clone(opts.Covered)
			tc.change(&fault)
			specs, templates, policies, digest, err := a.sweepChoreographyInventory(fault)
			require.ErrorContains(t, err, tc.want)
			require.Empty(t, specs)
			require.Empty(t, templates)
			require.Empty(t, policies)
			require.Empty(t, digest)
		})
	}
	weight := selected.Releases[inventoryStartupCore].Pkg.BuildWeight
	selected.Releases[inventoryStartupCore].Pkg.BuildWeight = 0
	specs, templates, policies, digest, err := a.sweepChoreographyInventory(opts)
	require.ErrorContains(t, err, inventoryStartupSweepTask)
	require.Empty(t, specs)
	require.Empty(t, templates)
	require.Empty(t, policies)
	require.Empty(t, digest)
	work.tasks = tasks
	require.Empty(t, a.sweepReservationDrafts(c, work, covered))
	selected.Releases[inventoryStartupCore].Pkg.BuildWeight = weight

	specs, templates, policies, digest, err = a.sweepChoreographyInventory(opts)
	require.NoError(t, err)
	require.NotEmpty(t, digest)
	require.Len(t, specs, 2)
	require.True(t, specs[0].Virtual)
	require.Equal(t, []string{specs[0].Task}, specs[1].Predecessors)
	require.Len(t, templates, 1)
	require.Equal(t, inventoryStartupSweepTask, templates[0].Task)
	require.Equal(t, []string{"true"}, templates[0].Frame.Commands)
	require.Len(t, policies, 2)
	require.Equal(t, inventoryStartupCore, policies[0].Package)
	require.Equal(t, []string{inventoryStartupVirtual}, policies[0].Direct)
	require.Equal(t, OnErrorContinue, policies[0].OnError)
	drafts := a.sweepReservationDrafts(c, work, covered)
	require.Len(t, drafts, 1)
	require.Equal(t, inventoryStartupSweepTask, drafts[0].Task)
}

func TestReleaseBindingRejectsAnIncompleteInventoryBeforeStartingTasks(t *testing.T) {
	ctx := t.Context()
	a, selected, graph := choreographySpecsErrorsFixture(t, "")
	c := inventoryStartupCoordinator()
	options := releaseChoreographyBindingOptions{Coordinator: c, Plan: selected, Compiled: graph}
	broker, err := a.bindReleaseChoreography(ctx, options)
	require.EqualError(t, err, choreographyReleaseGraphMismatchErrorText)
	require.Nil(t, broker)

	options.ReturnChannel = &runReturnChannel{}
	broker, err = a.bindReleaseChoreography(ctx, options)
	require.EqualError(t, err, choreographyIncompleteGraphRosterErrorText)
	require.Nil(t, broker)
	c.Pool = execution.NewPool(nil, nil, c.Local, zerolog.Nop())
	c.Mode = hybridModeName
	broker, err = a.bindReleaseChoreography(ctx, options)
	require.ErrorContains(t, err, "pinned")
	require.Nil(t, broker)
	c.Mode = string(execution.DistributionCompilation)
	broker, err = a.bindReleaseChoreography(ctx, options)
	require.ErrorContains(t, err, "dispatch sources are absent")
	require.Nil(t, broker)

	require.NoError(t, c.Start(ctx, execution.Dispatch{Sources: a.resolveInputSources(selected), Shell: a.resolveShell}))
	algorithm := c.AlgorithmVersion
	c.AlgorithmVersion = ""
	broker, err = a.bindReleaseChoreography(ctx, options)
	require.ErrorContains(t, err, "complete logical graph identity is missing")
	require.Nil(t, broker)
	c.AlgorithmVersion = algorithm
	broker, err = a.bindReleaseChoreography(ctx, options)
	require.EqualError(t, err, choreographyReleaseLogicalGraphMismatchErrorText)
	require.Nil(t, broker)
	_, _, _, c.GraphDigest, err = a.releaseChoreographyInventory(c, selected, graph)
	require.NoError(t, err)
	require.NotEmpty(t, c.GraphDigest)
	buildCapacity := a.cfg.BuildConcurrency
	a.cfg.BuildConcurrency = 0
	broker, err = a.bindReleaseChoreography(ctx, options)
	require.ErrorContains(t, err, "build run budget has no capacity")
	require.Nil(t, broker)
	a.cfg.BuildConcurrency = buildCapacity

	broker, err = a.bindReleaseChoreography(ctx, options)
	require.EqualError(t, err, choreographyIncompleteRuntimeErrorText)
	require.Nil(t, broker)
	require.Empty(t, c.GraphRootOID)
	require.False(t, a.choreographyBound)
	require.False(t, a.choreographyRetained)
}

func TestReleaseSchedulingAppliesNodeWeightsBeforePublishingTheInventory(t *testing.T) {
	_, selected, _ := choreographySpecsErrorsFixture(t, "")
	pkg := selected.Releases[inventoryStartupCore].Pkg
	pkg.Space.BeforeAllScript = []string{"true"}
	graph, err := (&release.Executor{PublishGroup: publishByRepository}).CompileTaskGraph(selected)
	require.NoError(t, err)
	original := pkg.BuildWeight
	roster := choreographySpecsErrorsRoster(choreographySpecsErrorsCapacity)

	pkg.BuildWeight = 0
	specs, err := releaseChoreographySpecs(selected, graph, roster)
	require.ErrorContains(t, err, "has no compatible choreography node")
	require.Empty(t, specs)

	pkg.BuildWeight = choreographySpecsErrorsCapacity + 1
	roster[1].Capacity = pkg.BuildWeight
	specs, err = releaseChoreographySpecs(selected, graph, roster)
	require.ErrorContains(t, err, "exceeds first-node capacity")
	require.Empty(t, specs)

	pkg.BuildWeight = original
	specs, err = releaseChoreographySpecs(selected, graph, roster)
	require.NoError(t, err)
	for _, spec := range specs {
		switch spec.Kind {
		case execution.KindBuild:
			require.Equal(t, []string{choreographySpecsErrorsPeer}, spec.EligibleNodes)
		case execution.KindPublish, "announce":
			require.Equal(t, []string{choreographySpecsErrorsFirst}, spec.EligibleNodes)
		}
	}
	require.Empty(t, releaseChoreographyPackagePolicies(nil))
	policies := releaseChoreographyPackagePolicies(graph)
	require.Len(t, policies, 1)
	require.Equal(t, inventoryStartupCore, policies[0].Package)
}

func TestSweepSchedulingRequiresBothThePackagePlanAndItsRoster(t *testing.T) {
	local := inventoryStartupCoordinator().Local
	roster := execution.ChoreographyRuntimeRoster{
		Nodes:   []execution.ChoreographyRuntimeNode{{Name: local.Name, First: true, Capacity: local.Capacity}},
		Budgets: []execution.ChoreographyRuntimeBudget{{Name: execution.ChoreographyBudgetBuild, Capacity: local.Capacity}},
	}
	var unopened *peerSweepPlan
	specs, err := unopened.interpretedSweepSpecs(roster)
	require.EqualError(t, err, choreographyIncompletePeerSweepPlanErrorText)
	require.Empty(t, specs)

	a, selected, _ := choreographySpecsErrorsFixture(t, "")
	a.cfg.BuildConcurrency = local.Capacity
	p := &peerSweepPlan{app: a, plan: selected, covered: []string{inventoryStartupCore},
		tasks: []execution.ReservationTask{{Task: inventoryStartupSweepTask, Kind: execution.KindRun, Placement: execution.PlacementAnyNode}}}
	withoutNodes := roster
	withoutNodes.Nodes = nil
	specs, err = p.interpretedSweepSpecs(withoutNodes)
	require.EqualError(t, err, choreographyIncompleteSweepGraphErrorText)
	require.Empty(t, specs)

	specs, err = p.interpretedSweepSpecs(roster)
	require.NoError(t, err)
	require.Len(t, specs, 1)
	require.Equal(t, inventoryStartupSweepTask, specs[0].Task)
	require.Equal(t, []string{local.Name}, specs[0].EligibleNodes)
	require.Equal(t, execution.ChoreographyBudgetBuild, specs[0].Budget)
}
