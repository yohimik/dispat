// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// parkClaimsOnCapacity answers every proposal with a signed budget refusal,
// which settles it without a refresh, so one poll proposes every ready task.
func (fixture *compiledRefreshFixture) parkClaimsOnCapacity(t *testing.T) {
	fixture.client.claim = func(proposal ChoreographyClaimProposal) (ChoreographyReceipt, error) {
		fixture.proposals = append(fixture.proposals, proposal)
		receipt := fixture.refusal(t, proposal, ChoreographyRefusalCapacity)
		receipt.CapacityScope, receipt.Budget = compiledCapacityScopeBudget, ChoreographyBudgetBuild
		return receipt, nil
	}
}

func (fixture *compiledRefreshFixture) requireNoStrandedSelection(t *testing.T) {
	t.Helper()
	for name, task := range fixture.run.frontier.tasks {
		require.Falsef(t, task.state == frontierPending && fixture.run.pending[name] == nil,
			"task %s has no proposal and no lease but is locally pending", name)
	}
}

// A transient failure of the independent interpretation callback happens
// before any proposal or lease exists, so the selected task must stay
// selectable on the next poll instead of being stranded as locally pending.
func TestInterpretedTransientReadyFrameFailureKeepsTaskSelectable(t *testing.T) {
	fixture := newCompiledRefreshFixture(t)
	var logs bytes.Buffer
	fixture.worker.Log = zerolog.New(&logs)
	transient := errors.New("transient pinned-object read failure")
	calls := map[string]int{}
	fixture.run.interpreted = &InterpretedRun{
		PrepareReady: func(_ context.Context, input InterpretedReadyInput) (InterpretedReadyFrame, error) {
			calls[input.Task.Spec.Task]++
			return InterpretedReadyFrame{}, transient
		},
	}
	for range 2 {
		_, err := fixture.worker.pickCompiledTasks(t.Context(), fixture.run)
		require.NoError(t, err, "a transient read is retried by the next poll, not reported as a node failure")
		fixture.requireNoStrandedSelection(t)
		fixture.requireNoHeldSlots(t)
	}
	require.Equal(t, map[string]int{"api:build": 1, "cli:build": 1}, calls,
		"each poll tries one task and the restored task waits behind the other ready task")
	require.Contains(t, logs.String(), `"level":"warn"`)
	require.Contains(t, logs.String(), `"run":"run-1"`)
	require.Contains(t, logs.String(), transient.Error())

	fixture.run.interpreted = nil
	fixture.parkClaimsOnCapacity(t)
	_, err := fixture.worker.pickCompiledTasks(t.Context(), fixture.run)
	require.NoError(t, err)
	require.Len(t, fixture.proposals, 2, "both restored tasks are proposed once the read succeeds")
}

// The durable node-slot journal can fail after selection, for example while
// another process holds its lock. No proposal exists yet, so the in-process
// slot is returned and the task is selected again on the next poll.
func TestCompiledNodeSlotFailureAfterSelectionKeepsTaskSelectable(t *testing.T) {
	fixture := newCompiledRefreshFixture(t)
	authorityID := fixture.worker.Report.AuthorityID
	fixture.worker.Report.AuthorityID = "another-authority"
	_, err := fixture.worker.pickCompiledTasks(t.Context(), fixture.run)
	require.NoError(t, err)
	require.Empty(t, fixture.proposals)
	fixture.requireNoStrandedSelection(t)
	fixture.requireNoHeldSlots(t)

	fixture.worker.Report.AuthorityID = authorityID
	fixture.parkClaimsOnCapacity(t)
	_, err = fixture.worker.pickCompiledTasks(t.Context(), fixture.run)
	require.NoError(t, err)
	require.Len(t, fixture.proposals, 2)
}

// A derived frame that differs from the signed graph cannot change on retry
// because every input is pinned. The run stops selecting on this node and the
// task is not left locally pending.
func TestInterpretedReadyFrameMismatchQuarantinesRunWithoutStrandingTask(t *testing.T) {
	fixture := newCompiledRefreshFixture(t)
	calls := 0
	fixture.run.interpreted = &InterpretedRun{
		PrepareReady: func(context.Context, InterpretedReadyInput) (InterpretedReadyFrame, error) {
			calls++
			return InterpretedReadyFrame{}, nil
		},
	}
	_, err := fixture.worker.pickCompiledTasks(t.Context(), fixture.run)
	require.ErrorContains(t, err, interpretedReadyFrameMismatchError)
	require.ErrorContains(t, err, "run-1")
	require.True(t, fixture.run.isQuarantined)
	fixture.requireNoStrandedSelection(t)
	fixture.requireNoHeldSlots(t)

	_, err = fixture.worker.pickCompiledTasks(t.Context(), fixture.run)
	require.NoError(t, err)
	require.Equal(t, 1, calls, "a quarantined run is not derived again on every poll")
	require.Empty(t, fixture.proposals)
}
