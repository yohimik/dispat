package github

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"

	"github.com/yohimik/dispat/services/dispat/internal/clocktest"
)

// TestReleaserLogsTheElapsedTimeOfItsClock: the debug line of an API call
// measures the call on the releaser's clock, from before the request to the
// answer.
func TestReleaserLogsTheElapsedTimeOfItsClock(t *testing.T) {
	scheduler := clock.NewMock(clock.MockOptions{Start: time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scheduler.Advance(3 * time.Second)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	var logs bytes.Buffer
	r := NewReleaser(scheduler, ReleaserSettings{APIURL: srv.URL, Owner: "acme", Repo: "mono", Token: "tkn",
		Client: srv.Client(), Log: zerolog.New(&logs).Level(zerolog.DebugLevel)})
	_, _, err := r.do(context.Background(), apiCall{Method: http.MethodGet, URL: srv.URL, WantStatus: http.StatusOK, What: "probe"})
	require.NoError(t, err)
	assert.Contains(t, logs.String(), `"elapsed":3000`)
}

// TestReleaserBoundsACallOnItsClock: both bounds of a call, the client's own
// timeout and an upload's deadline, are deadlines on the releaser's clock. The
// mock starts an hour in the past, so net/http adds no wall-clock timer of its
// own and only the mock decides when a call that gets no answer ends.
func TestReleaserBoundsACallOnItsClock(t *testing.T) {
	for name, bound := range map[string]struct {
		call   apiCall
		client *http.Client
		wait   time.Duration
	}{
		"the client timeout": {call: apiCall{Method: http.MethodGet, What: "probe"}, wait: defaultTimeout},
		"the call deadline": {call: apiCall{Method: http.MethodGet, What: "upload", Timeout: uploadTimeout(0)},
			client: &http.Client{}, wait: uploadTimeout(0)},
	} {
		t.Run(name, func(t *testing.T) {
			unblock := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-unblock }))
			defer srv.Close()
			defer close(unblock)
			scheduler := clock.NewMock(clock.MockOptions{Start: time.Now().Add(-time.Hour)})
			r := NewReleaser(scheduler, ReleaserSettings{APIURL: srv.URL, Owner: "acme", Repo: "mono", Token: "tkn",
				Client: bound.client})
			call := bound.call
			call.URL, call.WantStatus = srv.URL, http.StatusOK
			answered := make(chan error, 1)
			go func() {
				_, _, err := r.do(context.Background(), call)
				answered <- err
			}()
			clocktest.AwaitTimers(t, scheduler, 1)
			scheduler.Advance(bound.wait - time.Nanosecond)
			select {
			case err := <-answered:
				t.Fatalf("the call ended before its bound on the releaser's clock: %v", err)
			case <-time.After(100 * time.Millisecond):
			}
			scheduler.Advance(time.Nanosecond)
			select {
			case err := <-answered:
				require.ErrorIs(t, err, context.DeadlineExceeded)
			case <-time.After(clocktest.WaitBound):
				t.Fatal("the call outlived its bound on the releaser's clock")
			}
		})
	}
}
