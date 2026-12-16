// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const pinnedClaimTestPeerAuthority = "11111111111111111111111111111111"

// pinnedClaimFixture is a first node whose only task takes the pinned input
// identity, with the complete bindings the first node derives for it.
type pinnedClaimFixture struct {
	graph    graphCarrierFixture
	persist  *GitChoreographyPersist
	broker   *FirstNodeBroker
	full     ChoreographyTaskBindings
	start    ChoreographyEventCursor
	inputs   string
	resolves *int
	logs     *lockedBuffer
}

func newPinnedClaimFixture(t *testing.T, identity string) pinnedClaimFixture {
	t.Helper()
	f := newGraphCarrierFixtureForSpec(t, true, func(spec *ChoreographyTaskSpec) {
		spec.InputIdentity = identity
	})
	policy := ChoreographyJoinPolicy{AdmissionDurationSeconds: choreographyTestAdmissionSeconds,
		Authorized: []ChoreographyAuthorizedNode{{Name: "peer", CoordinationEndpoint: f.endpoint.endpoint}}}
	persist, err := NewGitChoreographyPersist(GitChoreographyOptions{Binding: f.binding,
		Mailbox: f.endpoint.mailbox, Ledger: ChoreographyLedgerReservation{Branch: FormatChoreographyLedgerBranch(f.binding.Run), OID: f.ledgerRoot},
		BootstrapOID: f.bootstrap, GraphRootOID: f.root, InitializationCompleteOID: f.complete,
		Tasks: f.carrier.Tasks, Templates: f.carrier.Templates, JoinPolicy: policy,
		AlgorithmVersion: ChoreographyGraphAlgorithmVersion, MaxPackBytes: 1 << 20,
		VerifyFirst:  func(context.Context) error { return nil },
		VerifyResult: func(context.Context, ChoreographyResultProposal, Result, *gitx.LocalGitx) error { return nil }})
	require.NoError(t, err)
	full := ChoreographyTaskBindings{Repositories: []AssignmentRepository{{Name: "repo", Path: ".", Snapshot: f.bootstrap}},
		PredecessorResultOIDs: []string{}}
	resolves := 0
	logs := &lockedBuffer{}
	broker, err := NewFirstNodeBroker(FirstNodeBrokerOptions{Binding: f.binding, GraphRootOID: f.root,
		InitialMembershipEpochOID: f.complete, FirstNode: "first", Tasks: f.carrier.Tasks, Templates: f.carrier.Templates,
		Members:      pinnedClaimFixture{}.brokerMembers(),
		NodeCapacity: map[string]int{"first": 1, "peer": 1}, Budgets: map[string]int{ChoreographyBudgetBuild: 1},
		JoinPolicy: policy, Persist: persist, Log: zerolog.New(logs).Level(zerolog.DebugLevel),
		ResolveBindings: func(context.Context, string, string) (ChoreographyTaskBindings, error) {
			resolves++
			return full, nil
		}})
	require.NoError(t, err)
	start, err := broker.StartExecution(t.Context())
	require.NoError(t, err)
	inputs, err := ChoreographyReadyInputsDigest(f.binding, f.spec.Task, nil)
	require.NoError(t, err)
	return pinnedClaimFixture{graph: f, persist: persist, broker: broker, full: full, start: start,
		inputs: inputs, resolves: &resolves, logs: logs}
}

// brokerMembers is the first node and the one peer of the fixture.
func (pinnedClaimFixture) brokerMembers() []ChoreographyRuntimeNode {
	return []ChoreographyRuntimeNode{{Name: "first", First: true, Platform: "linux/amd64", Capacity: 1,
		AuthorityID: "0123456789abcdef0123456789abcdef"},
		{Name: "peer", Platform: "linux/amd64", Capacity: 1, AuthorityID: pinnedClaimTestPeerAuthority}}
}

func (f pinnedClaimFixture) proposal(t *testing.T, id, frameDigest string) ChoreographyClaimProposal {
	t.Helper()
	identity := ChoreographyTaskBindings{PredecessorResultOIDs: []string{}}
	identityDigest, err := DigestChoreographyTaskBindings(identity)
	require.NoError(t, err)
	pickupID := NewChoreographyPickupID()
	return ChoreographyClaimProposal{ChoreographyRunBinding: f.graph.binding, Task: f.graph.spec.Task, Attempt: 1,
		Node: "peer", Branch: f.graph.spec.Branch, ExpectedOID: f.graph.taskRoot, ExpectedLedgerOID: f.start.OID,
		GraphRootOID: f.graph.root, MembershipEpochOID: f.graph.complete, CapacityAuthorityID: pinnedClaimTestPeerAuthority,
		PickupID:      pickupID,
		LeaseIntentID: nodeSlotLeaseID(NodeSlotIntent{Run: f.graph.binding.Run, Task: f.graph.spec.Task, Attempt: 1, PickupID: pickupID}),
		LeaseWeight:   1, InputsDigest: f.inputs, TemplateDigest: f.graph.spec.TemplateDigest,
		Bindings: identity, BindingsDigest: identityDigest, FrameBindingsDigest: frameDigest, ProposalID: id}
}

// TestPinnedTaskSkipsFrameReady: the first proposal of a pinned-input task
// whose derived bindings match is accepted at once. The first node signs no
// preparation event and writes no prepared carrier, and the assignment binds
// the pinned snapshot.
func TestPinnedTaskSkipsFrameReady(t *testing.T) {
	f := newPinnedClaimFixture(t, ChoreographyInputIdentityPinned)
	digest, err := DigestChoreographyTaskBindings(f.full)
	require.NoError(t, err)
	accepted, err := f.broker.AcceptClaim(t.Context(), f.proposal(t, "pinned-first", digest))
	require.NoError(t, err)
	require.True(t, accepted.Accepted)
	require.Equal(t, 1, *f.resolves)
	decisions := f.logs.lines(t, choreographyClaimAcceptedMessage)
	require.Len(t, decisions, 1)
	require.Equal(t, "pinned-first", decisions[0][ChoreographyProposalLogField],
		"the decision names its proposal, which the mode experiments count proposals by")
	page, err := f.persist.ReadEvents(t.Context(), ChoreographyEventCursor{}, 8)
	require.NoError(t, err)
	for _, event := range page.Events {
		require.NotEqual(t, ChoreographyFrameReady, event.Kind)
	}
	require.Equal(t, ChoreographyClaimAccepted, page.Events[len(page.Events)-1].Kind)
	view, err := f.graph.endpoint.mailbox.OpenCarriedAssignment(t.Context(), accepted.AssignmentOID, 1<<20)
	require.NoError(t, err)
	require.Equal(t, digest, view.Assignment.BindingsDigest)
	require.Equal(t, f.graph.bootstrap, view.Assignment.Repositories[0].Snapshot)
}

// TestPinnedClaimRefusesDifferentFrameBindingsDigest: a node whose derived
// complete bindings differ is refused with an exact signed refusal before any
// claim is persisted; the task ref stays at its reservation, the refusal is a
// ledger event with its own reason, and the first node reports E227 once. A
// pinned claim without a digest, and a digest on a prepared-input task, are
// errors.
func TestPinnedClaimRefusesDifferentFrameBindingsDigest(t *testing.T) {
	f := newPinnedClaimFixture(t, ChoreographyInputIdentityPinned)
	forged := f.full
	forged.Repositories = []AssignmentRepository{{Name: "repo", Path: ".", Snapshot: f.graph.root}}
	forgedDigest, err := DigestChoreographyTaskBindings(forged)
	require.NoError(t, err)
	refused, err := f.broker.AcceptClaim(t.Context(), f.proposal(t, "pinned-forged", forgedDigest))
	require.NoError(t, err)
	require.True(t, refused.Refused)
	require.Equal(t, ChoreographyRefusalBindingsMismatch, refused.RefusalReason)
	require.Equal(t, f.graph.taskRoot, remoteChoreographyOID(t, f.graph.endpoint, f.graph.spec.Branch))
	page, err := f.persist.ReadEvents(t.Context(), ChoreographyEventCursor{}, 8)
	require.NoError(t, err)
	last := page.Events[len(page.Events)-1]
	require.Equal(t, ChoreographyClaimRefused, last.Kind)
	require.Equal(t, ChoreographyRefusalBindingsMismatch, last.RefusalReason)
	for _, event := range page.Events {
		require.NotEqual(t, ChoreographyClaimAccepted, event.Kind)
	}
	reports := f.logs.lines(t, pinnedBindingMismatchMessage)
	require.Len(t, reports, 1)
	require.Equal(t, CodeIntegrity, reports[0][pinnedBindingCodeLogField])
	require.Equal(t, forgedDigest, reports[0][pinnedBindingProposedLogField])
	require.Equal(t, "error", reports[0]["level"])

	missing := f.proposal(t, "pinned-missing", "")
	missing.ExpectedLedgerOID = refused.FenceOID
	_, err = f.broker.AcceptClaim(t.Context(), missing)
	require.ErrorContains(t, err, "carries no digest of its derived bindings")
	require.Equal(t, f.graph.taskRoot, remoteChoreographyOID(t, f.graph.endpoint, f.graph.spec.Branch))

	unpinned := newPinnedClaimFixture(t, "")
	_, err = unpinned.broker.AcceptClaim(t.Context(), unpinned.proposal(t, "prepared-with-digest", forgedDigest))
	require.ErrorContains(t, err, "derived bindings digest for a task with a prepared input identity")
}

// TestPeerQuarantinesRunAfterBindingsMismatchRefusal: a node whose pinned
// claim is refused because its derived bindings differ reports E227 once,
// holds no slot or lease, and proposes nothing more in that run, since the
// same pinned inputs would give the same bindings again.
func TestPeerQuarantinesRunAfterBindingsMismatchRefusal(t *testing.T) {
	fixture := newCompiledRefreshFixture(t)
	logs := &lockedBuffer{}
	fixture.worker.Log = zerolog.New(logs)
	fixture.client.claim = func(proposal ChoreographyClaimProposal) (ChoreographyReceipt, error) {
		fixture.proposals = append(fixture.proposals, proposal)
		return fixture.refusal(t, proposal, ChoreographyRefusalBindingsMismatch), nil
	}
	_, err := fixture.worker.pickCompiledTasks(t.Context(), fixture.run)
	require.NoError(t, err)
	require.True(t, fixture.run.isQuarantined)
	require.Len(t, fixture.proposals, 1)
	fixture.requireNoHeldSlots(t)
	reports := logs.lines(t, pinnedBindingMismatchMessage)
	require.Len(t, reports, 1)
	require.Equal(t, CodeIntegrity, reports[0][pinnedBindingCodeLogField])
	require.Equal(t, "error", reports[0]["level"])

	_, err = fixture.worker.pickCompiledTasks(t.Context(), fixture.run)
	require.NoError(t, err)
	require.Len(t, fixture.proposals, 1, "a quarantined run proposes nothing more on this node")
}

// expireAdmissionWindow moves the run's signed admission deadline into the
// past on the first node and its persistence, as if the window had elapsed.
func (f pinnedClaimFixture) expireAdmissionWindow(t *testing.T) {
	t.Helper()
	elapsed := time.Now().Add(-time.Minute).UTC().Format(choreographyAdmissionTimeFormat)
	f.broker.mu.Lock()
	f.broker.admissionDeadlineUTC = elapsed
	f.broker.mu.Unlock()
	f.persist.mu.Lock()
	f.persist.admissionDeadlineUTC = elapsed
	f.persist.mu.Unlock()
}

// TestPinnedRefusalLeavesNoEligibleNodeForTheNoClaimDeadline: the only node
// a worker task may run on was refused because its derived bindings differ.
// That refusal is final for the node in this run, so once the admission
// deadline has passed the task reaches the signed no-claim failure instead
// of waiting for a node that proposes nothing more. A first node restarted
// from the ledger knows the same. Any other refusal leaves the node
// eligible.
func TestPinnedRefusalLeavesNoEligibleNodeForTheNoClaimDeadline(t *testing.T) {
	f := newPinnedClaimFixture(t, ChoreographyInputIdentityPinned)
	task := f.graph.spec.Task
	require.True(t, f.broker.IsEligibleNodeAdmitted(task), "the peer may still claim")
	forged := f.full
	forged.Repositories = []AssignmentRepository{{Name: "repo", Path: ".", Snapshot: f.graph.root}}
	forgedDigest, err := DigestChoreographyTaskBindings(forged)
	require.NoError(t, err)
	refused, err := f.broker.AcceptClaim(t.Context(), f.proposal(t, "pinned-forged", forgedDigest))
	require.NoError(t, err)
	require.Equal(t, ChoreographyRefusalBindingsMismatch, refused.RefusalReason)

	require.False(t, f.broker.IsEligibleNodeAdmitted(task), "the refused peer proposes nothing more in this run")
	recovered, err := RecoverFirstNodeBroker(t.Context(), FirstNodeBrokerOptions{Binding: f.graph.binding,
		GraphRootOID: f.graph.root, InitialMembershipEpochOID: f.graph.complete, FirstNode: "first",
		Tasks: f.graph.carrier.Tasks, Templates: f.graph.carrier.Templates,
		Members:      f.brokerMembers(),
		NodeCapacity: map[string]int{"first": 1, "peer": 1}, Budgets: map[string]int{ChoreographyBudgetBuild: 1},
		JoinPolicy: f.persist.opts.JoinPolicy, Persist: f.persist, Log: zerolog.Nop()})
	require.NoError(t, err)
	require.False(t, recovered.IsEligibleNodeAdmitted(task), "a restarted first node replays the final refusal")

	f.expireAdmissionWindow(t)
	require.NoError(t, f.broker.ExpireUnclaimed(t.Context(), task))
	page, err := f.persist.ReadEvents(t.Context(), ChoreographyEventCursor{}, 16)
	require.NoError(t, err)
	require.Equal(t, ChoreographyNoClaimExpired, page.Events[len(page.Events)-1].Kind)
}

// TestOnlyAPinnedIdentityRefusalIsFinal: a refusal for any other reason
// leaves the node eligible, so the task keeps waiting for it.
func TestOnlyAPinnedIdentityRefusalIsFinal(t *testing.T) {
	f := newPinnedClaimFixture(t, ChoreographyInputIdentityPinned)
	f.broker.mu.Lock()
	f.broker.noteFinalClaimRefusalLocked("peer", ChoreographyRefusalStopping)
	f.broker.mu.Unlock()
	require.True(t, f.broker.IsEligibleNodeAdmitted(f.graph.spec.Task))
	f.expireAdmissionWindow(t)
	err := f.broker.ExpireUnclaimed(t.Context(), f.graph.spec.Task)
	require.ErrorContains(t, err, `compatible node "peer" remains admitted`)
}
