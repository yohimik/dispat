// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	choreographyLedgerErrorsUnknownTask    = "forged-unknown-task"
	choreographyLedgerErrorsKnownTask      = "build"
	choreographyLedgerErrorsNextSequence   = 3
	choreographyLedgerErrorsInitSequence   = 1
	choreographyLedgerErrorsStartSequence  = 2
	choreographyLedgerErrorsAttempt        = 1
	choreographyLedgerErrorsNode           = "node-a"
	choreographyLedgerErrorsPrior          = "forged-prior-oid"
	choreographyLedgerErrorsSlotBranch     = "forged-slot-branch"
	choreographyLedgerErrorsBadPickup      = "not-a-pickup-identity"
	choreographyLedgerErrorsOtherSecret    = "another-secret"
	choreographyLedgerErrorsForeignDigest  = "forged-inputs-digest"
	choreographyLedgerErrorsForeignOutcome = "failed"
	choreographyLedgerErrorsNoDeadlineUTC  = "2000-01-01T00:00:00Z"
)

// choreographyLedgerErrorsForge appends one signed but invalid record to the
// canonical ledger, lets a cold reader replay it and puts the ledger back.
type choreographyLedgerErrorsForge struct {
	t       *testing.T
	fixture *mailboxFixture
	persist *GitChoreographyPersist
	head    ChoreographyEventCursor
}

func newChoreographyLedgerErrorsForge(t *testing.T) *choreographyLedgerErrorsForge {
	t.Helper()
	fixture, persist, _, _ := newChoreographyLedgerFixture(t)
	head, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)
	require.Equal(t, uint64(choreographyLedgerErrorsStartSequence), head.Sequence)
	return &choreographyLedgerErrorsForge{t: t, fixture: fixture, persist: persist, head: head}
}

// commit writes an empty-tree commit with the given parents.
func (f *choreographyLedgerErrorsForge) commit(message string, parents ...string) string {
	f.t.Helper()
	plumbing := gitx.NewPlumbing(f.fixture.git)
	oid := plumbing.CommitTree(f.t.Context(), plumbing.MakeTree(f.t.Context(), nil), parents, message)
	require.NoError(f.t, plumbing.Err())
	return oid
}

// message writes a signed protocol message, by the run's signer or another.
func (f *choreographyLedgerErrorsForge) message(signer *Signer, kind MessageKind, document any,
	parents ...string) string {
	f.t.Helper()
	data, err := json.Marshal(document)
	require.NoError(f.t, err)
	oid, err := formatMessageCommit(f.t.Context(), f.fixture.git, signer, kind, data, parents, nil)
	require.NoError(f.t, err)
	return oid
}

// replay signs event as the record after parent and answers what a cold
// reader says about it. The reader must keep only the history before it.
func (f *choreographyLedgerErrorsForge) replay(parent string, sequence uint64, event ChoreographyEvent,
	extraParents ...string) error {
	f.t.Helper()
	event.Sequence = sequence
	record := choreographyLedgerRecord{ChoreographyRunBinding: f.persist.opts.Binding,
		Sequence: sequence, Event: &event}
	parents := append([]string{parent, event.TaskOID}, extraParents...)
	forged := f.message(f.fixture.signer, choreographyLedgerKind, record, parents...)
	branch := f.persist.opts.Ledger.Branch
	require.NoError(f.t, f.fixture.git.PushAdvance(f.t.Context(), f.fixture.endpoint, forged, branch, f.head.OID))
	defer func() {
		require.NoError(f.t, f.fixture.git.PushAdvance(f.t.Context(), f.fixture.endpoint, f.head.OID, branch, forged))
	}()
	reader, err := NewGitChoreographyPersist(f.persist.opts)
	require.NoError(f.t, err)
	_, readErr := reader.LedgerHead(f.t.Context())
	require.Equal(f.t, sequence-1, reader.sequence, "the refused record is not indexed")
	require.Equal(f.t, parent, reader.ledgerTip, "the reader stops at the last valid record")
	return readErr
}

func TestChoreographyLedgerErrorsRefuseForgedRecords(t *testing.T) {
	f := newChoreographyLedgerErrorsForge(t)
	opts := f.persist.opts
	graphRoot := opts.GraphRootOID
	other, err := NewSigner(choreographyLedgerErrorsOtherSecret)
	require.NoError(t, err)
	bare := f.commit("forged-bare")
	prior := f.commit("forged-prior")
	child := f.commit("forged-child", prior)
	header := Header{Protocol: ChoreographyProtocolVersion, Kind: string(KindBuild), Run: opts.Binding.Run,
		PlanDigest: opts.Binding.PlanDigest, Generation: opts.Binding.Generation,
		Task: choreographyLedgerErrorsUnknownTask, Attempt: choreographyLedgerErrorsAttempt,
		Node: choreographyLedgerErrorsNode}
	cancelEvent := func(taskOID string) ChoreographyEvent {
		return ChoreographyEvent{Kind: ChoreographyCancelIssued, Task: choreographyLedgerErrorsUnknownTask,
			Attempt: choreographyLedgerErrorsAttempt, Node: choreographyLedgerErrorsNode,
			TaskOID: taskOID, PriorTaskOID: prior}
	}
	queueEvent := func(kind ChoreographyEventKind, taskOID string) ChoreographyEvent {
		return ChoreographyEvent{Kind: kind, Task: choreographyLedgerErrorsUnknownTask,
			Attempt: choreographyLedgerErrorsAttempt, Node: choreographyLedgerErrorsNode,
			TaskOID: taskOID, PriorTaskOID: prior}
	}
	decision := func(retry bool, offered string) ChoreographyDecision {
		return ChoreographyDecision{ChoreographyRunBinding: opts.Binding, Task: choreographyLedgerErrorsUnknownTask,
			Attempt: choreographyLedgerErrorsAttempt, Node: choreographyLedgerErrorsNode,
			ResultOID: prior, OfferedOID: offered, Retry: retry, Unclaimed: true}
	}
	withdrawal := Withdrawal{Header: header, Assignment: bare, Tip: prior}
	slot := f.commit("forged-slot")
	assignment := f.commit("forged-assignment", prior)
	tests := []struct {
		name     string
		parent   string
		sequence uint64
		event    ChoreographyEvent
		extra    []string
		want     string
	}{
		{name: "admission rejected outside a package settlement", event: ChoreographyEvent{
			Kind: ChoreographyTerminal, Task: choreographyLedgerErrorsUnknownTask, TaskOID: bare,
			OutputAdmissionRejected: true}, want: choreographyLedgerEventInvalidErr},
		{name: "first record is not the initialization", parent: opts.Ledger.OID,
			sequence: choreographyLedgerErrorsInitSequence, event: ChoreographyEvent{
				Kind: ChoreographyTerminal, Task: choreographyLedgerErrorsUnknownTask, TaskOID: bare},
			want: choreographyLedgerInitFirstErr},
		{name: "initialization appears twice", event: ChoreographyEvent{
			Kind: ChoreographyInitializationComplete, Task: choreographyRunTaskID, TaskOID: graphRoot,
			GraphRootOID: graphRoot}, want: choreographyLedgerInitRepeatedErr},
		{name: "offered slot without its third parent", event: ChoreographyEvent{
			Kind: ChoreographyAssignmentOffered, Task: choreographyLedgerErrorsUnknownTask, TaskOID: bare,
			SlotOID: slot}, want: choreographyLedgerEventParentErr},
		{name: "accepted claim with a foreign pickup identity", event: ChoreographyEvent{
			Kind: ChoreographyClaimAccepted, Task: choreographyLedgerErrorsKnownTask, TaskOID: bare,
			PickupID: choreographyLedgerErrorsBadPickup}, want: choreographyAttemptPickupIdentityError},
		{name: "known task moves from another tip", event: ChoreographyEvent{
			Kind: ChoreographyTerminal, Task: choreographyLedgerErrorsKnownTask, TaskOID: bare,
			PriorTaskOID: choreographyLedgerErrorsPrior}, want: choreographyLedgerTaskTipDiffersFromSignedHistoryErr},
		{name: "blocked commit with a parent but no prior tip", event: ChoreographyEvent{
			Kind: ChoreographyBlocked, Task: choreographyLedgerErrorsUnknownTask, TaskOID: child},
			want: choreographyLedgerBlockedParentErr},
		{name: "no claim outside the signed admission deadline", event: ChoreographyEvent{
			Kind: ChoreographyNoClaimExpired, Task: choreographyLedgerErrorsUnknownTask, TaskOID: bare,
			AdmissionDeadlineUTC: choreographyLedgerErrorsNoDeadlineUTC}, want: choreographyExecutionNotStartedError},
		{name: "ready frame of an unknown task", event: ChoreographyEvent{
			Kind: ChoreographyFrameReady, Task: choreographyLedgerErrorsUnknownTask, TaskOID: bare},
			want: "signed ready-frame"},
		{name: "offered assignment without its task predecessor", event: ChoreographyEvent{
			Kind: ChoreographyAssignmentOffered, Task: choreographyLedgerErrorsUnknownTask, TaskOID: bare,
			PriorTaskOID: prior}, want: choreographyLedgerOfferedParentErr},
		{name: "offered slot without its prior notice", event: ChoreographyEvent{
			Kind: ChoreographyAssignmentOffered, Task: choreographyLedgerErrorsUnknownTask, TaskOID: child,
			PriorTaskOID: prior, SlotOID: slot, SlotBranch: choreographyLedgerErrorsSlotBranch,
			PriorSlotOID: choreographyLedgerErrorsPrior}, extra: []string{slot},
			want: choreographyLedgerSlotParentErr},
		{name: "offered slot branch without a slot", event: ChoreographyEvent{
			Kind: ChoreographyAssignmentOffered, Task: choreographyLedgerErrorsUnknownTask, TaskOID: child,
			PriorTaskOID: prior, SlotBranch: choreographyLedgerErrorsSlotBranch},
			want: choreographyLedgerSlotIncompleteErr},
		{name: "accepted claim before execution start", parent: opts.InitializationCompleteOID,
			sequence: choreographyLedgerErrorsStartSequence, event: ChoreographyEvent{
				Kind: ChoreographyClaimAccepted, Task: choreographyLedgerErrorsUnknownTask, TaskOID: bare},
			want: choreographyExecutionNotStartedError},
		{name: "accepted claim without an assignment", event: ChoreographyEvent{
			Kind: ChoreographyClaimAccepted, Task: choreographyLedgerErrorsUnknownTask, TaskOID: bare},
			want: choreographyLedgerClaimAssignmentAbsentErr},
		{name: "accepted claim not on its assignment", event: ChoreographyEvent{
			Kind: ChoreographyClaimAccepted, Task: choreographyLedgerErrorsUnknownTask, TaskOID: bare,
			AssignmentOID: assignment, GraphRootOID: graphRoot}, want: choreographyLedgerClaimAssignmentRootErr},
		{name: "accepted assignment on another predecessor", event: ChoreographyEvent{
			Kind: ChoreographyClaimAccepted, Task: choreographyLedgerErrorsUnknownTask,
			TaskOID: f.commit("forged-claim-on-bare", bare), AssignmentOID: bare, GraphRootOID: graphRoot,
			PriorTaskOID: prior}, want: choreographyLedgerAssignmentParentErr},
		{name: "accepted assignment that is no signed assignment", event: ChoreographyEvent{
			Kind: ChoreographyClaimAccepted, Task: choreographyLedgerErrorsUnknownTask,
			TaskOID: f.commit("forged-claim", assignment), AssignmentOID: assignment, GraphRootOID: graphRoot,
			PriorTaskOID: prior}, want: "the message was rejected (chain)"},
		{name: "terminal with an unreadable completed result", event: ChoreographyEvent{
			Kind: ChoreographyTerminal, Task: choreographyLedgerErrorsUnknownTask, TaskOID: bare,
			ResultReceiptOID: child, OutputOID: slot}, want: "incomplete signed completed-result query"},
		{name: "cancellation without its task predecessor", event: cancelEvent(bare),
			want: choreographyLedgerDecisionParentErr},
		{name: "cancellation commit without a message", event: cancelEvent(child), want: "the message was rejected (unreadable)"},
		{name: "cancellation signed by another key", event: cancelEvent(
			f.message(other, MessageCancel, withdrawal, prior)), want: "the message was rejected (signature)"},
		{name: "cancellation that differs from its event", event: cancelEvent(
			f.message(f.fixture.signer, MessageCancel, Withdrawal{Header: header}, prior)),
			want: choreographyLedgerCancelEventErr},
		{name: "cancellation naming another assignment", event: cancelEvent(
			f.message(f.fixture.signer, MessageCancel, withdrawal, prior)),
			want: choreographyLedgerCancelAssignmentErr},
		{name: "queue decision that differs from its event", event: queueEvent(ChoreographyRetryReady,
			f.message(f.fixture.signer, choreographyDecisionKind, ChoreographyDecision{}, prior)),
			want: choreographyLedgerQueueEventErr},
		{name: "queued retry inventing a fence", event: queueEvent(ChoreographyRetryReady,
			f.message(f.fixture.signer, choreographyDecisionKind, decision(true, bare), prior)),
			want: choreographyLedgerQueueRetryFenceErr},
		{name: "queued retry without an offered assignment", event: queueEvent(ChoreographyRetryReady,
			f.message(f.fixture.signer, choreographyDecisionKind, decision(true, ""), prior)),
			want: "execution: queue decision has no verified offered assignment"},
		{name: "final queue decision without its fence", event: queueEvent(ChoreographyTerminal,
			f.message(f.fixture.signer, choreographyDecisionKind, decision(false, bare), prior)),
			want: choreographyLedgerQueueFenceErr},
		{name: "blocked event that fails its verification", event: ChoreographyEvent{
			Kind: ChoreographyBlocked, Task: choreographyLedgerErrorsUnknownTask, TaskOID: bare},
			want: "blocked event names another task kind"},
		{name: "no claim that fails its verification", event: ChoreographyEvent{
			Kind: ChoreographyNoClaimExpired, Task: choreographyLedgerErrorsUnknownTask, TaskOID: bare,
			AdmissionDeadlineUTC: f.persist.admissionDeadlineUTC}, want: "task is absent"},
		{name: "no-claim package settlement that fails its verification", event: ChoreographyEvent{
			Kind: ChoreographyNoClaimPackageSettled, Task: choreographyLedgerErrorsUnknownTask, TaskOID: bare},
			want: "no-claim deadline cannot terminalize a noninert or eligible task"},
		{name: "joined member that fails its verification", event: ChoreographyEvent{
			Kind: ChoreographyMemberJoined, Task: choreographyRunTaskID, TaskOID: bare},
			want: "signed member join differs from pinned node identity or ledger epoch"},
		{name: "draining member that fails its verification", event: ChoreographyEvent{
			Kind: ChoreographyMemberDraining, Task: choreographyRunTaskID, TaskOID: bare},
			want: "signed member join differs from pinned node identity or ledger epoch"},
		{name: "repeated execution start", event: ChoreographyEvent{
			Kind: ChoreographyExecutionStarted, Task: choreographyRunTaskID, TaskOID: graphRoot,
			GraphRootOID: graphRoot}, want: choreographyInvalidExecutionStartError},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			f.t = t
			parent, sequence := test.parent, test.sequence
			if parent == "" {
				parent, sequence = f.head.OID, choreographyLedgerErrorsNextSequence
			}
			err := f.replay(parent, sequence, test.event, test.extra...)
			require.ErrorContains(t, err, test.want)
		})
	}
}

func TestChoreographyLedgerErrorsRefuseForgedNoClaimExpiries(t *testing.T) {
	f := newChoreographyLedgerErrorsForge(t)
	spec := f.persist.tasks[choreographyLedgerErrorsKnownTask]
	reservation := spec.ReservationOID
	other, err := NewSigner(choreographyLedgerErrorsOtherSecret)
	require.NoError(t, err)
	cause := choreographyNoClaimCause(spec.Placement)
	expiry := func(taskOID string) ChoreographyEvent {
		return ChoreographyEvent{Kind: ChoreographyNoClaimExpired, Task: spec.Task,
			Attempt: choreographyLedgerErrorsAttempt, TaskOID: taskOID, PriorTaskOID: reservation,
			GraphRootOID: f.persist.opts.GraphRootOID, MissingPlacement: string(spec.Placement),
			BlockedBy: cause, AdmissionDeadlineUTC: f.persist.admissionDeadlineUTC}
	}
	mutate := func(event ChoreographyEvent, change func(*ChoreographyEvent)) ChoreographyEvent {
		change(&event)
		return event
	}
	onReservation := f.commit("forged-no-claim", reservation)
	tests := []struct {
		name  string
		event ChoreographyEvent
		want  string
	}{
		{name: "graph root", event: mutate(expiry(onReservation), func(e *ChoreographyEvent) {
			e.GraphRootOID = choreographyLedgerErrorsPrior
		}), want: choreographyNoClaimRootReason},
		{name: "missing placement", event: mutate(expiry(onReservation), func(e *ChoreographyEvent) {
			e.MissingPlacement = choreographyLedgerErrorsPrior
		}), want: choreographyNoClaimMissingPlacementReason},
		{name: "blocking cause", event: mutate(expiry(onReservation), func(e *ChoreographyEvent) {
			e.BlockedBy = choreographyLedgerErrorsPrior
		}), want: choreographyNoClaimDocumentReason},
		{name: "commit off the reservation", event: expiry(f.commit("forged-no-claim-orphan")),
			want: choreographyNoClaimParentReason},
		{name: "message of another kind", event: expiry(f.message(f.fixture.signer, MessageCancel,
			ChoreographyNoClaimOutcome{}, reservation)), want: choreographyNoClaimKindReason},
		{name: "message signed by another key", event: expiry(f.message(other, choreographyNoClaimKind,
			ChoreographyNoClaimOutcome{}, reservation)), want: "the message was rejected (signature)"},
		{name: "document with an unknown field", event: expiry(f.message(f.fixture.signer, choreographyNoClaimKind,
			map[string]string{choreographyLedgerErrorsPrior: choreographyLedgerErrorsPrior}, reservation)),
			want: "unknown field"},
		{name: "document that differs from the event", event: expiry(f.message(f.fixture.signer,
			choreographyNoClaimKind, ChoreographyNoClaimOutcome{}, reservation)), want: choreographyNoClaimPolicyError},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			f.t = t
			err := f.replay(f.head.OID, choreographyLedgerErrorsNextSequence, test.event)
			require.ErrorContains(t, err, test.want)
		})
	}
}

func TestChoreographyLedgerErrorsRosterNeedsOneFirstNodeAndBudgets(t *testing.T) {
	node := ChoreographyRuntimeNode{Name: choreographyLedgerErrorsNode, Platform: "linux/amd64", Capacity: 1,
		First: true, AuthorityID: "0123456789abcdef0123456789abcdef"}
	badPlatform := node
	badPlatform.Platform = "linux/"
	second := node
	second.First = false
	tests := []struct {
		name   string
		roster ChoreographyRuntimeRoster
		want   string
	}{
		{name: "no nodes", want: choreographyLedgerRosterEmptyError},
		{name: "platform without an architecture", roster: ChoreographyRuntimeRoster{
			Nodes: []ChoreographyRuntimeNode{badPlatform}}, want: choreographyLedgerRosterInvalidError},
		{name: "no first node", roster: ChoreographyRuntimeRoster{
			Nodes: []ChoreographyRuntimeNode{second}}, want: choreographyLedgerFirstNodeCountError},
		{name: "budget without capacity", roster: ChoreographyRuntimeRoster{Nodes: []ChoreographyRuntimeNode{node},
			Budgets: []ChoreographyRuntimeBudget{{Name: "build"}}}, want: choreographyLedgerBudgetInvalidError},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			require.ErrorContains(t, test.roster.validate(), test.want)
		})
	}
}

func TestChoreographyLedgerErrorsRootNeedsAMailboxAndAValidRoster(t *testing.T) {
	f := newChoreographyLedgerErrorsForge(t)
	opts := f.persist.opts
	_, err := PrepareChoreographyLedgerRoot(t.Context(), ChoreographyLedgerRootOptions{})
	require.ErrorContains(t, err, choreographyLedgerRootInvalidErr)
	_, err = PrepareChoreographyLedgerRoot(t.Context(), ChoreographyLedgerRootOptions{Mailbox: opts.Mailbox,
		Binding: opts.Binding, BootstrapOID: opts.BootstrapOID})
	require.ErrorContains(t, err, choreographyLedgerRosterEmptyError)
	_, _, err = ReadChoreographyLedgerRoot(t.Context(), nil, opts.Binding, opts.BootstrapOID)
	require.ErrorContains(t, err, choreographyLedgerRootReadErr)
	_, _, err = ReadChoreographyLedgerRoot(t.Context(), opts.Mailbox, opts.Binding, choreographyLedgerErrorsPrior)
	require.ErrorContains(t, err, choreographyLedgerBootstrapRootErr)
}

func TestChoreographyLedgerErrorsSealNeedsStoppedClaims(t *testing.T) {
	f := newChoreographyLedgerErrorsForge(t)
	persist := f.persist
	_, err := persist.SealRun(t.Context(), false)
	require.ErrorContains(t, err, choreographyLedgerStopBeforeSealErr)
	stopped, err := persist.StopClaims(t.Context())
	require.NoError(t, err)
	_, err = persist.SealRun(t.Context(), false)
	require.ErrorContains(t, err, choreographyLedgerUnfinishedTaskSealErr)
	t.Run("lost push", func(t *testing.T) {
		choreographyGitErrorsInstall(t, persist, choreographyGitErrorsAtomicPush, choreographyGitErrorsNoEarlyCalls)
		_, err := persist.SealRun(t.Context(), true)
		require.ErrorIs(t, err, choreographyGitErrorsRemoteCause)
	})
	require.Equal(t, stopped.OID, remoteChoreographyOID(t, f.fixture, persist.opts.Ledger.Branch))
	restarted, err := NewGitChoreographyPersist(persist.opts)
	require.NoError(t, err)
	sealed, err := restarted.SealRun(t.Context(), true)
	require.NoError(t, err)
	again, err := restarted.SealRun(t.Context(), false)
	require.NoError(t, err)
	require.Equal(t, sealed, again, "a sealed run answers its seal again")
}
