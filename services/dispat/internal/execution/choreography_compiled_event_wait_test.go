// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const compiledEventWaitTestWakes = 50

// TestCompiledTaskEventWaitSurvivesWakes: an eligibility wake rereads the
// observer's state but does not restart its ledger read, so a sweep that
// observes every package costs one read per observer, not one per observer
// per capacity release.
func TestCompiledTaskEventWaitSurvivesWakes(t *testing.T) {
	var reads atomic.Int32
	deliver := make(chan ChoreographyEvent)
	wait := newCompiledTaskEventWait(func(ctx context.Context,
		after ChoreographyEventCursor) (ChoreographyEvent, ChoreographyEventCursor, error) {
		reads.Add(1)
		select {
		case event := <-deliver:
			return event, ChoreographyEventCursor{OID: "next", Sequence: after.Sequence + 1}, nil
		case <-ctx.Done():
			return ChoreographyEvent{}, ChoreographyEventCursor{}, ctx.Err()
		}
	})
	defer wait.stop()
	parent := context.Background()
	cursor := ChoreographyEventCursor{OID: "head", Sequence: 1}
	for range compiledEventWaitTestWakes {
		wake := make(chan struct{})
		close(wake)
		_, woke := wait.await(compiledTaskEventAwait{Parent: parent, Cursor: cursor, Wake: wake})
		require.True(t, woke)
	}
	go func() { deliver <- ChoreographyEvent{Kind: ChoreographyClaimAccepted, Task: "p1:run"} }()
	got, woke := wait.await(compiledTaskEventAwait{Parent: parent, Cursor: cursor, Wake: make(chan struct{})})

	require.False(t, woke)
	require.NoError(t, got.err)
	assert.Equal(t, ChoreographyClaimAccepted, got.event.Kind)
	assert.Equal(t, uint64(2), got.cursor.Sequence)
	assert.Equal(t, int32(1), reads.Load(), "wakes must not restart the read")
}

// TestCompiledTaskEventWaitRestartsOnANewRequest: a new cursor or deadline
// is a different wait, and a passed deadline reports a timeout as the
// observer's expiry logic expects.
func TestCompiledTaskEventWaitRestartsOnANewRequest(t *testing.T) {
	var reads atomic.Int32
	wait := newCompiledTaskEventWait(func(ctx context.Context,
		after ChoreographyEventCursor) (ChoreographyEvent, ChoreographyEventCursor, error) {
		reads.Add(1)
		<-ctx.Done()
		return ChoreographyEvent{}, ChoreographyEventCursor{}, ctx.Err()
	})
	defer wait.stop()
	parent := context.Background()
	wake := make(chan struct{})
	close(wake)
	_, woke := wait.await(compiledTaskEventAwait{Parent: parent,
		Cursor: ChoreographyEventCursor{OID: "a", Sequence: 1}, Wake: wake})
	require.True(t, woke)

	got, woke := wait.await(compiledTaskEventAwait{Parent: parent, Deadline: time.Now(),
		Cursor: ChoreographyEventCursor{OID: "a", Sequence: 1}, Wake: make(chan struct{})})

	require.False(t, woke)
	assert.ErrorIs(t, got.err, context.DeadlineExceeded)
	assert.True(t, got.timedOut)
	assert.Equal(t, int32(2), reads.Load())
	assert.True(t, isCompiledTaskWaitExpired(parent, time.Now().Add(-time.Second)))
	assert.False(t, isCompiledTaskWaitExpired(parent, time.Time{}))
}

// BenchmarkObserverLedgerReadsPerWake counts the ledger reads (one ls-remote
// each) a sweep observer starts per eligibility wake while it waits for its
// task's next event. Before the read was kept across wakes every wake
// restarted it, one read per wake.
func BenchmarkObserverLedgerReadsPerWake(b *testing.B) {
	var reads atomic.Int32
	wait := newCompiledTaskEventWait(func(ctx context.Context,
		after ChoreographyEventCursor) (ChoreographyEvent, ChoreographyEventCursor, error) {
		reads.Add(1)
		<-ctx.Done()
		return ChoreographyEvent{}, ChoreographyEventCursor{}, ctx.Err()
	})
	defer wait.stop()
	cursor := ChoreographyEventCursor{OID: "head", Sequence: 1}
	woken := make(chan struct{})
	close(woken)
	b.ResetTimer()
	for range b.N {
		if _, woke := wait.await(compiledTaskEventAwait{Parent: context.Background(), Cursor: cursor, Wake: woken}); !woke {
			b.Fatal("the wake did not end the wait")
		}
	}
	b.ReportMetric(float64(reads.Load())/float64(b.N), "ledger-reads/wake")
}
