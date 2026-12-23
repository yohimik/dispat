// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// stampedMailbox is a local mailbox: its stamp moves when a test writes a
// branch, and taking it costs no poll. A mailbox that is not stamped answers
// false, as a remote one does. Its polls are counted under a mutex, because
// the test reads them while the node's poll goroutine runs.
type stampedMailbox struct {
	*fakeMailbox
	isUnstamped bool
	// isMoving makes every stamp differ, as a mailbox other runs keep
	// writing does.
	isMoving bool
	stamp    atomic.Uint64
	stamps   atomic.Int64
	mu       sync.Mutex
}

func (m *stampedMailbox) ResolveChangeStamp(context.Context) (gitx.RefChangeStamp, gitx.RefChangeStampReason, bool) {
	m.stamps.Add(1)
	if m.isMoving {
		m.stamp.Add(1)
	}
	if m.isUnstamped {
		return 0, gitx.RefChangeStampTransportReason, false
	}
	return gitx.RefChangeStamp(m.stamp.Load()), gitx.RefChangeStampReason{}, true
}

func (m *stampedMailbox) Observe(ctx context.Context, pattern string, isWanted func(string) bool) ([]gitx.RemoteHead, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.fakeMailbox.Observe(ctx, pattern, isWanted)
}

func (m *stampedMailbox) countPolls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.fakeMailbox.polls
}

// TestIdleNodeSeesALocalMailboxChangeWithinOneCheckPeriod: a node backed off
// to its idle rhythm polls a local mailbox within one change-check period of
// a branch moving, and an unchanged mailbox costs it stat passes and no poll.
func TestIdleNodeSeesALocalMailboxChangeWithinOneCheckPeriod(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		worker, fake := newWorkerFixture(t, "", ChainTip{}, nil)
		fake.heads = nil
		mailbox := &stampedMailbox{fakeMailbox: fake}
		worker.Mailbox = mailbox
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		stopped := make(chan string, 1)
		go func() { stopped <- worker.poll(ctx) }()
		// Past the startup window and two idle doublings, the poll period is
		// a second and the change checks come every 100 ms.
		time.Sleep(workerStartupPollWindow + 2*time.Second)
		synctest.Wait()
		idlePolls := mailbox.countPolls()
		time.Sleep(workerMaximumChangeCheckInterval)
		synctest.Wait()
		require.Equal(t, idlePolls, mailbox.countPolls(), "an unchanged mailbox is not polled between periods")
		require.Positive(t, mailbox.stamps.Load(), "the waits were checked")

		mailbox.stamp.Add(1)
		time.Sleep(workerMaximumChangeCheckInterval)
		synctest.Wait()
		changedPolls := mailbox.countPolls()
		require.Greater(t, changedPolls, idlePolls, "the change was polled within one check period")
		time.Sleep(workerMaximumChangeCheckInterval)
		synctest.Wait()
		require.Equal(t, changedPolls, mailbox.countPolls(), "one change is one poll, not a loop")
		cancel()
		require.Equal(t, StopSignal, <-stopped)
	})
}

// TestNodeWithoutAStampedMailboxKeepsItsRhythm: a mailbox that cannot be
// stamped, a remote one, is polled on the rhythm alone, as before.
func TestNodeWithoutAStampedMailboxKeepsItsRhythm(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		worker, fake := newWorkerFixture(t, "", ChainTip{}, nil)
		fake.heads = nil
		mailbox := &stampedMailbox{fakeMailbox: fake, isUnstamped: true}
		worker.Mailbox = mailbox
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		stopped := make(chan string, 1)
		go func() { stopped <- worker.poll(ctx) }()
		synctest.Wait()
		firstPolls := mailbox.countPolls()
		require.Positive(t, firstPolls)
		time.Sleep(workerEagerPollInterval - time.Millisecond)
		synctest.Wait()
		require.Equal(t, firstPolls, mailbox.countPolls(), "no poll before the eager period ends")
		time.Sleep(time.Millisecond)
		synctest.Wait()
		require.Greater(t, mailbox.countPolls(), firstPolls)
		cancel()
		require.Equal(t, StopSignal, <-stopped)
	})
}

// TestNodeInsideARunIgnoresMailboxChanges: a node that holds a run learns of
// its work from the run's feed, so the run's own branch traffic does not wake
// its poll.
func TestNodeInsideARunIgnoresMailboxChanges(t *testing.T) {
	worker, _ := newWorkerFixture(t, "", ChainTip{}, nil)
	now := time.Now()
	require.True(t, worker.isAwaitingDiscovery(now), "a node with no run waits to discover one")
	worker.compiledRuns = map[string]*workerCompiledRun{"run-1": {}}
	require.False(t, worker.isAwaitingDiscovery(now), "a node inside a run reads its feed")
	worker.rememberProbedRun("run-2", now)
	require.True(t, worker.isAwaitingDiscovery(now), "a probed run's notice is still awaited")
}

func TestChangeCheckIntervalStaysWithinItsBounds(t *testing.T) {
	require.Equal(t, workerMinimumChangeCheckInterval, resolveChangeCheckInterval(workerEagerPollInterval/2))
	require.Equal(t, workerEagerPollInterval/workerChangeChecksPerPoll, resolveChangeCheckInterval(workerEagerPollInterval))
	require.Equal(t, minimumPollInterval/workerChangeChecksPerPoll, resolveChangeCheckInterval(minimumPollInterval))
	require.Equal(t, workerMaximumChangeCheckInterval, resolveChangeCheckInterval(maximumPollInterval))
}

// countIdlePolls runs an idle node on mailbox for a while past its startup
// and answers how many polls it made in a later window of the same length.
func countIdlePolls(t *testing.T, mailbox *stampedMailbox) int {
	t.Helper()
	worker, _ := newWorkerFixture(t, "", ChainTip{}, nil)
	worker.Mailbox = mailbox
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stopped := make(chan string, 1)
	go func() { stopped <- worker.poll(ctx) }()
	const settleWindow, countedWindow = time.Minute, time.Minute
	time.Sleep(settleWindow)
	synctest.Wait()
	before := mailbox.countPolls()
	time.Sleep(countedWindow)
	synctest.Wait()
	polls := mailbox.countPolls() - before
	cancel()
	require.Equal(t, StopSignal, <-stopped)
	return polls
}

// TestBusyLocalMailboxConvergesToThePollRhythm: a mailbox that other runs
// keep moving, with nothing for this node, costs it no more polls than its
// poll rhythm once the futile wakes have backed the checks off.
func TestBusyLocalMailboxConvergesToThePollRhythm(t *testing.T) {
	var rhythmPolls, busyPolls int
	synctest.Test(t, func(t *testing.T) {
		fake := &fakeMailbox{tips: map[string]ChainTip{}, documents: map[string][]byte{},
			rejection: map[string]RejectReason{}, unreadable: map[string]error{}}
		rhythmPolls = countIdlePolls(t, &stampedMailbox{fakeMailbox: fake, isUnstamped: true})
	})
	synctest.Test(t, func(t *testing.T) {
		fake := &fakeMailbox{tips: map[string]ChainTip{}, documents: map[string][]byte{},
			rejection: map[string]RejectReason{}, unreadable: map[string]error{}}
		busyPolls = countIdlePolls(t, &stampedMailbox{fakeMailbox: fake, isMoving: true})
	})
	require.Positive(t, rhythmPolls)
	require.Equal(t, rhythmPolls, busyPolls, "the busy mailbox is polled on the rhythm alone")
}

// TestChangeWatchBacksOffFutileWakesAndResetsOnProgress: past the free
// ones, each futile wake doubles the check period until it reaches the poll period; a change seen
// at a backed-off period still wakes the poll, and progress or a shorter poll
// period resets the period.
func TestChangeWatchBacksOffFutileWakesAndResetsOnProgress(t *testing.T) {
	fake := &fakeMailbox{}
	mailbox := &stampedMailbox{fakeMailbox: fake}
	watch := newWorkerChangeWatch(mailbox, zerolog.Nop())
	defer watch.stop()
	watch.capture(t.Context())
	require.NotNil(t, watch.arm(maximumPollInterval))
	require.Equal(t, workerMaximumChangeCheckInterval, watch.interval)

	for range workerFreeFutileChangeWakes {
		mailbox.stamp.Add(1)
		require.True(t, watch.isChanged(t.Context()))
		watch.settle(false)
	}
	watch.capture(t.Context())
	require.NotNil(t, watch.arm(maximumPollInterval))
	require.Equal(t, workerMaximumChangeCheckInterval, watch.interval, "the first futile wakes are free")
	mailbox.stamp.Add(1)
	require.True(t, watch.isChanged(t.Context()))
	watch.settle(false)
	watch.capture(t.Context())
	require.NotNil(t, watch.arm(maximumPollInterval))
	require.Equal(t, 2*workerMaximumChangeCheckInterval, watch.interval, "the next futile wake doubles the period")

	mailbox.stamp.Add(1)
	require.True(t, watch.isChanged(t.Context()), "a change is still seen at the backed-off period")
	watch.settle(true)
	watch.capture(t.Context())
	require.NotNil(t, watch.arm(maximumPollInterval))
	require.Equal(t, workerMaximumChangeCheckInterval, watch.interval, "progress resets the period")

	for range workerMaximumChangeBackoffSteps {
		mailbox.stamp.Add(1)
		require.True(t, watch.isChanged(t.Context()))
		watch.settle(false)
	}
	watch.capture(t.Context())
	require.Nil(t, watch.arm(maximumPollInterval), "at the poll period the rhythm alone decides")
	require.NotNil(t, watch.arm(workerEagerPollInterval), "a shorter poll period resets the period")
	require.Equal(t, workerMinimumChangeCheckInterval, watch.interval)
}
