// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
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
