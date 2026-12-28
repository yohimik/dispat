//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	claimAheadStartMarkerFileName      = "command-started"
	claimAheadStartMarkerCommandFormat = "printf 'started\\n' >> %q"
	claimAheadStartMarkerContent       = "started\n"
	claimAheadStartPredecessorTask     = "predecessor:build"
	claimAheadStartWorkerSlots         = 1
	claimAheadStartDeadlineSeconds     = 60
	claimAheadStartExpiredGrantSecond  = 1
	claimAheadStartExpiredGrantNanos   = 0
)

func TestGrantedClaimAheadStartsOnlyAfterPredecessorCommandEnds(t *testing.T) {
	for _, test := range []struct {
		name      string
		isSettled bool
		isExpired bool
		shouldRun bool
	}{
		{name: "settled process group", isSettled: true, shouldRun: true},
		{name: "unsettled process group"},
		{name: "expired while waiting", isSettled: true, isExpired: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newWorkerPickupFixture(t)
			worker := fixture.worker
			worker.Seen = newSeenSetForTest(t)
			worker.slots = make(chan struct{}, claimAheadStartWorkerSlots)
			worker.slots <- struct{}{}
			assignment := runnableCheckoutAheadAssignment(t, fixture)
			marker := filepath.Join(t.TempDir(), claimAheadStartMarkerFileName)
			assignment.Frame = &AssignmentFrame{Commands: []string{
				fmt.Sprintf(claimAheadStartMarkerCommandFormat, marker),
			}}
			assignment.DeadlineSeconds = claimAheadStartDeadlineSeconds
			predecessor := &claimedTask{
				assignment: Assignment{Header: Header{Task: claimAheadStartPredecessorTask}},
				commandEnd: make(chan struct{}),
			}
			predecessor.reportPhase(KindBuild, true)
			pending := &workerCompiledClaim{proposal: fixture.claim, lease: fixture.task.slotLease,
				ahead: &workerClaimAhead{predecessor: predecessor}}
			run := &workerCompiledRun{binding: fixture.claim.ChoreographyRunBinding,
				bootstrap: RunBootstrap{ClaimsAhead: true},
				pending:   map[string]*workerCompiledClaim{assignment.Task: pending}}
			t.Cleanup(func() {
				worker.running.Wait()
				worker.discardAhead(t.Context(), pending.checkout)
			})
			receipt := ChoreographyReceipt{OID: fixture.task.claimed, AssignmentOID: fixture.task.tip.OID}

			pending.ahead.grantedAt = time.Now()
			if test.isExpired {
				pending.ahead.grantedAt = time.Unix(claimAheadStartExpiredGrantSecond, claimAheadStartExpiredGrantNanos)
			}
			settled, err := worker.holdGrantedAhead(t.Context(), run, pending, &assignment, receipt)
			require.NoError(t, err)
			_, hasPickup, err := worker.readPickupState(pending.lease.ID)
			require.NoError(t, err)
			require.False(t, hasPickup, "a granted claim must wait to create its pending pickup")
			require.Equal(t, compiledClaimUnsettled, settled)
			require.Same(t, pending, run.pending[assignment.Task])
			require.False(t, worker.Seen.IsSeen(assignment.Run, assignment.Task, assignment.Attempt))
			require.NoFileExists(t, marker)

			if test.isSettled {
				predecessor.markProcessGroupEnded()
			}
			worker.settleCommandEnd(predecessor)
			settled, err = worker.settleCompiledClaim(t.Context(), run, pending)
			require.NoError(t, err)
			require.Equal(t, compiledClaimSettled, settled)
			require.NotContains(t, run.pending, assignment.Task)
			worker.running.Wait()

			state, hasPickup, err := worker.readPickupState(pending.lease.ID)
			require.NoError(t, err)
			require.True(t, hasPickup)
			tip, err := worker.pickupRemoteTip(t.Context(), state.PendingBranch)
			require.NoError(t, err)
			require.Equal(t, state.PendingOID, tip)
			if !test.shouldRun {
				require.NoFileExists(t, marker)
				return
			}
			contents, err := os.ReadFile(marker)
			require.NoError(t, err)
			require.Equal(t, claimAheadStartMarkerContent, string(contents))
		})
	}
}

func TestClaimAheadCannotTakeAPredecessorsReturnedSlot(t *testing.T) {
	fixture := newWorkerClaimAheadFixture(t)
	fixture.worker.releaseTaskSlot(fixture.running)

	require.False(t, fixture.running.handOverAheadSlot(), "the predecessor's slot has already returned")
	require.False(t, fixture.running.hasHandedOverSlot())
}

func TestClaimAheadDeadlineAnchorsBeforeAssignmentFetchAndSurvivesRetry(t *testing.T) {
	fixture := newWorkerClaimAheadFixture(t)
	fixture.pick(t)
	pending := fixture.run.pending[claimAheadSelectedTask]
	require.NotNil(t, pending)
	require.NotNil(t, pending.ahead)
	require.Zero(t, pending.ahead.grantedAt, "a lost reply does not establish a grant time")
	fixture.answer = func(proposal ChoreographyClaimProposal) (ChoreographyReceipt, error) {
		query, err := FormatClaimReceiptQuery(proposal)
		require.NoError(t, err)
		receipt := testReturnReceipt(choreographyClaimKind, proposal.ChoreographyRunBinding,
			proposal.Task, proposal.Attempt, proposal.Node, proposal.Branch, proposal.ProposalID,
			query.ProposalDigest, continuationTestClaimOID)
		receipt.GraphRootOID = proposal.GraphRootOID
		receipt.AssignmentOID = continuationTestAssignOID
		return receipt, nil
	}

	// The fixture cannot fetch a Git assignment, so the valid grant remains
	// pending and the next pass replays its exact receipt.
	state, err := fixture.worker.settleCompiledClaim(t.Context(), fixture.run, pending)
	require.ErrorContains(t, err, compiledNoticeMailboxError)
	require.Equal(t, compiledClaimUnsettled, state)
	require.Same(t, pending, fixture.run.pending[claimAheadSelectedTask])
	require.NotZero(t, pending.ahead.grantedAt, "the grant clock starts even when fetching the assignment fails")

	expiredGrant := time.Unix(claimAheadStartExpiredGrantSecond, claimAheadStartExpiredGrantNanos)
	pending.ahead.grantedAt = expiredGrant
	state, err = fixture.worker.settleCompiledClaim(t.Context(), fixture.run, pending)
	require.ErrorContains(t, err, compiledNoticeMailboxError)
	require.Equal(t, compiledClaimUnsettled, state)
	require.Equal(t, expiredGrant, pending.ahead.grantedAt, "an exact receipt retry cannot extend the grant deadline")
}
