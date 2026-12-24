//go:build unix

package cli

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	signalDeliveryTimeout = 10 * time.Second
	signalPollInterval    = 10 * time.Millisecond
	// closedInterruptsHelperEnv makes the test binary act as the process
	// whose subscription has closed.
	closedInterruptsHelperEnv = "DISPAT_TEST_CLOSED_INTERRUPTS_HELPER"
	// noticeWaitHelperEnv makes the test binary act as a dispat process that
	// waits for its update notice.
	noticeWaitHelperEnv = "DISPAT_TEST_NOTICE_WAIT_HELPER"
	// noticeWaitSignalDelay is how long after the update check starts the
	// helper interrupts itself: long after an empty scan has finished, well
	// inside the notice's wait of selfupdate.CheckTimeout.
	noticeWaitSignalDelay = 500 * time.Millisecond
	helperStampedVersion  = "1.0.0"
)

// sendObservedSignal signals this process and waits until the runtime has
// handed the signal to observed, and so to every other registered channel.
// Waiting before the next one keeps two signals from coalescing into one.
func sendObservedSignal(t *testing.T, sig syscall.Signal, observed <-chan os.Signal) {
	t.Helper()
	require.NoError(t, syscall.Kill(os.Getpid(), sig))
	select {
	case <-observed:
	case <-time.After(signalDeliveryTimeout):
		t.Fatalf("%v was never delivered", sig)
	}
}

func observeSignals(t *testing.T, signals ...os.Signal) <-chan os.Signal {
	t.Helper()
	observed := make(chan os.Signal, 1)
	signal.Notify(observed, signals...)
	t.Cleanup(func() { signal.Stop(observed) })
	return observed
}

func isDone(ctx context.Context) func() bool {
	return func() bool { return ctx.Err() != nil }
}

// TestInterruptibleContextSwallowsARepeatedInterrupt: the first Ctrl-C stops
// the command and every later one is swallowed, so a command that is already
// stopping finishes its cleanup. Were repeats not ignored, the second would end
// the subscription and give SIGINT its default action back, and the third would
// end the process.
func TestInterruptibleContextSwallowsARepeatedInterrupt(t *testing.T) {
	observed := observeSignals(t, os.Interrupt)
	interrupts := newTestInterrupts(t)
	ctx, stop := interrupts.interruptibleContext()
	defer stop()

	sendObservedSignal(t, syscall.SIGINT, observed)
	require.Eventually(t, isDone(ctx), signalDeliveryTimeout, signalPollInterval, "the first interrupt stops the command")
	sendObservedSignal(t, syscall.SIGINT, observed)
	sendObservedSignal(t, syscall.SIGINT, observed)

	subscription := interrupts.listen()
	assert.Never(t, func() bool { return isChannelClosed(subscription.Done()) }, time.Second, signalPollInterval,
		"a repeated interrupt leaves the handlers installed")
	assert.False(t, isChannelClosed(subscription.WatchHardShutdown()), "a repeated interrupt starts no hard shutdown")
}

// TestInterruptibleContextEndsWithTheCauseNotifyContextGave: a command's
// interrupted HTTP request fails with its context's cause, and dispat reads an
// interruption off it with errors.Is(err, context.Canceled). Both the wording
// and that answer stay what signal.NotifyContext gave.
func TestInterruptibleContextEndsWithTheCauseNotifyContextGave(t *testing.T) {
	for name, sig := range map[string]syscall.Signal{"SIGINT": syscall.SIGINT, "SIGTERM": syscall.SIGTERM} {
		t.Run(name, func(t *testing.T) {
			observed := observeSignals(t, sig)
			want, stopWant := signal.NotifyContext(context.Background(), sig)
			defer stopWant()
			interrupts := newTestInterrupts(t)
			ctx, stop := interrupts.interruptibleContext()
			defer stop()

			sendObservedSignal(t, sig, observed)
			require.Eventually(t, isDone(ctx), signalDeliveryTimeout, signalPollInterval)
			require.Eventually(t, isDone(want), signalDeliveryTimeout, signalPollInterval)

			assert.EqualError(t, context.Cause(ctx), context.Cause(want).Error())
			assert.True(t, errors.Is(context.Cause(ctx), context.Canceled), "the cause reads as context.Canceled")
			assert.ErrorIs(t, ctx.Err(), context.Canceled)
		})
	}
}

// TestInterruptibleContextStopsWithoutASignal: a command that ends on its own
// leaves its context canceled by the stop alone.
func TestInterruptibleContextStopsWithoutASignal(t *testing.T) {
	interrupts := newTestInterrupts(t)
	ctx, stop := interrupts.interruptibleContext()
	assert.NoError(t, ctx.Err())
	stop()
	assert.Equal(t, context.Canceled, context.Cause(ctx))
}

// TestInterruptibleContextTakenAfterASignalIsBornCancelled: the
// subscription remembers a signal, so a command that takes a second context
// after it arrived, as a configured `dispat if` does for its branch, does not
// start that work at all. signal.NotifyContext started each context fresh, and
// a signal between the two was lost for the second.
func TestInterruptibleContextTakenAfterASignalIsBornCancelled(t *testing.T) {
	observed := observeSignals(t, os.Interrupt)
	interrupts := newTestInterrupts(t)
	first, stopFirst := interrupts.interruptibleContext()
	defer stopFirst()
	sendObservedSignal(t, syscall.SIGINT, observed)
	require.Eventually(t, isDone(first), signalDeliveryTimeout, signalPollInterval)

	second, stopSecond := interrupts.interruptibleContext()
	defer stopSecond()

	require.Eventually(t, isDone(second), signalDeliveryTimeout, signalPollInterval, "the later context starts cancelled")
	assert.EqualError(t, context.Cause(second), context.Cause(first).Error())
	assert.ErrorIs(t, context.Cause(second), context.Canceled)
}

// runSignalHelper runs this test binary as the helper process of one test and
// reports how the helper ended.
func runSignalHelper(t *testing.T, testName, helperEnv string) syscall.WaitStatus {
	t.Helper()
	helper := exec.Command(os.Args[0], "-test.run=^"+testName+"$")
	helper.Env = append(os.Environ(), helperEnv+"=1")
	err := helper.Run()
	var exit *exec.ExitError
	require.ErrorAs(t, err, &exit, "the helper survived the interrupt")
	status, ok := exit.Sys().(syscall.WaitStatus)
	require.True(t, ok)
	return status
}

func assertEndedBySIGINT(t *testing.T, status syscall.WaitStatus) {
	t.Helper()
	assert.True(t, status.Signaled(), "the helper ended by a signal, not an exit: %v", status)
	assert.Equal(t, syscall.SIGINT, status.Signal())
}

// TestProcessInterruptsGiveSignalsBackAtClose: once the process subscription
// closes, a Ctrl-C ends the process the default way again, so nothing of the
// subscription outlives it.
func TestProcessInterruptsGiveSignalsBackAtClose(t *testing.T) {
	if os.Getenv(closedInterruptsHelperEnv) != "" {
		interrupts := &processInterrupts{}
		_, stop := interrupts.interruptibleContext()
		stop()
		interrupts.close()
		_ = syscall.Kill(os.Getpid(), syscall.SIGINT)
		time.Sleep(signalDeliveryTimeout)
		os.Exit(0)
	}
	assertEndedBySIGINT(t, runSignalHelper(t, "TestProcessInterruptsGiveSignalsBackAtClose", closedInterruptsHelperEnv))
}

// TestRunGivesSignalsBackBeforeTheUpdateNoticeWaits: a command whose update
// check has no answer yet waits for it on the way out when DISPAT_UPDATE_CHECK
// asks for the check. A Ctrl-C in that wait ends the process the default way,
// as it did when each command stopped its own signal context before returning.
// The helper scans an empty folder under a stamped version, against an update
// server that never answers, and interrupts itself inside the wait.
func TestRunGivesSignalsBackBeforeTheUpdateNoticeWaits(t *testing.T) {
	if os.Getenv(noticeWaitHelperEnv) != "" {
		checked := make(chan struct{}, 1)
		stalled := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
			select {
			case checked <- struct{}{}:
			default:
			}
			<-request.Context().Done()
		}))
		Version = helperStampedVersion
		_ = os.Setenv(updateCheckEnv, "true")
		go func() {
			<-checked
			time.Sleep(noticeWaitSignalDelay)
			_ = syscall.Kill(os.Getpid(), syscall.SIGINT)
		}()
		Run([]string{"scanner", "--root", t.TempDir(), "--api-url", stalled.URL}, io.Discard, io.Discard)
		os.Exit(0)
	}
	assertEndedBySIGINT(t, runSignalHelper(t, "TestRunGivesSignalsBackBeforeTheUpdateNoticeWaits", noticeWaitHelperEnv))
}
