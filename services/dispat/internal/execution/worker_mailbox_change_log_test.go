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
// last one for good.
type scriptedStampMailbox struct {
	*fakeMailbox
	reasons []string
}

func (m *scriptedStampMailbox) ResolveChangeStamp(context.Context) (gitx.RefChangeStamp, string, bool) {
	reason := m.reasons[0]
	if len(m.reasons) > 1 {
		m.reasons = m.reasons[1:]
	}
	return 0, reason, reason == ""
}

// TestChangeWatchSaysWhyAMailboxIsNotStamped: the line of an unstamped
// mailbox carries the reason; a remote mailbox is a debug line, a path
// mailbox past the entry bound a warning, and a state entered again after
// another is a trace line.
func TestChangeWatchSaysWhyAMailboxIsNotStamped(t *testing.T) {
	const entriesReason = "refs/heads holds 1024 entries or more"
	cases := []struct {
		name    string
		reasons []string
		want    []string
	}{
		{name: "remote", reasons: []string{gitx.RefChangeStampTransportReason},
			want: []string{`"level":"debug","reason":"` + gitx.RefChangeStampTransportReason + `"`}},
		{name: "path past the entry bound", reasons: []string{"", entriesReason, "", entriesReason, entriesReason},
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
