//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	capacityRecoveryNode        = "capacity-recovery-node"
	capacityRecoveryRoot        = "physical-node-slots"
	capacityRecoveryOfflineRoot = "offline-physical-node-slots"
	capacityRecoveryControlRun  = "independent-run"
	capacityRecoveryControlTask = "independent:build"
	capacityRecoveryUnknownTask = "removed:build"
	capacityRecoveryUnknownHook = "unknown"
	capacityRecoveryWeight      = 1
	capacityRecoveryCapacity    = 2
	capacityRecoveryHeavyWeight = 3
)

func TestExplicitNodeCapacityStartupFailsClosedWhenLocalConfigurationDisappears(t *testing.T) {
	home := t.TempDir()
	configRoot := filepath.Join(home, admissionStartupConfigDir)
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", configRoot)
	a := newTestApp(home, &config.File{Execution: &public.ExecutionConfig{
		Name: capacityRecoveryNode, Concurrency: public.Int(capacityRecoveryCapacity),
	}}, zerolog.Nop())
	ctx := t.Context()
	require.NoError(t, a.prepareExplicitLocalSlots(ctx))
	authority, run := a.localNodeSlots, a.localSlotRunID
	intent := execution.NodeSlotIntent{Run: run, Task: capacityRecoveryControlTask,
		Attempt: sharedNodeSlotInitialAttemptCount, Weight: capacityRecoveryWeight}
	lease, acquired, err := authority.TryReserve(ctx, intent)
	require.NoError(t, err)
	require.True(t, acquired)

	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	root, err := sharedNodeSlotRoot()
	require.ErrorContains(t, err, "locating persistent node state")
	require.Empty(t, root)
	require.ErrorContains(t, a.prepareExplicitLocalSlots(ctx), "explicit local node capacity cannot be established")
	require.Nil(t, a.localNodeSlots)
	require.Empty(t, a.localSlotRunID)
	require.Nil(t, a.returnJournal)

	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", configRoot)
	require.NoError(t, a.prepareExplicitLocalSlots(ctx))
	require.Equal(t, authority.AuthorityID(), a.localNodeSlots.AuthorityID())
	require.NotEqual(t, run, a.localSlotRunID)
	held, err := a.localNodeSlots.Held(ctx)
	require.NoError(t, err)
	require.Equal(t, []execution.NodeSlotLease{lease}, held)
	require.NoError(t, a.localNodeSlots.ReleaseLocalSettled(ctx, lease.ID, execution.NodeSlotLocalCompletion{
		Run: run, Task: intent.Task, Attempt: intent.Attempt, Status: execution.StatusSucceeded,
	}))
}

func TestExplicitReleaseCapacityRejectsGraphBeforeAnyLease(t *testing.T) {
	a, selected, compiled := choreographySpecsErrorsFixture(t, "[1,3]")
	ctx := t.Context()
	a.cfg.Execution = &public.ExecutionConfig{Concurrency: public.Int(capacityRecoveryCapacity)}
	executor := &release.Executor{}
	require.NoError(t, a.installExplicitLocalReleaseSlots(executor, compiled))
	require.Nil(t, executor.LocalTaskLifecycle)
	a.localNodeSlots = newCapacityRecoveryAuthority(t)
	require.EqualError(t, a.installExplicitLocalReleaseSlots(executor, compiled), sharedNodeSlotMissingTaskIdentityErrorText)
	a.localSlotRunID = execution.FormatRunID()
	require.ErrorContains(t, a.installExplicitLocalReleaseSlots(executor, compiled), "outside node capacity")
	require.Nil(t, executor.LocalTaskLifecycle)

	empty, err := executor.CompileTaskGraph(&plan.Plan{})
	require.NoError(t, err)
	require.EqualError(t, a.installExplicitLocalReleaseSlots(executor, empty), sharedNodeSlotNoExecutableTaskErrorText)
	require.Nil(t, executor.LocalTaskLifecycle)
	selected.Releases[admissionStartupCore].Pkg.PublishWeight = capacityRecoveryWeight
	compiled, err = executor.CompileTaskGraph(selected)
	require.NoError(t, err)
	require.NoError(t, a.installExplicitLocalReleaseSlots(executor, compiled))
	settle, err := executor.LocalTaskLifecycle(ctx, capacityRecoveryUnknownTask)
	require.ErrorContains(t, err, "is absent from the compiled graph")
	require.Nil(t, settle)
	held, err := a.localNodeSlots.Held(ctx)
	require.NoError(t, err)
	require.Empty(t, held)

	task := compiled.ReservationStages()[0].TaskID
	settle, err = executor.LocalTaskLifecycle(ctx, task)
	require.NoError(t, err)
	held, err = a.localNodeSlots.Held(ctx)
	require.NoError(t, err)
	require.Len(t, held, 1)
	require.Equal(t, task, held[0].Intent.Task)
	require.Equal(t, a.localSlotRunID, held[0].Intent.Run)
	require.NoError(t, settle(ctx, execution.StatusSucceeded))
	held, err = a.localNodeSlots.Held(ctx)
	require.NoError(t, err)
	require.Empty(t, held)
}

func TestChoreographyOutcomeSlotsRecoverWithoutBorrowingAnUnrelatedLease(t *testing.T) {
	a, selected, _ := choreographySpecsErrorsFixture(t, "")
	ctx := t.Context()
	c := &execution.Coordinator{Run: execution.FormatRunID(),
		Local: execution.LocalNode{Name: capacityRecoveryNode, Capacity: capacityRecoveryCapacity}}
	executor := &release.Executor{}
	require.EqualError(t, a.installChoreographyOutcomeHookSlots(executor, selected, c),
		choreographyMissingOutcomeSlotAuthorityErrorText)
	a.localNodeSlots = newCapacityRecoveryAuthority(t)
	pkg := selected.Releases[admissionStartupCore].Pkg
	pkg.BuildWeight = capacityRecoveryHeavyWeight
	require.EqualError(t, a.installChoreographyOutcomeHookSlots(executor, selected, c),
		fmt.Sprintf(choreographyOutcomeHookCapacityErrorFormat, pkg.Name))
	require.Nil(t, executor.LocalOutcomeHookLifecycle)
	pkg.BuildWeight = capacityRecoveryWeight
	require.NoError(t, a.installChoreographyOutcomeHookSlots(executor, selected, c))
	settle, err := executor.LocalOutcomeHookLifecycle(ctx, pkg.Name, capacityRecoveryUnknownHook)
	require.ErrorContains(t, err, "unknown outcome hook")
	require.Nil(t, settle)

	controlIntent := execution.NodeSlotIntent{Run: capacityRecoveryControlRun, Task: capacityRecoveryControlTask,
		Attempt: choreographyInitialAttemptCount, Weight: capacityRecoveryWeight}
	control, acquired, err := a.localNodeSlots.TryReserve(ctx, controlIntent)
	require.NoError(t, err)
	require.True(t, acquired)
	slots, err := sharedNodeSlotRoot()
	require.NoError(t, err)
	offline := filepath.Join(filepath.Dir(slots), capacityRecoveryOfflineRoot)
	require.NoError(t, os.Rename(slots, offline))
	settle, err = executor.LocalOutcomeHookLifecycle(ctx, pkg.Name, "")
	require.ErrorIs(t, err, os.ErrNotExist)
	require.Nil(t, settle)
	require.NoError(t, os.Rename(offline, slots))

	settle, err = executor.LocalOutcomeHookLifecycle(ctx, pkg.Name, "")
	require.NoError(t, err)
	held, err := a.localNodeSlots.Held(ctx)
	require.NoError(t, err)
	require.Len(t, held, 2)
	want := choreographyOutcomeTaskPrefixText + pkg.Name + choreographyTaskPartSeparatorText + choreographyRevertHookName
	var outcomeTask string
	for _, lease := range held {
		if lease.Intent.Run == c.Run {
			outcomeTask = lease.Intent.Task
		}
	}
	require.Equal(t, want, outcomeTask)
	require.NoError(t, settle(ctx, execution.StatusSucceeded))
	held, err = a.localNodeSlots.Held(ctx)
	require.NoError(t, err)
	require.Equal(t, []execution.NodeSlotLease{control}, held)
}

func newCapacityRecoveryAuthority(t *testing.T) *execution.NodeSlotAuthority {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, capacityRecoveryRoot))
	authority, err := openSharedNodeSlots(t.Context(), capacityRecoveryNode, capacityRecoveryCapacity)
	require.NoError(t, err)
	return authority
}

func TestChoreographyReleaseCapacityChecksTheSignedRun(t *testing.T) {
	a, selected, compiled := choreographySpecsErrorsFixture(t, "")
	ctx := t.Context()
	executor := &release.Executor{}
	c := &execution.Coordinator{Run: execution.FormatRunID(),
		Local: execution.LocalNode{Name: capacityRecoveryNode, Capacity: capacityRecoveryCapacity}}
	opts := choreographyReleaseSlotOptions{Executor: executor, Plan: selected, Compiled: compiled, Coordinator: c}
	require.EqualError(t, a.installChoreographyReleaseSlots(opts), choreographyMissingReleaseSlotAuthorityErrorText)
	require.Nil(t, executor.LocalTaskLifecycle)
	a.localNodeSlots = newCapacityRecoveryAuthority(t)
	c.Local.AuthorityID = a.localNodeSlots.AuthorityID()

	pkg := selected.Releases[admissionStartupCore].Pkg
	pkg.Space.RevertOnFail = true
	pkg.BuildWeight = capacityRecoveryHeavyWeight
	require.ErrorContains(t, a.installChoreographyReleaseSlots(opts), "exceeds node capacity")
	require.Nil(t, executor.LocalTaskLifecycle)
	pkg.BuildWeight = capacityRecoveryWeight
	require.NoError(t, a.installChoreographyReleaseSlots(opts))
	require.Equal(t, c.Local.Capacity, executor.FirstNodeConcurrency)

	var delegated, native string
	for _, shape := range compiled.TaskShapes() {
		if shape.Virtual {
			continue
		}
		switch shape.Kind {
		case execution.KindBuild:
			delegated = shape.ID
		case execution.KindPublish:
			native = shape.ID
		}
	}
	require.NotEmpty(t, delegated)
	require.NotEmpty(t, native)
	settle, err := executor.LocalTaskLifecycle(ctx, delegated)
	require.NoError(t, err)
	require.NotNil(t, settle)
	require.NoError(t, settle(ctx, execution.StatusSucceeded))
	settle, err = executor.LocalTaskLifecycle(ctx, native)
	require.ErrorContains(t, err, "native task has no retained run identity")
	require.Nil(t, settle)
	_, registered := a.localTaskLeases.Load(native)
	require.False(t, registered)
	held, err := a.localNodeSlots.Held(ctx)
	require.NoError(t, err)
	require.Empty(t, held, "the native task must have an exact signed root before it can reserve capacity")
}
