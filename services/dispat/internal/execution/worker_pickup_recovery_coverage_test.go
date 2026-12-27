//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	pickupRecoveryCapacity      = 1
	pickupRecoveryExtraWeight   = 1
	pickupRecoveryReadOnly      = 0o500
	pickupRecoveryReadPrefix    = "execution: reading private worker pickup state"
	pickupRecoveryUnknownStatus = "unknown-status"
	pickupRecoveryMissingRemote = "missing-mailbox.git"
	pickupRecoveryMalformedJSON = "{invalid state"
)

func TestPickupPendingRefRequiresItsOwnClaimAndWritableJournal(t *testing.T) {
	ctx := t.Context()
	fixture := newWorkerPickupFixture(t)
	worker := fixture.worker
	before := fixture.remote.remoteBranches(t)
	originalWeight := fixture.task.slotLease.Intent.Weight
	fixture.task.slotLease.Intent.Weight += pickupRecoveryExtraWeight
	_, err := worker.ensurePickupPending(ctx, fixture.task)
	require.EqualError(t, err, workerPickupClaimError)
	fixture.task.slotLease.Intent.Weight = originalWeight
	claimOID := fixture.task.claimed
	fixture.task.claimed = fixture.task.tip.OID
	_, err = worker.ensurePickupPending(ctx, fixture.task)
	require.EqualError(t, err, workerPickupClaimError)
	fixture.task.claimed = claimOID
	require.Equal(t, before, fixture.remote.remoteBranches(t))

	path := worker.pickupStatePath(fixture.task.slotLease.ID)
	folder := filepath.Dir(path)
	require.NoError(t, os.Mkdir(folder, workerPickupDirectoryMode))
	require.NoError(t, os.Chmod(folder, pickupRecoveryReadOnly))
	t.Cleanup(func() { require.NoError(t, os.Chmod(folder, workerPickupDirectoryMode)) })
	_, err = worker.ensurePickupPending(ctx, fixture.task)
	require.ErrorIs(t, err, os.ErrPermission)
	require.NoFileExists(t, path)
	require.Equal(t, before, fixture.remote.remoteBranches(t))
	require.NoError(t, os.Chmod(folder, workerPickupDirectoryMode))

	require.NoError(t, os.WriteFile(path, []byte(pickupRecoveryMalformedJSON), workerPickupFileMode))
	_, err = worker.ensurePickupPending(ctx, fixture.task)
	require.ErrorContains(t, err, pickupRecoveryReadPrefix)
	require.Equal(t, before, fixture.remote.remoteBranches(t))
	require.NoError(t, os.Remove(path))
	state, err := worker.ensurePickupPending(ctx, fixture.task)
	require.NoError(t, err)
	require.NotEmpty(t, state.PendingOID)
	foreign := state
	foreign.AssignmentOID = fixture.task.claimed
	require.NoError(t, worker.writePickupState(foreign))
	_, err = fixture.restartedWorker().ensurePickupPending(ctx, fixture.task)
	require.EqualError(t, err, workerPickupStateMismatchError)
	retained, found, err := worker.readPickupState(fixture.task.slotLease.ID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, foreign, retained)
	require.Equal(t, state.PendingOID, remoteChoreographyOID(t, fixture.remote, state.PendingBranch))
}

func TestPickupOutcomeWaitsForItsExactPendingRefAndItsOwnResult(t *testing.T) {
	ctx := t.Context()
	root := nodeSlotsErrorsRoot(t)
	authority, err := OpenNodeSlotAuthority(ctx, root, workerPickupTestNode, pickupRecoveryCapacity)
	require.NoError(t, err)
	fixture := newPickupRecoveryFixture(t, authority)
	lease := fixture.task.slotLease
	pending, err := fixture.worker.ensurePickupPending(ctx, fixture.task)
	require.NoError(t, err)
	request := pickupOutcomeRequest{Task: fixture.task, Report: Result{Header: fixture.assignment.Header,
		Assignment: fixture.task.claimed, Status: StatusSucceeded}}
	before := fixture.remote.remoteBranches(t)
	worker := fixture.restartedWorker()
	worker.Endpoint = filepath.Join(t.TempDir(), pickupRecoveryMissingRemote)
	_, oid, err := worker.publishPickupOutcome(ctx, request)
	message, _, _ := strings.Cut(workerPickupRemoteReadError, "%")
	require.ErrorContains(t, err, message+pending.PendingBranch)
	require.Empty(t, oid)
	worker.Endpoint = fixture.worker.Endpoint

	removePickupPending(t, fixture, pending.PendingBranch, pending.PendingOID)
	require.NoError(t, fixture.remote.git.PushCreate(ctx, fixture.remote.endpoint, fixture.task.claimed, pending.PendingBranch))
	_, oid, err = worker.publishPickupOutcome(ctx, request)
	require.EqualError(t, err, workerPickupPendingMissingError)
	require.Empty(t, oid)
	require.Equal(t, fixture.task.claimed, remoteChoreographyOID(t, fixture.remote, pending.PendingBranch))
	removePickupPending(t, fixture, pending.PendingBranch, fixture.task.claimed)
	require.NoError(t, fixture.remote.git.PushCreate(ctx, fixture.remote.endpoint, pending.PendingOID, pending.PendingBranch))

	changed := request
	changed.Report.Assignment = fixture.task.tip.OID
	_, oid, err = worker.publishPickupOutcome(ctx, changed)
	require.EqualError(t, err, workerPickupResultMismatchError)
	require.Empty(t, oid)
	changed = request
	changed.Report.Status = pickupRecoveryUnknownStatus
	_, oid, err = worker.publishPickupOutcome(ctx, changed)
	require.EqualError(t, err, choreographyPickupOutcomeStatusError)
	require.Empty(t, oid)

	folder := filepath.Dir(worker.pickupStatePath(lease.ID))
	require.NoError(t, os.Chmod(folder, pickupRecoveryReadOnly))
	t.Cleanup(func() { require.NoError(t, os.Chmod(folder, workerPickupDirectoryMode)) })
	_, oid, err = worker.publishPickupOutcome(ctx, request)
	require.ErrorIs(t, err, os.ErrPermission)
	require.Empty(t, oid)
	require.NoError(t, os.Chmod(folder, workerPickupDirectoryMode))
	require.Equal(t, before, fixture.remote.remoteBranches(t))
	retained, found, err := worker.readPickupState(lease.ID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, pending, retained, "the incomplete result did not replace durable pending state")

	outcome, oid, err := worker.publishPickupOutcome(ctx, request)
	require.NoError(t, err)
	require.Equal(t, pending.PendingOID, outcome.PendingOID)
	require.Equal(t, oid, remoteChoreographyOID(t, fixture.remote, outcome.OutcomeBranch))
	held, err := authority.Held(ctx)
	require.NoError(t, err)
	require.Equal(t, []NodeSlotLease{lease}, held, "publishing an outcome alone does not settle capacity")
}

func removePickupPending(t *testing.T, fixture workerPickupFixture, branch, oid string) {
	t.Helper()
	answers, err := fixture.remote.git.DeleteRemoteBranchesLease(t.Context(), fixture.remote.endpoint,
		[]gitx.BranchLease{{Branch: branch, ExpectedOld: oid}})
	require.NoError(t, err)
	require.Equal(t, []gitx.BranchOutcome{{Branch: branch, Result: gitx.BranchDeleted}}, answers,
		"remove %s only at the given tip", branch)
}

func newPickupRecoveryFixture(t *testing.T, authority *NodeSlotAuthority) workerPickupFixture {
	t.Helper()
	ctx := t.Context()
	remote, persist, binding, spec := newChoreographyLedgerFixtureWithAuthority(t, authority.AuthorityID())
	opts := choreographyFixtureBrokerOptions(persist)
	opts.Members[0].AuthorityID = authority.AuthorityID()
	broker, err := RecoverFirstNodeBroker(ctx, opts)
	require.NoError(t, err)
	claim := ChoreographyClaimProposal{ChoreographyRunBinding: binding, Task: spec.Task,
		Attempt: choreographyGitFirstAttempt, Node: workerPickupTestNode, Branch: spec.Branch,
		ExpectedOID: spec.ReservationOID, InputsDigest: spec.InputsDigest, PickupID: NewChoreographyPickupID(),
		ProposalID: workerPickupTestProposal}
	completeChoreographyFixtureClaim(t, persist, &claim)
	lease, acquired, err := authority.TryReserve(ctx, NodeSlotIntent{Run: claim.Run, Task: claim.Task,
		Attempt: claim.Attempt, Weight: claim.LeaseWeight, PickupID: claim.PickupID})
	require.NoError(t, err)
	require.True(t, acquired)
	grant, err := broker.AcceptClaim(ctx, claim)
	require.NoError(t, err)
	require.True(t, grant.Accepted)
	assignment, err := remote.mailbox.VerifyAssignmentCarriers(ctx, grant.AssignmentOID, workerPickupTestDocumentLimit)
	require.NoError(t, err)
	require.NotNil(t, assignment)
	worker := &Worker{Node: claim.Node, Endpoint: remote.endpoint, StateDir: t.TempDir(),
		Report:  NodeReport{AuthorityID: authority.AuthorityID(), Limits: TransferLimits{MaxManifestBytes: workerPickupTestDocumentLimit}},
		Mailbox: remote.mailbox, Cache: remote.git, ReturnSigner: remote.signer, NodeSlots: authority}
	return workerPickupFixture{worker: worker, remote: remote, claim: claim, assignment: *assignment,
		task: &claimedTask{assignment: *assignment, claimed: grant.OID, slotLease: lease,
			tip: ChainTip{OID: grant.AssignmentOID, Branch: claim.Branch, Kind: MessageAssignment}}}
}
