// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !windows

package mining

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// The first poll sees an empty mailbox. The transport then makes the prepared
// proposal visible before returning the old listing to the coordinator.
func TestAdmissionPollsAgainWithinShortWindow(t *testing.T) {
	const (
		shortWindow = 1500 * time.Millisecond
		fullWindow  = 3 * time.Second
	)
	t.Run("after-first-poll", func(t *testing.T) {
		checkAdmissionAfterEmptyPolls(t, shortWindow, "1")
	})
	t.Run("late-in-window", func(t *testing.T) {
		checkAdmissionAfterEmptyPolls(t, fullWindow, "4")
	})
}

func checkAdmissionAfterEmptyPolls(t *testing.T, window time.Duration, emptyPolls string) {
	t.Helper()
	const (
		name        = "newcomer"
		advert      = "offer-object"
		jobID       = "job"
		pendingName = jobID + "/pending/first"
	)
	project, remote := localMailbox(t)
	miner := roundPeer(t)
	ctx := t.Context()
	pending, err := miner.publish(ctx, miner.artifacts, pendingName, proposal{Name: name, Offer: advert})
	require.NoError(t, err)
	_, err = project.git(ctx, nil, "--git-dir="+remote, "update-ref", "-d", branchRoot+pendingName, pending)
	require.NoError(t, err)

	realGit, err := exec.LookPath("git")
	require.NoError(t, err)
	wrapperDir := t.TempDir()
	t.Setenv("DISPAT_TEST_ADMISSION_GIT", realGit)
	t.Setenv("DISPAT_TEST_ADMISSION_REMOTE", remote)
	t.Setenv("DISPAT_TEST_ADMISSION_REF", branchRoot+pendingName)
	t.Setenv("DISPAT_TEST_ADMISSION_COMMIT", pending)
	lastEmptyList := filepath.Join(wrapperDir, "pre-publication")
	t.Setenv("DISPAT_TEST_ADMISSION_EMPTY", lastEmptyList)
	t.Setenv("DISPAT_TEST_ADMISSION_REMAINING", emptyPolls)
	t.Setenv("DISPAT_TEST_ADMISSION_COUNTER", filepath.Join(wrapperDir, "counter"))
	t.Setenv("PATH", wrapperDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	const gitWrapper = `#!/bin/sh
set -eu
for arg do
    if [ "$arg" = 'ls-remote' ] && [ ! -e "$DISPAT_TEST_ADMISSION_EMPTY" ]; then
        remaining=$DISPAT_TEST_ADMISSION_REMAINING
        if [ -e "$DISPAT_TEST_ADMISSION_COUNTER" ]; then
            read -r remaining < "$DISPAT_TEST_ADMISSION_COUNTER"
        fi
        if [ "$remaining" -eq 1 ]; then
            "$DISPAT_TEST_ADMISSION_GIT" "$@" > "$DISPAT_TEST_ADMISSION_EMPTY"
            "$DISPAT_TEST_ADMISSION_GIT" --git-dir="$DISPAT_TEST_ADMISSION_REMOTE" update-ref "$DISPAT_TEST_ADMISSION_REF" "$DISPAT_TEST_ADMISSION_COMMIT"
            cat "$DISPAT_TEST_ADMISSION_EMPTY"
            exit
        fi
        printf '%s\n' "$((remaining - 1))" > "$DISPAT_TEST_ADMISSION_COUNTER"
    fi
done
exec "$DISPAT_TEST_ADMISSION_GIT" "$@"
`
	require.NoError(t, os.WriteFile(filepath.Join(wrapperDir, "git"), []byte(gitWrapper), 0700))
	round := round{
		mailbox: project,
		log:     zerolog.Nop(),
		job:     Work{ID: jobID, Terms: Offer{IsPrivate: true, MinimumReputation: 1}},
		advert:  advert,
		keys:    map[string]string{name: miner.identity()},
		seen:    make(map[string]bool),
	}
	wait, stop := context.WithTimeout(ctx, window)
	defer stop()
	cause := round.admit(wait, 1)
	require.Error(t, cause)
	require.ErrorIs(t, wait.Err(), context.DeadlineExceeded)
	list, err := os.ReadFile(lastEmptyList)
	require.NoError(t, err)
	require.Empty(t, list, "the poll before publication must not find the proposal")
	require.Equal(t, 1, round.belowFloor, "the in-window proposal must be weighed")
	require.Empty(t, round.admitted)
	require.ErrorIs(t, round.unfilled(1, cause), errUnclaimed)
}
