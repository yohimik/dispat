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

const (
	stageErrorsOutcome                = release.PackageOutcome("succeeded")
	stageErrorsDeferredPackageOutcome = release.PackageOutcome("")
)

var stageErrorsSettlementWriteFailure = errors.New("stage errors: settlement write interrupted")

type stageErrorsPersist struct {
	taskPackageSettlementErrorsPersist
	writeErr error
}

func (persist *stageErrorsPersist) PersistTaskPackageSettlement(ctx context.Context,
	settlement ChoreographyTaskPackageSettlement) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if persist.writeErr != nil {
		return persist.writeErr
	}
	return persist.taskPackageSettlementErrorsPersist.PersistTaskPackageSettlement(ctx, settlement)
}

func stageErrorsCoordinator(t *testing.T, persist ChoreographyPersistable, pending *choreographyPendingDecision) *Coordinator {
	t.Helper()
	broker, _ := taskPackageSettlementErrorsBroker(t, persist)
	coordinator := &Coordinator{choreographyBroker: broker}
	if pending != nil {
		coordinator.choreographyPending.Store(taskPackageSettlementErrorsTask, pending)
	}
	return coordinator
}

// TestStageErrorsSettlementKeepsThePendingDecision refuses one settlement per
// row and checks the pending decision stays registered for a retry.
func TestStageErrorsSettlementKeepsThePendingDecision(t *testing.T) {
	rows := []struct {
		name     string
		pending  *choreographyPendingDecision
		outcome  release.PackageOutcome
		isCancel bool
		writeErr error
		want     string
		wantIs   error
	}{
		{name: "package settlement refused", pending: &choreographyPendingDecision{packageSettlementPending: true,
			outputAdmissionRejected: true}, outcome: stageErrorsOutcome, want: choreographyTaskPackageSettlementAdmissionError},
		{name: "decision refused", pending: &choreographyPendingDecision{
			decision: ChoreographyDecision{Task: taskPackageSettlementErrorsTask}}, outcome: stageErrorsOutcome,
			want: choreographyBrokerInvalidAttemptDecisionError},
		{name: "settlement write failed", pending: &choreographyPendingDecision{packageSettlementPending: true},
			outcome: stageErrorsDeferredPackageOutcome, writeErr: stageErrorsSettlementWriteFailure,
			wantIs: stageErrorsSettlementWriteFailure},
		{name: "settlement write cancelled", pending: &choreographyPendingDecision{packageSettlementPending: true},
			outcome: stageErrorsDeferredPackageOutcome, isCancel: true, wantIs: context.Canceled},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			persist := &stageErrorsPersist{writeErr: row.writeErr}
			settled := 0
			row.pending.watchSettled = func() { settled++ }
			coordinator := stageErrorsCoordinator(t, persist, row.pending)
			ctx := t.Context()
			if row.isCancel {
				cancelled, cancel := context.WithCancel(ctx)
				cancel()
				ctx = cancelled
			}
			err := coordinator.SettleChoreographyTask(ctx, taskPackageSettlementErrorsTask, row.outcome)
			if row.wantIs != nil {
				require.ErrorIs(t, err, row.wantIs)
			} else {
				require.EqualError(t, err, row.want)
			}
			pending, kept := coordinator.choreographyPending.Load(taskPackageSettlementErrorsTask)
			require.True(t, kept, "a refused settlement leaves the decision to retry")
			require.Same(t, row.pending, pending)
			require.Zero(t, settled)
			require.Empty(t, persist.persisted)
			if row.wantIs == nil {
				return
			}
			persist.writeErr = nil
			require.NoError(t, coordinator.SettleChoreographyTask(t.Context(), taskPackageSettlementErrorsTask, row.outcome))
			_, kept = coordinator.choreographyPending.Load(taskPackageSettlementErrorsTask)
			require.False(t, kept)
			require.Len(t, persist.persisted, 1)
			require.Equal(t, 1, settled)
		})
	}
}

func TestStageErrorsSettlementWithoutPendingDecision(t *testing.T) {
	persist := &taskPackageSettlementErrorsPersist{}
	coordinator := stageErrorsCoordinator(t, persist, nil)
	err := coordinator.SettleChoreographyTask(t.Context(), taskPackageSettlementErrorsTask, stageErrorsOutcome)
	require.EqualError(t, err, "execution: choreography task "+taskPackageSettlementErrorsTask+
		" has no admitted result awaiting settlement")

	settled := 0
	coordinator = stageErrorsCoordinator(t, persist, &choreographyPendingDecision{decided: true,
		watchSettled: func() { settled++ }})
	require.NoError(t, coordinator.SettleChoreographyTask(t.Context(), taskPackageSettlementErrorsTask, stageErrorsOutcome))
	_, kept := coordinator.choreographyPending.Load(taskPackageSettlementErrorsTask)
	require.False(t, kept)
	require.Equal(t, 1, settled)
}
