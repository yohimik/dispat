// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	droppedRemoteWorker          = "node-a"
	droppedRemoteOrchestrator    = "orchestrator"
	droppedRemoteFanOutFolders   = 256
	droppedRemoteBlockedFileMode = 0o600
	// droppedRemoteRefusalFence is the listing of the task branch that
	// fences a refusal: the replay check that opens the decision is the
	// first.
	droppedRemoteRefusalFence = 2
	// droppedRemoteStoppedFence is the listing of the task branch that
	// fences a refusal written directly in a stopping run.
	droppedRemoteStoppedFence  = 1
	droppedRemoteUnknownPushes = 1
)

var errDroppedRemoteConnection = errors.New("ssh: connect to host mailbox.example port 22: Connection timed out")

// droppedRemoteTransport fails chosen remote calls once, as a mailbox that
// drops one connection does.
type droppedRemoteTransport struct {
	transportx
	// droppedListing is the 1-based ordinal, among the listings naming
	// listed, of the listing that fails; zero fails none.
	droppedListing int
	listed         string
	listings       int
	// unknownPushes answers this many atomic pushes as unknown, unapplied.
	unknownPushes int
}

func (t *droppedRemoteTransport) ListRemoteHeads(ctx context.Context, remote, pattern string) ([]gitx.RemoteHead, error) {
	if t.listed != "" && strings.Contains(pattern, t.listed) {
		t.listings++
		if t.listings == t.droppedListing {
			return nil, errDroppedRemoteConnection
		}
	}
	return t.transportx.ListRemoteHeads(ctx, remote, pattern)
}

func (t *droppedRemoteTransport) PushAtomicAdvances(ctx context.Context, endpoint string, refs []gitx.BranchAdvance) error {
	if t.unknownPushes > 0 {
		t.unknownPushes--
		return gitx.ErrPushUnknown
	}
	return t.transportx.PushAtomicAdvances(ctx, endpoint, refs)
}

// newDroppedRemoteBroker is the first node of the ledger fixture for a run
// whose node-a is a worker.
func newDroppedRemoteBroker(t *testing.T) (*mailboxFixture, *GitChoreographyPersist, *FirstNodeBroker,
	ChoreographyRunBinding, ChoreographyTaskSpec) {
	t.Helper()
	fixture, persist, binding, spec := newChoreographyLedgerFixture(t)
	broker, err := RecoverFirstNodeBroker(t.Context(), choreographyFixtureBrokerOptions(persist))
	require.NoError(t, err)
	broker.firstNode = droppedRemoteOrchestrator
	return fixture, persist, broker, binding, spec
}

func newDroppedRemoteClaim(t *testing.T, persist *GitChoreographyPersist, binding ChoreographyRunBinding,
	spec ChoreographyTaskSpec, proposalID string) ChoreographyClaimProposal {
	t.Helper()
	claim := ChoreographyClaimProposal{ChoreographyRunBinding: binding,
		Task: spec.Task, Attempt: 1, Node: droppedRemoteWorker, Branch: spec.Branch,
		ExpectedOID: spec.ReservationOID, InputsDigest: spec.InputsDigest,
		PickupID: NewChoreographyPickupID(), ProposalID: proposalID}
	completeChoreographyFixtureClaim(t, persist, &claim)
	return claim
}

// TestChoreographyDroppedTaskListingInARefusalKeepsTheRun: the listing of
// the task branch that fences a worker's capacity refusal fails once, as a
// mailbox that drops one connection does. No store refused anything: the
// claim is answered as unsettled with the listing's own error, and its next
// submission is refused for capacity.
func TestChoreographyDroppedTaskListingInARefusalKeepsTheRun(t *testing.T) {
	fixture, persist, broker, binding, spec := newDroppedRemoteBroker(t)
	broker.nodeCaps[droppedRemoteWorker] = unstoredDecisionNoCapacity
	claim := newDroppedRemoteClaim(t, persist, binding, spec, "dropped-task-listing")
	fixture.mailbox.remote = &droppedRemoteTransport{transportx: fixture.mailbox.remote,
		listed: spec.Branch, droppedListing: droppedRemoteRefusalFence}

	_, first := broker.AcceptClaim(t.Context(), claim)

	require.ErrorIs(t, first, errDroppedRemoteConnection, "the listing's own error is kept")
	assert.False(t, isUnstoredClaimDecisionStop(first), "%v", first)
	require.NoError(t, broker.fault, "one dropped listing is not a store that refuses the decision")
	second, err := broker.AcceptClaim(t.Context(), claim)
	require.NoError(t, err)
	require.True(t, second.Refused)
	assert.Equal(t, ChoreographyRefusalCapacity, second.RefusalReason)
}

// TestChoreographyDroppedTaskListingInAStoppedRefusalKeepsItsError: the
// listing of the task branch that fences the refusal of a claim in a
// stopping run fails once. The refusal fails with the listing's own error,
// which is no refusal of the store, and is written when submitted again.
func TestChoreographyDroppedTaskListingInAStoppedRefusalKeepsItsError(t *testing.T) {
	fixture, persist, _, binding, spec := newDroppedRemoteBroker(t)
	claim := newDroppedRemoteClaim(t, persist, binding, spec, "dropped-stopped-listing")
	_, err := persist.StopClaims(t.Context())
	require.NoError(t, err)
	fixture.mailbox.remote = &droppedRemoteTransport{transportx: fixture.mailbox.remote,
		listed: spec.Branch, droppedListing: droppedRemoteStoppedFence}

	_, first := persist.PersistRefusal(t.Context(), claim, ChoreographyRefusalStopping)

	require.ErrorIs(t, first, errDroppedRemoteConnection, "the listing's own error is kept")
	assert.ErrorContains(t, first, "stopped refusal cannot read the task ref it fences")
	assert.False(t, gitx.IsObjectStoreRefusal(first), "%v", first)
	receipt, err := persist.PersistRefusal(t.Context(), claim, ChoreographyRefusalStopping)
	require.NoError(t, err)
	assert.True(t, receipt.Refused, "the refusal submitted again is written")
}

// TestChoreographyAnotherProposalsUnknownPushKeepsTheRun: the refusal of
// one proposal has an unknown push outcome and stays pending. The decision
// on another proposal then fails only because that transaction is pending,
// which is no refusal of the store: it stays unsettled, and is decided once
// the pending push has landed.
func TestChoreographyAnotherProposalsUnknownPushKeepsTheRun(t *testing.T) {
	fixture, persist, broker, binding, spec := newDroppedRemoteBroker(t)
	earlier := newDroppedRemoteClaim(t, persist, binding, spec, "earlier-proposal")
	later := newDroppedRemoteClaim(t, persist, binding, spec, "later-proposal")
	fixture.mailbox.remote = &droppedRemoteTransport{transportx: fixture.mailbox.remote,
		unknownPushes: droppedRemoteUnknownPushes}
	_, refusalErr := persist.PersistRefusal(t.Context(), earlier, ChoreographyRefusalNotReady)
	require.ErrorIs(t, refusalErr, gitx.ErrPushUnknown)
	require.NotNil(t, persist.pending, "the earlier refusal is pending with an unknown outcome")

	_, first := broker.AcceptClaim(t.Context(), later)

	require.ErrorContains(t, first, choreographyLedgerPendingCASErr)
	require.NoError(t, broker.fault, "another proposal's unknown push is an ambiguous outcome, not a refused store")
	receipt, err := persist.PersistRefusal(t.Context(), earlier, ChoreographyRefusalNotReady)
	require.NoError(t, err)
	require.True(t, receipt.Refused, "the earlier proposal's node submits again and its push lands")
	decided, err := broker.AcceptClaim(t.Context(), later)
	require.NoError(t, err)
	assert.True(t, decided.Refused || decided.Accepted, "the later proposal is decided")
}

// blockStoreObjects has a bare store refuse every object it does not hold
// yet: a file where a fan-out folder belongs. Its loose objects move into a
// pack first, so no fan-out folder is left in the way.
func blockStoreObjects(t *testing.T, store string) {
	t.Helper()
	objects := filepath.Join(store, "objects")
	var oids []string
	for index := range droppedRemoteFanOutFolders {
		prefix := fmt.Sprintf("%02x", index)
		entries, err := os.ReadDir(filepath.Join(objects, prefix))
		if err != nil {
			continue
		}
		for _, entry := range entries {
			oids = append(oids, prefix+entry.Name())
		}
	}
	pack := exec.Command("git", "--git-dir", store, "pack-objects", "-q", filepath.Join(objects, "pack", "pack"))
	pack.Stdin = strings.NewReader(strings.Join(oids, "\n") + "\n")
	out, err := pack.CombinedOutput()
	require.NoError(t, err, "git pack-objects: %s", out)
	out, err = exec.Command("git", "--git-dir", store, "prune-packed").CombinedOutput()
	require.NoError(t, err, "git prune-packed: %s", out)
	for index := range droppedRemoteFanOutFolders {
		path := filepath.Join(objects, fmt.Sprintf("%02x", index))
		if entries, err := os.ReadDir(path); err == nil {
			require.Empty(t, entries, "a fan-out folder the pack did not empty")
			require.NoError(t, os.Remove(path))
		}
		require.NoError(t, os.WriteFile(path, nil, droppedRemoteBlockedFileMode))
	}
}

// TestChoreographyUnstorableFatalBindingStopEndsTheRun: a node's claim
// whose input binding fails while the first node's store takes no object, so
// that the stop the binding needs cannot be written either, is left
// unsettled at first and ends the run when its node submits it again after
// the store has refused it for refusedClaimDecisionSpan, as a refused
// decision does: the fault names the claim and the store's refusal,
// and nothing is written to the ledger.
func TestChoreographyUnstorableFatalBindingStopEndsTheRun(t *testing.T) {
	f, persist, opts := newExecutionStartFixture(t)
	opts.ResolveBindings = func(context.Context, string, string) (ChoreographyTaskBindings, error) {
		return ChoreographyTaskBindings{}, errors.New("the prepared input could not be written")
	}
	var reported []error
	opts.OnFatalBinding = func(err error) { reported = append(reported, err) }
	mock := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: unstoredDecisionStart}})
	opts.Clock = mock
	broker, err := NewFirstNodeBroker(opts)
	require.NoError(t, err)
	start, err := broker.StartExecution(t.Context())
	require.NoError(t, err)
	inputsDigest, err := ChoreographyReadyInputsDigest(f.binding, f.spec.Task, nil)
	require.NoError(t, err)
	identityDigest, err := DigestChoreographyTaskBindings(ChoreographyTaskBindings{})
	require.NoError(t, err)
	pickupID := NewChoreographyPickupID()
	proposal := ChoreographyClaimProposal{ChoreographyRunBinding: f.binding,
		Task: f.spec.Task, Attempt: 1, Node: "peer", Branch: f.spec.Branch,
		ExpectedOID: f.taskRoot, ExpectedLedgerOID: start.OID, GraphRootOID: f.root,
		MembershipEpochOID: f.complete, CapacityAuthorityID: "11111111111111111111111111111111",
		PickupID:      pickupID,
		LeaseIntentID: nodeSlotLeaseID(NodeSlotIntent{Run: f.binding.Run, Task: f.spec.Task, Attempt: 1, PickupID: pickupID}),
		LeaseWeight:   1, InputsDigest: inputsDigest, TemplateDigest: f.spec.TemplateDigest,
		BindingsDigest: identityDigest, ProposalID: "unstorable-fatal-binding"}
	blockStoreObjects(t, f.endpoint.store)

	_, first := broker.AcceptClaim(t.Context(), proposal)
	mock.Advance(refusedClaimDecisionSpan / 2)
	_, early := broker.AcceptClaim(t.Context(), proposal)
	mock.Advance(refusedClaimDecisionSpan - refusedClaimDecisionSpan/2)
	_, err = broker.AcceptClaim(t.Context(), proposal)

	require.True(t, gitx.IsObjectStoreRefusal(first), "%v", first)
	assert.False(t, isUnstoredClaimDecisionStop(first), "the first refusal leaves the claim unsettled: %v", first)
	assert.False(t, isUnstoredClaimDecisionStop(early), "a refusal before the span leaves it unsettled: %v", early)
	require.ErrorIs(t, err, ErrChoreographyBindingFatal)
	require.True(t, gitx.IsObjectStoreRefusal(err), "%v", err)
	require.True(t, isUnstoredClaimDecisionStop(err), "%v", err)
	require.True(t, isUnstoredClaimDecisionStop(broker.fault), "every task wait reads the fault")
	assert.Empty(t, reported, "the binding's failure was not reported as a stopping run")
	assert.False(t, broker.stopping, "no stop was written")
	assert.Equal(t, start.OID, remoteChoreographyOID(t, f.endpoint, FormatChoreographyLedgerBranch(f.binding.Run)),
		"the ledger holds nothing after the execution's start")
	page, err := persist.ReadEvents(t.Context(), ChoreographyEventCursor{}, 4)
	require.NoError(t, err)
	assert.Len(t, page.Events, 2, "no stop and no refusal was written")
}
