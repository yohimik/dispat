// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	// decisionWaitTestDefault is the documented default of
	// execution.timeouts.decision, stated as a literal so that a changed
	// default fails here.
	decisionWaitTestDefault    = 600 * time.Second
	decisionWaitTestBound      = 5 * time.Second
	decisionWaitTestTick       = time.Nanosecond
	decisionWaitTestStep       = 2 * time.Second
	decisionWaitTestOther      = "package"
	decisionWaitTestBlockedOID = "blocked-outcome"
	// decisionWaitTestPeer2 is a node outside the fixture's run.
	decisionWaitTestPeer2   = "peer-two"
	decisionWaitTestNoAlloc = 0
	decisionWaitTestRuns    = 100
	decisionWaitTestOneWait = 1
	decisionWaitTestTwo     = 2
	decisionWaitTestNoTimer = 0
	decisionWaitTestTimer   = 1
)

// decisionWaitTestStart is the mock clock's first instant.
var decisionWaitTestStart = time.Date(2026, time.December, 26, 12, 0, 0, 0, time.UTC)

// newDecisionWaitGitFailure is the error a git process that ran and failed
// leaves: a listing of a repository that does not exist.
func newDecisionWaitGitFailure(t *testing.T) error {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	err := exec.Command("git", "ls-remote", filepath.Join(t.TempDir(), "missing")).Run()
	var exitErr *exec.ExitError
	require.ErrorAs(t, err, &exitErr)
	return fmt.Errorf("execution: listing the task branch: %w", err)
}

// decisionWaitPersist fails the claim's first receipt lookup, its replay
// check, with each error in replayErrs in turn, and is the fixture's store
// otherwise.
type decisionWaitPersist struct {
	*unstoredDecisionPersist
	replayErrs []error
	isReplay   bool
}

func (p *decisionWaitPersist) LookupReceipt(ctx context.Context, q ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error) {
	if len(p.replayErrs) > 0 {
		err := p.replayErrs[0]
		p.replayErrs = p.replayErrs[1:]
		if err != nil {
			return ChoreographyReceipt{}, false, err
		}
	}
	if p.isReplay {
		return ChoreographyReceipt{ChoreographyRunBinding: q.ChoreographyRunBinding,
			OID: unstoredDecisionReceiptOID, Kind: q.Kind, ProposalID: q.ProposalID, ProposalDigest: q.ProposalDigest,
			Task: q.Task, Attempt: q.Attempt, Node: q.Node, Branch: q.Branch, GraphRootOID: unstoredDecisionGraphRoot,
			Refused: true, RefusalReason: ChoreographyRefusalBusy}, true, nil
	}
	return p.unstoredDecisionPersist.LookupReceipt(ctx, q)
}

// PersistBlocked writes the task's blocked outcome.
func (p *decisionWaitPersist) PersistBlocked(context.Context, ChoreographyBlockedOutcome) (string, error) {
	return decisionWaitTestBlockedOID, nil
}

// decisionWaitFixture is the unstored-decision fixture with the bound kept
// on a mock clock.
type decisionWaitFixture struct {
	*unstoredDecisionFixture
	waits *decisionWaitPersist
	clock *clock.Mock
}

func newDecisionWaitFixture(t *testing.T, bound time.Duration, persist *unstoredDecisionPersist) *decisionWaitFixture {
	t.Helper()
	fixture := newUnstoredDecisionFixture(t, persist, unstoredDecisionTemplate{})
	waits := &decisionWaitPersist{unstoredDecisionPersist: persist}
	fixture.broker.persist = waits
	mock := clock.NewMock(clock.MockOptions{Start: decisionWaitTestStart})
	fixture.broker.decisionWaits.init(bound, mock, fixture.broker.expireDecisionWait)
	return &decisionWaitFixture{unstoredDecisionFixture: fixture, waits: waits, clock: mock}
}

// failOnce submits node's claim once while its replay lookup fails with err.
func (f *decisionWaitFixture) failOnce(t *testing.T, node string, err error) ChoreographyClaimProposal {
	t.Helper()
	proposal := f.proposal(t, node, unstoredDecisionLedgerHead)
	f.waits.replayErrs = []error{err}
	_, claimErr := f.broker.AcceptClaim(t.Context(), proposal)
	require.ErrorIs(t, claimErr, err)
	return proposal
}

// assertOpen: count waits are open, and one timer is armed while any is.
func (f *decisionWaitFixture) assertOpen(t *testing.T, count int) {
	t.Helper()
	assert.Equal(t, int32(count), f.broker.decisionWaits.open.Load())
	timers := decisionWaitTestNoTimer
	if count > decisionWaitTestNoTimer {
		timers = decisionWaitTestTimer
	}
	assert.Equal(t, timers, f.clock.TimerCount(), "one timer while a wait is open, none otherwise")
}

// assertBoundStop: the run ended at the bound on task, by node, logged once at
// error with the store, the time waited and the cause, and every task wait
// was woken.
func (f *decisionWaitFixture) assertBoundStop(t *testing.T, task, node string, waited time.Duration, cause error) {
	t.Helper()
	require.True(t, isUndecidedDecisionStop(f.broker.fault), "%v", f.broker.fault)
	require.ErrorIs(t, f.broker.fault, cause)
	assert.Contains(t, f.broker.fault.Error(), fmt.Sprintf("task %q could be stored for %s", task, waited))
	assert.Contains(t, f.broker.fault.Error(), fmt.Sprintf("node %q", node))
	stops := f.lines(t, undecidedDecisionLogMessage)
	require.Len(t, stops, 1, "the stop is logged once")
	assert.Equal(t, zerolog.LevelErrorValue, stops[0][zerolog.LevelFieldName])
	assert.Equal(t, task, stops[0][ChoreographyTaskLogField])
	assert.Equal(t, node, stops[0][ChoreographyWorkerLogField])
	assert.Contains(t, stops[0][zerolog.ErrorFieldName], cause.Error())
	assert.Equal(t, float64(waited.Milliseconds()), stops[0][decisionWaitWaitedLogField])
	assert.Empty(t, f.lines(t, unstoredClaimDecisionLogMessage), "one stop, one error")
	f.assertOpen(t, decisionWaitNoneOpen)
}

// TestDecisionWaitEndsTheRunAtTheDefaultBoundWithoutAnotherAttempt: a claim
// whose replay lookup failed once in a git process opens its task's wait,
// warned of once; with no other proposal the run ends on the first node's own
// timer exactly at the default bound of 600 seconds, not a tick before, with
// one error line, every task wait woken and the timer gone. A later claim is
// answered with the stop.
func TestDecisionWaitEndsTheRunAtTheDefaultBoundWithoutAnotherAttempt(t *testing.T) {
	fixture := newDecisionWaitFixture(t, decisionWaitTestDefault, &unstoredDecisionPersist{})
	wake := fixture.broker.EligibilityWake()
	cause := newDecisionWaitGitFailure(t)

	proposal := fixture.failOnce(t, unstoredDecisionPeer, cause)

	fixture.assertOpen(t, decisionWaitTestOneWait)
	opened := fixture.lines(t, decisionWaitOpenedLogMessage)
	require.Len(t, opened, 1)
	assert.Equal(t, zerolog.LevelWarnValue, opened[0][zerolog.LevelFieldName])
	assert.Equal(t, proposal.Task, opened[0][ChoreographyTaskLogField])
	assert.Equal(t, unstoredDecisionPeer, opened[0][ChoreographyWorkerLogField])
	fixture.clock.Advance(decisionWaitTestDefault - decisionWaitTestTick)
	require.NoError(t, fixture.broker.fault, "no stop before the bound")
	fixture.clock.Advance(decisionWaitTestTick)
	fixture.assertBoundStop(t, proposal.Task, unstoredDecisionPeer, decisionWaitTestDefault, cause)
	select {
	case <-wake:
	default:
		t.Fatal("the task waits were woken")
	}
	_, again := fixture.broker.AcceptClaim(t.Context(), fixture.proposal(t, decisionWaitTestPeer2, unstoredDecisionLedgerHead))
	require.Error(t, again)
}

// TestDecisionWaitOpensOnlyOnStoreFailures: a failure of a store operation
// opens a wait, and an answer the protocol defines, a stop of the run, a lost
// race or a cancelled requester never does. A deadline counts only when it
// killed a git process that was running.
func TestDecisionWaitOpensOnlyOnStoreFailures(t *testing.T) {
	gitFailure := newDecisionWaitGitFailure(t)
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	expired, expire := context.WithDeadline(t.Context(), decisionWaitTestStart)
	defer expire()
	for name, row := range map[string]struct {
		ctx      context.Context
		err      error
		isCounts bool
	}{
		"a store refusal":               {err: newUnstoredDecisionStoreRefusal(), isCounts: true},
		"a git process that failed":     {err: gitFailure, isCounts: true},
		"a file that could not be read": {err: &fs.PathError{Op: "open", Path: "objects", Err: syscall.EIO}, isCounts: true},
		"a full disk":                   {err: fmt.Errorf("writing: %w", syscall.ENOSPC), isCounts: true},
		"a failed system call":          {err: os.NewSyscallError("fsync", syscall.EIO), isCounts: true},
		"a refused remote":              {err: fmt.Errorf("pushing: %w", gitx.ErrRemoteRefused), isCounts: true},
		"a deadline that killed git":    {ctx: expired, err: gitFailure, isCounts: true},
		"a deadline before git ran":     {ctx: expired, err: context.DeadlineExceeded},
		"a deadline without git":        {err: fmt.Errorf("waiting: %w", context.DeadlineExceeded)},
		"a cancelled requester":         {ctx: cancelled, err: gitFailure},
		"a cancellation in the error":   {err: fmt.Errorf("fetching: %w", context.Canceled)},
		"a validation error":            {err: errors.New(choreographyBrokerClaimLeaseIdentityDiffersFromTheExactTaskAttemptError)},
		"a lost lease":                  {err: gitx.ErrLeaseRejected},
		"a rejected update":             {err: gitx.ErrRejected},
		"a push of unknown outcome":     {err: gitx.ErrPushUnknown},
		"a fatal input binding":         {err: ErrChoreographyBindingFatal},
		"an unresolved atomic push":     {err: errChoreographyAtomicUnresolved},
		"a refused atomic push":         {err: errChoreographyAtomicRefused},
		"the definitive stop":           {err: &unstoredClaimDecisionError{cause: newUnstoredDecisionStoreRefusal()}},
		"the bound's own stop":          {err: &undecidedDecisionError{cause: gitFailure}},
		"no error":                      {},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := row.ctx
			if ctx == nil {
				ctx = t.Context()
			}
			assert.Equal(t, row.isCounts, isDecisionStoreFailure(ctx, row.err))
		})
	}
	t.Run("through the broker", func(t *testing.T) {
		for name, row := range map[string]struct {
			persist *unstoredDecisionPersist
			node    string
			ledger  string
		}{
			"a written stale refusal":   {persist: &unstoredDecisionPersist{}, node: unstoredDecisionPeer, ledger: unstoredDecisionStaleLedger},
			"an accepted claim":         {persist: &unstoredDecisionPersist{}, node: unstoredDecisionPeer, ledger: unstoredDecisionLedgerHead},
			"a claim outside the run":   {persist: &unstoredDecisionPersist{}, node: decisionWaitTestPeer2, ledger: unstoredDecisionLedgerHead},
			"a push of unknown outcome": {persist: &unstoredDecisionPersist{claimErr: gitx.ErrPushUnknown}, node: unstoredDecisionPeer, ledger: unstoredDecisionLedgerHead},
		} {
			t.Run(name, func(t *testing.T) {
				fixture := newDecisionWaitFixture(t, decisionWaitTestBound, row.persist)
				_, _ = fixture.broker.AcceptClaim(t.Context(), fixture.proposal(t, row.node, row.ledger))
				fixture.assertOpen(t, decisionWaitNoneOpen)
				assert.Empty(t, fixture.lines(t, decisionWaitOpenedLogMessage))
			})
		}
	})
}

func TestDecisionWaitEndsOnFreshMatchingClaimOrStop(t *testing.T) {
	for name, settle := range map[string]func(*testing.T, *decisionWaitFixture, ChoreographyClaimProposal){
		"the claim accepted on resubmission": func(t *testing.T, f *decisionWaitFixture, p ChoreographyClaimProposal) {
			receipt, err := f.broker.AcceptClaim(t.Context(), p)
			require.NoError(t, err)
			require.True(t, receipt.Accepted)
		},
		"a written refusal of the claim": func(t *testing.T, f *decisionWaitFixture, p ChoreographyClaimProposal) {
			stale := f.proposal(t, p.Node, unstoredDecisionStaleLedger)
			receipt, err := f.broker.AcceptClaim(t.Context(), stale)
			require.NoError(t, err)
			require.False(t, receipt.Accepted)
		},
		"another node's claim accepted": func(t *testing.T, f *decisionWaitFixture, _ ChoreographyClaimProposal) {
			receipt, err := f.broker.AcceptClaim(t.Context(), f.proposal(t, unstoredDecisionFirstNode, unstoredDecisionLedgerHead))
			require.NoError(t, err)
			require.True(t, receipt.Accepted)
		},
		"the stop of admission": func(t *testing.T, f *decisionWaitFixture, _ ChoreographyClaimProposal) {
			_, err := f.broker.StopClaims(t.Context())
			require.NoError(t, err)
		},
	} {
		t.Run(name, func(t *testing.T) {
			fixture := newDecisionWaitFixture(t, decisionWaitTestBound, &unstoredDecisionPersist{})
			proposal := fixture.failOnce(t, unstoredDecisionPeer, newDecisionWaitGitFailure(t))
			fixture.assertOpen(t, decisionWaitTestOneWait)
			fixture.clock.Advance(decisionWaitTestStep)

			settle(t, fixture, proposal)

			fixture.assertOpen(t, decisionWaitNoneOpen)
			fixture.clock.Advance(decisionWaitTestBound)
			require.NoError(t, fixture.broker.fault, "no stop past the bound once a decision is stored")
			assert.Empty(t, fixture.lines(t, undecidedDecisionLogMessage))
		})
	}
}

func TestDecisionWaitPreservesFailedClaimWithoutMatchingStore(t *testing.T) {
	for name, decide := range map[string]func(*testing.T, *decisionWaitFixture, ChoreographyClaimProposal){
		"the claim's receipt found on replay": func(t *testing.T, f *decisionWaitFixture, p ChoreographyClaimProposal) {
			f.waits.isReplay = true
			_, err := f.broker.AcceptClaim(t.Context(), p)
			require.NoError(t, err)
		},
		"the node's own lookup finding the receipt": func(t *testing.T, f *decisionWaitFixture, p ChoreographyClaimProposal) {
			f.waits.isReplay = true
			query, err := FormatClaimReceiptQuery(p)
			require.NoError(t, err)
			_, isFound, err := f.broker.LookupReceipt(t.Context(), query)
			require.NoError(t, err)
			require.True(t, isFound)
		},
		"a blocked outcome": func(t *testing.T, f *decisionWaitFixture, p ChoreographyClaimProposal) {
			f.broker.outcomePolicy = unstoredDecisionSkippingPolicy{}
			require.NoError(t, f.broker.AcceptBlocked(t.Context(), ChoreographyBlockedOutcome{
				ChoreographyRunBinding: f.binding, Task: p.Task, BlockedBy: unstoredDecisionPackage}))
		},
	} {
		t.Run(name, func(t *testing.T) {
			fixture := newDecisionWaitFixture(t, decisionWaitTestBound, &unstoredDecisionPersist{})
			cause := newDecisionWaitGitFailure(t)
			proposal := fixture.failOnce(t, unstoredDecisionPeer, cause)
			fixture.assertOpen(t, decisionWaitTestOneWait)
			fixture.clock.Advance(decisionWaitTestStep)

			decide(t, fixture, proposal)

			fixture.assertOpen(t, decisionWaitTestOneWait)
			fixture.clock.Advance(decisionWaitTestBound - decisionWaitTestStep)
			fixture.assertBoundStop(t, proposal.Task, proposal.Node, decisionWaitTestBound, cause)
		})
	}
}

// decisionWaitExpiries records each generation the waits' timer fired with.
type decisionWaitExpiries struct {
	waits *decisionWaits
	taken []decisionWaitExpiry
}

func (e *decisionWaitExpiries) expire(generation uint64) {
	if expired, isExpired := e.waits.takeExpired(generation); isExpired {
		e.taken = append(e.taken, expired)
	}
}

// TestDecisionWaitsRunOneTimerForTheOldest: two tasks' waits keep one timer,
// for the older; a further failure does not move a wait's start; closing the
// older re-arms the timer for the other at its own bound, and closing the
// last stops it. A closed wait's timer that fires late takes nothing.
func TestDecisionWaitsRunOneTimerForTheOldest(t *testing.T) {
	mock := clock.NewMock(clock.MockOptions{Start: decisionWaitTestStart})
	waits := &decisionWaits{}
	expiries := &decisionWaitExpiries{waits: waits}
	waits.init(decisionWaitTestBound, mock, expiries.expire)
	cause := errors.New(unstoredDecisionStoreReason)
	first := decisionFailure{key: decisionWaitKey{task: unstoredDecisionPackage, kind: decisionWaitKindClaim},
		node: unstoredDecisionPeer, err: cause}
	other := decisionFailure{key: decisionWaitKey{task: decisionWaitTestOther, kind: decisionWaitKindClaim},
		node: unstoredDecisionPeer, err: cause}

	_, isOpened, isKept := waits.fail(first)
	require.True(t, isOpened)
	require.True(t, isKept)
	mock.Advance(decisionWaitTestStep)
	_, isOpened, _ = waits.fail(other)
	require.True(t, isOpened)
	first.node = decisionWaitTestPeer2
	wait, isOpened, _ := waits.fail(first)
	require.False(t, isOpened, "a further failure extends the wait")
	assert.Equal(t, decisionWaitTestTwo, wait.failures)
	assert.Equal(t, decisionWaitTestStart, wait.since, "a further failure keeps the first one's time")
	assert.Equal(t, decisionWaitTestTimer, mock.TimerCount(), "one timer for every wait")

	_, isClosed := waits.settleOpen(first.key, decisionWaitResolution{})
	require.True(t, isClosed)
	assert.Equal(t, decisionWaitTestTimer, mock.TimerCount(), "re-armed for the other wait")
	mock.Advance(decisionWaitTestBound - decisionWaitTestTick)
	require.Empty(t, expiries.taken, "the other wait is counted from its own first failure")
	mock.Advance(decisionWaitTestTick)
	require.Len(t, expiries.taken, decisionWaitTestOneWait)
	assert.Equal(t, decisionWaitTestOther, expiries.taken[0].task)
	assert.Equal(t, decisionWaitTestNoTimer, mock.TimerCount())

	stale := &decisionWaits{}
	staleExpiries := &decisionWaitExpiries{waits: stale}
	stale.init(decisionWaitTestBound, mock, staleExpiries.expire)
	stale.fail(first)
	generation := stale.armed
	stale.settleOpen(first.key, decisionWaitResolution{})
	assert.Equal(t, decisionWaitTestNoTimer, mock.TimerCount(), "the last close stops the timer")
	staleExpiries.expire(generation)
	assert.Empty(t, staleExpiries.taken, "a timer that lost the race with a close takes nothing")

	var zero decisionWaits
	_, _, isKept = zero.fail(first)
	assert.False(t, isKept, "a broker built without the bound keeps no wait")
}

// TestDecisionWaitAndTheDefinitiveStopEndTheRunOnce: the two stops of a run
// that cannot store a decision never both fire. Two refusals stop the run at
// once and the bound adds nothing past it; one refusal and silence end it at
// the bound; after the bound's stop a refusal is not judged again. Each run
// logs one error line.
func TestDecisionWaitAndTheDefinitiveStopEndTheRunOnce(t *testing.T) {
	t.Run("two refusals, then the bound passes", func(t *testing.T) {
		// The default bound outlasts the definitive stop's span between two
		// refusals, whatever that span is.
		persist := &unstoredDecisionPersist{claimErr: newUnstoredDecisionStoreRefusal()}
		fixture := newDecisionWaitFixture(t, decisionWaitTestDefault, persist)
		proposal := fixture.proposal(t, unstoredDecisionPeer, unstoredDecisionLedgerHead)

		err := fixture.submitRefusedTwice(t, t.Context(), proposal)
		fixture.clock.Advance(decisionWaitTestDefault)

		fixture.assertStopped(t, err, proposal)
		assert.Empty(t, fixture.lines(t, undecidedDecisionLogMessage), "one stop, one error")
		opened := fixture.lines(t, decisionWaitOpenedLogMessage)
		require.Len(t, opened, 1)
		assert.Equal(t, zerolog.LevelDebugValue, opened[0][zerolog.LevelFieldName],
			"a refusal is warned of once, by the definitive stop")
	})
	t.Run("one refusal, then silence", func(t *testing.T) {
		refusal := newUnstoredDecisionStoreRefusal()
		fixture := newDecisionWaitFixture(t, decisionWaitTestBound, &unstoredDecisionPersist{claimErr: refusal})
		proposal := fixture.proposal(t, unstoredDecisionPeer, unstoredDecisionLedgerHead)
		_, err := fixture.broker.AcceptClaim(t.Context(), proposal)
		require.True(t, gitx.IsObjectStoreRefusal(err))

		fixture.clock.Advance(decisionWaitTestBound)

		fixture.assertBoundStop(t, proposal.Task, unstoredDecisionPeer, decisionWaitTestBound, refusal)
		stops := fixture.lines(t, undecidedDecisionLogMessage)
		assert.Equal(t, unstoredDecisionStore, stops[0][decisionWaitStoreLogField])
	})
	t.Run("the bound, then a refusal", func(t *testing.T) {
		cause := newDecisionWaitGitFailure(t)
		persist := &unstoredDecisionPersist{}
		fixture := newDecisionWaitFixture(t, decisionWaitTestBound, persist)
		proposal := fixture.failOnce(t, unstoredDecisionPeer, cause)
		fixture.clock.Advance(decisionWaitTestBound)
		persist.claimErr = newUnstoredDecisionStoreRefusal()
		writes := persist.claimCalls

		_, err := fixture.broker.AcceptClaim(t.Context(), proposal)
		_, err = fixture.broker.AcceptClaim(t.Context(), proposal)

		require.True(t, isUndecidedDecisionStop(err), "%v", err)
		assert.Equal(t, writes, persist.claimCalls, "no claim is written after the stop")
		fixture.assertBoundStop(t, proposal.Task, unstoredDecisionPeer, decisionWaitTestBound, cause)
	})
}

// TestDecisionWaitCountsTheFirstNodesOwnClaims: the first node's own claim
// whose lookup fails opens its task's wait as a node's does.
func TestDecisionWaitCountsTheFirstNodesOwnClaims(t *testing.T) {
	fixture := newDecisionWaitFixture(t, decisionWaitTestBound, &unstoredDecisionPersist{})
	cause := newDecisionWaitGitFailure(t)
	proposal := fixture.failOnce(t, unstoredDecisionFirstNode, cause)

	fixture.clock.Advance(decisionWaitTestBound)

	fixture.assertBoundStop(t, proposal.Task, unstoredDecisionFirstNode, decisionWaitTestBound, cause)
}

// TestAProposalAfterTheDecisionBoundIsWarnedAsRunEnded: a proposal answered
// with the bound's stop is warned of as one the run has ended, not as one its
// node submits again.
func TestAProposalAfterTheDecisionBoundIsWarnedAsRunEnded(t *testing.T) {
	handler := &choreographyReturnHandler{}
	assert.Equal(t, returnProposalAfterRunEndLogMessage,
		handler.resolveUnsettledLogMessage(fmt.Errorf("answer: %w", &undecidedDecisionError{cause: errors.New(unstoredDecisionStoreReason)})))
	assert.Equal(t, returnProposalUnsettledLogMessage, handler.resolveUnsettledLogMessage(newDecisionWaitGitFailure(t)))
}

// TestDecisionWaitSettleAllocatesNothing: the healthy path, a decision stored
// with no wait open, allocates nothing and arms no timer.
func TestDecisionWaitSettleAllocatesNothing(t *testing.T) {
	fixture := newDecisionWaitFixture(t, decisionWaitTestBound, &unstoredDecisionPersist{})
	allocations := testing.AllocsPerRun(decisionWaitTestRuns, func() {
		fixture.broker.settleDecisionWait(decisionWaitKey{task: unstoredDecisionPackage, kind: decisionWaitKindClaim}, ChoreographyReceipt{})
	})
	assert.Equal(t, float64(decisionWaitTestNoAlloc), allocations)
	fixture.assertOpen(t, decisionWaitNoneOpen)
}

// TestDecisionWaitIgnoresAResultBodySlowerThanItsWindow: a Result whose
// upload outlasts the transfer window is answered as before, without
// reaching the broker, and opens no wait.
func TestDecisionWaitIgnoresAResultBodySlowerThanItsWindow(t *testing.T) {
	fixture := newDecisionWaitFixture(t, decisionWaitTestBound, &unstoredDecisionPersist{})
	signer, err := NewSigner(returnTransportTestSecret)
	require.NoError(t, err)
	binding := ChoreographyRunBinding{Run: returnTimeoutTestRun, Generation: returnTimeoutTestGeneration,
		PlanDigest: returnTimeoutTestPlan, GraphDigest: returnTimeoutTestGraph}
	fixture.broker.binding = binding
	built, err := NewChoreographyReturnHandler(ReturnHandlerOptions{Broker: fixture.broker, Signer: signer,
		Binding: binding, MaxClaimBytes: returnTimeoutTestMaxDocumentBytes,
		MaxResultBytes: int64(len(returnTimeoutTestPayload)), ResultTransferTimeout: returnTimeoutTestExpiredWindow,
		TempDir: t.TempDir()})
	require.NoError(t, err)
	handler := built.(*choreographyReturnHandler)
	handler.controlTimeout = returnTimeoutTestControlWindow
	request := timedReturnResultRequest(t, signer, returnTimeoutTestDirectURL)
	entered, release := make(chan struct{}, 1), make(chan struct{})
	request.Body = &gatedReturnResultBody{reader: bytes.NewReader([]byte(returnTimeoutTestPayload)),
		entered: entered, release: release}
	request.TLS = &tls.ConnectionState{}
	recorder := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		handler.ServeHTTP(recorder, request)
		close(done)
	}()
	<-entered
	time.Sleep(returnTimeoutTestPastTransfer)
	close(release)
	<-done

	response := recorder.Result()
	defer response.Body.Close()
	require.Equal(t, http.StatusServiceUnavailable, response.StatusCode)
	fixture.assertOpen(t, decisionWaitNoneOpen)
	assert.Empty(t, fixture.lines(t, decisionWaitOpenedLogMessage))
}

// TestADecidedContinuationEndsItsWaitAndIsAnsweredWhileTheBrokerIsBusy: a
// continuation whose task has a wait open ends that wait when its package
// settlement transaction decides it, and its Result's answer still goes out
// at once while the broker is held (review M4).
func TestADecidedContinuationEndsItsWaitAndIsAnsweredWhileTheBrokerIsBusy(t *testing.T) {
	f := newSettlementEntryFixture(t, unstoredDecisionPackage)
	mock := clock.NewMock(clock.MockOptions{Start: decisionWaitTestStart})
	f.broker.decisionWaits.init(decisionWaitTestBound, mock, f.broker.expireDecisionWait)
	continuation := f.heldContinuation(t)
	query, err := FormatClaimReceiptQuery(continuation)
	require.NoError(t, err)
	_, isOpened, _ := f.broker.decisionWaits.fail(decisionFailure{
		key: decisionWaitKey{task: continuation.Task, kind: decisionWaitKindContinuation}, node: continuation.Node,
		err: newDecisionWaitGitFailure(t)})
	require.True(t, isOpened)
	entry := f.broker.registerContinuation(t.Context(), nodeAResultOf(f.build.Task), continuation, query.ProposalDigest)
	_, err = f.broker.AcceptResult(t.Context(), f.heldResult, f.heldPayload(t))
	require.NoError(t, err)
	f.noteBuildTerminal()
	f.awaitPreparation(t)
	require.NoError(t, f.settle(t))
	assert.Equal(t, int32(decisionWaitNoneOpen), f.broker.decisionWaits.open.Load(), "the settlement ends the wait")
	assert.Equal(t, decisionWaitTestNoTimer, mock.TimerCount())

	f.broker.mu.Lock()
	answered := make(chan ChoreographyContinuationAnswer, 1)
	go func() { answered <- f.broker.awaitContinuation(t.Context(), entry) }()
	select {
	case answer := <-answered:
		f.broker.mu.Unlock()
		require.True(t, answer.Receipt.Accepted, "%+v", answer.Receipt)
	case <-time.After(decisionWaitGitWaitLimit):
		f.broker.mu.Unlock()
		t.Fatal("the decided continuation's answer waited for the broker")
	}
	mock.Advance(decisionWaitTestBound)
	require.NoError(t, f.broker.fault)
}
