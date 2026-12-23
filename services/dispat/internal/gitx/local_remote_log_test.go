// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// countLogLevels counts, per level, the log lines that carry message.
func countLogLevels(log, message string) map[string]int {
	counts := make(map[string]int)
	for _, line := range findLogLines(log, message) {
		for _, level := range []string{"trace", "debug", "info", "warn", "error"} {
			if strings.Contains(line, `"level":"`+level+`"`) {
				counts[level]++
			}
		}
	}
	return counts
}

// TestLocalRemoteHandOverRepeatsAtTrace: a reason that hands every listing to
// the transport is logged at its level once, a warning for a setting of the
// repository and a debug line for anything else, and at trace for every
// listing after it.
func TestLocalRemoteHandOverRepeatsAtTrace(t *testing.T) {
	const listings = 3
	cases := []struct {
		name    string
		pattern string
		state   func(t *testing.T, f *localRemoteFixture)
		want    map[string]int
	}{
		{name: "hidden refs", pattern: "refs/heads/*", state: func(t *testing.T, f *localRemoteFixture) {
			runGit(t, f.bare, "config", "uploadpack.hideRefs", "refs/heads/other")
		}, want: map[string]int{"warn": 1, "trace": listings - 1}},
		{name: "glob pattern", pattern: "refs/heads/dispat-?", state: func(*testing.T, *localRemoteFixture) {},
			want: map[string]int{"debug": 1, "trace": listings - 1}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newLocalRemoteFixture(t)
			c.state(t, f)
			git, log := newLoggedGitx(f.root)
			defer git.CloseLocalRemotes()
			for range listings {
				_, err := git.ListRemoteHeads(t.Context(), f.bare, c.pattern)
				require.NoError(t, err)
			}
			assert.Equal(t, c.want, countLogLevels(log.String(), localRemoteFallbackMessage), log.String())
		})
	}
}

// TestLocalRemoteOperatorReasonOutlivesManyOperations: the operation keys of
// the debug lines are kept apart from the operator reasons warned about, so
// one hand-over for an operator reason, then as many fetches of distinct refs
// as the bound keeps, then the operator reason again is still one warning.
func TestLocalRemoteOperatorReasonOutlivesManyOperations(t *testing.T) {
	const (
		operatorOperation = "ls-remote"
		operatorReason    = "uploadpack.hideRefs is set"
		fetchOperation    = "fetch refs/heads/dispat-%d"
		fetchReason       = "the fetch asks for a shallow history"
	)
	f := newLocalRemoteFixture(t)
	git, log := newLoggedGitx(f.root)
	defer git.CloseLocalRemotes()
	local := localRemoteOf(t, git, f.bare)
	local.handOver(operatorOperation, operatorReason, true)
	for i := range localRemoteReportedReasonsCount {
		local.handOver(fmt.Sprintf(fetchOperation, i), fetchReason, false)
	}
	local.handOver(operatorOperation, operatorReason, true)
	counts := countLogLevels(log.String(), localRemoteFallbackMessage)
	assert.Equal(t, 1, counts["warn"], log.String())
}

// TestLocalRemoteFilesLeftRepeatsAtTrace: ref files that cannot answer a
// listing, here because a branch is a symbolic ref, are a debug line the
// first time and a trace line at every listing after it.
func TestLocalRemoteFilesLeftRepeatsAtTrace(t *testing.T) {
	const listings = 3
	f := newLocalRemoteFixture(t)
	runGit(t, f.bare, "symbolic-ref", "refs/heads/dispat-symbolic", "refs/heads/other")
	git, log := newLoggedGitx(f.root)
	defer git.CloseLocalRemotes()
	for range listings {
		_, err := git.ListRemoteHeads(t.Context(), f.bare, "refs/heads/dispat-*")
		require.NoError(t, err)
	}
	assert.Equal(t, map[string]int{"debug": 1, "trace": listings - 1},
		countLogLevels(log.String(), localRemoteFilesLeftMessage), log.String())
}

// TestLocalRemoteUnusablePathWarnsOnce: a mailbox named by its path that
// cannot be read in place is a warning with the reason, once per handle. A
// path judged again after a while for the same reason is a trace line.
func TestLocalRemoteUnusablePathWarnsOnce(t *testing.T) {
	f := newLocalRemoteFixture(t)
	missing := filepath.Join(t.TempDir(), "absent.git")
	for _, remote := range []string{f.root, missing} {
		git, log := newLoggedGitx(f.root)
		for range 2 {
			_, _ = git.ListRemoteHeads(t.Context(), remote, "refs/heads/dispat-*")
		}
		lines := findLogLines(log.String(), localRemoteJudgedTransportMessage)
		require.Len(t, lines, 1, log.String())
		assert.Contains(t, lines[0], `"level":"warn"`)
		assert.Contains(t, lines[0], `"reason":`)
	}

	git, log := newLoggedGitx(f.root)
	_, _ = git.ListRemoteHeads(t.Context(), missing, "refs/heads/dispat-*")
	judged := git.localRemotes.remotes[missing]
	require.False(t, judged.expires.IsZero(), "a path that is no repository is judged again")
	judged.expires = time.Now().Add(-time.Second)
	git.localRemotes.remotes[missing] = judged
	_, _ = git.ListRemoteHeads(t.Context(), missing, "refs/heads/dispat-*")
	assert.Equal(t, map[string]int{"warn": 1, "trace": 1},
		countLogLevels(log.String(), localRemoteJudgedTransportMessage), log.String())
}

// TestLocalRemoteJudgementNotKeptIsADebugLine: a judgement made while the
// caller's context ended is not kept, so it is a debug line; the warning is
// left to the judgement that is kept.
func TestLocalRemoteJudgementNotKeptIsADebugLine(t *testing.T) {
	f := newLocalRemoteFixture(t)
	git, log := newLoggedGitx(f.root)
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	_, _ = git.ListRemoteHeads(ended, f.root, "refs/heads/dispat-*")
	_, _ = git.ListRemoteHeads(t.Context(), f.root, "refs/heads/dispat-*")
	assert.Equal(t, map[string]int{"debug": 1, "warn": 1},
		countLogLevels(log.String(), localRemoteJudgedTransportMessage), log.String())
}

// TestALocalListingThatFailedSaysSoInItsTraceLine: the trace line of a
// listing answered in place carries the error it answered, here the bound on
// the branches one listing names.
func TestALocalListingThatFailedSaysSoInItsTraceLine(t *testing.T) {
	f := newLocalRemoteFixture(t)
	refs := make(map[string]string, MaxRemoteHeads+1)
	for i := 0; i <= MaxRemoteHeads; i++ {
		refs[fmt.Sprintf("refs/heads/dispat-many-%05d", i)] = f.first
	}
	f.setRefs(t, refs)
	git, log := newLoggedGitx(f.root)
	defer git.CloseLocalRemotes()
	_, err := git.ListRemoteHeads(t.Context(), f.bare, "refs/heads/dispat-many-*")
	require.ErrorIs(t, err, ErrTransportLimit)
	_, err = git.ListRemoteHeads(t.Context(), f.bare, "refs/heads/other")
	require.NoError(t, err)
	lines := findLogLines(log.String(), localRemoteOperationMessage)
	require.Len(t, lines, 2, log.String())
	assert.Contains(t, lines[0], `"error":`)
	assert.NotContains(t, lines[1], `"error":`)
}

// TestAFailedCheckoutMaintenanceNamesTheCheckout: the automatic maintenance a
// fetch from a local mailbox runs in this checkout says, when it fails, that
// it was this checkout's, with the checkout's folder, and not the mailbox's.
func TestAFailedCheckoutMaintenanceNamesTheCheckout(t *testing.T) {
	f := newLocalRemoteFixture(t)
	git, log := newLoggedGitx(f.root)
	defer git.CloseLocalRemotes()
	local := localRemoteOf(t, git, f.bare)
	runGit(t, f.root, "config", "gc.auto", "not-a-number")
	local.runFetchMaintenance(t.Context())
	lines := findLogLines(log.String(), localRemoteCheckoutMaintenanceFailedMessage)
	require.Len(t, lines, 1, log.String())
	assert.Contains(t, lines[0], `"level":"warn"`)
	assert.Contains(t, lines[0], `"dir":"`+local.transport.git.Dir+`"`)
	assert.NotContains(t, log.String(), localRemoteMaintenanceFailedText)
}

// TestAFetchWhoseCallerEndedLeavesATraceLine: a fetch whose caller ended while
// its refs were being set hands nothing over to the transport, and its trace
// line says it ended with the error. The fetch is cancelled once a
// reference-transaction hook of the checkout says the update is prepared; the
// hook is installed as the prepare step is sent, since a checkout that has one
// when the fetch starts is fetched by git.
func TestAFetchWhoseCallerEndedLeavesATraceLine(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("hooks")
	}
	const markerPeriod = 5 * time.Millisecond
	f := newFetchFixture(t)
	git, log := newFetchingGitx(f.checkout)
	defer git.CloseLocalRemotes()
	local := localRemoteOf(t, git, f.bare)
	local.fetchSession.stopTimeout = markerPeriod
	marker := filepath.Join(t.TempDir(), "prepared")
	hook := "#!/bin/sh\nif [ \"$1\" = prepared ]; then touch " + marker + "; sleep 30; fi\ncat >/dev/null\n"
	hookPath := filepath.Join(f.checkout, ".git", "hooks", "reference-transaction")
	local.fetchSession.onStep = func(step string, _ *os.Process) {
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
	require.Error(t, git.FetchRefs(ctx, f.bare, []string{"dispat-a"}))

	assert.NotContains(t, log.String(), localRemoteFallbackMessage, "nothing was handed over")
	var ended []string
	for _, line := range findLogLines(log.String(), localRemoteOperationMessage) {
		if strings.Contains(line, `"fetch"`) {
			ended = append(ended, line)
		}
	}
	require.Len(t, ended, 1, log.String())
	assert.Contains(t, ended[0], `"error":`)
}

// TestAStoreSettingThatSendsWritesToGitWarnsOnce: a setting an operator
// stated in a store, here core.sharedRepository as git init --shared writes
// it, sends every write to that store to the transport. A push to such a
// mailbox and a fetch into such a checkout each warn once, and repeat at
// trace; so does a stated unpack limit that keeps every transfer as a pack.
func TestAStoreSettingThatSendsWritesToGitWarnsOnce(t *testing.T) {
	const writes = 2
	t.Run("push", func(t *testing.T) {
		f := newWriteFixture(t)
		f.seed(t, map[string]string{"refs/heads/dispat-a": f.first})
		runGit(t, f.bare, "config", "core.sharedRepository", "group")
		git, log := newLoggedGitx(f.root)
		defer git.CloseLocalRemotes()
		old := f.first
		for _, next := range []string{f.second, f.third}[:writes] {
			require.NoError(t, git.PushAdvance(t.Context(), f.bare, next, "dispat-a", old))
			old = next
		}
		assert.Equal(t, map[string]int{"warn": 1, "trace": writes - 1},
			countLogLevels(log.String(), localRemoteFallbackMessage), log.String())
	})
	t.Run("push past a stated unpack limit", func(t *testing.T) {
		f := newWriteFixture(t)
		f.seed(t, map[string]string{"refs/heads/dispat-a": f.first})
		runGit(t, f.bare, "config", "receive.unpackLimit", "1")
		git, log := newLoggedGitx(f.root)
		defer git.CloseLocalRemotes()
		require.NoError(t, git.PushAdvance(t.Context(), f.bare, f.third, "dispat-a", f.first))
		assert.Equal(t, map[string]int{"warn": 1},
			countLogLevels(log.String(), localRemoteFallbackMessage), log.String())
		assert.Contains(t, log.String(), localRemoteReceiveUnpackLimit, "the warning names the setting")
	})
	t.Run("fetch", func(t *testing.T) {
		f := newFetchFixture(t)
		runGit(t, f.checkout, "config", "core.sharedRepository", "group")
		git, log := newFetchingGitx(f.checkout)
		defer git.CloseLocalRemotes()
		for range writes {
			require.NoError(t, git.FetchRefs(t.Context(), f.bare, []string{"dispat-a"}))
		}
		assert.Equal(t, map[string]int{"warn": 1, "trace": writes - 1},
			countLogLevels(log.String(), localRemoteFallbackMessage), log.String())
	})
}

// TestAPathReadInPlaceAfterAReasonSaysSoAtInfo: a path that held no repository
// warns that it is reached through the transport; once the repository is
// there and the path is judged again, it says at info that it is read in
// place, so the warning is taken back where it was seen. A path read in
// place at its first judgement says so at debug.
func TestAPathReadInPlaceAfterAReasonSaysSoAtInfo(t *testing.T) {
	f := newLocalRemoteFixture(t)
	late := filepath.Join(t.TempDir(), "late.git")
	git, log := newLoggedGitx(f.root)
	defer git.CloseLocalRemotes()
	require.True(t, git.IsRemoteReadInPlace(t.Context(), f.bare))
	require.False(t, git.IsRemoteReadInPlace(t.Context(), late))
	runGit(t, f.root, "init", "-q", "--bare", late)
	judged := git.localRemotes.remotes[late]
	judged.expires = time.Now().Add(-time.Second)
	git.localRemotes.remotes[late] = judged
	require.True(t, git.IsRemoteReadInPlace(t.Context(), late))
	assert.Equal(t, map[string]int{"debug": 1, "info": 1},
		countLogLevels(log.String(), localRemoteJudgedLocalMessage), log.String())
}
