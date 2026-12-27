// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	repeatedSettlementTask       = "core:build"
	repeatedSettlementPackage    = "core"
	repeatedSettlementConsumer   = "consumer:build"
	repeatedSettlementFailed     = "failed"
	repeatedSettlementOldExpiry  = "2000-01-01T00:00:00Z"
	repeatedSettlementFirstClaim = "first-settlement-claim"
	repeatedSettlementLaterClaim = "later-settlement-claim"
)

type repeatedSettlementFixture struct {
	mailbox *mailboxFixture
	persist *GitChoreographyPersist
	opts    FirstNodeBrokerOptions
	broker  *FirstNodeBroker
	spec    ChoreographyTaskSpec
}

func repeatedSettlementInert(t *testing.T, policy ChoreographyOutcomePolicyx) repeatedSettlementFixture {
	t.Helper()
	mailbox, persist, _, spec := newChoreographyLedgerFixture(t,
		ChoreographyTaskSpec{Task: repeatedSettlementTask, Package: repeatedSettlementPackage},
		ChoreographyTaskSpec{Task: repeatedSettlementConsumer, Predecessors: []string{repeatedSettlementTask}})
	opts := choreographyFixtureBrokerOptions(persist)
	opts.OutcomePolicy = policy
	broker, err := RecoverFirstNodeBroker(t.Context(), opts)
	require.NoError(t, err)
	_, err = broker.StopClaims(t.Context())
	require.NoError(t, err)
	require.NoError(t, broker.CancelInertTask(t.Context(), spec.Task))
	return repeatedSettlementFixture{mailbox: mailbox, persist: persist, opts: opts, broker: broker, spec: spec}
}

func TestChoreographySettlementRetriesTheLandedInertOutcome(t *testing.T) {
	policy := &brokerErrorsPolicy{}
	fixture := repeatedSettlementInert(t, policy)
	ctx := t.Context()
	before, err := fixture.persist.LedgerHead(ctx)
	require.NoError(t, err)
	policy.applyErr = brokerErrorsCause

	require.ErrorIs(t, fixture.broker.SettleInertCancellation(ctx, fixture.spec.Task, repeatedSettlementFailed), brokerErrorsCause)
	landed, err := fixture.persist.LedgerHead(ctx)
	require.NoError(t, err)
	require.Equal(t, before.Sequence+1, landed.Sequence)
	require.True(t, fixture.broker.IsInertCancelled(fixture.spec.Task))
	require.Equal(t, 1, fixture.broker.tasks[repeatedSettlementConsumer].remaining)

	policy.applyErr = nil
	assert.NoError(t, fixture.broker.SettleInertCancellation(ctx, fixture.spec.Task, repeatedSettlementFailed))
	assert.False(t, fixture.broker.IsInertCancelled(fixture.spec.Task))
	assert.Equal(t, repeatedSettlementFailed, fixture.broker.packageState[fixture.spec.Package])
	assert.Zero(t, fixture.broker.tasks[repeatedSettlementConsumer].remaining)
	after, err := fixture.persist.LedgerHead(ctx)
	require.NoError(t, err)
	require.Equal(t, landed, after, "the repair reuses the signed settlement")
}

type repeatedSettlementCostTransport struct {
	*listingCountingTransport
	pushes int
}

func (r *repeatedSettlementCostTransport) PushAtomicAdvances(ctx context.Context, endpoint string, refs []gitx.BranchAdvance) error {
	r.pushes++
	return r.transportx.PushAtomicAdvances(ctx, endpoint, refs)
}

func measureRepeatedSettlementCost(t *testing.T, persist *GitChoreographyPersist, settle func() error) {
	t.Helper()
	before, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)
	mailbox := persist.opts.Mailbox
	oldRemote := mailbox.remote
	requests := &repeatedSettlementCostTransport{listingCountingTransport: &listingCountingTransport{transportx: oldRemote}}
	mailbox.remote = requests
	gitBefore := gitx.GitInvocations()
	err = settle()
	gitCalls := gitx.GitInvocations() - gitBefore
	mailbox.remote = oldRemote
	require.NoError(t, err)
	after, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)
	require.Equal(t, 1, requests.pushes)
	require.Greater(t, after.Sequence, before.Sequence)
	t.Logf("healthy settlement: %d Git commands, %d remote listings, %d pushes, %d signed ledger events",
		gitCalls, requests.listings, requests.pushes, after.Sequence-before.Sequence)
}

func TestChoreographySettlementHealthyCost(t *testing.T) {
	t.Run("inert", func(t *testing.T) {
		fixture := repeatedSettlementInert(t, preparedBrokerPolicy{})
		measureRepeatedSettlementCost(t, fixture.persist, func() error {
			return fixture.broker.SettleInertCancellation(t.Context(), fixture.spec.Task, repeatedSettlementFailed)
		})
	})
	t.Run("no claim", func(t *testing.T) {
		fixture := repeatedSettlementNoClaimPending(t, preparedBrokerPolicy{})
		measureRepeatedSettlementCost(t, fixture.persist, func() error {
			return fixture.broker.SettleNoClaimFailure(t.Context(), fixture.spec.Task, repeatedSettlementFailed)
		})
	})
	t.Run("package and frame", func(t *testing.T) {
		fixture := newSettlementTransactionFixture(t)
		fixture.stopPreparation()
		measureRepeatedSettlementCost(t, fixture.persist, func() error { return fixture.settle(t) })
	})
	t.Run("pickup", func(t *testing.T) {
		repeatedSettlementPickupHistory(t, func(fixture repeatedSettlementFixture, settle func() error) {
			measureRepeatedSettlementCost(t, fixture.persist, settle)
		})
	})
}

func repeatedSettlementNoClaimPending(t *testing.T, policy ChoreographyOutcomePolicyx) repeatedSettlementFixture {
	t.Helper()
	mailbox, persist, binding, spec := newChoreographyLedgerFixture(t,
		ChoreographyTaskSpec{Task: repeatedSettlementTask, Package: repeatedSettlementPackage, Placement: PlacementWorker},
		ChoreographyTaskSpec{Task: repeatedSettlementConsumer, Predecessors: []string{repeatedSettlementTask}})
	policyDigest, err := digestChoreographyAdmissionPolicy(persist.opts.JoinPolicy)
	require.NoError(t, err)
	// Seed the exact signed no-claim decision directly so the test can
	// exercise the package settlement independently of the admission timer.
	_, err = persist.PersistNoClaim(t.Context(), ChoreographyNoClaimOutcome{
		ChoreographyRunBinding: binding, GraphRootOID: persist.opts.GraphRootOID,
		Task: spec.Task, Attempt: 1, Branch: spec.Branch, ExpectedOID: spec.ReservationOID,
		Package: spec.Package, MissingPlacement: string(spec.Placement),
		AdmissionDeadlineUTC: persist.admissionDeadlineUTC, AdmissionPolicyDigest: policyDigest})
	require.NoError(t, err)
	opts := choreographyFixtureBrokerOptions(persist)
	opts.OutcomePolicy = policy
	broker, err := RecoverFirstNodeBroker(t.Context(), opts)
	require.NoError(t, err)
	return repeatedSettlementFixture{mailbox: mailbox, persist: persist, opts: opts, broker: broker, spec: spec}
}

func repeatedSettlementNoClaim(t *testing.T) repeatedSettlementFixture {
	t.Helper()
	fixture := repeatedSettlementNoClaimPending(t, preparedBrokerPolicy{})
	require.NoError(t, fixture.broker.SettleNoClaimFailure(t.Context(), fixture.spec.Task, repeatedSettlementFailed))
	return fixture
}

func repeatedSettlementPackageHistory(t *testing.T) repeatedSettlementFixture {
	t.Helper()
	fixture := newSettlementTransactionFixture(t)
	fixture.stopPreparation()
	require.NoError(t, fixture.settle(t))
	return repeatedSettlementFixture{mailbox: fixture.fixture, persist: fixture.persist,
		opts: fixture.opts, broker: fixture.broker, spec: fixture.build}
}

func repeatedSettlementPickup(t *testing.T) repeatedSettlementFixture {
	t.Helper()
	return repeatedSettlementPickupHistory(t, nil)
}

func repeatedSettlementPickupHistory(t *testing.T, apply func(repeatedSettlementFixture, func() error)) repeatedSettlementFixture {
	t.Helper()
	ctx := t.Context()
	mailbox, persist, binding, spec := newChoreographyLedgerFixtureWithSettings(t,
		choreographyLedgerFixtureSettings{AuthorityID: "0123456789abcdef0123456789abcdef",
			AdmissionSeconds: choreographyTestAdmissionSeconds, RetryAfterUncertainAttempt: true,
			Capacity: choreographyContactTestCapacity, DeadlineSeconds: choreographyContactTestDeadlineSeconds})
	opts := choreographyContactBrokerOptions(persist, spec)
	broker, err := RecoverFirstNodeBroker(ctx, opts)
	require.NoError(t, err)
	proposal := ChoreographyClaimProposal{ChoreographyRunBinding: binding, Task: spec.Task,
		Attempt: 1, Node: opts.FirstNode, Branch: spec.Branch, ExpectedOID: spec.ReservationOID,
		InputsDigest: spec.InputsDigest, PickupID: NewChoreographyPickupID(), ProposalID: repeatedSettlementFirstClaim}
	completeChoreographyFixtureClaim(t, persist, &proposal)
	claim, err := broker.AcceptClaim(ctx, proposal)
	require.NoError(t, err)
	cancel, err := persist.PersistCancel(ctx, ChoreographyCancellation{ChoreographyRunBinding: binding,
		Task: spec.Task, Branch: spec.Branch, Attempt: proposal.Attempt, Node: proposal.Node,
		ClaimOID: claim.OID, AssignmentOID: claim.AssignmentOID, CancelReplyDeadlineUTC: repeatedSettlementOldExpiry})
	require.NoError(t, err)
	broker, err = RecoverFirstNodeBroker(ctx, opts)
	require.NoError(t, err)
	require.NoError(t, broker.MarkPickupContactLost(ctx, spec.Task, proposal.PickupID))
	later := proposal
	later.Attempt = broker.tasks[spec.Task].attempt
	later.ExpectedOID = cancel.OID
	later.PickupID = NewChoreographyPickupID()
	later.ProposalID = repeatedSettlementLaterClaim
	completeChoreographyFixtureClaim(t, persist, &later)
	laterClaim, err := broker.AcceptClaim(ctx, later)
	require.NoError(t, err)
	ack, err := broker.AcceptAck(ctx, ChoreographyAckProposal{ChoreographyRunBinding: binding,
		Task: spec.Task, Branch: spec.Branch, Attempt: proposal.Attempt, Node: proposal.Node,
		AssignmentOID: claim.AssignmentOID, CancelOID: cancel.OID, ProposalID: choreographyContactTestOldAck,
		Phase: PhaseAuthorizationWait})
	require.NoError(t, err)
	decision := ChoreographyDecision{ChoreographyRunBinding: binding,
		Task: spec.Task, Branch: spec.Branch, Attempt: proposal.Attempt, Node: proposal.Node, ResultOID: ack.OID}
	fixture := repeatedSettlementFixture{mailbox: mailbox, persist: persist, opts: opts, broker: broker, spec: spec}
	settle := func() error { return broker.DecideAttempt(ctx, decision) }
	if apply != nil {
		apply(fixture, settle)
	} else {
		require.NoError(t, settle())
	}
	_, err = broker.CancelClaim(ctx, ChoreographyCancellation{ChoreographyRunBinding: binding,
		Task: spec.Task, Branch: spec.Branch, Attempt: later.Attempt, Node: later.Node,
		ClaimOID: laterClaim.OID, AssignmentOID: laterClaim.AssignmentOID})
	require.NoError(t, err)
	return fixture
}

func repeatedSettlementAppend(t *testing.T, fixture repeatedSettlementFixture, prior ChoreographyEventCursor,
	event ChoreographyEvent) ChoreographyEventCursor {
	t.Helper()
	event.LedgerOID = ""
	event.Sequence = prior.Sequence + 1
	ctx := t.Context()
	oid, err := fixture.persist.commitLedgerEvent(ctx,
		choreographyLedgerMutation{Event: event, NewTaskOID: event.TaskOID}, prior.OID)
	require.NoError(t, err)
	require.NoError(t, fixture.mailbox.git.PushAdvance(ctx, fixture.mailbox.endpoint,
		oid, fixture.persist.opts.Ledger.Branch, prior.OID))
	return ChoreographyEventCursor{OID: oid, Sequence: event.Sequence}
}

func TestChoreographySettlementHistoricalRepeatsPreserveSignedReplay(t *testing.T) {
	rows := []struct {
		kind  ChoreographyEventKind
		setup func(*testing.T) repeatedSettlementFixture
	}{
		{kind: ChoreographyInertCancelSettled, setup: func(t *testing.T) repeatedSettlementFixture {
			fixture := repeatedSettlementInert(t, preparedBrokerPolicy{})
			require.NoError(t, fixture.broker.SettleInertCancellation(t.Context(), fixture.spec.Task, repeatedSettlementFailed))
			return fixture
		}},
		{kind: ChoreographyNoClaimPackageSettled, setup: repeatedSettlementNoClaim},
		{kind: ChoreographyTaskPackageSettled, setup: repeatedSettlementPackageHistory},
		{kind: ChoreographyPickupSettled, setup: repeatedSettlementPickup},
	}
	for _, row := range rows {
		for _, differs := range []bool{false, true} {
			name := string(row.kind) + " identical"
			if differs {
				name = string(row.kind) + " conflicting"
			}
			t.Run(name, func(t *testing.T) {
				fixture := row.setup(t)
				ctx := t.Context()
				before, err := fixture.persist.ReadEvents(ctx, ChoreographyEventCursor{}, choreographyLedgerPageMaxEvents)
				require.NoError(t, err)
				var settlement ChoreographyEvent
				for _, event := range before.Events {
					if event.Kind == row.kind {
						settlement = event
					}
				}
				require.Equal(t, row.kind, settlement.Kind)
				if differs {
					settlement.Succeeded = !settlement.Succeeded
				}
				repeated := repeatedSettlementAppend(t, fixture, before.Head, settlement)
				if differs {
					repeatedSettlementAppend(t, fixture, repeated, ChoreographyEvent{Kind: ChoreographyRunSealed,
						Task: choreographyRunTaskID, TaskOID: fixture.persist.opts.BootstrapOID, Aborted: true})
				}

				peer, err := NewGitChoreographyPersist(fixture.persist.opts)
				require.NoError(t, err)
				page, feedErr := peer.ReadEvents(ctx, before.Head, choreographyLedgerPageMaxEvents)
				coldPersist, err := NewGitChoreographyPersist(fixture.persist.opts)
				require.NoError(t, err)
				opts := fixture.opts
				opts.Persist = coldPersist
				cold, recoverErr := RecoverFirstNodeBroker(ctx, opts)
				tips, tipErr := fixture.mailbox.mailbox.readChoreographyTaskLedgerTips(ctx, choreographyTaskLedgerProjection{
					Binding: fixture.opts.Binding, BootstrapOID: peer.opts.BootstrapOID,
					GraphRootOID: fixture.opts.GraphRootOID, Tasks: fixture.opts.Tasks})
				if differs {
					assert.Equal(t, CategoryIntegrity, DiagnosticCategory(feedErr), "peer identifies conflicting settlement")
					assert.Equal(t, CategoryIntegrity, DiagnosticCategory(recoverErr), "restart identifies conflicting settlement")
					assert.Equal(t, CategoryIntegrity, DiagnosticCategory(tipErr), "task projection identifies conflicting settlement")
					require.Nil(t, cold)
					require.Equal(t, before.Head.OID, peer.ledgerTip)
					require.False(t, peer.sealed, "the later seal is outside the verified prefix")
					_, writeErr := fixture.persist.StopClaims(ctx)
					require.ErrorIs(t, writeErr, errChoreographyAtomicUnresolved)
					require.Equal(t, CategoryIntegrity, DiagnosticCategory(writeErr))
					require.Equal(t, before.Head.OID, fixture.persist.ledgerTip)
					return
				}

				assert.NoError(t, feedErr)
				assert.NoError(t, recoverErr)
				assert.NoError(t, tipErr)
				assert.Equal(t, remoteChoreographyOID(t, fixture.mailbox, fixture.spec.Branch), tips[fixture.spec.Task])
				require.Equal(t, repeated, page.Cursor, "the physical cursor advances over a repeat")
				require.Len(t, page.Events, 1)
				logical, err := peer.TaskEventsThrough(ctx, fixture.spec.Task, before.Head, page.Cursor)
				require.NoError(t, err)
				require.Empty(t, logical, "the task index exposes no second logical settlement")
				require.NotNil(t, cold)
				if row.kind == ChoreographyPickupSettled {
					require.Equal(t, fixture.spec.Weight, cold.used[fixture.spec.Budget], "the later pickup still holds its own charge")
				} else {
					require.Zero(t, cold.tasks[repeatedSettlementConsumer].remaining, "the one edge discharged exactly once")
				}
			})
		}
	}
}

type repeatedSettlementOutcomeCounter struct {
	preparedBrokerPolicy
	applied int
}

func (p *repeatedSettlementOutcomeCounter) ApplyOutcome(string, string) error {
	p.applied++
	return nil
}

func TestChoreographySettlementWorkerValidatesBeforeEffects(t *testing.T) {
	for _, differs := range []bool{false, true} {
		name := "identical"
		if differs {
			name = "conflicting"
		}
		t.Run(name, func(t *testing.T) {
			fixture := repeatedSettlementInert(t, preparedBrokerPolicy{})
			ctx := t.Context()
			require.NoError(t, fixture.broker.SettleInertCancellation(ctx, fixture.spec.Task, repeatedSettlementFailed))
			before, err := fixture.persist.ReadEvents(ctx, ChoreographyEventCursor{}, choreographyLedgerPageMaxEvents)
			require.NoError(t, err)
			node := fixture.opts.Members[0]
			frontier, err := NewCompiledChoreographyFrontier(CompiledChoreographyFrontierOptions{
				Binding: fixture.opts.Binding, GraphRootOID: fixture.opts.GraphRootOID,
				Node: node, Tasks: fixture.opts.Tasks})
			require.NoError(t, err)
			policy := &repeatedSettlementOutcomeCounter{}
			require.NoError(t, frontier.AttachOutcomePolicy(policy))
			worker := &Worker{Node: node.Name}
			run := &workerCompiledRun{binding: fixture.opts.Binding, frontier: frontier}
			_, err = worker.applyCompiledEventPage(run, before)
			require.NoError(t, err)
			require.Equal(t, 1, policy.applied)

			event := before.Events[len(before.Events)-1]
			require.Equal(t, ChoreographyInertCancelSettled, event.Kind)
			event.Sequence++
			event.LedgerOID = "repeat-record"
			page := ChoreographyEventPage{Events: []ChoreographyEvent{event},
				Cursor: ChoreographyEventCursor{OID: event.LedgerOID, Sequence: event.Sequence}}
			if differs {
				page.Events[0].Succeeded = !event.Succeeded
				page.Cursor.Sequence++
				page.Cursor.OID = "later-record"
				page.Events = append(page.Events, ChoreographyEvent{Sequence: page.Cursor.Sequence,
					LedgerOID: page.Cursor.OID, Kind: ChoreographyAssignmentOffered, Node: node.Name,
					Task: repeatedSettlementConsumer, TaskOID: "later-task-ref", Attempt: 1})
			}

			_, err = worker.applyCompiledEventPage(run, page)
			assert.Equal(t, 1, policy.applied, "repeat did not apply the package again")
			assert.False(t, worker.isListingDue.Load(), "a later event did not request a listing")
			if differs {
				require.Equal(t, CategoryIntegrity, DiagnosticCategory(err))
				require.Equal(t, before.Cursor, frontier.Cursor())
				return
			}
			require.NoError(t, err)
			require.Equal(t, page.Cursor, frontier.Cursor())
		})
	}
}
