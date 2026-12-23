// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"fmt"
	"strings"
	"testing"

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
