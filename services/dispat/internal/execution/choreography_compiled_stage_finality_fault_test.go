// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	compiledFinalityStopWriteFailure = "first node cannot write the stop fence"
	compiledFinalityPolicyFailure    = "package outcome cannot be read"
	compiledFinalityPackageBlocker   = "failed-provider"
	compiledFinalityStopEventCount   = 2
	compiledFinalityStopEventIndex   = 0
	compiledFinalityCancelEventIndex = 1
)

func compiledFinalityInertWait(t *testing.T, spec ChoreographyTaskSpec) compiledTaskWaitOptions {
	t.Helper()
	options := compiledStageRecoveryWaitOptions(spec)
	options.Admit = func(context.Context, ChoreographyEvent, Result) (release.StageOutcome, error) {
		t.Fatal("an unclaimed task cannot admit work")
		return release.StageOutcome{}, nil
	}
	return options
}

func TestCompiledStageCancellationRequiresADurableStopFence(t *testing.T) {
	f := newCompiledStageRecoveryFixture(t, KindBuild)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	before, err := f.persist.LedgerHead(t.Context())
	require.NoError(t, err)
	stopErr := errors.New(compiledFinalityStopWriteFailure)
	allowWrites := f.refuseWrites(stopErr)
	options := compiledFinalityInertWait(t, f.provider)
	outcome, err := f.coordinator.waitCompiledTask(ctx, options)
	require.ErrorIs(t, err, stopErr)
	require.True(t, outcome.UnresolvedOffer)
	require.Nil(t, outcome.NoClaim)
	unchanged, err := f.persist.LedgerHead(t.Context())
	require.NoError(t, err)
	require.Equal(t, before, unchanged)
	require.Equal(t, f.provider.ReservationOID, remoteChoreographyOID(t, f.mailbox, f.provider.Branch))

	allowWrites()
	outcome, err = f.coordinator.waitCompiledTask(ctx, options)
	require.ErrorIs(t, err, context.Canceled)
	require.False(t, outcome.UnresolvedOffer)
	require.Equal(t, &release.NoClaimFinality{Blocker: choreographyInertCancelCause, SignedTerminal: true}, outcome.NoClaim)
	page, err := f.persist.ReadEvents(t.Context(), before, compiledStageRecoveryLedgerEvents)
	require.NoError(t, err)
	require.Len(t, page.Events, compiledFinalityStopEventCount)
	require.False(t, page.More)
	require.Equal(t, ChoreographyRunStopping, page.Events[compiledFinalityStopEventIndex].Kind)
	inert := page.Events[compiledFinalityCancelEventIndex]
	require.Equal(t, ChoreographyInertCancelled, inert.Kind)
	require.Equal(t, f.provider.Task, inert.Task)
	require.Equal(t, f.provider.ReservationOID, inert.PriorTaskOID)
	require.Equal(t, inert.TaskOID, remoteChoreographyOID(t, f.mailbox, f.provider.Branch))
}

func TestCompiledStageSkipRequiresPackagePolicyAndInertTaskProof(t *testing.T) {
	f := newCompiledStageRecoveryFixture(t, KindBuild)
	ctx, cancel := context.WithTimeout(t.Context(), compiledStageRecoveryBound)
	defer cancel()
	before, err := f.persist.LedgerHead(ctx)
	require.NoError(t, err)
	options := compiledFinalityInertWait(t, f.provider)
	policyErr := errors.New(compiledFinalityPolicyFailure)
	policy := &brokerErrorsPolicy{skipErr: policyErr}
	f.broker.outcomePolicy = policy
	outcome, err := f.coordinator.waitCompiledTask(ctx, options)
	require.ErrorIs(t, err, policyErr)
	require.True(t, outcome.UnresolvedOffer)
	require.Nil(t, outcome.NoClaim)

	policy.skipErr = nil
	policy.skip = true
	policy.blocker = compiledFinalityPackageBlocker
	fault := choreographyGitErrorsInstall(t, f.persist, choreographyGitErrorsListing, choreographyGitErrorsNoEarlyCalls)
	outcome, err = f.coordinator.waitCompiledTask(ctx, options)
	require.ErrorIs(t, err, choreographyGitErrorsRemoteCause)
	require.ErrorContains(t, err, f.provider.Branch)
	require.True(t, outcome.UnresolvedOffer)
	require.Nil(t, outcome.NoClaim)

	f.mailbox.mailbox.remote = fault.transportx
	outcome, err = f.coordinator.waitCompiledTask(ctx, options)
	require.EqualError(t, err, fmt.Sprintf(compiledStageBlockedErrorFormat, f.provider.Task, compiledFinalityPackageBlocker))
	require.False(t, outcome.UnresolvedOffer)
	require.Equal(t, &release.NoClaimFinality{Blocker: compiledFinalityPackageBlocker}, outcome.NoClaim)
	unchanged, err := f.persist.LedgerHead(ctx)
	require.NoError(t, err)
	require.Equal(t, before, unchanged, "the observer only proves a package skip")
	require.Equal(t, f.provider.ReservationOID, remoteChoreographyOID(t, f.mailbox, f.provider.Branch))
}
