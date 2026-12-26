//go:build unix

package script

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
)

const (
	cleanupScript = `#!/bin/sh
echo "$*" >>"$DOCKER_CLEANUP_LOG"
case "$1" in
 ps) printf '%s' "$DOCKER_CLEANUP_ROWS"; test "$DOCKER_CLEANUP_FAILURE" != ps ;;
 rm) test "$DOCKER_CLEANUP_FAILURE" != rm ;;
 run)
 while test "$#" -gt 0; do
  if test "$1" = --env-file; then
   ls -ld "$2" >> "$DOCKER_CLEANUP_LOG"
   break
  fi
  shift
 done
 printf 'completed'; exit "${ERROR_CODE:-0}" ;;
 version) exit 0 ;;
 *) exit 2 ;;
esac
`
	cleanupLogKey        = "DOCKER_CLEANUP_LOG"
	cleanupRowsKey       = "DOCKER_CLEANUP_ROWS"
	cleanupFailureKey    = "DOCKER_CLEANUP_FAILURE"
	cleanupExitKey       = "ERROR_CODE"
	cleanupTask          = "true"
	cleanupResult        = "completed"
	cleanupFileMode      = 0o700
	cleanupNamePattern   = `--name (dispat-[0-9a-f]{32}) `
	cleanupRemovePattern = `rm --force dispat-[0-9a-f]{32}`
	cleanupID            = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	cleanupNonce         = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	cleanupOwnerVersion  = "v1"
	cleanupPrefix        = "rm --force "
	cleanupListPrefix    = "ps --all --no-trunc --filter label=io.dispat.task=v1"
	cleanupNoValue       = ""
	cleanupPIDLabel      = "--label io.dispat.pid="
	cleanupSignalText    = "interrupt received"
	cleanupExitCode      = 3
	cleanupPastSeconds   = 1
	cleanupNameGroup     = 1
	cleanupGroupCount    = 2
)

type cleanupFixture struct {
	t         *testing.T
	root, log string
	events    bytes.Buffer
	runner    *DockerRuntime
}

func newCleanupFixture(t *testing.T) *cleanupFixture {
	t.Helper()
	bin := t.TempDir()
	fixture := &cleanupFixture{t: t, root: t.TempDir(), log: filepath.Join(bin, "log")}
	t.Setenv(DockerImageEnv, cleanupNoValue)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv(cleanupLogKey, fixture.log)
	t.Setenv(cleanupFailureKey, cleanupNoValue)
	t.Setenv(cleanupRowsKey, cleanupNoValue)
	t.Setenv(cleanupExitKey, cleanupNoValue)
	require.NoError(t, os.WriteFile(filepath.Join(bin, "docker"), []byte(cleanupScript), cleanupFileMode))
	fixture.runner = NewDockerRuntime(fixture.root, models.Runtime{Image: imagePin}, nil, zerolog.New(&fixture.events))
	// Each fixture represents a fresh dispat process.
	fixture.runner.sweepStarted = new(atomic.Bool)
	return fixture
}

func (f *cleanupFixture) calls() string {
	f.t.Helper()
	b, err := os.ReadFile(f.log)
	require.NoError(f.t, err)
	return string(b)
}

func (f *cleanupFixture) run() {
	f.t.Helper()
	var output bytes.Buffer
	require.NoError(f.t, f.runner.Run(f.t.Context(), f.root, cleanupTask, nil, &output, io.Discard))
	require.Equal(f.t, cleanupResult, output.String())
}

func TestDockerTaskContainerCarriesItsOwner(t *testing.T) {
	f := newCleanupFixture(t)
	f.run()
	calls := f.calls()
	require.Contains(t, calls, "run --rm")
	require.Contains(t, calls, "--label io.dispat.task=v1")
	require.Contains(t, calls, cleanupPIDLabel+strconv.Itoa(os.Getpid()))
	require.Regexp(t, `--label io.dispat.boot=[^ ]+ `, calls)
	require.Regexp(t, `--label io.dispat.pidns=[^ ]+ `, calls)
	require.Regexp(t, `--label io.dispat.process=[0-9a-f]{32} `, calls)
	require.NotContains(t, calls, cleanupPrefix)
}

func TestDockerFailedTaskIsRemovedByName(t *testing.T) {
	f := newCleanupFixture(t)
	t.Setenv(cleanupExitKey, strconv.Itoa(cleanupExitCode))
	err := f.runner.Run(t.Context(), f.root, cleanupTask, nil, io.Discard, io.Discard)
	var exit *exec.ExitError
	require.ErrorAs(t, err, &exit)
	require.Equal(t, cleanupExitCode, exit.ExitCode())
	calls := f.calls()
	name := regexp.MustCompile(cleanupNamePattern).FindStringSubmatch(calls)
	require.Len(t, name, cleanupGroupCount)
	require.Contains(t, calls, cleanupPrefix+name[cleanupNameGroup])
}

func checkCancelledCleanup(t *testing.T, ctx context.Context) {
	t.Helper()
	f := newCleanupFixture(t)
	require.NoError(t, f.runner.Validate(t.Context()))
	err := f.runner.Run(ctx, f.root, cleanupTask, nil, io.Discard, io.Discard)
	require.ErrorIs(t, err, ctx.Err())
	cause := context.Cause(ctx)
	require.ErrorIs(t, err, cause)
	require.ErrorContains(t, err, cause.Error())
	require.Regexp(t, cleanupRemovePattern, f.calls())
}

func TestDockerCancelledTaskIsRemoved(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	checkCancelledCleanup(t, ctx)
}

func TestDockerTaskPastItsDeadlineIsRemoved(t *testing.T) {
	ctx, cancel := context.WithDeadline(t.Context(), time.Unix(cleanupPastSeconds, cleanupPastSeconds))
	defer cancel()
	checkCancelledCleanup(t, ctx)
}

type cleanupSignalCause string

func (cause cleanupSignalCause) Error() string { return string(cause) }

func (cause cleanupSignalCause) Is(target error) bool { return target == context.Canceled }

func TestDockerTaskCancelledBySignalCauseIsRemoved(t *testing.T) {
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(cleanupSignalCause(cleanupSignalText))
	checkCancelledCleanup(t, ctx)
}

func TestDockerNestedRuntimeDoesNotSweep(t *testing.T) {
	f := newCleanupFixture(t)
	t.Setenv(DockerImageEnv, imagePin)
	require.NoError(t, f.runner.Validate(t.Context()))
	require.NoFileExists(t, f.log)
}

func cleanupCandidate(t *testing.T, pid int) []string {
	t.Helper()
	probe := newCleanupFixture(t)
	probe.run()
	calls := probe.calls()
	value := func(pattern string) string {
		match := regexp.MustCompile(pattern).FindStringSubmatch(calls)
		require.Len(t, match, cleanupGroupCount)
		return match[cleanupNameGroup]
	}
	return []string{cleanupID, cleanupOwnerVersion, value(`io.dispat.boot=([^ ]+)`), value(`io.dispat.pidns=([^ ]+)`), strconv.Itoa(pid), cleanupNonce}
}

func departedTaskPID(t *testing.T) int {
	t.Helper()
	child := exec.CommandContext(t.Context(), cleanupTask)
	require.NoError(t, child.Run())
	return child.Process.Pid
}

func listCleanupCandidate(t *testing.T, fields []string) {
	t.Helper()
	row, err := json.Marshal(fields)
	require.NoError(t, err)
	t.Setenv(cleanupRowsKey, string(row))
}

func TestDockerSweepRemovesAContainerOfADeadOwner(t *testing.T) {
	fields := cleanupCandidate(t, departedTaskPID(t))
	f := newCleanupFixture(t)
	listCleanupCandidate(t, fields)
	f.run()
	require.Contains(t, f.calls(), cleanupListPrefix)
	require.Equal(t, cleanupNameGroup, strings.Count(f.calls(), cleanupPrefix+cleanupID))
	require.Contains(t, f.events.String(), cleanupID)
	require.Contains(t, f.events.String(), `"level":"info"`)
}

func TestDockerSweepKeepsAContainerOfALiveOwner(t *testing.T) {
	fields := cleanupCandidate(t, os.Getpid())
	f := newCleanupFixture(t)
	listCleanupCandidate(t, fields)
	f.run()
	require.Contains(t, f.calls(), cleanupListPrefix)
	require.NotContains(t, f.calls(), cleanupPrefix)
	require.Contains(t, f.events.String(), `"level":"debug"`)
}

func TestDockerSweepKeepsWhatItCannotJudge(t *testing.T) {
	fields := cleanupCandidate(t, departedTaskPID(t))
	for i := range fields {
		candidate := append([]string(nil), fields...)
		candidate[i] = "invalid"
		f := newCleanupFixture(t)
		listCleanupCandidate(t, candidate)
		f.run()
		require.Contains(t, f.calls(), cleanupListPrefix)
		require.NotContains(t, f.calls(), cleanupPrefix)
	}
	f := newCleanupFixture(t)
	t.Setenv(cleanupRowsKey, "unlabelled\ndispat-deadbeef")
	f.run()
	require.NotContains(t, f.calls(), cleanupPrefix)
}

func TestDockerSweepFailureDoesNotStopTheTask(t *testing.T) {
	fields := cleanupCandidate(t, departedTaskPID(t))
	for _, failure := range []string{"ps", "rm"} {
		f := newCleanupFixture(t)
		listCleanupCandidate(t, fields)
		t.Setenv(cleanupFailureKey, failure)
		f.run()
		require.Contains(t, f.events.String(), `"level":"warn"`)
		if failure == "rm" {
			require.Contains(t, f.calls(), cleanupPrefix+cleanupID)
		} else {
			require.NotContains(t, f.calls(), cleanupPrefix)
		}
	}
}

func TestDockerSweepRemovesPrivateEnvironmentEvenAfterAutoRemoval(t *testing.T) {
	const tempKey = "TMPDIR"
	const pathPattern = `--env-file ([^ ]+)`
	const privateMode = "-rw-------"
	const oldMode = 0o600
	const suffix = "-123456"
	const legacy = "dispat-docker-env-123"
	dir := t.TempDir()
	t.Setenv(tempKey, dir)
	f := newCleanupFixture(t)
	f.run()
	require.Contains(t, f.calls(), privateMode)
	match := regexp.MustCompile(pathPattern).FindStringSubmatch(f.calls())
	require.Len(t, match, cleanupGroupCount)
	path := match[cleanupNameGroup]
	require.NoFileExists(t, path)
	live := "-" + strconv.Itoa(os.Getpid()) + "-"
	dead := "-" + strconv.Itoa(departedTaskPID(t)) + "-"
	stale := strings.Replace(path, live, dead, 1)
	require.NotEqual(t, stale, path)
	old := filepath.Join(dir, legacy)
	link := stale + suffix
	for _, file := range []string{path, stale, old} {
		require.NoError(t, os.WriteFile(file, []byte(cleanupSignalText), oldMode))
	}
	require.NoError(t, os.Symlink(path, link))
	next := newCleanupFixture(t)
	next.run()
	require.NoFileExists(t, stale)
	for _, file := range []string{path, old, link} {
		require.FileExists(t, file)
	}
	require.NotContains(t, next.events.String(), cleanupSignalText)
}

func TestDockerCancellationPreservesAnUnconfirmedRemoval(t *testing.T) {
	const remove = "rm"
	f := newCleanupFixture(t)
	require.NoError(t, f.runner.Validate(t.Context()))
	t.Setenv(cleanupFailureKey, remove)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := f.runner.Run(ctx, f.root, cleanupTask, nil, io.Discard, io.Discard)
	require.ErrorIs(t, err, context.Canceled)
	require.ErrorIs(t, err, ErrProcessGroupUnsettled)
	require.Regexp(t, cleanupRemovePattern, f.calls())
	require.NotContains(t, f.calls(), "run --rm")
}

func TestDockerSweepIsSharedBySeparateRuntimes(t *testing.T) {
	const runs = 2
	const oneList = 1
	const runPrefix = "run --rm"
	f := newCleanupFixture(t)
	other := NewDockerRuntime(f.root, models.Runtime{Image: imagePin}, nil, zerolog.New(&f.events))
	require.Same(t, &processSweepStarted, other.sweepStarted)
	other.sweepStarted = f.runner.sweepStarted
	f.run()
	f.runner = other
	f.run()
	require.Equal(t, oneList, strings.Count(f.calls(), cleanupListPrefix))
	require.Equal(t, runs, strings.Count(f.calls(), runPrefix))
	require.Contains(t, f.events.String(), taskListComplete)
	require.Contains(t, f.events.String(), dockerDurationKey)
}

func TestDockerSweepDeadlineLeavesTimeForClientShutdown(t *testing.T) {
	const sweepWorkBudget = 24 * time.Second
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := dockerTaskSweepContext(t.Context())
		defer cancel()
		deadline, hasDeadline := ctx.Deadline()
		require.True(t, hasDeadline)
		require.Equal(t, sweepWorkBudget, time.Until(deadline))
	})
}

func TestDockerSweepTimeoutReportsDelayAndLeavesTheTaskContextUsable(t *testing.T) {
	const warning = "could not list Docker tasks for cleanup"
	f := newCleanupFixture(t)
	expired, cancel := context.WithDeadline(t.Context(), time.Unix(cleanupPastSeconds, cleanupPastSeconds))
	defer cancel()
	f.runner.sweepTasks(expired)
	require.Contains(t, f.events.String(), warning)
	require.Contains(t, f.events.String(), dockerDurationKey)
	require.NoError(t, t.Context().Err())
	f.run()
}
