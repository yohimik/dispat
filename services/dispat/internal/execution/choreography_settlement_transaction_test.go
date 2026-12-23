// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const settlementTransactionQuietPeriod = 200 * time.Millisecond

// settlementTransactionFixture is a run of a build and a consumer the first
// node prepares ahead. The build's Result is accepted and decided (T1); its
// package settlement is next.
type settlementTransactionFixture struct {
	resultSettlementFixture
	carrierOID      string
	captures        *atomic.Int32
	pendingCaptures *atomic.Int32
	// predecessors is what the first node's binding resolution names as
	// the consumer's predecessor results.
	predecessors *atomic.Value
	// heldResult and heldPack are the build's Result while it is held.
	heldResult ChoreographyResultProposal
	heldPack   *os.File
	// reads records the reads of the branches a test watches; it wraps the
	// remote before any goroutine of the fixture can read it.
	reads *receiptBranchReads
	// remote is the mailbox's remote, which a test replaces through it while
	// the fixture's preparer may be reading the mailbox.
	remote *swappableRemote
	// stopPreparation ends the fixture's preparer and waits for it, for a
	// test whose outcome depends on no preparation being written.
	stopPreparation func()
}

// swappableRemote is a remote a test replaces while another goroutine uses
// it: the replacement is atomic, so each call goes to the remote before it or
// to the one after it, never to a half-written field.
type swappableRemote struct {
	current atomic.Pointer[swappedRemote]
}

type swappedRemote struct{ transportx }

func newSwappableRemote(remote transportx) *swappableRemote {
	s := &swappableRemote{}
	s.use(remote)
	return s
}

// load is the remote the calls now go to.
func (s *swappableRemote) load() transportx { return s.current.Load().transportx }

// use sends every later call to remote.
func (s *swappableRemote) use(remote transportx) { s.current.Store(&swappedRemote{remote}) }

func (s *swappableRemote) PushCreate(ctx context.Context, remote, oid, branch string) error {
	return s.load().PushCreate(ctx, remote, oid, branch)
}

func (s *swappableRemote) PushCreateAtomic(ctx context.Context, remote string, refs []gitx.CreateRef) error {
	return s.load().PushCreateAtomic(ctx, remote, refs)
}

func (s *swappableRemote) PushAdvance(ctx context.Context, remote, oid, branch, expectedOld string) error {
	return s.load().PushAdvance(ctx, remote, oid, branch, expectedOld)
}

func (s *swappableRemote) PushAtomicAdvances(ctx context.Context, remote string,
	refs []gitx.BranchAdvance) error {
	return s.load().PushAtomicAdvances(ctx, remote, refs)
}

func (s *swappableRemote) ListRemoteHeads(ctx context.Context, remote, pattern string) ([]gitx.RemoteHead, error) {
	return s.load().ListRemoteHeads(ctx, remote, pattern)
}

func (s *swappableRemote) ListRemoteHeadsExact(ctx context.Context, remote string,
	branches []string) ([]gitx.RemoteHead, error) {
	return s.load().ListRemoteHeadsExact(ctx, remote, branches)
}

func (s *swappableRemote) FetchRefs(ctx context.Context, remote string, branches []string) error {
	return s.load().FetchRefs(ctx, remote, branches)
}

func (s *swappableRemote) DeleteRemoteBranchesLease(ctx context.Context, remote string,
	leases []gitx.BranchLease) ([]gitx.BranchOutcome, error) {
	return s.load().DeleteRemoteBranchesLease(ctx, remote, leases)
}

func (s *swappableRemote) DeleteLocalTransportRefs(ctx context.Context, branches []string) error {
	return s.load().DeleteLocalTransportRefs(ctx, branches)
}

func (s *swappableRemote) ResolveFetchedCommit(ctx context.Context, localRef, wantOID string, maxDepth int) error {
	return s.load().ResolveFetchedCommit(ctx, localRef, wantOID, maxDepth)
}

func (s *swappableRemote) ResolveFetchedCommitTip(ctx context.Context, localRef, wantOID string,
	maxDepth int) (string, error) {
	return s.load().ResolveFetchedCommitTip(ctx, localRef, wantOID, maxDepth)
}

func (s *swappableRemote) ResolveCommit(ctx context.Context, rev string) (string, error) {
	return s.load().ResolveCommit(ctx, rev)
}

func newSettlementTransactionFixture(t *testing.T) settlementTransactionFixture {
	t.Helper()
	return newSettlementTransactionFixtureOf(t, []ChoreographyTaskSpec{{Task: "core:build", Package: "core"},
		{Task: "consumer:build", Package: "consumer",
			Predecessors: []string{"core:build"}, NeedsPreparedInput: true}})
}

// newSettlementTransactionFixtureOf is the fixture over other tasks: the
// first is the build, the second its consumer.
func newSettlementTransactionFixtureOf(t *testing.T, tasks []ChoreographyTaskSpec) settlementTransactionFixture {
	t.Helper()
	return newSettlementTransactionFixtureWith(t, tasks, settlementResultAccepted)
}

// settlementResultHeld leaves the build's Result prepared but unsubmitted,
// for the test to submit through the first node's entry.
const (
	settlementResultAccepted = false
	settlementResultHeld     = true
)

func newSettlementTransactionFixtureWith(t *testing.T, tasks []ChoreographyTaskSpec,
	isResultHeld bool) settlementTransactionFixture {
	t.Helper()
	return newSettlementTransactionFixtureFrom(t, settlementFixtureSettings{tasks: tasks, isResultHeld: isResultHeld})
}

// settlementFixtureSettings is the settlement fixture beyond its tasks: the
// first node's options as a test changes them, and the claims a test has
// admitted before the build's.
type settlementFixtureSettings struct {
	tasks            []ChoreographyTaskSpec
	isResultHeld     bool
	adjustOptions    func(*FirstNodeBrokerOptions)
	beforeBuildClaim func(*FirstNodeBroker, *GitChoreographyPersist)
}

func newSettlementTransactionFixtureFrom(t *testing.T, settings settlementFixtureSettings) settlementTransactionFixture {
	t.Helper()
	tasks, isResultHeld := settings.tasks, settings.isResultHeld
	fixture, persist, binding, build := newChoreographyLedgerFixtureWithSettings(t, choreographyLedgerFixtureSettings{
		AuthorityID: "0123456789abcdef0123456789abcdef", AdmissionSeconds: choreographyTestAdmissionSeconds,
		Protocol: ChoreographyDependencyScopedProtocolVersion, Tasks: tasks})
	reads := &receiptBranchReads{transportx: fixture.mailbox.remote}
	remote := newSwappableRemote(reads)
	fixture.mailbox.remote = remote
	consumer := persist.opts.Tasks[1]
	carrierOID, err := fixture.mailbox.PrepareChoreographyPreparedCarrier(t.Context(),
		ChoreographyPreparedCarrier{ChoreographyRunBinding: binding, GraphRootOID: persist.opts.GraphRootOID,
			Task: consumer.Task, TemplateDigest: consumer.TemplateDigest, PredecessorResultOIDs: []string{},
			Bindings: ChoreographyTaskBindings{Repositories: []AssignmentRepository{{
				Name: "repo", Path: ".", Snapshot: persist.opts.BootstrapOID}}}},
		choreographyFixtureDefaultPackBytes)
	require.NoError(t, err)
	captures, pendingCaptures := &atomic.Int32{}, &atomic.Int32{}
	// predecessors is the build's signed Result identity once its terminal
	// is written, as the first node's binding resolution names it.
	predecessors := &atomic.Value{}
	predecessors.Store([]string(nil))
	opts := choreographyFixtureBrokerOptions(persist)
	opts.OutcomePolicy = preparedBrokerPolicy{}
	opts.ResolveBindings = func(ctx context.Context, task, _ string) (ChoreographyTaskBindings, error) {
		if task != consumer.Task {
			return ChoreographyTaskBindings{}, nil
		}
		captures.Add(1)
		if _, found := findChoreographyPendingSettlement(ctx); found {
			pendingCaptures.Add(1)
		}
		return ChoreographyTaskBindings{PreparedInputOID: carrierOID,
			PredecessorResultOIDs: predecessors.Load().([]string)}, nil
	}
	if settings.adjustOptions != nil {
		settings.adjustOptions(&opts)
	}
	broker, err := RecoverFirstNodeBroker(t.Context(), opts)
	require.NoError(t, err)
	if settings.beforeBuildClaim != nil {
		settings.beforeBuildClaim(broker, persist)
	}
	proposal := ChoreographyClaimProposal{ChoreographyRunBinding: binding,
		Task: build.Task, Attempt: 1, Node: "node-a", Branch: build.Branch,
		ExpectedOID: build.ReservationOID, InputsDigest: build.InputsDigest,
		PickupID: NewChoreographyPickupID(), ProposalID: "settlement-claim"}
	completeChoreographyFixtureClaim(t, persist, &proposal)
	claim, err := broker.AcceptClaim(t.Context(), proposal)
	require.NoError(t, err)
	require.True(t, claim.Accepted)
	f := settlementTransactionFixture{resultSettlementFixture: resultSettlementFixture{fixture: fixture,
		persist: persist, broker: broker, opts: opts, binding: binding, build: build,
		consumer: consumer, claim: claim, proposal: proposal},
		carrierOID: carrierOID, captures: captures, pendingCaptures: pendingCaptures, predecessors: predecessors,
		reads: reads, remote: remote}
	t.Cleanup(broker.RegisterResultValidator(build.Task, func(Result) error { return nil }))
	if isResultHeld {
		f.heldResult, f.heldPack = prepareChoreographyFixturePickupResult(t, fixture,
			choreographyFixturePickupResult{Claim: proposal, Accepted: claim,
				Result: Result{Header: Header{Protocol: ChoreographyProtocolVersion, Kind: build.Kind,
					Run: binding.Run, Generation: binding.Generation, PlanDigest: binding.PlanDigest,
					Task: build.Task, Attempt: 1, Node: "node-a", Branch: build.Branch},
					Assignment: claim.OID, Status: StatusSucceeded},
				ProposalID: "settlement-transaction-result"})
		f.stopPreparation = startReadyPreparation(t, broker)
		return f
	}
	acceptPackageFixtureResult(t, fixture, broker, binding, build, claim, proposal,
		"settlement-transaction-result", StatusSucceeded)
	require.True(t, broker.tasks[build.Task].pendingPackageSettlement)
	f.noteBuildTerminal()
	f.stopPreparation = startReadyPreparation(t, broker)
	f.awaitPreparation(t)
	return f
}

// noteBuildTerminal names the build's signed Result identity, once its
// terminal is written, as the first node's binding resolution names it.
func (f settlementTransactionFixture) noteBuildTerminal() {
	f.broker.mu.Lock()
	defer f.broker.mu.Unlock()
	parent := f.broker.tasks[f.build.Task]
	f.predecessors.Store([]string{choreographyPredecessorIdentity(parent.resultOutputOID, parent.tip)})
}

func (f settlementTransactionFixture) awaitPreparation(t *testing.T) {
	t.Helper()
	require.Eventually(t, func() bool {
		f.broker.mu.Lock()
		defer f.broker.mu.Unlock()
		return f.broker.preparation != nil
	}, readyPreparationTestBound, readyPreparationTestPoll)
}

func (f settlementTransactionFixture) settle(t *testing.T) error {
	t.Helper()
	return f.broker.SettleTaskPackage(t.Context(), ChoreographyTaskPackageSettlement{
		TaskID: f.build.Task, PackageOutcome: resultSettlementBuiltOutcome})
}

// pendingPush is the first node's pending ledger push, read under the
// persist's lock, since the fixture's preparer writes the ledger too.
func (f settlementTransactionFixture) pendingPush() *choreographyAtomicPush {
	f.persist.mu.Lock()
	defer f.persist.mu.Unlock()
	return f.persist.pending
}

func (f settlementTransactionFixture) frameReadyCount() int {
	f.persist.mu.Lock()
	defer f.persist.mu.Unlock()
	count := 0
	for _, event := range f.persist.events {
		if event.Kind == ChoreographyFrameReady && event.Task == f.consumer.Task {
			count++
		}
	}
	return count
}

// TestSettlementTransactionWritesSettlementAndPreparationInOnePush: the
// settlement and the preparation of the consumer it makes ready land in one
// push, in that order. The preparer does not prepare the consumer again, and
// a restarted first node replays the same prepared state.
func TestSettlementTransactionWritesSettlementAndPreparationInOnePush(t *testing.T) {
	f := newSettlementTransactionFixture(t)
	counter := &ledgerChainCountingTransport{transportx: f.remote.load()}
	f.remote.use(counter)
	require.NoError(t, f.settle(t))
	require.Len(t, counter.pushes, 1, "settlement and preparation share one push")
	events := f.lastEvents(2)
	require.Equal(t, ChoreographyTaskPackageSettled, events[0].Kind)
	require.Equal(t, f.build.Task, events[0].Task)
	require.Equal(t, ChoreographyFrameReady, events[1].Kind)
	require.Equal(t, f.consumer.Task, events[1].Task)
	require.Equal(t, f.carrierOID, events[1].PreparedInputOID)
	require.Equal(t, int32(1), f.pendingCaptures.Load(), "the capture reads the settlement as signed")

	f.broker.mu.Lock()
	consumer := f.broker.tasks[f.consumer.Task]
	require.Zero(t, consumer.remaining)
	require.True(t, consumer.frameReady)
	require.Equal(t, f.carrierOID, consumer.preparedInputOID)
	f.broker.mu.Unlock()
	time.Sleep(settlementTransactionQuietPeriod)
	require.Equal(t, 1, f.frameReadyCount(), "the preparer skips a task its settlement prepared")
	require.Equal(t, int32(1), f.captures.Load())

	restarted, err := NewGitChoreographyPersist(f.persist.opts)
	require.NoError(t, err)
	f.opts.Persist = restarted
	cold, err := RecoverFirstNodeBroker(t.Context(), f.opts)
	require.NoError(t, err)
	require.True(t, cold.tasks[f.consumer.Task].frameReady)
	require.Equal(t, f.carrierOID, cold.tasks[f.consumer.Task].preparedInputOID)
	require.False(t, cold.tasks[f.build.Task].pendingPackageSettlement)
}

// TestSettlementTransactionReplaysAsTheSameEventsWrittenSingly: a reader of
// the transaction sees exactly the events the settlement and the preparation
// would have written one by one.
func TestSettlementTransactionReplaysAsTheSameEventsWrittenSingly(t *testing.T) {
	f := newSettlementTransactionFixture(t)
	copyEndpoint := filepath.Join(t.TempDir(), "single.git")
	out, err := exec.Command("cp", "-a", f.fixture.endpoint, copyEndpoint).CombinedOutput()
	require.NoError(t, err, "%s", out)
	require.NoError(t, f.settle(t))
	settled, prepared := f.lastEvents(2)[0], f.lastEvents(2)[1]
	require.Equal(t, ChoreographyTaskPackageSettled, settled.Kind)
	require.Equal(t, ChoreographyFrameReady, prepared.Kind)

	singleOpts := f.persist.opts
	singleOpts.Mailbox = NewGitMailbox(copyEndpoint, f.fixture.git, f.fixture.signer, zerolog.Nop())
	single, err := NewGitChoreographyPersist(singleOpts)
	require.NoError(t, err)
	require.NoError(t, single.PersistTaskPackageSettlement(t.Context(), ChoreographyTaskPackageSettlement{
		TaskID: settled.Task, TerminalOID: settled.TaskOID, PackageOutcome: settled.PackageOutcome}))
	require.NoError(t, single.PersistFrameReady(t.Context(), ChoreographyFrameReadyRequest{
		TaskID: prepared.Task, Attempt: prepared.Attempt, TaskOID: prepared.TaskOID,
		PreparedInputOID: prepared.PreparedInputOID, InputsDigest: prepared.InputsDigest}))

	chain := ledgerChainFixture{fixture: f.fixture}
	chained := chain.coldEvents(t, f.persist.opts)
	written := chain.coldEvents(t, singleOpts)
	require.Len(t, chained, len(written))
	for i := range chained {
		chained[i].LedgerOID, written[i].LedgerOID = "", ""
	}
	require.Equal(t, written, chained)
	coldOpts := f.opts
	coldOpts.Persist = single
	cold, err := RecoverFirstNodeBroker(t.Context(), coldOpts)
	require.NoError(t, err)
	require.True(t, cold.tasks[f.consumer.Task].frameReady)
}

// TestSettlementTransactionFallsBackToSingleWritesWhenRefused: a remote that
// refuses a ledger update of more than one commit still gets the settlement
// alone, and the preparer then prepares the consumer with its own event.
func TestSettlementTransactionFallsBackToSingleWritesWhenRefused(t *testing.T) {
	f := newSettlementTransactionFixture(t)
	hook := "#!/bin/sh\n" +
		"while read old new ref; do\n" +
		"  case \"$ref\" in refs/heads/dispat-ledger-*)\n" +
		"    if [ \"$(git rev-list --count --first-parent \"$old..$new\")\" -gt 1 ]; then\n" +
		"      printf '%s\\n' 'pre-receive hook declined a transaction' >&2\n" +
		"      exit 1\n" +
		"    fi;;\n" +
		"  esac\n" +
		"done\n"
	hookPath := filepath.Join(f.fixture.endpoint, "hooks", "pre-receive")
	require.NoError(t, os.WriteFile(hookPath, []byte(hook), choreographyRefusalHookFileMode))
	require.NoError(t, f.settle(t))
	require.Nil(t, f.pendingPush())
	require.Eventually(t, func() bool { return f.frameReadyCount() == 1 },
		readyPreparationTestBound, readyPreparationTestPoll, "the preparer prepares the consumer")
	f.persist.mu.Lock()
	var kinds []ChoreographyEventKind
	for _, event := range f.persist.events[len(f.persist.events)-2:] {
		kinds = append(kinds, event.Kind)
	}
	f.persist.mu.Unlock()
	require.Equal(t, []ChoreographyEventKind{ChoreographyTaskPackageSettled, ChoreographyFrameReady}, kinds)
}

// TestSettlementTransactionWithALostReplyStaysPending: a push whose outcome
// is unknown releases no edge; the retry pushes the same transaction, which
// then settles the package and prepares the consumer exactly once.
func TestSettlementTransactionWithALostReplyStaysPending(t *testing.T) {
	f := newSettlementTransactionFixture(t)
	original := f.remote.load()
	f.remote.use(&choreographyAtomicUnknownTransport{transportx: original, always: true})
	require.ErrorIs(t, f.settle(t), errChoreographyAtomicUnresolved)
	held := f.pendingPush()
	require.Len(t, held.mutations, 2, "the whole transaction stays pending")
	pending := held.newLedger()
	f.broker.mu.Lock()
	require.Equal(t, 1, f.broker.tasks[f.consumer.Task].remaining)
	require.True(t, f.broker.tasks[f.build.Task].pendingPackageSettlement)
	f.broker.mu.Unlock()

	f.remote.use(original)
	require.NoError(t, f.settle(t))
	require.Nil(t, f.pendingPush())
	require.Equal(t, pending, remoteChoreographyOID(t, f.fixture, f.persist.opts.Ledger.Branch),
		"the retry pushes the same commits")
	require.Equal(t, 1, f.frameReadyCount())
	f.broker.mu.Lock()
	require.True(t, f.broker.tasks[f.consumer.Task].frameReady)
	require.False(t, f.broker.tasks[f.build.Task].pendingPackageSettlement)
	f.broker.mu.Unlock()
}

// continuationProposal is node-a's claim of the consumer, bound to the ledger
// head before the settlement transaction, with the prepared input bound.
func (f settlementTransactionFixture) continuationProposal(t *testing.T) ChoreographyClaimProposal {
	t.Helper()
	proposal := ChoreographyClaimProposal{ChoreographyRunBinding: f.binding, Task: f.consumer.Task,
		Attempt: 1, Node: "node-a", Branch: f.consumer.Branch, ExpectedOID: f.consumer.ReservationOID,
		PickupID: NewChoreographyPickupID(), ProposalID: "continuation", Continuation: true}
	completeChoreographyFixtureClaim(t, f.persist, &proposal)
	proposal.Bindings, proposal.BindingsDigest = ChoreographyTaskBindings{}, ""
	f.broker.mu.Lock()
	buildTip := f.broker.tasks[f.build.Task].tip
	f.broker.mu.Unlock()
	var err error
	proposal.boundInputsDigest, err = ChoreographyReadyInputsDigest(f.binding, f.consumer.Task,
		[]ChoreographyInputFinality{{Task: f.build.Task, OID: buildTip, Succeeded: true}})
	require.NoError(t, err)
	proposal.resolvedBindings = &ChoreographyTaskBindings{PreparedInputOID: f.carrierOID}
	require.NoError(t, proposal.validate())
	return proposal
}

// TestSettlementTransactionEndsWithAContinuationThatNamesIt: a continuation
// claim rides as the last event of its settlement transaction, in the same
// push, and names the transaction's first event. A cold reader accepts it
// although the transaction's own preparation of the claimed task follows the
// claim's bound position.
func TestSettlementTransactionEndsWithAContinuationThatNamesIt(t *testing.T) {
	f := newSettlementTransactionFixture(t)
	proposal := f.continuationProposal(t)
	f.broker.mu.Lock()
	terminal := f.broker.tasks[f.build.Task].tip
	inputs, err := f.broker.readyInputsDigest(f.broker.tasks[f.consumer.Task])
	f.broker.mu.Unlock()
	require.NoError(t, err)
	counter := &ledgerChainCountingTransport{transportx: f.remote.load()}
	f.remote.use(counter)
	receipt, err := f.persist.PersistTaskPackageSettlementTransaction(t.Context(), ChoreographySettlementTransaction{
		Settlement: ChoreographyTaskPackageSettlement{TaskID: f.build.Task, TerminalOID: terminal,
			PackageOutcome: resultSettlementBuiltOutcome},
		Preparations: []ChoreographyFrameReadyRequest{{TaskID: f.consumer.Task, Attempt: 1,
			TaskOID: f.consumer.ReservationOID, PreparedInputOID: f.carrierOID, InputsDigest: inputs}},
		Continuation: &proposal})
	require.NoError(t, err)
	require.True(t, receipt.Accepted, "%+v", receipt)
	require.Len(t, counter.pushes, 1)
	events := f.lastEvents(3)
	require.Equal(t, ChoreographyTaskPackageSettled, events[0].Kind)
	require.Equal(t, ChoreographyFrameReady, events[1].Kind)
	require.Equal(t, ChoreographyClaimAccepted, events[2].Kind)
	require.Equal(t, events[0].LedgerOID, events[2].SettlementLedgerOID)
	require.Equal(t, receipt.Cursor.Sequence, events[2].Sequence)

	chain := ledgerChainFixture{fixture: f.fixture}
	cold := chain.coldEvents(t, f.persist.opts)
	require.Equal(t, ChoreographyClaimAccepted, cold[len(cold)-1].Kind)
	restarted, err := NewGitChoreographyPersist(f.persist.opts)
	require.NoError(t, err)
	f.opts.Persist = restarted
	broker, err := RecoverFirstNodeBroker(t.Context(), f.opts)
	require.NoError(t, err)
	require.NotEmpty(t, broker.tasks[f.consumer.Task].claim)
}

// TestSettlementTransactionRefusesAContinuationItCannotWrite: a continuation
// of a task the transaction does not prepare and that was not prepared
// earlier, one that binds another prepared input, and one whose transaction
// the remote refuses are all refused; the settlement is written without it.
func TestSettlementTransactionRefusesAContinuationItCannotWrite(t *testing.T) {
	for _, row := range []struct {
		name        string
		isPrepared  bool
		isTampered  bool
		isRefused   bool
		eventsAfter []ChoreographyEventKind
	}{
		{name: "not prepared", eventsAfter: []ChoreographyEventKind{ChoreographyTaskPackageSettled}},
		{name: "another prepared input", isPrepared: true, isTampered: true,
			eventsAfter: []ChoreographyEventKind{ChoreographyTaskPackageSettled, ChoreographyFrameReady}},
		{name: "transaction refused", isPrepared: true, isRefused: true,
			eventsAfter: []ChoreographyEventKind{ChoreographyTaskPackageSettled}},
	} {
		t.Run(row.name, func(t *testing.T) {
			f := newSettlementTransactionFixture(t)
			proposal := f.continuationProposal(t)
			if row.isTampered {
				proposal.resolvedBindings = &ChoreographyTaskBindings{PreparedInputOID: f.persist.opts.BootstrapOID}
			}
			if row.isRefused {
				hook := "#!/bin/sh\nwhile read old new ref; do\n  case \"$ref\" in refs/heads/dispat-ledger-*)\n" +
					"    if [ \"$(git rev-list --count --first-parent \"$old..$new\")\" -gt 1 ]; then exit 1; fi;;\n" +
					"  esac\ndone\n"
				require.NoError(t, os.WriteFile(filepath.Join(f.fixture.endpoint, "hooks", "pre-receive"),
					[]byte(hook), choreographyRefusalHookFileMode))
			}
			f.broker.mu.Lock()
			terminal := f.broker.tasks[f.build.Task].tip
			inputs, err := f.broker.readyInputsDigest(f.broker.tasks[f.consumer.Task])
			f.broker.mu.Unlock()
			require.NoError(t, err)
			transaction := ChoreographySettlementTransaction{Continuation: &proposal,
				Settlement: ChoreographyTaskPackageSettlement{TaskID: f.build.Task, TerminalOID: terminal,
					PackageOutcome: resultSettlementBuiltOutcome}}
			if row.isPrepared {
				transaction.Preparations = []ChoreographyFrameReadyRequest{{TaskID: f.consumer.Task, Attempt: 1,
					TaskOID: f.consumer.ReservationOID, PreparedInputOID: f.carrierOID, InputsDigest: inputs}}
			}
			before := len(f.persist.events)
			receipt, err := f.persist.PersistTaskPackageSettlementTransaction(t.Context(), transaction)
			require.NoError(t, err)
			require.False(t, receipt.Accepted)
			require.Equal(t, ChoreographyRefusalNotReady, receipt.RefusalReason)
			var kinds []ChoreographyEventKind
			for _, event := range f.persist.events[before:] {
				kinds = append(kinds, event.Kind)
			}
			require.Equal(t, row.eventsAfter, kinds)
		})
	}
}
