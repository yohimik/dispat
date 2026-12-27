// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"
)

const decisionReplayLaterSuffix = "-later-continuation"

// Direct registration fixtures bypass the receipt lookup.
func (b *FirstNodeBroker) registerContinuation(ctx context.Context, result choreographyContinuationResult,
	proposal ChoreographyClaimProposal, digest string) *choreographyPendingContinuation {
	return b.registerContinuationAfterMiss(ctx, result, proposal, continuationReceiptMiss{digest: digest})
}

type decisionReplayInterleavedStore struct {
	*GitChoreographyPersist
	afterMiss   func()
	failLookup  string
	failRefusal string
}

func (s *decisionReplayInterleavedStore) LookupReceipt(ctx context.Context, q ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error) {
	if q.ProposalDigest == s.failLookup {
		return ChoreographyReceipt{}, false, syscall.ENOSPC
	}
	r, found, err := s.GitChoreographyPersist.LookupReceipt(ctx, q)
	if q.Kind == choreographyClaimKind && !found && err == nil && s.afterMiss != nil {
		run := s.afterMiss
		s.afterMiss = nil
		run()
	}
	return r, found, err
}

func (s *decisionReplayInterleavedStore) persistRefusalDecision(ctx context.Context, c ChoreographyClaimProposal, reason string) (ChoreographyReceipt, bool, error) {
	if c.ProposalID == s.failRefusal {
		return ChoreographyReceipt{}, false, syscall.EIO
	}
	return s.GitChoreographyPersist.persistRefusalDecision(ctx, c, reason)
}

func TestDecisionWaitRejectsAContinuationMissBeforeAnotherWait(t *testing.T) {
	f := newSettlementEntryFixture(t, choreographyBrokerAbsentState)
	f.stopPreparation()
	mock := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: decisionWaitTestStart}})
	f.broker.decisionWaits.init(decisionWaitTestBound, mock, f.broker.expireDecisionWait)
	old := f.heldContinuation(t)
	query, err := FormatClaimReceiptQuery(old)
	require.NoError(t, err)
	later := f.heldContinuation(t)
	later.ProposalID += decisionReplayLaterSuffix
	laterQuery, err := FormatClaimReceiptQuery(later)
	require.NoError(t, err)
	require.NotEqual(t, laterQuery.ProposalDigest, query.ProposalDigest)
	store := &decisionReplayInterleavedStore{GitChoreographyPersist: f.persist}
	f.broker.persist = store
	store.afterMiss = func() {
		// A concurrent retry of the original request records the refusal.
		_, answer := f.submitHeldResult(t, old)
		requireContinuationRefused(t, old, answer)
		require.True(t, f.persist.isRecordedClaimRefusal(query.ProposalDigest))
		// A later operation then opens an independent continuation deadline.
		store.failLookup = laterQuery.ProposalDigest
		_, answer = f.submitHeldResult(t, later)
		require.True(t, answer.IsUnsettled)
		require.Equal(t, int32(decisionWaitTestOneWait), f.broker.decisionWaits.open.Load())
		mock.Advance(decisionWaitTestStep)
		store.failRefusal = old.ProposalID
	}
	_, answer := f.submitHeldResult(t, old)
	require.True(t, answer.IsUnsettled)
	require.Equal(t, int32(decisionWaitTestOneWait), f.broker.decisionWaits.open.Load())
	r, found, err := f.broker.LookupReceipt(t.Context(), query)
	require.NoError(t, err)
	require.True(t, found && r.Refused)
	assert.Equal(t, int32(decisionWaitTestOneWait), f.broker.decisionWaits.open.Load())
	mock.Advance(decisionWaitTestBound - decisionWaitTestStep)
	require.True(t, isUndecidedDecisionStop(f.broker.fault), "a refusal stored before the later failed operation cannot cancel its deadline")
}

type decisionReplayLostClaimReply struct {
	*decisionReplayInterleavedStore
}

func (s *decisionReplayLostClaimReply) persistRefusalDecision(ctx context.Context, c ChoreographyClaimProposal, reason string) (ChoreographyReceipt, bool, error) {
	_, wrote, err := s.GitChoreographyPersist.persistRefusalDecision(ctx, c, reason)
	if !wrote || err != nil {
		return ChoreographyReceipt{}, false, err
	}
	return ChoreographyReceipt{}, false, syscall.EIO
}

func (s *decisionReplayLostClaimReply) PersistClaim(ctx context.Context, proposal ChoreographyClaimProposal) (ChoreographyReceipt, error) {
	_, err := s.GitChoreographyPersist.PersistClaim(ctx, proposal)
	if err != nil {
		return ChoreographyReceipt{}, err
	}
	return ChoreographyReceipt{}, syscall.EIO
}

func TestDecisionWaitDiscoversAMatchingAcceptanceWrittenDuringAnotherWait(t *testing.T) {
	requireMatchingClaimWrittenDuringAnotherWait(t, true)
}

func TestDecisionWaitDiscoversAMatchingRefusalWrittenDuringAnotherWait(t *testing.T) {
	requireMatchingClaimWrittenDuringAnotherWait(t, false)
}

func requireMatchingClaimWrittenDuringAnotherWait(t *testing.T, executionStarted bool) {
	t.Helper()
	f := newDecisionWaitGitFixture(t)
	f.broker.executionStarted = executionStarted
	earlier := f.claim
	query, err := FormatClaimReceiptQuery(earlier)
	require.NoError(t, err)
	later := f.claim
	later.ProposalID += decisionReplayLaterSuffix
	laterQuery, err := FormatClaimReceiptQuery(later)
	require.NoError(t, err)
	store := &decisionReplayLostClaimReply{decisionReplayInterleavedStore: &decisionReplayInterleavedStore{GitChoreographyPersist: f.persist}}
	f.broker.persist = store
	store.afterMiss = func() {
		store.failLookup = laterQuery.ProposalDigest
		_, err := f.broker.AcceptClaim(t.Context(), later)
		require.ErrorIs(t, err, syscall.ENOSPC)
		require.Equal(t, int32(decisionWaitTestOneWait), f.broker.decisionWaits.open.Load())
		require.False(t, f.persist.isRecordedClaimRefusal(query.ProposalDigest))
		f.clock.Advance(decisionWaitTestStep)
	}
	_, err = f.broker.AcceptClaim(t.Context(), earlier)
	require.ErrorIs(t, err, syscall.EIO)
	if executionStarted {
		require.NotEmpty(t, f.persist.acceptedCursor(query.ProposalDigest).OID)
	} else {
		require.True(t, f.persist.isRecordedClaimRefusal(query.ProposalDigest))
	}
	require.Equal(t, int32(decisionWaitTestOneWait), f.broker.decisionWaits.open.Load())
	r, found, err := f.broker.LookupReceipt(t.Context(), query)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, executionStarted, r.Accepted)
	require.Equal(t, !executionStarted, r.Refused)
	assert.Equal(t, int32(decisionWaitNoneOpen), f.broker.decisionWaits.open.Load())
	f.clock.Advance(decisionWaitTestBound - decisionWaitTestStep)
	require.NoError(t, f.broker.fault, "the newer durable decision must close the original wait")
}
