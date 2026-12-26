// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	noClaimErrorsPastDeadline = "2026-01-01T00:00:00Z"
	noClaimErrorsPlacement    = Placement("nowhere")
	noClaimErrorsMissing      = "missing"
)

func TestNoClaimErrorsExpiryRefusedAtEachStep(t *testing.T) {
	refusal := func(task, reason string) string {
		return formatChoreographyNoClaimRefusal(choreographyNoClaimBrokerPhase, task, reason).Error()
	}
	build := func(fx *brokerErrorsFixture) *indexedChoreographyTask { return fx.task(brokerErrorsBuild) }
	rows := []struct {
		name    string
		task    string
		setup   func(*brokerErrorsFixture)
		settle  bool
		want    string
		cause   error
		written int
	}{
		{name: "unreadable admission deadline", task: brokerErrorsBuild,
			setup: func(fx *brokerErrorsFixture) { fx.broker.admissionDeadlineUTC = "" }, want: choreographyNoClaimPolicyError},
		{name: "execution not started", task: brokerErrorsBuild,
			setup: func(fx *brokerErrorsFixture) { fx.broker.executionStarted = false },
			want:  refusal(brokerErrorsBuild, choreographyNoClaimNotStartedReason)},
		{name: "run sealed", task: brokerErrorsBuild, setup: func(fx *brokerErrorsFixture) { fx.broker.sealed = true },
			want: refusal(brokerErrorsBuild, choreographyNoClaimSealedReason)},
		{name: "task absent", task: noClaimErrorsMissing, want: refusal(noClaimErrorsMissing, choreographyNoClaimMissingTaskReason)},
		{name: "virtual task", task: brokerErrorsBuild, setup: func(fx *brokerErrorsFixture) { build(fx).spec.Virtual = true },
			want: refusal(brokerErrorsBuild, choreographyNoClaimVirtualTaskReason)},
		{name: "placement that cannot expire", task: brokerErrorsBuild,
			setup: func(fx *brokerErrorsFixture) { build(fx).spec.Placement = noClaimErrorsPlacement },
			want:  refusal(brokerErrorsBuild, choreographyNoClaimPlacementReason)},
		{name: "local authority task", task: brokerErrorsBuild,
			setup: func(fx *brokerErrorsFixture) { build(fx).spec.LocalAuthority = true },
			want:  refusal(brokerErrorsBuild, choreographyNoClaimAuthorityReason)},
		{name: "prepared blocker without a package", task: brokerErrorsBuild,
			setup: func(fx *brokerErrorsFixture) {
				build(fx).spec.Package, build(fx).preparedBlockedBy = "", brokerErrorsProvider
			},
			want: refusal(brokerErrorsBuild, choreographyNoClaimPreparedBlockerReason)},
		{name: "no expiry store", task: brokerErrorsBuild,
			setup: func(fx *brokerErrorsFixture) { fx.broker.draining[brokerErrorsWorker] = true },
			want:  choreographyNoClaimPersistError},
		{name: "expiry not written", task: brokerErrorsBuild, settle: true,
			setup: func(fx *brokerErrorsFixture) { fx.broker.draining[brokerErrorsWorker] = true },
			cause: brokerErrorsCause, written: 1},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			fx := brokerErrorsNew(t)
			fx.broker.admissionDeadlineUTC = noClaimErrorsPastDeadline
			var persist *brokerErrorsSettlePersist
			if row.settle {
				persist = fx.settling()
				persist.settleErr = brokerErrorsCause
			}
			if row.setup != nil {
				row.setup(fx)
			}
			err := fx.broker.ExpireUnclaimed(t.Context(), row.task)
			if row.cause != nil {
				require.ErrorIs(t, err, row.cause)
			} else {
				require.EqualError(t, err, row.want)
			}
			if persist != nil {
				require.Equal(t, row.written, persist.settlement)
			}
			require.False(t, build(fx).terminal, "a refused expiry leaves the task open")
			require.Equal(t, build(fx).spec.ReservationOID, build(fx).tip)
		})
	}
}

func TestNoClaimErrorsSettlementRefusedAtEachStep(t *testing.T) {
	pending := func(fx *brokerErrorsFixture) *indexedChoreographyTask {
		task := fx.task(brokerErrorsBuild)
		task.terminal, task.pendingNoClaim, task.tip = true, true, brokerErrorsResultOID
		return task
	}
	rows := []struct {
		name    string
		settle  bool
		setup   func(*brokerErrorsFixture, *brokerErrorsSettlePersist)
		outcome string
		want    string
		cause   error
	}{
		{name: "task not final", outcome: brokerErrorsFailed, want: choreographyNoClaimStateError},
		{name: "settlement lookup fails", settle: true, outcome: brokerErrorsFailed,
			setup: func(fx *brokerErrorsFixture, p *brokerErrorsSettlePersist) {
				pending(fx)
				p.lookupErr = brokerErrorsCause
			},
			cause: brokerErrorsCause},
		{name: "no pending expiry", outcome: brokerErrorsFailed,
			setup: func(fx *brokerErrorsFixture, _ *brokerErrorsSettlePersist) { pending(fx).pendingNoClaim = false },
			want:  choreographyNoClaimStateError},
		{name: "package already settled", outcome: brokerErrorsFailed,
			setup: func(fx *brokerErrorsFixture, _ *brokerErrorsSettlePersist) {
				pending(fx)
				fx.broker.packageState[brokerErrorsCore] = brokerErrorsFailed
			}, want: choreographyNoClaimStateError},
		{name: "outcome refused", outcome: brokerErrorsFailed,
			setup: func(fx *brokerErrorsFixture, _ *brokerErrorsSettlePersist) {
				pending(fx)
				fx.policy.validateErr = brokerErrorsCause
			}, cause: brokerErrorsCause},
		{name: "no settlement store", outcome: brokerErrorsFailed,
			setup: func(fx *brokerErrorsFixture, _ *brokerErrorsSettlePersist) { pending(fx) }, want: choreographyNoClaimPersistError},
		{name: "settlement not written", settle: true, outcome: brokerErrorsFailed,
			setup: func(fx *brokerErrorsFixture, p *brokerErrorsSettlePersist) {
				pending(fx)
				p.settleErr = brokerErrorsCause
			},
			cause: brokerErrorsCause},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			fx := brokerErrorsNew(t)
			var persist *brokerErrorsSettlePersist
			if row.settle {
				persist = fx.settling()
			}
			if row.setup != nil {
				row.setup(fx, persist)
			}
			before := fx.broker.packageState[brokerErrorsCore]
			err := fx.broker.SettleNoClaimFailure(t.Context(), brokerErrorsBuild, row.outcome)
			if row.cause != nil {
				require.ErrorIs(t, err, row.cause)
			} else {
				require.EqualError(t, err, row.want)
			}
			require.Equal(t, before, fx.broker.packageState[brokerErrorsCore], "a refused settlement applies no package outcome")
		})
	}
}
