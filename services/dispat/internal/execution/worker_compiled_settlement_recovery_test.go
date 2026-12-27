//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	compiledRecoveryLostReply    = "the first node's claim reply was interrupted"
	compiledRecoveryOfflineSlots = "offline-slots"
)

func TestCompiledRefusalKeepsExactProposalUntilJournalCanReleaseItsLease(t *testing.T) {
	f := newCompiledRefreshFixture(t)
	ctx := t.Context()
	replyLost := errors.New(compiledRecoveryLostReply)
	f.client.claim = func(proposal ChoreographyClaimProposal) (ChoreographyReceipt, error) {
		f.proposals = append(f.proposals, proposal)
		return ChoreographyReceipt{}, replyLost
	}
	progress, err := f.worker.pickCompiledTasks(ctx, f.run)
	require.ErrorIs(t, err, replyLost)
	require.False(t, progress)
	require.Len(t, f.proposals, 1)
	exact := f.proposals[0]
	pending := f.run.pending[exact.Task]
	require.NotNil(t, pending)
	require.Len(t, f.worker.slots, 1)

	receipt := f.refusal(t, exact, ChoreographyRefusalStale)
	expectedFence := receipt.FenceSequence
	receipt.FenceSequence = f.run.frontier.Cursor().Sequence
	f.client.claim = func(proposal ChoreographyClaimProposal) (ChoreographyReceipt, error) {
		require.Equal(t, exact, proposal)
		return receipt, nil
	}
	progress, err = f.worker.pickCompiledTasks(ctx, f.run)
	require.EqualError(t, err, fmt.Sprintf(compiledRefreshFenceErrorFormat, receipt.FenceOID, receipt.FenceSequence))
	require.False(t, progress)
	require.Same(t, pending, f.run.pending[exact.Task])
	require.Nil(t, f.run.claimRefresh)
	held, err := f.worker.NodeSlots.Held(ctx)
	require.NoError(t, err)
	require.Equal(t, []NodeSlotLease{pending.lease}, held)

	receipt.FenceSequence = expectedFence
	authority := f.worker.NodeSlots
	offline := filepath.Join(t.TempDir(), compiledRecoveryOfflineSlots)
	require.NoError(t, os.Rename(authority.dir, offline))
	progress, err = f.worker.pickCompiledTasks(ctx, f.run)
	require.ErrorIs(t, err, os.ErrNotExist)
	require.False(t, progress)
	require.Same(t, pending, f.run.pending[exact.Task])
	require.Len(t, f.worker.slots, 1)
	require.Nil(t, f.run.claimRefresh)
	require.NoError(t, os.Rename(offline, authority.dir))

	progress, err = f.worker.pickCompiledTasks(ctx, f.run)
	require.NoError(t, err)
	require.True(t, progress)
	require.Empty(t, f.run.pending)
	f.requireNoHeldSlots(t)
	require.NotNil(t, f.run.claimRefresh)
	require.Equal(t, f.fence, f.run.claimRefresh.fence)

	conflictingEvent := f.fenceEvent()
	conflictingEvent.Sequence = f.fence.Sequence
	conflictingEvent.LedgerOID = exact.ExpectedLedgerOID
	badPage := ChoreographyEventPage{Cursor: f.fence, Head: f.fence, Events: []ChoreographyEvent{conflictingEvent}}
	f.client.poll = func(ChoreographyEventRequest) (ChoreographyEventPage, error) { return badPage, nil }
	_, err = f.worker.pollCompiledEvents(ctx, f.run)
	require.EqualError(t, err, fmt.Sprintf(compiledRefreshFenceErrorFormat, receipt.FenceOID, receipt.FenceSequence))
	require.Equal(t, exact.ExpectedLedgerOID, f.run.frontier.Cursor().OID)
	require.Equal(t, f.fence, f.run.claimRefresh.fence)

	f.client.poll = func(ChoreographyEventRequest) (ChoreographyEventPage, error) { return f.page(f.fenceEvent()), nil }
	progress, err = f.worker.pollCompiledEvents(ctx, f.run)
	require.NoError(t, err)
	require.True(t, progress)
	require.Nil(t, f.run.claimRefresh)
	require.Equal(t, f.fence, f.run.frontier.Cursor())
}

func TestCompiledAcceptedClaimKeepsCapacityUntilItsFetchedGrantCanBeUsed(t *testing.T) {
	f := newNodeSlotColdRecoveryFixture(t)
	ctx := t.Context()
	persist, w := f.persist, f.worker
	locator := f.intent.Recovery
	proposal := ChoreographyClaimProposal{ChoreographyRunBinding: locator.Binding,
		Task: f.intent.Task, Attempt: f.intent.Attempt, Node: w.Node, Branch: locator.TaskBranch,
		ExpectedOID: locator.ExpectedTaskOID, PickupID: NewChoreographyPickupID(),
		InputsDigest: persist.tasks[f.intent.Task].InputsDigest, ProposalID: t.Name()}
	completeChoreographyFixtureClaim(t, persist, &proposal)
	accepted, err := persist.PersistClaim(ctx, proposal)
	require.NoError(t, err)
	require.True(t, accepted.Accepted)
	receipt := accepted
	client := &fakeWorkerReturn{claim: func(sent ChoreographyClaimProposal) (ChoreographyReceipt, error) {
		require.Equal(t, proposal, sent)
		return receipt, nil
	}}
	channel := &workerReturnChannel{binding: proposal.ChoreographyRunBinding, client: client}
	run := &workerCompiledRun{binding: channel.binding, bootstrapOID: locator.BootstrapOID,
		rootOID: locator.GraphRootOID, templates: persist.templates, channel: channel,
		pending: make(map[string]*workerCompiledClaim)}
	spec := persist.tasks[proposal.Task]
	w.Report.AuthorityID = w.NodeSlots.AuthorityID()
	w.slots = make(chan struct{}, nodeSlotDurableWeight)
	w.slots <- struct{}{}
	tentative := Assignment{Header: Header{Protocol: ChoreographyProtocolVersion, Kind: spec.Kind,
		Run: proposal.Run, Task: proposal.Task, Attempt: proposal.Attempt, Branch: proposal.Branch},
		Weight: spec.Weight, BootstrapOID: locator.BootstrapOID}
	lease, acquired, err := w.reserveNodeSlot(ctx, tentative, channel, proposal)
	require.NoError(t, err)
	require.True(t, acquired)
	pending := &workerCompiledClaim{proposal: proposal, lease: lease}
	run.pending[proposal.Task] = pending

	receipt.OID = locator.GraphRootOID
	state, err := w.settleCompiledClaim(ctx, run, pending)
	var rejection *Rejection
	require.ErrorAs(t, err, &rejection)
	require.Equal(t, ReasonChain, rejection.Reason)
	require.Equal(t, compiledClaimUnsettled, state)
	require.Same(t, pending, run.pending[proposal.Task])
	f.requireFull(lease)

	receipt = accepted
	maxBytes := w.Report.Limits.MaxManifestBytes
	w.Report.Limits.MaxManifestBytes = nodeSlotDurableWeight
	state, err = w.settleCompiledClaim(ctx, run, pending)
	require.Error(t, err, "an unreadable carried assignment cannot start a claim")
	require.Equal(t, compiledClaimUnsettled, state)
	require.Same(t, pending, run.pending[proposal.Task])
	w.Report.Limits.MaxManifestBytes = maxBytes

	run.bootstrapOID = locator.GraphRootOID
	state, err = w.settleCompiledClaim(ctx, run, pending)
	require.EqualError(t, err, compiledNoticeIdentityError)
	require.Equal(t, compiledClaimUnsettled, state)
	require.Same(t, pending, run.pending[proposal.Task])
	run.bootstrapOID = locator.BootstrapOID

	template := persist.templates[proposal.Task]
	differentTemplate := template
	differentTemplate.Weight += nodeSlotDurableWeight
	run.templates = map[string]ChoreographyCompiledTemplate{proposal.Task: differentTemplate}
	state, err = w.settleCompiledClaim(ctx, run, pending)
	require.ErrorContains(t, err, invalidCompiledTemplateDigestReason)
	require.Equal(t, compiledClaimUnsettled, state)
	require.Same(t, pending, run.pending[proposal.Task])
	require.Len(t, w.slots, 1)
	f.requireFull(lease)

	run.templates = persist.templates
	assignment, head, err := w.fetchGrantedAssignment(ctx, run, proposal, accepted)
	require.NoError(t, err)
	require.NotNil(t, assignment)
	require.Equal(t, gitx.RemoteHead{Name: proposal.Branch, OID: accepted.OID}, head)
	require.Equal(t, locator.BootstrapOID, assignment.BootstrapOID)
	require.NoError(t, checkGrantedAssignmentBindings(*assignment,
		grantedClaimIdentity{inputsDigest: proposal.InputsDigest, identity: proposal.Bindings}))
	require.Empty(t, w.claimed, "a verified grant remains distinct from command startup")
}
