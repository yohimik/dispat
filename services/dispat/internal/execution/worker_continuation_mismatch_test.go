// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"io"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	continuationMismatchFinished      = "lib:build"
	continuationMismatchPackBytes     = 1 << 20
	continuationMismatchSettlementOID = "8888888888888888888888888888888888888888"
)

// continuationMismatch is a granted continuation of the pickup fixture's
// task whose assignment binds another inputs digest than the one the node
// derives from its feed, with the Results the node reports for it.
type continuationMismatch struct {
	fixture  workerPickupFixture
	worker   *Worker
	seen     *SeenSet
	run      *workerCompiledRun
	pending  *workerCompiledClaim
	mu       *sync.Mutex
	reported *[]ChoreographyResultProposal
}

func newContinuationMismatch(t *testing.T) continuationMismatch {
	t.Helper()
	fixture := newWorkerPickupFixtureOf(t, choreographyLedgerFixtureSettings{
		AuthorityID: "0123456789abcdef0123456789abcdef", AdmissionSeconds: choreographyTestAdmissionSeconds,
		Limits: TransferLimits{MaxPackBytes: continuationMismatchPackBytes,
			MaxManifestBytes: continuationMismatchPackBytes}})
	worker := fixture.worker
	seen, err := LoadSeenSet(filepath.Join(t.TempDir(), "seen.json"), time.Now())
	require.NoError(t, err)
	worker.Seen = seen
	worker.Log = zerolog.New(zerolog.NewTestWriter(t))
	worker.slots = make(chan struct{}, 1)
	worker.slots <- struct{}{}
	worker.Report.Limits.MaxPackBytes = continuationMismatchPackBytes
	channel, err := worker.returnChannelForTask(t.Context(), fixture.task.tip, fixture.assignment)
	require.NoError(t, err)
	var mu sync.Mutex
	var reported []ChoreographyResultProposal
	fake := &fakeWorkerReturn{}
	fake.result = func(p ChoreographyResultProposal, _ io.ReadSeeker) (ChoreographyReceipt, error) {
		mu.Lock()
		defer mu.Unlock()
		reported = append(reported, p)
		query, err := FormatResultReceiptQuery(p)
		require.NoError(t, err)
		receipt := testReturnReceipt(choreographyResultKind, channel.binding, p.Task, p.Attempt,
			p.Node, p.Branch, p.ProposalID, query.ProposalDigest, continuationMismatchSettlementOID)
		// A terminal receipt ends the report here: finality is not this
		// test's subject, so the lease stays as it is until then.
		receipt.Terminal = true
		return receipt, nil
	}
	channel.client = fake

	assignment := fixture.assignment
	// The node's feed shows the continuation's predecessor finished with a
	// terminal the first node's claim did not bind.
	frontier, err := NewChoreographyFrontier(ChoreographyFrontierOptions{Binding: channel.binding,
		Node: worker.Node, Tasks: []ChoreographyTaskSpec{
			{Task: continuationMismatchFinished, Kind: assignment.Kind,
				Branch:         FormatChoreographyTaskBranch(assignment.Run, continuationMismatchFinished),
				ReservationOID: strings.Repeat("a", 40), Weight: 1},
			{Task: assignment.Task, Kind: assignment.Kind, Predecessors: []string{continuationMismatchFinished},
				Branch: assignment.Branch, ReservationOID: strings.Repeat("a", 40), Weight: 1}}})
	require.NoError(t, err)
	finished := frontier.tasks[continuationMismatchFinished]
	finished.state = frontierTerminal
	finished.terminal = ChoreographyEvent{TaskOID: strings.Repeat("3", 40), OutputOID: strings.Repeat("4", 40),
		Succeeded: true}
	frontier.tasks[assignment.Task].pickups[fixture.claim.PickupID] = &choreographyFrontierPickup{
		claimOID: fixture.task.claimed, attempt: 1, settlementLedgerOID: continuationMismatchSettlementOID}
	frontier.packageSettlements[continuationMismatchSettlementOID] = continuationMismatchFinished
	run := &workerCompiledRun{binding: channel.binding, frontier: frontier, rootOID: assignment.GraphRootOID,
		bootstrapOID: assignment.BootstrapOID, pending: make(map[string]*workerCompiledClaim)}
	pending := &workerCompiledClaim{proposal: fixture.claim, lease: fixture.task.slotLease,
		continuation: &workerContinuationState{finished: continuationMismatchFinished}}
	run.pending[assignment.Task] = pending
	expected, isApplied, err := deriveContinuationIdentity(run, pending, fixture.task.claimed)
	require.NoError(t, err)
	require.True(t, isApplied)
	require.NotEqual(t, assignment.InputsDigest, expected.inputsDigest)

	return continuationMismatch{fixture: fixture, worker: worker, seen: seen, run: run, pending: pending,
		mu: &mu, reported: &reported}
}

// start lets the node verify the granted continuation and waits for what it
// started to end.
func (m continuationMismatch) start(t *testing.T) compiledClaimSettlement {
	t.Helper()
	settled, err := m.worker.startGrantedAssignment(t.Context(), m.run, m.pending,
		ChoreographyReceipt{OID: m.fixture.task.claimed, AssignmentOID: m.fixture.task.tip.OID},
		grantedAssignment{assignment: m.fixture.assignment})
	require.NoError(t, err)
	m.worker.running.Wait()
	return settled
}

// TestGrantedContinuationWithAnotherIdentityIsReportedUnstarted: a granted
// continuation whose assignment binds another inputs digest than the one the
// node derives from the signed feed is never run. The node confirms the
// pickup only after the verification failed, reports the attempt failed
// before its inputs exactly once, gives its in-process slot back and keeps
// the lease for that Result's finality.
func TestGrantedContinuationWithAnotherIdentityIsReportedUnstarted(t *testing.T) {
	m := newContinuationMismatch(t)
	fixture, worker, seen, run, pending, assignment := m.fixture, m.worker, m.seen, m.run, m.pending, m.fixture.assignment
	settled := m.start(t)
	mu, reported := m.mu, *m.reported
	assert.Equal(t, compiledClaimSettled, settled)
	assert.NotContains(t, run.pending, assignment.Task)
	assert.False(t, seen.IsSeen(assignment.Run, assignment.Task, assignment.Attempt), "nothing of the task began")
	assert.Empty(t, worker.slots, "the in-process slot is given back")
	mu.Lock()
	defer mu.Unlock()
	require.Len(t, reported, 1, "the attempt is reported once")
	identity := ChoreographyPickupIdentity{Run: assignment.Run, Task: assignment.Task, Node: worker.Node,
		PickupID: fixture.claim.PickupID, Mode: reported[0].OutcomeBranch[:0]}
	mode, err := worker.pickupModeForTask(&claimedTask{assignment: assignment, slotLease: pending.lease},
		fixture.claim.PickupID)
	require.NoError(t, err)
	identity.Mode = mode
	failed, err := FormatChoreographyOutcomeBranch(identity, StatusFailed)
	require.NoError(t, err)
	assert.Equal(t, failed, reported[0].OutcomeBranch, "the attempt is reported failed")
	assert.Equal(t, fixture.task.claimed, reported[0].ClaimOID)
}

// TestAContinuationThatFailsItsVerificationMakesNoCheckout: the inputs a
// granted continuation binds are verified before its pending ref is
// confirmed, and so before its checkout is materialized beside that
// confirmation: a continuation that fails the check never adds a worktree.
func TestAContinuationThatFailsItsVerificationMakesNoCheckout(t *testing.T) {
	m := newContinuationMismatch(t)
	m.fixture.assignment = runnableCheckoutAheadAssignment(t, m.fixture)
	worktrees := checkoutAheadTestWorktrees(t, m.worker.Cache)
	var logged strings.Builder
	m.worker.Log = zerolog.New(zerolog.SyncWriter(&logged)).Level(zerolog.TraceLevel)
	assert.Equal(t, compiledClaimSettled, m.start(t))
	assert.NotContains(t, logged.String(), checkoutAheadStartedMessage)
	assert.NotContains(t, logged.String(), "worktree added")
	assert.Equal(t, worktrees, checkoutAheadTestWorktrees(t, m.worker.Cache))
	m.mu.Lock()
	defer m.mu.Unlock()
	assert.Len(t, *m.reported, 1, "the attempt is reported failed before its inputs")
}
