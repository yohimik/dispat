// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	nativeTicketRecoveryTask                                 = "core:build"
	nativeTicketRecoveryPackage                              = "core"
	nativeTicketRecoveryFollower                             = "core:publish"
	nativeTicketRecoveryNode                                 = "node-a"
	nativeTicketRecoveryNoOutcome     release.PackageOutcome = ""
	nativeTicketRecoveryPageSize                             = 8
	nativeTicketRecoveryExactOneEvent                        = 1
	nativeTicketRecoveryDefaultPack                          = "9"
	nativeTicketRecoveryAlternatePack                        = "0"
	nativeTicketRecoveryCompression                          = "pack.compression"
	nativeTicketRecoveryAckID                                = "native-cancel-ack"
	nativeTicketRecoveryForeignNode                          = "elsewhere"
)

var (
	errNativeTicketResultReplyLost = errors.New("native ticket result reply lost")
	errNativeTicketReceiptRead     = errors.New("native ticket receipt unreadable")
	errNativeTicketDecisionWrite   = errors.New("native ticket decision write refused")
)

type nativeTicketRecoveryPersist struct {
	*GitChoreographyPersist
	resultErr          error
	hasLandedResult    bool
	decisionErr        error
	resultWrites       []ChoreographyResultProposal
	resultReceipt      ChoreographyReceipt
	lookupAfterLanding func(ChoreographyReceipt) (ChoreographyReceipt, bool, error)
}

func (p *nativeTicketRecoveryPersist) PersistResult(ctx context.Context,
	proposal ChoreographyResultProposal, payload *os.File) (ChoreographyReceipt, error) {
	p.resultWrites = append(p.resultWrites, proposal)
	if p.resultErr != nil && !p.hasLandedResult {
		return ChoreographyReceipt{}, p.resultErr
	}
	receipt, err := p.GitChoreographyPersist.PersistResult(ctx, proposal, payload)
	if err != nil {
		return ChoreographyReceipt{}, err
	}
	p.resultReceipt = receipt
	if p.resultErr != nil {
		return ChoreographyReceipt{}, p.resultErr
	}
	return receipt, nil
}

func (p *nativeTicketRecoveryPersist) LookupReceipt(ctx context.Context,
	query ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error) {
	receipt, found, err := p.GitChoreographyPersist.LookupReceipt(ctx, query)
	if err == nil && found && query.Kind == choreographyResultKind && p.lookupAfterLanding != nil {
		return p.lookupAfterLanding(receipt)
	}
	return receipt, found, err
}

func (p *nativeTicketRecoveryPersist) PersistDecision(ctx context.Context, choice ChoreographyDecision) (string, error) {
	if p.decisionErr != nil {
		return "", p.decisionErr
	}
	return p.GitChoreographyPersist.PersistDecision(ctx, choice)
}

type nativeTicketRecoveryFixture struct {
	mailbox     *mailboxFixture
	persist     *nativeTicketRecoveryPersist
	broker      *FirstNodeBroker
	coordinator *Coordinator
	binding     ChoreographyRunBinding
	task        ChoreographyTaskSpec
}

func newNativeTicketRecoveryFixture(t *testing.T) nativeTicketRecoveryFixture {
	t.Helper()
	mailbox, gitPersist, binding, spec := newChoreographyLedgerFixture(t,
		ChoreographyTaskSpec{Task: nativeTicketRecoveryTask, Package: nativeTicketRecoveryPackage,
			ExecutorOwned: true, EligibleNodes: []string{nativeTicketRecoveryNode}},
		ChoreographyTaskSpec{Task: nativeTicketRecoveryFollower, Package: nativeTicketRecoveryPackage,
			Predecessors: []string{nativeTicketRecoveryTask}})
	persist := &nativeTicketRecoveryPersist{GitChoreographyPersist: gitPersist}
	opts := choreographyFixtureBrokerOptions(gitPersist)
	opts.OutcomePolicy, opts.Persist = preparedBrokerPolicy{}, persist
	broker, err := RecoverFirstNodeBroker(t.Context(), opts)
	require.NoError(t, err)
	c := &Coordinator{Run: binding.Run, Generation: binding.Generation, PlanDigest: binding.PlanDigest,
		GraphDigest: binding.GraphDigest, BootstrapOID: gitPersist.opts.BootstrapOID,
		GraphRootOID: gitPersist.opts.GraphRootOID, Local: LocalNode{Name: nativeTicketRecoveryNode},
		CanonicalEndpoint: mailbox.endpoint, canonicalMailbox: mailbox.mailbox,
		choreographyInitialized: true, choreographyPersist: gitPersist, choreographyBroker: broker,
		Limits: TransferLimits{MaxManifestBytes: choreographyFixtureDefaultPackBytes,
			MaxPackBytes: choreographyFixtureDefaultPackBytes}, Log: zerolog.Nop()}
	return nativeTicketRecoveryFixture{mailbox: mailbox, persist: persist,
		broker: broker, coordinator: c, binding: binding, task: spec}
}

func (f nativeTicketRecoveryFixture) begin(t *testing.T) *ChoreographyLocalTicket {
	t.Helper()
	intent := NodeSlotIntent{Run: f.binding.Run, Task: f.task.Task, Attempt: compiledStageFirstAttempt, Weight: f.task.Weight}
	ticket, err := f.coordinator.BeginChoreographyLocalTask(t.Context(), f.task.Task,
		NodeSlotLease{ID: nodeSlotLeaseID(intent), Intent: intent})
	require.NoError(t, err)
	require.NotEmpty(t, ticket.claim)
	require.Equal(t, f.task.Weight, f.broker.nodeUsed[nativeTicketRecoveryNode])
	return ticket
}

func TestFirstLocalTicketReconcilesAResultBeforeRetryingItsDecision(t *testing.T) {
	for _, name := range []string{"decision write refused", "receipt changed", "second receipt read failed"} {
		t.Run(name, func(t *testing.T) {
			f := newNativeTicketRecoveryFixture(t)
			ticket := f.begin(t)
			f.persist.resultErr = errNativeTicketResultReplyLost
			f.persist.hasLandedResult = true
			var want error
			var wantText string
			switch name {
			case "decision write refused":
				f.persist.decisionErr = errNativeTicketDecisionWrite
				want = errNativeTicketDecisionWrite
			case "receipt changed":
				f.persist.lookupAfterLanding = func(receipt ChoreographyReceipt) (ChoreographyReceipt, bool, error) {
					f.persist.lookupAfterLanding = nil
					receipt.OID = ticket.claim
					return receipt, true, nil
				}
				wantText = choreographyLocalReceiptChangedErrorText
			case "second receipt read failed":
				lookups := 0
				f.persist.lookupAfterLanding = func(receipt ChoreographyReceipt) (ChoreographyReceipt, bool, error) {
					lookups++
					if lookups == nativeTicketRecoveryExactOneEvent {
						return receipt, true, nil
					}
					return ChoreographyReceipt{}, false, errNativeTicketReceiptRead
				}
				want = errNativeTicketReceiptRead
			}

			err := ticket.Finish(t.Context(), true, nativeTicketRecoveryNoOutcome)
			if want != nil {
				require.ErrorIs(t, err, want)
			} else {
				require.EqualError(t, err, wantText)
			}
			receipt := f.persist.resultReceipt
			require.True(t, receipt.Accepted)
			require.False(t, f.broker.tasks[f.task.Task].terminal)
			require.Equal(t, f.task.Weight, f.broker.nodeUsed[nativeTicketRecoveryNode])
			require.Positive(t, f.broker.tasks[nativeTicketRecoveryFollower].remaining)
			head, err := f.persist.LedgerHead(t.Context())
			require.NoError(t, err)
			require.Equal(t, receipt.Cursor, head)
			require.Equal(t, receipt.OID, remoteChoreographyOID(t, f.mailbox, f.task.Branch))

			require.EqualError(t, ticket.Finish(t.Context(), false, release.OutcomeFailed),
				choreographyLocalSettlementChangedErrorText)
			f.persist.resultErr, f.persist.decisionErr, f.persist.lookupAfterLanding = nil, nil, nil
			require.NoError(t, ticket.Finish(t.Context(), true, nativeTicketRecoveryNoOutcome))
			require.NoError(t, ticket.Finish(t.Context(), true, nativeTicketRecoveryNoOutcome))
			require.Len(t, f.persist.resultWrites, nativeTicketRecoveryExactOneEvent,
				"reconciliation never republishes an accepted result")
			require.Zero(t, f.broker.nodeUsed[nativeTicketRecoveryNode])
			require.Zero(t, f.broker.tasks[nativeTicketRecoveryFollower].remaining)
			page, err := f.persist.ReadEvents(t.Context(), receipt.Cursor, nativeTicketRecoveryPageSize)
			require.NoError(t, err)
			terminal := requireNativeRecoverySingleEvent(t, page)
			require.Equal(t, ChoreographyTerminal, terminal.Kind)
			require.Equal(t, receipt.OID, terminal.ResultReceiptOID)
			require.True(t, terminal.Succeeded)
			require.Equal(t, terminal.TaskOID, remoteChoreographyOID(t, f.mailbox, f.task.Branch))
		})
	}
}

func TestFirstLocalTicketRefusesAChangedPackAfterUnknownSubmission(t *testing.T) {
	f := newNativeTicketRecoveryFixture(t)
	ticket := f.begin(t)
	runGitIn(t, f.mailbox.git.Dir, "config", nativeTicketRecoveryCompression, nativeTicketRecoveryDefaultPack)
	limits := f.coordinator.Limits
	f.coordinator.Limits.MaxPackBytes = 0
	require.EqualError(t, ticket.Finish(t.Context(), true, nativeTicketRecoveryNoOutcome),
		choreographyLocalPackBoundMissingErrorText)
	require.Empty(t, f.persist.resultWrites)
	resultOID := ticket.resultOID
	require.NotEmpty(t, resultOID)

	f.coordinator.Limits = limits
	f.persist.resultErr = errNativeTicketResultReplyLost
	require.ErrorIs(t, ticket.Finish(t.Context(), true, nativeTicketRecoveryNoOutcome), errNativeTicketResultReplyLost)
	require.Len(t, f.persist.resultWrites, nativeTicketRecoveryExactOneEvent)
	pinned := f.persist.resultWrites[0]
	require.Equal(t, resultOID, pinned.ResultDigest)
	runGitIn(t, f.mailbox.git.Dir, "config", nativeTicketRecoveryCompression, nativeTicketRecoveryAlternatePack)
	err := ticket.Finish(t.Context(), true, nativeTicketRecoveryNoOutcome)
	require.EqualError(t, err, choreographyLocalUncertainPackChangedErrorText)
	require.Equal(t, pinned, ticket.prepared)
	require.Len(t, f.persist.resultWrites, nativeTicketRecoveryExactOneEvent)
	require.Equal(t, ticket.claim, remoteChoreographyOID(t, f.mailbox, f.task.Branch))
	require.Equal(t, f.task.Weight, f.broker.nodeUsed[nativeTicketRecoveryNode])

	runGitIn(t, f.mailbox.git.Dir, "config", nativeTicketRecoveryCompression, nativeTicketRecoveryDefaultPack)
	f.persist.resultErr = nil
	require.NoError(t, ticket.Finish(t.Context(), true, nativeTicketRecoveryNoOutcome))
	require.Equal(t, []ChoreographyResultProposal{pinned, pinned}, f.persist.resultWrites)
	require.Zero(t, f.broker.nodeUsed[nativeTicketRecoveryNode])
}

func TestFirstLocalCancellationAckCannotCertifySuccessfulNativeEffect(t *testing.T) {
	f := newNativeTicketRecoveryFixture(t)
	locator, err := f.coordinator.NativeNodeSlotLocator(t.Context(), f.task.Task)
	require.NoError(t, err)
	ticket := f.begin(t)
	cancelOID, err := f.broker.CancelClaim(t.Context(), ChoreographyCancellation{
		ChoreographyRunBinding: f.binding, Task: f.task.Task, Branch: f.task.Branch,
		Node: nativeTicketRecoveryNode, Attempt: ticket.attempt, AssignmentOID: ticket.assignment, ClaimOID: ticket.claim})
	require.NoError(t, err)
	ack, err := f.broker.AcceptAck(t.Context(), ChoreographyAckProposal{
		ChoreographyRunBinding: f.binding, Task: f.task.Task, Branch: f.task.Branch,
		Node: nativeTicketRecoveryNode, Attempt: ticket.attempt, AssignmentOID: ticket.assignment, CancelOID: cancelOID,
		ProposalID: nativeTicketRecoveryAckID, Phase: PhaseAuthorizationWait})
	require.NoError(t, err)
	require.True(t, ack.Accepted)
	decision := ChoreographyDecision{ChoreographyRunBinding: f.binding, Task: f.task.Task, Branch: f.task.Branch,
		Node: nativeTicketRecoveryNode, Attempt: ticket.attempt, ResultOID: ack.OID, Succeeded: true}
	require.EqualError(t, f.broker.DecideAttempt(t.Context(), decision), choreographyGitSuccessfulDecisionHasNoResultOutputError)
	require.Equal(t, f.task.Weight, f.broker.nodeUsed[nativeTicketRecoveryNode])
	require.Equal(t, ack.OID, remoteChoreographyOID(t, f.mailbox, f.task.Branch))

	decision.Succeeded = false
	require.NoError(t, f.broker.DecideAttempt(t.Context(), decision))
	require.Zero(t, f.broker.nodeUsed[nativeTicketRecoveryNode])
	cold := f.mailbox.second(t)
	feed, err := OpenRetainedChoreographyFeed(t.Context(), RetainedChoreographyFeedOptions{
		Mailbox: cold.mailbox, Binding: f.binding, BootstrapOID: locator.BootstrapOID,
		MaxDocumentBytes: choreographyFixtureDefaultPackBytes, MaxTagBytes: choreographyFixtureDefaultPackBytes})
	require.NoError(t, err)
	page, err := feed.ReadEvents(t.Context(), ack.Cursor, nativeTicketRecoveryPageSize)
	require.NoError(t, err)
	terminal := requireNativeRecoverySingleEvent(t, page)
	require.Equal(t, ChoreographyTerminal, terminal.Kind)
	require.Equal(t, ack.OID, terminal.ResultReceiptOID)
	require.False(t, terminal.Succeeded)
	require.NoError(t, feed.VerifyNativeTaskFinality(t.Context(), f.task.Task, locator, terminal))

	wrongNode := locator
	wrongNode.Node = nativeTicketRecoveryForeignNode
	wrongRoot := locator
	wrongRoot.ReservationOID = ticket.claim
	wrongKind := locator
	wrongKind.Kind = KindRun
	for _, wrong := range []NodeSlotNativeRecoveryLocator{wrongNode, wrongRoot, wrongKind} {
		var rejected *Rejection
		require.ErrorAs(t, feed.VerifyNativeTaskFinality(t.Context(), f.task.Task, wrong, terminal), &rejected)
		require.Equal(t, ReasonChain, rejected.Reason)
	}
}

func TestFirstLocalTicketWaitsForItsOwnLeaseAndSignedClaimContext(t *testing.T) {
	f := newNativeTicketRecoveryFixture(t)
	head, err := f.persist.LedgerHead(t.Context())
	require.NoError(t, err)
	intent := NodeSlotIntent{Run: f.binding.Run, Task: f.task.Task, Attempt: compiledStageFirstAttempt, Weight: f.task.Weight}
	other := intent
	other.Task = nativeTicketRecoveryFollower
	foreignLease := NodeSlotLease{ID: nodeSlotLeaseID(other), Intent: other}
	localLease := NodeSlotLease{ID: nodeSlotLeaseID(intent), Intent: intent}
	ticket, err := f.coordinator.BeginChoreographyLocalTask(t.Context(), f.task.Task, foreignLease)
	require.Nil(t, ticket)
	require.ErrorContains(t, err, localClaimMissingLeaseError)

	resolve := f.broker.resolveBindings
	f.broker.resolveBindings = nil
	ticket, err = f.coordinator.BeginChoreographyLocalTask(t.Context(), f.task.Task, localLease)
	require.Nil(t, ticket)
	require.ErrorContains(t, err, localClaimMissingResolverError)
	f.broker.resolveBindings = resolve

	fault := choreographyGitErrorsInstall(t, f.persist.GitChoreographyPersist,
		choreographyGitErrorsListing, choreographyGitErrorsNoEarlyCalls)
	ticket, err = f.coordinator.BeginChoreographyLocalTask(t.Context(), f.task.Task, localLease)
	require.Nil(t, ticket)
	require.ErrorIs(t, err, choreographyGitErrorsRemoteCause)
	f.mailbox.mailbox.remote = fault.transportx

	require.Zero(t, f.broker.nodeUsed[nativeTicketRecoveryNode])
	require.Equal(t, f.task.ReservationOID, remoteChoreographyOID(t, f.mailbox, f.task.Branch))
	checked, err := f.persist.LedgerHead(t.Context())
	require.NoError(t, err)
	require.Equal(t, head, checked)

	ticket = f.begin(t)
	duplicate, err := f.coordinator.BeginChoreographyLocalTask(t.Context(), f.task.Task, localLease)
	require.Nil(t, duplicate)
	require.EqualError(t, err, choreographyLocalTaskNotReadyErrorText)
	require.Equal(t, f.task.Weight, f.broker.nodeUsed[nativeTicketRecoveryNode])
	require.Equal(t, ticket.claim, remoteChoreographyOID(t, f.mailbox, f.task.Branch))
	require.NoError(t, ticket.Finish(t.Context(), true, nativeTicketRecoveryNoOutcome))
}

func requireNativeRecoverySingleEvent(t *testing.T, page ChoreographyEventPage) ChoreographyEvent {
	t.Helper()
	require.Len(t, page.Events, nativeTicketRecoveryExactOneEvent)
	require.False(t, page.More)
	return page.Events[0]
}
