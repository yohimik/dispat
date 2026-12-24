//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"

	"github.com/yohimik/dispat/services/dispat/internal/clocktest"
)

// TestCommitCleanupBoundsAHungGitOnItsClock: a git that never answers is
// stopped when the hook's own clock passes the half minute, not before.
func TestCommitCleanupBoundsAHungGitOnItsClock(t *testing.T) {
	const cleanupTimeout = 30 * time.Second
	bin := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nexec /bin/sleep 60\n"), 0o700))
	t.Setenv("PATH", bin)
	path := filepath.Join(t.TempDir(), "message")
	require.NoError(t, os.WriteFile(path, []byte("feat(core): add\n"), 0o600))
	scheduler := clock.NewMock(clock.MockOptions{Start: time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)})
	hook := commitHook{scheduler: scheduler, interrupts: newTestInterrupts(t)}
	answered := make(chan error, 1)
	go func() {
		_, err := cleanCommitMessage(hook, path, "whitespace")
		answered <- err
	}()
	clocktest.AwaitTimers(t, scheduler, 1)
	scheduler.Advance(cleanupTimeout - time.Nanosecond)
	select {
	case err := <-answered:
		t.Fatalf("the cleanup ended before its clock passed the half minute: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	scheduler.Advance(time.Nanosecond)
	select {
	case err := <-answered:
		require.Error(t, err, "the hung git must be stopped")
	case <-time.After(clocktest.WaitBound):
		t.Fatal("the cleanup outlived the half minute on its clock")
	}
}
