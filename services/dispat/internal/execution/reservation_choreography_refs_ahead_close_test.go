// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	// refsAheadQuietWait is how long a test waits to see that a call has not
	// returned while the push it must wait for is held.
	refsAheadQuietWait = 200 * time.Millisecond
	// refsAheadTestWait bounds every wait for something that must happen.
	refsAheadTestWait = 10 * time.Second
	// refsAheadTestCloseBound is the close bound of the run whose close
	// cannot wait for the push in flight.
	refsAheadTestCloseBound = 300 * time.Millisecond
	// refsAheadProbeOfferDelay is how long the probe offer is held.
	refsAheadProbeOfferDelay = 300 * time.Millisecond
)

// gatedPhaseAPush holds the first atomic create, phase A's push, until
// open is called. A push whose context ends first returns at once and still
// lands once the gate opens, as a remote that received a push applies it
// after a client that gave up; with isDeaf it does not return before the
// gate opens, as a git process that does not answer its stop. With failWith
// it answers that error once the gate opens and pushes nothing.
type gatedPhaseAPush struct {
	transportx
	isDeaf   bool
	failWith error
	entered  chan struct{}
	release  chan struct{}
	landed   chan error
	first    sync.Once
	opened   sync.Once
}

func newGatedPhaseAPush(t *testing.T, remote transportx) *gatedPhaseAPush {
	t.Helper()
	gate := &gatedPhaseAPush{transportx: remote, entered: make(chan struct{}),
		release: make(chan struct{}), landed: make(chan error, 1)}
	t.Cleanup(gate.open)
	return gate
}

func (g *gatedPhaseAPush) open() { g.opened.Do(func() { close(g.release) }) }

func (g *gatedPhaseAPush) PushCreateAtomic(ctx context.Context, endpoint string, refs []gitx.CreateRef) error {
	isFirst := false
	g.first.Do(func() { isFirst = true })
	if !isFirst {
		return g.transportx.PushCreateAtomic(ctx, endpoint, refs)
	}
	close(g.entered)
	if g.isDeaf {
		<-g.release
		err := g.transportx.PushCreateAtomic(context.WithoutCancel(ctx), endpoint, refs)
		g.landed <- err
		return err
	}
	select {
	case <-g.release:
		if g.failWith != nil {
			g.landed <- g.failWith
			return g.failWith
		}
		err := g.transportx.PushCreateAtomic(ctx, endpoint, refs)
		g.landed <- err
		return err
	case <-ctx.Done():
		go func() {
			<-g.release
			g.landed <- g.transportx.PushCreateAtomic(context.Background(), endpoint, refs)
		}()
		return ctx.Err()
	}
}

// startHeldPhaseA starts the writer of the fixture's one command task with
// phase A's push held at the gate, and waits until that push has started.
func (f aheadFixture) startHeldPhaseA(t *testing.T) *gatedPhaseAPush {
	t.Helper()
	return f.startGatedPhaseA(t, newGatedPhaseAPush(t, f.mailbox.mailbox.remote))
}

// startGatedPhaseA is startHeldPhaseA with the gate given.
func (f aheadFixture) startGatedPhaseA(t *testing.T, gate *gatedPhaseAPush) *gatedPhaseAPush {
	t.Helper()
	f.mailbox.mailbox.remote = gate
	f.coordinator.ReserveChoreographyTasksAhead([]ChoreographyReservationDraft{{Task: "core:build",
		Kind: KindBuild, MaxAttempts: maxPlacementAttempts}})
	f.coordinator.startReservationsAhead(t.Context())
	select {
	case <-gate.entered:
	case <-time.After(refsAheadTestWait):
		t.Fatal("phase A never pushed")
	}
	return gate
}

func awaitError(t *testing.T, failed <-chan error, what string) error {
	t.Helper()
	select {
	case err := <-failed:
		return err
	case <-time.After(refsAheadTestWait):
		t.Fatalf("%s never returned", what)
		return nil
	}
}

func requireQuiet(t *testing.T, failed <-chan error, why string) {
	t.Helper()
	select {
	case err := <-failed:
		t.Fatalf("%s: returned %v", why, err)
	case <-time.After(refsAheadQuietWait):
	}
}

// A close never stops a push of phase A that has started: it waits for the
// push, then deletes every ref it created at its exact OID, so no ref can
// land after the close has read the mailbox.
func TestCloseWaitsForThePhaseAPushInFlightAndDeletesWhatItCreated(t *testing.T) {
	f := newAheadFixture(t)
	gate := f.startHeldPhaseA(t)
	closed := make(chan error, 1)

	go func() { closed <- f.coordinator.Close(t.Context()) }()

	requireQuiet(t, closed, "the close did not wait for the push in flight")
	gate.open()
	require.NoError(t, awaitError(t, closed, "the close"))
	require.NoError(t, awaitError(t, gate.landed, "phase A's push"))
	require.Empty(t, f.mailbox.remoteBranches(t), "the close deletes every ref the push created")
}

// A close whose bound ends before the push in flight has an outcome reports
// with W244 every ref of that push, since each can still land; and they do.
// The push ends on its own bound, the close's, with its outcome unknown; or,
// where it does not answer that bound, the close stops waiting for it.
func TestCloseThatCannotWaitForThePhaseAPushReportsItsRefs(t *testing.T) {
	previous := minimumCloseBound
	minimumCloseBound = refsAheadTestCloseBound
	t.Cleanup(func() { minimumCloseBound = previous })
	for name, isDeaf := range map[string]bool{"the push ends unknown": false, "the push does not answer": true} {
		t.Run(name, func(t *testing.T) {
			f := newAheadFixture(t)
			gate := newGatedPhaseAPush(t, f.mailbox.mailbox.remote)
			gate.isDeaf = isDeaf
			f.startGatedPhaseA(t, gate)

			err := f.coordinator.Close(t.Context())

			require.Error(t, err)
			require.Equal(t, CodeTransportRetained, config.DiagnosticCode(err))
			for _, ref := range f.inertRefs() {
				require.ErrorContains(t, err, ref, "every ref of the push in flight is reported")
			}
			f.coordinator.mu.Lock()
			unsettled := slices.Clone(f.coordinator.refsAheadUnsettled)
			f.coordinator.mu.Unlock()
			require.ElementsMatch(t, f.inertRefs(), unsettled, "the close names them as refs that may still land")
			if isDeaf {
				require.Contains(t, f.log.String(), choreographyRefsAheadStillPushingMessage)
			}
			gate.open()
			require.NoError(t, awaitError(t, gate.landed, "phase A's push"))
			require.ElementsMatch(t, f.inertRefs(), f.mailbox.remoteBranches(t), "the refs reported did land")
		})
	}
}

// An interrupt while graph initialization waits for phase A joins the real
// writer, push included, before it answers: nothing runs on after it, and
// the refs pushed stay owned, so the close deletes them.
func TestInterruptedGraphInitializationWaitsForThePhaseAPush(t *testing.T) {
	f := newAheadFixture(t)
	gate := f.startHeldPhaseA(t)
	ctx, cancel := context.WithCancel(t.Context())
	failed := make(chan error, 1)
	go func() {
		_, err := f.coordinator.InitializeChoreographyTasks(ctx,
			ChoreographyInitialization{BootstrapOID: f.coordinator.BootstrapOID, Tasks: f.tasks,
				Templates: f.templates, SemanticGraphDigest: "semantic-stage-graph",
				Budgets: []ChoreographyRuntimeBudget{{Name: ChoreographyBudgetBuild, Capacity: 1}}})
		failed <- err
	}()
	time.Sleep(refsAheadQuietWait / 4)

	cancel()

	requireQuiet(t, failed, "graph initialization answered the interrupt while phase A still pushed")
	gate.open()
	require.ErrorIs(t, awaitError(t, failed, "graph initialization"), context.Canceled)
	require.NoError(t, awaitError(t, gate.landed, "phase A's push"))
	require.ElementsMatch(t, f.inertRefs(), f.mailbox.remoteBranches(t))
	require.False(t, f.coordinator.choreographyInitialized)
	require.NoError(t, f.coordinator.Close(t.Context()))
	require.Empty(t, f.mailbox.remoteBranches(t))
}

// withCommandTasks replaces the fixture's graph with one command task per
// name beside the virtual gate.
func (f *aheadFixture) withCommandTasks(t *testing.T, names ...string) {
	t.Helper()
	f.tasks, f.templates = nil, nil
	for _, name := range names {
		template := ChoreographyCompiledTemplate{Task: name, Kind: KindBuild, Weight: 1}
		digest, err := DigestChoreographyCompiledTemplate(template)
		require.NoError(t, err)
		f.templates = append(f.templates, template)
		f.tasks = append(f.tasks, ChoreographyTaskSpec{Task: name, Kind: KindBuild,
			Budget: ChoreographyBudgetBuild, Weight: 1, Placement: PlacementAnyNode, TemplateDigest: digest,
			EligibleNodes: []string{"first", "peer"}})
	}
	f.tasks = append(f.tasks, ChoreographyTaskSpec{Task: "core:relay", Virtual: true})
	var err error
	f.coordinator.GraphDigest, err = DigestChoreographyLogicalGraph(ChoreographyLogicalGraphInventory{
		Binding: ChoreographyRunBinding{Run: f.coordinator.Run, Generation: f.coordinator.Generation,
			PlanDigest: f.coordinator.PlanDigest},
		AlgorithmVersion: f.coordinator.AlgorithmVersion, SemanticGraphDigest: "semantic-stage-graph",
		Tasks: f.tasks, Templates: f.templates})
	require.NoError(t, err)
}

// A fixed graph that needs a command task phase A never pushed is refused,
// even where phase A pushed as many refs as the graph needs: the graph's
// refs are pushed once, and the task would have none.
func TestRefsPushedAheadMissingATaskTheGraphNeedsRefuseTheRun(t *testing.T) {
	f := newAheadFixture(t)
	f.withCommandTasks(t, "core:build", "core:lint")
	f.writeAhead(t,
		ChoreographyReservationDraft{Task: "core:build", Kind: KindBuild, MaxAttempts: maxPlacementAttempts},
		ChoreographyReservationDraft{Task: "core:test", Kind: KindBuild, MaxAttempts: maxPlacementAttempts})

	err := f.tryInitialize(t)

	require.ErrorContains(t, err, fmt.Sprintf(choreographyRefsAheadMissingErrorFormat, "core:lint"))
	f.requireNoPhaseB(t)
	require.False(t, f.coordinator.choreographyInitialized)
	require.NoError(t, f.coordinator.Close(t.Context()))
	require.Empty(t, f.mailbox.remoteBranches(t))
}

// ledgerCreateFault answers phase B's create, the one that holds the
// ledger, with err and pushes nothing; with isUnread, every exact read of
// the ledger fails too.
type ledgerCreateFault struct {
	transportx
	ledger   string
	err      error
	isUnread bool
}

func (l *ledgerCreateFault) PushCreateAtomic(ctx context.Context, endpoint string, refs []gitx.CreateRef) error {
	if slices.ContainsFunc(refs, func(ref gitx.CreateRef) bool { return ref.Branch == l.ledger }) {
		return l.err
	}
	return l.transportx.PushCreateAtomic(ctx, endpoint, refs)
}

func (l *ledgerCreateFault) ListRemoteHeadsExact(ctx context.Context, endpoint string,
	branches []string) ([]gitx.RemoteHead, error) {
	if l.isUnread && slices.Contains(branches, l.ledger) {
		return nil, errors.New("listing failed")
	}
	return l.transportx.ListRemoteHeadsExact(ctx, endpoint, branches)
}

// initializeRecorded is graph initialization as a run does it, recording
// the ledger root first, with the first node's own mailbox registered as a
// run registers it, so the close can reach the ledger and the graph root.
func (f aheadFixture) initializeRecorded(t *testing.T) error {
	t.Helper()
	f.coordinator.mailboxes[f.coordinator.Local.Name] = f.mailbox.mailbox
	_, err := f.coordinator.InitializeChoreographyTasks(t.Context(),
		ChoreographyInitialization{BootstrapOID: f.coordinator.BootstrapOID, Tasks: f.tasks,
			Templates: f.templates, SemanticGraphDigest: "semantic-stage-graph",
			Budgets:          []ChoreographyRuntimeBudget{{Name: ChoreographyBudgetBuild, Capacity: 1}},
			OnPreparedLedger: func(ChoreographyLedgerReservation) error { return nil }})
	return err
}

// A ledger create the mailbox refused applied nothing: once an exact read
// shows neither the ledger nor the graph root, the close deletes the inert
// refs as for a refused preflight (§28.4). An ambiguous create, or a read
// that cannot tell, keeps every ref and says so.
func TestRefusedLedgerCreateDeletesTheInertRefsOnlyWhereNoLedgerIsRead(t *testing.T) {
	ledger := FormatChoreographyLedgerBranch("run")
	for name, tc := range map[string]struct {
		err      error
		isUnread bool
		isKept   bool
		says     string
	}{
		"refused by a hook": {err: fmt.Errorf("push: %w", gitx.ErrRemoteRefused),
			says: choreographyInitLedgerAbsentMessage},
		"refused by a lease": {err: fmt.Errorf("push: %w", gitx.ErrLeaseRejected),
			says: choreographyInitLedgerAbsentMessage},
		"refused, and the read fails": {err: fmt.Errorf("push: %w", gitx.ErrRemoteRefused), isUnread: true,
			isKept: true, says: choreographyInitLedgerUnreadMessage},
		"ambiguous": {err: fmt.Errorf("push: %w", gitx.ErrPushUnknown), isKept: true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newAheadFixture(t)
			f.writeAhead(t, ChoreographyReservationDraft{Task: "core:build", Kind: KindBuild,
				MaxAttempts: maxPlacementAttempts})
			f.mailbox.mailbox.remote = &ledgerCreateFault{transportx: f.mailbox.mailbox.remote, ledger: ledger,
				err: tc.err, isUnread: tc.isUnread}

			require.Error(t, f.initializeRecorded(t))
			require.True(t, f.coordinator.choreographyInitialized)

			err := f.coordinator.Close(t.Context())

			if tc.isKept {
				require.EqualError(t, err, coordinatorInitializedBrokerMissingError)
				require.ElementsMatch(t, f.inertRefs(), f.mailbox.remoteBranches(t), "every ref is kept")
			} else {
				require.NoError(t, err)
				require.Empty(t, f.mailbox.remoteBranches(t), "no ledger, so no claim: the refs are deleted")
			}
			if tc.says != "" {
				require.Contains(t, f.log.String(), tc.says)
			}
		})
	}
}

// A create refused because the graph root is already there is refused, and
// the read finds that graph root: the close keeps every ref and deletes
// nothing it did not create.
func TestRefusedLedgerCreateBesideAGraphRootKeepsTheRefs(t *testing.T) {
	f := newAheadFixture(t)
	f.writeAhead(t, ChoreographyReservationDraft{Task: "core:build", Kind: KindBuild,
		MaxAttempts: maxPlacementAttempts})
	graphRoot := FormatChoreographyGraphRootBranch(f.coordinator.Run)
	foreign := foreignCommit(t, f.mailbox.endpoint, graphRoot)

	err := f.initializeRecorded(t)

	require.Error(t, err)
	require.ErrorIs(t, err, gitx.ErrLeaseRejected)
	require.EqualError(t, f.coordinator.Close(t.Context()), coordinatorInitializedBrokerMissingError)
	require.Contains(t, f.log.String(), choreographyInitLedgerPresentMessage)
	require.ElementsMatch(t, append(f.inertRefs(), graphRoot), f.mailbox.remoteBranches(t))
	require.Equal(t, foreign, f.mailbox.remoteTip(t, graphRoot))
}

// probeOfferDelay holds the probe offer and records when it ended, and when
// the first atomic create started.
type probeOfferDelay struct {
	transportx
	mu          sync.Mutex
	offerEnded  time.Time
	createStart time.Time
}

func (p *probeOfferDelay) PushCreate(ctx context.Context, endpoint, oid, branch string) error {
	if !strings.Contains(branch, "-probe-") {
		return p.transportx.PushCreate(ctx, endpoint, oid, branch)
	}
	time.Sleep(refsAheadProbeOfferDelay)
	err := p.transportx.PushCreate(ctx, endpoint, oid, branch)
	p.mu.Lock()
	p.offerEnded = time.Now()
	p.mu.Unlock()
	return err
}

func (p *probeOfferDelay) PushCreateAtomic(ctx context.Context, endpoint string, refs []gitx.CreateRef) error {
	p.mu.Lock()
	if p.createStart.IsZero() {
		p.createStart = time.Now()
	}
	p.mu.Unlock()
	return p.transportx.PushCreateAtomic(ctx, endpoint, refs)
}

// Phase A starts only once every probe is offered: the probes the nodes wait
// for never queue behind it.
func TestPhaseAStartsOnlyOnceTheProbesAreOffered(t *testing.T) {
	limits := TransferLimits{MaxManifestBytes: 1 << 20}
	f, node := newPreflightAheadFixture(t, answeredPreflight)
	delay := &probeOfferDelay{transportx: f.mailbox.mailbox.remote}
	f.mailbox.mailbox.remote = delay
	node.answer(t, node.node.signer, func(assignment Assignment, offered string) any {
		f.awaitInertRefs()
		return slotAuthorityReport(healthyReport(limits))(assignment, offered)
	})

	require.NoError(t, f.coordinator.Preflight(t.Context(), nil))

	delay.mu.Lock()
	defer delay.mu.Unlock()
	require.False(t, delay.offerEnded.IsZero(), "the probe was offered")
	require.False(t, delay.createStart.IsZero(), "phase A pushed")
	require.True(t, delay.createStart.After(delay.offerEnded),
		"phase A started %s before the probe offer ended", delay.offerEnded.Sub(delay.createStart))
}

// startPushCounter records every push of the first node and when the node
// answered its probe.
type startPushCounter struct {
	transportx
	mu       sync.Mutex
	pushes   []string
	answered int
}

func (s *startPushCounter) note(push string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pushes = append(s.pushes, push)
}

func (s *startPushCounter) markAnswered() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answered = len(s.pushes)
}

func (s *startPushCounter) PushCreate(ctx context.Context, endpoint, oid, branch string) error {
	s.note("create " + branch)
	return s.transportx.PushCreate(ctx, endpoint, oid, branch)
}

func (s *startPushCounter) PushCreateAtomic(ctx context.Context, endpoint string, refs []gitx.CreateRef) error {
	branches := make([]string, 0, len(refs))
	for _, ref := range refs {
		branches = append(branches, ref.Branch)
	}
	s.note("atomic create " + strings.Join(branches, " "))
	return s.transportx.PushCreateAtomic(ctx, endpoint, refs)
}

func (s *startPushCounter) PushAdvance(ctx context.Context, endpoint, oid, branch, expectedOld string) error {
	s.note("advance " + branch)
	return s.transportx.PushAdvance(ctx, endpoint, oid, branch, expectedOld)
}

func (s *startPushCounter) PushAtomicAdvances(ctx context.Context, endpoint string, refs []gitx.BranchAdvance) error {
	s.note(fmt.Sprintf("atomic advance of %d refs", len(refs)))
	return s.transportx.PushAtomicAdvances(ctx, endpoint, refs)
}

// The pushes of one start, from the probe offer to the notices, and where
// the task ref push sits: phase A is pushed before the node answers its
// probe, and phase B creates only the ledger and the graph root, so the
// start makes one atomic create more than graph initialization alone made
// (2 against 1), and no other push more.
func TestStartPushesTheTaskRefsBeforeTheProbeReply(t *testing.T) {
	limits := TransferLimits{MaxManifestBytes: 1 << 20}
	f, node := newPreflightAheadFixture(t, answeredPreflight)
	counter := &startPushCounter{transportx: f.mailbox.mailbox.remote}
	f.mailbox.mailbox.remote = counter
	taskRef := FormatChoreographyTaskBranch(f.coordinator.Run, "core:build")
	node.answer(t, node.node.signer, func(assignment Assignment, offered string) any {
		f.awaitInertRefs()
		counter.markAnswered()
		return slotAuthorityReport(healthyReport(limits))(assignment, offered)
	})
	require.NoError(t, f.coordinator.Preflight(t.Context(), nil))

	f.initialize(t)

	counter.mu.Lock()
	defer counter.mu.Unlock()
	taskPush := slices.IndexFunc(counter.pushes, func(push string) bool { return strings.Contains(push, taskRef) })
	creates := 0
	for _, push := range counter.pushes {
		if strings.HasPrefix(push, "atomic create ") {
			creates++
		}
	}
	t.Logf("pushes of the start: %d; the task ref push is push %d, the probe reply came after push %d; %q",
		len(counter.pushes), taskPush+1, counter.answered, counter.pushes)
	require.GreaterOrEqual(t, taskPush, 0)
	require.Less(t, taskPush, counter.answered, "the task ref is pushed before the node answers its probe")
	require.Equal(t, 2, creates, "phase A and phase B: one atomic create more than before")
	last := counter.pushes[slices.IndexFunc(counter.pushes[taskPush+1:], func(push string) bool {
		return strings.HasPrefix(push, "atomic create ")
	})+taskPush+1]
	require.NotContains(t, last, taskRef, "phase B never pushes a task ref again")
	require.Contains(t, last, FormatChoreographyGraphRootBranch(f.coordinator.Run))
}

// phaseAPushFault answers phase A's push, the first atomic create, with err
// and pushes nothing; it keeps that push's endpoint and refs.
type phaseAPushFault struct {
	transportx
	err      error
	first    sync.Once
	endpoint string
	refs     []gitx.CreateRef
}

func (p *phaseAPushFault) PushCreateAtomic(ctx context.Context, endpoint string, refs []gitx.CreateRef) error {
	isFirst := false
	p.first.Do(func() { isFirst = true })
	if isFirst {
		p.endpoint, p.refs = endpoint, slices.Clone(refs)
		return p.err
	}
	return p.transportx.PushCreateAtomic(ctx, endpoint, refs)
}

// A phase A push whose outcome is unknown may still land, so the close
// reports its refs with W244 although none is there yet; one the mailbox
// refused applied nothing and never will, and the close reports nothing.
func TestClosedRunReportsThePhaseAPushWhoseOutcomeIsUnknown(t *testing.T) {
	for name, tc := range map[string]struct {
		err        error
		isReported bool
	}{
		"unknown": {err: fmt.Errorf("push: %w", gitx.ErrPushUnknown), isReported: true},
		"refused": {err: fmt.Errorf("push: %w", gitx.ErrRemoteRefused)},
	} {
		t.Run(name, func(t *testing.T) {
			f := newAheadFixture(t)
			f.mailbox.mailbox.remote = &phaseAPushFault{transportx: f.mailbox.mailbox.remote, err: tc.err}
			f.writeAhead(t, ChoreographyReservationDraft{Task: "core:build", Kind: KindBuild,
				MaxAttempts: maxPlacementAttempts})
			require.Contains(t, f.log.String(), choreographyRefsAheadFailedMessage)

			err := f.coordinator.Close(t.Context())

			require.Empty(t, f.mailbox.remoteBranches(t))
			if !tc.isReported {
				require.NoError(t, err)
				return
			}
			require.Equal(t, CodeTransportRetained, config.DiagnosticCode(err))
			for _, ref := range f.inertRefs() {
				require.ErrorContains(t, err, ref)
			}
		})
	}
}
