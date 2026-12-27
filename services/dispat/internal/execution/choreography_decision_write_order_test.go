// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"
)

type decisionWriteOrderStore struct {
	*GitChoreographyPersist
	failed string
	before func()
	after  func()
	lose   bool
}

func (s *decisionWriteOrderStore) LookupReceipt(ctx context.Context, q ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error) {
	if q.ProposalDigest == s.failed {
		return ChoreographyReceipt{}, false, syscall.ENOSPC
	}
	return s.GitChoreographyPersist.LookupReceipt(ctx, q)
}

func (s *decisionWriteOrderStore) persistRefusalDecision(ctx context.Context, c ChoreographyClaimProposal, reason string) (ChoreographyReceipt, bool, error) {
	s.before()
	r, wrote, err := s.GitChoreographyPersist.persistRefusalDecision(ctx, c, reason)
	if !wrote || err != nil {
		return r, wrote, err
	}
	s.after()
	if s.lose {
		return ChoreographyReceipt{}, false, syscall.EIO
	}
	return r, wrote, nil
}

func (s *decisionWriteOrderStore) PersistClaim(ctx context.Context, c ChoreographyClaimProposal) (ChoreographyReceipt, error) {
	s.before()
	r, err := s.GitChoreographyPersist.PersistClaim(ctx, c)
	if err != nil {
		return r, err
	}
	s.after()
	if s.lose {
		return ChoreographyReceipt{}, syscall.EIO
	}
	return r, nil
}

func TestDecisionWaitOrdersClaimsAtTheDurableWrite(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		accept, failBefore, lose bool
	}{
		{"beforeRefusalLost", false, true, true}, {"beforeAcceptanceLost", true, true, true},
		{"afterRefusalSuccess", false, false, false}, {"afterAcceptanceSuccess", true, false, false},
		{"beforeRefusalSuccess", false, true, false}, {"beforeAcceptanceSuccess", true, true, false},
		{"afterRefusalLost", false, false, true}, {"afterAcceptanceLost", true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDecisionWaitGitFixture(t)
			f.broker.executionStarted = tc.accept
			earlier := f.claim
			query, err := FormatClaimReceiptQuery(earlier)
			require.NoError(t, err)
			later := f.claim
			later.ProposalID += decisionReplayLaterSuffix
			laterQuery, err := FormatClaimReceiptQuery(later)
			require.NoError(t, err)
			store := &decisionWriteOrderStore{GitChoreographyPersist: f.persist, failed: laterQuery.ProposalDigest, before: func() {}, after: func() {}, lose: tc.lose}
			f.broker.persist = store
			fail := func() {
				_, err := f.broker.AcceptClaim(t.Context(), later)
				require.ErrorIs(t, err, syscall.ENOSPC)
				require.Equal(t, int32(decisionWaitTestOneWait), f.broker.decisionWaits.open.Load())
				if tc.accept {
					require.Equal(t, !tc.failBefore, f.persist.acceptedCursor(query.ProposalDigest).OID != choreographyBrokerAbsentState)
				} else {
					require.Equal(t, !tc.failBefore, f.persist.isRecordedClaimRefusal(query.ProposalDigest))
				}
				f.clock.Advance(decisionWaitTestStep)
			}
			if tc.failBefore {
				store.before = fail
			} else {
				store.after = fail
			}
			_, err = f.broker.AcceptClaim(t.Context(), earlier)
			if tc.lose {
				require.ErrorIs(t, err, syscall.EIO)
			} else {
				require.NoError(t, err)
			}
			t.Logf("waits after response = %d", f.broker.decisionWaits.open.Load())
			r, found, err := f.broker.LookupReceipt(t.Context(), query)
			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, tc.accept, r.Accepted)
			require.Equal(t, !tc.accept, r.Refused)
			t.Logf("waits after readback = %d", f.broker.decisionWaits.open.Load())
			f.clock.Advance(decisionWaitTestBound - decisionWaitTestStep)
			if tc.failBefore {
				require.NoError(t, f.broker.fault, "the newer durable write must close the original wait")
			} else {
				require.True(t, isUndecidedDecisionStop(f.broker.fault), "a later failure must keep the original deadline")
			}
		})
	}
}

const decisionReplayFirstFailureSuffix = "-first-failure"

func TestDecisionWaitKeepsFailureAfterPartialSettlement(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		accept, failBefore, lose bool
	}{
		{"beforeRefusalLost", false, true, true}, {"beforeAcceptanceLost", true, true, true},
		{"afterRefusalSuccess", false, false, false}, {"afterAcceptanceSuccess", true, false, false},
		{"beforeRefusalSuccess", false, true, false}, {"beforeAcceptanceSuccess", true, true, false},
		{"afterRefusalLost", false, false, true}, {"afterAcceptanceLost", true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDecisionWaitGitFixture(t)
			f.broker.executionStarted = tc.accept
			earlier := f.claim
			query, err := FormatClaimReceiptQuery(earlier)
			require.NoError(t, err)
			later := f.claim
			later.ProposalID += decisionReplayLaterSuffix
			laterQuery, err := FormatClaimReceiptQuery(later)
			require.NoError(t, err)
			store := &decisionWriteOrderStore{GitChoreographyPersist: f.persist, failed: laterQuery.ProposalDigest, before: func() {}, after: func() {}, lose: tc.lose}
			f.broker.persist = store
			prior := later
			prior.ProposalID += decisionReplayFirstFailureSuffix
			priorQuery, err := FormatClaimReceiptQuery(prior)
			require.NoError(t, err)
			store.failed = priorQuery.ProposalDigest
			_, err = f.broker.AcceptClaim(t.Context(), prior)
			require.ErrorIs(t, err, syscall.ENOSPC)
			require.Equal(t, int32(decisionWaitTestOneWait), f.broker.decisionWaits.open.Load())
			f.clock.Advance(decisionWaitTestStep)
			store.failed = laterQuery.ProposalDigest
			fail := func() {
				_, err := f.broker.AcceptClaim(t.Context(), later)
				require.ErrorIs(t, err, syscall.ENOSPC)
				require.Equal(t, int32(decisionWaitTestOneWait), f.broker.decisionWaits.open.Load())
				if tc.accept {
					require.Equal(t, !tc.failBefore, f.persist.acceptedCursor(query.ProposalDigest).OID != choreographyBrokerAbsentState)
				} else {
					require.Equal(t, !tc.failBefore, f.persist.isRecordedClaimRefusal(query.ProposalDigest))
				}
				f.clock.Advance(decisionWaitTestStep)
			}
			if tc.failBefore {
				store.before = fail
			} else {
				store.after = fail
			}
			_, err = f.broker.AcceptClaim(t.Context(), earlier)
			if tc.lose {
				require.ErrorIs(t, err, syscall.EIO)
			} else {
				require.NoError(t, err)
			}
			t.Logf("waits after response = %d", f.broker.decisionWaits.open.Load())
			r, found, err := f.broker.LookupReceipt(t.Context(), query)
			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, tc.accept, r.Accepted)
			require.Equal(t, !tc.accept, r.Refused)
			t.Logf("waits after readback = %d", f.broker.decisionWaits.open.Load())

			// A repeat at the same frontier is after the new wait's first failure.
			// It cannot make the survivor start again.
			if !tc.failBefore {
				_, err := f.broker.AcceptClaim(t.Context(), later)
				require.ErrorIs(t, err, syscall.ENOSPC)
			}
			f.clock.Advance(decisionWaitTestBound - decisionWaitTestStep - decisionWaitTestStep)
			require.NoError(t, f.broker.fault, "earlier wait should have settled")
			f.clock.Advance(decisionWaitTestStep)
			if tc.failBefore {
				require.NoError(t, f.broker.fault, "the newer durable write must close the original wait")
			} else {
				require.True(t, isUndecidedDecisionStop(f.broker.fault), "a later failure must keep the original deadline")
			}
		})
	}
}

func TestDecisionWaitKeepsOriginalDeadlineAcrossUnrelatedLedgerProgress(t *testing.T) {
	mock := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: decisionWaitTestStart}})
	waits := &decisionWaits{}
	expiries := &decisionWaitExpiries{waits: waits}
	waits.init(decisionWaitTestBound, mock, expiries.expire)
	cause := syscall.EIO
	key := decisionWaitKey{task: unstoredDecisionPackage, kind: decisionWaitKindClaim}
	waits.fail(decisionFailure{key: key, node: unstoredDecisionPeer, err: cause, ledgerSequence: decisionReplayFirstLedgerSequence})
	mock.Advance(decisionWaitTestStep)
	later := decisionFailure{key: key, node: unstoredDecisionPeer, err: cause, ledgerSequence: decisionReplaySecondLedgerSequence}
	waits.fail(later)
	mock.Advance(decisionWaitTestStep)
	waits.fail(later)

	mock.Advance(decisionWaitTestBound - decisionWaitTestStep - decisionWaitTestStep)
	require.Len(t, expiries.taken, decisionWaitTestOneWait)
	require.Equal(t, decisionWaitTestStart, expiries.taken[0].wait.since)
}

const (
	decisionReplayFirstLedgerSequence uint64 = iota + 1
	decisionReplaySecondLedgerSequence
)

func TestDecisionWaitKeepsReceiptEvidenceAcrossPartialSettlement(t *testing.T) {
	mock := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: decisionWaitTestStart}})
	waits := &decisionWaits{}
	expiries := &decisionWaitExpiries{waits: waits}
	waits.init(decisionWaitTestBound, mock, expiries.expire)
	cause := syscall.EIO
	key := decisionWaitKey{task: unstoredDecisionPackage, kind: decisionWaitKindClaim}
	waits.fail(decisionFailure{key: key, node: unstoredDecisionPeer, err: cause, ledgerSequence: decisionReplayFirstLedgerSequence})
	mock.Advance(decisionWaitTestStep)
	candidate := decisionFailure{key: key, node: unstoredDecisionPeer, err: cause, ledgerSequence: decisionReplaySecondLedgerSequence,
		absentProposalDigest: unstoredDecisionReceiptOID, lookupGeneration: waits.generation.Load()}
	waits.fail(candidate)
	mock.Advance(decisionWaitTestStep)
	later := decisionFailure{key: key, node: unstoredDecisionFirstNode, err: cause, ledgerSequence: decisionReplaySecondLedgerSequence}
	waits.fail(later)

	_, closedOlder := waits.settleOpen(key, decisionWaitResolution{ledgerSequence: decisionReplaySecondLedgerSequence, hasLedger: true})
	require.True(t, closedOlder)
	require.Equal(t, int32(decisionWaitTestOneWait), waits.open.Load())
	require.Equal(t, decisionWaitTestTimer, mock.TimerCount())
	_, closedCandidate := waits.settleOpen(key, decisionWaitResolution{proposalDigest: candidate.absentProposalDigest,
		ledgerSequence: decisionReplaySecondLedgerSequence, hasLedger: true})
	require.True(t, closedCandidate)
	require.Equal(t, int32(decisionWaitTestOneWait), waits.open.Load())

	mock.Advance(decisionWaitTestBound - decisionWaitTestTick)
	require.Empty(t, expiries.taken)
	mock.Advance(decisionWaitTestTick)
	require.Len(t, expiries.taken, decisionWaitTestOneWait)
	require.Equal(t, decisionWaitTestStart.Add(decisionWaitTestStep+decisionWaitTestStep), expiries.taken[0].wait.since)
	require.Equal(t, later.node, expiries.taken[0].wait.node)
}
