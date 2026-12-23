// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRefTransactionSessionStoppedWithATransactionOpen: a session whose
// process does not end once its input closed, here because a
// reference-transaction hook still runs while the transaction holds its lock,
// is stopped. That is a warning naming the refs whose lock may be left. git
// ends on the signal and removes its lock itself, so no lock file is named,
// and the next write of the ref succeeds. A mailbox with that hook is written
// by git push, so the hook is installed once the write was let in place, as
// its prepare step is sent. The write is cancelled once the hook says the
// transaction is prepared, so no deadline races the hook.
func TestRefTransactionSessionStoppedWithATransactionOpen(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("signals")
	}
	const (
		stopTimeout  = 50 * time.Millisecond
		markerPeriod = 5 * time.Millisecond
	)
	f := newWriteFixture(t)
	f.seed(t, map[string]string{"refs/heads/dispat-a": f.first})
	marker := filepath.Join(t.TempDir(), "prepared")
	hook := "#!/bin/sh\nif [ \"$1\" = prepared ]; then touch " + marker + "; sleep 30; fi\ncat >/dev/null\n"
	hookPath := filepath.Join(f.bare, "hooks", "reference-transaction")
	git, log := newLoggedGitx(f.root)
	defer git.CloseLocalRemotes()
	local := localRemoteOf(t, git, f.bare)
	local.session.stopTimeout = stopTimeout
	local.session.onStep = func(step string, _ *os.Process) {
		if step == refTransactionPrepareStep {
			require.NoError(t, os.WriteFile(hookPath, []byte(hook), 0o755))
		}
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		for {
			if _, err := os.Stat(marker); err == nil || ctx.Err() != nil {
				cancel()
				return
			}
			time.Sleep(markerPeriod)
		}
	}()
	require.Error(t, git.PushAdvance(ctx, f.bare, f.third, "dispat-a", f.first))

	warnings := findLogLines(log.String(), refTransactionLockLeftMessage)
	require.Len(t, warnings, 1, log.String())
	assert.Contains(t, warnings[0], `"level":"warn"`)
	assert.Contains(t, warnings[0], `"refs":["refs/heads/dispat-a"]`)
	assert.NotContains(t, warnings[0], `"locks":`, "git removed its lock on the signal")
	assert.NoFileExists(t, filepath.Join(f.bare, "refs", "heads", "dispat-a.lock"))
	local.session.onStep = nil
	require.NoError(t, os.Remove(hookPath))
	require.NoError(t, git.PushAdvance(t.Context(), f.bare, f.third, "dispat-a", f.first))
}

// TestRefTransactionSessionStopThatLeftALockWarns: a stopped process whose
// open transaction's lock file is still there, as one killed after ignoring
// SIGTERM leaves it, is a warning that also names the file, which fails every
// later write of the ref until it is deleted. A stop with no transaction open
// holds no lock and is a debug line.
func TestRefTransactionSessionStopThatLeftALockWarns(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("signals")
	}
	f := newWriteFixture(t)
	f.seed(t, map[string]string{"refs/heads/dispat-a": f.first})
	git, log := newLoggedGitx(f.root)
	defer git.CloseLocalRemotes()
	local := localRemoteOf(t, git, f.bare)
	lock := filepath.Join(local.repository.Dir, "refs", "heads", "dispat-a.lock")
	require.NoError(t, os.WriteFile(lock, nil, 0o644))
	process, err := local.session.startLocked(t.Context())
	require.NoError(t, err)
	local.session.process = process
	local.session.logStopped(process, nil)
	local.session.logStopped(process, []string{"update refs/heads/dispat-a " + f.third + " " + f.first})
	local.session.close()

	stopped := findLogLines(log.String(), refTransactionStoppedMessage)
	require.Len(t, stopped, 1, log.String())
	assert.Contains(t, stopped[0], `"level":"debug"`)
	warnings := findLogLines(log.String(), refTransactionLockLeftMessage)
	require.Len(t, warnings, 1, log.String())
	assert.Contains(t, warnings[0], `"level":"warn"`)
	assert.Contains(t, warnings[0], `"locks":["`+lock+`"]`)
	assert.Equal(t, "refused", classifyPushError(git.PushAdvance(t.Context(), f.bare, f.third, "dispat-a", f.first)),
		"a lock left behind refuses the next write of its ref")
}

// findLogLines answers the log lines that carry message.
func findLogLines(log, message string) []string {
	var found []string
	for line := range strings.SplitSeq(log, "\n") {
		if strings.Contains(line, `"message":"`+message+`"`) {
			found = append(found, line)
		}
	}
	return found
}

// TestRefTransactionSessionSaysItReplacedAProcess: a process that died
// between transactions is replaced before the next one is told anything, and
// the replacement is a debug line with why.
func TestRefTransactionSessionSaysItReplacedAProcess(t *testing.T) {
	f := newWriteFixture(t)
	git, log := newLoggedGitx(f.root)
	defer git.CloseLocalRemotes()
	local := localRemoteOf(t, git, f.bare)
	// The idle timer must not end the process before the test kills it.
	local.session.idleTimeout = time.Hour
	require.NoError(t, git.PushCreate(t.Context(), f.bare, f.first, "dispat-a"))
	local.session.gate <- struct{}{}
	process := local.session.process
	<-local.session.gate
	require.NotNil(t, process)
	require.NoError(t, process.cmd.Process.Kill())
	<-process.exited

	require.NoError(t, git.PushCreate(t.Context(), f.bare, f.second, "dispat-b"))
	lines := findLogLines(log.String(), refTransactionReplacedMessage)
	require.Len(t, lines, 1, log.String())
	assert.Contains(t, lines[0], `"level":"debug"`)
	assert.Contains(t, lines[0], `"error":`)
	exchanged := findLogLines(log.String(), refTransactionExchangedMessage)
	failed := 0
	for _, line := range exchanged {
		if strings.Contains(line, `"error":`) {
			failed++
		}
	}
	assert.Equal(t, 1, failed, "the exchange with the dead process, and only it, says it failed:\n%s", log.String())
}
