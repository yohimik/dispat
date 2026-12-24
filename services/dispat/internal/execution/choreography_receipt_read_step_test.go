// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/rs/zerolog"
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
// continuation's claim on the continuation's. Between the Result's arrival
// and its answer both branches are listed in one listing, and neither is
// fetched: the Result's branch tip is a task commit of a ledger event this
// first node wrote, and the continuation's is its reservation, both already
// held in its own store.
func TestResultWithContinuationReadsBothReceiptBranchesTogether(t *testing.T) {
	f := newSettlementEntryFixture(t, "")
	continuation := f.heldContinuation(t)
	watched := []string{f.build.Branch, f.consumer.Branch}
	f.reads.watch(watched...)
	f.submitHeldResult(t, continuation)
	reads := f.reads.recorded()
	require.NotEmpty(t, reads)
	require.Equal(t, receiptBranchRead{isFetch: false, branches: watched}, reads[0],
		"one listing names both receipt branches")
	for _, read := range reads {
		require.False(t, read.isFetch, "a receipt branch held here was fetched: %+v", reads)
	}
}

// acceptedReceiptClaim is a claim of build the persistence accepted, and the
// receipt query that finds it again.
func acceptedReceiptClaim(t *testing.T, persist *GitChoreographyPersist, binding ChoreographyRunBinding,
	build ChoreographyTaskSpec) (ChoreographyReceipt, ChoreographyReceiptQuery) {
	t.Helper()
	proposal := ChoreographyClaimProposal{ChoreographyRunBinding: binding, Task: build.Task,
		Attempt: choreographyGitFirstAttempt, Node: "node-a", Branch: build.Branch,
		ExpectedOID: build.ReservationOID, InputsDigest: build.InputsDigest,
		PickupID: NewChoreographyPickupID(), ProposalID: "receipt-held-claim"}
	completeChoreographyFixtureClaim(t, persist, &proposal)
	query, err := FormatClaimReceiptQuery(proposal)
	require.NoError(t, err)
	receipt, err := persist.PersistClaim(t.Context(), proposal)
	require.NoError(t, err)
	require.True(t, receipt.Accepted)
	return receipt, query
}

// dropLooseObject removes one loose object from the own store, as a prune or
// a damaged store would, and gives the persistence a mailbox without the
// memos of the objects it already read. A test of an object that is not
// loose here is skipped.
func dropLooseObject(t *testing.T, fixture *mailboxFixture, persist *GitChoreographyPersist, oid string) {
	t.Helper()
	path := filepath.Join(fixture.store, "objects", oid[:2], oid[2:])
	if _, err := os.Stat(path); err != nil {
		t.Skipf("%s is not a loose object of the own store: %v", oid, err)
	}
	require.NoError(t, os.Remove(path))
	mailbox := NewGitMailbox(fixture.endpoint, &gitx.LocalGitx{Dir: fixture.store, Log: zerolog.Nop()},
		fixture.signer, zerolog.Nop())
	persist.opts.Mailbox = mailbox
}

func readStoreGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, out)
	return strings.TrimSpace(string(out))
}

// TestReceiptTipIsFetchedUnlessItsObjectsAreHeldHere: a receipt branch's
// listed tip is read from this store only where it is a task commit of an
// indexed ledger event or the task's reservation with the objects its
// verification reads; any other tip is fetched.
func TestReceiptTipIsFetchedUnlessItsObjectsAreHeldHere(t *testing.T) {
	_, persist, binding, build := newChoreographyLedgerFixture(t, ChoreographyTaskSpec{Task: "build"})
	ctx := t.Context()
	require.True(t, persist.isReceiptTipHeld(ctx, build.Branch, build.ReservationOID),
		"the reservation and what its verification reads are held here")
	require.True(t, persist.isReceiptTipHeld(ctx, build.Branch, choreographyGitAbsentState),
		"an absent branch has nothing to fetch")
	require.False(t, persist.isReceiptTipHeld(ctx, build.Branch, persist.opts.BootstrapOID),
		"a commit held here that is no indexed tip of the task is fetched")
	require.False(t, persist.isReceiptTipHeld(ctx, build.Branch, strings.Repeat("e", len(build.ReservationOID))),
		"a tip absent from this store is fetched")
	require.False(t, persist.isReceiptTipHeld(ctx, "dispat-task-unknown", build.ReservationOID),
		"a branch of no task is fetched")
	receipt, _ := acceptedReceiptClaim(t, persist, binding, build)
	require.True(t, persist.isReceiptTipHeld(ctx, build.Branch, receipt.OID),
		"the task commit of an indexed event is held here")
}

// TestReceiptTipWithAnAbsentObjectIsFetched: an indexed tip whose commit is
// gone from this store, and a reservation whose document or signature is,
// are fetched.
func TestReceiptTipWithAnAbsentObjectIsFetched(t *testing.T) {
	t.Run("indexed tip commit", func(t *testing.T) {
		fixture, persist, binding, build := newChoreographyLedgerFixture(t, ChoreographyTaskSpec{Task: "build"})
		receipt, _ := acceptedReceiptClaim(t, persist, binding, build)
		dropLooseObject(t, fixture, persist, receipt.OID)
		require.False(t, persist.isReceiptTipHeld(t.Context(), build.Branch, receipt.OID))
	})
	for _, name := range []string{"document", "signature"} {
		t.Run("reservation "+name, func(t *testing.T) {
			fixture, persist, _, build := newChoreographyLedgerFixture(t, ChoreographyTaskSpec{Task: "build"})
			reservation, err := persist.opts.Mailbox.readTree(t.Context(), build.ReservationOID)
			require.NoError(t, err)
			blob := reservation.document
			if name == "signature" {
				blob = reservation.signature
			}
			dropLooseObject(t, fixture, persist, blob)
			require.False(t, persist.isReceiptTipHeld(t.Context(), build.Branch, build.ReservationOID))
		})
	}
}

// TestReceiptLookupFetchesATipNotHeldHere: where the listed tip is not held
// here, the lookup lists the branch, fetches it and answers the right
// receipt from what the fetch brought.
func TestReceiptLookupFetchesATipNotHeldHere(t *testing.T) {
	fixture, persist, binding, build := newChoreographyLedgerFixture(t, ChoreographyTaskSpec{Task: "build"})
	receipt, query := acceptedReceiptClaim(t, persist, binding, build)
	dropLooseObject(t, fixture, persist, receipt.OID)
	reads := &receiptBranchReads{transportx: persist.opts.Mailbox.remote}
	persist.opts.Mailbox.remote = reads
	reads.watch(build.Branch)

	found, isFound, err := persist.LookupReceipt(t.Context(), query)
	require.NoError(t, err)
	require.True(t, isFound)
	require.True(t, found.Accepted)
	require.Equal(t, receipt.OID, found.OID)
	require.Equal(t, []receiptBranchRead{{isFetch: false, branches: []string{build.Branch}},
		{isFetch: true, branches: []string{build.Branch}}}, reads.recorded())
	require.Equal(t, "commit", readStoreGit(t, fixture.store, "cat-file", "-t", receipt.OID))
}

// TestReceiptLookupFetchesAHeldTipWhoseWalkFails: an indexed tip whose
// commit is held here but whose tree the store lost is read without a
// fetch, the walk fails, and the lookup fetches the branch and walks it
// again: the receipt is found and the tree is back in the store.
func TestReceiptLookupFetchesAHeldTipWhoseWalkFails(t *testing.T) {
	fixture, persist, binding, build := newChoreographyLedgerFixture(t, ChoreographyTaskSpec{Task: "build"})
	receipt, query := acceptedReceiptClaim(t, persist, binding, build)
	tree := readStoreGit(t, fixture.store, "rev-parse", receipt.OID+"^{tree}")
	dropLooseObject(t, fixture, persist, tree)
	reads := &receiptBranchReads{transportx: persist.opts.Mailbox.remote}
	persist.opts.Mailbox.remote = reads
	reads.watch(build.Branch)

	found, isFound, err := persist.LookupReceipt(t.Context(), query)
	require.NoError(t, err)
	require.True(t, isFound)
	require.Equal(t, receipt.OID, found.OID)
	require.Equal(t, []receiptBranchRead{{isFetch: false, branches: []string{build.Branch}},
		{isFetch: false, branches: []string{build.Branch}}, {isFetch: true, branches: []string{build.Branch}}},
		reads.recorded(), "read here, then listed and fetched once the walk failed")
	require.Equal(t, "tree", readStoreGit(t, fixture.store, "cat-file", "-t", tree))
}

// TestReceiptLookupFailsWhereItsLedgerReadFailsAfterAHeldWalk: a tip held
// here is walked without a fetch, and the ledger listing after the walk
// fails. The lookup returns that failure, so a step deciding on it decides
// nothing; it does not fetch the branch and read the ledger again. The next
// lookup reads the ledger and finds the receipt.
func TestReceiptLookupFailsWhereItsLedgerReadFailsAfterAHeldWalk(t *testing.T) {
	_, persist, binding, build := newChoreographyLedgerFixture(t, ChoreographyTaskSpec{Task: "build"})
	receipt, query := acceptedReceiptClaim(t, persist, binding, build)
	ledger := &frameReadyTransientHeadTransport{transportx: persist.opts.Mailbox.remote,
		ledgerBranch: persist.opts.Ledger.Branch}
	reads := &receiptBranchReads{transportx: ledger}
	persist.opts.Mailbox.remote = reads
	reads.watch(build.Branch, persist.opts.Ledger.Branch)

	_, isFound, err := persist.LookupReceipt(t.Context(), query)
	require.ErrorContains(t, err, frameReadyReadbackError)
	require.False(t, isFound)
	require.Equal(t, []receiptBranchRead{{isFetch: false, branches: []string{build.Branch}},
		{isFetch: false, branches: []string{persist.opts.Ledger.Branch}}}, reads.recorded(),
		"the held tip is walked without a fetch and the failed ledger listing is not repeated")

	found, isFound, err := persist.LookupReceipt(t.Context(), query)
	require.NoError(t, err)
	require.True(t, isFound)
	require.Equal(t, receipt.OID, found.OID)
	require.Equal(t, 2, ledger.ledgerReads)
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
	require.Len(t, reads.recorded(), 1, "one listing for both lookups, and no fetch of reservations held here")

	fixture.mailbox.remote = reads.transportx
	receipt, err := persist.PersistClaim(t.Context(), buildClaim)
	require.NoError(t, err)
	require.True(t, receipt.Accepted)
	fixture.mailbox.remote = reads
	old, found, err := persist.LookupReceipt(step, buildQuery)
	require.NoError(t, err)
	require.True(t, found, "the claim written after the step's listing is found")
	require.Equal(t, receipt.OID, old.OID)
	require.Len(t, reads.recorded(), 2, "the moved ledger made the lookup list again")

	persist.pending = &choreographyAtomicPush{}
	_, _, err = persist.LookupReceipt(step, consumerQuery)
	persist.pending = nil
	require.NoError(t, err)
	require.Len(t, reads.recorded(), 3, "a transaction without a known outcome makes the lookup list again")
	for _, read := range reads.recorded() {
		require.False(t, read.isFetch, "a tip held here was fetched: %+v", reads.recorded())
	}
}
