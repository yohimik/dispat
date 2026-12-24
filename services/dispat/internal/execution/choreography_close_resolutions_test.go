// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// closeResolutionTestBound is how long a test waits for a step it forced
// before it fails instead of hanging.
const closeResolutionTestBound = 10 * time.Second

// closeResolutionTestCloseBound shortens the close's bound, and with it the
// wait for resolutions, for the test whose resolution outlives that wait.
const closeResolutionTestCloseBound = 800 * time.Millisecond

// heldResolution is a binding resolver a test holds until it lets go.
type heldResolution struct {
	started     chan struct{}
	held        chan struct{}
	releaseOnce sync.Once
	isRunning   atomic.Bool
}

func newHeldResolution(t *testing.T) *heldResolution {
	t.Helper()
	h := &heldResolution{started: make(chan struct{}), held: make(chan struct{})}
	t.Cleanup(h.release)
	return h
}

func (h *heldResolution) release() { h.releaseOnce.Do(func() { close(h.held) }) }

// hold marks the resolution running, tells the test, and waits for release;
// then runs after, the read the real resolution makes once it goes on.
func (h *heldResolution) hold(after func() error) error {
	h.isRunning.Store(true)
	close(h.started)
	<-h.held
	defer h.isRunning.Store(false)
	return after()
}

// awaitOrFail waits for done, failing the test after closeResolutionTestBound.
func awaitOrFail(t *testing.T, done <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(closeResolutionTestBound):
		t.Fatalf("%s did not happen within %s", what, closeResolutionTestBound)
	}
}

type closeResolutionFixture struct {
	persist     *GitChoreographyPersist
	broker      *FirstNodeBroker
	coordinator *Coordinator
	claim       ChoreographyClaimProposal
}

// newCloseResolutionFixture is a v3 run with one claimable task, a
// coordinator owning one snapshot baseline, and the claim a node proposes
// for the task now.
func newCloseResolutionFixture(t *testing.T, log zerolog.Logger,
	resolve func(context.Context, string, string) (ChoreographyTaskBindings, error)) closeResolutionFixture {
	t.Helper()
	remote, persist, binding, spec := newChoreographyLedgerFixture(t)
	opts := choreographyFixtureBrokerOptions(persist)
	opts.Log = log
	opts.ResolveBindings = resolve
	broker, err := RecoverFirstNodeBroker(t.Context(), opts)
	require.NoError(t, err)
	coordinator := &Coordinator{GraphRootOID: persist.opts.GraphRootOID,
		choreographyBroker: broker, choreographyPersist: persist,
		canonicalMailbox: remote.mailbox, choreographyInitialized: true, snapshots: newSnapshots()}
	claim := ChoreographyClaimProposal{ChoreographyRunBinding: binding, Task: spec.Task,
		Attempt: 1, Node: "node-a", Branch: spec.Branch, ExpectedOID: spec.ReservationOID,
		InputsDigest: spec.InputsDigest, PickupID: NewChoreographyPickupID(), ProposalID: "claim-at-close"}
	completeChoreographyFixtureClaim(t, persist, &claim)
	return closeResolutionFixture{persist: persist, broker: broker, coordinator: coordinator, claim: claim}
}

type closeResolutionOutcome struct {
	receipt ChoreographyReceipt
	err     error
}

// propose sends the claim through AcceptClaim on a goroutine of its own, as
// the return listener does.
func (f closeResolutionFixture) propose() <-chan closeResolutionOutcome {
	decided := make(chan closeResolutionOutcome, 1)
	go func() {
		receipt, err := f.broker.AcceptClaim(context.Background(), f.claim)
		decided <- closeResolutionOutcome{receipt: receipt, err: err}
	}()
	return decided
}

func (f closeResolutionFixture) awaitDecision(t *testing.T, decided <-chan closeResolutionOutcome) closeResolutionOutcome {
	t.Helper()
	select {
	case outcome := <-decided:
		return outcome
	case <-time.After(closeResolutionTestBound):
		t.Fatalf("the claim was not decided within %s", closeResolutionTestBound)
		return closeResolutionOutcome{}
	}
}

// ledgerKinds is the kinds of the run's ledger events after its start.
func ledgerKinds(t *testing.T, persist *GitChoreographyPersist) []ChoreographyEventKind {
	t.Helper()
	page, err := persist.ReadEvents(t.Context(), choreographyFixtureStartCursor(t, persist), choreographyLedgerPageMaxEvents)
	require.NoError(t, err)
	kinds := make([]ChoreographyEventKind, 0, len(page.Events))
	for _, event := range page.Events {
		kinds = append(kinds, event.Kind)
	}
	return kinds
}

// TestCloseWaitsForAClaimResolvingItsBindings: a claim reaches the first
// node's return listener and is resolving its bindings, which read the
// coordinator's snapshot baselines, when the run's close begins. The close
// fences the run, waits for that claim to be decided, and seals and removes
// the baselines only then: the ledger reads stop, refusal, seal, and the
// claim gets a clean signed refusal for the stop. Before the fix the close
// sealed and removed the baselines under the running resolution, the data
// race CI's race lane reported from a dispat release.
func TestCloseWaitsForAClaimResolvingItsBindings(t *testing.T) {
	resolution := newHeldResolution(t)
	var isTornDownUnderResolution atomic.Bool
	f := newCloseResolutionFixture(t, zerolog.Nop(), func(context.Context, string, string) (ChoreographyTaskBindings, error) {
		return ChoreographyTaskBindings{}, resolution.hold(func() error { return nil })
	})
	f.broker.onResolutionsStopped = resolution.release
	f.coordinator.snapshots.baselines["repository"] = baselineIndex{close: func() {
		isTornDownUnderResolution.Store(resolution.isRunning.Load())
		resolution.release()
	}}
	decided := f.propose()
	awaitOrFail(t, resolution.started, "the claim's resolution")

	closeErr := f.coordinator.Close(t.Context())

	require.False(t, isTornDownUnderResolution.Load(),
		"the close removed the snapshot baselines while a claim was still resolving its bindings")
	require.NoError(t, closeErr)
	require.Empty(t, f.coordinator.snapshots.baselines)
	outcome := f.awaitDecision(t, decided)
	require.NoError(t, outcome.err)
	require.True(t, outcome.receipt.Refused)
	require.Equal(t, ChoreographyRefusalStopping, outcome.receipt.RefusalReason)
	require.Equal(t, []ChoreographyEventKind{ChoreographyRunStopping, ChoreographyClaimRefused,
		ChoreographyRunSealed}, ledgerKinds(t, f.persist))
}

// TestCloseSealsWhenAResolutionOutlivesItsWait: a claim's resolution ignores
// its context and outlives the close's wait for it. The close warns, seals
// anyway and returns no error, so the run's locks go back. The baselines are
// closed under the running resolution, by the coordinator and again by the
// pinned sources that share them, without a data race; the resolution's
// next read is refused, and the claim, decided after the seal, is refused as
// sealed with no ledger write after the seal.
func TestCloseSealsWhenAResolutionOutlivesItsWait(t *testing.T) {
	previous := minimumCloseBound
	minimumCloseBound = closeResolutionTestCloseBound
	t.Cleanup(func() { minimumCloseBound = previous })
	resolution := newHeldResolution(t)
	var logs bytes.Buffer
	var logsMu sync.Mutex
	f := newCloseResolutionFixture(t, zerolog.New(lockedWriter{w: &logs, mu: &logsMu}).Level(zerolog.DebugLevel),
		nil)
	lookupErrs := make(chan error, 1)
	f.broker.resolveBindings = func(context.Context, string, string) (ChoreographyTaskBindings, error) {
		return ChoreographyTaskBindings{}, resolution.hold(func() error {
			_, _, err := f.coordinator.snapshots.lookupBaseline("repository")
			lookupErrs <- err
			return err
		})
	}
	var closes atomic.Int32
	f.coordinator.snapshots.baselines["repository"] = baselineIndex{close: func() { closes.Add(1) }}
	pinned := &PinnedRunSources{snapshots: f.coordinator.snapshots}
	decided := f.propose()
	awaitOrFail(t, resolution.started, "the claim's resolution")

	closeErr := f.coordinator.Close(t.Context())
	pinned.Close()
	sealed, err := f.persist.LedgerHead(t.Context())
	require.NoError(t, err)
	resolution.release()

	require.NoError(t, closeErr, "a resolution that outlived the wait failed the close")
	logsMu.Lock()
	logged := logs.String()
	logsMu.Unlock()
	require.Contains(t, logged, choreographyResolutionsAbandonedMessage)
	require.EqualValues(t, 1, closes.Load(), "each baseline index is removed once")
	outcome := f.awaitDecision(t, decided)
	require.NoError(t, outcome.err)
	require.True(t, outcome.receipt.Refused)
	require.Equal(t, ChoreographyRefusalSealed, outcome.receipt.RefusalReason)
	require.Equal(t, sealed.OID, outcome.receipt.FenceOID)
	require.ErrorContains(t, <-lookupErrs, "source baselines are closed",
		"the resolution's read after the close was not refused")
	after, err := f.persist.LedgerHead(t.Context())
	require.NoError(t, err)
	require.Equal(t, sealed.OID, after.OID, "the late claim wrote to the ledger after the seal")
	kinds := ledgerKinds(t, f.persist)
	require.Equal(t, ChoreographyRunSealed, kinds[len(kinds)-1])
}

// lockedWriter serializes the log lines of goroutines that log at once.
type lockedWriter struct {
	w  *bytes.Buffer
	mu *sync.Mutex
}

func (l lockedWriter) Write(line []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(line)
}

// TestClaimAfterTheFenceIsRefusedWithoutResolving: a claim bound to the
// fence's own head arrives between the fence and the seal. It is refused
// for the stop without resolving its bindings, which would capture state
// the close is about to remove.
func TestClaimAfterTheFenceIsRefusedWithoutResolving(t *testing.T) {
	var resolutions atomic.Int32
	f := newCloseResolutionFixture(t, zerolog.Nop(), func(context.Context, string, string) (ChoreographyTaskBindings, error) {
		resolutions.Add(1)
		return ChoreographyTaskBindings{}, nil
	})
	_, err := f.broker.StopClaims(t.Context())
	require.NoError(t, err)
	completeChoreographyFixtureClaim(t, f.persist, &f.claim)

	receipt, err := f.broker.AcceptClaim(t.Context(), f.claim)

	require.NoError(t, err)
	require.True(t, receipt.Refused)
	require.Equal(t, ChoreographyRefusalStopping, receipt.RefusalReason)
	require.Zero(t, resolutions.Load(), "a claim after the fence resolved its bindings")
}

// TestAPanickingResolutionGivesBackItsCount: a resolver that panics, which
// net/http recovers on the return listener, leaves no resolution counted, so
// a later close neither waits for it nor warns.
func TestAPanickingResolutionGivesBackItsCount(t *testing.T) {
	f := newCloseResolutionFixture(t, zerolog.Nop(), func(context.Context, string, string) (ChoreographyTaskBindings, error) {
		panic("a resolver panicked")
	})
	func() {
		defer func() { require.NotNil(t, recover()) }()
		_, _ = f.broker.AcceptClaim(context.Background(), f.claim)
	}()

	f.broker.mu.Lock()
	counted := f.broker.bindingResolutions
	f.broker.mu.Unlock()

	require.Zero(t, counted, "a panicked resolution is still counted")
	require.NoError(t, f.coordinator.Close(t.Context()))
}

// TestClaimAfterTheCloseIsRefusedWithoutALedgerWrite pins what a claim
// that arrives after the close already got: the receipt lookup refuses it as
// sealed, on the seal as its fence, with no resolution and no ledger write.
func TestClaimAfterTheCloseIsRefusedWithoutALedgerWrite(t *testing.T) {
	var resolutions atomic.Int32
	f := newCloseResolutionFixture(t, zerolog.Nop(), func(context.Context, string, string) (ChoreographyTaskBindings, error) {
		resolutions.Add(1)
		return ChoreographyTaskBindings{}, nil
	})
	require.NoError(t, f.coordinator.Close(t.Context()))
	sealed, err := f.persist.LedgerHead(t.Context())
	require.NoError(t, err)

	receipt, err := f.broker.AcceptClaim(t.Context(), f.claim)

	require.NoError(t, err)
	require.True(t, receipt.Refused)
	require.Equal(t, ChoreographyRefusalSealed, receipt.RefusalReason)
	require.Equal(t, sealed.OID, receipt.FenceOID)
	require.Zero(t, resolutions.Load(), "a claim after the close resolved its bindings")
	after, err := f.persist.LedgerHead(t.Context())
	require.NoError(t, err)
	require.Equal(t, sealed.OID, after.OID, "the refusal wrote to the ledger after the seal")
}

// closeWithAFailedFence closes the fixture's run on a context already done,
// so the stop fence cannot be written, and answers the ledger's head after
// it and the close's error.
func (f closeResolutionFixture) closeWithAFailedFence(t *testing.T) (ChoreographyEventCursor, error) {
	t.Helper()
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	closeErr := f.coordinator.Close(cancelled)
	head, err := f.persist.LedgerHead(t.Context())
	require.NoError(t, err)
	return head, closeErr
}

// TestClaimDecidedOnAClosingNodeWithoutAFenceGetsTheClosingAnswer: the
// close could not write the stop fence, and a claim arrives afterwards. It
// is not decided: it gets the unsettled closing answer, which the node asks
// again about, without resolving its bindings.
func TestClaimDecidedOnAClosingNodeWithoutAFenceGetsTheClosingAnswer(t *testing.T) {
	var resolutions atomic.Int32
	f := newCloseResolutionFixture(t, zerolog.Nop(), func(context.Context, string, string) (ChoreographyTaskBindings, error) {
		resolutions.Add(1)
		return ChoreographyTaskBindings{}, nil
	})
	_, closeErr := f.closeWithAFailedFence(t)
	require.ErrorContains(t, closeErr, "could not be fenced")

	_, err := f.broker.AcceptClaim(t.Context(), f.claim)

	require.ErrorContains(t, err, "before its stop fence was written")
	require.Zero(t, resolutions.Load(), "a claim on a closing node resolved its bindings")
}

// TestClaimDecidedOnAClosingNodeWithoutAFenceIsNotAFatalBinding: a claim is
// resolving its bindings across a close that could not write the stop
// fence, and the close removes the baselines under it. The claim gets the
// closing answer: the baselines the close removed are not reported as a
// fatal fault of the task's inputs, and the ledger gains no event after the
// close returned.
func TestClaimDecidedOnAClosingNodeWithoutAFenceIsNotAFatalBinding(t *testing.T) {
	resolution := newHeldResolution(t)
	f := newCloseResolutionFixture(t, zerolog.Nop(), nil)
	f.broker.resolveBindings = func(context.Context, string, string) (ChoreographyTaskBindings, error) {
		return ChoreographyTaskBindings{}, resolution.hold(func() error {
			_, _, err := f.coordinator.snapshots.lookupBaseline("repository")
			return err
		})
	}
	var fatalBindings atomic.Int32
	f.broker.onFatalBinding = func(error) { fatalBindings.Add(1) }
	f.coordinator.snapshots.baselines["repository"] = baselineIndex{close: func() {}}
	decided := f.propose()
	awaitOrFail(t, resolution.started, "the claim's resolution")
	closed, closeErr := f.closeWithAFailedFence(t)
	require.ErrorContains(t, closeErr, "could not be fenced")

	resolution.release()
	outcome := f.awaitDecision(t, decided)

	require.ErrorContains(t, outcome.err, "before its stop fence was written")
	require.Zero(t, fatalBindings.Load(), "the close's teardown was reported as a fatal input binding")
	after, err := f.persist.LedgerHead(t.Context())
	require.NoError(t, err)
	require.Equal(t, closed.OID, after.OID, "the ledger gained an event after the close returned")
}
