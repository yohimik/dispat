// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"crypto/sha256"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	compiledWaitAdmissionSeconds = 1
	compiledWaitWrongPlatform    = "plan9/mips"
	compiledWaitLocalFailure     = "local inputs unavailable"
)

func TestCompiledWaitRequiresProofOfAPackagePolicySkip(t *testing.T) {
	f := newCompiledStageRecoveryFixture(t, KindBuild)
	ctx, cancel := context.WithTimeout(t.Context(), compiledStageRecoveryBound)
	defer cancel()
	before, err := f.persist.LedgerHead(ctx)
	require.NoError(t, err)
	providerPolicy := ChoreographyPackagePolicy{
		Package: f.provider.Package, Mode: KindRun, OnError: packagePolicyContinueOnError}
	policy, err := NewChoreographyPackageOutcomeEvaluator([]ChoreographyPackagePolicy{providerPolicy})
	require.NoError(t, err)
	f.broker.outcomePolicy = policy
	failure := ChoreographyDelegatedFailure{TaskID: f.provider.Task, Part: release.PartInputs,
		ErrorSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(compiledWaitLocalFailure))), Outcome: release.OutcomeFailed}
	require.NoError(t, f.coordinator.BlockChoreographyDelegatedFailure(ctx, failure))
	blockedPage, err := f.persist.ReadEvents(ctx, before, compiledStageRecoveryLedgerEvents)
	require.NoError(t, err)
	blocked := requireStageRecoverySingleEvent(t, blockedPage)
	require.Equal(t, ChoreographyBlocked, blocked.Kind)
	require.Equal(t, f.provider.Package, blocked.BlockedBy)

	providerOptions := compiledStageRecoveryWaitOptions(f.provider)
	outcome, err := f.coordinator.waitCompiledTask(ctx, providerOptions)
	require.ErrorContains(t, err, fmt.Sprintf(compiledStageBlockedErrorFormat, f.provider.Task, f.provider.Package))
	require.Equal(t, release.StageOutcome{NoClaim: &release.NoClaimFinality{Blocker: f.provider.Package}}, outcome)

	options := compiledStageRecoveryWaitOptions(f.consumer)
	outcome, err = f.coordinator.waitCompiledTask(ctx, options)
	require.ErrorContains(t, err, fmt.Sprintf(packagePolicyMissingErrorFormat, f.consumer.Package))
	require.True(t, outcome.UnresolvedOffer)
	require.Nil(t, outcome.NoClaim)

	policy, err = NewChoreographyPackageOutcomeEvaluator([]ChoreographyPackagePolicy{
		providerPolicy,
		{Package: f.consumer.Package, Mode: KindRun, OnError: packagePolicySkipOnError, Direct: []string{f.provider.Package}},
	})
	require.NoError(t, err)
	require.NoError(t, policy.ApplyOutcome(f.provider.Package, blocked.PackageOutcome))
	f.broker.outcomePolicy = policy
	fault := choreographyGitErrorsInstall(t, f.persist, choreographyGitErrorsListing, choreographyGitErrorsNoEarlyCalls)
	outcome, err = f.coordinator.waitCompiledTask(ctx, options)
	require.ErrorIs(t, err, choreographyGitErrorsRemoteCause)
	require.True(t, outcome.UnresolvedOffer)
	require.Nil(t, outcome.NoClaim)

	f.mailbox.mailbox.remote = fault.transportx
	outcome, err = f.coordinator.waitCompiledTask(ctx, options)
	require.ErrorContains(t, err, fmt.Sprintf(compiledStageBlockedErrorFormat, f.consumer.Task, f.provider.Package))
	require.Equal(t, release.StageOutcome{NoClaim: &release.NoClaimFinality{Blocker: f.provider.Package}}, outcome)
	require.Equal(t, f.consumer.ReservationOID, remoteChoreographyOID(t, f.mailbox, f.consumer.Branch))
	require.Equal(t, blockedPage.Cursor.OID, remoteChoreographyOID(t, f.mailbox, f.persist.opts.Ledger.Branch))

	stop, err := f.broker.StopClaims(ctx)
	require.NoError(t, err)
	outcome, err = f.coordinator.waitCompiledTask(ctx, providerOptions)
	require.ErrorContains(t, err, fmt.Sprintf(compiledStageRunStoppedErrorFormat, f.provider.Task))
	require.Equal(t, release.StageOutcome{NoClaim: &release.NoClaimFinality{Blocker: f.provider.Package}}, outcome)
	require.Equal(t, blocked.TaskOID, remoteChoreographyOID(t, f.mailbox, f.provider.Branch))
	require.Equal(t, stop.OID, remoteChoreographyOID(t, f.mailbox, f.persist.opts.Ledger.Branch))
}

func TestCompiledWaitRequiresSignedExpiryForAnIncompatibleNode(t *testing.T) {
	mailbox, persist, _, task := newChoreographyLedgerFixtureWithSettings(t,
		choreographyLedgerFixtureSettings{AuthorityID: compiledStageRecoveryAuthorityID,
			AdmissionSeconds: compiledWaitAdmissionSeconds,
			Tasks: []ChoreographyTaskSpec{{Task: compiledStageRecoveryConsumerTask, Package: compiledStageRecoveryConsumer,
				Placement: PlacementAnyNode, Platforms: []string{compiledWaitWrongPlatform}}}})
	coordinator := newNoClaimRecoveryCoordinator(t, mailbox, persist)
	ctx, cancel := context.WithTimeout(t.Context(), compiledStageRecoveryBound)
	defer cancel()
	start, err := persist.LedgerHead(ctx)
	require.NoError(t, err)
	options := compiledStageRecoveryWaitOptions(task)
	fault := choreographyGitErrorsInstall(t, persist, choreographyGitErrorsAtomicPush, choreographyGitErrorsNoEarlyCalls)
	outcome, err := coordinator.waitCompiledTask(ctx, options)
	require.ErrorIs(t, err, choreographyGitErrorsRemoteCause)
	require.True(t, outcome.UnresolvedOffer)
	require.Nil(t, outcome.NoClaim)
	require.False(t, coordinator.choreographyBroker.IsNoClaimExpired(task.Task))

	mailbox.mailbox.remote = fault.transportx
	require.Equal(t, task.ReservationOID, remoteChoreographyOID(t, mailbox, task.Branch))
	require.Equal(t, start.OID, remoteChoreographyOID(t, mailbox, persist.opts.Ledger.Branch))
	outcome, err = coordinator.waitCompiledTask(ctx, options)
	require.ErrorContains(t, err, fmt.Sprintf(compiledStageNoCompatibleNodeFormat, task.Task))
	require.Equal(t, release.StageOutcome{NoClaim: &release.NoClaimFinality{
		Blocker: choreographyNoCompatibleAdmittedNodeCause, SignedTerminal: true}}, outcome)
	page, err := persist.ReadEvents(ctx, start, compiledStageRecoveryLedgerEvents)
	require.NoError(t, err)
	expired := requireStageRecoverySingleEvent(t, page)
	require.Equal(t, ChoreographyNoClaimExpired, expired.Kind)
	require.Equal(t, task.ReservationOID, expired.PriorTaskOID)
	require.Equal(t, expired.TaskOID, remoteChoreographyOID(t, mailbox, task.Branch))
	require.True(t, coordinator.choreographyBroker.IsNoClaimExpired(task.Task))
}
