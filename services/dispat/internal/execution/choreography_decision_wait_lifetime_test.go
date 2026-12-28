// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"strings"
	"syscall"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

const (
	lifetimeStopRefusalMessage = "admission stop was refused; the decision wait remains open"
	lifetimeDecisionErrorField = "decisionError"
)

type lifetimeInvalidationStore struct {
	*decisionWaitPersist
	invalidationErr error
}

func (s *lifetimeInvalidationStore) PersistInputInvalidation(context.Context, ChoreographyInputInvalidationRequest) error {
	return s.invalidationErr
}

func TestDecisionWaitRetainedAfterRefusedCloseStillBoundsServing(t *testing.T) {
	store := &unstoredDecisionPersist{stopErr: syscall.ENOSPC}
	f := newDecisionWaitFixture(t, decisionWaitTestBound, store)
	cause := newDecisionWaitGitFailure(t)
	proposal := f.failOnce(t, unstoredDecisionPeer, cause)
	f.assertOpen(t, decisionWaitTestOneWait)

	c := &Coordinator{choreographyBroker: f.broker}
	require.ErrorIs(t, c.Close(t.Context()), store.stopErr)
	require.True(t, f.broker.resolutionsStopped)
	require.False(t, f.broker.stopping)
	require.NoError(t, f.broker.fault)
	f.assertOpen(t, decisionWaitTestOneWait)

	// A new request can still reach the store before the old decision times out.
	replyCause := syscall.EIO
	f.waits.replayErrs = []error{replyCause}
	_, err := f.broker.AcceptClaim(t.Context(), proposal)
	require.ErrorIs(t, err, replyCause)
	f.clock.Advance(decisionWaitTestBound)
	f.assertBoundStop(t, proposal.Task, proposal.Node, decisionWaitTestBound, replyCause)

	events := f.lines(t, lifetimeStopRefusalMessage)
	require.Len(t, events, 1)
	require.Equal(t, zerolog.LevelDebugValue, events[0][zerolog.LevelFieldName])
	require.Equal(t, proposal.Task, events[0][ChoreographyTaskLogField])
	require.Contains(t, events[0][zerolog.ErrorFieldName], store.stopErr.Error())
	require.Contains(t, events[0][lifetimeDecisionErrorField], cause.Error())
}

func TestRefusedCloseStillAllowsAClaimDecision(t *testing.T) {
	f := newDecisionWaitFixture(t, decisionWaitTestBound, &unstoredDecisionPersist{stopErr: syscall.ENOSPC})
	proposal := f.failOnce(t, unstoredDecisionPeer, syscall.EIO)
	c := &Coordinator{choreographyBroker: f.broker}
	require.ErrorIs(t, c.Close(t.Context()), syscall.ENOSPC)
	f.assertOpen(t, decisionWaitTestOneWait)

	receipt, err := f.broker.AcceptClaim(t.Context(), proposal)
	require.NoError(t, err)
	require.True(t, receipt.Accepted)
	require.Equal(t, 1, f.persist.claimCalls)
	f.assertOpen(t, decisionWaitNoneOpen)
	f.clock.Advance(decisionWaitTestBound)
	require.NoError(t, f.broker.fault)
}

func TestDecisionWaitDisarmsAtSignedInputInvalidation(t *testing.T) {
	for _, tc := range []struct {
		name            string
		invalidationErr error
		stopErr         error
	}{
		{name: "both writes land"},
		{name: "follow-up stop refused", stopErr: syscall.ENOSPC},
		{name: "invalidation refused", invalidationErr: syscall.EIO},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDecisionWaitFixture(t, decisionWaitTestBound, &unstoredDecisionPersist{stopErr: tc.stopErr})
			store := &lifetimeInvalidationStore{decisionWaitPersist: f.waits, invalidationErr: tc.invalidationErr}
			f.broker.persist = store
			proposal := f.failOnce(t, unstoredDecisionPeer, syscall.ENOSPC)
			f.assertOpen(t, decisionWaitTestOneWait)

			err := f.broker.InvalidatePreparedInput(t.Context(), ChoreographyInputInvalidationRequest{
				ChoreographyRunBinding: f.broker.binding,
				GraphRootOID:           f.broker.graphRootOID,
				OldPreparedOID:         strings.Repeat("a", 40),
				NewPreparedOID:         strings.Repeat("b", 40),
				AffectedTasks:          []string{proposal.Task},
			})
			if tc.invalidationErr != nil {
				require.ErrorIs(t, err, tc.invalidationErr)
				require.False(t, f.broker.stopping)
				f.assertOpen(t, decisionWaitTestOneWait)
				f.clock.Advance(decisionWaitTestBound)
				require.True(t, isUndecidedDecisionStop(f.broker.fault))
				return
			}
			require.True(t, errors.Is(err, tc.stopErr), "invalidation returned %v, want %v", err, tc.stopErr)
			require.True(t, f.broker.stopping)
			require.Equal(t, tc.stopErr == nil, f.broker.signedStop)
			f.assertOpen(t, decisionWaitNoneOpen)
			f.clock.Advance(decisionWaitTestBound)
			require.NoError(t, f.broker.fault)
			require.Empty(t, f.lines(t, undecidedDecisionLogMessage))
		})
	}
}

func TestDecisionWaitCannotReplaceAnOutstandingSettlementFault(t *testing.T) {
	f := newDecisionWaitFixture(t, decisionWaitTestBound, &unstoredDecisionPersist{})
	proposal := f.failOnce(t, unstoredDecisionPeer, syscall.EIO)

	f.broker.mu.Lock()
	f.broker.latchSettlementApplyFailure(ChoreographyTaskPackageSettled, proposal.Task, syscall.ENOSPC)
	fault := f.broker.fault
	f.broker.mu.Unlock()

	c := &Coordinator{choreographyBroker: f.broker}
	require.ErrorIs(t, c.Close(t.Context()), fault)
	require.ErrorIs(t, fault, errChoreographyAtomicUnresolved)
	require.ErrorIs(t, fault, syscall.ENOSPC)
	_, err := f.broker.AcceptClaim(t.Context(), proposal)
	require.ErrorIs(t, err, fault)
	require.Zero(t, f.persist.claimCalls)
	f.assertOpen(t, decisionWaitTestOneWait)

	f.clock.Advance(decisionWaitTestBound)
	require.ErrorIs(t, f.broker.fault, fault)
	require.Empty(t, f.lines(t, undecidedDecisionLogMessage))
	f.assertOpen(t, decisionWaitNoneOpen)
}
