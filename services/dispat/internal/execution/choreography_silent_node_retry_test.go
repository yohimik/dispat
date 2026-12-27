// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func TestChoreographySilentRetryRequiresExactSignedReadyBase(t *testing.T) {
	for _, mode := range []string{bootstrapInterpretationModeName, bootstrapCompilationModeName} {
		t.Run(mode, func(t *testing.T) {
			fixture, persist, binding, spec := newSilentRetryFixture(t, mode)
			clk, window := silentNodeFixtureClock(t, persist)
			cold, err := NewGitChoreographyPersist(persist.opts)
			require.NoError(t, err)
			broker := recoverSilentNodeFixture(t, cold, clk)
			retryBase := broker.tasks[spec.Task].tip
			require.Equal(t, 2, broker.tasks[spec.Task].attempt)
			require.False(t, hasUnsettledChoreographyPickups(broker.tasks[spec.Task]))
			head, err := cold.LedgerHead(t.Context())
			require.NoError(t, err)
			clk.Advance(window - time.Nanosecond)
			requireNoClaimDisposition(t, broker.ExpireUnclaimed(t.Context(), spec.Task), choreographyNoClaimDispositionEligible)
			clk.Advance(time.Nanosecond)

			outcome := choreographyNoClaimErrorsOutcome(t, cold, spec)
			outcome.ExpectedOID = retryBase
			outcome.Attempt = 3
			_, err = cold.PersistNoClaim(t.Context(), outcome)
			require.Error(t, err, "the latest retry-ready event authorized attempt 2, even though attempt 3 fits the signed limit")
			outcome.Attempt = 2
			outcome.ExpectedOID = spec.ReservationOID
			_, err = cold.PersistNoClaim(t.Context(), outcome)
			require.Error(t, err, "the original reservation cannot authorize attempt 2")
			require.Equal(t, retryBase, remoteChoreographyOID(t, fixture, spec.Branch))
			require.Equal(t, head.OID, remoteChoreographyOID(t, fixture, cold.opts.Ledger.Branch))

			require.NoError(t, broker.ExpireUnclaimed(t.Context(), spec.Task))
			expiredOID := remoteChoreographyOID(t, fixture, spec.Branch)
			require.NoError(t, broker.SettleNoClaimFailure(t.Context(), spec.Task, "failed"))
			page, err := cold.ReadEvents(t.Context(), head, 3)
			require.NoError(t, err)
			require.Len(t, page.Events, 2)
			require.Equal(t, ChoreographyNoClaimExpired, page.Events[0].Kind)
			require.Equal(t, 2, page.Events[0].Attempt)
			require.Equal(t, retryBase, page.Events[0].PriorTaskOID)
			require.Equal(t, expiredOID, page.Events[0].TaskOID)
			require.Equal(t, ChoreographyNoClaimPackageSettled, page.Events[1].Kind)
			require.Equal(t, 2, page.Events[1].Attempt)

			reader, err := NewGitChoreographyPersist(persist.opts)
			require.NoError(t, err)
			replayed := recoverSilentNodeFixture(t, reader, clk)
			require.Equal(t, expiredOID, replayed.tasks[spec.Task].tip)
			require.True(t, replayed.tasks[spec.Task].terminal)
			require.Equal(t, "failed", replayed.packageState[spec.Package])
			assertSilentRetryFrontier(t, reader, binding, spec)

			claim := makeSilentRetryClaim(t, reader, spec, mode)
			claim.Attempt, claim.ExpectedOID = 2, retryBase
			completeChoreographyFixtureClaim(t, reader, &claim)
			claim.ExpectedLedgerOID = head.OID
			refused, err := replayed.AcceptClaim(t.Context(), claim)
			require.NoError(t, err)
			require.True(t, refused.Refused)
			require.Equal(t, expiredOID, remoteChoreographyOID(t, fixture, spec.Branch))
			outcome.ExpectedOID = retryBase
			document, err := json.Marshal(outcome)
			require.NoError(t, err)
			// A cryptographically valid replacement task commit is not the
			// exact terminal named by the signed ledger.
			outcome.AdmissionPolicyDigest = "another-policy-digest"
			foreignDocument, err := json.Marshal(outcome)
			require.NoError(t, err)
			require.NotEqual(t, document, foreignDocument)
			foreign, err := fixture.mailbox.commitMessage(t.Context(), choreographyNoClaimKind,
				foreignDocument, []string{retryBase}, nil)
			require.NoError(t, err)
			require.NoError(t, fixture.git.PushAtomicAdvances(t.Context(), fixture.endpoint,
				[]gitx.BranchAdvance{{Branch: spec.Branch, ExpectedOld: expiredOID, OID: foreign}}))
			query, err := FormatClaimReceiptQuery(claim)
			require.NoError(t, err)
			_, found, err := reader.LookupReceipt(t.Context(), query)
			require.ErrorContains(t, err, "task ref carries unexpected state")
			require.False(t, found)
		})
	}
}

func TestCompiledAdmissionRearmsAfterSignedRetryReady(t *testing.T) {
	fixture, persist, binding, spec := newSilentRetryFixture(t, bootstrapCompilationModeName)
	mock, window := silentNodeFixtureClock(t, persist)
	mock.Advance(-window / 2)
	clk := &silentNodeObserverClock{Mock: mock, timer: make(chan time.Time, 8)}
	broker := recoverSilentNodeFixture(t, persist, clk)
	retryHead, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)
	probe := &silentRetryEventWait{GitChoreographyPersist: persist, retryHead: retryHead, waiting: make(chan struct{}, 1)}
	broker.persist = probe
	coordinator := &Coordinator{Run: binding.Run, GraphRootOID: persist.opts.GraphRootOID,
		choreographyBroker: broker, choreographyPersist: persist,
		canonicalMailbox: fixture.mailbox, choreographyInitialized: true}
	coordinator.Limits.MaxManifestBytes = 1 << 20
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	finished := make(chan silentNodeObserverOutcome, 1)
	go func() {
		outcome, err := coordinator.waitCompiledTask(ctx, compiledTaskWaitOptions{TaskID: spec.Task,
			Request: release.StageRequest{TaskID: spec.Task, Stage: "build",
				Release: &plan.Release{Pkg: &model.Package{Name: spec.Package}}}})
		finished <- silentNodeObserverOutcome{outcome: outcome, err: err}
	}()
	defer func() {
		cancel()
		<-finished
	}()
	select {
	case <-probe.waiting:
	case answer := <-finished:
		finished <- answer
		t.Fatalf("observer returned before reading RetryReady: %v", answer.err)
	case <-ctx.Done():
		t.Fatal("observer did not read the signed retry-ready event")
	}
	clk.Advance(window / 2)
	awaitSilentNodeTimer(t, ctx, clk, clk.Now().Add(window/2))
	clk.Advance(window / 2)
	select {
	case answer := <-finished:
		finished <- answer
		require.ErrorContains(t, answer.err, "expired without an admitted compatible node")
		require.NotNil(t, answer.outcome.NoClaim)
		require.True(t, answer.outcome.NoClaim.SignedTerminal)
	case <-ctx.Done():
		t.Fatal("the signed retry-ready task had no bounded worker wait")
	}
}

func newSilentRetryFixture(t *testing.T, mode string) (*mailboxFixture, *GitChoreographyPersist,
	ChoreographyRunBinding, ChoreographyTaskSpec) {
	t.Helper()
	maxAttempts := 0
	if mode == bootstrapInterpretationModeName {
		maxAttempts = 3
	}
	fixture, persist, binding, spec := newChoreographyLedgerFixtureWithSettings(t,
		choreographyLedgerFixtureSettings{AuthorityID: "0123456789abcdef0123456789abcdef",
			AdmissionSeconds: 2, Mode: mode, MaxAttempts: maxAttempts, RetryAfterUncertainAttempt: true, DeadlineSeconds: 30,
			Tasks: []ChoreographyTaskSpec{{Task: "build", Package: "core", Kind: KindBuild, Placement: PlacementOrchestrator}}})
	clk, _ := silentNodeFixtureClock(t, persist)
	broker := recoverSilentNodeFixture(t, persist, clk)
	claim := makeSilentRetryClaim(t, persist, spec, mode)
	accepted, err := broker.AcceptClaim(t.Context(), claim)
	require.NoError(t, err)
	require.True(t, accepted.Accepted)
	result := acceptPackageFixtureResult(t, fixture, broker, binding, spec, accepted, claim, "liveness-failed-first-result", StatusFailed)
	require.NoError(t, broker.DecideAttempt(t.Context(), ChoreographyDecision{
		ChoreographyRunBinding: binding, Task: spec.Task, Branch: spec.Branch,
		Attempt: claim.Attempt, Node: claim.Node, ResultOID: result.OID, Retry: true}))
	return fixture, persist, binding, spec
}

func makeSilentRetryClaim(t *testing.T, persist *GitChoreographyPersist, spec ChoreographyTaskSpec,
	mode string) ChoreographyClaimProposal {
	t.Helper()
	pickup := NewChoreographyPickupID()
	if mode == bootstrapInterpretationModeName {
		pickup = NewInterpretedChoreographyPickupID()
	}
	claim := ChoreographyClaimProposal{ChoreographyRunBinding: persist.opts.Binding,
		Task: spec.Task, Attempt: 1, Node: "node-a", Branch: spec.Branch,
		ExpectedOID: spec.ReservationOID, InputsDigest: spec.InputsDigest,
		PickupID: pickup, ProposalID: "liveness-retry-claim-" + pickup}
	completeChoreographyFixtureClaim(t, persist, &claim)
	return claim
}

func assertSilentRetryFrontier(t *testing.T, persist *GitChoreographyPersist,
	binding ChoreographyRunBinding, spec ChoreographyTaskSpec) {
	t.Helper()
	_, roster, err := ReadChoreographyLedgerRoot(t.Context(), persist.opts.Mailbox, binding, persist.opts.BootstrapOID)
	require.NoError(t, err)
	frontier, err := NewCompiledChoreographyFrontier(CompiledChoreographyFrontierOptions{
		Binding: binding, GraphRootOID: persist.opts.GraphRootOID, Node: roster.Nodes[0],
		Members: roster.Nodes, Tasks: persist.opts.Tasks})
	require.NoError(t, err)
	require.NoError(t, frontier.AttachOutcomePolicy(preparedBrokerPolicy{}))
	page, err := persist.ReadEvents(t.Context(), ChoreographyEventCursor{}, 20)
	require.NoError(t, err)
	require.False(t, page.More)
	require.NoError(t, frontier.ApplyEventPage(page))
	require.Equal(t, frontierTerminal, frontier.tasks[spec.Task].state)
	require.Equal(t, ChoreographyNoClaimPackageSettled, frontier.tasks[spec.Task].terminal.Kind)
	tips, err := persist.opts.Mailbox.readChoreographyTaskLedgerTips(t.Context(), choreographyTaskLedgerProjection{
		Binding: binding, BootstrapOID: persist.opts.BootstrapOID, GraphRootOID: persist.opts.GraphRootOID,
		Tasks: persist.opts.Tasks})
	require.NoError(t, err)
	require.Equal(t, frontier.tasks[spec.Task].tipOID, tips[spec.Task])
}

func TestChoreographySilentRetryCannotExpireWithPriorPickupUnsettled(t *testing.T) {
	fixture, persist, binding, spec := newChoreographyLedgerFixtureWithSettings(t,
		choreographyLedgerFixtureSettings{AuthorityID: "0123456789abcdef0123456789abcdef", AdmissionSeconds: 2,
			RetryAfterUncertainAttempt: true, Capacity: 2})
	clk, window := silentNodeFixtureClock(t, persist)
	opts := choreographyContactBrokerOptions(persist, spec)
	opts.Clock = clk
	broker, err := RecoverFirstNodeBroker(t.Context(), opts)
	require.NoError(t, err)
	first := makeSilentRetryClaim(t, persist, spec, bootstrapCompilationModeName)
	accepted, err := broker.AcceptClaim(t.Context(), first)
	require.NoError(t, err)
	require.True(t, accepted.Accepted)
	// Use a signed Cancel whose reply time has already elapsed, preserving
	// the production contact-loss checks without waiting on the wall clock.
	cancel, err := persist.PersistCancel(t.Context(), ChoreographyCancellation{
		ChoreographyRunBinding: binding, Task: spec.Task, Branch: spec.Branch, Attempt: first.Attempt,
		Node: first.Node, ClaimOID: accepted.OID, AssignmentOID: accepted.AssignmentOID,
		CancelReplyDeadlineUTC: "2000-01-01T00:00:00Z"})
	require.NoError(t, err)
	broker, err = RecoverFirstNodeBroker(t.Context(), opts)
	require.NoError(t, err)
	require.NoError(t, broker.MarkPickupContactLost(t.Context(), spec.Task, first.PickupID))

	next := makeSilentRetryClaim(t, persist, spec, bootstrapCompilationModeName)
	next.Attempt, next.ExpectedOID = 2, cancel.OID
	completeChoreographyFixtureClaim(t, persist, &next)
	second, err := broker.AcceptClaim(t.Context(), next)
	require.NoError(t, err)
	require.True(t, second.Accepted)
	result := Result{Header: Header{Protocol: ChoreographyProtocolVersion, Kind: KindBuild,
		Run: binding.Run, Generation: binding.Generation, PlanDigest: binding.PlanDigest,
		Task: spec.Task, Attempt: next.Attempt, Node: next.Node, Branch: spec.Branch},
		Assignment: second.OID, Status: StatusFailed}
	proposal, pack := prepareChoreographyFixturePickupResult(t, fixture,
		choreographyFixturePickupResult{Claim: next, Accepted: second, Result: result, ProposalID: "second-failed"})
	failed, err := broker.AcceptResult(t.Context(), proposal, pack)
	require.NoError(t, err)
	require.NoError(t, broker.DecideAttempt(t.Context(), ChoreographyDecision{
		ChoreographyRunBinding: binding, Task: spec.Task, Branch: spec.Branch,
		Attempt: next.Attempt, Node: next.Node, ResultOID: failed.OID, Retry: true}))
	require.Equal(t, spec.Weight, broker.used[spec.Budget])
	require.True(t, hasUnsettledChoreographyPickups(broker.tasks[spec.Task]))
	retryBase := broker.tasks[spec.Task].tip
	head, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)

	clk.Advance(window * 2)
	require.ErrorContains(t, broker.ExpireUnclaimed(t.Context(), spec.Task), choreographyNoClaimClaimedReason)
	outcome := choreographyNoClaimErrorsOutcome(t, persist, spec)
	outcome.ExpectedOID, outcome.Attempt = retryBase, 3
	_, err = persist.PersistNoClaim(t.Context(), outcome)
	require.Error(t, err, "the latest retry authorized attempt 3 but attempt 1 still holds an unresolved pickup")
	require.Equal(t, retryBase, remoteChoreographyOID(t, fixture, spec.Branch))
	require.Equal(t, head.OID, remoteChoreographyOID(t, fixture, persist.opts.Ledger.Branch))
}

func TestCompiledAdmissionWakesAfterNoClaimPackageSettlement(t *testing.T) {
	fixture, persist, binding, parent := newChoreographyLedgerFixtureWithSettings(t,
		choreographyLedgerFixtureSettings{AuthorityID: "0123456789abcdef0123456789abcdef", AdmissionSeconds: 2,
			Tasks: []ChoreographyTaskSpec{
				{Task: "parent:build", Package: "parent", Kind: KindBuild, Placement: PlacementWorker},
				{Task: "child:build", Package: "child", Kind: KindBuild, Placement: PlacementWorker,
					Predecessors: []string{"parent:build"}},
			}})
	child := persist.opts.Tasks[1]
	clk, _ := silentNodeFixtureClock(t, persist)
	probe := &settlementWaitProbe{GitChoreographyPersist: persist, task: child.Task, waiting: make(chan struct{}, 1)}
	opts := choreographyFixtureBrokerOptions(persist)
	opts.Clock, opts.Persist, opts.OutcomePolicy = clk, probe, preparedBrokerPolicy{}
	broker, err := RecoverFirstNodeBroker(t.Context(), opts)
	require.NoError(t, err)
	require.NoError(t, broker.ExpireUnclaimed(t.Context(), parent.Task))
	require.Equal(t, 1, broker.tasks[child.Task].remaining)
	coordinator := &Coordinator{Run: binding.Run, GraphRootOID: persist.opts.GraphRootOID,
		choreographyBroker: broker, choreographyPersist: persist,
		canonicalMailbox: fixture.mailbox, choreographyInitialized: true}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	finished := make(chan silentNodeObserverOutcome, 1)
	go func() {
		outcome, waitErr := coordinator.waitCompiledTask(ctx, compiledTaskWaitOptions{TaskID: child.Task,
			Request: release.StageRequest{TaskID: child.Task, Stage: "build",
				Release: &plan.Release{Pkg: &model.Package{Name: child.Package}}}})
		finished <- silentNodeObserverOutcome{outcome: outcome, err: waitErr}
	}()
	defer func() {
		cancel()
		<-finished
	}()
	select {
	case <-probe.waiting:
	case <-ctx.Done():
		t.Fatal("the child did not park past the admission deadline")
	}
	require.NoError(t, broker.SettleNoClaimFailure(t.Context(), parent.Task, "failed"))
	select {
	case answer := <-finished:
		finished <- answer
		require.ErrorContains(t, answer.err, "expired without an admitted eligible worker")
		require.NotNil(t, answer.outcome.NoClaim)
		require.True(t, answer.outcome.NoClaim.SignedTerminal)
	case <-ctx.Done():
		t.Fatal("the child did not wake when the no-claim package settled")
	}
}

type silentRetryEventWait struct {
	*GitChoreographyPersist
	retryHead ChoreographyEventCursor
	waiting   chan struct{}
}

func (p *silentRetryEventWait) WaitTaskEvent(ctx context.Context, task string,
	after ChoreographyEventCursor) (ChoreographyEvent, ChoreographyEventCursor, error) {
	if after == p.retryHead {
		select {
		case p.waiting <- struct{}{}:
		default:
		}
	}
	return p.GitChoreographyPersist.WaitTaskEvent(ctx, task, after)
}
