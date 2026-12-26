// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestInertCancelErrorsCancellationNeedsItsStore(t *testing.T) {
	var absent *FirstNodeBroker
	require.False(t, absent.IsInertCancelled(brokerErrorsBuild))

	fx := brokerErrorsNew(t)
	fx.broker.stopping = true
	require.EqualError(t, fx.broker.CancelInertTask(t.Context(), brokerErrorsBuild), choreographyInertCancelPersistError)
	persist := fx.settling()
	persist.settleErr = brokerErrorsCause
	require.ErrorIs(t, fx.broker.CancelInertTask(t.Context(), brokerErrorsBuild), brokerErrorsCause)
	task := fx.task(brokerErrorsBuild)
	require.False(t, task.terminal, "an unwritten cancellation leaves the task open")
	require.False(t, fx.broker.IsInertCancelled(brokerErrorsBuild))
	require.Equal(t, task.spec.ReservationOID, task.tip)
}

func TestInertCancelErrorsSettlementStopsAtTheFailingStep(t *testing.T) {
	rows := []struct {
		name    string
		settle  bool
		setup   func(*brokerErrorsFixture, *brokerErrorsSettlePersist)
		want    string
		cause   error
		pending bool
	}{
		{name: "outcome refused", setup: func(fx *brokerErrorsFixture, _ *brokerErrorsSettlePersist) {
			fx.policy.validateErr = brokerErrorsCause
		}, cause: brokerErrorsCause},
		{name: "no settlement store", want: choreographyInertCancelPersistError},
		{name: "settlement not written", settle: true, setup: func(_ *brokerErrorsFixture, p *brokerErrorsSettlePersist) {
			p.settleErr = brokerErrorsCause
		}, cause: brokerErrorsCause},
		{name: "outcome not applied", settle: true, setup: func(fx *brokerErrorsFixture, _ *brokerErrorsSettlePersist) {
			fx.policy.applyErr = brokerErrorsCause
		}, cause: brokerErrorsCause},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			fx := brokerErrorsNew(t)
			task := fx.task(brokerErrorsBuild)
			task.terminal, task.pendingInertCancel, task.tip = true, true, brokerErrorsResultOID
			var persist *brokerErrorsSettlePersist
			if row.settle {
				persist = fx.settling()
			}
			if row.setup != nil {
				row.setup(fx, persist)
			}
			err := fx.broker.SettleInertCancellation(t.Context(), brokerErrorsBuild, brokerErrorsFailed)
			if row.cause != nil {
				require.ErrorIs(t, err, row.cause)
			} else {
				require.EqualError(t, err, row.want)
			}
			require.True(t, task.pendingInertCancel, "a failed settlement keeps the package gate")
			require.Empty(t, fx.broker.packageState[brokerErrorsCore])
		})
	}
}
