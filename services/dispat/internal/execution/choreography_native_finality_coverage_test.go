// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	nativeFinalityTestNode         = "node-a"
	nativeFinalityTestDocumentSize = 1 << 20
)

func coldNativeFinalityFeed(t *testing.T, fixture *mailboxFixture, opts GitChoreographyOptions) *RetainedChoreographyFeed {
	t.Helper()
	opts.Mailbox = fixture.second(t).mailbox
	reader, err := NewGitChoreographyPersist(opts)
	require.NoError(t, err)
	return &RetainedChoreographyFeed{reader: reader, maxDocumentBytes: nativeFinalityTestDocumentSize}
}

func TestRetainedNativeBlockedProofChecksOfferedAssignmentAndLedger(t *testing.T) {
	const (
		taskName          = "build"
		packageName       = "api"
		providerName      = "provider"
		otherProvider     = "different-provider"
		otherNode         = "another-node"
		skippedOutcome    = "skipped"
		issuedAt          = "2026-01-01T00:00:00Z"
		offerIdentity     = "retained-unclaimed-offer"
		undersizedLimit   = 1
		blockedEventCount = 1
	)
	fixture, persist, binding, spec := newChoreographyLedgerFixture(t,
		ChoreographyTaskSpec{Task: taskName, Package: packageName})
	locator := NodeSlotNativeRecoveryLocator{Binding: binding, CanonicalEndpoint: fixture.endpoint,
		BootstrapOID: persist.opts.BootstrapOID, LedgerRootOID: persist.opts.Ledger.OID,
		TaskBranch: spec.Branch, ReservationOID: spec.ReservationOID, Kind: spec.Kind, Node: nativeFinalityTestNode}
	assignment := &Assignment{Header: Header{Protocol: ChoreographyProtocolVersion,
		Kind: spec.Kind, Run: binding.Run, PlanDigest: binding.PlanDigest, Task: spec.Task,
		Attempt: choreographyGitFirstAttempt, Generation: binding.Generation, Node: locator.Node,
		Branch: spec.Branch, IssuedAt: issuedAt}, BootstrapOID: locator.BootstrapOID,
		GraphRootOID: persist.opts.GraphRootOID, GraphDigest: binding.GraphDigest, Weight: spec.Weight}
	offerOID, err := fixture.mailbox.PrepareAssignmentOnReservation(t.Context(), assignment, spec.ReservationOID)
	require.NoError(t, err)
	// Retain the explicit unclaimed offer event understood by cold readers.
	require.NoError(t, persist.persistAtomic(t.Context(), choreographyLedgerMutation{
		Identity: offerIdentity, TaskBranch: spec.Branch, OldTaskOID: spec.ReservationOID, NewTaskOID: offerOID,
		Event: ChoreographyEvent{Kind: ChoreographyAssignmentOffered, Task: spec.Task,
			Attempt: choreographyGitFirstAttempt, Node: locator.Node, TaskOID: offerOID,
			PriorTaskOID: spec.ReservationOID, GraphRootOID: persist.opts.GraphRootOID},
	}))
	offerCursor, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)
	_, err = persist.PersistBlocked(t.Context(), ChoreographyBlockedOutcome{ChoreographyRunBinding: binding,
		Task: spec.Task, Attempt: choreographyGitFirstAttempt, ExpectedOID: offerOID,
		Package: packageName, BlockedBy: providerName, PackageOutcome: skippedOutcome})
	require.NoError(t, err)
	page, err := persist.ReadEvents(t.Context(), offerCursor, blockedEventCount)
	require.NoError(t, err)
	require.Len(t, page.Events, blockedEventCount)
	event := page.Events[0]

	feed := coldNativeFinalityFeed(t, fixture, persist.opts)
	require.NoError(t, feed.VerifyNativeTaskFinality(t.Context(), spec.Task, locator, event),
		"a signed block of an unclaimed offer still proves the original reservation")

	t.Run("position after the signed ledger", func(t *testing.T) {
		other := event
		other.Sequence += blockedEventCount
		require.EqualError(t, feed.VerifyNativeTaskFinality(t.Context(), spec.Task, locator, other),
			choreographyNativeLedgerMismatchErrorMessage)
	})
	t.Run("altered provider at the exact position", func(t *testing.T) {
		other := event
		other.BlockedBy = otherProvider
		require.EqualError(t, feed.VerifyNativeTaskFinality(t.Context(), spec.Task, locator, other),
			choreographyNativeLedgerMismatchErrorMessage)
	})
	t.Run("offer from another reservation", func(t *testing.T) {
		other := locator
		other.ReservationOID = locator.BootstrapOID
		err := feed.VerifyNativeTaskFinality(t.Context(), spec.Task, other, event)
		require.Equal(t, ReasonChain, RejectionReason(err), "%v", err)
	})
	t.Run("offer for another node", func(t *testing.T) {
		other := locator
		other.Node = otherNode
		err := feed.VerifyNativeTaskFinality(t.Context(), spec.Task, other, event)
		require.Equal(t, ReasonChain, RejectionReason(err), "%v", err)
	})
	t.Run("blocked document exceeds retained read limit", func(t *testing.T) {
		smallFeed := *feed
		smallFeed.maxDocumentBytes = undersizedLimit
		err := smallFeed.VerifyNativeTaskFinality(t.Context(), spec.Task, locator, event)
		require.Equal(t, ReasonOversize, RejectionReason(err), "%v", err)
	})
}

func TestRetainedNativeAckFinalityChecksReservationAndAssignmentKind(t *testing.T) {
	const (
		claimID        = "native-finality-claim"
		ackID          = "native-finality-ack"
		terminalEvents = 1
	)
	fixture, persist, broker, binding, spec, offered := newCompiledCancellationFixture(t)
	claim := ChoreographyClaimProposal{ChoreographyRunBinding: binding, Task: spec.Task,
		Attempt: choreographyGitFirstAttempt, Node: nativeFinalityTestNode, Branch: spec.Branch,
		ExpectedOID: offered.AssignmentOID, InputsDigest: spec.InputsDigest,
		PickupID: NewChoreographyPickupID(), ProposalID: claimID}
	completeChoreographyFixtureClaim(t, persist, &claim)
	accepted, err := broker.AcceptClaim(t.Context(), claim)
	require.NoError(t, err)
	_, err = broker.StopClaims(t.Context())
	require.NoError(t, err)
	cancelOID, err := broker.CancelClaim(t.Context(), ChoreographyCancellation{
		ChoreographyRunBinding: binding, Task: spec.Task, Branch: spec.Branch, Attempt: claim.Attempt,
		Node: claim.Node, AssignmentOID: accepted.AssignmentOID, ClaimOID: accepted.OID})
	require.NoError(t, err)
	ack, err := broker.AcceptAck(t.Context(), ChoreographyAckProposal{
		ChoreographyRunBinding: binding, Task: spec.Task, Branch: spec.Branch, Attempt: claim.Attempt,
		Node: claim.Node, AssignmentOID: accepted.AssignmentOID, CancelOID: cancelOID,
		ProposalID: ackID, Phase: PhaseAuthorizationWait})
	require.NoError(t, err)
	require.NoError(t, broker.DecideAttempt(t.Context(), ChoreographyDecision{
		ChoreographyRunBinding: binding, Task: spec.Task, Branch: spec.Branch,
		Attempt: claim.Attempt, Node: claim.Node, ResultOID: ack.OID}))
	page, err := persist.ReadEvents(t.Context(), ack.Cursor, terminalEvents)
	require.NoError(t, err)
	require.Len(t, page.Events, terminalEvents)
	event := page.Events[0]
	require.Equal(t, ChoreographyTerminal, event.Kind)
	require.Equal(t, ack.OID, event.ResultReceiptOID)

	locator := NodeSlotNativeRecoveryLocator{Binding: binding, CanonicalEndpoint: fixture.endpoint,
		BootstrapOID: persist.opts.BootstrapOID, LedgerRootOID: persist.opts.Ledger.OID,
		TaskBranch: spec.Branch, ReservationOID: spec.ReservationOID, Kind: spec.Kind, Node: claim.Node}
	feed := coldNativeFinalityFeed(t, fixture, persist.opts)
	require.NoError(t, feed.VerifyNativeTaskFinality(t.Context(), spec.Task, locator, event))

	t.Run("locator names another reservation", func(t *testing.T) {
		other := locator
		other.ReservationOID = locator.BootstrapOID
		err := feed.VerifyNativeTaskFinality(t.Context(), spec.Task, other, event)
		require.Equal(t, ReasonChain, RejectionReason(err), "%v", err)
	})
	t.Run("locator names another kind", func(t *testing.T) {
		other := locator
		other.Kind = KindPublish
		err := feed.VerifyNativeTaskFinality(t.Context(), spec.Task, other, event)
		require.Equal(t, ReasonChain, RejectionReason(err), "%v", err)
	})
}
