// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	noClaimRecoveryProviderTask      = "assets:prepare"
	noClaimRecoveryProviderPackage   = "assets"
	noClaimRecoveryConsumerTask      = "web:build"
	noClaimRecoveryConsumerPackage   = "web"
	noClaimRecoveryBuildTask         = "app:build"
	noClaimRecoveryBuildPackage      = "app"
	noClaimRecoveryFailureHexDigit   = "e"
	noClaimRecoveryPredecessorCount  = 1
	noClaimRecoveryEventLimit        = 4
	noClaimRecoveryBlockedEventCount = 1
	noClaimRecoveryConsumerIndex     = 1
	noClaimRecoveryFirstEventIndex   = 0
	noClaimRecoveryClaimProposal     = "claim-during-prelude-recovery"
)

func TestDelegatedLocalFailurePreservesTheSignedPreparedBlocker(t *testing.T) {
	ctx := t.Context()
	mailbox, persist, binding, provider := newChoreographyLedgerFixture(t,
		ChoreographyTaskSpec{Task: noClaimRecoveryProviderTask, Package: noClaimRecoveryProviderPackage, Kind: KindPrepare},
		ChoreographyTaskSpec{Task: noClaimRecoveryConsumerTask, Package: noClaimRecoveryConsumerPackage,
			PreparedProviders: []string{noClaimRecoveryProviderPackage}, Predecessors: []string{noClaimRecoveryProviderTask}})
	coordinator := newNoClaimRecoveryCoordinator(t, mailbox, persist)
	before, err := persist.LedgerHead(ctx)
	require.NoError(t, err)
	failure := ChoreographyDelegatedFailure{TaskID: provider.Task, Part: release.PartInputs,
		ErrorSHA256: strings.Repeat(noClaimRecoveryFailureHexDigit, choreographyFailureDigestHexSize),
		Outcome:     release.OutcomePublished}
	require.EqualError(t, coordinator.BlockChoreographyDelegatedFailure(ctx, failure),
		fmt.Sprintf(delegatedFailureOutcomeErrorFormat, failure.Outcome))
	failure.TaskID, failure.Outcome = noClaimRecoveryConsumerTask, release.OutcomeFailed
	require.EqualError(t, coordinator.BlockChoreographyDelegatedFailure(ctx, failure),
		fmt.Sprintf(choreographyNoClaimUnsettledEdgesErrorFormat, noClaimRecoveryConsumerTask, noClaimRecoveryPredecessorCount))
	require.Equal(t, before.OID, remoteChoreographyOID(t, mailbox, persist.opts.Ledger.Branch))

	failure.TaskID = provider.Task
	require.NoError(t, coordinator.BlockChoreographyDelegatedFailure(ctx, failure))
	page, err := persist.ReadEvents(ctx, before, noClaimRecoveryEventLimit)
	require.NoError(t, err)
	require.Len(t, page.Events, noClaimRecoveryBlockedEventCount)
	event := page.Events[noClaimRecoveryFirstEventIndex]
	require.Equal(t, ChoreographyBlocked, event.Kind)
	require.Equal(t, provider.ReservationOID, event.PriorTaskOID)
	require.Equal(t, provider.Package, event.BlockedBy)
	require.Equal(t, string(release.OutcomeFailed), event.PackageOutcome)
	require.Equal(t, event.TaskOID, remoteChoreographyOID(t, mailbox, provider.Branch))
	tip, err := mailbox.mailbox.readChainTip(ctx, provider.Branch, event.TaskOID)
	require.NoError(t, err)
	document, err := mailbox.mailbox.Read(ctx, tip, choreographyFixtureDefaultPackBytes)
	require.NoError(t, err)
	var signed ChoreographyBlockedOutcome
	require.NoError(t, json.Unmarshal(document, &signed))
	require.Equal(t, binding, signed.ChoreographyRunBinding)
	require.Equal(t, &ChoreographyLocalFailureEvidence{Part: failure.Part, ErrorSHA256: failure.ErrorSHA256,
		ReservationOID: provider.ReservationOID}, signed.LocalFailure)

	cold, err := NewGitChoreographyPersist(persist.opts)
	require.NoError(t, err)
	coordinator = newNoClaimRecoveryCoordinator(t, mailbox, cold)
	blocker, proven, err := coordinator.ProveChoreographyNoClaim(ctx, noClaimRecoveryConsumerTask)
	require.NoError(t, err)
	require.True(t, proven)
	require.Equal(t, provider.Package, blocker)
	failure.TaskID = noClaimRecoveryConsumerTask
	require.EqualError(t, coordinator.BlockChoreographyDelegatedFailure(ctx, failure),
		fmt.Sprintf(delegatedFailureBlockerErrorFormat, failure.TaskID, provider.Package, noClaimRecoveryConsumerPackage))
	consumer := persist.opts.Tasks[noClaimRecoveryConsumerIndex]
	require.Equal(t, consumer.ReservationOID, remoteChoreographyOID(t, mailbox, consumer.Branch))
	require.Equal(t, page.Cursor.OID, remoteChoreographyOID(t, mailbox, persist.opts.Ledger.Branch))
}

func TestDelegatedLocalFailureLeavesClaimIntactAfterUnreadableReservation(t *testing.T) {
	ctx := t.Context()
	mailbox, persist, binding, spec := newChoreographyLedgerFixture(t,
		ChoreographyTaskSpec{Task: noClaimRecoveryBuildTask, Package: noClaimRecoveryBuildPackage})
	coordinator := newNoClaimRecoveryCoordinator(t, mailbox, persist)
	before, err := persist.LedgerHead(ctx)
	require.NoError(t, err)
	failure := ChoreographyDelegatedFailure{TaskID: spec.Task, Part: release.PartInputs,
		ErrorSHA256: strings.Repeat(noClaimRecoveryFailureHexDigit, choreographyFailureDigestHexSize),
		Outcome:     release.OutcomeFailed}
	real := mailbox.mailbox.remote
	mailbox.mailbox.remote = &choreographyGitErrorsTransport{transportx: real, failing: choreographyGitErrorsListing,
		calls: make(map[string]int)}
	require.ErrorIs(t, coordinator.BlockChoreographyDelegatedFailure(ctx, failure), choreographyGitErrorsRemoteCause)
	mailbox.mailbox.remote = real
	require.Equal(t, spec.ReservationOID, remoteChoreographyOID(t, mailbox, spec.Branch))
	require.Equal(t, before.OID, remoteChoreographyOID(t, mailbox, persist.opts.Ledger.Branch))

	claiming, err := NewGitChoreographyPersist(persist.opts)
	require.NoError(t, err)
	claimingBroker := newNoClaimRecoveryCoordinator(t, mailbox, claiming).choreographyBroker
	claim := ChoreographyClaimProposal{ChoreographyRunBinding: binding, Task: spec.Task, Branch: spec.Branch,
		Attempt: choreographyNoClaimFirstAttempt, Node: claimingBroker.firstNode, ExpectedOID: spec.ReservationOID,
		InputsDigest: spec.InputsDigest, PickupID: NewChoreographyPickupID(), ProposalID: noClaimRecoveryClaimProposal}
	completeChoreographyFixtureClaim(t, claiming, &claim)
	receipt, err := claimingBroker.AcceptClaim(ctx, claim)
	require.NoError(t, err)
	require.True(t, receipt.Accepted)

	require.EqualError(t, coordinator.BlockChoreographyDelegatedFailure(ctx, failure),
		fmt.Sprintf(choreographyNoClaimAdvancedTaskErrorFormat, spec.Task))
	cold := newNoClaimRecoveryCoordinator(t, mailbox, claiming)
	require.EqualError(t, cold.BlockChoreographyDelegatedFailure(ctx, failure),
		fmt.Sprintf(delegatedFailureInertErrorFormat, spec.Task))
	require.Equal(t, receipt.OID, remoteChoreographyOID(t, mailbox, spec.Branch))
	require.Equal(t, receipt.Cursor.OID, remoteChoreographyOID(t, mailbox, persist.opts.Ledger.Branch))
}

func newNoClaimRecoveryCoordinator(t *testing.T, mailbox *mailboxFixture, persist *GitChoreographyPersist) *Coordinator {
	t.Helper()
	opts := choreographyFixtureBrokerOptions(persist)
	opts.OutcomePolicy = preparedBrokerPolicy{}
	broker, err := RecoverFirstNodeBroker(t.Context(), opts)
	require.NoError(t, err)
	return &Coordinator{Run: persist.opts.Binding.Run, canonicalMailbox: mailbox.mailbox,
		GraphRootOID: persist.opts.GraphRootOID, choreographyInitialized: true,
		choreographyPersist: persist, choreographyBroker: broker}
}
