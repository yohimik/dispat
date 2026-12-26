package httpx

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"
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

// deaf is the TinyGo client as a RoundTripper: it holds the calling goroutine
// until release closes and consults neither the request's context nor any
// timeout. closed reports what happened to the response it finally produced.
type deaf struct {
	release chan struct{}
	closed  chan struct{}
}

func newDeaf() *deaf {
	return &deaf{release: make(chan struct{}), closed: make(chan struct{})}
}

func (d *deaf) RoundTrip(*http.Request) (*http.Response, error) {
	<-d.release
	return &http.Response{StatusCode: http.StatusOK, Body: closeSpy{Reader: strings.NewReader("late"), closed: d.closed}}, nil
}

type closeSpy struct {
	io.Reader
	closed chan struct{}
}

func (c closeSpy) Close() error {
	close(c.closed)
	return nil
}

func TestDoReturnsWhatTheClientReturns(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "answer")
	}))
	defer srv.Close()

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL, nil)
	require.NoError(t, err)
	resp, err := Do(clock.System{}, &http.Client{Timeout: time.Minute}, req)
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, "answer", string(body), "the client's deadline must not end a body that is still being read")

	req, err = http.NewRequestWithContext(context.Background(), http.MethodGet, "http://127.0.0.1:1/", nil)
	require.NoError(t, err)
	resp, err = Do(clock.System{}, &http.Client{}, req)
	require.Error(t, err)
	assert.Nil(t, resp)
	var opErr *net.OpError
	assert.ErrorAs(t, err, &opErr, "a transport failure passes through unchanged")
}

// A transport that never looks at the context must not be able to hold the
// caller past a cancellation, which is what an interrupt is.
func TestDoReturnsWhenTheContextEndsUnderADeafTransport(t *testing.T) {
	transport := newDeaf()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://example.invalid/releases?token=secret", nil)
	require.NoError(t, err)

	returned := make(chan error, 1)
	go func() {
		resp, err := Do(clock.System{}, &http.Client{Transport: transport}, req)
		assert.Nil(t, resp)
		returned <- err
	}()
	select {
	case err := <-returned:
		t.Fatalf("Do returned before the context ended: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	cancel()

	select {
	case err = <-returned:
	case <-time.After(clockWaitBound):
		t.Fatal("Do stayed blocked in a transport that ignores its context")
	}
	require.ErrorIs(t, err, context.Canceled)
	var urlErr *url.Error
	require.ErrorAs(t, err, &urlErr, "callers strip the URL off a *url.Error, as they do for net/http's own")
	assert.Equal(t, "Post", urlErr.Op)
	assert.False(t, urlErr.Timeout())

	// The abandoned round trip finishes on its own, and its response is closed.
	close(transport.release)
	select {
	case <-transport.closed:
	case <-time.After(clockWaitBound):
		t.Fatal("the late response was never closed")
	}
}

// A request the context already ended answers without the password its URL
// carried: the error's text is written to a log.
func TestDoContextErrorMasksThePassword(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://user:hunter2@example.invalid/api", nil)
	require.NoError(t, err)

	resp, err := Do(clock.System{}, &http.Client{Transport: newDeaf()}, req)

	assert.Nil(t, resp)
	require.ErrorIs(t, err, context.Canceled)
	assert.NotContains(t, err.Error(), "hunter2")
	var urlErr *url.Error
	require.ErrorAs(t, err, &urlErr)
	assert.Equal(t, "https://user:xxxxx@example.invalid/api", urlErr.URL)
}

// The client's Timeout is a promise too, and the same transport ignores it.
func TestDoHonoursTheClientTimeoutUnderADeafTransport(t *testing.T) {
	transport := newDeaf()
	defer close(transport.release)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://example.invalid/", nil)
	require.NoError(t, err)
	// A request built by hand may leave the method empty, which means GET.
	req.Method = ""

	start := time.Now()
	resp, err := Do(clock.System{}, &http.Client{Transport: transport, Timeout: 100 * time.Millisecond}, req)
	assert.Nil(t, resp)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Less(t, time.Since(start), 5*time.Second)
	var urlErr *url.Error
	require.True(t, errors.As(err, &urlErr))
	assert.Equal(t, "Get", urlErr.Op)
	assert.True(t, urlErr.Timeout(), "a timeout must answer Timeout, as net/http's does")
}

// The client timeout is a deadline on Do's clock. The mock starts an hour in
// the past, so its deadline is earlier than the one net/http would put on the
// wall clock, and only the mock decides when the request ends.
func TestDoMeasuresTheClientTimeoutOnItsClock(t *testing.T) {
	transport := newDeaf()
	defer close(transport.release)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://example.invalid/", nil)
	require.NoError(t, err)
	const timeout = 50 * time.Millisecond
	mock := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Now().Add(-time.Hour)}})
	answered := make(chan error, 1)
	go func() {
		resp, err := Do(mock, &http.Client{Transport: transport, Timeout: timeout}, req)
		if resp != nil {
			_ = resp.Body.Close()
		}
		answered <- err
	}()
	awaitTimers(t, mock, 1)
	select {
	case err := <-answered:
		t.Fatalf("Do answered on the wall clock while its clock stood still: %v", err)
	case <-time.After(6 * timeout):
	}
	mock.Advance(timeout - time.Nanosecond)
	require.Equal(t, 1, mock.TimerCount(), "the deadline came before the timeout was over")
	mock.Advance(time.Nanosecond)
	select {
	case err := <-answered:
		require.ErrorIs(t, err, context.DeadlineExceeded)
	case <-time.After(clockWaitBound):
		t.Fatal("Do outlived the timeout on its clock")
	}
}

// TestDoWithoutAClockRefusesToSend: a nil clock is refused before the
// transport is reached.
func TestDoWithoutAClockRefusesToSend(t *testing.T) {
	transport := newDeaf()
	defer close(transport.release)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://example.invalid/", nil)
	require.NoError(t, err)
	resp, err := Do(nil, &http.Client{Transport: transport}, req)
	require.ErrorIs(t, err, errDoWithoutClock)
	assert.Nil(t, resp)
}

// A response can send headers and then stop before its body is complete.
// Timeout must still release the caller, including when it closes the body.
func TestDoTimesOutWhileReadingAfterHeaders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL, nil)
	require.NoError(t, err)
	resp, err := Do(clock.System{}, &http.Client{Timeout: 100 * time.Millisecond}, req)
	require.NoError(t, err)
	start := time.Now()
	_, err = io.ReadAll(resp.Body)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Less(t, time.Since(start), 5*time.Second)
	require.ErrorIs(t, resp.Body.Close(), context.DeadlineExceeded)
}

type stalledBody struct {
	readStarted chan struct{}
	release     chan struct{}
	closed      chan struct{}
	once        sync.Once
}

func (b *stalledBody) Read(p []byte) (int, error) {
	b.once.Do(func() { close(b.readStarted) })
	<-b.release
	return copy(p, "late"), io.EOF
}

func (b *stalledBody) Close() error {
	close(b.closed)
	return nil
}

type bodyTransport struct{ body io.ReadCloser }

func (t bodyTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: t.body}, nil
}

// A late TinyGo read must not write into the caller's buffer after the caller
// has observed its deadline and reused that memory.
func TestDoLateBodyReadKeepsTheCallerBuffer(t *testing.T) {
	body := &stalledBody{readStarted: make(chan struct{}), release: make(chan struct{}), closed: make(chan struct{})}
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(body.release) }) }
	defer release()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://example.invalid/", nil)
	require.NoError(t, err)
	resp, err := Do(clock.System{}, &http.Client{Transport: bodyTransport{body}, Timeout: 100 * time.Millisecond}, req)
	require.NoError(t, err)
	buf := []byte("keep")
	result := make(chan error, 1)
	go func() {
		_, readErr := resp.Body.Read(buf)
		result <- readErr
	}()
	select {
	case <-body.readStarted:
	case <-time.After(clockWaitBound):
		t.Fatal("response body read never started")
	}
	select {
	case err := <-result:
		require.ErrorIs(t, err, context.DeadlineExceeded)
	case <-time.After(clockWaitBound):
		t.Fatal("body read did not observe the deadline")
	}
	copy(buf, "mine")
	release()
	select {
	case <-body.closed:
	case <-time.After(clockWaitBound):
		t.Fatal("late body was never closed")
	}
	assert.Equal(t, "mine", string(buf))
}

type stalledTransport struct {
	entered chan struct{}
	release chan struct{}
}

func (t *stalledTransport) RoundTrip(*http.Request) (*http.Response, error) {
	t.entered <- struct{}{}
	<-t.release
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(""))}, nil
}

type countingTransport struct{ calls atomic.Int32 }

func (t *countingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	t.calls.Add(1)
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(""))}, nil
}

// A transport that never returns can exhaust a bounded budget but cannot
// accumulate one leaked goroutine and socket for every later retry.
func TestDoBoundsAbandonedRoundTrips(t *testing.T) {
	stalled := &stalledTransport{entered: make(chan struct{}, maxActiveRequests), release: make(chan struct{})}
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(stalled.release) }) }
	defer release()
	client := &http.Client{Transport: stalled}
	cancels := make([]context.CancelFunc, maxActiveRequests)
	returned := make(chan error, maxActiveRequests)
	for i := range cancels {
		ctx, cancel := context.WithCancel(context.Background())
		cancels[i] = cancel
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://example.invalid/", nil)
		require.NoError(t, err)
		go func() {
			_, doErr := Do(clock.System{}, client, req)
			returned <- doErr
		}()
	}
	for range cancels {
		select {
		case <-stalled.entered:
		case <-time.After(clockWaitBound):
			t.Fatal("request did not reach the transport")
		}
	}
	for _, cancel := range cancels {
		cancel()
	}
	for range cancels {
		select {
		case err := <-returned:
			require.ErrorIs(t, err, context.Canceled)
		case <-time.After(clockWaitBound):
			t.Fatal("canceled caller stayed behind the transport")
		}
	}

	counter := &countingTransport{}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://example.invalid/", nil)
	require.NoError(t, err)
	resp, err := Do(clock.System{}, &http.Client{Transport: counter, Timeout: 50 * time.Millisecond}, req)
	assert.Nil(t, resp)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.EqualValues(t, 0, counter.calls.Load(), "no additional request started beyond the fixed budget")

	release()
	require.Eventually(t, func() bool { return len(activeRequests) == 0 },
		clockWaitBound, 10*time.Millisecond, "all permits are returned when transports finally stop")
}
