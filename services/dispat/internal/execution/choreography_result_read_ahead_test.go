// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// readAheadTestTimeout bounds a read ahead on a loaded machine.
const readAheadTestTimeout = 30 * time.Second

const (
	readAheadTestPoll = 5 * time.Millisecond
	// readAheadTestAnswersCount is more than any test's read aheads answer.
	readAheadTestAnswersCount = 16
	readAheadTestRepeatsCount = 3
)

// gitCommandLog keeps the trace lines of a store, to count its git commands.
type gitCommandLog struct {
	mu    sync.Mutex
	lines bytes.Buffer
}

func (l *gitCommandLog) Write(line []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lines.Write(line)
}

func (l *gitCommandLog) count(text string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return bytes.Count(l.lines.Bytes(), []byte(text))
}

const (
	readAheadUnpackCommand  = `"index-pack"`
	readAheadOfferedPayload = "result.pack"
)

// observedReadAhead is the ledger persistence, telling what a read ahead does
// and letting a test act inside it.
type observedReadAhead struct {
	*GitChoreographyPersist
	// claims and unpacked receive the answers a read ahead got.
	claims, unpacked chan bool
	// unpack and warm replace the two halves of a read ahead when set.
	unpack func(context.Context, ChoreographyResultProposal, *os.File) (bool, error)
	warm   func(context.Context)
}

func (o *observedReadAhead) claimResultReadAhead(p ChoreographyResultProposal) bool {
	isClaimed := o.GitChoreographyPersist.claimResultReadAhead(p)
	o.claims <- isClaimed
	return isClaimed
}

func (o *observedReadAhead) unpackResultAhead(ctx context.Context, p ChoreographyResultProposal,
	payload *os.File) (bool, error) {
	unpack := o.GitChoreographyPersist.unpackResultAhead
	if o.unpack != nil {
		unpack = o.unpack
	}
	isUnpacked, err := unpack(ctx, p, payload)
	o.unpacked <- isUnpacked
	return isUnpacked, err
}

func (o *observedReadAhead) warmResultReads(ctx context.Context, p ChoreographyResultProposal) {
	if o.warm != nil {
		o.warm(ctx)
		return
	}
	o.GitChoreographyPersist.warmResultReads(ctx, p)
}

type readAheadFixture struct {
	settlementTransactionFixture
	commands *gitCommandLog
	log      *gitCommandLog
	observed *observedReadAhead
}

func newReadAheadFixture(t *testing.T, more ...ChoreographyTaskSpec) readAheadFixture {
	t.Helper()
	f := readAheadFixture{commands: &gitCommandLog{}, log: &gitCommandLog{}}
	f.settlementTransactionFixture = newSettlementTransactionFixtureFrom(t, settlementFixtureSettings{
		tasks: append([]ChoreographyTaskSpec{{Task: "core:build", Package: "core"},
			{Task: "consumer:build", Package: "consumer", Predecessors: []string{"core:build"}, NeedsPreparedInput: true}},
			more...),
		isResultHeld: true,
		adjustOptions: func(opts *FirstNodeBrokerOptions) {
			persist := opts.Persist.(*GitChoreographyPersist)
			persist.opts.Mailbox.plumbing.Log = zerolog.New(f.commands).Level(zerolog.TraceLevel)
			opts.Log = zerolog.New(f.log).Level(zerolog.DebugLevel)
			f.observed = &observedReadAhead{GitChoreographyPersist: persist,
				claims: make(chan bool, readAheadTestAnswersCount), unpacked: make(chan bool, readAheadTestAnswersCount)}
			opts.Persist = f.observed
		}})
	return f
}

func awaitReadAheadAnswer(t *testing.T, answers <-chan bool) bool {
	t.Helper()
	select {
	case answer := <-answers:
		return answer
	case <-time.After(readAheadTestTimeout):
		require.Fail(t, "the Result was not read ahead of its turn")
		return false
	}
}

func (f readAheadFixture) unpacks() int { return f.commands.count(readAheadUnpackCommand) }

// requireNoReadAheadLeft fails when a request left its mark or its token.
func (f readAheadFixture) requireNoReadAheadLeft(t *testing.T) {
	t.Helper()
	f.persist.mu.Lock()
	defer f.persist.mu.Unlock()
	require.Empty(t, f.persist.readingAhead)
	require.Empty(t, f.broker.readAheadTokens)
}

// holdTurn takes the broker's turn, and answers how to give it back.
func (f readAheadFixture) holdTurn(t *testing.T) func() {
	t.Helper()
	f.broker.mu.Lock()
	giveTurn := sync.OnceFunc(f.broker.mu.Unlock)
	t.Cleanup(giveTurn)
	return giveTurn
}

type readAheadAnswer struct {
	receipt ChoreographyReceipt
	err     error
}

// submit sends a Result to the first node and answers where its receipt comes.
func (f readAheadFixture) submit(ctx context.Context, p ChoreographyResultProposal, payload *os.File) <-chan readAheadAnswer {
	answered := make(chan readAheadAnswer, 1)
	go func() {
		receipt, err := f.broker.AcceptResult(ctx, p, payload)
		answered <- readAheadAnswer{receipt, err}
	}()
	return answered
}

func requireAccepted(t *testing.T, answered <-chan readAheadAnswer) {
	t.Helper()
	select {
	case answer := <-answered:
		require.NoError(t, answer.err)
		require.True(t, answer.receipt.Accepted)
	case <-time.After(readAheadTestTimeout):
		require.Fail(t, "the Result was not answered")
	}
}

// writePayload spools other bytes as the pack of a Result.
func writePayload(t *testing.T, content []byte) *os.File {
	t.Helper()
	path := filepath.Join(t.TempDir(), readAheadOfferedPayload)
	require.NoError(t, os.WriteFile(path, content, 0o600))
	file, err := os.Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = file.Close() })
	return file
}

// TestResultIsUnpackedWhileAnotherDecisionHoldsTheTurn: a Result that arrives
// while the first node decides something else is unpacked and read meanwhile,
// is not accepted before its turn, and is unpacked once.
func TestResultIsUnpackedWhileAnotherDecisionHoldsTheTurn(t *testing.T) {
	f := newReadAheadFixture(t)
	giveTurn := f.holdTurn(t)
	answered := f.submit(t.Context(), f.heldResult, f.heldPayload(t))
	assert.True(t, awaitReadAheadAnswer(t, f.observed.unpacked))
	select {
	case <-answered:
		require.Fail(t, "the Result was decided outside its turn")
	default:
	}
	assert.Equal(t, 1, f.unpacks())
	giveTurn()

	requireAccepted(t, answered)
	assert.Equal(t, 1, f.unpacks(), "its turn does not unpack the same bytes again")
	f.requireNoReadAheadLeft(t)
}

// TestOneResultIsReadAheadByOneRequest: requests that repeat a Result while
// the first of them waits for its turn unpack nothing, also after the first
// one's unpacking ended, and all of them get the one receipt.
func TestOneResultIsReadAheadByOneRequest(t *testing.T) {
	f := newReadAheadFixture(t)
	giveTurn := f.holdTurn(t)
	answers := []<-chan readAheadAnswer{f.submit(t.Context(), f.heldResult, f.heldPayload(t))}
	require.True(t, awaitReadAheadAnswer(t, f.observed.claims))
	require.True(t, awaitReadAheadAnswer(t, f.observed.unpacked))
	for range readAheadTestRepeatsCount {
		require.Eventually(t, func() bool { return len(f.broker.readAheadTokens) == 0 },
			readAheadTestTimeout, readAheadTestPoll)
		answers = append(answers, f.submit(t.Context(), f.heldResult, f.heldPayload(t)))
		assert.False(t, awaitReadAheadAnswer(t, f.observed.claims), "another request reads this Result ahead")
	}
	giveTurn()

	for _, answered := range answers {
		requireAccepted(t, answered)
	}
	assert.Equal(t, 1, f.unpacks())
	f.requireNoReadAheadLeft(t)
}

// TestResultsBeyondTheReadAheadLimitAreLeftToTheirTurn: while as many Results
// as the limit allows are being read ahead, another one is not, and its turn
// unpacks it.
func TestResultsBeyondTheReadAheadLimitAreLeftToTheirTurn(t *testing.T) {
	f := newReadAheadFixture(t)
	release := make(chan struct{})
	slow := &blockingReadAhead{started: make(chan struct{}, choreographyReadAheadMaximumCount+1), release: release}
	broker := &FirstNodeBroker{persist: slow, readAheadTokens: f.broker.readAheadTokens}
	var ends []func()
	for index := range choreographyReadAheadMaximumCount {
		_, end := broker.startResultReadAhead(t.Context(),
			ChoreographyResultProposal{ResultDigest: digestOf(string(rune('a' + index)))}, f.heldPayload(t))
		ends = append(ends, end)
		<-slow.started
	}

	requireAccepted(t, f.submit(t.Context(), f.heldResult, f.heldPayload(t)))

	assert.Empty(t, f.observed.claims, "no read ahead was started for it")
	assert.Equal(t, 1, f.unpacks())
	close(release)
	for _, end := range ends {
		end()
	}
	f.requireNoReadAheadLeft(t)
	assert.Equal(t, 2, cap(f.broker.readAheadTokens))
}

// blockingReadAhead is a persistence whose read aheads run until released.
type blockingReadAhead struct {
	ChoreographyPersistable
	started chan struct{}
	release <-chan struct{}
}

func (r *blockingReadAhead) claimResultReadAhead(ChoreographyResultProposal) bool { return true }
func (r *blockingReadAhead) releaseResultReadAhead(ChoreographyResultProposal)    {}
func (r *blockingReadAhead) warmResultReads(context.Context, ChoreographyResultProposal) {
}
func (r *blockingReadAhead) unpackResultAhead(context.Context, ChoreographyResultProposal, *os.File) (bool, error) {
	r.started <- struct{}{}
	<-r.release
	return false, nil
}

// readAhead runs a whole read ahead without a request, and answers whether it
// unpacked the Result.
func (f readAheadFixture) readAhead(t *testing.T, p ChoreographyResultProposal) bool {
	t.Helper()
	if !f.persist.claimResultReadAhead(p) {
		return false
	}
	defer f.persist.releaseResultReadAhead(p)
	isUnpacked, err := f.persist.unpackResultAhead(t.Context(), p, f.heldPayload(t))
	require.NoError(t, err)
	return isUnpacked
}

// TestUnawaitedResultIsNotReadAhead: only the exact Result of a claim the
// ledger still awaits, with the bytes it signed, is unpacked ahead of its
// turn; every other one is left to the checks of its turn, having written
// nothing.
func TestUnawaitedResultIsNotReadAhead(t *testing.T) {
	f := newReadAheadFixture(t)
	for name, change := range map[string]func(*ChoreographyResultProposal){
		"another claim":         func(p *ChoreographyResultProposal) { p.ClaimOID = p.PendingOID },
		"another pickup":        func(p *ChoreographyResultProposal) { p.PickupID = NewChoreographyPickupID() },
		"no pickup":             func(p *ChoreographyResultProposal) { p.PickupID = "" },
		"another node":          func(p *ChoreographyResultProposal) { p.Node = "node-b" },
		"another attempt":       func(p *ChoreographyResultProposal) { p.Attempt++ },
		"another task":          func(p *ChoreographyResultProposal) { p.Task = f.consumer.Task },
		"another branch":        func(p *ChoreographyResultProposal) { p.Branch = f.consumer.Branch },
		"another inputs digest": func(p *ChoreographyResultProposal) { p.InputsDigest = digestOf("other inputs") },
		"another run":           func(p *ChoreographyResultProposal) { p.PlanDigest = "another-plan" },
		"other bytes":           func(p *ChoreographyResultProposal) { p.PayloadSHA256 = digestOf("other bytes") },
		"another length":        func(p *ChoreographyResultProposal) { p.PayloadBytes-- },
	} {
		proposal := f.heldResult
		change(&proposal)
		assert.False(t, f.readAhead(t, proposal), name)
	}
	require.Zero(t, f.unpacks())

	// Without its validator the Result is accepted and not decided, so the
	// claim is still the task's tip.
	f.broker.mu.Lock()
	delete(f.broker.resultValidators, f.build.Task)
	f.broker.mu.Unlock()
	requireAccepted(t, f.submit(t.Context(), f.heldResult, f.heldPayload(t)))
	assert.False(t, f.readAhead(t, f.heldResult), "an accepted Result is awaited no more")
}

// TestOnlyAnOpenPickupAwaitsItsResult: whatever the ledger wrote last about a
// pickup, other than the acceptance of its claim, ends the wait for its
// Result, and a retry's pickup is awaited instead of the first one's.
func TestOnlyAnOpenPickupAwaitsItsResult(t *testing.T) {
	const task, node, inputs = "core:build", "node-a", "inputs"
	branch := FormatChoreographyTaskBranch("run-1", task)
	claimed := func(attempt int, pickup string) ChoreographyEvent {
		return ChoreographyEvent{Kind: ChoreographyClaimAccepted, Task: task, Node: node, Attempt: attempt,
			PickupID: pickup, TaskOID: "claim-" + pickup, InputsDigest: inputs}
	}
	isAwaited := func(attempt int, pickup string, events ...ChoreographyEvent) bool {
		persist := &GitChoreographyPersist{events: events, taskEvents: map[string][]int{},
			tasks: map[string]ChoreographyTaskSpec{task: {Task: task, Branch: branch}}}
		for index := range events {
			persist.taskEvents[task] = append(persist.taskEvents[task], index)
		}
		return persist.isResultAwaitedLocked(ChoreographyResultProposal{Task: task, Node: node, Attempt: attempt,
			PickupID: pickup, ClaimOID: "claim-" + pickup, Branch: branch, InputsDigest: inputs})
	}
	require.True(t, isAwaited(1, "first", claimed(1, "first")))
	for _, kind := range []ChoreographyEventKind{ChoreographyCancelIssued, ChoreographyPickupContactLost,
		ChoreographyAckAccepted, ChoreographyResultAccepted, ChoreographyPickupSettled} {
		ended := ChoreographyEvent{Kind: kind, Task: task, Node: node, Attempt: 1, PickupID: "first",
			TaskOID: "claim-first", ClaimOID: "claim-first", InputsDigest: inputs}
		assert.False(t, isAwaited(1, "first", claimed(1, "first"), ended), string(kind))
		retried := []ChoreographyEvent{claimed(1, "first"), ended, {Kind: ChoreographyRetryReady, Task: task, Attempt: 2},
			claimed(2, "second")}
		assert.False(t, isAwaited(1, "first", retried...), string(kind))
		assert.True(t, isAwaited(2, "second", retried...), string(kind))
	}
}

// TestResultCancelledAfterItWasReadAheadIsRefused: a cancellation that lands
// between the look at the ledger and the turn still wins. What the read ahead
// unpacked stays an object no ref names.
func TestResultCancelledAfterItWasReadAheadIsRefused(t *testing.T) {
	f := newReadAheadFixture(t)
	giveTurn := f.holdTurn(t)
	answered := f.submit(t.Context(), f.heldResult, f.heldPayload(t))
	require.True(t, awaitReadAheadAnswer(t, f.observed.unpacked))
	_, err := f.persist.PersistCancel(t.Context(), ChoreographyCancellation{ChoreographyRunBinding: f.binding,
		Task: f.build.Task, Branch: f.build.Branch, Attempt: 1, Node: "node-a", ClaimOID: f.claim.OID,
		AssignmentOID:          f.claim.AssignmentOID,
		CancelReplyDeadlineUTC: time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano)})
	require.NoError(t, err)
	giveTurn()

	answer := <-answered
	require.ErrorContains(t, answer.err, choreographyBrokerResultDoesNotAnswerTheActiveClaimError)
	assert.Empty(t, f.eventsOf(ChoreographyResultAccepted, f.build.Task))
	assert.False(t, f.readAhead(t, f.heldResult), "a cancelled pickup awaits no Result")
	assert.Equal(t, 1, f.unpacks())
}

// TestResultTurnUnpacksWhatTheReadAheadCouldNot: a read ahead that failed
// decides nothing. The turn unpacks the pack itself, once, so a passing
// shortage costs no Result, and a pack git cannot unpack is refused with
// git's own failure while the claim still awaits its Result.
func TestResultTurnUnpacksWhatTheReadAheadCouldNot(t *testing.T) {
	f := newReadAheadFixture(t)
	broken := []byte("these bytes are not a pack")
	digest := sha256.Sum256(broken)
	proposal := f.heldResult
	proposal.PayloadBytes, proposal.PayloadSHA256 = int64(len(broken)), hex.EncodeToString(digest[:])

	_, err := f.broker.AcceptResult(t.Context(), proposal, writePayload(t, broken))

	require.ErrorContains(t, err, "pack")
	assert.Equal(t, 2, f.unpacks(), "once ahead of the turn and once in it")
	assert.Equal(t, 1, f.log.count(choreographyReadAheadFailedMessage))
	f.requireNoReadAheadLeft(t)

	f.observed.unpack = func(context.Context, ChoreographyResultProposal, *os.File) (bool, error) {
		return false, errors.New("no process could be started")
	}
	requireAccepted(t, f.submit(t.Context(), f.heldResult, f.heldPayload(t)))
	assert.Equal(t, 3, f.unpacks())
	f.requireNoReadAheadLeft(t)
}

// TestResultTurnDoesNotWaitForTheReadsAhead: the turn needs the unpacked pack
// alone. It ends the reads that follow the unpacking and makes them itself.
func TestResultTurnDoesNotWaitForTheReadsAhead(t *testing.T) {
	f := newReadAheadFixture(t)
	ended := make(chan bool, 1)
	f.observed.warm = func(ctx context.Context) {
		<-ctx.Done()
		ended <- true
	}
	verify := f.persist.opts.VerifyResult
	f.persist.opts.VerifyResult = func(ctx context.Context, p ChoreographyResultProposal, result Result, store *gitx.LocalGitx) error {
		assert.True(t, awaitReadAheadAnswer(t, ended), "the reads ahead ended before the turn verified the Result")
		return verify(ctx, p, result, store)
	}

	requireAccepted(t, f.submit(t.Context(), f.heldResult, f.heldPayload(t)))

	assert.Equal(t, 1, f.unpacks())
	f.requireNoReadAheadLeft(t)
}

// TestReadAheadPanicLeavesTheResultToItsTurn: a panic over another machine's
// bytes is reported as the internal error it is, and the turn accepts the
// Result as if nothing had been read ahead.
func TestReadAheadPanicLeavesTheResultToItsTurn(t *testing.T) {
	f := newReadAheadFixture(t)
	f.observed.unpack = func(context.Context, ChoreographyResultProposal, *os.File) (bool, error) { panic("spoiled") }

	requireAccepted(t, f.submit(t.Context(), f.heldResult, f.heldPayload(t)))

	assert.Equal(t, 1, f.log.count(`"level":"error","error":"internal error: spoiled"`))
	assert.Equal(t, 1, f.log.count(choreographyReadAheadStackMessage))
	assert.Equal(t, 1, f.unpacks())
	f.requireNoReadAheadLeft(t)
}

// TestContinuationResultIsReadAheadOnce: a Result that carries a continuation
// is read ahead by the entry that takes both, and the acceptance inside it
// starts no second one.
func TestContinuationResultIsReadAheadOnce(t *testing.T) {
	f := newReadAheadFixture(t)

	receipt, answer := f.submitHeldResult(t, f.finishedTaskContinuation(t))

	assert.True(t, receipt.Accepted)
	assert.False(t, answer.Receipt.Accepted)
	assert.True(t, awaitReadAheadAnswer(t, f.observed.claims))
	assert.Empty(t, f.observed.claims)
	assert.Equal(t, 1, f.unpacks())
	f.requireNoReadAheadLeft(t)
}

// TestCancelledResultEndsItsReadAhead: a request cancelled while git unpacks
// its pack ends git and leaves no reading behind, so its payload may be closed
// at once, and the Result can be sent again.
func TestCancelledResultEndsItsReadAhead(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the waiting Git process fixture uses a POSIX shell")
	}
	f := newReadAheadFixture(t)
	bin, started := t.TempDir(), filepath.Join(t.TempDir(), "started")
	realGit, err := exec.LookPath("git")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(bin, "git"), []byte(
		"#!/bin/sh\ncase \" $* \" in *' index-pack '*) : > \"$DISPAT_TEST_STARTED\"; exec sleep 600 ;; esac\n"+
			"exec \"$DISPAT_TEST_REAL_GIT\" \"$@\"\n"), 0o755))
	path := os.Getenv("PATH")
	t.Setenv("DISPAT_TEST_REAL_GIT", realGit)
	t.Setenv("DISPAT_TEST_STARTED", started)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+path)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	answered := f.submit(ctx, f.heldResult, f.heldPayload(t))
	require.Eventually(t, func() bool {
		_, err := os.Stat(started)
		return err == nil
	}, readAheadTestTimeout, readAheadTestPoll)

	cancel()

	select {
	case answer := <-answered:
		require.Error(t, answer.err)
	case <-time.After(readAheadTestTimeout):
		require.Fail(t, "the cancelled request did not return")
	}
	require.False(t, awaitReadAheadAnswer(t, f.observed.unpacked), "the unpacking ended before the request returned")
	f.requireNoReadAheadLeft(t)
	t.Setenv("PATH", path)
	requireAccepted(t, f.submit(t.Context(), f.heldResult, f.heldPayload(t)))
}

// TestResultsAreReadAheadBesideAnotherResultsTurn: Results of several tasks
// arrive together, so one's reads run beside another one's real turn, and all
// are accepted, each unpacked once.
func TestResultsAreReadAheadBesideAnotherResultsTurn(t *testing.T) {
	const second = "lib:build"
	f := newReadAheadFixture(t, ChoreographyTaskSpec{Task: second, Package: "lib"})
	f.broker.mu.Lock()
	f.broker.nodeCaps["node-a"] = 2
	f.broker.budgets[f.build.Budget] = 2
	f.broker.mu.Unlock()
	claim := f.ordinaryProposal(t, second)
	claimed, err := f.broker.AcceptClaim(t.Context(), claim)
	require.NoError(t, err)
	require.True(t, claimed.Accepted, "%+v", claimed)
	t.Cleanup(f.broker.RegisterResultValidator(second, func(Result) error { return nil }))
	spec := f.persist.tasks[second]
	proposal, pack := prepareChoreographyFixturePickupResult(t, f.fixture, choreographyFixturePickupResult{
		Claim: claim, Accepted: claimed, ProposalID: "second-result",
		Result: Result{Header: Header{Protocol: ChoreographyProtocolVersion, Kind: spec.Kind, Run: f.binding.Run,
			Generation: f.binding.Generation, PlanDigest: f.binding.PlanDigest, Task: second, Attempt: 1,
			Node: "node-a", Branch: spec.Branch}, Status: StatusSucceeded}})

	answers := []<-chan readAheadAnswer{f.submit(t.Context(), f.heldResult, f.heldPayload(t)),
		f.submit(t.Context(), proposal, pack)}

	for _, answered := range answers {
		requireAccepted(t, answered)
	}
	assert.Equal(t, 2, f.unpacks())
	f.requireNoReadAheadLeft(t)
}

// A Result read ahead does not cost the first node its shared object
// reader: the turn stops the reads ahead between two reads, never inside
// one, so the reader that was warm before the Result is the one the turn
// reads on (review E, finding 1).
func TestAResultReadAheadKeepsTheSharedReader(t *testing.T) {
	const readerOpened = "object reader opened"
	for range 4 {
		f := newReadAheadFixture(t)
		_, _ = f.persist.opts.Mailbox.readTree(t.Context(), f.heldResult.ClaimOID)
		before := f.commands.count(readerOpened)
		requireAccepted(t, f.submit(t.Context(), f.heldResult, f.heldPayload(t)))
		require.Equal(t, before, f.commands.count(readerOpened), "no shared reader was started again")
	}
}
