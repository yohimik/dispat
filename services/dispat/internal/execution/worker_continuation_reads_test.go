// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const workerReadsTestReadOnlyMode = 0o500

var errWorkerReadsTestFetchLost = errors.New("the fetch lost its connection")

// taskBranchReadCounter counts the node's remote listings and fetches.
type taskBranchReadCounter struct {
	transportx
	listings int
	fetches  int
	fetchErr error
}

func (c *taskBranchReadCounter) ListRemoteHeads(ctx context.Context, remote, pattern string) ([]gitx.RemoteHead, error) {
	c.listings++
	return c.transportx.ListRemoteHeads(ctx, remote, pattern)
}

func (c *taskBranchReadCounter) ListRemoteHeadsExact(ctx context.Context, remote string,
	branches []string) ([]gitx.RemoteHead, error) {
	c.listings++
	return c.transportx.ListRemoteHeadsExact(ctx, remote, branches)
}

func (c *taskBranchReadCounter) FetchRefs(ctx context.Context, remote string, branches []string) error {
	c.fetches++
	if c.fetchErr != nil {
		return c.fetchErr
	}
	return c.transportx.FetchRefs(ctx, remote, branches)
}

// startClaimWithoutCommand starts the fixture's claim with a seen set that
// cannot be written, so the start stops right before any command: what it
// read until then is what the counter holds.
func startClaimWithoutCommand(t *testing.T, fixture workerPickupFixture, head gitx.RemoteHead) *taskBranchReadCounter {
	t.Helper()
	dir := t.TempDir()
	seen, err := LoadSeenSet(filepath.Join(dir, "seen.json"), time.Now())
	require.NoError(t, err)
	require.NoError(t, os.Chmod(dir, workerReadsTestReadOnlyMode))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	fixture.worker.Seen = seen
	counter := &taskBranchReadCounter{transportx: fixture.remote.mailbox.remote}
	fixture.remote.mailbox.remote = counter
	started, _, err := fixture.worker.startReturnedClaim(returnedClaimStart{
		LookupContext: t.Context(), TaskContext: t.Context(), Tip: fixture.task.tip,
		Assignment: fixture.assignment, ClaimOID: fixture.task.claimed,
		Held: []NodeSlotLease{fixture.task.slotLease}, VerifiedHead: head})
	require.Error(t, err, "the unwritable seen set stops the start before the command")
	require.False(t, started)
	fixture.remote.mailbox.remote = counter.transportx
	state, found, err := fixture.worker.readPickupState(fixture.task.slotLease.ID)
	require.NoError(t, err)
	require.True(t, found)
	tip, err := fixture.worker.pickupRemoteTip(t.Context(), state.PendingBranch)
	require.NoError(t, err)
	require.Equal(t, state.PendingOID, tip, "the pending ref was confirmed before the start stopped")
	return counter
}

// TestVerifiedClaimStartReadsItsTaskBranchOnceAfterThePendingPush: a granted
// claim whose task branch its verification has just fetched is not read
// again before its pending ref is pushed. After the push the branch is
// listed once, as authority is checked again before any command, and not
// fetched while it is still at the claim, whose objects the node holds.
func TestVerifiedClaimStartReadsItsTaskBranchOnceAfterThePendingPush(t *testing.T) {
	fixture := newWorkerPickupFixture(t)
	counter := startClaimWithoutCommand(t, fixture,
		gitx.RemoteHead{Name: fixture.task.tip.Branch, OID: fixture.task.claimed})
	require.Equal(t, 1, counter.listings, "one listing after the pending push")
	require.Zero(t, counter.fetches, "a branch still at the claim is not fetched")
}

// TestVerifiedClaimStartFetchesATaskBranchThatMovedPastTheClaim: a branch
// that moved after the verification fetched it, as under a Cancel that lands
// meanwhile, is found by the listing after the pending push and fetched then,
// and no command starts on the claim.
func TestVerifiedClaimStartFetchesATaskBranchThatMovedPastTheClaim(t *testing.T) {
	fixture := newWorkerPickupFixture(t)
	moved, err := fixture.remote.mailbox.commitMessage(t.Context(), MessageCancel,
		[]byte(`{"moved":true}`), []string{fixture.task.claimed}, nil)
	require.NoError(t, err)
	require.NoError(t, fixture.remote.git.PushAdvance(t.Context(), fixture.remote.endpoint, moved,
		fixture.task.tip.Branch, fixture.task.claimed))
	fixture.worker.Seen = nil
	counter := &taskBranchReadCounter{transportx: fixture.remote.mailbox.remote}
	fixture.remote.mailbox.remote = counter
	started, _, _ := fixture.worker.startReturnedClaim(returnedClaimStart{
		LookupContext: t.Context(), TaskContext: t.Context(), Tip: fixture.task.tip,
		Assignment: fixture.assignment, ClaimOID: fixture.task.claimed,
		Held:         []NodeSlotLease{fixture.task.slotLease},
		VerifiedHead: gitx.RemoteHead{Name: fixture.task.tip.Branch, OID: fixture.task.claimed}})
	require.False(t, started, "no command starts on a claim the branch moved past")
	require.GreaterOrEqual(t, counter.fetches, 1, "the moved branch is fetched before it is inspected")
}

// TestReturnedClaimStartWithoutAVerifiedHeadReadsItsTaskBranchFirst: a claim
// start that was not handed its verified task branch reads the branch before
// the pending push, and again after it.
func TestReturnedClaimStartWithoutAVerifiedHeadReadsItsTaskBranchFirst(t *testing.T) {
	fixture := newWorkerPickupFixture(t)
	counter := startClaimWithoutCommand(t, fixture, gitx.RemoteHead{})
	require.Equal(t, 2, counter.listings, "a read before the pending push and one after it")
	require.Equal(t, 1, counter.fetches, "the first read fetches the branch")
}

// TestVerifiedClaimFetchTellsAnAbsentBranchFromAFailedFetch: the claim's
// verification fetches the task branch without listing it first. A branch
// the remote does not advertise is a rejection, as it was when a listing
// preceded the fetch; a fetch that failed for another reason stays an error
// and never reads as an absent branch.
func TestVerifiedClaimFetchTellsAnAbsentBranchFromAFailedFetch(t *testing.T) {
	first, persist, binding, spec := newChoreographyLedgerFixture(t)
	peer := first.second(t)
	proposal := ChoreographyClaimProposal{ChoreographyRunBinding: binding,
		Task: spec.Task, Attempt: 1, Node: "node-a", Branch: spec.Branch,
		ExpectedOID: spec.ReservationOID, InputsDigest: spec.InputsDigest,
		ProposalID: "remote-accepted-claim"}
	completeChoreographyFixtureClaim(t, persist, &proposal)
	receipt, err := persist.PersistClaim(t.Context(), proposal)
	require.NoError(t, err)
	require.True(t, receipt.Accepted)

	counter := &taskBranchReadCounter{transportx: peer.mailbox.remote}
	peer.mailbox.remote = counter
	head, err := verifyFetchedCompiledClaim(t.Context(), peer.mailbox, proposal, receipt)
	require.NoError(t, err)
	require.Equal(t, receipt.OID, head.OID)
	require.Equal(t, 1, counter.fetches)
	require.Zero(t, counter.listings, "the fetch is the read")

	absent := proposal
	absent.Branch = spec.Branch + "-absent"
	_, err = verifyFetchedCompiledClaim(t.Context(), peer.mailbox, absent, receipt)
	var rejection *Rejection
	require.ErrorAs(t, err, &rejection, "a branch the remote does not advertise is a rejection")
	require.Equal(t, ReasonChain, rejection.Reason)

	counter.fetchErr = errWorkerReadsTestFetchLost
	_, err = verifyFetchedCompiledClaim(t.Context(), peer.mailbox, proposal, receipt)
	require.ErrorIs(t, err, errWorkerReadsTestFetchLost)
	require.False(t, errors.As(err, &rejection), "a failed fetch of a present branch is not a rejection")
}
