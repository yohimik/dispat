// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	heldEventTestRootOID        = "ledger-root"
	heldEventTestNode           = "build-b"
	heldEventTestShortWait      = 100 * time.Millisecond
	heldEventTestAppendDelay    = 50 * time.Millisecond
	heldEventTestMaxDocument    = 1 << 20
	heldEventTestAnswerDeadline = 5 * time.Second
)

// heldEventFeed is a first node's feed in memory: signed pages come from it
// in order, and an append wakes held requests exactly as the persistence does.
type heldEventFeed struct {
	ChoreographyReturnBrokerx
	mu       sync.Mutex
	events   []ChoreographyEvent
	appended chan struct{}
	reads    int
}

func newHeldEventFeed() *heldEventFeed { return &heldEventFeed{appended: make(chan struct{})} }

func (f *heldEventFeed) EventAppended() <-chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.appended
}

func (f *heldEventFeed) append(task string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	sequence := uint64(len(f.events) + 1)
	f.events = append(f.events, ChoreographyEvent{Sequence: sequence, Kind: ChoreographyTerminal,
		Task: task, Attempt: 1, Node: heldEventTestNode, TaskOID: fmt.Sprintf("task-%d", sequence),
		LedgerOID: fmt.Sprintf("ledger-%d", sequence)})
	close(f.appended)
	f.appended = make(chan struct{})
}

func (f *heldEventFeed) oid(sequence uint64) string {
	if sequence == 0 {
		return heldEventTestRootOID
	}
	return f.events[sequence-1].LedgerOID
}

func (f *heldEventFeed) ReadEvents(_ context.Context, cursor ChoreographyEventCursor,
	maxEvents int) (ChoreographyEventPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	end := min(int(cursor.Sequence)+maxEvents, len(f.events))
	events := append([]ChoreographyEvent(nil), f.events[cursor.Sequence:end]...)
	head := uint64(len(f.events))
	return ChoreographyEventPage{Events: events,
		Cursor: ChoreographyEventCursor{OID: f.oid(uint64(end)), Sequence: uint64(end)},
		Head:   ChoreographyEventCursor{OID: f.oid(head), Sequence: head},
		More:   uint64(end) < head}, nil
}

type heldEventRig struct {
	handler  *choreographyReturnHandler
	feed     *heldEventFeed
	client   *ChoreographyReturnClient
	stopping chan struct{}
}

// newHeldEventRig serves the feed over the pinned TLS return channel. With
// isWaitServed false the first node is one that predates held requests: its
// handler answers the path with the 404 every unknown path gets.
func newHeldEventRig(t testing.TB, isWaitServed bool) *heldEventRig {
	t.Helper()
	signer, err := NewSigner(returnTransportTestSecret)
	require.NoError(t, err)
	feed := newHeldEventFeed()
	stopping := make(chan struct{})
	binding := ChoreographyRunBinding{Run: "transport-run", Generation: "transport-generation",
		PlanDigest: "transport-plan", GraphDigest: "transport-graph"}
	handler, err := NewChoreographyReturnHandler(ReturnHandlerOptions{Broker: feed, Signer: signer,
		Binding: binding, MaxClaimBytes: heldEventTestMaxDocument, MaxResultBytes: heldEventTestMaxDocument,
		TempDir: t.TempDir(), Stopping: stopping})
	require.NoError(t, err)
	served := handler
	if !isWaitServed {
		served = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == returnEventsWaitPath {
				http.NotFound(w, r)
				return
			}
			handler.ServeHTTP(w, r)
		})
	}
	server := httptest.NewTLSServer(served)
	t.Cleanup(server.Close)
	return &heldEventRig{handler: handler.(*choreographyReturnHandler), feed: feed, stopping: stopping,
		client: newReturnTransportTestClient(t, server.URL, returnTransportTestPin(server))}
}

func (r *heldEventRig) waitRequest(cursor ChoreographyEventCursor, wait time.Duration) ChoreographyEventWaitRequest {
	return ChoreographyEventWaitRequest{ChoreographyEventRequest: ChoreographyEventRequest{
		ChoreographyRunBinding: r.client.binding, Node: heldEventTestNode, Cursor: cursor,
		MaxEvents: compiledEventPageSize}, WaitMilliseconds: wait.Milliseconds()}
}

// TestHeldEventRequestAnswersOnTheNextEvent: a node waiting at the head of the
// feed is answered as soon as the next signed event is durable, with the page
// a polled request would get, and well before its wait elapses.
func TestHeldEventRequestAnswersOnTheNextEvent(t *testing.T) {
	rig := newHeldEventRig(t, true)
	rig.feed.append("assets")
	cursor := ChoreographyEventCursor{OID: "ledger-1", Sequence: 1}
	go func() {
		time.Sleep(heldEventTestAppendDelay)
		rig.feed.append("ui")
	}()

	started := time.Now()
	page, err := rig.client.WaitEvents(t.Context(), rig.waitRequest(cursor, choreographyEventWaitMaximum))

	require.NoError(t, err)
	assert.Less(t, time.Since(started), choreographyEventWaitMaximum, "the event, not the wait, ended the request")
	require.Len(t, page.Events, 1)
	assert.Equal(t, "ui", page.Events[0].Task)
	assert.Equal(t, ChoreographyEventCursor{OID: "ledger-2", Sequence: 2}, page.Cursor, "the page continues the cursor")
}

// TestHeldEventRequestAnswersAtOnceBehindTheHead: a node whose cursor is
// already behind the head is not held at all.
func TestHeldEventRequestAnswersAtOnceBehindTheHead(t *testing.T) {
	rig := newHeldEventRig(t, true)
	rig.feed.append("assets")

	started := time.Now()
	page, err := rig.client.WaitEvents(t.Context(), rig.waitRequest(ChoreographyEventCursor{}, choreographyEventWaitMaximum))

	require.NoError(t, err)
	assert.Less(t, time.Since(started), choreographyEventWaitMaximum)
	require.Len(t, page.Events, 1)
}

// TestHeldEventRequestIsBoundedAndEndsWithTheListener: with nothing new, a held
// request answers an empty page once its wait elapses, a request asking for
// more than the maximum is refused before it is sent, and a listener that
// begins to stop answers held requests at once instead of holding its
// shutdown.
func TestHeldEventRequestIsBoundedAndEndsWithTheListener(t *testing.T) {
	rig := newHeldEventRig(t, true)
	rig.feed.append("assets")
	cursor := ChoreographyEventCursor{OID: "ledger-1", Sequence: 1}

	started := time.Now()
	page, err := rig.client.WaitEvents(t.Context(), rig.waitRequest(cursor, heldEventTestShortWait))
	require.NoError(t, err)
	assert.GreaterOrEqual(t, time.Since(started), heldEventTestShortWait)
	assert.Empty(t, page.Events)
	assert.Equal(t, cursor, page.Cursor)

	_, err = rig.client.WaitEvents(t.Context(), rig.waitRequest(cursor, choreographyEventWaitMaximum+time.Millisecond))
	require.ErrorContains(t, err, returnEventRequestInvalidError)

	close(rig.stopping)
	started = time.Now()
	_, err = rig.client.WaitEvents(t.Context(), rig.waitRequest(cursor, choreographyEventWaitMaximum))
	require.NoError(t, err)
	assert.Less(t, time.Since(started), choreographyEventWaitMaximum, "a stopping listener holds nothing")
}

// TestHeldEventRequestFallsBackToPollingAnOlderFirstNode: a first node that
// predates held requests answers 404. The node records that for the run,
// polls the feed instead, keeps its shortest poll interval while it awaits
// work, and never asks that first node to hold a request again.
func TestHeldEventRequestFallsBackToPollingAnOlderFirstNode(t *testing.T) {
	rig := newHeldEventRig(t, false)
	rig.feed.append("assets")
	cursor := ChoreographyEventCursor{OID: "ledger-1", Sequence: 1}

	_, err := rig.client.WaitEvents(t.Context(), rig.waitRequest(cursor, choreographyEventWaitMaximum))
	require.ErrorIs(t, err, ErrChoreographyEventWaitUnsupported)
	page, err := rig.client.PollEvents(t.Context(), rig.waitRequest(ChoreographyEventCursor{}, choreographyEventWaitMaximum).ChoreographyEventRequest)
	require.NoError(t, err, "the same first node still serves the polled feed")
	require.Len(t, page.Events, 1)

	worker, run := newHeldEventWorker(t, rig)
	worker.reconcileFeedWaits(t.Context())
	wait := worker.feedWaits[run.binding.Run]
	require.NotNil(t, wait, "a node awaiting work asks the first node to hold its request")
	require.Eventually(t, wait.isDone.Load, heldEventTestAnswerDeadline, heldEventTestAppendDelay)

	assert.True(t, run.channel.isEventWaitUnsupported.Load())
	assert.False(t, worker.isFeedWaitAnswering(), "no held request wakes the node")
	worker.reconcileFeedWaits(t.Context())
	assert.Empty(t, worker.feedWaits, "the older first node is not asked again")
	interval := newWorkerPollRhythm(time.Time{}).resolveInterval(workerPollObservation{now: time.Now(),
		current: minimumPollInterval, isAwaitingWork: worker.isAwaitingWork() && !worker.isFeedWaitAnswering()})
	assert.Equal(t, minimumPollInterval, interval, "the node polls at the shortest interval instead")
}

// TestHeldEventRequestWakesTheNodeAndLetsItsPollBackOff: against a first node
// that holds requests, the node backs off its polls while the held request
// is answered, and the next event wakes it to read the feed without listing
// its mailbox.
func TestHeldEventRequestWakesTheNodeAndLetsItsPollBackOff(t *testing.T) {
	rig := newHeldEventRig(t, true)
	rig.feed.append("assets")
	worker, run := newHeldEventWorker(t, rig)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	worker.reconcileFeedWaits(ctx)
	wait := worker.feedWaits[run.binding.Run]
	require.NotNil(t, wait)
	require.Eventually(t, wait.isAnswering.Load, heldEventTestAnswerDeadline, heldEventTestAppendDelay,
		"the first node answered a held request with nothing new")
	assert.True(t, worker.isFeedWaitAnswering(), "the poll rhythm may back off")
	rig.feed.append("ui")

	select {
	case <-worker.feedNotifications():
	case <-time.After(heldEventTestAnswerDeadline):
		t.Fatal("the event did not wake the node")
	}
	select {
	case <-worker.pollNotifications():
		t.Fatal("the event asked for a mailbox listing; the feed alone carries it")
	default:
	}
	require.Eventually(t, wait.isDone.Load, heldEventTestAnswerDeadline, heldEventTestAppendDelay)
	worker.stopFeedWaits()
	assert.Empty(t, worker.feedWaits)
}

func newHeldEventWorker(t *testing.T, rig *heldEventRig) (*Worker, *workerCompiledRun) {
	t.Helper()
	frontier, err := NewChoreographyFrontier(ChoreographyFrontierOptions{Binding: rig.client.binding,
		Node: heldEventTestNode, Tasks: []ChoreographyTaskSpec{
			{Task: "assets", EligibleNodes: []string{"build-a"}},
			{Task: "ui", EligibleNodes: []string{heldEventTestNode}, Predecessors: []string{"assets"}},
		}})
	require.NoError(t, err)
	require.NoError(t, frontier.ApplyEventPage(ChoreographyEventPage{
		Cursor: ChoreographyEventCursor{OID: "ledger-1", Sequence: 1},
		Events: []ChoreographyEvent{{Sequence: 1, Kind: ChoreographyClaimAccepted, Task: "assets",
			Attempt: 1, Node: "build-a", TaskOID: "claim-assets"}}}))
	run := &workerCompiledRun{binding: rig.client.binding, frontier: frontier, membershipEpoch: "epoch",
		isFeedReachable: true, channel: &workerReturnChannel{binding: rig.client.binding, client: rig.client}}
	worker := &Worker{Node: heldEventTestNode, Log: zerolog.Nop(), slots: make(chan struct{}, 1),
		compiledRuns: map[string]*workerCompiledRun{run.binding.Run: run}}
	t.Cleanup(worker.stopFeedWaits)
	return worker, run
}

// heldEventBenchmarkSpacings spread each event across one poll interval, so
// the polled hand-off is measured at every phase of the poll.
const heldEventBenchmarkSpacings = 10

// BenchmarkEventHandoff measures one hand-off over the pinned return channel:
// the time from a signed event becoming durable to the node holding the page
// that carries it, and how many feed reads the first node served for it.
// "poll" is a node polling at the shortest interval, the best case of the
// poll rhythm; "held" is a node whose request the first node holds.
func BenchmarkEventHandoff(b *testing.B) {
	for _, mode := range []string{"poll", "held"} {
		b.Run(mode, func(b *testing.B) {
			rig := newHeldEventRig(b, true)
			rig.feed.append("root")
			cursor := ChoreographyEventCursor{OID: "ledger-1", Sequence: 1}
			var total time.Duration
			readsBefore := rig.feed.readCount()
			b.ResetTimer()
			for i := range b.N {
				delay := minimumPollInterval * time.Duration(i%heldEventBenchmarkSpacings) / heldEventBenchmarkSpacings
				appendedAt := make(chan time.Time, 1)
				go func() {
					time.Sleep(delay)
					appendedAt <- time.Now()
					rig.feed.append("ui")
				}()
				page := awaitBenchmarkEvent(b, rig, mode, cursor)
				total += time.Since(<-appendedAt)
				cursor = page.Cursor
			}
			b.ReportMetric(float64(rig.feed.readCount()-readsBefore)/float64(b.N), "feed-reads/op")
			b.ReportMetric(float64(total.Microseconds())/float64(b.N)/1000, "handoff-ms/op")
		})
	}
}

func awaitBenchmarkEvent(b *testing.B, rig *heldEventRig, mode string, cursor ChoreographyEventCursor) ChoreographyEventPage {
	b.Helper()
	for {
		var page ChoreographyEventPage
		var err error
		if mode == "held" {
			page, err = rig.client.WaitEvents(context.Background(), rig.waitRequest(cursor, choreographyEventWaitMaximum))
		} else {
			page, err = rig.client.PollEvents(context.Background(), rig.waitRequest(cursor, choreographyEventWaitMaximum).ChoreographyEventRequest)
		}
		if err != nil {
			b.Fatal(err)
		}
		if len(page.Events) > 0 {
			return page
		}
		if mode == "poll" {
			time.Sleep(minimumPollInterval)
		}
	}
}

func (f *heldEventFeed) readCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reads
}
