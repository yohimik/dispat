package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/selfupdate"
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

// clockTestStart is a day nobody's wall clock reads, so a stamp taken from
// time.Now instead of the App's clock cannot pass for it.
func clockTestStart() time.Time { return time.Date(2031, time.March, 4, 5, 6, 7, 0, time.UTC) }

func TestNewWithoutAClockPanicsAtOnce(t *testing.T) {
	assert.PanicsWithError(t, errAppWithoutClock.Error(), func() {
		New(Settings{Root: t.TempDir(), Config: &config.File{}, Log: zerolog.Nop()})
	})
	assert.PanicsWithError(t, errAppWithoutClock.Error(), func() {
		New(Settings{Root: t.TempDir(), Config: &config.File{}, Workspace: &config.Workspace{}, Log: zerolog.Nop()})
	})
}

// TestPeerPlanningWithoutAClockAnswersWithAnError: a peer asked to plan
// without a clock says so, rather than panicking while it plans.
func TestPeerPlanningWithoutAClockAnswersWithAnError(t *testing.T) {
	_, err := openPeerPlanningEnvironment(t.Context(), peerReleasePlanningOptions{MaxPackBytes: 1})
	require.ErrorIs(t, err, errPeerPlanningWithoutClock)
}

func TestInstallAndSelfUpdateWithoutAClockRefuseToRun(t *testing.T) {
	opts, _ := instOpts(t, selfupdate.NewSource(clock.System{}, selfupdate.Source{APIURL: "http://example.invalid"}))
	opts.Clock = nil
	_, err := Install(context.Background(), *opts)
	require.ErrorIs(t, err, errInstallWithoutClock)

	_, err = SelfUpdate(context.Background(), SelfUpdateOptions{})
	require.ErrorIs(t, err, errSelfUpdateWithoutClock)
}

// TestReleaseEventsAreStampedOnTheAppClock: the started and finished events
// carry the App's time, so a run on another clock announces itself on it.
func TestReleaseEventsAreStampedOnTheAppClock(t *testing.T) {
	mock := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: clockTestStart()}})
	a := New(Settings{Clock: mock, Root: t.TempDir(), Config: &config.File{}, Log: zerolog.Nop()})

	assert.True(t, a.releaseStartedEvent(&plan.Plan{}).Time.Equal(clockTestStart()))
	mock.Advance(3 * time.Second)
	finished := a.releaseFinishedEvent(&plan.Plan{}, nil, "succeeded")
	assert.True(t, finished.Time.Equal(clockTestStart().Add(3*time.Second)))
}

// TestTriggerStampsItsEventOnTheAppClock: what `dispat trigger` delivers is
// dated by the App's clock, not the wall's.
func TestTriggerStampsItsEventOnTheAppClock(t *testing.T) {
	bodies := make(chan []byte, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		select {
		case bodies <- body:
		default:
		}
	}))
	t.Cleanup(server.Close)
	cfg := &config.File{}
	cfg.Webhooks = []public.WebhookConfig{{URL: server.URL}}
	mock := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: clockTestStart()}})

	a := New(Settings{Clock: mock, Root: t.TempDir(), Config: cfg, Log: zerolog.Nop()})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	triggered := make(chan error, 1)
	go func() { triggered <- a.Trigger(ctx, "custom", nil, "") }()
	select {
	case err := <-triggered:
		require.NoError(t, err)
	case <-time.After(clockWaitBound):
		cancel()
		require.FailNow(t, "the trigger outlived its bound")
	}

	var payload struct {
		Timestamp string `json:"timestamp"`
	}
	select {
	case body := <-bodies:
		require.NoError(t, json.Unmarshal(body, &payload))
	default:
		require.FailNow(t, "the trigger delivered nothing before it returned")
	}
	assert.Equal(t, clockTestStart().Format(time.RFC3339Nano), payload.Timestamp)
}

// TestInstallAgesTheKeptCopyOnItsClock: the housekeeping at the top of an
// install measures the backup's age on the options' clock. A copy written a
// moment ago is a week old on a clock that reads eight days ahead, so it is
// gone before the rollback looks for it.
func TestInstallAgesTheKeptCopyOnItsClock(t *testing.T) {
	opts, out := instOpts(t, selfupdate.NewSource(clock.System{}, selfupdate.Source{APIURL: "http://example.invalid"}))
	opts.Rollback, opts.Check = true, true
	installed := filepath.Join(opts.BinDir, "tool")
	require.NoError(t, os.WriteFile(installed, []byte("current"), 0o755))
	require.NoError(t, os.WriteFile(selfupdate.BackupPath(installed), []byte("previous"), 0o755))
	opts.Clock = clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Now().Add(selfupdate.BackupTTL + 24*time.Hour)}})

	pending, err := Install(context.Background(), *opts)
	require.NoError(t, err)
	assert.False(t, pending, "the expired copy was pruned, so there is nothing to restore")
	assert.Contains(t, out.String(), "no backup")
	assert.NoFileExists(t, selfupdate.BackupPath(installed))
}
