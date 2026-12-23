// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// scriptedStampMailbox answers the stamp states of its script in turn, the
// last one for good; the zero reason is a stamped mailbox.
type scriptedStampMailbox struct {
	*fakeMailbox
	reasons []gitx.RefChangeStampReason
}

func (m *scriptedStampMailbox) ResolveChangeStamp(context.Context) (gitx.RefChangeStamp, gitx.RefChangeStampReason, bool) {
	reason := m.reasons[0]
	if len(m.reasons) > 1 {
		m.reasons = m.reasons[1:]
	}
	return 0, reason, reason == gitx.RefChangeStampReason{}
}

// changeWatchEntriesReason is a reason of a mailbox read in place, as the
// entry bound gives it.
var changeWatchEntriesReason = gitx.RefChangeStampReason{Text: "refs/heads holds 1024 entries or more", IsInPlace: true}

// TestChangeWatchSaysWhyAMailboxIsNotStamped: the line of an unstamped
// mailbox carries the reason; a remote mailbox is a debug line, a path
// mailbox past the entry bound a warning, and a state entered again after
// another is a trace line.
func TestChangeWatchSaysWhyAMailboxIsNotStamped(t *testing.T) {
	entriesReason := changeWatchEntriesReason.Text
	stamped := gitx.RefChangeStampReason{}
	cases := []struct {
		name    string
		reasons []gitx.RefChangeStampReason
		want    []string
	}{
		{name: "remote", reasons: []gitx.RefChangeStampReason{gitx.RefChangeStampTransportReason},
			want: []string{`"level":"debug","reason":"` + gitx.RefChangeStampTransportReason.Text + `"`}},
		{name: "path past the entry bound", reasons: []gitx.RefChangeStampReason{stamped, changeWatchEntriesReason,
			stamped, changeWatchEntriesReason, changeWatchEntriesReason},
			want: []string{
				`"level":"debug","message":"` + workerChangeCheckEnabledMessage + `"`,
				`"level":"warn","reason":"` + entriesReason + `"`,
				`"level":"trace","message":"` + workerChangeCheckEnabledMessage + `"`,
				`"level":"trace","reason":"` + entriesReason + `"`,
			}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var log bytes.Buffer
			watch := newWorkerChangeWatch(&scriptedStampMailbox{fakeMailbox: &fakeMailbox{}, reasons: c.reasons},
				zerolog.New(&log).Level(zerolog.TraceLevel))
			defer watch.stop()
			for range c.reasons {
				watch.capture(t.Context())
			}
			lines := strings.Split(strings.TrimSpace(log.String()), "\n")
			assert.Len(t, lines, len(c.want), log.String())
			for index, want := range c.want {
				if index < len(lines) {
					assert.Contains(t, lines[index], want)
				}
			}
		})
	}
}

// TestChangeWatchSaysOnceThatItReachedThePollRhythm: a watch backed off to the
// poll period says so at debug once and at trace for every later poll period,
// and says at debug that it left that rhythm when the node had work.
func TestChangeWatchSaysOnceThatItReachedThePollRhythm(t *testing.T) {
	const periods = 3
	var log bytes.Buffer
	mailbox := &stampedMailbox{fakeMailbox: &fakeMailbox{}}
	watch := newWorkerChangeWatch(mailbox, zerolog.New(&log).Level(zerolog.TraceLevel))
	defer watch.stop()
	watch.capture(t.Context())
	for range workerMaximumChangeBackoffSteps {
		mailbox.stamp.Add(1)
		watch.isChanged(t.Context())
		watch.settle(false)
	}
	for range periods {
		watch.capture(t.Context())
		assert.Nil(t, watch.arm(maximumPollInterval))
	}
	watch.settle(true)

	assert.Equal(t, map[string]int{"debug": 1, "trace": periods - 1},
		countLevels(log.String(), workerChangeRhythmMessage), log.String())
	assert.Equal(t, map[string]int{"debug": 1}, countLevels(log.String(), workerChangeResetMessage), log.String())
	assert.Contains(t, log.String(), `"interval":`, "the poll period is named as the poll line names it")
}

// countLevels counts, per level, the log lines that carry message.
func countLevels(log, message string) map[string]int {
	counts := make(map[string]int)
	for line := range strings.SplitSeq(log, "\n") {
		if !strings.Contains(line, `"message":"`+message+`"`) {
			continue
		}
		for _, level := range []string{"trace", "debug", "info", "warn", "error"} {
			if strings.Contains(line, `"level":"`+level+`"`) {
				counts[level]++
			}
		}
	}
	return counts
}
