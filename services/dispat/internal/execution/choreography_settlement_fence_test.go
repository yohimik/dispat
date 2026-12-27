// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func settlementFenceDecision(fixture *brokerErrorsFixture) ChoreographyDecision {
	task := fixture.claimed(brokerErrorsBuild)
	task.result = brokerErrorsResultOID
	return ChoreographyDecision{ChoreographyRunBinding: brokerErrorsBinding(), Task: brokerErrorsBuild,
		Branch: task.spec.Branch, Attempt: task.attempt, Node: task.owner,
		ResultOID: task.result, PackageOutcome: brokerErrorsFailed}
}

type settlementFenceLocalStore struct {
	*brokerErrorsPersist
}

func (s *settlementFenceLocalStore) PersistLocalOutcome(context.Context, ChoreographyLocalOutcome) (string, error) {
	return s.decisionOID, nil
}

func TestChoreographySettlementApplyErrorFencesFurtherBrokerWrites(t *testing.T) {
	rows := []struct {
		name   string
		settle func(*testing.T, *brokerErrorsFixture) error
	}{
		{name: "ordinary decision", settle: func(t *testing.T, fixture *brokerErrorsFixture) error {
			return fixture.broker.DecideAttempt(t.Context(), settlementFenceDecision(fixture))
		}},
		{name: "pickup decision", settle: func(t *testing.T, fixture *brokerErrorsFixture) error {
			decision := settlementFenceDecision(fixture)
			task := fixture.task(brokerErrorsBuild)
			task.pickups = map[string]*indexedChoreographyPickup{brokerErrorsPickupID: {
				id: brokerErrorsPickupID, claimOID: task.claim, attempt: task.attempt, node: task.owner,
				resultReceiptOID: task.result}}
			decision.Succeeded = true
			return fixture.broker.DecideAttempt(t.Context(), decision)
		}},
		{name: "blocked", settle: func(t *testing.T, fixture *brokerErrorsFixture) error {
			fixture.policy.skip, fixture.policy.blocker = true, brokerErrorsDependency
			return fixture.broker.AcceptBlocked(t.Context(), ChoreographyBlockedOutcome{
				ChoreographyRunBinding: brokerErrorsBinding(), Task: brokerErrorsBuild,
				Package: brokerErrorsCore, BlockedBy: brokerErrorsDependency, PackageOutcome: brokerErrorsFailed})
		}},
		{name: "local outcome", settle: func(t *testing.T, fixture *brokerErrorsFixture) error {
			task := fixture.claimed(brokerErrorsBuild)
			task.spec.LocalAuthority = true
			fixture.broker.persist = &settlementFenceLocalStore{brokerErrorsPersist: fixture.persist}
			evidence := ChoreographyLocalEffectEvidence{Operation: task.spec.Kind, Package: task.spec.Package,
				Version: "1.0.0", Tag: "v1.0.0", PlanDigest: brokerErrorsBinding().PlanDigest,
				Attempt: task.attempt, Observation: choreographyLocalFailedObservation,
				RecordingMode: choreographyLocalOnlyMode}
			digest, err := DigestChoreographyLocalEffect(evidence)
			require.NoError(t, err)
			return fixture.broker.AcceptLocalOutcome(t.Context(), ChoreographyLocalOutcome{
				ChoreographyRunBinding: brokerErrorsBinding(), Task: brokerErrorsBuild,
				Node: task.owner, EffectDigest: digest, EffectEvidence: evidence, PackageOutcome: brokerErrorsFailed})
		}},
		{name: "virtual descendant", settle: func(t *testing.T, fixture *brokerErrorsFixture) error {
			decision := settlementFenceDecision(fixture)
			decision.PackageOutcome = ""
			fixture.task(brokerErrorsBuild).spec.ExecutorOwned = true
			fixture.task(brokerErrorsCompile).spec.Virtual = true
			fixture.policy.skipErr = brokerErrorsCause
			return fixture.broker.DecideAttempt(t.Context(), decision)
		}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			fixture := brokerErrorsNew(t)
			fixture.policy.applyErr = brokerErrorsCause
			assert.ErrorIs(t, row.settle(t, fixture), brokerErrorsCause)
			require.True(t, fixture.task(brokerErrorsBuild).terminal, "the durable task decision stays final")
			_, err := fixture.broker.StopClaims(t.Context())
			assert.ErrorIs(t, err, brokerErrorsCause)
			assert.ErrorIs(t, err, errChoreographyAtomicUnresolved)
			require.Zero(t, fixture.persist.stops, "no follow-up write during incomplete application")
		})
	}
}

func TestChoreographySettlementFailedPackageApplyRepairsFromTheLedger(t *testing.T) {
	policy := &brokerErrorsPolicy{}
	fixture := newSettlementTransactionFixtureFrom(t, settlementFixtureSettings{
		tasks: []ChoreographyTaskSpec{{Task: repeatedSettlementTask, Package: repeatedSettlementPackage},
			{Task: repeatedSettlementConsumer, Predecessors: []string{repeatedSettlementTask}, NeedsPreparedInput: true}},
		adjustOptions: func(options *FirstNodeBrokerOptions) { options.OutcomePolicy = policy },
	})
	fixture.stopPreparation()
	ctx := t.Context()
	settlement := ChoreographyTaskPackageSettlement{TaskID: fixture.build.Task, PackageOutcome: repeatedSettlementFailed}
	policy.applyErr = brokerErrorsCause
	require.ErrorIs(t, fixture.broker.SettleTaskPackage(ctx, settlement), brokerErrorsCause)
	landed, err := fixture.persist.LedgerHead(ctx)
	require.NoError(t, err)
	require.True(t, fixture.broker.tasks[fixture.build.Task].pendingPackageSettlement)
	_, err = fixture.broker.StopClaims(ctx)
	assert.ErrorIs(t, err, errChoreographyAtomicUnresolved)

	policy.applyErr = nil
	require.NoError(t, fixture.broker.SettleTaskPackage(ctx, settlement))
	require.False(t, fixture.broker.tasks[fixture.build.Task].pendingPackageSettlement)
	require.Zero(t, fixture.broker.tasks[fixture.consumer.Task].remaining)
	after, err := fixture.persist.LedgerHead(ctx)
	require.NoError(t, err)
	assert.Equal(t, landed, after, "repair writes no package, preparation or stop event")
	_, err = fixture.broker.StopClaims(ctx)
	require.NoError(t, err, "decisions resume after exact replay repairs memory")
}

func TestChoreographySettlementFaultAlsoFencesDirectLedgerSeal(t *testing.T) {
	policy := &brokerErrorsPolicy{}
	fixture := repeatedSettlementInert(t, policy)
	ctx := t.Context()
	policy.applyErr = brokerErrorsCause
	require.ErrorIs(t, fixture.broker.SettleInertCancellation(ctx, fixture.spec.Task, repeatedSettlementFailed), brokerErrorsCause)
	landed, err := fixture.persist.LedgerHead(ctx)
	require.NoError(t, err)

	_, err = fixture.persist.SealRun(ctx, choreographyCloseAbortedSeal)
	assert.ErrorIs(t, err, errChoreographyAtomicUnresolved)
	after, err := fixture.persist.LedgerHead(ctx)
	require.NoError(t, err)
	assert.Equal(t, landed, after, "the direct close path shares the settlement write fence")
	if landed != after {
		return
	}

	policy.applyErr = nil
	require.NoError(t, fixture.broker.SettleInertCancellation(ctx, fixture.spec.Task, repeatedSettlementFailed))
	_, err = fixture.persist.SealRun(ctx, choreographyCloseAbortedSeal)
	require.NoError(t, err, "an exact repair clears the shared persistence fence")
}

func TestChoreographySettlementNoClaimApplyRepairsFromTheLedger(t *testing.T) {
	policy := &brokerErrorsPolicy{}
	fixture := repeatedSettlementNoClaimPending(t, policy)
	ctx := t.Context()
	policy.applyErr = brokerErrorsCause
	require.ErrorIs(t, fixture.broker.SettleNoClaimFailure(ctx, fixture.spec.Task, repeatedSettlementFailed), brokerErrorsCause)
	landed, err := fixture.persist.LedgerHead(ctx)
	require.NoError(t, err)
	require.True(t, fixture.broker.IsNoClaimExpired(fixture.spec.Task))
	_, err = fixture.broker.StopClaims(ctx)
	assert.ErrorIs(t, err, errChoreographyAtomicUnresolved)

	policy.applyErr = nil
	require.NoError(t, fixture.broker.SettleNoClaimFailure(ctx, fixture.spec.Task, repeatedSettlementFailed))
	require.False(t, fixture.broker.IsNoClaimExpired(fixture.spec.Task))
	require.Zero(t, fixture.broker.tasks[repeatedSettlementConsumer].remaining)
	after, err := fixture.persist.LedgerHead(ctx)
	require.NoError(t, err)
	assert.Equal(t, landed, after)
}
