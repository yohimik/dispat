// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	// finalityTestSignedAfter is when the fake first node signs the task's
	// terminal, after the node began to wait for it.
	finalityTestSignedAfter = 50 * time.Millisecond
	// finalityTestNoticeBound is well below the read interval the wait slept
	// before it held requests, so a node that still polls cannot meet it.
	finalityTestNoticeBound = 150 * time.Millisecond
	// finalityTestPacingWindow bounds the pacing test: a node that asked
	// again at once would make thousands of requests in it.
	finalityTestPacingWindow  = 600 * time.Millisecond
	finalityTestMaxPacedReads = int64(4)
	// finalityTestFailBound ends a wait that would otherwise never see the
	// decision, so a regression fails instead of hanging the package.
	finalityTestFailBound = 2 * time.Second
)

func awaitBoundedSlotFinality(t *testing.T, fixture *compiledRefreshFixture, request workerFinalityWaitRequest) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), finalityTestFailBound)
	defer cancel()
	return fixture.worker.awaitNodeSlotDecisionUntil(ctx, request)
}

func newHeldFinalityFixture(t *testing.T) (*compiledRefreshFixture, *heldFinalityReturn, *claimedTask,
	ChoreographyEvent, ChoreographyReceipt) {
	t.Helper()
	fixture := newCompiledRefreshFixture(t)
	task, event := newFinalityWakeTask(t, fixture, "api:build")
	receipt := ChoreographyReceipt{Accepted: true, OID: event.ResultReceiptOID, Cursor: fixture.run.frontier.Cursor()}
	held := &heldFinalityReturn{fakeWorkerReturn: fixture.client}
	fixture.run.channel.client = held
	return fixture, held, task, event, receipt
}

func TestWorkerSlotFinalityHeldReadReleasesWhenTheTerminalIsSigned(t *testing.T) {
	fixture, held, task, event, receipt := newHeldFinalityFixture(t)
	page := fixture.page(event)
	polls := atomic.Int64{}
	fixture.client.poll = func(request ChoreographyEventRequest) (ChoreographyEventPage, error) {
		polls.Add(1)
		return ChoreographyEventPage{Cursor: request.Cursor, Head: request.Cursor}, nil
	}
	signed := time.Now().Add(finalityTestSignedAfter)
	held.wait = func(ctx context.Context, request ChoreographyEventWaitRequest) (ChoreographyEventPage, error) {
		require.Equal(t, workerFinalityHeldWait.Milliseconds(), request.WaitMilliseconds)
		require.Equal(t, receipt.Cursor, request.Cursor)
		select {
		case <-time.After(time.Until(signed)):
			return page, nil
		case <-ctx.Done():
			return ChoreographyEventPage{}, ctx.Err()
		}
	}
	started := time.Now()
	require.NoError(t, awaitBoundedSlotFinality(t, fixture, workerFinalityWaitRequest{
		Task: task, Channel: fixture.run.channel, Receipt: receipt}))
	noticed := time.Since(signed)
	require.Less(t, time.Since(started), finalityTestNoticeBound,
		"the slot was released %s after its terminal was signed", noticed)
	require.Equal(t, int64(1), held.waits.Load(), "one held request carries the terminal")
	require.Zero(t, polls.Load(), "a node holding the request does not also poll")
	fixture.requireNoHeldSlots(t)
}

func TestWorkerSlotFinalityHoldsAgainAfterOtherNodesEvents(t *testing.T) {
	fixture, held, task, event, receipt := newHeldFinalityFixture(t)
	other := fixture.fenceEvent()
	other.Node = "another-node"
	first := fixture.page(other)
	held.wait = func(_ context.Context, request ChoreographyEventWaitRequest) (ChoreographyEventPage, error) {
		if request.Cursor == receipt.Cursor {
			return first, nil
		}
		require.Equal(t, first.Cursor, request.Cursor, "the second hold starts after the first page")
		mine := event
		mine.Sequence, mine.LedgerOID = first.Cursor.Sequence+1, "ledger-after"
		cursor := ChoreographyEventCursor{OID: "ledger-after", Sequence: mine.Sequence}
		return ChoreographyEventPage{Cursor: cursor, Head: cursor, Events: []ChoreographyEvent{mine}}, nil
	}
	started := time.Now()
	require.NoError(t, awaitBoundedSlotFinality(t, fixture, workerFinalityWaitRequest{
		Task: task, Channel: fixture.run.channel, Receipt: receipt}))
	require.Less(t, time.Since(started), finalityTestNoticeBound, "a page of other events is followed at once")
	require.Equal(t, int64(2), held.waits.Load())
	fixture.requireNoHeldSlots(t)
}

func TestWorkerSlotFinalityPollsAFirstNodeWithoutHeldRequests(t *testing.T) {
	fixture, held, task, event, receipt := newHeldFinalityFixture(t)
	held.wait = func(context.Context, ChoreographyEventWaitRequest) (ChoreographyEventPage, error) {
		return ChoreographyEventPage{}, ErrChoreographyEventWaitUnsupported
	}
	polls := atomic.Int64{}
	fixture.client.poll = func(ChoreographyEventRequest) (ChoreographyEventPage, error) {
		polls.Add(1)
		return fixture.page(event), nil
	}
	require.NoError(t, awaitBoundedSlotFinality(t, fixture, workerFinalityWaitRequest{
		Task: task, Channel: fixture.run.channel, Receipt: receipt}))
	require.Equal(t, int64(1), held.waits.Load())
	require.Equal(t, int64(1), polls.Load(), "the refused hold is followed by one poll in the same read")
	require.True(t, fixture.run.channel.isEventWaitUnsupported.Load(), "the run is polled from now on")
	fixture.requireNoHeldSlots(t)

	second, event2 := newFinalityWakeTask(t, fixture, "cli:build")
	fixture.client.poll = func(ChoreographyEventRequest) (ChoreographyEventPage, error) {
		return fixture.page(event2), nil
	}
	require.NoError(t, awaitBoundedSlotFinality(t, fixture, workerFinalityWaitRequest{
		Task: second, Channel: fixture.run.channel, Receipt: ChoreographyReceipt{Accepted: true,
			OID: event2.ResultReceiptOID, Cursor: fixture.run.frontier.Cursor()}}))
	require.Equal(t, int64(1), held.waits.Load(), "an older first node is asked to hold once per run")
}

func TestWorkerSlotFinalityPacesAFirstNodeThatAnswersHeldRequestsAtOnce(t *testing.T) {
	fixture, held, task, _, receipt := newHeldFinalityFixture(t)
	held.wait = func(_ context.Context, request ChoreographyEventWaitRequest) (ChoreographyEventPage, error) {
		return ChoreographyEventPage{Cursor: request.Cursor, Head: request.Cursor}, nil
	}
	ctx, cancel := context.WithTimeout(t.Context(), finalityTestPacingWindow)
	defer cancel()
	err := fixture.worker.awaitNodeSlotDecisionUntil(ctx, workerFinalityWaitRequest{
		Task: task, Channel: fixture.run.channel, Receipt: receipt})
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.LessOrEqual(t, held.waits.Load(), finalityTestMaxPacedReads,
		"empty answers are paced at the poll interval")
	held2, err := fixture.worker.NodeSlots.Held(t.Context())
	require.NoError(t, err)
	require.Equal(t, []NodeSlotLease{task.slotLease}, held2, "no decision, no release")
}

func TestWorkerSlotFinalityHeldReadEndsWithItsContext(t *testing.T) {
	fixture, held, task, _, receipt := newHeldFinalityFixture(t)
	entered := make(chan struct{})
	held.wait = func(ctx context.Context, _ ChoreographyEventWaitRequest) (ChoreographyEventPage, error) {
		close(entered)
		<-ctx.Done()
		return ChoreographyEventPage{}, ctx.Err()
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- fixture.worker.awaitNodeSlotDecisionUntil(ctx, workerFinalityWaitRequest{
			Task: task, Channel: fixture.run.channel, Receipt: receipt})
	}()
	select {
	case <-entered:
	case <-time.After(finalityTestFailBound):
		cancel()
		t.Fatal("the wait did not hold a request")
	}
	cancel()
	select {
	case err := <-done:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(finalityTestNoticeBound):
		t.Fatal("the held read outlived the wait's context")
	}
	slots, err := fixture.worker.NodeSlots.Held(t.Context())
	require.NoError(t, err)
	require.Equal(t, []NodeSlotLease{task.slotLease}, slots)
}

func TestWorkerSlotFinalityProbeNeverHolds(t *testing.T) {
	fixture, held, task, event, receipt := newHeldFinalityFixture(t)
	held.wait = func(context.Context, ChoreographyEventWaitRequest) (ChoreographyEventPage, error) {
		t.Fatal("a probe read must not be held")
		return ChoreographyEventPage{}, nil
	}
	fixture.client.poll = func(ChoreographyEventRequest) (ChoreographyEventPage, error) {
		return fixture.page(event), nil
	}
	require.NoError(t, awaitBoundedSlotFinality(t, fixture, workerFinalityWaitRequest{
		Task: task, Channel: fixture.run.channel, Receipt: receipt, ProbeOnly: workerReturnFinalityProbeOnly}))
	fixture.requireNoHeldSlots(t)
}

func TestResolveFinalityPause(t *testing.T) {
	started := time.Date(2026, time.December, 16, 10, 0, 0, 0, time.UTC)
	events := ChoreographyEventPage{Events: []ChoreographyEvent{{Kind: ChoreographyClaimAccepted}}}
	for _, check := range []struct {
		name string
		read workerFinalityRead
		at   time.Duration
		want time.Duration
	}{
		{"polled empty", workerFinalityRead{startedAt: started}, 10 * time.Millisecond, workerFinalityReadInterval},
		{"polled with events", workerFinalityRead{startedAt: started, page: events}, 0, workerFinalityReadInterval},
		{"held with events", workerFinalityRead{startedAt: started, page: events, isHeld: true}, 0, workerFinalityNoPause},
		{"held, answered at once", workerFinalityRead{startedAt: started, isHeld: true}, 10 * time.Millisecond,
			workerFinalityReadInterval - 10*time.Millisecond},
		{"held for the whole wait", workerFinalityRead{startedAt: started, isHeld: true}, workerFinalityHeldWait,
			workerFinalityNoPause},
	} {
		t.Run(check.name, func(t *testing.T) {
			require.Equal(t, check.want, resolveFinalityPause(check.read, started.Add(check.at)))
		})
	}
}
