// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"context"
	"os"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

const (
	decisionReplayResultID     = "decision-replay-result"
	decisionReplayResultOID    = "decision-replay-result-oid"
	decisionReplayResultDigest = "decision-replay-output"
	decisionReplayPayloadHash  = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	decisionReplayPayloadName  = "empty-result-payload"
	decisionReplayOneWrite     = 1
	decisionReplayTwoWrites    = 2
)

func (g *GitChoreographyPersist) isRecordedClaimRefusal(proposalDigest string) bool {
	return g.decisionReceiptSequence(ChoreographyReceipt{Refused: true, ProposalDigest: proposalDigest}) !=
		choreographyLedgerRootSequence
}

type decisionReplayPersist struct {
	*decisionWaitPersist
	claimReceipt  ChoreographyReceipt
	resultReceipt ChoreographyReceipt
	resultWrites  int
	resultErr     error
	resultLands   bool
}

func (p *decisionReplayPersist) LookupReceipt(ctx context.Context, query ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error) {
	for _, receipt := range []ChoreographyReceipt{p.claimReceipt, p.resultReceipt} {
		if receipt.OID != "" && receipt.Kind == query.Kind && receipt.ProposalDigest == query.ProposalDigest {
			return receipt, true, nil
		}
	}
	return p.decisionWaitPersist.LookupReceipt(ctx, query)
}

func (p *decisionReplayPersist) PersistResult(_ context.Context, result ChoreographyResultProposal, _ *os.File) (ChoreographyReceipt, error) {
	p.resultWrites++
	if p.resultErr != nil && !p.resultLands {
		return ChoreographyReceipt{}, p.resultErr
	}
	query, err := FormatResultReceiptQuery(result)
	if err != nil {
		return ChoreographyReceipt{}, err
	}
	p.resultReceipt = ChoreographyReceipt{
		ChoreographyRunBinding: result.ChoreographyRunBinding,
		Kind:                   choreographyResultKind, Task: result.Task, Attempt: result.Attempt,
		Node: result.Node, Branch: result.Branch, ProposalID: result.ProposalID,
		ProposalDigest: query.ProposalDigest, OID: decisionReplayResultOID, Accepted: true,
	}
	if p.resultErr != nil {
		return ChoreographyReceipt{}, p.resultErr
	}
	return p.resultReceipt, nil
}

type decisionReplayFixture struct {
	*decisionWaitFixture
	store   *decisionReplayPersist
	claim   ChoreographyClaimProposal
	result  ChoreographyResultProposal
	payload *os.File
}

func newDecisionReplayFixture(t *testing.T) *decisionReplayFixture {
	t.Helper()
	fixture := newDecisionWaitFixture(t, decisionWaitTestBound, &unstoredDecisionPersist{})
	store := &decisionReplayPersist{decisionWaitPersist: fixture.waits}
	fixture.broker.persist = store
	claim := fixture.proposal(t, unstoredDecisionPeer, unstoredDecisionLedgerHead)
	receipt, err := fixture.broker.AcceptClaim(t.Context(), claim)
	require.NoError(t, err)
	require.True(t, receipt.Accepted)
	store.claimReceipt = receipt
	result := ChoreographyResultProposal{
		ChoreographyRunBinding: fixture.binding,
		Task:                   claim.Task, Attempt: claim.Attempt, Node: claim.Node, Branch: claim.Branch,
		ClaimOID: receipt.OID, InputsDigest: claim.InputsDigest, ProposalID: decisionReplayResultID,
		ResultDigest: decisionReplayResultDigest, PayloadSHA256: decisionReplayPayloadHash,
	}
	payload, err := os.CreateTemp(t.TempDir(), decisionReplayPayloadName)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, payload.Close()) })
	return &decisionReplayFixture{decisionWaitFixture: fixture, store: store, claim: claim, result: result, payload: payload}
}

func (f *decisionReplayFixture) assertOldClaimLookup(t *testing.T) {
	t.Helper()
	query, err := FormatClaimReceiptQuery(f.claim)
	require.NoError(t, err)
	receipt, isFound, err := f.broker.LookupReceipt(t.Context(), query)
	require.NoError(t, err)
	require.True(t, isFound)
	require.Equal(t, f.store.claimReceipt, receipt)
}

func (f *decisionReplayFixture) assertOldClaimReplay(t *testing.T) {
	t.Helper()
	receipt, err := f.broker.AcceptClaim(t.Context(), f.claim)
	require.NoError(t, err)
	require.Equal(t, f.store.claimReceipt, receipt)
}

func (f *decisionReplayFixture) failResult(t *testing.T) {
	t.Helper()
	f.store.resultErr = syscall.ENOSPC
	_, err := f.broker.AcceptResult(t.Context(), f.result, f.payload)
	require.ErrorIs(t, err, syscall.ENOSPC)
	f.assertOpen(t, decisionWaitTestOneWait)
}

func TestDecisionWaitPreservesFailedResultThroughClaimActions(t *testing.T) {
	for _, action := range []struct {
		name  string
		apply func(*decisionReplayFixture, *testing.T)
	}{
		{name: "silence", apply: func(*decisionReplayFixture, *testing.T) {}},
		{name: "missing Result receipt", apply: func(f *decisionReplayFixture, t *testing.T) {
			query, err := FormatResultReceiptQuery(f.result)
			require.NoError(t, err)
			_, isFound, err := f.broker.LookupReceipt(t.Context(), query)
			require.NoError(t, err)
			require.False(t, isFound)
		}},
		{name: "old Claim lookup", apply: (*decisionReplayFixture).assertOldClaimLookup},
		{name: "old Claim replay", apply: (*decisionReplayFixture).assertOldClaimReplay},
		{name: "fresh Claim refusal", apply: func(f *decisionReplayFixture, t *testing.T) {
			newClaim := f.proposal(t, unstoredDecisionFirstNode, unstoredDecisionLedgerHead)
			receipt, err := f.broker.AcceptClaim(t.Context(), newClaim)
			require.NoError(t, err)
			require.True(t, receipt.Refused)
			require.Equal(t, decisionReplayOneWrite, f.persist.refusalCalls)
		}},
	} {
		t.Run(action.name, func(t *testing.T) {
			fixture := newDecisionReplayFixture(t)
			fixture.clock.Advance(decisionWaitTestStep)
			fixture.failResult(t)
			fixture.clock.Advance(decisionWaitTestStep)

			action.apply(fixture, t)

			require.Equal(t, decisionReplayOneWrite, fixture.persist.claimCalls)
			require.Equal(t, decisionReplayOneWrite, fixture.store.resultWrites)
			fixture.assertOpen(t, decisionWaitTestOneWait)
			fixture.clock.Advance(decisionWaitTestBound - decisionWaitTestStep)
			fixture.assertBoundStop(t, fixture.claim.Task, fixture.claim.Node, decisionWaitTestBound, syscall.ENOSPC)
		})
	}
}

func TestDecisionWaitPreservesFailedClaimThroughOlderClaimReceipt(t *testing.T) {
	for _, action := range []struct {
		name  string
		apply func(*decisionReplayFixture, *testing.T)
	}{
		{name: "lookup", apply: (*decisionReplayFixture).assertOldClaimLookup},
		{name: "replay", apply: (*decisionReplayFixture).assertOldClaimReplay},
	} {
		t.Run(action.name, func(t *testing.T) {
			fixture := newDecisionReplayFixture(t)
			fixture.clock.Advance(decisionWaitTestStep)
			fixture.persist.refusalErr = syscall.ENOSPC
			newClaim := fixture.proposal(t, unstoredDecisionFirstNode, unstoredDecisionLedgerHead)
			_, err := fixture.broker.AcceptClaim(t.Context(), newClaim)
			require.ErrorIs(t, err, syscall.ENOSPC)
			fixture.assertOpen(t, decisionWaitTestOneWait)
			fixture.clock.Advance(decisionWaitTestStep)

			action.apply(fixture, t)

			require.Equal(t, decisionReplayOneWrite, fixture.persist.claimCalls)
			require.Equal(t, decisionReplayOneWrite, fixture.persist.refusalCalls)
			fixture.assertOpen(t, decisionWaitTestOneWait)
			fixture.clock.Advance(decisionWaitTestBound - decisionWaitTestStep)
			fixture.assertBoundStop(t, newClaim.Task, newClaim.Node, decisionWaitTestBound, syscall.ENOSPC)
		})
	}
}

func TestDecisionWaitDiscoversNewMatchingResultWithoutReply(t *testing.T) {
	for _, recovery := range []string{"lookup", "replay"} {
		t.Run(recovery, func(t *testing.T) {
			fixture := newDecisionReplayFixture(t)
			fixture.store.resultLands = true
			fixture.failResult(t)
			fixture.clock.Advance(decisionWaitTestStep)

			if recovery == "lookup" {
				query, err := FormatResultReceiptQuery(fixture.result)
				require.NoError(t, err)
				receipt, isFound, err := fixture.broker.LookupReceipt(t.Context(), query)
				require.NoError(t, err)
				require.True(t, isFound)
				require.Equal(t, fixture.store.resultReceipt, receipt)
			} else {
				receipt, err := fixture.broker.AcceptResult(t.Context(), fixture.result, fixture.payload)
				require.NoError(t, err)
				require.Equal(t, fixture.store.resultReceipt, receipt)
			}

			require.Equal(t, decisionReplayOneWrite, fixture.store.resultWrites)
			fixture.assertOpen(t, decisionWaitNoneOpen)
			fixture.clock.Advance(decisionWaitTestBound)
			require.NoError(t, fixture.broker.fault)
		})
	}
}

func TestDecisionWaitKeepsIndependentKindsOnOneTask(t *testing.T) {
	fixture := newDecisionReplayFixture(t)
	fixture.failResult(t)
	fixture.clock.Advance(decisionWaitTestStep)
	fixture.persist.refusalErr = syscall.EIO
	newClaim := fixture.proposal(t, unstoredDecisionFirstNode, unstoredDecisionLedgerHead)
	_, err := fixture.broker.AcceptClaim(t.Context(), newClaim)
	require.ErrorIs(t, err, syscall.EIO)
	fixture.assertOpen(t, decisionWaitTestTwo)

	fixture.store.resultErr = nil
	receipt, err := fixture.broker.AcceptResult(t.Context(), fixture.result, fixture.payload)
	require.NoError(t, err)
	require.True(t, receipt.Accepted)
	require.Equal(t, decisionReplayTwoWrites, fixture.store.resultWrites)
	fixture.assertOpen(t, decisionWaitTestOneWait)

	fixture.clock.Advance(decisionWaitTestBound - decisionWaitTestTick)
	require.NoError(t, fixture.broker.fault)
	fixture.clock.Advance(decisionWaitTestTick)
	fixture.assertBoundStop(t, newClaim.Task, newClaim.Node, decisionWaitTestBound, syscall.EIO)
}

func TestDecisionWaitOnlyRecordedRefusalClearsClaimWait(t *testing.T) {
	fixture := newDecisionWaitGitFixture(t)
	fixture.broker.executionStarted = false
	cause := newDecisionWaitGitFailure(t)
	failure := decisionFailure{
		key:  decisionWaitKey{task: fixture.claim.Task, kind: decisionWaitKindClaim},
		node: fixture.claim.Node, err: cause,
	}
	fixture.broker.decisionWaits.fail(failure)

	recorded, err := fixture.broker.AcceptClaim(t.Context(), fixture.claim)
	require.NoError(t, err)
	require.True(t, recorded.Refused)
	require.True(t, fixture.persist.isRecordedClaimRefusal(recorded.ProposalDigest))
	require.Equal(t, int32(decisionWaitNoneOpen), fixture.broker.decisionWaits.open.Load())

	fixture.clock.Advance(decisionWaitTestStep)
	fixture.broker.decisionWaits.fail(failure)
	stale := fixture.claim
	stale.ProposalID += "-stale"
	reply, err := fixture.broker.AcceptClaim(t.Context(), stale)
	require.NoError(t, err)
	require.True(t, reply.Refused)
	require.False(t, fixture.persist.isRecordedClaimRefusal(reply.ProposalDigest))
	require.Equal(t, recorded.FenceOID, reply.FenceOID)
	require.Equal(t, int32(decisionWaitTestOneWait), fixture.broker.decisionWaits.open.Load())

	fixture.clock.Advance(decisionWaitTestBound)
	require.True(t, isUndecidedDecisionStop(fixture.broker.fault))
	require.ErrorIs(t, fixture.broker.fault, cause)
}

func TestDecisionWaitDiscoversNewRecordedClaimRefusal(t *testing.T) {
	fixture := newDecisionWaitGitFixture(t)
	query, err := FormatClaimReceiptQuery(fixture.claim)
	require.NoError(t, err)
	_, isFound, err := fixture.broker.LookupReceipt(t.Context(), query)
	require.NoError(t, err)
	require.False(t, isFound)
	// Model a refusal transaction whose durable write was followed by an
	// error, leaving the broker unable to return a receipt in that call.
	recorded, err := fixture.persist.PersistRefusal(t.Context(), fixture.claim, ChoreographyRefusalNotReady)
	require.NoError(t, err)
	require.True(t, fixture.persist.isRecordedClaimRefusal(recorded.ProposalDigest))
	fixture.broker.decisionWaits.fail(decisionFailure{
		key:  decisionWaitKey{task: fixture.claim.Task, kind: decisionWaitKindClaim},
		node: fixture.claim.Node, err: syscall.EIO, absentProposalDigest: query.ProposalDigest,
	})
	fixture.clock.Advance(decisionWaitTestStep)

	receipt, isFound, err := fixture.broker.LookupReceipt(t.Context(), query)
	require.NoError(t, err)
	require.True(t, isFound)
	require.Equal(t, recorded.FenceOID, receipt.FenceOID)
	require.Equal(t, int32(decisionWaitNoneOpen), fixture.broker.decisionWaits.open.Load())
	fixture.clock.Advance(decisionWaitTestBound)
	require.NoError(t, fixture.broker.fault)
}

type decisionReplayBlockedClaimLog struct {
	entered chan struct{}
	release chan struct{}
	mu      sync.Mutex
	log     *bytes.Buffer
}

func (w *decisionReplayBlockedClaimLog) Write(message []byte) (int, error) {
	if bytes.Contains(message, []byte(choreographyClaimAcceptedMessage)) {
		close(w.entered)
		<-w.release
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.log.Write(message)
}

func TestDecisionWaitPreservesFailureAfterEarlierClaimStore(t *testing.T) {
	fixture := newDecisionWaitFixture(t, decisionWaitTestBound, &unstoredDecisionPersist{})
	log := &decisionReplayBlockedClaimLog{entered: make(chan struct{}), release: make(chan struct{}), log: fixture.logs}
	fixture.broker.log = zerolog.New(log).Level(zerolog.DebugLevel)
	claim := fixture.proposal(t, unstoredDecisionPeer, unstoredDecisionLedgerHead)
	claimDone := make(chan error, decisionReplayOneWrite)
	var release sync.Once
	t.Cleanup(func() { release.Do(func() { close(log.release) }) })
	go func() {
		_, err := fixture.broker.AcceptClaim(t.Context(), claim)
		claimDone <- err
	}()
	select {
	case <-log.entered:
	case <-time.After(decisionWaitGitWaitLimit):
		t.Fatal("the successful Claim did not reach its decision log")
	}

	fixture.persist.refusalErr = syscall.ENOSPC
	laterClaim := fixture.proposal(t, unstoredDecisionFirstNode, unstoredDecisionLedgerHead)
	_, err := fixture.broker.AcceptClaim(t.Context(), laterClaim)
	require.ErrorIs(t, err, syscall.ENOSPC)
	fixture.assertOpen(t, decisionWaitTestOneWait)

	release.Do(func() { close(log.release) })
	require.NoError(t, <-claimDone)
	fixture.clock.Advance(decisionWaitTestBound)
	fixture.assertBoundStop(t, laterClaim.Task, laterClaim.Node, decisionWaitTestBound, syscall.ENOSPC)
}

func TestDecisionWaitRejectsAMissOlderThanAnExistingWait(t *testing.T) {
	fixture := newDecisionReplayFixture(t)
	query, err := FormatClaimReceiptQuery(fixture.claim)
	require.NoError(t, err)
	missGeneration := fixture.broker.decisionWaits.generation.Load()
	fixture.persist.refusalErr = syscall.ENOSPC
	laterClaim := fixture.proposal(t, unstoredDecisionFirstNode, unstoredDecisionLedgerHead)
	_, err = fixture.broker.AcceptClaim(t.Context(), laterClaim)
	require.ErrorIs(t, err, syscall.ENOSPC)
	fixture.assertOpen(t, decisionWaitTestOneWait)

	key := decisionWaitKey{task: fixture.claim.Task, kind: decisionWaitKindClaim}
	fixture.broker.noteDecisionFailure(decisionFailure{ctx: t.Context(), key: key, node: laterClaim.Node, err: syscall.ENOSPC,
		absentProposalDigest: query.ProposalDigest, lookupGeneration: missGeneration})
	fixture.assertOldClaimLookup(t)

	fixture.clock.Advance(decisionWaitTestBound)
	fixture.assertBoundStop(t, laterClaim.Task, laterClaim.Node, decisionWaitTestBound, syscall.ENOSPC)
}

func TestDecisionWaitPreservesFailureAfterDuplicateOfRecordedRefusal(t *testing.T) {
	fixture := newDecisionWaitGitFixture(t)
	query, err := FormatClaimReceiptQuery(fixture.claim)
	require.NoError(t, err)
	_, isFound, err := fixture.broker.LookupReceipt(t.Context(), query)
	require.NoError(t, err)
	require.False(t, isFound)
	recorded, err := fixture.persist.PersistRefusal(t.Context(), fixture.claim, ChoreographyRefusalNotReady)
	require.NoError(t, err)
	require.True(t, fixture.persist.isRecordedClaimRefusal(recorded.ProposalDigest))
	cause := newDecisionWaitGitFailure(t)
	fixture.broker.decisionWaits.fail(decisionFailure{
		key:  decisionWaitKey{task: fixture.claim.Task, kind: decisionWaitKindClaim},
		node: fixture.claim.Node, err: cause,
	})

	// The duplicate's receipt lookup missed before the other request wrote
	// the refusal. It enters the serialized store path after that write.
	fixture.broker.mu.Lock()
	reply, err := fixture.broker.refuseClaimLocked(t.Context(), fixture.claim, ChoreographyRefusalNotReady)
	fixture.broker.mu.Unlock()
	require.NoError(t, err)
	require.True(t, reply.Refused)
	require.Equal(t, recorded.FenceOID, reply.FenceOID)
	require.Equal(t, recorded.ProposalDigest, reply.ProposalDigest)
	require.Equal(t, int32(decisionWaitTestOneWait), fixture.broker.decisionWaits.open.Load())

	fixture.clock.Advance(decisionWaitTestBound)
	require.True(t, isUndecidedDecisionStop(fixture.broker.fault))
	require.ErrorIs(t, fixture.broker.fault, cause)
}
