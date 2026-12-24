package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"
)

const (
	// interruptCycleCount is how many contexts a leak test takes and stops; a
	// leak of one goroutine per context stands out far above leakedGoroutineLimit.
	interruptCycleCount  = 1000
	leakedGoroutineLimit = 100
	goroutineSettleTime  = 5 * time.Second
	goroutinePollPeriod  = 10 * time.Millisecond
)

// newTestInterrupts is a process subscription that stops with the test.
func newTestInterrupts(t *testing.T) *processInterrupts {
	t.Helper()
	interrupts := &processInterrupts{}
	t.Cleanup(interrupts.close)
	return interrupts
}

func isChannelClosed(channel <-chan struct{}) bool {
	select {
	case <-channel:
		return true
	default:
		return false
	}
}

// TestInterruptibleContextsLeaveNoGoroutineBehind: every command context
// hangs off the one subscription and gives its watchers back at stop, so
// taking many leaves the goroutine count where it was. A subscription per
// context, or a stop that kept kit's watcher, leaves one goroutine per context.
func TestInterruptibleContextsLeaveNoGoroutineBehind(t *testing.T) {
	interrupts := newTestInterrupts(t)
	_, stopFirst := interrupts.interruptibleContext()
	stopFirst()
	before := runtime.NumGoroutine()

	for range interruptCycleCount {
		_, stop := interrupts.interruptibleContext()
		stop()
	}

	require.Eventually(t, func() bool { return runtime.NumGoroutine()-before < leakedGoroutineLimit },
		goroutineSettleTime, goroutinePollPeriod,
		"%d contexts left goroutines behind: %d before, %d after", interruptCycleCount, before, runtime.NumGoroutine())
}

// TestCommitValidatorStopsListeningAfterTheCleanup: only the message cleanup
// is interruptible, so by the time the hook returns its subscription has
// stopped and a Ctrl-C ends the hook the default way.
func TestCommitValidatorStopsListeningAfterTheCleanup(t *testing.T) {
	root := t.TempDir()
	parser := filepath.Join(root, "parser")
	require.NoError(t, os.WriteFile(parser, []byte("{}"), 0600))
	message := filepath.Join(root, "message")
	require.NoError(t, os.WriteFile(message, []byte("feat(core): add\n"), 0600))
	t.Setenv("DISPAT_COMMIT_PARSER", parser)
	t.Setenv("DISPAT_COMMIT_CLEANUP", "verbatim")
	interrupts := newTestInterrupts(t)

	var out bytes.Buffer
	runCommitMessageValidator(commitHook{scheduler: clock.System{}, interrupts: interrupts}, []string{message}, &out)

	require.NotNil(t, interrupts.subscription, "the cleanup took an interruptible context")
	assert.True(t, isChannelClosed(interrupts.subscription.Done()), "the hook returned still listening")
}
