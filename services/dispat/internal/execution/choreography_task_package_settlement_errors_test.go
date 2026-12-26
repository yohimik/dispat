// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	taskPackageSettlementErrorsTask    = "core:build"
	taskPackageSettlementErrorsPackage = "core"
	taskPackageSettlementErrorsTip     = "core-terminal"
	taskPackageSettlementErrorsFailed  = "failed"
	taskPackageSettlementErrorsPassed  = "succeeded"
)

var (
	taskPackageSettlementErrorsLookupFailure = errors.New("task package settlement errors: lookup failed")
	taskPackageSettlementErrorsPolicyFailure = errors.New("task package settlement errors: policy refused")
)

// taskPackageSettlementErrorsPersist answers the settlement lookup and write
// from memory; every other persistence call is outside these tests.
type taskPackageSettlementErrorsPersist struct {
	ChoreographyPersistable
	lookupErr error
	found     *ChoreographyTaskPackageSettlement
	persisted []ChoreographyTaskPackageSettlement
}

func (p *taskPackageSettlementErrorsPersist) LookupTaskPackageSettlement(context.Context, string, string) (
	ChoreographyTaskPackageSettlement, bool, error) {
	if p.lookupErr != nil {
		return ChoreographyTaskPackageSettlement{}, false, p.lookupErr
	}
	if p.found == nil {
		return ChoreographyTaskPackageSettlement{}, false, nil
	}
	return *p.found, true, nil
}

func (p *taskPackageSettlementErrorsPersist) PersistTaskPackageSettlement(_ context.Context,
	settlement ChoreographyTaskPackageSettlement) error {
	p.persisted = append(p.persisted, settlement)
	return nil
}

// taskPackageSettlementErrorsPolicy validates and applies package outcomes,
// refusing them when told to.
type taskPackageSettlementErrorsPolicy struct {
	validateErr, applyErr error
	applied               map[string]string
}

func (p *taskPackageSettlementErrorsPolicy) ValidateOutcome(string, string) error {
	return p.validateErr
}
func (p *taskPackageSettlementErrorsPolicy) ApplyOutcome(pkg, status string) error {
	if p.applyErr != nil {
		return p.applyErr
	}
	p.applied[pkg] = status
	return nil
}
func (p *taskPackageSettlementErrorsPolicy) ShouldSkip(string) (bool, string, error) {
	return false, "", nil
}

// taskPackageSettlementErrorsBroker is an in-memory first-node broker whose
// one task is terminal with a pending package settlement.
func taskPackageSettlementErrorsBroker(t *testing.T, persist ChoreographyPersistable) (
	*FirstNodeBroker, *taskPackageSettlementErrorsPolicy) {
	t.Helper()
	binding := ChoreographyRunBinding{Run: "run", Generation: "generation", PlanDigest: "plan", GraphDigest: "graph"}
	spec := ChoreographyTaskSpec{Task: taskPackageSettlementErrorsTask, Package: taskPackageSettlementErrorsPackage,
		Kind: KindBuild, Branch: FormatChoreographyTaskBranch(binding.Run, taskPackageSettlementErrorsTask),
		ReservationOID: "core-root", Budget: ChoreographyBudgetBuild, Weight: 1, Placement: PlacementWorker}
	policy := &taskPackageSettlementErrorsPolicy{applied: map[string]string{}}
	broker, err := NewFirstNodeBroker(FirstNodeBrokerOptions{Binding: binding,
		GraphRootOID: "complete-root", InitialMembershipEpochOID: "complete-event",
		FirstNode: "first", Tasks: []ChoreographyTaskSpec{spec},
		Members: []ChoreographyRuntimeNode{{Name: "first", Capacity: 1, Platform: "linux/amd64", First: true,
			AuthorityID: "0123456789abcdef0123456789abcdef"}},
		NodeCapacity: map[string]int{"first": 1}, Budgets: map[string]int{ChoreographyBudgetBuild: 1},
		JoinPolicy:    ChoreographyJoinPolicy{AdmissionDurationSeconds: 60},
		OutcomePolicy: policy, Persist: persist})
	require.NoError(t, err)
	task := broker.tasks[taskPackageSettlementErrorsTask]
	task.terminal, task.succeeded, task.tip, task.pendingPackageSettlement = true, true, taskPackageSettlementErrorsTip, true
	return broker, policy
}

// TestTaskPackageSettlementErrorsKeepTheTaskPending refuses one settlement
// per row: the error names the cause, nothing is persisted, and the task
// keeps waiting for its package settlement.
func TestTaskPackageSettlementErrorsKeepTheTaskPending(t *testing.T) {
	passed := ChoreographyTaskPackageSettlement{TaskID: taskPackageSettlementErrorsTask, PackageOutcome: taskPackageSettlementErrorsPassed}
	rows := []struct {
		name       string
		prepare    func(*FirstNodeBroker, *taskPackageSettlementErrorsPersist, *taskPackageSettlementErrorsPolicy)
		settlement ChoreographyTaskPackageSettlement
		want       string
		wantIs     error
	}{
		{name: "unknown task", settlement: ChoreographyTaskPackageSettlement{TaskID: "missing"},
			want: choreographyTaskPackageSettlementStateError},
		{name: "lookup fails", settlement: passed, wantIs: taskPackageSettlementErrorsLookupFailure,
			prepare: func(_ *FirstNodeBroker, p *taskPackageSettlementErrorsPersist, _ *taskPackageSettlementErrorsPolicy) {
				p.lookupErr = taskPackageSettlementErrorsLookupFailure
			}},
		{name: "recorded settlement differs", settlement: passed, want: choreographyTaskPackageSettlementOutcomeMismatch,
			prepare: func(_ *FirstNodeBroker, p *taskPackageSettlementErrorsPersist, _ *taskPackageSettlementErrorsPolicy) {
				p.found = &ChoreographyTaskPackageSettlement{PackageOutcome: taskPackageSettlementErrorsFailed}
			}},
		{name: "recorded settlement whose outcome the policy refuses", settlement: passed,
			wantIs: taskPackageSettlementErrorsPolicyFailure,
			prepare: func(_ *FirstNodeBroker, p *taskPackageSettlementErrorsPersist, policy *taskPackageSettlementErrorsPolicy) {
				p.found = &ChoreographyTaskPackageSettlement{PackageOutcome: taskPackageSettlementErrorsPassed}
				policy.applyErr = taskPackageSettlementErrorsPolicyFailure
			}},
		{name: "outcome the policy cannot validate", settlement: passed, wantIs: taskPackageSettlementErrorsPolicyFailure,
			prepare: func(_ *FirstNodeBroker, _ *taskPackageSettlementErrorsPersist, policy *taskPackageSettlementErrorsPolicy) {
				policy.validateErr = taskPackageSettlementErrorsPolicyFailure
			}},
		{name: "rejected admission with a live outcome", want: choreographyTaskPackageSettlementAdmissionError,
			settlement: ChoreographyTaskPackageSettlement{TaskID: taskPackageSettlementErrorsTask,
				PackageOutcome: taskPackageSettlementErrorsPassed, OutputAdmissionRejected: true}},
		{name: "persisted outcome the policy refuses to apply",
			settlement: ChoreographyTaskPackageSettlement{TaskID: taskPackageSettlementErrorsTask, PackageOutcome: taskPackageSettlementErrorsFailed}, wantIs: taskPackageSettlementErrorsPolicyFailure,
			prepare: func(_ *FirstNodeBroker, _ *taskPackageSettlementErrorsPersist, policy *taskPackageSettlementErrorsPolicy) {
				policy.applyErr = taskPackageSettlementErrorsPolicyFailure
			}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			persist := &taskPackageSettlementErrorsPersist{}
			broker, policy := taskPackageSettlementErrorsBroker(t, persist)
			if row.prepare != nil {
				row.prepare(broker, persist, policy)
			}
			err := broker.SettleTaskPackage(t.Context(), row.settlement)
			if row.wantIs != nil {
				require.ErrorIs(t, err, row.wantIs)
			} else {
				require.EqualError(t, err, row.want)
			}
			require.True(t, broker.tasks[taskPackageSettlementErrorsTask].pendingPackageSettlement)
			require.Empty(t, policy.applied)
			require.Empty(t, broker.packageState[taskPackageSettlementErrorsPackage])
		})
	}
}

func TestTaskPackageSettlementErrorsAdoptsARecordedSettlementOnce(t *testing.T) {
	persist := &taskPackageSettlementErrorsPersist{found: &ChoreographyTaskPackageSettlement{
		PackageOutcome: taskPackageSettlementErrorsPassed}}
	broker, policy := taskPackageSettlementErrorsBroker(t, persist)
	settlement := ChoreographyTaskPackageSettlement{TaskID: taskPackageSettlementErrorsTask, PackageOutcome: taskPackageSettlementErrorsPassed}
	require.NoError(t, broker.SettleTaskPackage(t.Context(), settlement))
	require.False(t, broker.tasks[taskPackageSettlementErrorsTask].pendingPackageSettlement)
	require.Equal(t, taskPackageSettlementErrorsPassed, policy.applied[taskPackageSettlementErrorsPackage])
	require.Empty(t, persist.persisted, "a recorded settlement is adopted, not written again")
	require.NoError(t, broker.SettleTaskPackage(t.Context(), settlement), "a lost reply is answered from the record")

	persist.found = nil
	require.EqualError(t, broker.SettleTaskPackage(t.Context(), settlement), choreographyTaskPackageSettlementStateError,
		"a settled task without a record is not settled twice")
}

func TestTaskPackageSettlementErrorsNeedsALookupCapablePersist(t *testing.T) {
	broker, _ := taskPackageSettlementErrorsBroker(t, &noClaimTestPersist{})
	err := broker.SettleTaskPackage(t.Context(), ChoreographyTaskPackageSettlement{TaskID: taskPackageSettlementErrorsTask})
	require.EqualError(t, err, choreographyTaskPackageSettlementPersistError)
	require.True(t, broker.tasks[taskPackageSettlementErrorsTask].pendingPackageSettlement)
}
