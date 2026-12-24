//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"

	"github.com/yohimik/dispat/services/dispat/internal/fsx"
)

// failedReturnTestIdleTimeout is short enough for the test and long
// enough that the task's own report ends well before it.
const failedReturnTestIdleTimeout = 2 * time.Second

// A one-slot node whose Result was accepted by the first node but whose
// report never heard so keeps the task's lease, and its share of the run's
// budget, while the attempt has no signed decision. Once the decision is in
// the run's signed ledger the serving node releases that lease itself, with
// no restart and no hand settlement, and its one slot takes the next task.
func TestAOneSlotNodeReservesAgainOnceAFailedReturnsFinalityIsSigned(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	require.NoError(t, os.Chmod(root, 0o700))
	authority, err := OpenNodeSlotAuthority(ctx, root, "node-a", 1)
	require.NoError(t, err)
	task := "pkg:build"
	canonical, persist, binding, spec := newChoreographyLedgerFixtureWithAuthority(t,
		authority.AuthorityID(), ChoreographyTaskSpec{Task: task, Kind: KindBuild,
			Placement: PlacementOrchestrator, EligibleNodes: []string{"node-a"}})
	peer := canonical.second(t)
	brokerOptions := choreographyFixtureBrokerOptions(persist)
	brokerOptions.Members[0].AuthorityID = authority.AuthorityID()
	broker, err := RecoverFirstNodeBroker(ctx, brokerOptions)
	require.NoError(t, err)
	head, err := persist.LedgerHead(ctx)
	require.NoError(t, err)
	proposal := ChoreographyClaimProposal{ChoreographyRunBinding: binding,
		Task: task, Attempt: 1, Node: "node-a", Branch: spec.Branch,
		ExpectedOID: spec.ReservationOID, ExpectedLedgerOID: head.OID,
		InputsDigest: spec.InputsDigest, PickupID: NewChoreographyPickupID(), ProposalID: "failed-return"}
	completeChoreographyFixtureClaim(t, persist, &proposal)
	query, err := FormatClaimReceiptQuery(proposal)
	require.NoError(t, err)
	lease, acquired, err := authority.TryReserve(ctx, NodeSlotIntent{Run: binding.Run,
		Task: task, Attempt: 1, PickupID: proposal.PickupID, Weight: 1, Recovery: &NodeSlotRecoveryLocator{
			Binding: binding, CanonicalEndpoint: canonical.endpoint, BootstrapOID: persist.opts.BootstrapOID,
			TaskBranch: spec.Branch, Kind: KindBuild,
			ExpectedTaskOID: spec.ReservationOID, GraphRootOID: persist.opts.GraphRootOID,
			TemplateDigest:    spec.TemplateDigest,
			ExpectedLedgerOID: head.OID, ProposalDigest: query.ProposalDigest, Node: "node-a"}})
	require.NoError(t, err)
	require.True(t, acquired)
	claim, err := broker.AcceptClaim(ctx, proposal)
	require.NoError(t, err)
	require.True(t, claim.Accepted)
	view, err := canonical.mailbox.OpenCarriedAssignment(ctx, claim.AssignmentOID, 1<<20)
	require.NoError(t, err)
	result := Result{Header: view.Assignment.Header, Assignment: claim.OID, Status: StatusSucceeded}
	_, err = peer.mailbox.Reread(ctx, spec.Branch)
	require.NoError(t, err)
	prepared, pack := prepareChoreographyFixturePickupResult(t, peer,
		choreographyFixturePickupResult{Claim: proposal, Accepted: claim,
			Result: result, ProposalID: "failed-return-result"})
	resultReceipt, err := broker.AcceptResult(ctx, prepared, pack)
	require.NoError(t, err)
	require.True(t, resultReceipt.Accepted)

	w := &Worker{Node: "node-a", Endpoint: canonical.endpoint, Mailbox: peer.mailbox,
		NodeSlots: authority, Report: NodeReport{Limits: TransferLimits{
			MaxManifestBytes: 1 << 20, MaxPackBytes: 1 << 20}}, Log: zerolog.Nop()}
	serving, stopServing := context.WithCancel(ctx)
	defer stopServing()
	claimed := &claimedTask{assignment: view.Assignment,
		tip:     ChainTip{OID: claim.AssignmentOID, Branch: spec.Branch},
		claimed: claim.OID, slotLease: lease, servingCtx: serving}
	require.NoError(t, w.recoverHeldNodeSlotsIn(ctx, nodeSlotRecoveryScope{
		leases: map[string]struct{}{lease.ID: {}}, isServing: true}))
	held, err := authority.Held(ctx)
	require.NoError(t, err)
	require.Equal(t, []NodeSlotLease{lease}, held, "an accepted Result with no signed decision keeps the lease")
	next := NodeSlotIntent{Run: binding.Run, Task: "pkg:next", Attempt: 1, Weight: 1}
	_, acquired, err = authority.TryReserve(ctx, next)
	require.NoError(t, err)
	require.False(t, acquired, "the one slot is still the failed return's")

	traced := &lockedBuffer{}
	w.Log = zerolog.New(traced).Level(zerolog.TraceLevel)
	w.watchFailedReturn(claimed, w.Log)
	require.Eventually(t, func() bool {
		w.failedReturns.mu.Lock()
		defer w.failedReturns.mu.Unlock()
		return w.failedReturns.tips != workerReturnNoIdentity
	}, time.Minute, 10*time.Millisecond, "the first read finds the lease held and notes where the ledger is")
	// A wake while the ledger has not moved reads its tip only.
	w.failedReturns.mu.Lock()
	w.failedReturns.notify()
	w.failedReturns.mu.Unlock()
	require.Eventually(t, func() bool {
		return len(traced.lines(t, workerFailedReturnUnchangedMessage)) != 0
	}, time.Minute, 10*time.Millisecond)
	require.NoError(t, broker.DecideAttempt(ctx, ChoreographyDecision{
		ChoreographyRunBinding: binding, Task: task, Branch: spec.Branch, Attempt: 1,
		Node: "node-a", ResultOID: resultReceipt.OID, Succeeded: true}))
	// The feed's finality event naming the pickup is what wakes it.
	w.notifyFailedReturnFinality(ChoreographyEvent{Kind: ChoreographyTerminal, Task: task, Attempt: 1,
		Node: "node-a", PickupID: proposal.PickupID})
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		w.running.Wait()
	}()
	select {
	case <-watched:
	case <-time.After(time.Minute):
		t.Fatal("the failed return's lease was not settled while the node served")
	}
	held, err = authority.Held(ctx)
	require.NoError(t, err)
	require.Empty(t, held, "released by its signed finality, without a restart")
	require.Empty(t, w.failedReturns.leases, "the watch ends with nothing left to watch")
	_, acquired, err = authority.TryReserve(ctx, next)
	require.NoError(t, err)
	require.True(t, acquired, "the one slot takes the next task")
}

// The watch of failed returns ends with the poll loop, whatever its ledger
// reads came to, and leaves the lease held; a task claimed outside Serve,
// or once serving ended, is not watched.
func TestTheWatchOfFailedReturnsEndsWithThePollLoop(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.Chmod(root, 0o700))
	authority, err := OpenNodeSlotAuthority(t.Context(), root, "node-a", 1)
	require.NoError(t, err)
	lease := NodeSlotLease{ID: "lease", Intent: NodeSlotIntent{Run: "run", Task: "pkg:build",
		Attempt: 1, Weight: 1, Recovery: &NodeSlotRecoveryLocator{Node: "node-a"}}}
	logged := &lockedBuffer{}
	w := &Worker{Node: "node-a", NodeSlots: authority, Log: zerolog.New(logged).Level(zerolog.InfoLevel)}
	ended, stopEnded := context.WithCancel(t.Context())
	stopEnded()
	w.watchFailedReturn(&claimedTask{slotLease: lease, servingCtx: ended}, w.Log)
	w.watchFailedReturn(&claimedTask{slotLease: lease}, w.Log)
	leases, isRunning := watchedFailedReturns(w)
	require.Zero(t, leases, "nothing is watched outside Serve")
	require.False(t, isRunning)
	logged.mu.Lock()
	require.Zero(t, logged.buf.Len(), "nothing is said either")
	logged.mu.Unlock()

	// The watch's goroutine may settle the lease, which no journal holds,
	// before the test reads it: the warning says that it was taken.
	serving, stopServing := context.WithCancel(t.Context())
	w.watchFailedReturn(&claimedTask{slotLease: lease, servingCtx: serving}, w.Log)
	require.Len(t, logged.lines(t, workerFailedReturnWaitMessage), 1)
	stopServing()
	w.running.Wait()
	leases, isRunning = watchedFailedReturns(w)
	require.Zero(t, leases)
	require.False(t, isRunning)
}

// watchedFailedReturns answers how many leases the node's watch of failed
// returns holds and whether its goroutine runs, read under its lock.
func watchedFailedReturns(w *Worker) (int, bool) {
	w.failedReturns.mu.Lock()
	defer w.failedReturns.mu.Unlock()
	return len(w.failedReturns.leases), w.failedReturns.isRunning
}

// failedReturnFixture is a node whose one task runs and whose Result is
// sent but never settled, so its report fails, with the task's lease held
// in the node's slot journal as a claimed task's is.
type failedReturnFixture struct {
	worker     *Worker
	authority  *NodeSlotAuthority
	assignment Assignment
	start      claimedTaskStart
	dir        string
	logged     *lockedBuffer
}

func newFailedReturnFixture(t *testing.T) failedReturnFixture {
	t.Helper()
	root := t.TempDir()
	require.NoError(t, os.Chmod(root, 0o700))
	fixture := newWorkerPickupFixture(t)
	authority, err := OpenNodeSlotAuthority(t.Context(), root, fixture.claim.Node, 1)
	require.NoError(t, err)
	assignment := runnableCheckoutAheadAssignment(t, fixture)
	query, err := FormatClaimReceiptQuery(fixture.claim)
	require.NoError(t, err)
	intent := fixture.task.slotLease.Intent
	intent.Recovery = &NodeSlotRecoveryLocator{Binding: fixture.claim.ChoreographyRunBinding,
		CanonicalEndpoint: fixture.remote.endpoint, BootstrapOID: assignment.BootstrapOID,
		TaskBranch: assignment.Branch, Kind: assignment.Kind, ExpectedTaskOID: fixture.claim.ExpectedOID,
		GraphRootOID: assignment.GraphRootOID, TemplateDigest: assignment.TemplateDigest,
		ExpectedLedgerOID: fixture.claim.ExpectedOID, ProposalDigest: query.ProposalDigest,
		Node: fixture.claim.Node}
	lease, acquired, err := authority.TryReserve(t.Context(), intent)
	require.NoError(t, err)
	require.True(t, acquired)
	require.Equal(t, fixture.task.slotLease.ID, lease.ID)
	binding := fixture.claim.ChoreographyRunBinding
	fake := &fakeWorkerReturn{result: func(p ChoreographyResultProposal, _ io.ReadSeeker) (ChoreographyReceipt, error) {
		query, err := FormatResultReceiptQuery(p)
		require.NoError(t, err)
		return testReturnReceipt(choreographyResultKind, binding, p.Task, p.Attempt,
			p.Node, p.Branch, p.ProposalID, query.ProposalDigest, "result-oid"), nil
	}}
	bootstrap, err := fixture.remote.mailbox.ReadChoreographyBootstrap(t.Context(), assignment.BootstrapOID,
		workerPickupTestDocumentLimit, workerPickupTestDocumentLimit)
	require.NoError(t, err)
	worker := fixture.worker
	logged := &lockedBuffer{}
	worker.Log = zerolog.New(logged).Level(zerolog.InfoLevel)
	worker.NodeSlots = authority
	worker.Seen = newSeenSetForTest(t)
	worker.slots = make(chan struct{}, 1)
	worker.Report.Limits.MaxPackBytes = workerPickupTestDocumentLimit
	assignment.Limits.MaxPackBytes = workerPickupTestDocumentLimit
	worker.returnChannels = map[string]*workerReturnChannel{binding.Run: {binding: binding,
		bootstrapOID: assignment.BootstrapOID, bootstrap: &bootstrap, client: fake}}
	pending := &claimedTask{assignment: assignment, tip: fixture.task.tip, claimed: fixture.task.claimed,
		slotLease: lease, stop: func() {}}
	_, err = worker.ensurePickupPending(t.Context(), pending)
	require.NoError(t, err)
	return failedReturnFixture{worker: worker, authority: authority, assignment: assignment, logged: logged,
		start: claimedTaskStart{Tip: fixture.task.tip, Assignment: assignment,
			Claimed: fixture.task.claimed, Held: []NodeSlotLease{lease}},
		dir: filepath.Join(worker.StateDir, taskWorkDir,
			formatTaskFolder(assignment.Run, assignment.Task, assignment.Attempt))}
}

// A task whose Result could not be reported hands its lease to the node's
// watch, says so once, and leaves no checkout behind meanwhile: the folder
// is gone when the task ends, while the lease is still held.
func TestATaskWhoseResultCouldNotBeReportedHandsItsLeaseToTheWatch(t *testing.T) {
	fixture := newFailedReturnFixture(t)
	worker := fixture.worker
	serving, stopServing := context.WithCancel(t.Context())
	defer stopServing()
	worker.servingCtx = serving
	worker.slots <- struct{}{}
	fixture.start.Context = t.Context()
	started, err := worker.startClaimedTaskWith(fixture.start)
	require.NoError(t, err)
	require.True(t, started)
	require.Eventually(t, func() bool {
		worker.activity.Lock()
		defer worker.activity.Unlock()
		return worker.inFlight == 0
	}, time.Minute, 10*time.Millisecond, "the task ends; the wait does not count as in flight")

	require.Len(t, fixture.logged.lines(t, "the task result could not be reported"), 1)
	require.Len(t, fixture.logged.lines(t, workerFailedReturnWaitMessage), 1, "one warning when the wait starts")
	_, err = os.Stat(fixture.dir)
	require.ErrorIs(t, err, os.ErrNotExist, "the checkout goes while the lease waits")
	worker.failedReturns.mu.Lock()
	_, isWatched := worker.failedReturns.leases[fixture.start.Held[0].ID]
	worker.failedReturns.mu.Unlock()
	require.True(t, isWatched, "the lease is watched for its finality")
	held, err := fixture.authority.Held(t.Context())
	require.NoError(t, err)
	require.Len(t, held, 1, "no signed finality, so the lease stays held")
	stopServing()
	worker.running.Wait()
	require.Len(t, fixture.logged.lines(t, workerFailedReturnStoppedMessage), 1, "one line when the wait ends")
}

// A node started with an idle timeout still stops by itself after a task
// whose Result it could not report: the poll loop answers idle, the watch
// ends with it and the lease stays durable for the next start.
func TestANodeWhoseResultCouldNotBeReportedStillStopsWhenIdle(t *testing.T) {
	fixture := newFailedReturnFixture(t)
	worker := fixture.worker
	worker.IdleTimeout = failedReturnTestIdleTimeout
	worker.PrepareStore = func(context.Context) error { return nil }
	serving, stopServing := context.WithCancel(t.Context())
	defer stopServing()
	worker.servingCtx = serving
	worker.slots <- struct{}{}
	fixture.start.Context = serving
	started, err := worker.startClaimedTaskWith(fixture.start)
	require.NoError(t, err)
	require.True(t, started)
	stopped := make(chan string, 1)
	go func() { stopped <- worker.poll(serving) }()
	select {
	case reason := <-stopped:
		require.Equal(t, StopIdle, reason)
	case <-time.After(time.Minute):
		t.Fatal("the node did not stop when idle")
	}
	stopServing()
	worker.running.Wait()
	require.Len(t, fixture.logged.lines(t, "the task result could not be reported"), 1)
	held, err := fixture.authority.Held(t.Context())
	require.NoError(t, err)
	require.Len(t, held, 1, "the lease stays for the next start")
}

// TestServeEndsTheWatchOfFailedReturnsBeforeItWaitsForItsWork: Serve ends the
// serving context, which ends the watch, before it waits for the node's
// goroutines, so a node whose watch still holds a lease returns from Serve
// when it stops instead of waiting for the lease's finality.
func TestServeEndsTheWatchOfFailedReturnsBeforeItWaitsForItsWork(t *testing.T) {
	fixture := newFailedReturnFixture(t)
	worker := fixture.worker
	worker.IdleTimeout = failedReturnTestIdleTimeout
	lease := fixture.start.Held[0]
	// The store is prepared inside the poll loop, under Serve's serving
	// context: the lease is handed to the watch there, as a task's is.
	worker.PrepareStore = func(context.Context) error {
		worker.watchFailedReturn(&claimedTask{slotLease: lease, servingCtx: worker.servingCtx}, worker.Log)
		return nil
	}
	stopped := make(chan string, 1)
	go func() { stopped <- worker.Serve(t.Context()) }()
	select {
	case reason := <-stopped:
		require.Equal(t, StopIdle, reason)
	case <-time.After(time.Minute):
		t.Fatal("Serve waited for the watch of a lease whose finality is not signed")
	}
	require.Len(t, fixture.logged.lines(t, workerFailedReturnWaitMessage), 1, "the lease was watched")
	require.Len(t, fixture.logged.lines(t, workerFailedReturnStoppedMessage), 1, "the watch ended with Serve")
	held, err := fixture.authority.Held(t.Context())
	require.NoError(t, err)
	require.Len(t, held, 1, "the lease stays for the next start")
}

// TestAHungLedgerPassOfTheWatchDoesNotHoldTheNext: each pass of the watch is
// bounded as the start-up recovery is, so a read that hangs, here on the slot
// journal's lock, ends at that bound and the next pass settles the lease.
func TestAHungLedgerPassOfTheWatchDoesNotHoldTheNext(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.Chmod(root, 0o700))
	authority, err := OpenNodeSlotAuthority(t.Context(), root, "node-a", 1)
	require.NoError(t, err)
	lock, err := fsx.OpenLockFile(filepath.Join(authority.dir, nodeSlotLockFileName), nodeSlotPrivateFileMode)
	require.NoError(t, err)
	defer lock.Close()
	require.NoError(t, fsx.LockExclusive(t.Context(), clock.System{}, lock))
	logged := &lockedBuffer{}
	w := &Worker{Node: "node-a", NodeSlots: authority, TransferTimeout: failedReturnTestPassBound,
		Log: zerolog.New(logged).Level(zerolog.DebugLevel)}
	lease := NodeSlotLease{ID: "lease", Intent: NodeSlotIntent{Run: "run", Task: "pkg:build",
		Attempt: 1, Weight: 1, Recovery: &NodeSlotRecoveryLocator{Node: "node-a"}}}
	serving, stopServing := context.WithCancel(t.Context())
	defer stopServing()
	w.watchFailedReturn(&claimedTask{slotLease: lease, servingCtx: serving}, w.Log)
	require.Eventually(t, func() bool {
		return len(logged.lines(t, workerFailedReturnUnsettledMessage)) != 0
	}, time.Minute, 10*time.Millisecond, "the hung pass ends at its bound while the node serves")
	fsx.UnlockExclusive(lock)
	w.failedReturns.mu.Lock()
	w.failedReturns.notify()
	w.failedReturns.mu.Unlock()
	require.Eventually(t, func() bool {
		return len(logged.lines(t, workerFailedReturnSettledMessage)) != 0
	}, time.Minute, 10*time.Millisecond, "the next pass reads the journal, which holds no such lease")
	w.running.Wait()
}

// failedReturnTestPassBound bounds each pass of the watch in the test of a
// hung read: short, so the test does not wait for the default bound.
const failedReturnTestPassBound = 200 * time.Millisecond

// A lease an earlier process left held, which the start-up recovery could
// not settle, here because it could not read the lease's run at all, is
// handed to the watch once Serve has prepared its store: the node says so
// once, keeps serving, and its idle stop ends the watch with the lease
// durable for the next start.
func TestServeWatchesTheLeasesItsStartUpRecoveryLeftHeld(t *testing.T) {
	fixture := newFailedReturnFixture(t)
	worker := fixture.worker
	worker.IdleTimeout = failedReturnTestIdleTimeout
	worker.PrepareStore = func(context.Context) error { return nil }
	stopped := make(chan string, 1)
	go func() { stopped <- worker.Serve(t.Context()) }()
	select {
	case reason := <-stopped:
		require.Equal(t, StopIdle, reason)
	case <-time.After(time.Minute):
		t.Fatal("Serve waited for the watch of a lease an earlier process left held")
	}
	require.Len(t, fixture.logged.lines(t, workerRecoveredLeaseWatchMessage), 1, "the lease was watched")
	require.Len(t, fixture.logged.lines(t, workerRecoveredLeaseStoppedMessage), 1, "the watch ended with Serve")
	held, err := fixture.authority.Held(t.Context())
	require.NoError(t, err)
	require.Equal(t, fixture.start.Held, held, "the lease stays for the next start")
}

// A node that holds nothing after its start-up recovery runs no watch.
func TestANodeHoldingNothingRunsNoWatch(t *testing.T) {
	w := &Worker{Log: zerolog.Nop(), servingCtx: t.Context()}
	w.recoveredLeases = peerRecoveryLeases([]NodeSlotLease{{ID: "local", Intent: NodeSlotIntent{Run: "run", Task: "task"}}})
	w.watchRecoveredLeases()
	require.False(t, w.failedReturns.isRunning)
	require.Nil(t, w.recoveredLeases)
	w.running.Wait()
}

// recoveredLeaseRun is a one-node run whose node holds the lease of a
// claimed task and, handed over on its weight, a continuation's lease
// intent, as a node killed while it waited for the continuation's answer
// leaves them.
type recoveredLeaseRun struct {
	root         string
	worker       *Worker
	broker       *FirstNodeBroker
	finished     NodeSlotLease
	continuation NodeSlotLease
	// decide signs the finished task's success.
	decide func()
}

const (
	recoveredTestCapacity           = 2
	recoveredTestFinishedWeight     = 1
	recoveredTestContinuationWeight = 2
)

func newRecoveredLeaseRun(t *testing.T) *recoveredLeaseRun {
	ctx := t.Context()
	root := t.TempDir()
	require.NoError(t, os.Chmod(root, 0o700))
	authority, err := OpenNodeSlotAuthority(ctx, root, "node-a", recoveredTestCapacity)
	require.NoError(t, err)
	canonical, persist, binding, spec := newChoreographyLedgerFixtureWithSettings(t, choreographyLedgerFixtureSettings{
		AuthorityID: authority.AuthorityID(), AdmissionSeconds: choreographyTestAdmissionSeconds,
		Capacity: recoveredTestCapacity, Tasks: []ChoreographyTaskSpec{
			{Task: "pkg:build", Kind: KindBuild, Placement: PlacementOrchestrator,
				EligibleNodes: []string{"node-a"}, Weight: recoveredTestFinishedWeight},
			{Task: "pkg:test", Kind: KindBuild, Placement: PlacementOrchestrator,
				EligibleNodes: []string{"node-a"}, Weight: recoveredTestContinuationWeight}}})
	next := persist.tasks["pkg:test"]
	peer := canonical.second(t)
	brokerOptions := choreographyFixtureBrokerOptions(persist)
	brokerOptions.Members[0].AuthorityID = authority.AuthorityID()
	brokerOptions.Members[0].Capacity = recoveredTestCapacity
	brokerOptions.NodeCapacity["node-a"] = recoveredTestCapacity
	brokerOptions.Budgets["build"] = recoveredTestCapacity
	broker, err := RecoverFirstNodeBroker(ctx, brokerOptions)
	require.NoError(t, err)
	locator := func(task string, proposal ChoreographyClaimProposal) *NodeSlotRecoveryLocator {
		query, err := FormatClaimReceiptQuery(proposal)
		require.NoError(t, err)
		return &NodeSlotRecoveryLocator{Binding: binding, CanonicalEndpoint: canonical.endpoint,
			BootstrapOID: persist.opts.BootstrapOID, TaskBranch: FormatChoreographyTaskBranch(binding.Run, task),
			Kind: KindBuild, ExpectedTaskOID: proposal.ExpectedOID, GraphRootOID: persist.opts.GraphRootOID,
			TemplateDigest: proposal.TemplateDigest, ExpectedLedgerOID: proposal.ExpectedLedgerOID,
			ProposalDigest: query.ProposalDigest, Node: "node-a"}
	}
	claim := ChoreographyClaimProposal{ChoreographyRunBinding: binding, Task: spec.Task, Attempt: 1,
		Node: "node-a", Branch: spec.Branch, ExpectedOID: spec.ReservationOID,
		InputsDigest: spec.InputsDigest, PickupID: NewChoreographyPickupID(), ProposalID: "finished"}
	completeChoreographyFixtureClaim(t, persist, &claim)
	finished, acquired, err := authority.TryReserve(ctx, NodeSlotIntent{Run: binding.Run, Task: spec.Task,
		Attempt: 1, PickupID: claim.PickupID, Weight: recoveredTestFinishedWeight, Recovery: locator(spec.Task, claim)})
	require.NoError(t, err)
	require.True(t, acquired)
	accepted, err := broker.AcceptClaim(ctx, claim)
	require.NoError(t, err)
	require.True(t, accepted.Accepted)
	continuation := ChoreographyClaimProposal{ChoreographyRunBinding: binding, Task: next.Task, Attempt: 1,
		Node: "node-a", Branch: next.Branch, ExpectedOID: next.ReservationOID,
		PickupID: NewChoreographyPickupID(), Continuation: true, ProposalID: "continuation"}
	completeChoreographyFixtureClaim(t, persist, &continuation)
	successor, acquired, err := authority.TryReserveHandover(ctx, finished, NodeSlotIntent{Run: binding.Run,
		Task: next.Task, Attempt: 1, PickupID: continuation.PickupID, Weight: recoveredTestContinuationWeight,
		Recovery: locator(next.Task, continuation)})
	require.NoError(t, err)
	require.True(t, acquired)
	view, err := canonical.mailbox.OpenCarriedAssignment(ctx, accepted.AssignmentOID, 1<<20)
	require.NoError(t, err)
	return &recoveredLeaseRun{root: root, broker: broker, finished: finished, continuation: successor,
		worker: &Worker{Node: "node-a", Endpoint: canonical.endpoint, Mailbox: peer.mailbox, NodeSlots: authority,
			Report: NodeReport{Limits: TransferLimits{MaxManifestBytes: 1 << 20, MaxPackBytes: 1 << 20}},
			Log:    zerolog.Nop()},
		decide: func() {
			_, err := peer.mailbox.Reread(ctx, spec.Branch)
			require.NoError(t, err)
			prepared, pack := prepareChoreographyFixturePickupResult(t, peer, choreographyFixturePickupResult{
				Claim: claim, Accepted: accepted, ProposalID: "finished-result",
				Result: Result{Header: view.Assignment.Header, Assignment: accepted.OID, Status: StatusSucceeded}})
			receipt, err := broker.AcceptResult(ctx, prepared, pack)
			require.NoError(t, err)
			require.True(t, receipt.Accepted)
			require.NoError(t, broker.DecideAttempt(ctx, ChoreographyDecision{ChoreographyRunBinding: binding,
				Task: spec.Task, Branch: spec.Branch, Attempt: 1, Node: "node-a", ResultOID: receipt.OID, Succeeded: true}))
		}}
}

// restart drops the process's state, reopens the journal as a new process
// does and runs its start-up recovery.
func (r *recoveredLeaseRun) restart(t *testing.T) []NodeSlotLease {
	authority, err := OpenNodeSlotAuthority(t.Context(), r.root, "node-a", recoveredTestCapacity)
	require.NoError(t, err)
	r.worker.NodeSlots = authority
	require.NoError(t, r.worker.RecoverHeldNodeSlots(t.Context()))
	held, err := authority.Held(t.Context())
	require.NoError(t, err)
	return held
}

// tick stands in for the watch's 15-second cadence.
func (r *recoveredLeaseRun) tick() {
	r.worker.failedReturns.mu.Lock()
	r.worker.failedReturns.notify()
	r.worker.failedReturns.mu.Unlock()
}

// A node killed while it waited for its continuation's answer restarts with
// the finished task's lease and the continuation's intent, neither settled
// yet. The watch releases each while the node serves, with no second
// restart: the intent once the run's fence is signed, the finished task's
// lease once its attempt's finality is. Then nothing is left to watch and the
// watch ends.
func TestTheWatchReleasesRecoveredLeasesOnceTheirFinalityOrFenceIsSigned(t *testing.T) {
	ctx := t.Context()
	run := newRecoveredLeaseRun(t)
	held := run.restart(t)
	require.ElementsMatch(t, []NodeSlotLease{run.finished, run.continuation}, held, "nothing settles either yet")
	logged := &lockedBuffer{}
	run.worker.Log = zerolog.New(logged).Level(zerolog.InfoLevel)
	serving, stopServing := context.WithCancel(ctx)
	defer stopServing()
	run.worker.servingCtx = serving
	run.worker.recoveredLeases = peerRecoveryLeases(held)
	run.worker.watchRecoveredLeases()
	require.True(t, run.worker.failedReturns.isRunning)
	settled := func(count int) {
		require.Eventually(t, func() bool {
			return len(logged.lines(t, workerRecoveredLeaseSettledMessage)) == count
		}, time.Minute, 10*time.Millisecond)
	}

	_, err := run.broker.StopClaims(ctx)
	require.NoError(t, err)
	run.tick()
	settled(1)
	held, err = run.worker.NodeSlots.Held(ctx)
	require.NoError(t, err)
	require.Equal(t, []NodeSlotLease{run.finished}, held, "the fence releases the continuation's intent")

	run.decide()
	run.tick()
	settled(2)
	held, err = run.worker.NodeSlots.Held(ctx)
	require.NoError(t, err)
	require.Empty(t, held, "the finality releases the finished task's lease")
	run.worker.running.Wait()
	require.False(t, run.worker.failedReturns.isRunning, "with nothing left the watch ended")
	require.Empty(t, logged.lines(t, workerRecoveredLeaseStoppedMessage))
}
