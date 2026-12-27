// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	listingRhythmPeerTaskCount  = 64
	listingRhythmTestEventCount = 20
	listingRhythmEventSpacing   = 50 * time.Millisecond
	listingRhythmSettle         = 1500 * time.Millisecond
	listingRhythmBlockingTask   = "never-claimed"
	listingRhythmAwaitedTask    = "ui"
	listingRhythmOtherNode      = "build-a"
	listingRhythmHandoffSpacing = 100 * time.Millisecond
)

// countingMailbox counts the listings a node makes; everything else is the
// fake's.
type countingMailbox struct {
	mailboxx
	listings atomic.Int64
}

func (m *countingMailbox) Observe(ctx context.Context, pattern string, isWanted func(string) bool) ([]gitx.RemoteHead, error) {
	m.listings.Add(1)
	return m.mailboxx.Observe(ctx, pattern, isWanted)
}

// listingRhythmRig is a node that awaits a task of one run whose first node
// holds its event requests, and a feed the test appends other nodes' claims
// to: every event wakes the node and none of them offers it work.
type listingRhythmRig struct {
	rig     *heldEventRig
	worker  *Worker
	run     *workerCompiledRun
	mailbox *countingMailbox
	claimed int
}

func newListingRhythmRig(tb testing.TB) *listingRhythmRig {
	tb.Helper()
	rig := newHeldEventRig(tb, true)
	predecessors := []string{listingRhythmBlockingTask}
	tasks := []ChoreographyTaskSpec{{Task: listingRhythmBlockingTask, EligibleNodes: []string{listingRhythmOtherNode}}}
	for i := range listingRhythmPeerTaskCount {
		name := fmt.Sprintf("peer-%d", i)
		tasks = append(tasks, ChoreographyTaskSpec{Task: name, EligibleNodes: []string{listingRhythmOtherNode}})
		predecessors = append(predecessors, name)
	}
	tasks = append(tasks, ChoreographyTaskSpec{Task: listingRhythmAwaitedTask,
		EligibleNodes: []string{heldEventTestNode}, Predecessors: predecessors})
	frontier, err := NewChoreographyFrontier(ChoreographyFrontierOptions{Binding: rig.client.binding,
		Node: heldEventTestNode, Tasks: tasks})
	require.NoError(tb, err)
	run := &workerCompiledRun{binding: rig.client.binding, frontier: frontier, membershipEpoch: "epoch",
		isFeedReachable: true, channel: &workerReturnChannel{binding: rig.client.binding, client: rig.client}}
	worker, fake := newWorkerFixture(tb, "", ChainTip{}, nil)
	fake.heads = nil
	mailbox := &countingMailbox{mailboxx: fake}
	worker.Node = heldEventTestNode
	worker.Mailbox = mailbox
	worker.slots = make(chan struct{}, 1)
	worker.compiledRuns = map[string]*workerCompiledRun{run.binding.Run: run}
	return &listingRhythmRig{rig: rig, worker: worker, run: run, mailbox: mailbox}
}

// appendPeerClaim signs the next peer task's claim into the feed.
func (r *listingRhythmRig) appendPeerClaim() {
	f := r.rig.feed
	f.mu.Lock()
	sequence := uint64(len(f.events) + 1)
	f.events = append(f.events, ChoreographyEvent{Sequence: sequence, Kind: ChoreographyClaimAccepted,
		Task: fmt.Sprintf("peer-%d", r.claimed), Attempt: 1, Node: listingRhythmOtherNode,
		TaskOID: fmt.Sprintf("claim-%d", sequence), LedgerOID: fmt.Sprintf("ledger-%d", sequence)})
	close(f.appended)
	f.appended = make(chan struct{})
	f.mu.Unlock()
	r.claimed++
}

// TestHeldEventWakesReadTheFeedWithoutListingTheMailbox: a node awaiting
// work whose first node holds its event requests applies every signed event
// as it lands, and lists its mailbox only on the timer's rhythm, not once per
// event.
func TestHeldEventWakesReadTheFeedWithoutListingTheMailbox(t *testing.T) {
	r := newListingRhythmRig(t)
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan string, 1)
	go func() { stopped <- r.worker.poll(ctx) }()
	time.Sleep(workerStartupPollWindow)
	before := r.mailbox.listings.Load()
	started := time.Now()
	for range listingRhythmTestEventCount {
		r.appendPeerClaim()
		time.Sleep(listingRhythmEventSpacing)
	}
	time.Sleep(listingRhythmSettle)
	elapsed := time.Since(started)
	listings := r.mailbox.listings.Load() - before
	cancel()
	require.Equal(t, StopSignal, <-stopped)

	assert.Equal(t, uint64(listingRhythmTestEventCount), r.run.frontier.Cursor().Sequence,
		"every signed event was applied")
	// The timer alone lists at most once per shortest interval; a wake per
	// event would add one listing for each of the events.
	timerBound := int64(elapsed/minimumPollInterval) + 1
	assert.LessOrEqual(t, listings, timerBound, "listings over %s", elapsed)
	assert.Less(t, listings, int64(listingRhythmTestEventCount), "not one listing per event")
}

// TestAnAssignmentOfferedToThisNodeIsListedAtOnce: the one signed event that
// names a mailbox branch of this node asks for a listing before the node
// waits again.
func TestAnAssignmentOfferedToThisNodeIsListedAtOnce(t *testing.T) {
	r := newListingRhythmRig(t)
	r.run.frontier.tasks["peer-1"].spec.EligibleNodes = []string{heldEventTestNode}
	other := ChoreographyEventPage{Cursor: ChoreographyEventCursor{OID: "ledger-1", Sequence: 1},
		Head: ChoreographyEventCursor{OID: "ledger-1", Sequence: 1},
		Events: []ChoreographyEvent{{Sequence: 1, Kind: ChoreographyClaimAccepted, Task: "peer-0",
			Attempt: 1, Node: listingRhythmOtherNode, TaskOID: "claim-1", LedgerOID: "ledger-1"}}}
	_, err := r.worker.applyCompiledEventPage(r.run, other)
	require.NoError(t, err)
	assert.False(t, r.worker.isListingDue.Load(), "another node's claim needs no listing")

	offered := ChoreographyEventPage{Cursor: ChoreographyEventCursor{OID: "ledger-2", Sequence: 2},
		Head: ChoreographyEventCursor{OID: "ledger-2", Sequence: 2},
		Events: []ChoreographyEvent{{Sequence: 2, Kind: ChoreographyAssignmentOffered, Task: "peer-1",
			Attempt: 1, Node: heldEventTestNode, TaskOID: "offer-2", LedgerOID: "ledger-2"}}}
	_, err = r.worker.applyCompiledEventPage(r.run, offered)
	require.NoError(t, err)
	assert.True(t, r.worker.isListingDue.Load(), "an assignment offered to this node is listed")
}

// BenchmarkNodeListingsPerHandoff counts the mailbox listings a node awaiting
// work makes per signed event of its run, events 100 ms apart as the
// hand-offs of a busy run land.
func BenchmarkNodeListingsPerHandoff(b *testing.B) {
	if b.N > listingRhythmPeerTaskCount {
		b.N = listingRhythmPeerTaskCount
	}
	r := newListingRhythmRig(b)
	ctx, cancel := context.WithCancel(b.Context())
	stopped := make(chan string, 1)
	go func() { stopped <- r.worker.poll(ctx) }()
	time.Sleep(workerStartupPollWindow)
	before := r.mailbox.listings.Load()
	b.ResetTimer()
	for range b.N {
		r.appendPeerClaim()
		time.Sleep(listingRhythmHandoffSpacing)
	}
	b.StopTimer()
	listings := r.mailbox.listings.Load() - before
	cancel()
	<-stopped
	if r.run.frontier.Cursor().Sequence != uint64(b.N) {
		b.Fatalf("the node applied %d of %d events", r.run.frontier.Cursor().Sequence, b.N)
	}
	b.ReportMetric(float64(listings)/float64(b.N), "ls-remote/op")
}
