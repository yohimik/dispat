// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// aheadFixture is a first node past its bootstrap with one command task and
// a virtual gate, logging at debug into log.
type aheadFixture struct {
	mailbox     *mailboxFixture
	coordinator *Coordinator
	tasks       []ChoreographyTaskSpec
	templates   []ChoreographyCompiledTemplate
	log         *lockedBuffer
}

func newAheadFixture(t *testing.T) aheadFixture {
	t.Helper()
	return newAheadFixtureFor(t, "peer", Timeouts{})
}

// newAheadFixtureFor is that first node with its one peer named peer and the
// run's timeouts.
func newAheadFixtureFor(t *testing.T, peer string, timeouts Timeouts) aheadFixture {
	t.Helper()
	fixture := newMailboxFixture(t)
	log := &lockedBuffer{}
	coordinator := NewCoordinator("run", "plan", "generation",
		LocalNode{Name: "first", Capacity: 1, AuthorityID: "0123456789abcdef0123456789abcdef"},
		[]Link{{Name: peer, Endpoint: fixture.endpoint}},
		map[string]*GitMailbox{peer: fixture.mailbox}, fixture.signer,
		timeouts, TransferLimits{MaxManifestBytes: 1 << 20}, zerolog.New(log).Level(zerolog.TraceLevel))
	coordinator.AlgorithmVersion = ChoreographyGraphAlgorithmVersion
	coordinator.CanonicalEndpoint, coordinator.canonicalMailbox = fixture.endpoint, fixture.mailbox
	coordinator.JoinPolicy = ChoreographyJoinPolicy{AdmissionDurationSeconds: 60,
		Authorized: []ChoreographyAuthorizedNode{{Name: "first", CoordinationEndpoint: fixture.endpoint},
			{Name: peer, CoordinationEndpoint: fixture.endpoint}}}
	coordinator.Pool = NewPool(coordinator.Links, []*NodeReport{{OS: "linux", Arch: "amd64", Capacity: 1,
		AuthorityID: "11111111111111111111111111111111"}}, coordinator.Local, zerolog.Nop())
	bootstrapOID, err := fixture.mailbox.commitMessage(t.Context(), choreographyBootstrapKind,
		[]byte(`{"run":"run"}`), nil, nil)
	require.NoError(t, err)
	coordinator.BootstrapOID = bootstrapOID
	templates := []ChoreographyCompiledTemplate{{Task: "core:build", Kind: KindBuild, Weight: 1}}
	digest, err := DigestChoreographyCompiledTemplate(templates[0])
	require.NoError(t, err)
	tasks := []ChoreographyTaskSpec{
		{Task: "core:build", Kind: KindBuild, Budget: ChoreographyBudgetBuild, Weight: 1,
			Placement: PlacementAnyNode, TemplateDigest: digest, EligibleNodes: []string{"first", peer}},
		{Task: "core:relay", Virtual: true},
	}
	coordinator.GraphDigest, err = DigestChoreographyLogicalGraph(ChoreographyLogicalGraphInventory{
		Binding: ChoreographyRunBinding{Run: coordinator.Run, Generation: coordinator.Generation,
			PlanDigest: coordinator.PlanDigest},
		AlgorithmVersion: coordinator.AlgorithmVersion, SemanticGraphDigest: "semantic-stage-graph",
		Tasks: tasks, Templates: templates})
	require.NoError(t, err)
	return aheadFixture{mailbox: fixture, coordinator: coordinator, tasks: tasks, templates: templates, log: log}
}

// writeAhead writes the roots of drafts the way Preflight does once its
// probes are offered, and waits for the writer.
func (f aheadFixture) writeAhead(t *testing.T, drafts ...ChoreographyReservationDraft) map[string]preparedChoreographyReservation {
	t.Helper()
	f.coordinator.ReserveChoreographyTasksAhead(drafts)
	f.coordinator.startReservationsAhead(t.Context())
	ahead := f.coordinator.reservationsAhead
	<-ahead.done
	return ahead.roots
}

func (f aheadFixture) initialize(t *testing.T) InitializedChoreography {
	t.Helper()
	initialized, err := f.coordinator.InitializeChoreographyTasks(t.Context(),
		ChoreographyInitialization{BootstrapOID: f.coordinator.BootstrapOID, Tasks: f.tasks,
			Templates: f.templates, SemanticGraphDigest: "semantic-stage-graph",
			Budgets: []ChoreographyRuntimeBudget{{Name: ChoreographyBudgetBuild, Capacity: 1}}})
	require.NoError(t, err)
	return initialized
}

func (f aheadFixture) expectedReservation(initialized InitializedChoreography) Reservation {
	return Reservation{Header: Header{Protocol: ChoreographyProtocolVersion,
		Kind: KindBuild, Run: "run", PlanDigest: "plan", Generation: "generation",
		Task: "core:build", Attempt: 1, Branch: initialized.Tasks[0].Branch},
		BootstrapOID: f.coordinator.BootstrapOID, MaxAttempts: maxPlacementAttempts}
}

func isObjectHeld(t *testing.T, dir, oid string) bool {
	t.Helper()
	return exec.Command("git", "-C", dir, "cat-file", "-e", oid).Run() == nil
}

func TestGraphInitializationUsesTheReservationRootsWrittenAhead(t *testing.T) {
	f := newAheadFixture(t)

	roots := f.writeAhead(t, ChoreographyReservationDraft{Task: "core:build", Kind: KindBuild,
		MaxAttempts: maxPlacementAttempts})

	written := roots["core:build"].oid
	require.NotEmpty(t, written)
	require.True(t, isObjectHeld(t, f.mailbox.store, written), "the root is in the first node's own store")
	require.ElementsMatch(t, f.inertRefs(), f.mailbox.remoteBranches(t),
		"phase A pushes the inert task ref and the slot roots, and nothing else")

	initialized := f.initialize(t)

	require.Equal(t, written, initialized.Tasks[0].ReservationOID)
	require.Contains(t, f.log.String(), choreographyAheadUsedMessage)
	require.Contains(t, f.log.String(), choreographyRefsAheadUsedMessage)
	require.NotContains(t, f.log.String(), choreographyAheadMissedMessage)
	require.NoError(t, f.mailbox.mailbox.VerifyChoreographyReservation(t.Context(),
		initialized.Tasks[0].ReservationOID, f.expectedReservation(initialized), 1<<20))
}

// Where phase A did not push, graph initialization writes again a root
// written ahead for another bound, as it did before phase A existed.
func TestReservationRootWrittenAheadForAnotherBoundIsWrittenAgain(t *testing.T) {
	f := newAheadFixture(t)
	roots := f.rootsAheadWithoutPush(t, ChoreographyReservationDraft{Task: "core:build", Kind: KindBuild, MaxAttempts: 1})

	initialized := f.initialize(t)

	require.NotEqual(t, roots["core:build"].oid, initialized.Tasks[0].ReservationOID)
	require.Contains(t, f.log.String(), choreographyAheadMissedMessage)
	require.NotContains(t, f.log.String(), choreographyAheadUsedMessage)
	require.NoError(t, f.mailbox.mailbox.VerifyChoreographyReservation(t.Context(),
		initialized.Tasks[0].ReservationOID, f.expectedReservation(initialized), 1<<20))
}

func TestRefusedPreflightDiscardsTheReservationRootsAhead(t *testing.T) {
	f := newAheadFixture(t)
	f.coordinator.ReserveChoreographyTasksAhead([]ChoreographyReservationDraft{{Task: "core:build",
		Kind: KindBuild, MaxAttempts: maxPlacementAttempts}})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	require.Error(t, f.coordinator.Preflight(ctx, nil))

	require.Nil(t, f.coordinator.reservationsAhead, "a refused preflight leaves no writer and no roots")
	require.Empty(t, f.mailbox.remoteBranches(t))
	initialized := f.initialize(t)
	require.NotContains(t, f.log.String(), choreographyAheadUsedMessage)
	require.NotEmpty(t, initialized.Tasks[0].ReservationOID)
}

func TestClosedRunStopsTheReservationRootsAhead(t *testing.T) {
	f := newAheadFixture(t)
	f.writeAhead(t, ChoreographyReservationDraft{Task: "core:build", Kind: KindBuild,
		MaxAttempts: maxPlacementAttempts})

	_ = f.coordinator.Close(t.Context())

	require.Nil(t, f.coordinator.reservationsAhead)
	require.True(t, strings.Contains(f.log.String(), choreographyAheadDiscardedMessage))
}

// An interrupt while graph initialization waits for the roots written ahead
// is seen at once: the writer is stopped and joined, and the initialization
// answers the interrupt.
func TestInterruptedGraphInitializationStopsTheRootsAhead(t *testing.T) {
	f := newAheadFixture(t)
	done := make(chan struct{})
	stopped := make(chan struct{})
	f.coordinator.reservationsAhead = &choreographyReservationsAhead{done: done,
		cancel: func() {
			select {
			case <-stopped:
			default:
				close(stopped)
				close(done)
			}
		}}
	ctx, cancel := context.WithCancel(t.Context())
	failed := make(chan error, 1)
	go func() {
		_, err := f.coordinator.InitializeChoreographyTasks(ctx,
			ChoreographyInitialization{BootstrapOID: f.coordinator.BootstrapOID, Tasks: f.tasks,
				Templates: f.templates, SemanticGraphDigest: "semantic-stage-graph",
				Budgets: []ChoreographyRuntimeBudget{{Name: ChoreographyBudgetBuild, Capacity: 1}}})
		failed <- err
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-failed:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(5 * time.Second):
		t.Fatal("graph initialization did not see the interrupt while the roots were written ahead")
	}
	select {
	case <-stopped:
	default:
		t.Fatal("the writer was not stopped")
	}
	require.Empty(t, f.mailbox.remoteBranches(t), "nothing was created")
}
