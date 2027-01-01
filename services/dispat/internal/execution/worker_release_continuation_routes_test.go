//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package execution

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	releaseContinuationExecutorTask = "core:publish"
	pageLimitForReleaseContinuation = 32
	releaseContinuationPeer         = "peer"
)

func TestReleaseContinuationTakesThePreparedIndependentBuild(t *testing.T) {
	ctx := t.Context()
	fixture, worker, run, finished, inputs := prepareReleaseContinuation(t, func(string) string { return "true" })
	broker := fixture.broker
	prepareFinishedReleaseResult(t, &fixture, worker, finished)

	offer, err := worker.offerContinuation(ctx, finished)
	require.NoError(t, err)
	require.NotNil(t, offer, "the already prepared build is the eligible share after the first-node stage is excluded")
	pending := run.pending[fixture.consumer.Task]
	require.NotNil(t, pending)
	defer worker.discardAhead(ctx, pending.checkout)
	require.Equal(t, fixture.consumer.Task, offer.proposal.Task)
	require.True(t, offer.proposal.Continuation)
	require.True(t, finished.hasHandedOverSlot())
	require.NoError(t, broker.validateContinuation(fixture.heldResult, offer.proposal))
	query, err := FormatClaimReceiptQuery(offer.proposal)
	require.NoError(t, err)

	// Drive the Result, offer and settlement in order rather than racing the
	// answer timer or starting an unrelated poll goroutine.
	entry := broker.registerContinuation(ctx, continuationResultOf(fixture.heldResult),
		offer.proposal, query.ProposalDigest)
	accepted, err := broker.AcceptResult(ctx, fixture.heldResult, fixture.heldPack)
	require.NoError(t, err)
	require.True(t, accepted.Accepted)
	require.Empty(t, fixture.eventsOf(ChoreographyClaimAccepted, fixture.consumer.Task))
	require.NoError(t, fixture.settle(t))
	select {
	case <-entry.done:
	default:
		t.Fatal("package settlement did not decide the attached continuation")
	}
	receipt := fixture.answer(t, entry)
	require.True(t, receipt.Accepted)

	continued := fixture.eventsOf(ChoreographyClaimAccepted, fixture.consumer.Task)
	settled := fixture.eventsOf(ChoreographyTaskPackageSettled, fixture.build.Task)
	require.Len(t, fixture.eventsOf(ChoreographyClaimAccepted, fixture.build.Task), 1)
	require.Len(t, continued, 1)
	require.Len(t, settled, 1)
	require.Empty(t, fixture.eventsOf(ChoreographyClaimRefused, fixture.consumer.Task))
	require.Empty(t, fixture.eventsOf(ChoreographyClaimAccepted, releaseContinuationExecutorTask))
	require.Equal(t, settled[0].LedgerOID, continued[0].SettlementLedgerOID)
	require.Equal(t, offer.proposal.PickupID, continued[0].PickupID)
	require.Equal(t, inputs, continued[0].InputsDigest)

	applyReleaseContinuationEvents(t, fixture.persist, run)
	assignment, err := fixture.fixture.mailbox.VerifyAssignmentCarriers(ctx,
		receipt.AssignmentOID, choreographyFixtureDefaultPackBytes)
	require.NoError(t, err)
	require.NotNil(t, assignment)
	require.NoError(t, verifyContinuationAssignment(run, pending, receipt.OID, *assignment))
	ready := &claimedTask{assignment: *assignment, claimed: receipt.OID, slotLease: pending.lease,
		tip: ChainTip{OID: receipt.AssignmentOID, Branch: offer.proposal.Branch, Kind: MessageAssignment}}
	state, err := worker.ensurePickupPending(ctx, ready)
	require.NoError(t, err)
	require.Equal(t, offer.proposal.PickupID, state.PickupID)
	require.Equal(t, receipt.OID, state.ClaimOID)
	require.Equal(t, receipt.AssignmentOID, state.AssignmentOID)
	require.Equal(t, state.PendingOID, remoteChoreographyOID(t, fixture.fixture, state.PendingBranch))
	summary, err := worker.NodeSlots.readSummary()
	require.NoError(t, err)
	require.Equal(t, 1, summary.Used, "the hand-over counts the pair as one slot")
}

func prepareReleaseContinuation(t *testing.T, nextCommand func(string) string) (settlementTransactionFixture, *Worker,
	*workerCompiledRun, *claimedTask, string) {
	t.Helper()
	ctx := t.Context()
	journal := newHandoverJournal(t, 1)
	fixture := newReleaseContinuationSettlement(t, journal.a, nextCommand)
	broker := fixture.broker
	broker.mu.Lock()
	broker.startPreparationLocked(ctx, nil)
	inputs, err := broker.readyInputsDigest(broker.tasks[fixture.consumer.Task])
	broker.mu.Unlock()
	require.NoError(t, err)
	worker, run := releaseContinuationWorker(t, fixture, journal.a)
	selected, found, err := run.frontier.SelectReady()
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, fixture.build.Task, selected.Spec.Task)
	proposed, err := worker.prepareCompiledProposal(ctx, run, selected)
	require.NoError(t, err)
	reservation, err := worker.reserveCompiledProposal(ctx, run, selected, proposed)
	require.NoError(t, err)
	require.Equal(t, compiledReservationHeld, reservation)
	fixture.proposal = proposed.proposal
	fixture.claim, err = broker.AcceptClaim(ctx, fixture.proposal)
	require.NoError(t, err)
	require.True(t, fixture.claim.Accepted, "%+v", fixture.claim)
	require.NoError(t, broker.MarkFrameReady(ctx, fixture.consumer.Task, fixture.carrierOID, inputs))
	readyEvents := fixture.eventsOf(ChoreographyFrameReady, fixture.consumer.Task)
	require.Len(t, readyEvents, 1)
	require.Equal(t, fixture.carrierOID, readyEvents[0].PreparedInputOID)
	applyReleaseContinuationEvents(t, fixture.persist, run)

	assignment, err := fixture.fixture.mailbox.VerifyAssignmentCarriers(ctx,
		fixture.claim.AssignmentOID, choreographyFixtureDefaultPackBytes)
	require.NoError(t, err)
	require.NotNil(t, assignment)
	finished := &claimedTask{assignment: *assignment, claimed: fixture.claim.OID,
		tip:       ChainTip{OID: fixture.claim.AssignmentOID, Branch: fixture.proposal.Branch, Kind: MessageAssignment},
		slotLease: proposed.lease, commandEnd: make(chan struct{})}
	finished.reportPhase(KindBuild, true)
	t.Cleanup(worker.registerClaim(finished))
	return fixture, worker, run, finished, inputs
}

func prepareFinishedReleaseResult(t *testing.T, fixture *settlementTransactionFixture, worker *Worker,
	finished *claimedTask) {
	t.Helper()
	t.Cleanup(fixture.broker.RegisterResultValidator(fixture.build.Task, func(Result) error { return nil }))
	fixture.heldResult, fixture.heldPack = prepareChoreographyFixturePickupResult(t, fixture.fixture,
		choreographyFixturePickupResult{
			Claim: fixture.proposal, Accepted: fixture.claim,
			Result:     Result{Header: finished.assignment.Header, Status: StatusSucceeded},
			ProposalID: "one-slot-release-result",
		})
	require.NotEmpty(t, fixture.heldResult.ResultDigest, "the signed Result is prepared before the offer")
	finished.markProcessGroupEnded()
	worker.signalCommandEnd(finished)
	finished.markResultPrepared()
}

func newReleaseContinuationSettlement(t *testing.T, slots *NodeSlotAuthority, nextCommand func(string) string) settlementTransactionFixture {
	t.Helper()
	ctx := t.Context()
	mailbox := newMailboxFixture(t)
	log := zerolog.Nop()
	local := LocalNode{Name: "first", Capacity: 1, AuthorityID: "0123456789abcdef0123456789abcdef"}
	links := []Link{{Name: releaseContinuationPeer, Endpoint: mailbox.endpoint}}
	limits := TransferLimits{MaxManifestBytes: choreographyFixtureDefaultPackBytes, MaxPackBytes: choreographyFixtureDefaultPackBytes}
	coordinator := NewCoordinator(FormatRunID(), "release-plan", "generation", local, links,
		map[string]*GitMailbox{releaseContinuationPeer: mailbox.mailbox}, mailbox.signer, Timeouts{}, limits, log)
	require.NoError(t, coordinator.SetCanonicalChoreographyMailbox(mailbox.endpoint, mailbox.mailbox))
	coordinator.Mode, coordinator.AlgorithmVersion = bootstrapCompilationModeName, ChoreographyGraphAlgorithmVersion
	coordinator.ReturnEndpoint, coordinator.ReturnCertSHA256 = "https://localhost:8383", strings.Repeat("0", 64)
	coordinator.JoinPolicy = ChoreographyJoinPolicy{AdmissionDurationSeconds: choreographyTestAdmissionSeconds,
		Authorized: []ChoreographyAuthorizedNode{
			{Name: local.Name, CoordinationEndpoint: mailbox.endpoint},
			{Name: releaseContinuationPeer, CoordinationEndpoint: mailbox.endpoint},
		}}
	coordinator.Pool = NewPool(links, []*NodeReport{{
		OS: runtime.GOOS, Arch: runtime.GOARCH, Capacity: 1, AuthorityID: slots.AuthorityID()}}, local, log)
	plumbing := gitx.NewPlumbing(mailbox.git)
	tree := plumbing.MakeTree(ctx, nil)
	planned := plumbing.CommitTree(ctx, tree, nil, "planned release input")
	snapshot := plumbing.CommitTree(ctx, tree, []string{planned}, "captured release input")
	require.NoError(t, plumbing.Err())
	repositories := []AssignmentRepository{{Name: "repo", Path: ".", Snapshot: snapshot, PlannedHead: planned}}
	coordinator.PinnedSources = &PinnedRunSources{Repositories: repositories}
	coordinator.PinnedInputs = &PinnedRunInputs{Repositories: repositories,
		Selection: []byte(`{"command":"release"}`), Options: []byte(`{"strict":false}`)}
	tasks := []ChoreographyTaskSpec{
		{Task: "core:build", Package: "core", Kind: KindBuild, Budget: ChoreographyBudgetBuild,
			Weight: 1, Placement: PlacementWorker},
		{Task: "next:build", Package: "next", Kind: KindBuild, Budget: ChoreographyBudgetBuild,
			Weight: 1, Placement: PlacementWorker, NeedsPreparedInput: true},
		{Task: releaseContinuationExecutorTask, Package: "core", Kind: KindStage, Stage: KindPublish,
			Budget: ChoreographyBudgetBuild, Weight: 1, Placement: PlacementOrchestrator,
			ExecutorOwned: true, Predecessors: []string{"core:build"}},
	}
	templates := make([]ChoreographyCompiledTemplate, len(tasks))
	for index, spec := range tasks {
		template := ChoreographyCompiledTemplate{Task: spec.Task, Kind: spec.Kind, Stage: spec.Stage,
			Weight: spec.Weight, Limits: limits}
		if spec.Task == "next:build" {
			template.Package = &AssignmentPackage{Name: spec.Package, Repository: "repo"}
			template.Frame = &AssignmentFrame{Commands: []string{nextCommand(mailbox.endpoint)}}
			template.DeadlineSeconds = 60
		}
		digest, err := DigestChoreographyCompiledTemplate(template)
		require.NoError(t, err)
		tasks[index].TemplateDigest, templates[index] = digest, template
	}
	policies := []ChoreographyPackagePolicy{
		{Package: "core", Mode: KindRun, OnError: packagePolicyContinueOnError},
		{Package: "next", Mode: KindRun, OnError: packagePolicyContinueOnError},
	}
	binding := ChoreographyRunBinding{Run: coordinator.Run, Generation: coordinator.Generation,
		PlanDigest: coordinator.PlanDigest}
	const graph = "release-continuation-graph"
	digest, err := DigestChoreographyLogicalGraph(ChoreographyLogicalGraphInventory{
		Binding: binding, AlgorithmVersion: coordinator.AlgorithmVersion, SemanticGraphDigest: graph,
		Tasks: tasks, Templates: templates, PackagePolicies: policies})
	require.NoError(t, err)
	binding.GraphDigest, coordinator.GraphDigest = digest, digest
	require.NoError(t, coordinator.PrepareChoreographyBootstrap(ctx, CoordinatorBootstrapSources{}))
	initialized, err := coordinator.InitializeChoreographyTasks(ctx, ChoreographyInitialization{
		BootstrapOID: coordinator.BootstrapOID, Tasks: tasks, Templates: templates,
		PackagePolicies: policies, SemanticGraphDigest: graph,
		Budgets: []ChoreographyRuntimeBudget{{Name: ChoreographyBudgetBuild, Capacity: 2}},
	})
	require.NoError(t, err)
	persist, err := NewGitChoreographyPersist(GitChoreographyOptions{
		Binding: binding, Mailbox: mailbox.mailbox, VerifyFirst: func(context.Context) error { return nil },
		VerifyResult: func(context.Context, ChoreographyResultProposal, Result, *gitx.LocalGitx) error { return nil },
		MaxPackBytes: limits.MaxPackBytes, Ledger: initialized.Ledger, BootstrapOID: coordinator.BootstrapOID,
		GraphRootOID: coordinator.GraphRootOID, InitializationCompleteOID: initialized.InitializationCompleteOID,
		ReturnEndpoint: coordinator.ReturnEndpoint, ReturnCertSHA256: coordinator.ReturnCertSHA256,
		JoinPolicy: coordinator.JoinPolicy, AlgorithmVersion: coordinator.AlgorithmVersion,
		Tasks: initialized.Tasks, Templates: initialized.Templates, BootstrapProtocol: coordinator.BootstrapProtocol(),
	})
	require.NoError(t, err)
	_, _, err = persist.PersistExecutionStart(ctx)
	require.NoError(t, err)
	build, next := initialized.Tasks[0], initialized.Tasks[1]
	carrier, err := mailbox.mailbox.PrepareChoreographyPreparedCarrier(ctx, ChoreographyPreparedCarrier{
		ChoreographyRunBinding: binding, GraphRootOID: coordinator.GraphRootOID,
		Task: next.Task, TemplateDigest: next.TemplateDigest,
		Bindings: ChoreographyTaskBindings{Repositories: repositories},
	}, limits.MaxManifestBytes)
	require.NoError(t, err)
	opts := FirstNodeBrokerOptions{
		Binding: binding, GraphRootOID: coordinator.GraphRootOID,
		InitialMembershipEpochOID: initialized.InitializationCompleteOID,
		JoinPolicy:                coordinator.JoinPolicy, FirstNode: local.Name,
		Tasks: initialized.Tasks, Templates: initialized.Templates, Members: coordinator.ChoreographyNodes(),
		NodeCapacity: map[string]int{local.Name: local.Capacity, releaseContinuationPeer: 1},
		Budgets:      map[string]int{ChoreographyBudgetBuild: 2}, ClaimsAhead: coordinator.IsClaimAheadEnabled(),
		Persist: persist, OutcomePolicy: preparedBrokerPolicy{},
		ResolveBindings: func(_ context.Context, task, _ string) (ChoreographyTaskBindings, error) {
			bindings := ChoreographyTaskBindings{Repositories: repositories}
			if task == next.Task {
				bindings.PreparedInputOID = carrier
			}
			return bindings, nil
		},
	}
	broker, err := RecoverFirstNodeBroker(ctx, opts)
	require.NoError(t, err)
	return settlementTransactionFixture{
		resultSettlementFixture: resultSettlementFixture{
			fixture: mailbox, persist: persist, broker: broker, binding: binding, build: build, consumer: next,
		},
		carrierOID: carrier,
	}
}

func applyReleaseContinuationEvents(t *testing.T, persist *GitChoreographyPersist, run *workerCompiledRun) {
	t.Helper()
	page, err := persist.ReadEvents(t.Context(), run.frontier.Cursor(), pageLimitForReleaseContinuation)
	require.NoError(t, err)
	require.False(t, page.More)
	require.NoError(t, run.frontier.ApplyEventPage(page))
}

func releaseContinuationWorker(t *testing.T, fixture settlementTransactionFixture,
	slots *NodeSlotAuthority) (*Worker, *workerCompiledRun) {
	t.Helper()
	ctx := t.Context()
	mailbox, persist := fixture.fixture, fixture.persist
	bootstrap, err := mailbox.mailbox.ReadChoreographyBootstrap(ctx,
		persist.opts.BootstrapOID, choreographyFixtureDefaultPackBytes, choreographyFixtureDefaultPackBytes)
	require.NoError(t, err)
	require.True(t, bootstrap.ClaimsAhead, "this compilation run permits either route")
	_, roster, err := ReadChoreographyLedgerRoot(ctx, mailbox.mailbox, fixture.binding, persist.opts.BootstrapOID)
	require.NoError(t, err)
	require.Len(t, roster.Nodes, 2)
	var node ChoreographyRuntimeNode
	for _, member := range roster.Nodes {
		if member.Name == releaseContinuationPeer {
			node = member
		}
	}
	require.Equal(t, releaseContinuationPeer, node.Name)
	worker, _ := newWorkerFixture(t, "unused", ChainTip{}, validProbe("unused"))
	worker.Node, worker.Endpoint, worker.Mailbox = node.Name, mailbox.endpoint, mailbox.mailbox
	worker.Cache, worker.ReturnSigner = mailbox.git, mailbox.signer
	worker.NodeSlots, worker.Report.AuthorityID, worker.Report.Capacity = slots, node.AuthorityID, node.Capacity
	worker.Report.Limits = TransferLimits{MaxManifestBytes: choreographyFixtureDefaultPackBytes,
		MaxPackBytes: choreographyFixtureDefaultPackBytes}
	worker.slots = make(chan struct{}, node.Capacity)
	frontier, err := NewCompiledChoreographyFrontier(CompiledChoreographyFrontierOptions{
		Binding: fixture.binding, GraphRootOID: persist.opts.GraphRootOID,
		Node: node, Members: roster.Nodes, Tasks: persist.opts.Tasks})
	require.NoError(t, err)
	require.NoError(t, frontier.AttachOutcomePolicy(preparedBrokerPolicy{}))
	templates := make(map[string]ChoreographyCompiledTemplate, len(persist.opts.Templates))
	for _, template := range persist.opts.Templates {
		templates[template.Task] = template
	}
	run := &workerCompiledRun{
		binding: fixture.binding, bootstrap: bootstrap, bootstrapOID: persist.opts.BootstrapOID,
		rootOID: persist.opts.GraphRootOID, membershipEpoch: persist.opts.InitializationCompleteOID, frontier: frontier,
		templates: templates, pending: make(map[string]*workerCompiledClaim),
		channel: &workerReturnChannel{binding: fixture.binding, bootstrapOID: persist.opts.BootstrapOID,
			bootstrap: &bootstrap, client: &fakeContinuationReturn{fakeWorkerReturn: &fakeWorkerReturn{}}},
	}
	worker.compiledRuns = map[string]*workerCompiledRun{fixture.binding.Run: run}
	worker.returnChannels = map[string]*workerReturnChannel{fixture.binding.Run: run.channel}
	applyReleaseContinuationEvents(t, persist, run)
	return worker, run
}

func TestReleaseAheadGrantWaitsForTheOneSlotPredecessor(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), taskCheckoutAheadTestGuard)
	defer cancel()
	dir := t.TempDir()
	ref := filepath.Join(dir, "pending-ref")
	marker := filepath.Join(dir, "started")
	fixture, worker, run, predecessor, inputs := prepareReleaseContinuation(t, func(endpoint string) string {
		// A start appends the pending OID visible to the command itself.
		return fmt.Sprintf("git --git-dir=%q rev-parse --verify \"$(cat %q)\" >> %q", endpoint, ref, marker)
	})
	broker := fixture.broker
	t.Cleanup(broker.RegisterResultValidator(fixture.consumer.Task, func(Result) error { return nil }))
	client := &fakeContinuationReturn{fakeWorkerReturn: &fakeWorkerReturn{
		claim: func(p ChoreographyClaimProposal) (ChoreographyReceipt, error) {
			return broker.AcceptClaim(ctx, p)
		},
		result: func(p ChoreographyResultProposal, pack io.ReadSeeker) (ChoreographyReceipt, error) {
			file, ok := pack.(*os.File)
			if !ok {
				return ChoreographyReceipt{}, fmt.Errorf("worker Result pack has type %T", pack)
			}
			return broker.AcceptResult(ctx, p, file)
		},
		lookup: func(q ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error) {
			return fixture.persist.LookupReceipt(ctx, q)
		},
		poll: func(request ChoreographyEventRequest) (ChoreographyEventPage, error) {
			return fixture.persist.ReadEvents(ctx, request.Cursor, pageLimitForReleaseContinuation)
		},
	}}
	run.channel.client = client
	ahead, found, err := run.frontier.SelectAhead(fixture.build.Task, predecessor.slotLease.Intent.Weight)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, fixture.consumer.Task, ahead.Spec.Task)
	pending, err := worker.prepareCompiledProposal(ctx, run, ahead)
	require.NoError(t, err)
	reservation, err := worker.reserveAheadProposal(ctx, run, ahead, pending, predecessor)
	require.NoError(t, err)
	require.Equal(t, compiledReservationHeld, reservation)
	run.pending[ahead.Spec.Task] = pending
	defer func() {
		cancel()
		worker.running.Wait()
		worker.discardAhead(t.Context(), pending.checkout)
	}()
	settlement, err := worker.settleCompiledClaim(ctx, run, pending)
	require.NoError(t, err)
	require.Equal(t, compiledClaimUnsettled, settlement)
	receipt := pending.ahead.receipt
	require.True(t, receipt.Accepted, "%+v", receipt)
	granted := fixture.eventsOf(ChoreographyClaimAccepted, ahead.Spec.Task)
	require.Len(t, granted, 1)
	require.Equal(t, pending.proposal.PickupID, granted[0].PickupID)
	require.Equal(t, inputs, granted[0].InputsDigest)
	require.Empty(t, granted[0].SettlementLedgerOID)
	require.Empty(t, fixture.eventsOf(ChoreographyResultAccepted, fixture.build.Task))
	assignment := pending.ahead.assignment
	require.NotNil(t, assignment)
	branch, err := FormatChoreographyPendingBranch(ChoreographyPickupIdentity{Run: pending.proposal.Run,
		Task: pending.proposal.Task, Node: pending.proposal.Node,
		PickupID: pending.proposal.PickupID, Mode: bootstrapCompilationModeName})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(ref, []byte("refs/heads/"+branch+"\n"), 0o600))
	_, hasPickup, err := worker.readPickupState(pending.lease.ID)
	require.NoError(t, err)
	require.False(t, hasPickup)
	require.False(t, worker.Seen.IsSeen(assignment.Run, assignment.Task, assignment.Attempt))
	require.NoFileExists(t, marker)
	charge, err := worker.NodeSlots.readSummary()
	require.NoError(t, err)
	require.Equal(t, 1, charge.Used)

	prepareFinishedReleaseResult(t, &fixture, worker, predecessor)
	offer, err := worker.offerContinuation(ctx, predecessor)
	require.NoError(t, err)
	require.Nil(t, offer)
	accepted, err := broker.AcceptResult(ctx, fixture.heldResult, fixture.heldPack)
	require.NoError(t, err)
	require.True(t, accepted.Accepted)
	settlement, err = worker.settleCompiledClaim(ctx, run, pending)
	require.NoError(t, err)
	require.Equal(t, compiledClaimSettled, settlement)
	require.NotContains(t, run.pending, ahead.Spec.Task)
	worker.running.Wait()
	require.NoError(t, worker.Err())
	state, hasPickup, err := worker.readPickupState(pending.lease.ID)
	require.NoError(t, err)
	require.True(t, hasPickup)
	require.Equal(t, branch, state.PendingBranch)
	require.Equal(t, pending.proposal.PickupID, state.PickupID)
	require.Equal(t, receipt.OID, state.ClaimOID)
	contents, err := os.ReadFile(marker)
	require.NoError(t, err)
	require.Equal(t, state.PendingOID+"\n", string(contents), "the successor ran once and saw its exact pending ref")
	require.Len(t, fixture.eventsOf(ChoreographyClaimAccepted, ahead.Spec.Task), 1)
	require.Empty(t, fixture.eventsOf(ChoreographyClaimRefused, ahead.Spec.Task))
	results := fixture.eventsOf(ChoreographyResultAccepted, ahead.Spec.Task)
	require.Len(t, results, 1)
	require.Equal(t, pending.proposal.PickupID, results[0].PickupID)
	require.Empty(t, client.submissions, "neither command sent a separate continuation")
}

func TestReleaseAheadHandoffSuppressesTheFinishedBuildContinuation(t *testing.T) {
	fixture := newWorkerClaimAheadFixture(t)
	worker, predecessor := fixture.worker, fixture.running
	fixture.run.channel.client = &fakeContinuationReturn{fakeWorkerReturn: fixture.client}
	fixture.pick(t)
	require.Len(t, fixture.proposals, 1)
	aheadTask := fixture.proposals[0].Task
	require.Equal(t, claimAheadSelectedTask, aheadTask)
	require.True(t, predecessor.hasHandedOverAheadSlot())
	pending := fixture.run.pending[aheadTask]
	require.NotNil(t, pending)
	require.Same(t, predecessor, pending.ahead.predecessor)
	fixture.requireUsed(t, 2, 3)

	// Free another slot while the ahead handoff remains charged. Ordinary
	// capacity would let the worker reserve the independent second candidate
	// if it tried to offer a continuation of this same predecessor.
	leases, err := worker.NodeSlots.Held(t.Context())
	require.NoError(t, err)
	for _, lease := range leases {
		if lease.Intent.Task == claimAheadOtherRunningTask {
			require.NoError(t, worker.NodeSlots.ReleaseSettled(t.Context(), lease.ID, continuationTestSettleOID))
			worker.releaseTaskSlot(&claimedTask{slotLease: lease})
		}
	}
	require.Len(t, worker.slots, 1)
	predecessor.markProcessGroupEnded()
	worker.signalCommandEnd(predecessor)
	predecessor.markResultPrepared()
	offer, err := worker.offerContinuation(t.Context(), predecessor)
	require.NoError(t, err)
	require.Nil(t, offer, "the charged ahead pickup suppresses any offer from its predecessor")
	require.Same(t, pending, fixture.run.pending[aheadTask])
	require.NotContains(t, fixture.run.pending, claimAheadContinuationTask)
	fixture.requireUsed(t, 1, 2)
}
