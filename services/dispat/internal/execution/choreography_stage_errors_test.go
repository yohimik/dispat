// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const stageErrorsOutcome = release.PackageOutcome("succeeded")

var stageErrorsLocalFailure = errors.New("stage errors: local slot failed")

func stageErrorsCoordinator(t *testing.T, pending *choreographyPendingDecision) *Coordinator {
	t.Helper()
	broker, _ := taskPackageSettlementErrorsBroker(t, &taskPackageSettlementErrorsPersist{})
	coordinator := &Coordinator{choreographyBroker: broker}
	if pending != nil {
		coordinator.choreographyPending.Store(taskPackageSettlementErrorsTask, pending)
	}
	return coordinator
}

// TestStageErrorsSettlementKeepsThePendingDecision refuses one settlement per
// row and checks the pending decision stays registered for a retry.
func TestStageErrorsSettlementKeepsThePendingDecision(t *testing.T) {
	failed := make(chan error, 1)
	failed <- stageErrorsLocalFailure
	rows := []struct {
		name    string
		pending *choreographyPendingDecision
		cancel  bool
		want    string
		wantIs  error
	}{
		{name: "package settlement refused", pending: &choreographyPendingDecision{packageSettlementPending: true,
			outputAdmissionRejected: true}, want: choreographyTaskPackageSettlementAdmissionError},
		{name: "decision refused", pending: &choreographyPendingDecision{
			decision: ChoreographyDecision{Task: taskPackageSettlementErrorsTask}}, want: choreographyBrokerInvalidAttemptDecisionError},
		{name: "local slot failed", pending: &choreographyPendingDecision{decided: true, localDone: failed},
			wantIs: stageErrorsLocalFailure},
		{name: "local slot still running", pending: &choreographyPendingDecision{decided: true, localDone: make(chan error)},
			cancel: true, wantIs: context.Canceled},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			coordinator := stageErrorsCoordinator(t, row.pending)
			ctx := t.Context()
			if row.cancel {
				cancelled, cancel := context.WithCancel(ctx)
				cancel()
				ctx = cancelled
			}
			err := coordinator.SettleChoreographyTask(ctx, taskPackageSettlementErrorsTask, stageErrorsOutcome)
			if row.wantIs != nil {
				require.ErrorIs(t, err, row.wantIs)
			} else {
				require.EqualError(t, err, row.want)
			}
			_, kept := coordinator.choreographyPending.Load(taskPackageSettlementErrorsTask)
			require.True(t, kept, "a refused settlement leaves the decision to retry")
		})
	}
}

func TestStageErrorsSettlementWithoutPendingDecision(t *testing.T) {
	coordinator := stageErrorsCoordinator(t, nil)
	err := coordinator.SettleChoreographyTask(t.Context(), taskPackageSettlementErrorsTask, stageErrorsOutcome)
	require.EqualError(t, err, "execution: choreography task "+taskPackageSettlementErrorsTask+
		" has no admitted result awaiting settlement")

	settled := 0
	done := make(chan error, 1)
	done <- nil
	coordinator = stageErrorsCoordinator(t, &choreographyPendingDecision{decided: true, localDone: done,
		watchSettled: func() { settled++ }})
	require.NoError(t, coordinator.SettleChoreographyTask(t.Context(), taskPackageSettlementErrorsTask, stageErrorsOutcome))
	_, kept := coordinator.choreographyPending.Load(taskPackageSettlementErrorsTask)
	require.False(t, kept)
	require.Equal(t, 1, settled)
}
