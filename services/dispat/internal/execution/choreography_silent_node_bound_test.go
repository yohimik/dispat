// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"

	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func TestChoreographySilentPeerExpiresAtRestartWindow(t *testing.T) {
	s, _, start := newChoreographyElapsedAdmissionFixture(t)
	clk, window := silentNodeFixtureClock(t, s.persist)
	clk.Advance(window)
	broker := recoverSilentNodeFixture(t, s.persist, clk)
	taskID := s.graph.spec.Task

	clk.Advance(window - time.Nanosecond)
	requireNoClaimDisposition(t, broker.ExpireUnclaimed(t.Context(), taskID),
		choreographyNoClaimDispositionEligible)
	require.Equal(t, start.OID, s.ledgerTip(t))
	clk.Advance(time.Nanosecond)
	require.NoError(t, broker.ExpireUnclaimed(t.Context(), taskID))
	page, err := s.persist.ReadEvents(t.Context(), start, 2)
	require.NoError(t, err)
	require.Len(t, page.Events, 1)
	require.Equal(t, ChoreographyNoClaimExpired, page.Events[0].Kind)
	require.Equal(t, taskID, page.Events[0].Task)
	require.Equal(t, page.Events[0].TaskOID, remoteChoreographyOID(t, s.graph.endpoint, s.graph.spec.Branch))

	restarted := recoverSilentNodeFixture(t, s.persist, clk)
	requireNoClaimDisposition(t, restarted.ExpireUnclaimed(t.Context(), taskID),
		choreographyNoClaimDispositionAdvanced)
	require.Equal(t, page.Cursor.OID, s.ledgerTip(t))
}

func TestCompiledAdmissionRearmsForFirstJoinWithoutLedgerActivity(t *testing.T) {
	s, _, start := newChoreographyElapsedAdmissionFixture(t)
	mock, window := silentNodeFixtureClock(t, s.persist)
	clk := &silentNodeObserverClock{Mock: mock, timer: make(chan time.Time, 8)}
	broker := recoverSilentNodeFixture(t, s.persist, clk)
	coordinator := &Coordinator{Run: s.graph.binding.Run, GraphRootOID: s.graph.root,
		choreographyBroker: broker, choreographyPersist: s.persist,
		canonicalMailbox: s.graph.endpoint.mailbox, choreographyInitialized: true}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	finished := make(chan silentNodeObserverOutcome, 1)
	go func() {
		taskID := s.graph.spec.Task
		outcome, err := coordinator.waitCompiledTask(ctx, compiledTaskWaitOptions{TaskID: taskID,
			Request: release.StageRequest{TaskID: taskID, Stage: "build",
				Release: &plan.Release{Pkg: &model.Package{Name: "core"}}}})
		finished <- silentNodeObserverOutcome{outcome: outcome, err: err}
	}()
	defer func() {
		cancel()
		<-finished
	}()
	awaitSilentNodeTimer(t, ctx, clk, clk.Now().Add(window))
	clk.Advance(window / 2)
	join := s.join(t, choreographyMembershipErrorsLate, choreographyMembershipErrorsLateAuthority,
		"observer-late-first-join", start.OID, s.late)
	receipt, err := broker.AdmitNode(t.Context(), join)
	require.NoError(t, err)
	require.True(t, receipt.Accepted)
	awaitSilentNodeTimer(t, ctx, clk, clk.Now().Add(window))
	clk.Advance(window - time.Nanosecond)
	old, err := broker.AdmitNode(t.Context(), join)
	require.NoError(t, err)
	require.Equal(t, receipt, old)
	require.Equal(t, receipt.Cursor.OID, s.ledgerTip(t))
	clk.Advance(time.Nanosecond)
	select {
	case answer := <-finished:
		finished <- answer
		require.ErrorContains(t, answer.err, "expired without an admitted eligible worker")
		require.NotNil(t, answer.outcome.NoClaim)
		require.True(t, answer.outcome.NoClaim.SignedTerminal)
	case <-ctx.Done():
		t.Fatal("silent peer did not expire after the rearmed admission timer")
	}
	page, err := s.persist.ReadEvents(t.Context(), receipt.Cursor, 2)
	require.NoError(t, err)
	require.Len(t, page.Events, 1)
	require.Equal(t, ChoreographyNoClaimExpired, page.Events[0].Kind)
}

type silentNodeObserverOutcome struct {
	outcome release.StageOutcome
	err     error
}

type silentNodeObserverClock struct {
	*clock.Mock
	timer chan time.Time
}

func (c *silentNodeObserverClock) NewTimer(delay time.Duration) clock.Timerx {
	timer := c.Mock.NewTimer(delay)
	select {
	case c.timer <- c.Now().Add(delay):
	default:
	}
	return timer
}

func awaitSilentNodeTimer(t *testing.T, ctx context.Context, clk *silentNodeObserverClock, target time.Time) {
	t.Helper()
	for {
		select {
		case deadline := <-clk.timer:
			if deadline.Equal(target) {
				return
			}
		case <-ctx.Done():
			t.Fatalf("no admission-liveness timer was armed for %s", target)
		}
	}
}

func silentNodeFixtureClock(t *testing.T, persist *GitChoreographyPersist) (*clock.Mock, time.Duration) {
	t.Helper()
	deadline, err := time.Parse(choreographyAdmissionTimeFormat, persist.admissionDeadlineUTC)
	require.NoError(t, err)
	return clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: deadline}}),
		time.Duration(persist.opts.JoinPolicy.AdmissionDurationSeconds) * time.Second
}

func recoverSilentNodeFixture(t *testing.T, persist *GitChoreographyPersist, clk clock.Schedulerx) *FirstNodeBroker {
	t.Helper()
	_, roster, err := ReadChoreographyLedgerRoot(t.Context(), persist.opts.Mailbox,
		persist.opts.Binding, persist.opts.BootstrapOID)
	require.NoError(t, err)
	opts := choreographyFixtureBrokerOptions(persist)
	opts.Clock, opts.Members = clk, roster.Nodes
	opts.OutcomePolicy = preparedBrokerPolicy{}
	opts.NodeCapacity = make(map[string]int, len(roster.Nodes))
	for _, node := range roster.Nodes {
		opts.NodeCapacity[node.Name] = node.Capacity
		if node.First {
			opts.FirstNode = node.Name
		}
	}
	broker, err := RecoverFirstNodeBroker(t.Context(), opts)
	require.NoError(t, err)
	return broker
}
