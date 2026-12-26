package webhook

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"

	"github.com/yohimik/dispat/services/dispat/internal/release"
)

// clockWaitBound is how long a test waits for the code under test to reach
// its clock. It is far longer than any of them needs, and far shorter than the
// package timeout, so a regression fails with a message instead of hanging.
const clockWaitBound = 5 * time.Second

// awaitTimers waits until mock holds n timers, and fails the test if the code
// under test has not set them within clockWaitBound.
func awaitTimers(t testing.TB, mock *clock.Mock, n int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), clockWaitBound)
	defer cancel()
	require.NoError(t, mock.AwaitTimers(ctx, n),
		"the code under test did not set %d timers on its clock within %s", n, clockWaitBound)
}

// recordingScheduler tells a test which wait the dispatcher asked for before
// the mock registers its timer, so a retry wait is never mistaken for a
// request deadline: AwaitTimers counts both alike.
type recordingScheduler struct {
	*clock.Mock
	sleeps chan time.Duration
}

func newRecordingScheduler(start time.Time) recordingScheduler {
	return recordingScheduler{Mock: clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: start}}), sleeps: make(chan time.Duration, maxAttempts)}
}

func (r recordingScheduler) Sleep(ctx context.Context, interval time.Duration) error {
	r.sleeps <- interval
	return r.Mock.Sleep(ctx, interval)
}

// lockedBuffer is a log sink the test reads while the dispatcher's worker
// may still be writing to it.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// awaitSleep waits for the dispatcher to ask for its next retry wait.
func (r recordingScheduler) awaitSleep(t *testing.T) time.Duration {
	t.Helper()
	select {
	case got := <-r.sleeps:
		return got
	case <-time.After(clockWaitBound):
		t.Fatal("the dispatcher asked for no retry wait")
		return 0
	}
}

// TestDispatcherWithoutAClockPanicsAtOnce: a nil clock is refused where the
// dispatcher is built, not later in a delivery worker.
func TestDispatcherWithoutAClockPanicsAtOnce(t *testing.T) {
	require.PanicsWithError(t, errDispatcherWithoutClock.Error(), func() {
		NewDispatcher(nil, Settings{Log: zerolog.Nop()})
	})
}

// TestRetryLadderRunsOnTheDispatcherClock: a failing endpoint is tried again
// after exactly one retry delay and then after twice that, on the
// dispatcher's clock, and the delivered line measures the whole ladder there.
func TestRetryLadderRunsOnTheDispatcherClock(t *testing.T) {
	start := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	scheduler := newRecordingScheduler(start)
	var mu sync.Mutex
	var hitAt []time.Time
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hitAt = append(hitAt, scheduler.Now())
		n := len(hitAt)
		mu.Unlock()
		if n < maxAttempts {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	var logs lockedBuffer
	d := NewDispatcher(scheduler, Settings{
		Endpoints: []Endpoint{{Name: "test", URL: srv.URL, Method: "POST", Timeout: 5 * time.Second}},
		Log:       zerolog.New(&logs).Level(zerolog.TraceLevel),
	})
	d.Event(release.Event{Name: release.EventPackagePublished, Package: "core"})

	for _, want := range []time.Duration{retryDelay, 2 * retryDelay} {
		require.Equal(t, want, scheduler.awaitSleep(t))
		awaitTimers(t, scheduler.Mock, 1)
		scheduler.Advance(want - time.Nanosecond)
		require.Equal(t, 1, scheduler.TimerCount(), "the retry came before its wait was over")
		scheduler.Advance(time.Nanosecond)
	}
	d.Close(context.Background())
	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, []time.Time{start, start.Add(retryDelay), start.Add(3 * retryDelay)}, hitAt)
	assert.Contains(t, logs.String(), `"duration":1500`, "the ladder is measured on the dispatcher's clock")
}

// TestFlushBoundRunsOnTheDispatcherClock: Close gives a delivery that hangs
// exactly the flush timeout on the dispatcher's clock, and no more.
func TestFlushBoundRunsOnTheDispatcherClock(t *testing.T) {
	scheduler := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)}})
	unblock := make(chan struct{})
	entered := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		<-unblock
	}))
	defer srv.Close()
	defer close(unblock)
	d := NewDispatcher(scheduler, Settings{
		Endpoints: []Endpoint{{Name: "slow", URL: srv.URL, Method: "POST", Timeout: time.Hour}},
		Log:       zerolog.Nop(),
	})
	d.Event(release.Event{Name: release.EventPackagePublished, Package: "core"})
	select {
	case <-entered:
	case <-time.After(clockWaitBound):
		t.Fatal("the delivery never reached the endpoint")
	}
	closed := make(chan struct{})
	go func() { d.Close(context.Background()); close(closed) }()
	// The request's deadline and the flush timer.
	awaitTimers(t, scheduler, 2)
	scheduler.Advance(flushTimeout - time.Nanosecond)
	select {
	case <-closed:
		t.Fatal("Close gave up before the flush timeout")
	case <-time.After(100 * time.Millisecond):
	}
	scheduler.Advance(time.Nanosecond)
	select {
	case <-closed:
	case <-time.After(clockWaitBound):
		t.Fatal("Close outlived the flush timeout on its clock")
	}
}

// TestAttemptBoundsRunOnTheDispatcherClock: an attempt that gets no answer
// ends at the earlier of the endpoint's timeout and the client's own, both
// measured on the dispatcher's clock; the retry wait it then asks for shows
// that it ended. The mock starts an hour in the past, so net/http adds no
// wall-clock timer of its own.
func TestAttemptBoundsRunOnTheDispatcherClock(t *testing.T) {
	for name, c := range map[string]struct {
		endpoint time.Duration
		client   *http.Client
		bound    time.Duration
	}{
		"the endpoint timeout": {endpoint: time.Minute, bound: time.Minute},
		"the client timeout":   {endpoint: time.Hour, client: &http.Client{Timeout: time.Minute}, bound: time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			unblock := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-unblock }))
			defer srv.Close()
			defer close(unblock)
			scheduler := newRecordingScheduler(time.Now().Add(-time.Hour))
			d := NewDispatcher(scheduler, Settings{
				Endpoints: []Endpoint{{Name: "deaf", URL: srv.URL, Method: "POST", Timeout: c.endpoint}},
				Client:    c.client, Log: zerolog.Nop(),
			})
			// Closed with an ended context, so the retry wait on the mock does
			// not hold the test up.
			defer func() {
				ended, cancel := context.WithCancel(context.Background())
				cancel()
				d.Close(ended)
			}()
			d.Event(release.Event{Name: release.EventPackagePublished, Package: "core"})
			pending := 1
			if c.client != nil {
				pending = 2
			}
			awaitTimers(t, scheduler.Mock, pending)
			scheduler.Advance(c.bound - time.Nanosecond)
			select {
			case got := <-scheduler.sleeps:
				t.Fatalf("the attempt ended before its bound and asked for a %s wait", got)
			case <-time.After(100 * time.Millisecond):
			}
			scheduler.Advance(time.Nanosecond)
			assert.Equal(t, retryDelay, scheduler.awaitSleep(t), "the attempt ended at its bound")
		})
	}
}
