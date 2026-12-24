// Package clocktest holds what the tests that drive a kit mock clock share.
package clocktest

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"
)

// WaitBound is how long a test waits for the code under test to reach its
// clock. It is far longer than any of them needs, and far shorter than the
// package timeout, so a regression fails with a message instead of hanging.
const WaitBound = 5 * time.Second

// AwaitTimers waits until mock holds n timers, and fails the test if the
// code under test has not set them within WaitBound.
func AwaitTimers(t testing.TB, mock *clock.Mock, n int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), WaitBound)
	defer cancel()
	require.NoError(t, mock.AwaitTimers(ctx, n),
		"the code under test did not set %d timers on its clock within %s", n, WaitBound)
}
