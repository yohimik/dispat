// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// refsAheadPeer is the peer of the preflight fixtures: the node the
// coordinator fixture's answer plays.
const refsAheadPeer = "build-a"

// inertRefs are the refs phase A pushes for the fixture's graph: one task
// ref and the slot root of each authorized node.
func (f aheadFixture) inertRefs() []string {
	refs := []string{FormatChoreographyTaskBranch(f.coordinator.Run, "core:build")}
	for _, node := range f.coordinator.JoinPolicy.Authorized {
		refs = append(refs, FormatSlotBranch(node.Name, f.coordinator.Run, choreographyParticipationSlotIndex))
	}
	return refs
}

// rootsAheadWithoutPush is a writer that wrote the roots of drafts and
// stopped before phase A, as one whose slot roots could not be prepared.
func (f aheadFixture) rootsAheadWithoutPush(t *testing.T, drafts ...ChoreographyReservationDraft) map[string]preparedChoreographyReservation {
	t.Helper()
	roots := make(map[string]preparedChoreographyReservation, len(drafts))
	for _, draft := range drafts {
		reservation := f.coordinator.newChoreographyReservation(draft, f.coordinator.BootstrapOID)
		oid, err := f.mailbox.mailbox.PrepareChoreographyReservation(t.Context(), reservation)
		require.NoError(t, err)
		roots[draft.Task] = preparedChoreographyReservation{reservation: *reservation, oid: oid}
	}
	done := make(chan struct{})
	close(done)
	f.coordinator.reservationsAhead = &choreographyReservationsAhead{drafts: drafts, done: done,
		cancel: func() {}, roots: roots}
	return roots
}

// tryInitialize is graph initialization's answer, for a run it refuses.
func (f aheadFixture) tryInitialize(t *testing.T) error {
	t.Helper()
	_, err := f.coordinator.InitializeChoreographyTasks(t.Context(),
		ChoreographyInitialization{BootstrapOID: f.coordinator.BootstrapOID, Tasks: f.tasks,
			Templates: f.templates, SemanticGraphDigest: "semantic-stage-graph",
			Budgets: []ChoreographyRuntimeBudget{{Name: ChoreographyBudgetBuild, Capacity: 1}},
			OnPreparedLedger: func(ChoreographyLedgerReservation) error {
				t.Error("a refused run must not record a ledger root")
				return nil
			}})
	return err
}

// requireNoPhaseB fails where the mailbox holds a ledger, a graph root or a
// slot past its inert root.
func (f aheadFixture) requireNoPhaseB(t *testing.T) {
	t.Helper()
	for _, branch := range f.mailbox.remoteBranches(t) {
		require.False(t, strings.HasPrefix(branch, choreographyLedgerPrefix), "no ledger: %s", branch)
		require.False(t, strings.HasPrefix(branch, choreographyGraphRootPrefix), "no graph root: %s", branch)
	}
	for _, node := range f.coordinator.JoinPolicy.Authorized {
		slot := FormatSlotBranch(node.Name, f.coordinator.Run, choreographyParticipationSlotIndex)
		if !slices.Contains(f.mailbox.remoteBranches(t), slot) {
			continue
		}
		out, err := exec.Command("git", "-C", f.mailbox.endpoint, "rev-parse", slot+"^").CombinedOutput()
		require.NoError(t, err, "%s", out)
		require.Equal(t, f.coordinator.BootstrapOID, strings.TrimSpace(string(out)),
			"slot %s holds its inert root only", slot)
	}
}

// inertRefsLanded reports whether every ref of phase A is in the mailbox. It
// fails nothing, so a goroutine other than the test's may ask.
func (f aheadFixture) inertRefsLanded() bool {
	out, err := exec.Command("git", "-C", f.mailbox.endpoint, "for-each-ref", "--format=%(refname:short)",
		"refs/heads/").Output()
	if err != nil {
		return false
	}
	listed := strings.Fields(string(out))
	for _, ref := range f.inertRefs() {
		if !slices.Contains(listed, ref) {
			return false
		}
	}
	return true
}

// awaitInertRefs waits, without failing, until phase A has landed, and says
// whether it did.
func (f aheadFixture) awaitInertRefs() bool {
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if f.inertRefsLanded() {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// slotAuthorityReport is a healthy node's report with the slot authority a
// choreography roster names.
func slotAuthorityReport(report func(Assignment, string) any) func(Assignment, string) any {
	return func(assignment Assignment, offered string) any {
		result := report(assignment, offered).(Result)
		result.Report.AuthorityID = "11111111111111111111111111111111"
		return result
	}
}

// preflightFixture is the first node of aheadFixture with a peer that the
// coordinator fixture's answer plays.
func newPreflightAheadFixture(t *testing.T, preflight time.Duration) (aheadFixture, *coordinatorFixture) {
	t.Helper()
	f := newAheadFixtureFor(t, refsAheadPeer, Timeouts{Preflight: preflight})
	f.coordinator.Pool = nil
	f.coordinator.ReserveChoreographyTasksAhead([]ChoreographyReservationDraft{{Task: "core:build",
		Kind: KindBuild, MaxAttempts: maxPlacementAttempts}})
	return f, &coordinatorFixture{orchestrator: f.mailbox, node: f.mailbox.second(t), coordinator: f.coordinator}
}

// The inert refs land while the probe reply is awaited, beside the probe's
// own compare-and-swap pushes in the same process (run with -race), and
// graph initialization uses them: the roster, the graph root and the notices
// follow the passed preflight.
func TestRefsPushedAheadLandBeforeTheProbeReplyAndGraphInitializationUsesThem(t *testing.T) {
	limits := TransferLimits{MaxManifestBytes: 1 << 20}
	f, node := newPreflightAheadFixture(t, answeredPreflight)
	isLandedFirst := make(chan bool, 1)
	node.answer(t, node.node.signer, func(assignment Assignment, offered string) any {
		isLandedFirst <- f.awaitInertRefs()
		return slotAuthorityReport(healthyReport(limits))(assignment, offered)
	})

	require.NoError(t, f.coordinator.Preflight(t.Context(), nil))

	require.True(t, <-isLandedFirst, "phase A lands while the reply is awaited")
	for _, ref := range f.inertRefs() {
		require.Contains(t, f.mailbox.remoteBranches(t), ref)
	}
	f.requireNoPhaseB(t)
	require.False(t, f.coordinator.choreographyInitialized, "phase A does not mark the run initialized")
	require.Contains(t, f.log.String(), choreographyRefsAheadPushedMessage)
	require.Contains(t, f.log.String(), choreographyProbeRepliesMessage)
	recorder := &creationRecorder{transportx: f.mailbox.mailbox.remote}
	f.mailbox.mailbox.remote = recorder

	initialized := f.initialize(t)

	require.NotEmpty(t, recorder.pushes)
	for _, push := range recorder.pushes {
		for _, ref := range f.inertRefs() {
			require.NotContains(t, push, ref, "graph initialization never pushes a ref phase A pushed")
		}
	}
	require.NotEmpty(t, initialized.InitializationCompleteOID)
	require.Contains(t, f.mailbox.remoteBranches(t), FormatChoreographyGraphRootBranch(f.coordinator.Run))
	require.Contains(t, f.log.String(), choreographyRefsAheadUsedMessage)
	roster := f.coordinator.Pool.choreographyRosterNodes()
	names := make([]string, 0, len(roster))
	for _, member := range roster {
		names = append(names, member.Name)
	}
	require.ElementsMatch(t, []string{"first", refsAheadPeer}, names, "the roster names exactly the nodes that passed")
}

// Vector 64, first half: a preflight refused after phase A landed writes no
// roster, graph root or notice, and the close deletes every ref the run
// created at its exact OID, so the next run finds nothing.
func TestPreflightRefusedAfterRefsAheadLeavesNothingBehind(t *testing.T) {
	limits := TransferLimits{MaxManifestBytes: 1 << 20}
	for name, tc := range map[string]struct {
		preflight time.Duration
		report    func(Assignment, string) any
		interrupt bool
		says      string
	}{
		"a node reporting a capacity of 0": {preflight: answeredPreflight,
			report: func(assignment Assignment, offered string) any {
				result := healthyReport(limits)(assignment, offered).(Result)
				result.Report.Capacity = 0
				return result
			}, says: "capacity"},
		"a node that never answers": {preflight: silentPreflight, says: "did not pass preflight"},
		"an interrupt while the reply is awaited": {preflight: answeredPreflight, interrupt: true,
			says: "did not pass preflight"},
	} {
		t.Run(name, func(t *testing.T) {
			f, node := newPreflightAheadFixture(t, tc.preflight)
			if tc.report != nil {
				node.answer(t, node.node.signer, func(assignment Assignment, offered string) any {
					f.awaitInertRefs()
					return tc.report(assignment, offered)
				})
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			landed := make(chan bool, 1)
			go func() {
				isLanded := f.awaitInertRefs()
				if tc.interrupt {
					cancel()
				}
				landed <- isLanded
			}()

			err := f.coordinator.Preflight(ctx, nil)

			require.True(t, <-landed, "phase A lands while the reply is awaited")
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.says)
			f.requireNoPhaseB(t)
			require.False(t, f.coordinator.choreographyInitialized)
			require.NoError(t, f.coordinator.Close(t.Context()))
			require.Empty(t, f.mailbox.remoteBranches(t), "the close deletes the probe and every inert ref")
		})
	}
}

// Phase B checks what phase A pushed against the fixed graph: a ref pushed
// for another bound cannot be rewritten, so the run is refused before the
// journal records a ledger root, and its close leaves nothing.
func TestRefsPushedAheadForAnotherBoundRefuseTheRun(t *testing.T) {
	f := newAheadFixture(t)
	f.writeAhead(t, ChoreographyReservationDraft{Task: "core:build", Kind: KindBuild, MaxAttempts: 1})

	err := f.tryInitialize(t)

	require.ErrorContains(t, err, "differs from the one the fixed graph needs")
	require.Contains(t, f.log.String(), choreographyAheadRefusedMessage)
	require.NotContains(t, f.log.String(), choreographyAheadMissedMessage, "a pushed ref is never written again")
	f.requireNoPhaseB(t)
	require.False(t, f.coordinator.choreographyInitialized)
	require.NoError(t, f.coordinator.Close(t.Context()))
	require.Empty(t, f.mailbox.remoteBranches(t))
}

// A fixed graph without a task phase A pushed is refused too: the extra ref
// would be named by no graph root.
func TestRefsPushedAheadForATaskTheGraphLacksRefuseTheRun(t *testing.T) {
	f := newAheadFixture(t)
	f.writeAhead(t,
		ChoreographyReservationDraft{Task: "core:build", Kind: KindBuild, MaxAttempts: maxPlacementAttempts},
		ChoreographyReservationDraft{Task: "core:lint", Kind: KindBuild, MaxAttempts: maxPlacementAttempts})

	err := f.tryInitialize(t)

	require.ErrorContains(t, err, "2 inert task refs were pushed ahead and the fixed graph needs 1")
	f.requireNoPhaseB(t)
	require.NoError(t, f.coordinator.Close(t.Context()))
	require.Empty(t, f.mailbox.remoteBranches(t))
}

// A phase A push refused by a ref another party holds settles nothing: the
// run is refused before the roster, and its close leaves the foreign ref as
// it found it and reports it.
func TestUnsettledRefsAheadRefuseTheRunBeforeTheRoster(t *testing.T) {
	f := newAheadFixture(t)
	branch := FormatChoreographyTaskBranch(f.coordinator.Run, "core:build")
	foreign := foreignCommit(t, f.mailbox.endpoint, branch)

	f.writeAhead(t, ChoreographyReservationDraft{Task: "core:build", Kind: KindBuild,
		MaxAttempts: maxPlacementAttempts})
	err := f.tryInitialize(t)

	require.ErrorContains(t, err, "did not settle")
	require.Contains(t, f.log.String(), choreographyRefsAheadFailedMessage)
	f.requireNoPhaseB(t)
	require.Error(t, f.coordinator.Close(t.Context()), "the foreign ref is reported, never deleted")
	require.Equal(t, []string{branch}, f.mailbox.remoteBranches(t))
	out, revErr := exec.Command("git", "-C", f.mailbox.endpoint, "rev-parse", branch).CombinedOutput()
	require.NoError(t, revErr, "%s", out)
	require.Equal(t, foreign, strings.TrimSpace(string(out)))
}

// A run that passes preflight but stops before graph initialization, as one
// whose dispatch cannot open, closes like a refused one.
func TestClosedRunAfterRefsAheadDeletesThem(t *testing.T) {
	f := newAheadFixture(t)
	f.writeAhead(t, ChoreographyReservationDraft{Task: "core:build", Kind: KindBuild,
		MaxAttempts: maxPlacementAttempts})
	require.ElementsMatch(t, f.inertRefs(), f.mailbox.remoteBranches(t))

	require.NoError(t, f.coordinator.Close(t.Context()))

	require.Empty(t, f.mailbox.remoteBranches(t))
}

// foreignCommit puts a commit nobody of this run wrote at branch in the bare
// repository dir, and answers its OID.
func foreignCommit(t *testing.T, dir, branch string) string {
	t.Helper()
	tree, err := exec.Command("git", "-C", dir, "mktree").Output()
	require.NoError(t, err)
	cmd := exec.Command("git", "-C", dir, "-c", "user.name=other", "-c", "user.email=other@example.invalid",
		"commit-tree", strings.TrimSpace(string(tree)), "-m", "foreign")
	commit, err := cmd.Output()
	require.NoError(t, err)
	oid := strings.TrimSpace(string(commit))
	out, err := exec.Command("git", "-C", dir, "update-ref", "refs/heads/"+branch, oid).CombinedOutput()
	require.NoError(t, err, "%s", out)
	return oid
}

// Phase B refuses slot roots pushed ahead for a node the join policy no
// longer names, as it refuses one missing for a node it names.
func TestSlotRootsPushedAheadForAnotherRosterRefuseTheRun(t *testing.T) {
	authorized := []ChoreographyAuthorizedNode{{Name: "first"}, {Name: refsAheadPeer}}
	for name, slots := range map[string]map[string]dispatchSlot{
		"one missing":  {"first": {}},
		"one more":     {"first": {}, refsAheadPeer: {}, "build-b": {}},
		"another node": {"first": {}, "build-b": {}},
	} {
		t.Run(name, func(t *testing.T) {
			use := &refsAheadUse{refs: &choreographyRefsAhead{isAttempted: true, slots: slots}}

			state, err := use.complete(authorized)

			require.Error(t, err)
			require.Nil(t, state)
		})
	}
	use := &refsAheadUse{refs: &choreographyRefsAhead{isAttempted: true,
		slots: map[string]dispatchSlot{"first": {}, refsAheadPeer: {}}}}
	state, err := use.complete(authorized)
	require.NoError(t, err)
	require.Len(t, state.free, len(authorized))
}
