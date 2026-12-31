// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	noClaimPackageRecoveryFirst     = "core:first"
	noClaimPackageRecoverySecond    = "core:second"
	noClaimPackageRecoveryConsumer  = "consumer:build"
	noClaimPackageRecoveryPackage   = "core"
	noClaimPackageRecoveryAdmission = 1
	noClaimPackageRecoveryApply     = "package evaluator is unavailable"
)

func TestBrokerNoClaimSettlementRecoversOneCausalFailureForTwoExpiredSiblings(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), brokerRecoveryContactWaitLimit)
	defer cancel()
	f, persist, _, first := newChoreographyLedgerFixtureWithSettings(t,
		choreographyLedgerFixtureSettings{AuthorityID: compiledStageRecoveryAuthorityID,
			AdmissionSeconds: noClaimPackageRecoveryAdmission,
			Tasks: []ChoreographyTaskSpec{
				{Task: noClaimPackageRecoveryFirst, Package: noClaimPackageRecoveryPackage, Placement: PlacementWorker},
				{Task: noClaimPackageRecoverySecond, Package: noClaimPackageRecoveryPackage, Placement: PlacementWorker},
				{Task: noClaimPackageRecoveryConsumer, Package: "consumer",
					Predecessors: []string{noClaimPackageRecoveryFirst, noClaimPackageRecoverySecond}},
			}})
	second, consumer := persist.opts.Tasks[1], persist.opts.Tasks[2]
	policy := &brokerErrorsPolicy{}
	options := choreographyFixtureBrokerOptions(persist)
	options.OutcomePolicy = policy
	broker, err := RecoverFirstNodeBroker(ctx, options)
	require.NoError(t, err)
	deadline, err := time.Parse(choreographyAdmissionTimeFormat, broker.admissionDeadlineUTC)
	require.NoError(t, err)
	for now := broker.choreographyNow(); now.Before(deadline); now = broker.choreographyNow() {
		timer := time.NewTimer(deadline.Sub(now))
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			t.Fatal(ctx.Err())
		}
	}
	require.NoError(t, ctx.Err())
	for _, spec := range []ChoreographyTaskSpec{first, second} {
		require.NoError(t, broker.ExpireUnclaimed(ctx, spec.Task))
		require.True(t, broker.IsNoClaimExpired(spec.Task))
		require.Empty(t, broker.packageState[spec.Package])
	}
	firstOID, secondOID := broker.tasks[first.Task].tip, broker.tasks[second.Task].tip
	before, err := persist.LedgerHead(ctx)
	require.NoError(t, err)
	remaining := broker.tasks[consumer.Task].remaining
	require.Equal(t, len(consumer.Predecessors), remaining)
	require.ErrorContains(t, persist.PersistNoClaimPackageSettlement(ctx, second.Task, secondOID, ""),
		choreographyNoClaimStateError)
	require.Equal(t, before.OID, remoteChoreographyOID(t, f, persist.opts.Ledger.Branch))

	fault := choreographyGitErrorsInstall(t, persist, choreographyGitErrorsAtomicPush, choreographyGitErrorsNoEarlyCalls)
	require.ErrorIs(t, broker.SettleNoClaimFailure(ctx, first.Task, brokerRecoveryPackageOutcome), choreographyGitErrorsRemoteCause)
	require.Equal(t, remaining, broker.tasks[consumer.Task].remaining)
	require.True(t, broker.IsNoClaimExpired(first.Task))
	f.mailbox.remote = fault.transportx
	require.Equal(t, before.OID, remoteChoreographyOID(t, f, persist.opts.Ledger.Branch))

	applyErr := errors.New(noClaimPackageRecoveryApply)
	policy.applyErr = applyErr
	require.ErrorIs(t, broker.SettleNoClaimFailure(ctx, first.Task, brokerRecoveryPackageOutcome), applyErr)
	require.True(t, broker.IsNoClaimExpired(first.Task))
	require.Empty(t, broker.packageState[first.Package])
	require.Equal(t, remaining, broker.tasks[consumer.Task].remaining)
	firstPage, err := persist.ReadEvents(ctx, before, compiledStageRecoveryLedgerEvents)
	require.NoError(t, err)
	firstSettled := requireStageRecoverySingleEvent(t, firstPage)
	require.Equal(t, ChoreographyNoClaimPackageSettled, firstSettled.Kind)
	require.Equal(t, firstOID, firstSettled.TaskOID)
	require.Equal(t, brokerRecoveryPackageOutcome, firstSettled.PackageOutcome)

	policy.applyErr = nil
	require.NoError(t, broker.SettleNoClaimFailure(ctx, first.Task, brokerRecoveryPackageOutcome))
	require.False(t, broker.IsNoClaimExpired(first.Task))
	require.True(t, broker.IsNoClaimExpired(second.Task))
	require.Equal(t, brokerRecoveryPackageOutcome, broker.packageState[first.Package])
	require.Equal(t, remaining-1, broker.tasks[consumer.Task].remaining)
	require.Equal(t, firstPage.Cursor.OID, remoteChoreographyOID(t, f, persist.opts.Ledger.Branch))

	require.ErrorContains(t, persist.PersistNoClaimPackageSettlement(ctx, second.Task, secondOID, brokerRecoveryPackageOutcome),
		choreographyNoClaimStateError, "the second sibling cannot sign a second causal failure")
	require.NoError(t, broker.SettleNoClaimFailure(ctx, second.Task, ""))
	require.Zero(t, broker.tasks[consumer.Task].remaining)
	require.False(t, broker.IsNoClaimExpired(second.Task))
	page, err := persist.ReadEvents(ctx, firstPage.Cursor, compiledStageRecoveryLedgerEvents)
	require.NoError(t, err)
	secondSettled := requireStageRecoverySingleEvent(t, page)
	require.Equal(t, secondOID, secondSettled.TaskOID)
	require.Empty(t, secondSettled.PackageOutcome)
	require.Equal(t, secondOID, remoteChoreographyOID(t, f, second.Branch))

	cold, err := NewGitChoreographyPersist(persist.opts)
	require.NoError(t, err)
	fault = choreographyGitErrorsInstall(t, cold, choreographyGitErrorsListing, choreographyGitErrorsNoEarlyCalls)
	_, found, err := cold.LookupNoClaimPackageSettlement(ctx, second.Task, secondOID)
	require.ErrorIs(t, err, choreographyGitErrorsRemoteCause)
	require.False(t, found)
	f.mailbox.remote = fault.transportx
	options.Persist = cold
	restarted, err := RecoverFirstNodeBroker(ctx, options)
	require.NoError(t, err)
	require.NoError(t, restarted.SettleNoClaimFailure(ctx, second.Task, ""))
	require.Zero(t, restarted.tasks[consumer.Task].remaining)
	require.Equal(t, brokerRecoveryPackageOutcome, restarted.packageState[second.Package])
	require.Equal(t, page.Cursor.OID, remoteChoreographyOID(t, f, persist.opts.Ledger.Branch))
}
