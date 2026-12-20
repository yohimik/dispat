// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// receiptBranchReads records, in order, every listing and fetch that names
// one of the watched branches, with the watched branches it names.
type receiptBranchReads struct {
	transportx
	mu      sync.Mutex
	watched []string
	reads   []receiptBranchRead
}

// watch starts recording the reads of branches, from none recorded yet.
func (r *receiptBranchReads) watch(branches ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.watched, r.reads = branches, nil
}

// recorded is what was recorded so far.
func (r *receiptBranchReads) recorded() []receiptBranchRead {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.reads)
}

type receiptBranchRead struct {
	isFetch  bool
	branches []string
}

func (r *receiptBranchReads) record(isFetch bool, branches []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	named := make([]string, 0, len(r.watched))
	for _, branch := range r.watched {
		if slices.Contains(branches, branch) {
			named = append(named, branch)
		}
	}
	if len(named) > 0 {
		r.reads = append(r.reads, receiptBranchRead{isFetch: isFetch, branches: named})
	}
}

func (r *receiptBranchReads) ListRemoteHeads(ctx context.Context, remote, pattern string) ([]gitx.RemoteHead, error) {
	branch, isBranch := strings.CutPrefix(pattern, "refs/heads/")
	if isBranch {
		r.record(false, []string{branch})
	}
	return r.transportx.ListRemoteHeads(ctx, remote, pattern)
}

func (r *receiptBranchReads) ListRemoteHeadsExact(ctx context.Context, remote string,
	branches []string) ([]gitx.RemoteHead, error) {
	r.record(false, branches)
	return r.transportx.ListRemoteHeadsExact(ctx, remote, branches)
}

func (r *receiptBranchReads) FetchRefs(ctx context.Context, remote string, branches []string) error {
	r.record(true, branches)
	return r.transportx.FetchRefs(ctx, remote, branches)
}

// TestResultWithContinuationReadsBothReceiptBranchesTogether: a Result that
// comes with a continuation is looked up on its task branch and the
// continuation's claim on the continuation's; both branches are listed in
// one listing and fetched in one fetch before either lookup answers.
func TestResultWithContinuationReadsBothReceiptBranchesTogether(t *testing.T) {
	f := newSettlementEntryFixture(t, "")
	continuation := f.heldContinuation(t)
	watched := []string{f.build.Branch, f.consumer.Branch}
	f.reads.watch(watched...)
	f.submitHeldResult(t, continuation)
	reads := f.reads.recorded()
	require.GreaterOrEqual(t, len(reads), 2)
	require.Equal(t, receiptBranchRead{isFetch: false, branches: watched}, reads[0],
		"one listing names both receipt branches")
	require.Equal(t, receiptBranchRead{isFetch: true, branches: watched}, reads[1],
		"one fetch brings both receipt branches")
}

// TestReceiptReadStepListsAgainOnceTheLedgerMoved: within a receipt step a
// second lookup is answered from the step only while the ledger is where the
// step read it; after this process wrote a transaction, or while one of its
// transactions has no known outcome, the lookup lists the remote again.
func TestReceiptReadStepListsAgainOnceTheLedgerMoved(t *testing.T) {
	fixture, persist, binding, build := newChoreographyLedgerFixture(t,
		ChoreographyTaskSpec{Task: "build"},
		ChoreographyTaskSpec{Task: "consumer", Predecessors: []string{"build"}, ExecutorOwned: true})
	consumer := persist.tasks["consumer"]
	claimOf := func(spec ChoreographyTaskSpec, proposalID string) ChoreographyClaimProposal {
		proposal := ChoreographyClaimProposal{ChoreographyRunBinding: binding, Task: spec.Task,
			Attempt: choreographyGitFirstAttempt, Node: "node-a", Branch: spec.Branch,
			ExpectedOID: spec.ReservationOID, InputsDigest: spec.InputsDigest,
			PickupID: NewChoreographyPickupID(), ProposalID: proposalID}
		completeChoreographyFixtureClaim(t, persist, &proposal)
		return proposal
	}
	buildClaim, consumerClaim := claimOf(build, "receipt-step-build"), claimOf(consumer, "receipt-step-consumer")
	buildQuery, err := FormatClaimReceiptQuery(buildClaim)
	require.NoError(t, err)
	consumerQuery, err := FormatClaimReceiptQuery(consumerClaim)
	require.NoError(t, err)
	reads := &receiptBranchReads{transportx: fixture.mailbox.remote}
	reads.watch(build.Branch, consumer.Branch)
	fixture.mailbox.remote = reads
	step := withReceiptReadStep(t.Context(), build.Branch, consumer.Branch)

	_, found, err := persist.LookupReceipt(step, buildQuery)
	require.NoError(t, err)
	require.False(t, found)
	_, found, err = persist.LookupReceipt(step, consumerQuery)
	require.NoError(t, err)
	require.False(t, found)
	require.Len(t, reads.recorded(), 2, "one listing and one fetch for both lookups")

	fixture.mailbox.remote = reads.transportx
	receipt, err := persist.PersistClaim(t.Context(), buildClaim)
	require.NoError(t, err)
	require.True(t, receipt.Accepted)
	fixture.mailbox.remote = reads
	old, found, err := persist.LookupReceipt(step, buildQuery)
	require.NoError(t, err)
	require.True(t, found, "the claim written after the step's listing is found")
	require.Equal(t, receipt.OID, old.OID)
	require.Len(t, reads.recorded(), 4, "the moved ledger made the lookup list and fetch again")

	persist.pending = &choreographyAtomicPush{}
	_, _, err = persist.LookupReceipt(step, consumerQuery)
	persist.pending = nil
	require.NoError(t, err)
	require.Len(t, reads.recorded(), 6, "a transaction without a known outcome makes the lookup list again")
}
