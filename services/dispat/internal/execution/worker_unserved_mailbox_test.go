// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	unservedMailboxTestPoll      = 5 * time.Second
	unservedMailboxTestIdle      = 300 * time.Millisecond
	unservedMailboxTestUnsettled = "execution: claim reply is unsettled: execution: return response unsettled (HTTP 503)"
	unservedMailboxTestTicks     = 3
	// unservedMailboxTestAlternatingPolls is half a minute of polls at
	// unservedMailboxTestEagerPoll.
	unservedMailboxTestAlternatingPolls = 120
	unservedMailboxTestEagerPoll        = 250 * time.Millisecond
)

// unservedMailboxLine is one logged line: its level, message, error and
// count of repeats.
type unservedMailboxLine struct {
	Level   string `json:"level"`
	Message string `json:"message"`
	Error   string `json:"error"`
	Repeats int    `json:"suppressedRepeats"`
}

func readUnservedMailboxLines(t *testing.T, logs *bytes.Buffer) []unservedMailboxLine {
	t.Helper()
	var lines []unservedMailboxLine
	scanner := bufio.NewScanner(bytes.NewReader(logs.Bytes()))
	for scanner.Scan() {
		var line unservedMailboxLine
		require.NoError(t, json.Unmarshal(scanner.Bytes(), &line))
		if line.Message != workerMailboxUnservedLogMessage && line.Message != workerMailboxUnservedRepeatsLogMessage {
			continue
		}
		lines = append(lines, line)
	}
	return lines
}

// TestUnservedMailboxLogQuietsRepeats: the first failed poll of a cause is an
// error and its repeats are debug lines, also when they name another object;
// another task, status or address is another cause, which leaves the first
// one quieted. A poll that succeeds and the node's stop each end every cause
// with one warning per cause that counts its repeats, and a cause that never
// repeated ends without one.
func TestUnservedMailboxLogQuietsRepeats(t *testing.T) {
	var logs bytes.Buffer
	log := zerolog.New(&logs).Level(zerolog.DebugLevel)
	var quiet unservedMailboxLog
	unsettled := func(status string) error {
		return errors.New("execution: claim reply is unsettled: execution: return response unsettled (HTTP " + status + ")")
	}
	refused := func(port string) error {
		return errors.New("execution: event response unknown: dial tcp 127.0.0.1:" + port + ": connect: connection refused")
	}
	moved := func(head string) error {
		return errors.New("execution: ledger head " + head + " moved while the feed was read")
	}
	now := time.Now()
	tick := func() time.Time {
		now = now.Add(unservedMailboxTestPoll)
		return now
	}

	quiet.fail(log, unsettled("503"), tick())
	quiet.fail(log, unsettled("503"), tick())
	quiet.fail(log, unsettled("503"), tick())
	quiet.fail(log, unsettled("502"), tick())
	quiet.fail(log, refused("30348"), tick())
	quiet.fail(log, refused("30349"), tick())
	quiet.fail(log, moved("0123456789abcdef0123456789abcdef01234567"), tick())
	quiet.fail(log, moved("89abcdef0123456789abcdef0123456789abcdef"), tick())
	quiet.settle(log)
	quiet.fail(log, unsettled("503"), tick())
	quiet.settle(log)
	quiet.settle(log)

	assert.Equal(t, []unservedMailboxLine{
		{Level: "error", Message: workerMailboxUnservedLogMessage, Error: unsettled("503").Error()},
		{Level: "debug", Message: workerMailboxUnservedLogMessage, Error: unsettled("503").Error()},
		{Level: "debug", Message: workerMailboxUnservedLogMessage, Error: unsettled("503").Error()},
		{Level: "error", Message: workerMailboxUnservedLogMessage, Error: unsettled("502").Error()},
		{Level: "error", Message: workerMailboxUnservedLogMessage, Error: refused("30348").Error()},
		{Level: "error", Message: workerMailboxUnservedLogMessage, Error: refused("30349").Error()},
		{Level: "error", Message: workerMailboxUnservedLogMessage, Error: moved("0123456789abcdef0123456789abcdef01234567").Error()},
		{Level: "debug", Message: workerMailboxUnservedLogMessage, Error: moved("89abcdef0123456789abcdef0123456789abcdef").Error()},
		{Level: "warn", Message: workerMailboxUnservedRepeatsLogMessage, Error: unsettled("503").Error(), Repeats: 2},
		{Level: "warn", Message: workerMailboxUnservedRepeatsLogMessage,
			Error: moved("89abcdef0123456789abcdef0123456789abcdef").Error(), Repeats: 1},
		{Level: "error", Message: workerMailboxUnservedLogMessage, Error: unsettled("503").Error()},
	}, readUnservedMailboxLines(t, &logs))
}

// TestUnservedMailboxLogQuietsAlternatingCauses: two causes that alternate,
// four polls a second for half a minute, are each logged at error once, and
// the rest are debug lines; the end counts the repeats of each.
func TestUnservedMailboxLogQuietsAlternatingCauses(t *testing.T) {
	var logs bytes.Buffer
	log := zerolog.New(&logs).Level(zerolog.DebugLevel)
	var quiet unservedMailboxLog
	causes := []error{errors.New(`execution: claim reply is unsettled for task "beta:1:" (HTTP 503)`),
		errors.New(`execution: claim reply is unsettled for task "gamma:1:" (HTTP 503)`)}
	started := time.Now()

	for poll := range unservedMailboxTestAlternatingPolls {
		quiet.fail(log, causes[poll%len(causes)], started.Add(time.Duration(poll)*unservedMailboxTestEagerPoll))
	}
	quiet.settle(log)

	counts := map[string]int{}
	var warnings []unservedMailboxLine
	for _, line := range readUnservedMailboxLines(t, &logs) {
		counts[line.Level]++
		if line.Level == zerolog.LevelWarnValue {
			warnings = append(warnings, line)
		}
	}
	assert.Equal(t, map[string]int{"error": 2, "debug": unservedMailboxTestAlternatingPolls - 2, "warn": 2}, counts)
	require.Len(t, warnings, 2)
	assert.Equal(t, unservedMailboxTestAlternatingPolls/2-1, warnings[0].Repeats)
	assert.Equal(t, unservedMailboxTestAlternatingPolls/2-1, warnings[1].Repeats)
}

// TestUnservedMailboxLogRemembersBoundedCauses: once
// unservedMailboxCauseMemory causes are quieted, a new one ends the one that
// failed least recently, with its count, and the others stay quieted.
func TestUnservedMailboxLogRemembersBoundedCauses(t *testing.T) {
	var logs bytes.Buffer
	log := zerolog.New(&logs).Level(zerolog.DebugLevel)
	var quiet unservedMailboxLog
	cause := func(index int) error {
		return fmt.Errorf("execution: claim reply is unsettled for task %q (HTTP 503)", fmt.Sprint("task-", index))
	}
	line := func(level string, index, repeats int) unservedMailboxLine {
		message := workerMailboxUnservedLogMessage
		if level == zerolog.LevelWarnValue {
			message = workerMailboxUnservedRepeatsLogMessage
		}
		return unservedMailboxLine{Level: level, Message: message, Error: cause(index).Error(), Repeats: repeats}
	}
	now := time.Now()

	quiet.fail(log, cause(0), now)
	quiet.fail(log, cause(1), now)
	quiet.fail(log, cause(1), now)
	for index := 2; index < unservedMailboxCauseMemory; index++ {
		quiet.fail(log, cause(index), now)
	}
	quiet.fail(log, cause(0), now)
	quiet.fail(log, cause(unservedMailboxCauseMemory), now)
	quiet.fail(log, cause(0), now)

	assert.Len(t, quiet.causes, unservedMailboxCauseMemory)
	want := []unservedMailboxLine{line("error", 0, 0), line("error", 1, 0), line("debug", 1, 0)}
	for index := 2; index < unservedMailboxCauseMemory; index++ {
		want = append(want, line("error", index, 0))
	}
	want = append(want, line("debug", 0, 0), line("warn", 1, 1), line("error", unservedMailboxCauseMemory, 0),
		line("debug", 0, 0))
	assert.Equal(t, want, readUnservedMailboxLines(t, &logs),
		"the cause that failed least recently ends with its count, and the first cause stays quieted")
}

// TestUnservedMailboxLogRepeatsALastingCause: a cause that lasts is logged at
// error again once workerRepeatedWarningInterval has passed since its last
// error, with the repeats left out since then, and only its last repeats are
// counted when it ends.
func TestUnservedMailboxLogRepeatsALastingCause(t *testing.T) {
	var logs bytes.Buffer
	log := zerolog.New(&logs).Level(zerolog.DebugLevel)
	var quiet unservedMailboxLog
	cause := errors.New(unservedMailboxTestUnsettled)
	started := time.Now()
	polls := int(workerRepeatedWarningInterval / unservedMailboxTestPoll)

	for poll := range 2*polls + 2 {
		quiet.fail(log, cause, started.Add(time.Duration(poll)*unservedMailboxTestPoll))
	}
	quiet.settle(log)

	var errorsLogged []unservedMailboxLine
	debugs := 0
	for _, line := range readUnservedMailboxLines(t, &logs) {
		switch line.Level {
		case zerolog.LevelErrorValue:
			errorsLogged = append(errorsLogged, line)
		case zerolog.LevelDebugValue:
			debugs++
		}
	}
	require.Len(t, errorsLogged, 3, "the first failure and one error per interval")
	assert.Zero(t, errorsLogged[0].Repeats)
	assert.Equal(t, polls-1, errorsLogged[1].Repeats, "the repeats left out in the first interval")
	assert.Equal(t, polls-1, errorsLogged[2].Repeats)
	assert.Equal(t, 2*polls-1, debugs)
	lines := readUnservedMailboxLines(t, &logs)
	last := lines[len(lines)-1]
	assert.Equal(t, unservedMailboxLine{Level: "warn", Message: workerMailboxUnservedRepeatsLogMessage,
		Error: unservedMailboxTestUnsettled, Repeats: 1}, last, "the end counts the repeats since the last error")
}

// unservedMailboxWorker is a node whose store opens as failure says, and its
// logs. A store that opened is not opened again until a poll fails.
type unservedMailboxWorker struct {
	worker  *Worker
	logs    *bytes.Buffer
	failure error
}

func newUnservedMailboxWorker(t *testing.T) *unservedMailboxWorker {
	t.Helper()
	worker, _ := newWorkerFixture(t, "unused", ChainTip{}, validProbe("unused"))
	worker.Mailbox = &fakeMailbox{tips: map[string]ChainTip{}, documents: map[string][]byte{}}
	node := &unservedMailboxWorker{worker: worker, logs: &bytes.Buffer{}}
	worker.Log = zerolog.New(zerolog.SyncWriter(node.logs)).Level(zerolog.DebugLevel)
	worker.PrepareStore = func(context.Context) error { return node.failure }
	return node
}

// failFeed has the node's next feed wakes fail: a run it joins whose return
// channel has no client to join it with.
func (n *unservedMailboxWorker) failFeed() {
	n.worker.compiledRuns = map[string]*workerCompiledRun{"run": {joining: true, channel: &workerReturnChannel{}}}
}

// TestWorkerQuietsTheFailedPollsOfOneCause: the node's polls and feed wakes
// report their failures through one unservedMailboxLog. Repeats of a failed
// poll are debug lines, a poll or a feed wake that succeeds counts them once,
// the same cause after either is an error again, a failed feed wake is quieted
// the same way without ending the failed polls' cause, and the node's stop
// counts the repeats still open of each.
func TestWorkerQuietsTheFailedPollsOfOneCause(t *testing.T) {
	node := newUnservedMailboxWorker(t)
	cause := errors.New(unservedMailboxTestUnsettled)
	node.failure = cause
	for range unservedMailboxTestTicks {
		node.worker.tick(t.Context())
	}
	node.failure = nil
	node.worker.tick(t.Context())
	node.failure, node.worker.isStorePrepared = cause, false
	node.worker.tick(t.Context())
	node.worker.tick(t.Context())
	node.worker.tickFeed(t.Context())
	node.worker.tick(t.Context())
	node.failFeed()
	node.worker.tickFeed(t.Context())
	node.worker.tickFeed(t.Context())
	node.worker.compiledRuns = nil
	node.worker.IdleTimeout = unservedMailboxTestIdle
	node.failure = cause
	node.worker.tick(t.Context())
	node.worker.tick(t.Context())

	assert.Equal(t, StopIdle, node.worker.Serve(t.Context()))

	levels := func(lines []unservedMailboxLine) []string {
		var found []string
		for _, line := range lines {
			found = append(found, line.Level)
		}
		return found
	}
	lines := readUnservedMailboxLines(t, node.logs)
	require.GreaterOrEqual(t, len(lines), 14, "%+v", lines)
	assert.Equal(t, []string{"error", "debug", "debug", "warn", "error", "debug", "warn", "error",
		"error", "debug", "debug", "debug"}, levels(lines[:12]),
		"three failed polls, a good poll, two failed polls, a good feed wake, a failed poll of the same cause, "+
			"two failed feed wakes, two failed polls of the same cause")
	assert.Equal(t, 2, lines[3].Repeats, "the good poll counts the first repeats")
	assert.Equal(t, 1, lines[6].Repeats, "the good feed wake counts the next")
	assert.Contains(t, lines[7].Error, unservedMailboxTestUnsettled, "the good feed wake ended the cause")
	assert.Contains(t, lines[10].Error, unservedMailboxTestUnsettled, "the failed feed wakes left the cause quieted")
	feed, stop := lines[len(lines)-2], lines[len(lines)-1]
	assert.Equal(t, unservedMailboxLine{Level: zerolog.LevelWarnValue, Message: workerMailboxUnservedRepeatsLogMessage,
		Error: lines[8].Error, Repeats: 1}, feed, "the stop counts the failed feed wakes' repeat")
	assert.Equal(t, zerolog.LevelWarnValue, stop.Level, "the stop counts the repeats still open")
	assert.Equal(t, workerMailboxUnservedRepeatsLogMessage, stop.Message)
	assert.Contains(t, stop.Error, unservedMailboxTestUnsettled)
	assert.GreaterOrEqual(t, stop.Repeats, 3, "the failed polls since the cause was last an error")
}
