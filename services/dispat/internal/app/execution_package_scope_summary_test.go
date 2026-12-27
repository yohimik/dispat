// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func TestPreparationScopesDoNotFallBackToAnotherPackagesRepository(t *testing.T) {
	root := t.TempDir()
	coreRoot := filepath.Join(root, "first")
	toolsRoot := filepath.Join(root, "second")
	releaseAt := func(name, repository, directory string) *plan.Release {
		return &plan.Release{Pkg: &model.Package{Name: name, Repository: repository, Dir: directory,
			Space: &model.Space{}}}
	}
	const (
		consumer   = "consumer"
		library    = "library"
		unresolved = "unresolved"
		outside    = "outside"
	)
	pl := &plan.Plan{Releases: map[string]*plan.Release{
		consumer:   releaseAt(consumer, "core", coreRoot),
		library:    releaseAt(library, "tools", filepath.Join(toolsRoot, "lib")),
		unresolved: releaseAt(unresolved, "missing", filepath.Join(root, "unfetched")),
		outside:    releaseAt(outside, "tools", filepath.Join(coreRoot, "misplaced")),
	}, Providers: map[string][]string{consumer: {library, unresolved}}}
	a := &App{root: root, cfg: &config.File{Commit: &config.CommitConfig{Include: []string{"shared"}}}}
	fleet := &workspaceRecorder{byName: map[string]*repositoryRecord{
		"core":  {repo: &config.Repository{Root: coreRoot}},
		"tools": {repo: &config.Repository{Root: toolsRoot}},
	}}
	check := a.newRelevantInputs(pl, fleet, nil)
	folder, ok := check.resolvePackageFolder(nil)
	require.False(t, ok)
	require.Zero(t, folder)
	scopes := check.newPreparationScopes()
	reads, ok := scopes.ResolveReadFolders(execution.ChoreographyTaskSpec{Package: consumer, Kind: execution.KindBuild})
	require.True(t, ok)
	require.Equal(t, []execution.ChoreographyFolder{{Repository: coreRoot}, {Repository: coreRoot, Path: "shared"},
		{Repository: toolsRoot, Path: "lib"}}, reads)
	for _, name := range []string{unresolved, outside} {
		reads, ok := scopes.ResolveReadFolders(execution.ChoreographyTaskSpec{Package: name, Kind: execution.KindBuild})
		require.False(t, ok)
		require.Empty(t, reads)
		_, ok = scopes.ResolveWriteFolders(execution.ChoreographyTaskSpec{Package: name, Kind: execution.KindPublish})
		require.False(t, ok)
	}

	fleet.byName["missing"] = &repositoryRecord{repo: &config.Repository{Root: filepath.Join(root, "unfetched")}}
	restored := check.newPreparationScopes()
	reads, ok = restored.ResolveReadFolders(execution.ChoreographyTaskSpec{Package: consumer, Kind: execution.KindBuild})
	require.True(t, ok)
	require.Contains(t, reads, execution.ChoreographyFolder{Repository: fleet.byName["missing"].repo.Root})
	require.NotContains(t, reads, execution.ChoreographyFolder{Repository: toolsRoot, Path: "../first/misplaced"})
}

func TestExecutionSummarySeparatesRecordingFailureFromPublicationAndBlockedWork(t *testing.T) {
	const (
		published   = "ready"
		unrecorded  = "needs-record"
		waiting     = "downstream"
		alsoWaiting = "downstream-tools"
	)
	report := map[string]*release.Result{
		published:          {Status: release.StatusPublished},
		unrecorded:         {Status: release.StatusPublished, Critical: []error{errors.New("release record write failed")}},
		waiting:            {Blocked: true, BlockedBy: unrecorded},
		alsoWaiting:        {Blocked: true, BlockedBy: waiting},
		"out-of-selection": {Blocked: true, BlockedBy: unrecorded},
		"failed":           {Status: release.StatusFailed, Critical: []error{errors.New("build failed")}},
	}
	for name, outcome := range map[string]string{
		published: execution.RecordingRecorded, unrecorded: execution.RecordingFailed,
		waiting: execution.RecordingNone, "failed": execution.RecordingNone, "missing": execution.RecordingNone,
	} {
		require.Equal(t, outcome, resolveRecordingOutcome(report[name]), name)
	}
	pl := &plan.Plan{Order: []string{alsoWaiting, "missing", published, waiting, unrecorded, "failed"}}
	require.Equal(t, []execution.BlockedTask{
		{Package: alsoWaiting, Reason: waiting},
		{Package: waiting, Reason: unrecorded},
	}, formatBlockedTasks(pl, report))
}

func TestSweepOutcomeDoesNotBlockOnCancellationOrAnUnlistedPackage(t *testing.T) {
	const (
		first    = "inputs"
		second   = "other-inputs"
		consumer = "runner"
		outside  = "not-in-selection"
	)
	pl := &plan.Plan{Releases: map[string]*plan.Release{first: {}, second: {}, consumer: {}},
		Providers: map[string][]string{consumer: {outside, first, second}}}
	covered := []string{consumer, first, second}
	for _, invalid := range [][]string{{first, outside}, {first, first}} {
		evaluator, err := newSweepOutcomeEvaluator(pl, invalid, OnErrorSkip)
		require.EqualError(t, err, choreographyInvalidSweepOutcomePackageErrorText)
		require.Nil(t, evaluator)
	}
	evaluator, err := newSweepOutcomeEvaluator(pl, covered, OnErrorSkip)
	require.NoError(t, err)
	require.ErrorContains(t, evaluator.ApplyOutcome(outside, choreographyFailedOutcomeName), outside)
	skip, blocker, err := evaluator.ShouldSkip(outside)
	require.ErrorContains(t, err, outside)
	require.False(t, skip)
	require.Empty(t, blocker)

	require.NoError(t, evaluator.ApplyOutcome(first, choreographyCancelledOutcomeName))
	require.NoError(t, evaluator.ApplyOutcome(first, choreographyCancelledOutcomeName))
	skip, blocker, err = evaluator.ShouldSkip(consumer)
	require.NoError(t, err)
	require.False(t, skip)
	require.Empty(t, blocker)

	require.NoError(t, evaluator.ApplyOutcome(second, choreographyFailedOutcomeName))
	skip, blocker, err = evaluator.ShouldSkip(consumer)
	require.NoError(t, err)
	require.True(t, skip)
	require.Equal(t, second, blocker)
	retained := sweepChoreographyPackagePolicies(pl, covered, OnErrorSkip)
	require.Len(t, retained, 3)
	require.Equal(t, consumer, retained[2].Package)
	require.Equal(t, []string{first, second}, retained[2].Direct)
}

func TestSweepDispatchStopsBeforeStartupWhenTheSelectedRuntimeIsInvalid(t *testing.T) {
	ctx := t.Context()
	a, selected, _ := choreographySpecsErrorsFixture(t, "")
	// A declared worker makes the sweep validate its task inventory. These
	// faults are returned before an endpoint or pool is opened.
	a.cfg.Execution = &config.ExecutionConfig{Workers: []config.ExecutionWorkerConfig{{Name: "unstarted"}}}
	const badRuntime = "unavailable-runtime"
	work := &scriptWork{app: a, pl: selected, name: "build", covered: selected.Releases, runtime: badRuntime}
	request := sweepDispatchRequest{work: work, covered: []string{inventoryStartupCore}}
	coordinator, err := a.openSweepDispatch(ctx, request)
	require.EqualError(t, err, runtimeOverrideError)
	require.Nil(t, coordinator)
	require.Empty(t, work.tasks)
	require.Nil(t, work.coordinator)

	work.runtime = ""
	a.planDigest = ""
	coordinator, err = a.openSweepDispatch(ctx, request)
	require.Error(t, err)
	require.Nil(t, coordinator)
	require.Len(t, work.tasks, 1)
	require.Equal(t, inventoryStartupSweepTask, work.tasks[0].Task)
	require.Nil(t, work.broker)
}

func TestSweepBindingSnapshotsAvailablePackagesBeforeTheLedgerOpens(t *testing.T) {
	const (
		provider = "provider"
		consumer = "consumer"
		removed  = "removed-by-selection"
	)
	original := &plan.Release{Pkg: &model.Package{Name: consumer}, Outputs: []plan.Output{{Name: "TOKEN", Value: "original"}}}
	pl := &plan.Plan{Releases: map[string]*plan.Release{provider: {Pkg: &model.Package{Name: provider}},
		consumer: original, removed: nil}}
	require.Nil(t, freezeChoreographySweepPlan(nil))
	frozen := freezeChoreographySweepPlan(pl)
	require.NotContains(t, frozen.Releases, removed)
	require.Len(t, frozen.Releases, 2)
	original.Outputs[0].Value = "edited by caller"
	visible, err := sweepSignedVisibleRelease(sweepSignedVisibleReleaseOptions{
		Plan: frozen, Task: execution.ChoreographyTaskSpec{Task: consumer + ":run", Package: consumer, Predecessors: []string{provider + ":run"}},
		Predecessors: map[string][]plan.Output{provider + ":run": nil},
	})
	require.NoError(t, err)
	require.Equal(t, []plan.Output{{Name: "TOKEN", Value: "original"}}, visible.Outputs)
	evidence := &execution.GitChoreographyPersist{}
	unstarted := inventoryStartupCoordinator()
	a := &App{}
	sweep, err := a.newSweepChoreographyBindingCache(sweepChoreographyBindingCacheOptions{
		Coordinator: unstarted, Work: &scriptWork{pl: frozen}, Persist: evidence, LedgerRootOID: "pending-ledger",
	})
	require.ErrorContains(t, err, "refs are not initialized")
	require.Nil(t, sweep)

}

func TestPackageOutputRootsIgnoreEntriesOutsideTheCurrentBuildInventory(t *testing.T) {
	root := t.TempDir()
	pkg := &model.Package{Name: inventoryStartupCore, Repository: "core-repo", Dir: filepath.Join(root, "packages", inventoryStartupCore),
		Space: &model.Space{BuildOutputs: []string{"out"}}}
	pl := &plan.Plan{Releases: map[string]*plan.Release{inventoryStartupCore: {Pkg: pkg}, "removed": nil,
		"incomplete": {Pkg: &model.Package{Name: "incomplete"}}}}
	a := &App{}
	sources := func(name string) []execution.Source {
		require.Equal(t, inventoryStartupCore, name)
		return []execution.Source{{Name: "core-repo", Dir: root}}
	}
	stored, byPackage, err := a.dispatchOutputRoots(pl, sources)
	require.NoError(t, err)
	paths := []string{"packages/core/out"}
	require.Equal(t, map[string][]string{root: paths}, stored)
	require.Equal(t, map[string][]string{inventoryStartupCore: paths}, byPackage)

	pkg.Dir = filepath.Join(t.TempDir(), "outside-package")
	stored, byPackage, err = a.dispatchOutputRoots(pl, sources)
	require.ErrorContains(t, err, "lie outside source repository")
	require.Empty(t, stored)
	require.Empty(t, byPackage)

	pkg.Dir = filepath.Join(root, "packages", inventoryStartupCore)
	stored, byPackage, err = a.dispatchOutputRoots(pl, sources)
	require.NoError(t, err)
	require.Equal(t, map[string][]string{root: paths}, stored)
	require.Equal(t, map[string][]string{inventoryStartupCore: paths}, byPackage)
}
