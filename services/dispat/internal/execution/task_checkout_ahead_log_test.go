// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// checkoutAheadTestLog is a logger that names an attempt the way the claim's
// start names it, and what it wrote.
func checkoutAheadTestLog(assignment Assignment) (zerolog.Logger, *strings.Builder) {
	logged := &strings.Builder{}
	log := zerolog.New(zerolog.SyncWriter(logged)).Level(zerolog.TraceLevel).With().Str("run", assignment.Run).
		Str("task", assignment.Task).Int("attempt", assignment.Attempt).Logger()
	return log, logged
}

// TestACheckoutAheadSaysItWasMaterializedOnlyOnceItWas: the line that a
// checkout was materialized ahead follows the materialization, with how long
// it took and the task named once, after a line that the materialization
// began, and a checkout declined ahead has neither.
func TestACheckoutAheadSaysItWasMaterializedOnlyOnceItWas(t *testing.T) {
	fixture := newWorkerPickupFixture(t)
	assignment := runnableCheckoutAheadAssignment(t, fixture)
	log, logged := checkoutAheadTestLog(assignment)
	ahead := fixture.worker.materializeAhead(t.Context(), assignment, log)
	_, isMade, err := ahead.wait(ahead.dir)
	require.NoError(t, err)
	require.True(t, isMade)
	lines := findTestLogLines(logged.String(), checkoutAheadStartedMessage)
	require.Len(t, lines, 1, logged.String())
	assert.Equal(t, 1, strings.Count(lines[0], `"task":`), lines[0])
	assert.Contains(t, lines[0], `"took":`)
	begun := strings.Index(logged.String(), checkoutAheadMaterializingMessage)
	require.GreaterOrEqual(t, begun, 0, logged.String())
	assert.Less(t, begun, strings.Index(logged.String(), checkoutAheadStartedMessage))
	fixture.worker.discardAhead(t.Context(), ahead)

	worktreeTestGit(t, fixture.worker.Cache.Dir, "config", "filter.crypt.smudge", "cat")
	log, logged = checkoutAheadTestLog(assignment)
	ahead = fixture.worker.materializeAhead(t.Context(), assignment, log)
	_, isMade, _ = ahead.wait(ahead.dir)
	require.False(t, isMade)
	assert.NotContains(t, logged.String(), checkoutAheadStartedMessage)
	assert.NotContains(t, logged.String(), checkoutAheadMaterializingMessage)
}

// TestADiscardedCheckoutAheadNamesItsAttempt: the removal of a checkout whose
// claim did not start names the run, task and attempt, whatever logger the
// caller that removes it holds.
func TestADiscardedCheckoutAheadNamesItsAttempt(t *testing.T) {
	fixture := newWorkerPickupFixture(t)
	assignment := runnableCheckoutAheadAssignment(t, fixture)
	log, logged := checkoutAheadTestLog(assignment)
	ahead := fixture.worker.materializeAhead(t.Context(), assignment, log)
	fixture.worker.discardAhead(t.Context(), ahead)
	lines := findTestLogLines(logged.String(), checkoutAheadDiscardedMessage)
	require.Len(t, lines, 1, logged.String())
	assert.Contains(t, lines[0], `"run":"`+assignment.Run+`","task":"`+assignment.Task+`"`)
}

// TestATaskSaysItStartsInItsCheckoutAhead: a task that runs in the checkout
// materialized beside its claim's confirmation says so.
func TestATaskSaysItStartsInItsCheckoutAhead(t *testing.T) {
	fixture := newWorkerPickupFixture(t)
	assignment := runnableCheckoutAheadAssignment(t, fixture)
	task := &claimedTask{assignment: assignment, tip: fixture.task.tip, claimed: fixture.task.claimed,
		stop: func() {}, ahead: fixture.worker.materializeAhead(t.Context(), assignment, zerolog.Nop())}
	log, logged := checkoutAheadTestLog(assignment)
	outcome := fixture.worker.runTask(t.Context(), task, log)
	require.Equal(t, StatusSucceeded, outcome.status, "%+v", outcome)
	outcome.releaseCheckout()
	lines := findTestLogLines(logged.String(), checkoutAheadUsedMessage)
	require.Len(t, lines, 1, logged.String())
	assert.Contains(t, lines[0], `"level":"debug"`)
}

// TestACheckoutWhoseProgramsCannotBeReadWarnsOnce: a configuration git cannot
// read declines the checkout ahead as before; it is said as a failure, a
// warning with the error the first time and a debug line after it, not as a
// reason at info.
func TestACheckoutWhoseProgramsCannotBeReadWarnsOnce(t *testing.T) {
	fixture := newWorkerPickupFixture(t)
	assignment := runnableCheckoutAheadAssignment(t, fixture)
	config := filepath.Join(checkoutAheadTestGitDir(t, fixture.worker.Cache), "config")
	original, err := os.ReadFile(config)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(config, append(original, []byte("\n[broken\n")...), 0o644))
	log, logged := checkoutAheadTestLog(assignment)
	for range 2 {
		ahead := fixture.worker.materializeAhead(t.Context(), assignment, log)
		_, isMade, _ := ahead.wait(ahead.dir)
		require.False(t, isMade)
	}
	lines := findTestLogLines(logged.String(), checkoutAheadUnjudgedMessage)
	require.Len(t, lines, 2, logged.String())
	assert.Contains(t, lines[0], `"level":"warn"`)
	assert.Contains(t, lines[0], `"error":`)
	assert.Contains(t, lines[1], `"level":"debug"`)
	assert.Empty(t, findTestLogLines(logged.String(), checkoutAheadDeclinedMessage))
}

// TestACheckoutJudgedAfterItsAttemptEndedIsADebugLine: a judgement that
// failed because its attempt's context ended says nothing of the
// configuration, so it is a debug line and the warning is left to the first
// judgement that could read it.
func TestACheckoutJudgedAfterItsAttemptEndedIsADebugLine(t *testing.T) {
	fixture := newWorkerPickupFixture(t)
	assignment := runnableCheckoutAheadAssignment(t, fixture)
	config := filepath.Join(checkoutAheadTestGitDir(t, fixture.worker.Cache), "config")
	original, err := os.ReadFile(config)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(config, append(original, []byte("\n[broken\n")...), 0o644))
	log, logged := checkoutAheadTestLog(assignment)
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	for _, ctx := range []context.Context{ended, t.Context()} {
		ahead := fixture.worker.materializeAhead(ctx, assignment, log)
		_, isMade, _ := ahead.wait(ahead.dir)
		require.False(t, isMade)
	}
	lines := findTestLogLines(logged.String(), checkoutAheadUnjudgedMessage)
	require.Len(t, lines, 2, logged.String())
	assert.Contains(t, lines[0], `"level":"debug"`)
	assert.Contains(t, lines[1], `"level":"warn"`)
}

// findTestLogLines answers the log lines that carry message.
func findTestLogLines(log, message string) []string {
	var found []string
	for line := range strings.SplitSeq(log, "\n") {
		if strings.Contains(line, `"message":"`+message+`"`) {
			found = append(found, line)
		}
	}
	return found
}

// TestACheckoutDeclineNamesItsReason: the reason a checkout is not made ahead
// is in `reason`, as every other reason of the node is.
func TestACheckoutDeclineNamesItsReason(t *testing.T) {
	fixture := newWorkerPickupFixture(t)
	assignment := runnableCheckoutAheadAssignment(t, fixture)
	worktreeTestGit(t, fixture.worker.Cache.Dir, "config", "filter.crypt.smudge", "cat")
	log, logged := checkoutAheadTestLog(assignment)
	ahead := fixture.worker.materializeAhead(t.Context(), assignment, log)
	_, isMade, _ := ahead.wait(ahead.dir)
	require.False(t, isMade)
	lines := findTestLogLines(logged.String(), checkoutAheadDeclinedMessage)
	require.Len(t, lines, 1, logged.String())
	assert.Contains(t, lines[0], `"reason":"filter.crypt.smudge is configured`)
}

// TestAnOutputSetLeftToGitNamesItsReason: an output set left to git says why
// in `reason`.
func TestAnOutputSetLeftToGitNamesItsReason(t *testing.T) {
	fixture := newOutputFixture(t, "packages/core")
	fixture.write(t, "dist/app.js", "console.log(1)\n", 0o644)
	var logged strings.Builder
	git := &gitx.LocalGitx{Dir: fixture.git.Dir, Log: zerolog.New(&logged).Level(zerolog.TraceLevel)}
	request := CaptureRequest{Git: git, Dir: fixture.pkgDir, PackagePath: "packages/other", Store: git}
	_, _, _, isCaptured, err := captureSmallOutputs(t.Context(), request, declaredRoots{present: []string{"dist"}})
	require.NoError(t, err)
	require.False(t, isCaptured)
	lines := findTestLogLines(logged.String(), smallOutputLeftToGitMessage)
	require.Len(t, lines, 1, logged.String())
	assert.Contains(t, lines[0], `"reason":"`+smallOutputPlaceReason+`"`)
}
