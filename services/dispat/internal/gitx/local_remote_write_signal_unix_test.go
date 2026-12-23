// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build unix

package gitx

import (
	"context"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLocalRemoteSessionCancelledAfterCommitWasSent: a caller that stops
// waiting once the commit step was written gets unknown, whatever git then
// does, and the session ends its process.
func TestLocalRemoteSessionCancelledAfterCommitWasSent(t *testing.T) {
	const settleDelay = 50 * time.Millisecond
	f := newWriteFixture(t)
	f.seed(t, map[string]string{"refs/heads/dispat-a": f.first})
	git, _ := newLoggedGitx(f.root)
	local := localRemoteOf(t, git, f.bare)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	resumed := make(chan struct{})
	local.session.onStep = func(step string, process *os.Process) {
		if step != refTransactionCommitStep {
			return
		}
		// The process cannot answer the commit it is sent until it resumes,
		// which happens only after the caller stopped waiting.
		require.NoError(t, process.Signal(syscall.SIGSTOP))
		go func() {
			defer close(resumed)
			time.Sleep(settleDelay)
			cancel()
			time.Sleep(settleDelay)
			_ = process.Signal(syscall.SIGCONT)
		}()
	}

	err := git.PushAdvance(ctx, f.bare, f.third, "dispat-a", f.first)
	<-resumed
	assert.Equal(t, "unknown", classifyPushError(err))
	assert.Contains(t, []string{f.first, f.third}, f.refs(t)["refs/heads/dispat-a"])
	git.CloseLocalRemotes()
	assert.Nil(t, local.session.process)
}
